package importer_test

// Ticket #17: a transient database error while writing a record is retried with
// bounded backoff; a deterministic one is not, and fails only that record.

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/yuryalencar/research-events/internal/importer"
)

// failEventInserts makes the first `times` inserts into the events table fail with err
// and counts every insert attempt.
func failEventInserts(t *testing.T, err error, times int) (*gorm.DB, *int) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5433/research_events_test?sslmode=disable"
	}
	db, openErr := gorm.Open(postgres.Open(url), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, openErr)
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	attempts := 0
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("fail:events", func(tx *gorm.DB) {
		if tx.Statement.Table != "events" {
			return
		}
		attempts++
		if attempts <= times {
			_ = tx.AddError(err)
		}
	}))
	tx := db.Begin()
	require.NoError(t, tx.Error)
	t.Cleanup(func() { tx.Rollback() })
	return tx, &attempts
}

var lastRepo string // the fixture repo of the latest applyRetrying call, for a follow-up resume

func applyRetrying(t *testing.T, tx *gorm.DB) (importer.Report, error) {
	t.Helper()
	repo := newFixtureRepo(t, conference("AAA", lisbonDates, "Rio de Janeiro, Brazil"))
	lastRepo = repo
	return importer.Run(context.Background(), tx, importer.Deps{
		Source: importer.NewSEDeadlines(repo, "main"), Geocoder: threePlacesGeo,
	}, importer.Options{Mode: importer.ModeApply, Limits: importer.DefaultLimits(),
		Retry: importer.RetryPolicy{Attempts: 3, Backoff: time.Millisecond}})
}

func TestRun_Apply_RetriesATransientDatabaseErrorAndCreatesTheEvent(t *testing.T) {
	tx, attempts := failEventInserts(t, &pgconn.PgError{Code: "40001"}, 2)

	report, err := applyRetrying(t, tx)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Created)
	assert.Zero(t, report.Failed)
	assert.Equal(t, 3, *attempts)
	assert.Len(t, loadEvents(t, tx, "AAA"), 1)
}

func TestRun_Apply_FailsTheRunWhenATransientDatabaseErrorOutlastsTheRetries(t *testing.T) {
	// Acceptance: an infrastructure failure exits non-zero.
	tx, attempts := failEventInserts(t, &pgconn.PgError{Code: "08006"}, 100)

	report, err := applyRetrying(t, tx)

	require.Error(t, err)
	assert.Equal(t, 3, *attempts, "bounded: exactly the policy's attempts")
	var status string
	require.NoError(t, tx.Raw(`SELECT status FROM import_runs WHERE id = ?`, report.RunID).Scan(&status).Error)
	assert.Equal(t, "failed", status)
}

func TestRun_Apply_DoesNotRetryADeterministicDatabaseErrorAndOnlyFailsThatRecord(t *testing.T) {
	// Acceptance: deterministic errors are not retried, and one bad record never fails the run.
	tx, attempts := failEventInserts(t, &pgconn.PgError{Code: "23514"}, 100)

	report, err := applyRetrying(t, tx)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Failed)
	assert.Equal(t, 1, *attempts)
	assert.Empty(t, loadEvents(t, tx, "AAA"))
}

func TestRun_Apply_ResumeRetriesTheRecordsAPreviousRunFailed(t *testing.T) {
	// A run that ended with only per-record failures counts as succeeded, yet its failed
	// records must be retryable without repeating the finished ones.
	tx, _ := failEventInserts(t, &pgconn.PgError{Code: "23514"}, 1)
	first, err := applyRetrying(t, tx)
	require.NoError(t, err)
	require.Equal(t, 1, first.Failed)

	resumed, err := importer.Run(context.Background(), tx, importer.Deps{
		Source: importer.NewSEDeadlines(lastRepo, "main"), Geocoder: threePlacesGeo,
	}, importer.Options{Mode: importer.ModeApply, Limits: importer.DefaultLimits(), ResumeRunID: first.RunID})

	require.NoError(t, err)
	assert.Equal(t, first.RunID, resumed.RunID)
	assert.Equal(t, 1, resumed.Created)
	assert.Zero(t, resumed.Failed)
	assert.Len(t, loadEvents(t, tx, "AAA"), 1)
}

func TestRun_Apply_RetriesATransientErrorWhileLoadingTheSourceTopics(t *testing.T) {
	tx, attempts := failTopicReads(t, &pgconn.PgError{Code: "40001"}, 1)

	report, err := applyRetrying(t, tx)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Created)
	assert.Greater(t, *attempts, 1)
}

// failTopicReads makes the first `times` reads of the topics table fail with err.
func failTopicReads(t *testing.T, err error, times int) (*gorm.DB, *int) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5433/research_events_test?sslmode=disable"
	}
	db, openErr := gorm.Open(postgres.Open(url), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, openErr)
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	reads := 0
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("fail:topics", func(tx *gorm.DB) {
		if tx.Statement.Table != "topics" {
			return
		}
		reads++
		if reads <= times {
			_ = tx.AddError(err)
		}
	}))
	tx := db.Begin()
	require.NoError(t, tx.Error)
	t.Cleanup(func() { tx.Rollback() })
	return tx, &reads
}
