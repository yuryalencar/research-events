package importer_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/importer"
)

// --- Admin review queue (#16) ---

func anAdmin(t *testing.T, tx *gorm.DB) uint {
	t.Helper()
	var admin uint
	require.NoError(t, tx.Raw(`SELECT system_user_id FROM sources WHERE key = 'se-deadlines'`).Scan(&admin).Error)
	require.NotZero(t, admin)
	return admin
}

// conflictedNote imports ICSE, lets an admin edit the note, then lets upstream rewrite it: one open conflict.
func conflictedNote(t *testing.T, tx *gorm.DB) string {
	t.Helper()
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET note = 'Edited by an admin' WHERE id = ?`, importedID(t, tx)).Error)
	upstream := newFixtureRepo(t, withNote("Upstream rewrote this"))
	_, err = runApply(t, tx, upstream, rio)
	require.NoError(t, err)
	return upstream
}

func TestReviewStore_ListHeld_ShowsStagedRecordsWithTheirReasons(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, conference("ICSE", "April 12-18, 2027", "Rio de Janeiro, Brazil")), rio)
	require.NoError(t, err)

	held, err := importer.NewReviewStore(tx).ListHeld(context.Background())

	require.NoError(t, err)
	require.Len(t, held, 1)
	assert.Equal(t, "ICSE", held[0].Name)
	assert.Equal(t, "se-deadlines", held[0].SourceKey)
	assert.NotEmpty(t, held[0].Reasons)
	assert.NotEmpty(t, held[0].Reasons[0].Code)
	assert.NotEmpty(t, held[0].Reasons[0].Text)
}

func TestReviewStore_ListConflicts_IdentifiesTheEventAndItsSourceRecord(t *testing.T) {
	tx := beginTx(t)
	conflictedNote(t, tx)

	conflicts, err := importer.NewReviewStore(tx).ListConflicts(context.Background())

	require.NoError(t, err)
	require.Len(t, conflicts, 1)
	c := conflicts[0]
	assert.Equal(t, "note", c.Field)
	assert.Equal(t, "Edited by an admin", c.CurrentValue)
	assert.Equal(t, "Upstream rewrote this", c.UpstreamValue)
	assert.Equal(t, importedID(t, tx), c.Event.ID)
	assert.Equal(t, "se-deadlines", c.SourceKey)
	assert.NotEmpty(t, c.SourceRecordKey)
}

func TestReviewStore_ResolveConflict(t *testing.T) {
	t.Run("choosing upstream writes it, audits it and closes the conflict", func(t *testing.T) {
		tx := beginTx(t)
		conflictedNote(t, tx)
		store := importer.NewReviewStore(tx)
		admin := anAdmin(t, tx)
		open, err := store.ListConflicts(context.Background())
		require.NoError(t, err)

		require.NoError(t, store.ResolveConflict(context.Background(), open[0].ID, importer.ChoiceUpstream, admin))

		assert.Equal(t, "Upstream rewrote this", eventField(t, tx, "note"))
		assert.NotNil(t, loadConflicts(t, tx)[0].ResolvedAt)
		var audits int64
		require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'event' AND entity_id = ?
			AND action = 'updated' AND changed_by_id = ? AND diff::text LIKE '%note%'`, importedID(t, tx), admin).Scan(&audits).Error)
		assert.Equal(t, int64(1), audits)
	})

	t.Run("choosing the current value keeps it, audits it and later runs stay quiet", func(t *testing.T) {
		tx := beginTx(t)
		upstream := conflictedNote(t, tx)
		store := importer.NewReviewStore(tx)
		admin := anAdmin(t, tx)
		open, err := store.ListConflicts(context.Background())
		require.NoError(t, err)

		require.NoError(t, store.ResolveConflict(context.Background(), open[0].ID, importer.ChoiceCurrent, admin))
		report, err := runApply(t, tx, upstream, rio)

		require.NoError(t, err)
		assert.Equal(t, "Edited by an admin", eventField(t, tx, "note"))
		assert.Equal(t, 0, report.Conflicts, "the decision is remembered, so the same upstream value is not a conflict again")
		for _, c := range loadConflicts(t, tx) {
			assert.NotNil(t, c.ResolvedAt)
		}
		var audits int64
		require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'event' AND entity_id = ?
			AND action = 'updated' AND changed_by_id = ?`, importedID(t, tx), admin).Scan(&audits).Error)
		assert.Equal(t, int64(1), audits)
	})

	t.Run("a resolved or unknown conflict is not found", func(t *testing.T) {
		tx := beginTx(t)
		err := importer.NewReviewStore(tx).ResolveConflict(context.Background(), 999999, importer.ChoiceCurrent, anAdmin(t, tx))
		assert.ErrorIs(t, err, importer.ErrConflictNotFound)
	})

	t.Run("an unknown choice is rejected", func(t *testing.T) {
		tx := beginTx(t)
		conflictedNote(t, tx)
		store := importer.NewReviewStore(tx)
		open, err := store.ListConflicts(context.Background())
		require.NoError(t, err)
		err = store.ResolveConflict(context.Background(), open[0].ID, importer.ConflictChoice("both"), anAdmin(t, tx))
		assert.ErrorIs(t, err, importer.ErrInvalidChoice)
	})
}

func TestReviewStore_ResolveConflict_AppliesDatesFromUpstream(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET start_date = start_date + interval '2 days' WHERE id = ?`, importedID(t, tx)).Error)
	moved := strings.Replace(cleanConference, "April 12-18, 2026", "April 13-19, 2026", 1)
	_, err = runApply(t, tx, newFixtureRepo(t, moved), rio)
	require.NoError(t, err)
	store := importer.NewReviewStore(tx)
	open, err := store.ListConflicts(context.Background())
	require.NoError(t, err)
	require.Len(t, open, 1)
	require.Equal(t, "start_date", open[0].Field)

	require.NoError(t, store.ResolveConflict(context.Background(), open[0].ID, importer.ChoiceUpstream, anAdmin(t, tx)))

	assert.Contains(t, eventField(t, tx, "start_date"), "2026-04-13")
}

func TestReviewStore_DeclineMatch_PublishesThePendingEventAndClosesTheReview(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	_, err = runApply(t, tx, newFixtureRepo(t, urlChanged()), rio)
	require.NoError(t, err)
	review := loadReviews(t, tx)[0]
	admin := anAdmin(t, tx)

	require.NoError(t, importer.NewReviewStore(tx).DeclineMatch(context.Background(), review.ID, admin))

	assert.Equal(t, "approved", loadEvents(t, tx, "ICSE")[1].Status)
	assert.NotNil(t, loadReviews(t, tx)[0].ResolvedAt)
	var audits int64
	require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'event' AND entity_id = ?
		AND action = 'approved' AND changed_by_id = ?`, review.EventID, admin).Scan(&audits).Error)
	assert.Equal(t, int64(1), audits)
	assert.ErrorIs(t, importer.NewReviewStore(tx).DeclineMatch(context.Background(), review.ID, admin), importer.ErrReviewNotApprovable)
}

func TestReviewStore_ListOpen_NamesTheSourceRecord(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	_, err = runApply(t, tx, newFixtureRepo(t, urlChanged()), rio)
	require.NoError(t, err)

	open, err := importer.NewReviewStore(tx).ListOpen(context.Background())

	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, "se-deadlines", open[0].SourceKey)
	assert.NotEmpty(t, open[0].SourceRecordKey)
}
