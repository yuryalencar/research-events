package importer_test

// Ticket #17: admins can read each run's stored report.

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/importer"
)

func TestRunStore_AdminsCanReadEachRunsStoredReport(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, conference("AAA", lisbonDates, "Rio de Janeiro, Brazil")+conference("BAD", "someday", "Rio de Janeiro, Brazil"))
	dry, err := runDry(t, tx, repo, rio, importer.DefaultLimits())
	require.NoError(t, err)
	applied, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	store := importer.NewRunStore(tx)

	t.Run("lists runs newest first with their headline counts", func(t *testing.T) {
		runs, err := store.List(context.Background())
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(runs), 2)
		assert.Equal(t, applied.RunID, runs[0].ID)
		assert.Equal(t, dry.RunID, runs[1].ID)
		assert.Equal(t, "se-deadlines", runs[0].Source)
		assert.Equal(t, importer.ModeApply, runs[0].Mode)
		assert.Equal(t, importer.RunSucceeded, runs[0].Status)
		assert.Equal(t, applied.Commit, runs[0].Commit)
		assert.Equal(t, 1, runs[0].Created)
		assert.Equal(t, 1, runs[0].HeldForReview)
		assert.NotNil(t, runs[0].FinishedAt)
	})
	t.Run("returns the full stored report of one run", func(t *testing.T) {
		run, err := store.Get(context.Background(), applied.RunID)
		require.NoError(t, err)
		assert.Equal(t, applied.RunID, run.ID)
		var report importer.Report
		require.NoError(t, json.Unmarshal(run.Report, &report))
		assert.Equal(t, 1, report.Created)
		assert.Equal(t, "AAA", report.Records[0].Name)
	})
	t.Run("a run that does not exist is not found", func(t *testing.T) {
		_, err := store.Get(context.Background(), 987654)
		require.ErrorIs(t, err, importer.ErrRunNotFound)
	})
}
