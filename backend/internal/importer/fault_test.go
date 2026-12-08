package importer_test

// Fault injection: the importer writes through many small statements, and every one
// of them can fail on its own (a dropped connection, a lock timeout, a full disk).
// A sweep runs the same scenario again and again, making the Nth statement fail on
// run N, until a run finishes without ever reaching its failure point. That walks
// every "if err != nil { return err }" branch once, without a hand-written test per
// branch, and checks the importer neither panics nor leaves partial state behind
// (each attempt is rolled back to a savepoint, so the next one starts clean).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/yuryalencar/research-events/internal/importer"
)

var errInjected = errors.New("injected database failure")

// faultInjector counts the statements GORM runs and fails the failAt-th one.
type faultInjector struct {
	calls, failAt int
	paused        bool // setup and bookkeeping statements are neither counted nor failed
}

func (f *faultInjector) hook(tx *gorm.DB) {
	if f.paused {
		return
	}
	f.calls++
	if f.calls == f.failAt {
		_ = tx.AddError(errInjected)
	}
}

// newFaultDB opens its own connection pool, because callbacks are registered on the
// pool and must not leak into the other tests' shared testDB.
func newFaultDB(t *testing.T) (*gorm.DB, *faultInjector) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5433/research_events_test?sslmode=disable"
	}
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { sqlDB.Close() })

	f := &faultInjector{}
	cb := db.Callback()
	require.NoError(t, cb.Create().Before("gorm:create").Register("fault:create", f.hook))
	require.NoError(t, cb.Query().Before("gorm:query").Register("fault:query", f.hook))
	require.NoError(t, cb.Update().Before("gorm:update").Register("fault:update", f.hook))
	require.NoError(t, cb.Delete().Before("gorm:delete").Register("fault:delete", f.hook))
	require.NoError(t, cb.Raw().Before("gorm:raw").Register("fault:raw", f.hook))
	return db, f
}

// sweep runs scenario once per statement it executes, failing a different one each time.
func (f *faultInjector) sweep(t *testing.T, tx *gorm.DB, scenario func()) int {
	t.Helper()
	for failAt := 1; failAt < 3000; failAt++ {
		f.paused = true
		require.NoError(t, tx.SavePoint("sweep").Error)
		f.paused, f.calls, f.failAt = false, 0, failAt

		scenario()

		reached := f.calls >= failAt
		f.paused, f.failAt = true, 0
		require.NoError(t, tx.RollbackTo("sweep").Error)
		f.paused = false
		if !reached {
			return failAt - 1 // the number of statements the scenario runs
		}
	}
	t.Fatal("the scenario never finished without hitting an injected failure")
	return 0
}

func (f *faultInjector) quietly(fn func()) {
	f.paused = true
	defer func() { f.paused = false }()
	fn()
}

// --- Scenario data ---

// conf renders one upstream conference. The link is part of the record's identity.
func conf(name, link, date, place string, deadlines ...string) string {
	quoted := make([]string, 0, len(deadlines))
	for _, d := range deadlines {
		quoted = append(quoted, fmt.Sprintf("%q", d))
	}
	return fmt.Sprintf(`
- name: %s
  description: %s full name
  year: 2026
  link: %s
  date: %s
  place: %s
  tags: [CO]
  deadline: [%s]
`, name, name, link, date, place, strings.Join(quoted, ", "))
}

var lisbonLocation = importer.Location{Latitude: 38.7, Longitude: -9.1, Precision: importer.PrecisionCity, Provider: "fake"}

var sweepGeo = fakeGeocoder{known: map[string]importer.Location{
	"Rio de Janeiro, Brazil": rioLocation,
	"Lisbon, Portugal":       lisbonLocation,
}}

const (
	rioPlace    = "Rio de Janeiro, Brazil"
	lisbonPlace = "Lisbon, Portugal"
	aprilDates  = "April 12-18, 2026"
)

func upstreamFirst() string {
	return conf("ICSE", "https://example.org/icse", aprilDates, rioPlace, "2025-07-18 23:59", "2025-08-18 23:59") +
		conf("FSE", "https://example.org/fse", aprilDates, rioPlace, "2025-07-18 23:59") +
		conf("GONE", "https://example.org/gone", aprilDates, rioPlace, "2025-07-18 23:59") +
		conf("GHOST", "https://example.org/ghost", aprilDates, rioPlace, "2025-07-18 23:59") +
		conf("OLD", "https://example.org/old1", aprilDates, rioPlace, "2025-07-18 23:59") +
		conf("HELD", "https://example.org/held", aprilDates, "Atlantis, Nowhere", "2025-07-18 23:59") +
		deadlineCases("2025-07-18 23:59", "2025-08-18 23:59", true)
}

// deadlineCases are three Events whose deadlines change in the second run in the three
// unambiguous ways: one is added, one is swapped for another (superseded), one is dropped.
// first=true renders the first run, false the second and third.
func deadlineCases(d1, d2 string, first bool) string {
	if first {
		return conf("ADDS", "https://example.org/adds", aprilDates, rioPlace, d1) +
			conf("SWAPS", "https://example.org/swaps", aprilDates, rioPlace, d1) +
			conf("DROPS", "https://example.org/drops", aprilDates, rioPlace, d1, d2)
	}
	return conf("ADDS", "https://example.org/adds", aprilDates, rioPlace, d1, d2) +
		conf("SWAPS", "https://example.org/swaps", aprilDates, rioPlace, d2) +
		conf("DROPS", "https://example.org/drops", aprilDates, rioPlace, d1)
}

// upstreamSecond changes ICSE (dates, place and deadlines, while an admin also edited
// its city), drops FSE and GONE, adds ASE, repeats a manual Event's name (GHOST),
// moves OLD to a new URL and keeps HELD held.
func upstreamSecond() string {
	return conf("ICSE", "https://example.org/icse", "April 13-19, 2026", lisbonPlace, "2025-07-20 23:59", "2025-09-01 23:59", "2025-10-01 23:59") +
		conf("GHOST", "https://example.org/ghost", aprilDates, rioPlace, "2025-07-18 23:59") +
		conf("OLD", "https://example.org/old2", aprilDates, rioPlace, "2025-07-18 23:59") +
		conf("HELD", "https://example.org/held", aprilDates, "Atlantis, Nowhere", "2025-07-18 23:59") +
		conf("ASE", "https://example.org/ase?edition=2026", aprilDates, lisbonPlace, "2025-07-18 23:59") +
		deadlineCases("2025-07-18 23:59", "2025-08-18 23:59", false)
}

// upstreamThird brings FSE back (a missing record reappears), keeps GONE absent
// (still missing, listed again, nothing written) and drops ASE (newly missing).
func upstreamThird() string {
	return conf("ICSE", "https://example.org/icse", "April 13-19, 2026", lisbonPlace, "2025-07-20 23:59", "2025-09-01 23:59", "2025-10-01 23:59") +
		conf("FSE", "https://example.org/fse", aprilDates, rioPlace, "2025-07-18 23:59") +
		conf("GHOST", "https://example.org/ghost", aprilDates, rioPlace, "2025-07-18 23:59") +
		conf("OLD", "https://example.org/old2", aprilDates, rioPlace, "2025-07-18 23:59") +
		conf("HELD", "https://example.org/held", aprilDates, "Atlantis, Nowhere", "2025-07-18 23:59") +
		deadlineCases("2025-07-18 23:59", "2025-08-18 23:59", false)
}

// --- The sweeps ---

func TestRun_Apply_SurvivesAFailureOfAnySingleStatement(t *testing.T) {
	db, f := newFaultDB(t)
	tx := db.Begin()
	require.NoError(t, tx.Error)
	t.Cleanup(func() { tx.Rollback() })

	repo := newFixtureRepo(t, upstreamFirst())
	f.quietly(func() {
		_, err := runApply(t, tx, repo, sweepGeo)
		require.NoError(t, err)
		// An admin edits ICSE's city (a conflict with upstream's change), and GHOST
		// becomes a manual Event: no Source owns it and it has no provenance.
		require.NoError(t, tx.Exec(`UPDATE events SET city = 'Porto' WHERE name = 'ICSE'`).Error)
		require.NoError(t, tx.Exec(`DELETE FROM import_records WHERE event_id IN (SELECT id FROM events WHERE name = 'GHOST')`).Error)
		require.NoError(t, tx.Exec(`UPDATE events SET source_id = NULL WHERE name = 'GHOST'`).Error)
		rewriteUpstream(t, repo, upstreamSecond())
	})

	t.Run("apply run", func(t *testing.T) {
		statements := f.sweep(t, tx, func() { _, _ = runApply(t, tx, repo, sweepGeo) })
		assert.Greater(t, statements, 50, "the scenario should exercise the whole write path")
	})
	t.Run("dry run", func(t *testing.T) {
		f.sweep(t, tx, func() { _, _ = runDry(t, tx, repo, sweepGeo, importer.DefaultLimits()) })
	})

	// Apply the second run for real, then sweep what an admin does with its results.
	f.quietly(func() {
		report, err := runApply(t, tx, repo, sweepGeo)
		require.NoError(t, err)
		require.Equal(t, 3, report.Missing, "FSE and GONE are gone upstream, and OLD's first URL is no longer an upstream key")
		require.Contains(t, report.Text(), "conflicts kept for review: city", "ICSE's city changed on both sides")
	})

	t.Run("approving a URL-change match", func(t *testing.T) {
		var reviewID, adminID uint
		f.quietly(func() {
			require.NoError(t, tx.Raw(`SELECT id FROM import_reviews WHERE kind = 'url_change' AND resolved_at IS NULL`).Scan(&reviewID).Error)
			require.NoError(t, tx.Raw(`SELECT system_user_id FROM sources WHERE key = 'se-deadlines'`).Scan(&adminID).Error)
			require.NotZero(t, reviewID)
		})
		store := importer.NewReviewStore(tx)
		f.sweep(t, tx, func() { _ = store.ApproveMatch(context.Background(), reviewID, adminID) })
	})
	t.Run("listing open reviews and missing Events", func(t *testing.T) {
		store := importer.NewReviewStore(tx)
		f.sweep(t, tx, func() {
			_, _ = store.ListOpen(context.Background())
			_, _ = store.ListMissing(context.Background())
		})
	})

	t.Run("a later run where records come back, stay missing or go missing", func(t *testing.T) {
		f.quietly(func() { rewriteUpstream(t, repo, upstreamThird()) })
		f.sweep(t, tx, func() { _, _ = runApply(t, tx, repo, sweepGeo) })
	})
}

// newNominatimURL serves h on a local test server and returns its address.
func newNominatimURL(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}
