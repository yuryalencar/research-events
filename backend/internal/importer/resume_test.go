package importer_test

// Ticket #17: a failed or interrupted apply run can be resumed without repeating
// finished records. Driven through importer.Run with a real fixture repo and test DB.

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/importer"
)

const (
	lisbonDates = "April 12-18, 2026"
)

// cancelAtPlace cancels the run's context when it is asked for one particular place,
// the way a SIGTERM or a lost connection interrupts a run half way through.
type cancelAtPlace struct {
	inner  importer.Geocoder
	query  string
	cancel context.CancelFunc
}

func (c cancelAtPlace) Geocode(ctx context.Context, p importer.Place) (importer.Location, error) {
	if p.Query() == c.query {
		c.cancel()
		return importer.Location{}, context.Canceled
	}
	return c.inner.Geocode(ctx, p)
}

var threePlacesGeo = fakeGeocoder{known: map[string]importer.Location{
	"Rio de Janeiro, Brazil": rioLocation,
	"Lisbon, Portugal":       lisbonLocation,
	"Porto, Portugal":        lisbonLocation,
}}

func threeConferences() string {
	return conference("AAA", lisbonDates, "Rio de Janeiro, Brazil") +
		conference("BBB", lisbonDates, "Lisbon, Portugal") +
		conference("CCC", lisbonDates, "Porto, Portugal")
}

func applyWith(t *testing.T, ctx context.Context, tx *gorm.DB, repo string, geo importer.Geocoder, resume uint) (importer.Report, error) {
	t.Helper()
	return importer.Run(ctx, tx, importer.Deps{
		Source: importer.NewSEDeadlines(repo, "main"), Geocoder: geo,
	}, importer.Options{Mode: importer.ModeApply, Limits: importer.DefaultLimits(), ResumeRunID: resume})
}

// interruptedRun applies threeConferences and is cancelled while CCC is being geocoded,
// so AAA and BBB are finished and CCC is not.
func interruptedRun(t *testing.T, tx *gorm.DB, repo string) importer.Report {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	report, err := applyWith(t, ctx, tx, repo, cancelAtPlace{inner: threePlacesGeo, query: "Porto, Portugal", cancel: cancel}, 0)
	require.Error(t, err)
	require.NotZero(t, report.RunID)
	return report
}

func TestRun_Resume_SkipsFinishedRecordsAndFinishesTheRest(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, threeConferences())
	first := interruptedRun(t, tx, repo)
	require.Len(t, loadEvents(t, tx, "AAA"), 1)
	require.Empty(t, loadEvents(t, tx, "CCC"))
	var status string
	require.NoError(t, tx.Raw(`SELECT status FROM import_runs WHERE id = ?`, first.RunID).Scan(&status).Error)
	require.Equal(t, "failed", status)

	var auditBefore int64
	require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM audit_logs`).Scan(&auditBefore).Error)

	report, err := applyWith(t, context.Background(), tx, repo, threePlacesGeo, first.RunID)

	require.NoError(t, err)
	assert.Equal(t, first.RunID, report.RunID, "a resume continues the same run")
	// Finished records keep the outcome they had; reprocessing them would say "unchanged".
	assert.Equal(t, 3, report.Created)
	assert.Equal(t, 0, report.Unchanged)
	assert.Equal(t, 3, report.Discovered)
	assert.Len(t, loadEvents(t, tx, "CCC"), 1)
	assert.Len(t, loadEvents(t, tx, "AAA"), 1, "no duplicate Event")
	var auditAfter int64
	require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM audit_logs`).Scan(&auditAfter).Error)
	assert.Greater(t, auditAfter, auditBefore)
	require.NoError(t, tx.Raw(`SELECT status FROM import_runs WHERE id = ?`, first.RunID).Scan(&status).Error)
	assert.Equal(t, "succeeded", status)
}

func TestRun_Resume_RefusesWhatCannotBeResumed(t *testing.T) {
	tx := beginTx(t)
	interrupted := interruptedRunOn(t, tx, newFixtureRepo(t, threeConferences()))
	repo := newFixtureRepo(t, conference("ZZZ", lisbonDates, "Rio de Janeiro, Brazil"))
	done, err := applyWith(t, context.Background(), tx, repo, threePlacesGeo, 0)
	require.NoError(t, err)

	t.Run("a run that already succeeded", func(t *testing.T) {
		_, err := applyWith(t, context.Background(), tx, repo, threePlacesGeo, done.RunID)
		require.ErrorContains(t, err, "cannot resume")
	})
	t.Run("a run that does not exist", func(t *testing.T) {
		_, err := applyWith(t, context.Background(), tx, repo, threePlacesGeo, 987654)
		require.ErrorContains(t, err, "cannot resume")
	})
	t.Run("when upstream moved to another commit", func(t *testing.T) {
		moved := newFixtureRepo(t, threeConferences()+conference("DDD", lisbonDates, "Lisbon, Portugal"))
		_, err := applyWith(t, context.Background(), tx, moved, threePlacesGeo, interrupted)
		require.ErrorContains(t, err, "upstream")
	})
	t.Run("in dry-run mode", func(t *testing.T) {
		_, err := importer.Run(context.Background(), tx, importer.Deps{Source: importer.NewSEDeadlines(repo, "main"), Geocoder: threePlacesGeo},
			importer.Options{Mode: importer.ModeDryRun, Limits: importer.DefaultLimits(), ResumeRunID: interrupted})
		require.ErrorContains(t, err, "cannot resume")
	})
}

func interruptedRunOn(t *testing.T, tx *gorm.DB, repo string) uint {
	t.Helper()
	return interruptedRun(t, tx, repo).RunID
}
