package importer_test

// Seam 1 from the importer spec (#1): the run entry point, driven by a local
// fixture Git repository, a fake geocoder and the real test Postgres.
// Every test rolls its transaction back, so the test database stays clean.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/yuryalencar/research-events/internal/importer"
)

var testDB *gorm.DB

func TestMain(m *testing.M) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5433/research_events_test?sslmode=disable"
	}
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		fmt.Fprintf(os.Stderr, "importer tests: cannot connect to %q: %v\n", url, err)
		os.Exit(1)
	}
	sqlDB, _ := db.DB()
	_, filename, _, _ := runtime.Caller(0)
	goose.SetLogger(goose.NopLogger())
	if err := goose.Up(sqlDB, filepath.Join(filepath.Dir(filename), "../../migrations")); err != nil {
		fmt.Fprintf(os.Stderr, "importer tests: migration failed: %v\n", err)
		os.Exit(1)
	}
	testDB = db
	os.Exit(m.Run())
}

func beginTx(t *testing.T) *gorm.DB {
	t.Helper()
	tx := testDB.Begin()
	require.NoError(t, tx.Error)
	t.Cleanup(func() { tx.Rollback() })
	return tx
}

// --- Fixture helpers ---

const typesYAML = `
- tag: CO
  name: Conference
- tag: JO
  name: Journal
- tag: WS
  name: Workshop
`

const cleanConference = `
- name: ICSE
  description: International Conference on Software Engineering
  year: 2026
  link: https://conf.researchr.org/home/icse-2026
  date: April 12-18, 2026
  place: Rio de Janeiro, Brazil
  tags: [CO]
  note: Abstract due a week earlier
  deadline: ["2025-07-18 23:59"]
`

const journalRow = `
- name: TOSEM
  description: ACM Transactions on Software Engineering and Methodology
  year: 2026
  link: https://dl.acm.org/journal/tosem
  tags: [JO]
`

const malformedRow = `
- description: A row with no name
  year: 2026
  tags: [CO]
`

// newFixtureRepo creates a local Git repository holding the given
// conferences.yml, standing in for the upstream Source.
func newFixtureRepo(t *testing.T, conferences string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "_data", "conferences.yml"), conferences)
	writeFile(t, filepath.Join(dir, "_data", "types.yml"), typesYAML)
	commitAll(t, dir)
	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func commitAll(t *testing.T, dir string) string {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		git(t, dir, "init")
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-m", "fixture")
	return git(t, dir, "rev-parse", "HEAD")
}

// fakeGeocoder resolves a fixed set of places (keyed by normalised query),
// fails for others, and counts the calls it receives.
type fakeGeocoder struct {
	known map[string]importer.Location
	errs  map[string]error
	calls *int
}

func (f fakeGeocoder) Geocode(_ context.Context, place importer.Place) (importer.Location, error) {
	if f.calls != nil {
		*f.calls++
	}
	if err, ok := f.errs[place.Query()]; ok {
		return importer.Location{}, err
	}
	if loc, ok := f.known[place.Query()]; ok {
		return loc, nil
	}
	return importer.Location{}, importer.ErrPlaceNotFound
}

var rioLocation = importer.Location{Latitude: -22.9, Longitude: -43.2, Precision: importer.PrecisionCity, Provider: "fake"}

var rio = fakeGeocoder{known: map[string]importer.Location{"Rio de Janeiro, Brazil": rioLocation}}

func runDry(t *testing.T, tx *gorm.DB, repo string, geo importer.Geocoder, limits importer.Limits) (importer.Report, error) {
	t.Helper()
	return importer.Run(context.Background(), tx, importer.Deps{
		Source:   importer.NewSEDeadlines(repo, "main"),
		Geocoder: geo,
	}, importer.Options{Mode: importer.ModeDryRun, Limits: limits})
}

func count(t *testing.T, tx *gorm.DB, table string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, tx.Table(table).Count(&n).Error)
	return n
}

// --- Tests ---

func TestRun_DryRun_ReportsCleanConferenceWithoutWritingEvents(t *testing.T) {
	// Acceptance: run creates a run record and a report; dry run performs no Event or Deadline writes.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	sha := git(t, repo, "rev-parse", "HEAD")
	events, deadlines := count(t, tx, "events"), count(t, tx, "deadlines")

	report, err := runDry(t, tx, repo, rio, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, "se-deadlines", report.Source)
	assert.Equal(t, sha, report.Commit)
	assert.Equal(t, importer.ModeDryRun, report.Mode)
	assert.Equal(t, 1, report.Discovered)
	assert.Equal(t, 1, report.Created) // would be created
	assert.Equal(t, 0, report.HeldForReview)
	assert.Equal(t, 0, report.Failed)
	assert.Equal(t, events, count(t, tx, "events"))
	assert.Equal(t, deadlines, count(t, tx, "deadlines"))

	// The report is stored with the run record, in machine-readable form.
	var stored struct {
		Status string
		Commit string
		Report string
	}
	require.NoError(t, tx.Raw(`SELECT status, commit_sha AS commit, report::text AS report FROM import_runs WHERE id = ?`, report.RunID).Scan(&stored).Error)
	assert.Equal(t, "succeeded", stored.Status)
	assert.Equal(t, sha, stored.Commit)
	var decoded importer.Report
	require.NoError(t, json.Unmarshal([]byte(stored.Report), &decoded))
	assert.Equal(t, 1, decoded.Discovered)
	assert.Equal(t, 1, decoded.Created)

	assert.Contains(t, report.Text(), "ICSE")
}

func TestRun_SkipsJournalsAndReportsMalformedRowWithoutFailingRun(t *testing.T) {
	// Acceptance: a malformed record is reported without failing the run; journals are skipped and counted.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference+journalRow+malformedRow)

	report, err := runDry(t, tx, repo, rio, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, 3, report.Discovered)
	assert.Equal(t, 1, report.Created)
	assert.Equal(t, 1, report.Skipped)
	assert.Equal(t, 1, report.Failed)
}

func TestRun_HoldsConferenceWithUnresolvedLocationForReview(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)

	report, err := runDry(t, tx, repo, fakeGeocoder{}, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, 1, report.HeldForReview)
	require.Len(t, report.Records, 1)
	assert.Contains(t, report.Records[0].Reason, "location")
}

func TestRun_SourceWideFailureReturnsErrorAndMarksRunFailed(t *testing.T) {
	// Acceptance: source-wide failure exits non-zero (Run returns an error).
	tx := beginTx(t)

	report, err := runDry(t, tx, filepath.Join(t.TempDir(), "missing"), rio, importer.DefaultLimits())

	require.Error(t, err)
	var status string
	require.NoError(t, tx.Raw(`SELECT status FROM import_runs WHERE id = ?`, report.RunID).Scan(&status).Error)
	assert.Equal(t, "failed", status)
}

func TestRun_RemovesTemporaryCloneOnSuccessAndOnError(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)

	_, err := runDry(t, tx, repo, rio, importer.DefaultLimits())
	require.NoError(t, err)
	_, err = runDry(t, tx, repo+"-missing", rio, importer.DefaultLimits())
	require.Error(t, err)

	entries, err := os.ReadDir(tmp)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestRun_RejectsDataFileThatIsASymlink(t *testing.T) {
	// Acceptance: only the expected data files are read; nothing outside the clone is followed.
	tx := beginTx(t)
	secret := filepath.Join(t.TempDir(), "secret.yml")
	writeFile(t, secret, cleanConference)
	repo := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repo, "_data"), 0o755))
	require.NoError(t, os.Symlink(secret, filepath.Join(repo, "_data", "conferences.yml")))
	writeFile(t, filepath.Join(repo, "_data", "types.yml"), typesYAML)
	commitAll(t, repo)

	_, err := runDry(t, tx, repo, rio, importer.DefaultLimits())

	require.Error(t, err)
}

func TestRun_EnforcesInputLimits(t *testing.T) {
	// Acceptance: input size and record-count limits and clone timeout are enforced.
	repo := newFixtureRepo(t, cleanConference+journalRow)

	t.Run("record count", func(t *testing.T) {
		limits := importer.DefaultLimits()
		limits.MaxRecords = 1
		_, err := runDry(t, beginTx(t), repo, rio, limits)
		require.Error(t, err)
	})
	t.Run("file size", func(t *testing.T) {
		limits := importer.DefaultLimits()
		limits.MaxFileBytes = 10
		_, err := runDry(t, beginTx(t), repo, rio, limits)
		require.Error(t, err)
	})
	t.Run("clone timeout", func(t *testing.T) {
		limits := importer.DefaultLimits()
		limits.CloneTimeout = time.Nanosecond
		_, err := runDry(t, beginTx(t), repo, rio, limits)
		require.Error(t, err)
	})
}

func TestRun_ApplyModeIsNotYetSupported(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)

	_, err := importer.Run(context.Background(), tx, importer.Deps{
		Source: importer.NewSEDeadlines(repo, "main"), Geocoder: rio,
	}, importer.Options{Mode: importer.ModeApply, Limits: importer.DefaultLimits()})

	require.Error(t, err)
}

// --- Dates, places and geocoding (#6) ---

// conference builds one upstream row for the date/place tests.
func conference(name, date, place string) string {
	return fmt.Sprintf(`
- name: %s
  description: %s full name
  year: 2026
  link: https://example.org/%s
  date: %s
  place: %s
  tags: [CO]
  deadline: ["2025-07-18 23:59"]
`, name, name, strings.ToLower(name), date, place)
}

func TestRun_ReportsParsedDatesAndNormalisedPlaceWithCoordinates(t *testing.T) {
	// Acceptance: the dry-run report shows start/end dates, normalised place and coordinates.
	tx := beginTx(t)
	repo := newFixtureRepo(t, conference("ICSE", "April 12-18, 2026 (co-located with FSE 2026)", "Rio de Janeiro, Brazil"))

	report, err := runDry(t, tx, repo, rio, importer.DefaultLimits())

	require.NoError(t, err)
	require.Len(t, report.Records, 1)
	rec := report.Records[0]
	assert.Equal(t, importer.OutcomeCreated, rec.Outcome)
	assert.Equal(t, "2026-04-12", rec.StartDate)
	assert.Equal(t, "2026-04-18", rec.EndDate)
	assert.Equal(t, "co-located with FSE 2026", rec.DateSuffix)
	assert.Equal(t, "Rio de Janeiro", rec.City)
	assert.Equal(t, "Brazil", rec.Country)
	assert.InDelta(t, -22.9, rec.Latitude, 0.001)
	assert.InDelta(t, -43.2, rec.Longitude, 0.001)
	assert.Contains(t, report.Text(), "2026-04-12")
}

func TestRun_HoldsRecordsWithUnusableDatesWithAnExplicitReason(t *testing.T) {
	// Acceptance: TBD, missing, unrecognised dates and year mismatches produce a review reason.
	tests := []struct{ name, date, reason string }{
		{"TBD", "TBD", "TBD"},
		{"missing", "''", "missing"},
		{"unrecognised", "soon-ish", "unrecognised"},
		{"year mismatch", "April 12-18, 2027", "year mismatch"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tx := beginTx(t)
			repo := newFixtureRepo(t, conference("ICSE", tc.date, "Rio de Janeiro, Brazil"))

			report, err := runDry(t, tx, repo, rio, importer.DefaultLimits())

			require.NoError(t, err)
			assert.Equal(t, 1, report.HeldForReview)
			assert.Equal(t, 0, report.Created)
			assert.Contains(t, report.Records[0].Reason, tc.reason)
		})
	}
}

func TestRun_HoldsAmbiguousOrIncompletePlacesWithoutCallingTheGeocoder(t *testing.T) {
	// Acceptance: ambiguous or incomplete places are flagged.
	tx := beginTx(t)
	calls := 0
	geo := fakeGeocoder{known: rio.known, calls: &calls}
	repo := newFixtureRepo(t, conference("A", "April 12-18, 2026", "Rio de Janeiro")+conference("B", "April 12-18, 2026", "Online"))

	report, err := runDry(t, tx, repo, geo, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, 2, report.HeldForReview)
	assert.Contains(t, report.Records[0].Reason, "country")
	assert.Contains(t, report.Records[1].Reason, "online")
	assert.Equal(t, 0, calls)
}

func TestRun_SecondRunServesThePlaceFromTheCacheWithoutCallingTheProvider(t *testing.T) {
	// Acceptance: a cache hit avoids a provider call.
	tx := beginTx(t)
	calls := 0
	geo := fakeGeocoder{known: rio.known, calls: &calls}
	repo := newFixtureRepo(t, conference("ICSE", "April 12-18, 2026", "Rio de Janeiro, Brazil"))

	first, err := runDry(t, tx, repo, geo, importer.DefaultLimits())
	require.NoError(t, err)
	second, err := runDry(t, tx, repo, geo, importer.DefaultLimits())
	require.NoError(t, err)

	assert.Equal(t, 1, calls)
	assert.Equal(t, importer.GeocodeStats{ProviderCalls: 1}, first.Geocoder)
	assert.Equal(t, importer.GeocodeStats{CacheHits: 1}, second.Geocoder)
	assert.Equal(t, 1, second.Created)
	assert.InDelta(t, -22.9, second.Records[0].Latitude, 0.001)
}

func TestRun_CacheKeyIgnoresCaseAndSpacing(t *testing.T) {
	tx := beginTx(t)
	calls := 0
	geo := fakeGeocoder{known: rio.known, calls: &calls}
	repo := newFixtureRepo(t, conference("A", "April 12-18, 2026", "Rio de Janeiro, Brazil")+conference("B", "April 12-18, 2026", "rio  de janeiro ,BRAZIL"))

	// The second row normalises to "rio de janeiro, BRAZIL": same cache key, but the
	// provider only knows the canonical spelling, so what matters is the single call.
	_, err := runDry(t, tx, repo, geo, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, 1, calls)
}

func TestRun_ProviderFailureStagesTheRecordAndTheRunContinues(t *testing.T) {
	// Acceptance: a provider failure stages the record and the run continues.
	tx := beginTx(t)
	geo := fakeGeocoder{
		known: rio.known,
		errs:  map[string]error{"Lisbon, Portugal": fmt.Errorf("provider returned 503")},
	}
	repo := newFixtureRepo(t, conference("A", "April 12-18, 2026", "Lisbon, Portugal")+conference("B", "April 12-18, 2026", "Rio de Janeiro, Brazil"))

	report, err := runDry(t, tx, repo, geo, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, 1, report.HeldForReview)
	assert.Equal(t, 1, report.Created)
	assert.Contains(t, report.Records[0].Reason, "geocoder")
	assert.Equal(t, 1, report.Geocoder.Failures)
}

func TestRun_FlagsCoarseAndAmbiguousGeocodingResultsForReview(t *testing.T) {
	// Acceptance: confident means city-level or better; coarser results are flagged.
	tx := beginTx(t)
	geo := fakeGeocoder{
		known: map[string]importer.Location{"Paris, France": {Latitude: 46, Longitude: 2, Precision: importer.PrecisionCountry}},
		errs:  map[string]error{"Springfield, United States": importer.ErrAmbiguousPlace},
	}
	repo := newFixtureRepo(t, conference("A", "April 12-18, 2026", "Paris, France")+conference("B", "April 12-18, 2026", "Springfield, United States"))

	report, err := runDry(t, tx, repo, geo, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, 2, report.HeldForReview)
	assert.Contains(t, report.Records[0].Reason, "city level")
	assert.Contains(t, report.Records[1].Reason, "ambiguous")
	assert.Equal(t, 1, report.Geocoder.Ambiguous)
}

func TestRun_WithoutAProviderOnlyTheCacheIsUsed(t *testing.T) {
	// Spec: dry run geocodes only from cache unless explicitly enabled.
	tx := beginTx(t)
	repo := newFixtureRepo(t, conference("ICSE", "April 12-18, 2026", "Rio de Janeiro, Brazil"))

	cold, err := runDry(t, tx, repo, nil, importer.DefaultLimits())
	require.NoError(t, err)
	_, err = runDry(t, tx, repo, rio, importer.DefaultLimits()) // explicit geocoding fills the cache
	require.NoError(t, err)
	warm, err := runDry(t, tx, repo, nil, importer.DefaultLimits())
	require.NoError(t, err)

	assert.Equal(t, 1, cold.HeldForReview)
	assert.Contains(t, cold.Records[0].Reason, "not in the cache")
	assert.Equal(t, 1, warm.Created)
}

func TestRun_CancelledContextFailsTheRunInsteadOfStagingEveryRecord(t *testing.T) {
	// Spec: whole-run failures are non-zero; only individual record failures are staged.
	tx := beginTx(t)
	repo := newFixtureRepo(t, conference("A", "April 12-18, 2026", "Lisbon, Portugal")+conference("B", "April 12-18, 2026", "Rio de Janeiro, Brazil"))
	ctx, cancel := context.WithCancel(context.Background())
	geo := fakeGeocoder{errs: map[string]error{"Lisbon, Portugal": context.Canceled}}
	cancelling := cancelOnCall{inner: geo, cancel: cancel}

	report, err := importer.Run(ctx, tx, importer.Deps{
		Source: importer.NewSEDeadlines(repo, "main"), Geocoder: cancelling,
	}, importer.Options{Mode: importer.ModeDryRun, Limits: importer.DefaultLimits()})

	require.Error(t, err)
	assert.Equal(t, 0, report.Created+report.HeldForReview) // nothing after the cancellation was staged
}

type cancelOnCall struct {
	inner  importer.Geocoder
	cancel context.CancelFunc
}

func (c cancelOnCall) Geocode(ctx context.Context, p importer.Place) (importer.Location, error) {
	c.cancel()
	return c.inner.Geocode(ctx, p)
}

func TestRun_NotFoundPlaceIsCachedSoLaterRunsDoNotAskAgain(t *testing.T) {
	// Decision on #6: "not found" answers are cached too, to respect the provider's usage policy.
	tx := beginTx(t)
	calls := 0
	geo := fakeGeocoder{calls: &calls} // knows nothing: every place is not found
	repo := newFixtureRepo(t, conference("ICSE", "April 12-18, 2026", "Atlantis, Nowhere"))

	first, err := runDry(t, tx, repo, geo, importer.DefaultLimits())
	require.NoError(t, err)
	second, err := runDry(t, tx, repo, geo, importer.DefaultLimits())
	require.NoError(t, err)

	assert.Equal(t, 1, calls)
	assert.Equal(t, importer.GeocodeStats{ProviderCalls: 1, NotFound: 1}, first.Geocoder)
	assert.Equal(t, importer.GeocodeStats{CacheHits: 1, NotFound: 1}, second.Geocoder)
	assert.Contains(t, second.Records[0].Reason, "not found")
}

func TestRun_NotFoundCacheEntryExpiresAndIsAskedAgain(t *testing.T) {
	tx := beginTx(t)
	calls := 0
	geo := fakeGeocoder{calls: &calls}
	repo := newFixtureRepo(t, conference("ICSE", "April 12-18, 2026", "Atlantis, Nowhere"))

	_, err := runDry(t, tx, repo, geo, importer.DefaultLimits())
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE geocode_cache SET checked_at = NOW() - INTERVAL '31 days'`).Error)
	_, err = runDry(t, tx, repo, geo, importer.DefaultLimits())
	require.NoError(t, err)

	assert.Equal(t, 2, calls)
}

func TestRun_FoundPlaceNeverExpires(t *testing.T) {
	tx := beginTx(t)
	calls := 0
	geo := fakeGeocoder{known: rio.known, calls: &calls}
	repo := newFixtureRepo(t, conference("ICSE", "April 12-18, 2026", "Rio de Janeiro, Brazil"))

	_, err := runDry(t, tx, repo, geo, importer.DefaultLimits())
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE geocode_cache SET checked_at = NOW() - INTERVAL '400 days'`).Error)
	_, err = runDry(t, tx, repo, geo, importer.DefaultLimits())
	require.NoError(t, err)

	assert.Equal(t, 1, calls)
}
