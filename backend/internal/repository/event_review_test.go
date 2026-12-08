package repository_test

// Spec: specs/backend/admin-events-review.yaml

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/repository"
)

// newReviewer persists and returns a new admin User — the "reviewer" for Review tests.
func newReviewer(t *testing.T, tx *gorm.DB, email string) model.User {
	t.Helper()
	user := model.User{Name: "Admin", Email: email, Role: model.UserRoleAdmin}
	require.NoError(t, tx.Create(&user).Error)
	return user
}

func TestEventRepository_Review_UpdatesStatusToApproved(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	pending := newApprovedEvent(t, tx, "MODELS2026", "ana@example.com")
	require.NoError(t, tx.Model(&model.Event{}).Where("id = ?", pending.ID).Update("status", model.EventStatusPending).Error)
	pending.Status = model.EventStatusPending

	reviewer := newReviewer(t, tx, "admin@example.com")
	updated := pending
	updated.Status = model.EventStatusApproved
	updated.LastUpdatedByID = reviewer.ID

	auditLog := model.AuditLog{
		EntityType:  model.AuditEntityEvent,
		EntityID:    pending.ID,
		Action:      model.AuditActionApproved,
		ChangedByID: reviewer.ID,
	}

	got, err := repo.Review(context.Background(), updated, auditLog)

	require.NoError(t, err)
	assert.Equal(t, model.EventStatusApproved, got.Status)
}

func TestEventRepository_Review_UpdatesStatusToRejected(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	pending := newApprovedEvent(t, tx, "MODELS2026", "ana@example.com")
	reviewer := newReviewer(t, tx, "admin@example.com")

	updated := pending
	updated.Status = model.EventStatusRejected
	updated.LastUpdatedByID = reviewer.ID

	reason := "duplicate submission"
	auditLog := model.AuditLog{
		EntityType:  model.AuditEntityEvent,
		EntityID:    pending.ID,
		Action:      model.AuditActionRejected,
		ChangedByID: reviewer.ID,
		Reason:      &reason,
	}

	got, err := repo.Review(context.Background(), updated, auditLog)

	require.NoError(t, err)
	assert.Equal(t, model.EventStatusRejected, got.Status)
}

func TestEventRepository_Review_PersistsEditedFields(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	pending := newApprovedEvent(t, tx, "MODELS2026", "ana@example.com")
	reviewer := newReviewer(t, tx, "admin@example.com")

	updated := pending
	updated.Name = "Fixed Conference Name"
	updated.StartDate = time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	updated.Year = 2027
	updated.Status = model.EventStatusApproved
	updated.LastUpdatedByID = reviewer.ID

	auditLog := model.AuditLog{
		EntityType:  model.AuditEntityEvent,
		EntityID:    pending.ID,
		Action:      model.AuditActionApproved,
		ChangedByID: reviewer.ID,
	}

	got, err := repo.Review(context.Background(), updated, auditLog)

	require.NoError(t, err)
	assert.Equal(t, "Fixed Conference Name", got.Name)
	assert.True(t, updated.StartDate.Equal(got.StartDate))
	assert.Equal(t, 2027, got.Year)
}

func TestEventRepository_Review_UpdatesLastUpdatedByID(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	pending := newApprovedEvent(t, tx, "MODELS2026", "ana@example.com")
	reviewer := newReviewer(t, tx, "admin@example.com")

	updated := pending
	updated.Status = model.EventStatusApproved
	updated.LastUpdatedByID = reviewer.ID

	auditLog := model.AuditLog{
		EntityType:  model.AuditEntityEvent,
		EntityID:    pending.ID,
		Action:      model.AuditActionApproved,
		ChangedByID: reviewer.ID,
	}

	got, err := repo.Review(context.Background(), updated, auditLog)

	require.NoError(t, err)
	assert.Equal(t, reviewer.ID, got.LastUpdatedByID)
	assert.Equal(t, reviewer.ID, got.LastUpdatedBy.ID)
}

func TestEventRepository_Review_WritesAuditLogWithReason(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	pending := newApprovedEvent(t, tx, "MODELS2026", "ana@example.com")
	reviewer := newReviewer(t, tx, "admin@example.com")

	updated := pending
	updated.Status = model.EventStatusRejected
	updated.LastUpdatedByID = reviewer.ID

	reason := "duplicate submission"
	diff, err := json.Marshal(map[string]any{
		"status": map[string]any{"before": "approved", "after": "rejected"},
	})
	require.NoError(t, err)

	auditLog := model.AuditLog{
		EntityType:  model.AuditEntityEvent,
		EntityID:    pending.ID,
		Action:      model.AuditActionRejected,
		ChangedByID: reviewer.ID,
		Diff:        model.JSONB(diff),
		Reason:      &reason,
	}

	_, err = repo.Review(context.Background(), updated, auditLog)
	require.NoError(t, err)

	var stored model.AuditLog
	require.NoError(t, tx.Where("entity_type = ? AND entity_id = ? AND action = ?",
		model.AuditEntityEvent, pending.ID, model.AuditActionRejected).First(&stored).Error)

	require.NotNil(t, stored.Reason)
	assert.Equal(t, "duplicate submission", *stored.Reason)
	assert.Equal(t, reviewer.ID, stored.ChangedByID)
	assert.JSONEq(t, string(diff), string(stored.Diff))
}

func TestEventRepository_Review_WritesAuditLogWithoutReason(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	pending := newApprovedEvent(t, tx, "MODELS2026", "ana@example.com")
	reviewer := newReviewer(t, tx, "admin@example.com")

	updated := pending
	updated.Status = model.EventStatusApproved
	updated.LastUpdatedByID = reviewer.ID

	auditLog := model.AuditLog{
		EntityType:  model.AuditEntityEvent,
		EntityID:    pending.ID,
		Action:      model.AuditActionApproved,
		ChangedByID: reviewer.ID,
	}

	_, err := repo.Review(context.Background(), updated, auditLog)
	require.NoError(t, err)

	var stored model.AuditLog
	require.NoError(t, tx.Where("entity_type = ? AND entity_id = ? AND action = ?",
		model.AuditEntityEvent, pending.ID, model.AuditActionApproved).First(&stored).Error)

	assert.Nil(t, stored.Reason)
}

func TestEventRepository_Review_ReturnsEventWithActiveDeadlines(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	event, deadlines, submitter := newSubmission("MODELS2026", "ana@example.com")
	event.Status = model.EventStatusApproved
	deadlines = oneDeadline(model.DeadlineTypePaper, "Paper deadline", time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
	created, err := repo.Submit(context.Background(), event, deadlines, submitter)
	require.NoError(t, err)

	reviewer := newReviewer(t, tx, "admin@example.com")
	updated := created
	updated.Status = model.EventStatusApproved
	updated.LastUpdatedByID = reviewer.ID

	auditLog := model.AuditLog{
		EntityType:  model.AuditEntityEvent,
		EntityID:    created.ID,
		Action:      model.AuditActionApproved,
		ChangedByID: reviewer.ID,
	}

	got, err := repo.Review(context.Background(), updated, auditLog)

	require.NoError(t, err)
	require.Len(t, got.Deadlines, 1)
	assert.Equal(t, "Paper deadline", got.Deadlines[0].Description)
}

// --- Topics (ticket #2) ---

func topicSlugsOf(event model.Event) []string {
	slugs := make([]string, 0, len(event.Topics))
	for _, topic := range event.Topics {
		slugs = append(slugs, topic.Slug)
	}
	return slugs
}

func TestEventRepository_Review_ReplacesTheEventsTopicSet(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	event := newApprovedEvent(t, tx, "MODELS2026", "ana@example.com")
	require.Equal(t, []string{"computer-science"}, topicSlugsOf(event), "fixture starts with one Topic")
	reviewer := newReviewer(t, tx, "admin@example.com")

	updated := event
	updated.LastUpdatedByID = reviewer.ID
	updated.Topics = []model.Topic{{Slug: "software-engineering"}}
	auditLog := model.AuditLog{EntityType: model.AuditEntityEvent, EntityID: event.ID, Action: model.AuditActionApproved, ChangedByID: reviewer.ID}

	got, err := repo.Review(context.Background(), updated, auditLog)

	require.NoError(t, err)
	assert.Equal(t, []string{"software-engineering"}, topicSlugsOf(got))

	reloaded, err := repo.FindByID(context.Background(), event.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"software-engineering"}, topicSlugsOf(reloaded), "the replacement is persisted, not only returned")
}

func TestEventRepository_Review_UnknownTopic_ReturnsErrUnknownTopicAndChangesNothing(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	event := newApprovedEvent(t, tx, "MODELS2026", "ana@example.com")
	reviewer := newReviewer(t, tx, "admin@example.com")

	updated := event
	updated.Name = "Renamed in the same request"
	updated.LastUpdatedByID = reviewer.ID
	updated.Topics = []model.Topic{{Slug: "astrology"}}
	auditLog := model.AuditLog{EntityType: model.AuditEntityEvent, EntityID: event.ID, Action: model.AuditActionApproved, ChangedByID: reviewer.ID}

	_, err := repo.Review(context.Background(), updated, auditLog)

	require.ErrorIs(t, err, repository.ErrUnknownTopic)
	reloaded, err := repo.FindByID(context.Background(), event.ID)
	require.NoError(t, err)
	assert.Equal(t, event.Name, reloaded.Name, "the whole review rolls back")
	assert.Equal(t, []string{"computer-science"}, topicSlugsOf(reloaded))
}

func TestEventRepository_Review_KeepsARetiredTopicAlreadyOnTheEvent(t *testing.T) {
	// Ticket #3: "Retired Topics stay on existing Events"
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	event := newApprovedEvent(t, tx, "KEEPRET2026", "ana@example.com") // has computer-science
	reviewer := newReviewer(t, tx, "admin@example.com")
	_, err := repository.NewTopicRepository(tx).Retire(context.Background(), topicIDBySlug(t, tx, "computer-science"), time.Now(), auditRetired(newReviewer(t, tx, "retirer@example.com").ID))
	require.NoError(t, err)

	updated := event
	updated.LastUpdatedByID = reviewer.ID
	updated.Topics = []model.Topic{{Slug: "computer-science"}, {Slug: "software-engineering"}}
	auditLog := model.AuditLog{EntityType: model.AuditEntityEvent, EntityID: event.ID, Action: model.AuditActionUpdated, ChangedByID: reviewer.ID}

	got, err := repo.Review(context.Background(), updated, auditLog)

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"computer-science", "software-engineering"}, topicSlugsOf(got))
}

func TestEventRepository_Review_RejectsAddingARetiredTopicTheEventDidNotHave(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	event := newApprovedEvent(t, tx, "ADDRET2026", "ana@example.com") // has computer-science only
	reviewer := newReviewer(t, tx, "admin@example.com")
	_, err := repository.NewTopicRepository(tx).Retire(context.Background(), topicIDBySlug(t, tx, "software-engineering"), time.Now(), auditRetired(newReviewer(t, tx, "retirer@example.com").ID))
	require.NoError(t, err)

	updated := event
	updated.LastUpdatedByID = reviewer.ID
	updated.Topics = []model.Topic{{Slug: "computer-science"}, {Slug: "software-engineering"}}
	auditLog := model.AuditLog{EntityType: model.AuditEntityEvent, EntityID: event.ID, Action: model.AuditActionUpdated, ChangedByID: reviewer.ID}

	_, err = repo.Review(context.Background(), updated, auditLog)

	assert.ErrorIs(t, err, repository.ErrRetiredTopic)
}

func TestEventRepository_Review_PersistsFullNameSummaryNote(t *testing.T) {
	// Issue #4: the three optional text fields round-trip through review.
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewEventRepository(tx)
	pending := newApprovedEvent(t, tx, "MODELS2026", "ana@example.com")
	reviewer := newReviewer(t, tx, "admin@example.com")

	updated := pending
	updated.FullName = "Long official name"
	updated.Summary = "About the event."
	updated.Note = "Abstract due Jan 15"
	updated.LastUpdatedByID = reviewer.ID
	auditLog := model.AuditLog{EntityType: model.AuditEntityEvent, EntityID: pending.ID, Action: model.AuditActionApproved, ChangedByID: reviewer.ID}

	got, err := repo.Review(context.Background(), updated, auditLog)

	require.NoError(t, err)
	assert.Equal(t, "Long official name", got.FullName)
	assert.Equal(t, "About the event.", got.Summary)
	assert.Equal(t, "Abstract due Jan 15", got.Note)
}

func TestEventRepository_Submit_WithoutFullNameSummaryNote_StoresEmptyStrings(t *testing.T) {
	// Issue #4: existing/legacy events stay valid — the columns default to ''.
	tx, rollback := beginTx(t)
	defer rollback()

	event, deadlines, submitter := newSubmission("MODELS2026", "ana@example.com")
	repo := repository.NewEventRepository(tx)

	got, err := repo.Submit(context.Background(), event, deadlines, submitter)

	require.NoError(t, err)
	assert.Empty(t, got.FullName)
	assert.Empty(t, got.Summary)
	assert.Empty(t, got.Note)
}

func TestEventRepository_Review_ClosesTheOpenImportReviewOfADecidedEvent(t *testing.T) {
	// An imported duplicate waits pending; the admin's decision (approve or reject) resolves its review.
	for _, status := range []model.EventStatus{model.EventStatusApproved, model.EventStatusRejected} {
		t.Run(string(status), func(t *testing.T) {
			tx, rollback := beginTx(t)
			defer rollback()
			repo := repository.NewEventRepository(tx)
			event := newApprovedEvent(t, tx, "MODELS2026", "ana@example.com")
			other := newApprovedEvent(t, tx, "MODELS2026b", "bob@example.com")
			reviewer := newReviewer(t, tx, "admin@example.com")
			require.NoError(t, tx.Exec(`INSERT INTO import_reviews (source_id, event_id, related_event_id, kind)
				SELECT id, ?, ?, 'duplicate' FROM sources WHERE key = 'se-deadlines'`, event.ID, other.ID).Error)

			updated := event
			updated.Status = status
			updated.LastUpdatedByID = reviewer.ID
			_, err := repo.Review(context.Background(), updated, model.AuditLog{
				EntityType: model.AuditEntityEvent, EntityID: event.ID, Action: model.AuditActionApproved, ChangedByID: reviewer.ID,
			})

			require.NoError(t, err)
			var open int64
			require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM import_reviews WHERE event_id = ? AND resolved_at IS NULL`, event.ID).Scan(&open).Error)
			assert.Zero(t, open)
		})
	}
}
