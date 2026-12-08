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

// --- Applying clean conferences (#7) ---

func runApply(t *testing.T, tx *gorm.DB, repo string, geo importer.Geocoder) (importer.Report, error) {
	t.Helper()
	return importer.Run(context.Background(), tx, importer.Deps{
		Source:   importer.NewSEDeadlines(repo, "main"),
		Geocoder: geo,
	}, importer.Options{Mode: importer.ModeApply, Limits: importer.DefaultLimits()})
}

type importedRow struct {
	ID         uint
	Name       string
	FullName   string
	Note       string
	Slug       string
	Status     string
	Tier       string
	WebsiteURL string
	City       string
	Country    string
	Year       int
	SourceID   *uint
	CreatedBy  uint
}

func loadEvents(t *testing.T, tx *gorm.DB, name string) []importedRow {
	t.Helper()
	var rows []importedRow
	require.NoError(t, tx.Raw(`SELECT id, name, full_name, note, slug, status, tier, website_url, city, country, year,
		source_id, created_by_id AS created_by FROM events WHERE name = ? ORDER BY id`, name).Scan(&rows).Error)
	return rows
}

func TestRun_Apply_CreatesApprovedImportedEventFromCleanConference(t *testing.T) {
	// Acceptance: a clean conference becomes an approved, publicly visible Event with the imported marker and attribution.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Created)
	rows := loadEvents(t, tx, "ICSE")
	require.Len(t, rows, 1)
	e := rows[0]
	assert.Equal(t, "approved", e.Status)
	assert.Equal(t, "unranked", e.Tier)
	assert.Equal(t, "International Conference on Software Engineering", e.FullName)
	assert.Equal(t, "Abstract due a week earlier", e.Note)
	assert.Equal(t, "https://conf.researchr.org/home/icse-2026", e.WebsiteURL)
	assert.Equal(t, "Rio de Janeiro", e.City)
	assert.Equal(t, "Brazil", e.Country)
	assert.Equal(t, 2026, e.Year)
	assert.Equal(t, "icse-2026", e.Slug)
	require.NotNil(t, e.SourceID, "imported marker")

	var src struct{ Name, URL string }
	require.NoError(t, tx.Raw(`SELECT name, url FROM sources WHERE id = ?`, *e.SourceID).Scan(&src).Error)
	assert.Equal(t, "se-deadlines", src.Name)
	assert.NotEmpty(t, src.URL, "attribution link")

	var topics []string
	require.NoError(t, tx.Raw(`SELECT t.slug FROM event_topics et JOIN topics t ON t.id = et.topic_id WHERE et.event_id = ?`, e.ID).Scan(&topics).Error)
	assert.Equal(t, []string{"software-engineering"}, topics)
}

func TestRun_Apply_AttributesEventAndAuditEntryToTheSourceSystemUser(t *testing.T) {
	// Acceptance: a dedicated non-login system user exists per Source and is the audit actor; every creation writes an audit entry.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)

	_, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	e := loadEvents(t, tx, "ICSE")[0]
	var sys struct {
		ID           uint
		Role         string
		PasswordHash *string
	}
	require.NoError(t, tx.Raw(`SELECT u.id, u.role, u.password_hash FROM users u JOIN sources s ON s.system_user_id = u.id WHERE s.key = 'se-deadlines'`).Scan(&sys).Error)
	require.NotZero(t, sys.ID)
	assert.Nil(t, sys.PasswordHash, "system user cannot log in")
	assert.Equal(t, "contributor", sys.Role, "only admin and moderator can log in")
	assert.Equal(t, sys.ID, e.CreatedBy)

	var audits []struct {
		Action      string
		ChangedByID uint
	}
	require.NoError(t, tx.Raw(`SELECT action, changed_by_id FROM audit_logs WHERE entity_type = 'event' AND entity_id = ?`, e.ID).Scan(&audits).Error)
	require.Len(t, audits, 1)
	assert.Equal(t, "created", audits[0].Action)
	assert.Equal(t, sys.ID, audits[0].ChangedByID)
}

func TestRun_Apply_GivesCollidingSlugsAStableShortSuffix(t *testing.T) {
	// Acceptance: slug collisions get a stable short suffix.
	twin := conference("ICSE", "April 12-18, 2026", "Rio de Janeiro, Brazil")
	twin = strings.Replace(twin, "https://example.org/ICSE", "https://example.org/other-icse", 1)

	slugs := make([]string, 0, 2)
	for i := 0; i < 2; i++ { // two independent runs: same input must give the same suffix
		tx := beginTx(t)
		repo := newFixtureRepo(t, cleanConference+twin)
		_, err := runApply(t, tx, repo, rio)
		require.NoError(t, err)
		rows := loadEvents(t, tx, "ICSE")
		// Roll back now: the open transaction holds a geocode-cache row the next iteration needs.
		require.NoError(t, tx.Rollback().Error)
		require.Len(t, rows, 2)
		assert.Equal(t, "icse-2026", rows[0].Slug)
		assert.NotEqual(t, "icse-2026", rows[1].Slug)
		assert.Regexp(t, `^icse-2026-[0-9a-f]{6}$`, rows[1].Slug)
		slugs = append(slugs, rows[1].Slug)
	}
	assert.Equal(t, slugs[0], slugs[1])
}

func TestRun_Apply_DoesNotCreateHeldConferences(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	before := count(t, tx, "events")

	report, err := runApply(t, tx, repo, fakeGeocoder{})

	require.NoError(t, err)
	assert.Equal(t, 1, report.HeldForReview)
	assert.Equal(t, before, count(t, tx, "events"))
}

func TestRun_Apply_CreatesEachRecordInItsOwnTransaction(t *testing.T) {
	// Acceptance: each record is created in its own transaction.
	// A record whose insert fails is reported as failed and does not stop the others.
	tx := beginTx(t)
	tooLong := strings.Replace(conference("BAD", "April 12-18, 2026", "Rio de Janeiro, Brazil"), "https://example.org/bad", "https://example.org/"+strings.Repeat("x", 2100), 1)
	repo := newFixtureRepo(t, tooLong+cleanConference)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Created)
	assert.Equal(t, 1, report.Failed)
	assert.Empty(t, loadEvents(t, tx, "BAD"))
	assert.Len(t, loadEvents(t, tx, "ICSE"), 1)
	var orphanAudits int64
	require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM audit_logs a WHERE a.entity_type = 'event' AND NOT EXISTS (SELECT 1 FROM events e WHERE e.id = a.entity_id)`).Scan(&orphanAudits).Error)
	assert.Zero(t, orphanAudits)
}

func TestRun_DryRun_StillWritesNoEvents(t *testing.T) {
	tx := beginTx(t)
	before := count(t, tx, "events")
	_, err := runDry(t, tx, newFixtureRepo(t, cleanConference), rio, importer.DefaultLimits())
	require.NoError(t, err)
	assert.Equal(t, before, count(t, tx, "events"))
}

// --- Re-running without duplicates (#7) ---

func TestRun_Apply_SecondRunCreatesNothingAndReportsUnchanged(t *testing.T) {
	// A conference already imported with identical data is recognised by its slug and left alone.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)

	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, 1, report.Unchanged)
	assert.Len(t, loadEvents(t, tx, "ICSE"), 1)
	var audits int64
	require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'event' AND entity_id = ?`, loadEvents(t, tx, "ICSE")[0].ID).Scan(&audits).Error)
	assert.EqualValues(t, 1, audits, "no second audit entry")
}

func TestRun_Apply_SuffixedSlugEventsAreRecognisedOnRerun(t *testing.T) {
	tx := beginTx(t)
	twin := strings.Replace(conference("ICSE", "April 12-18, 2026", "Rio de Janeiro, Brazil"), "https://example.org/icse", "https://example.org/other-icse", 1)
	repo := newFixtureRepo(t, cleanConference+twin)

	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, 2, report.Unchanged)
	assert.Len(t, loadEvents(t, tx, "ICSE"), 2)
}

func TestRun_Apply_SubmissionWithSameSlugIsNotMistakenForTheImportedEvent(t *testing.T) {
	// A public Submission holding the slug is a different Event: the import gets a suffix, then is recognised.
	tx := beginTx(t)
	require.NoError(t, tx.Exec(`INSERT INTO users (name, email) VALUES ('s', 's@example.com')`).Error)
	require.NoError(t, tx.Exec(`INSERT INTO events (name, slug, country, city, latitude, longitude, start_date, end_date, website_url, status, year, created_by_id, last_updated_by_id)
		SELECT 'ICSE', 'icse-2026', 'Brazil', 'Rio', 0, 0, NOW(), NOW(), 'https://x.org', 'pending', 2026, id, id FROM users WHERE email = 's@example.com'`).Error)
	repo := newFixtureRepo(t, cleanConference)

	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Unchanged)
	assert.Len(t, loadEvents(t, tx, "ICSE"), 2)
}

func TestRun_DryRun_ReportsAlreadyImportedConferencesAsUnchanged(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)

	report, err := runDry(t, tx, repo, rio, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, 1, report.Unchanged)
}

// --- Moderation and edits survive re-runs (review of #7) ---

func importedID(t *testing.T, tx *gorm.DB) uint {
	t.Helper()
	rows := loadEvents(t, tx, "ICSE")
	require.Len(t, rows, 1)
	return rows[0].ID
}

func TestRun_Apply_DoesNotRecreateAnImportedEventAnAdminRejected(t *testing.T) {
	// An admin's rejection is a decision: the next run must not publish the event again.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET status = 'rejected' WHERE id = ?`, importedID(t, tx)).Error)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, 1, report.Skipped)
	assert.Contains(t, report.Records[0].Reason, "rejected or removed")
	rows := loadEvents(t, tx, "ICSE")
	require.Len(t, rows, 1)
	assert.Equal(t, "rejected", rows[0].Status)
}

func TestRun_Apply_DoesNotRecreateAnImportedEventThatWasSoftDeleted(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET deleted_at = NOW() WHERE id = ?`, importedID(t, tx)).Error)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, 1, report.Skipped)
	var n int64
	require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM events WHERE name = 'ICSE'`).Scan(&n).Error)
	assert.EqualValues(t, 1, n)
}

func TestRun_AbortsBeforeReadingRecordsWhenTheSourceTopicIsRetired(t *testing.T) {
	// A systemic problem (the Source's Topic is unavailable) is one clear run error,
	// not one failed line per conference. This holds for a dry run too.
	for _, mode := range []importer.Mode{importer.ModeDryRun, importer.ModeApply} {
		t.Run(string(mode), func(t *testing.T) {
			tx := beginTx(t)
			require.NoError(t, tx.Exec(`UPDATE topics SET retired_at = NOW() WHERE slug = 'software-engineering'`).Error)
			before := count(t, tx, "events")

			report, err := importer.Run(context.Background(), tx, importer.Deps{
				Source:   importer.NewSEDeadlines(newFixtureRepo(t, cleanConference), "main"),
				Geocoder: rio,
			}, importer.Options{Mode: mode, Limits: importer.DefaultLimits()})

			require.Error(t, err)
			assert.Contains(t, err.Error(), "software-engineering")
			assert.Equal(t, 0, report.Created+report.Failed)
			assert.Equal(t, before, count(t, tx, "events"))
		})
	}
}

func TestRun_Apply_SecondRunAfterRejectionStillAllowsADifferentConferenceWithTheSameName(t *testing.T) {
	// The rejected event's slug stays reserved only for the same conference (same website);
	// a different conference with that name is a new Event.
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET status = 'rejected' WHERE id = ?`, importedID(t, tx)).Error)

	other := strings.Replace(cleanConference, "https://conf.researchr.org/home/icse-2026", "https://example.org/another-icse", 1)
	report, err := runApply(t, tx, newFixtureRepo(t, other), rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Created)
	assert.Len(t, loadEvents(t, tx, "ICSE"), 2)
}

// --- Topics declared by the Source (#8) ---

// topicSource is an se-deadlines clone that declares other Topics, standing in
// for a future Source. Embedding reuses the parser; only TopicSlugs differs.
type topicSource struct {
	importer.SEDeadlines
	slugs []string
}

func (s topicSource) TopicSlugs() []string { return s.slugs }

func eventTopicSlugs(t *testing.T, tx *gorm.DB, name string) []string {
	t.Helper()
	var slugs []string
	require.NoError(t, tx.Raw(`SELECT t.slug FROM events e JOIN event_topics et ON et.event_id = e.id
		JOIN topics t ON t.id = et.topic_id WHERE e.name = ? ORDER BY t.slug`, name).Scan(&slugs).Error)
	return slugs
}

func TestRun_Apply_GivesEventsTheTopicsDeclaredByADifferentSourceWithoutSchemaChange(t *testing.T) {
	tx := beginTx(t)
	src := topicSource{
		SEDeadlines: importer.NewSEDeadlines(newFixtureRepo(t, cleanConference), "main"),
		slugs:       []string{"computer-science", "software-engineering"},
	}

	report, err := importer.Run(context.Background(), tx, importer.Deps{Source: src, Geocoder: rio},
		importer.Options{Mode: importer.ModeApply, Limits: importer.DefaultLimits()})

	require.NoError(t, err)
	assert.Equal(t, 1, report.Created)
	assert.Equal(t, []string{"computer-science", "software-engineering"}, eventTopicSlugs(t, tx, "ICSE"))
}

func TestRun_Apply_DoesNotStoreUpstreamTagsAsTopics(t *testing.T) {
	// Upstream tags (venue kind CO plus subject-like SE and AI) are never Topics:
	// the Event gets exactly the Source's declared Topic, not one per tag.
	tx := beginTx(t)
	tagged := strings.Replace(cleanConference, "tags: [CO]", "tags: [CO, SE, AI]", 1)
	topicsBefore := count(t, tx, "topics")

	_, err := runApply(t, tx, newFixtureRepo(t, tagged), rio)

	require.NoError(t, err)
	assert.Equal(t, topicsBefore, count(t, tx, "topics"))
	assert.Equal(t, []string{"software-engineering"}, eventTopicSlugs(t, tx, "ICSE"))
}

func TestRun_ReportsAndDoesNotCreateADeclaredTopicThatDoesNotExist(t *testing.T) {
	for _, mode := range []importer.Mode{importer.ModeDryRun, importer.ModeApply} {
		t.Run(string(mode), func(t *testing.T) {
			tx := beginTx(t)
			topicsBefore, eventsBefore := count(t, tx, "topics"), count(t, tx, "events")
			src := topicSource{
				SEDeadlines: importer.NewSEDeadlines(newFixtureRepo(t, cleanConference), "main"),
				slugs:       []string{"software-engineering", "no-such-topic"}, // one valid, one missing
			}

			_, err := importer.Run(context.Background(), tx, importer.Deps{Source: src, Geocoder: rio},
				importer.Options{Mode: mode, Limits: importer.DefaultLimits()})

			require.Error(t, err)
			assert.Contains(t, err.Error(), "no-such-topic")
			assert.Equal(t, topicsBefore, count(t, tx, "topics"))
			assert.Equal(t, eventsBefore, count(t, tx, "events"))
		})
	}
}

// --- Deadlines (#9) ---

// withDeadlines is a clean conference whose deadline list is given verbatim.
func withDeadlines(list string) string {
	return fmt.Sprintf(`
- name: ICSE
  description: International Conference on Software Engineering
  year: 2026
  link: https://conf.researchr.org/home/icse-2026
  date: April 12-18, 2026
  place: Rio de Janeiro, Brazil
  tags: [CO]
  deadline: %s
`, list)
}

type deadlineRow struct {
	ID          uint
	Type        string
	Description string
	Date        string
	Time        *string
	Timezone    *string
	IsActive    bool
	CreatedBy   uint
}

func loadDeadlines(t *testing.T, tx *gorm.DB, eventName string) []deadlineRow {
	t.Helper()
	var rows []deadlineRow
	require.NoError(t, tx.Raw(`SELECT d.id, d.type, d.description, to_char(d.date, 'YYYY-MM-DD') AS date, d.time, d.timezone,
		d.is_active, d.created_by_id AS created_by
		FROM deadlines d JOIN events e ON e.id = d.event_id WHERE e.name = ? ORDER BY d.id`, eventName).Scan(&rows).Error)
	return rows
}

func TestRun_Apply_SplitsDeadlineIntoDateTimeAndAoEAsAPaperDeadline(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)

	_, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	rows := loadDeadlines(t, tx, "ICSE")
	require.Len(t, rows, 1)
	assert.Equal(t, "2025-07-18", rows[0].Date)
	require.NotNil(t, rows[0].Time)
	assert.Equal(t, "23:59", *rows[0].Time)
	require.NotNil(t, rows[0].Timezone)
	assert.Equal(t, "AoE", *rows[0].Timezone)
	assert.Equal(t, "paper", rows[0].Type)
	assert.Equal(t, "Submission deadline", rows[0].Description)
	assert.True(t, rows[0].IsActive)
}

func TestRun_Apply_ImportsMultipleDeadlinesInSourceOrder(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, withDeadlines(`["2025-09-01 12:00", "2025-07-18 23:59"]`))

	_, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	rows := loadDeadlines(t, tx, "ICSE")
	require.Len(t, rows, 2)
	assert.Equal(t, "2025-09-01", rows[0].Date)
	assert.Equal(t, "2025-07-18", rows[1].Date)
	assert.Equal(t, "paper", rows[1].Type)
}

func TestRun_Apply_AttributesEachDeadlineAndWritesAnAuditEntryForIt(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, withDeadlines(`["2025-09-01 12:00", "2025-07-18 23:59"]`))

	_, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	rows := loadDeadlines(t, tx, "ICSE")
	require.Len(t, rows, 2)
	var sysUser uint
	require.NoError(t, tx.Raw(`SELECT system_user_id FROM sources WHERE key = 'se-deadlines'`).Scan(&sysUser).Error)
	for _, d := range rows {
		assert.Equal(t, sysUser, d.CreatedBy)
		var audits []struct {
			Action      string
			ChangedByID uint
		}
		require.NoError(t, tx.Raw(`SELECT action, changed_by_id FROM audit_logs WHERE entity_type = 'deadline' AND entity_id = ?`, d.ID).Scan(&audits).Error)
		require.Len(t, audits, 1)
		assert.Equal(t, "deadline_added", audits[0].Action)
		assert.Equal(t, sysUser, audits[0].ChangedByID)
	}
}

func TestRun_HoldsConferenceWhoseDeadlineIsTBAOrRollingWithAReasonAndInventsNothing(t *testing.T) {
	for name, list := range map[string]string{
		"tba":              `["TBA"]`,
		"rolling":          `["Rolling"]`,
		"rolling template": `["rolling, monthly"]`,
		"valid plus tba":   `["2025-07-18 23:59", "TBA"]`,
		"unparseable":      `["next Tuesday"]`,
		"impossible date":  `["2025-02-31 23:59"]`,
		"no time":          `["2025-07-18"]`,
	} {
		t.Run(name, func(t *testing.T) {
			tx := beginTx(t)
			repo := newFixtureRepo(t, withDeadlines(list))
			deadlines := count(t, tx, "deadlines")

			report, err := runApply(t, tx, repo, rio)

			require.NoError(t, err)
			assert.Equal(t, 1, report.HeldForReview)
			assert.Equal(t, 0, report.Created)
			assert.Contains(t, report.Records[0].Reason, "deadline")
			assert.Equal(t, deadlines, count(t, tx, "deadlines"))
			assert.Empty(t, loadEvents(t, tx, "ICSE"))
		})
	}
}

func TestRun_HoldsConferenceWithAnEmptyDeadlineList(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, withDeadlines(`[]`))

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.HeldForReview)
	assert.Contains(t, report.Records[0].Reason, "no deadline")
}

func TestRun_Apply_RerunDoesNotDuplicateDeadlines(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)

	_, err = runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Len(t, loadDeadlines(t, tx, "ICSE"), 1)
}

// --- Held records (#10) ---

type heldRow struct {
	Name       string
	Year       int
	WebsiteURL string
	Reasons    string
}

func loadHeld(t *testing.T, tx *gorm.DB) []heldRow {
	t.Helper()
	var rows []heldRow
	require.NoError(t, tx.Raw(`SELECT name, year, website_url, reasons::text AS reasons FROM import_held_records ORDER BY name`).Scan(&rows).Error)
	return rows
}

func TestRun_Apply_StagesHeldRecordWithItsReasonAndPublishesNothing(t *testing.T) {
	// Acceptance: each failing check yields a staged record with the specific reason; nothing invented is published.
	tx := beginTx(t)
	repo := newFixtureRepo(t, conference("ICSE", "April 12-18, 2027", "Rio de Janeiro, Brazil"))
	events := count(t, tx, "events")

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.HeldForReview)
	assert.Equal(t, events, count(t, tx, "events"))
	held := loadHeld(t, tx)
	require.Len(t, held, 1)
	assert.Equal(t, "ICSE", held[0].Name)
	assert.Equal(t, 2026, held[0].Year)
	assert.Contains(t, held[0].Reasons, "year mismatch")
	assert.Contains(t, held[0].Reasons, "date")
}

func TestRun_DryRun_StagesNothing(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, conference("ICSE", "TBD", "Rio de Janeiro, Brazil"))
	before := count(t, tx, "import_held_records")

	_, err := runDry(t, tx, repo, rio, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, before, count(t, tx, "import_held_records"))
}

func TestRun_Apply_RerunUpdatesTheStagedRecordInsteadOfDuplicatingIt(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, conference("ICSE", "TBD", "Rio de Janeiro, Brazil"))

	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	_, err = runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Len(t, loadHeld(t, tx), 1)
}

func TestRun_Apply_ReportCountsHeldRecordsByReason(t *testing.T) {
	// Acceptance: the report counts held records by reason.
	tx := beginTx(t)
	repo := newFixtureRepo(t,
		conference("A", "TBD", "Rio de Janeiro, Brazil")+
			conference("B", "April 12-18, 2027", "Rio de Janeiro, Brazil")+
			conference("C", "April 12-18, 2026", "Rio de Janeiro")+
			conference("D", "April 12-18, 2026", "Online")+
			withDeadlines(`[]`))

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 5, report.HeldForReview)
	assert.Equal(t, 2, report.HeldByReason["date"])
	assert.Equal(t, 1, report.HeldByReason["location"])
	assert.Equal(t, 1, report.HeldByReason["online_only"])
	assert.Equal(t, 1, report.HeldByReason["deadline"])
	assert.Contains(t, report.Text(), "online_only")
}

func TestRun_ReportsJournalsAndWorkshopsAsOutOfScopeAndStagesThemNowhere(t *testing.T) {
	// Acceptance: journal and workshop rows are not imported and appear in the report as out of scope.
	tx := beginTx(t)
	workshop := "\n- name: WS1\n  year: 2026\n  link: https://example.org/ws\n  tags: [WS]\n"
	repo := newFixtureRepo(t, cleanConference+journalRow+workshop)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 2, report.OutOfScope)
	assert.Equal(t, 1, report.Created)
	assert.Empty(t, loadEvents(t, tx, "TOSEM"))
	assert.Empty(t, loadEvents(t, tx, "WS1"))
	assert.Empty(t, loadHeld(t, tx))
	assert.Contains(t, report.Text(), "out_of_scope=2")
}

func TestRun_Apply_OnlineOnlyConferenceStaysStagedAndOffTheGlobe(t *testing.T) {
	// Acceptance: online-only conferences never reach the globe.
	for _, place := range []string{"Online", "Virtual", "online only", "Virtual (Zoom)"} {
		t.Run(place, func(t *testing.T) {
			tx := beginTx(t)
			repo := newFixtureRepo(t, withPlace(place))

			report, err := runApply(t, tx, repo, rio)

			require.NoError(t, err)
			assert.Equal(t, 0, report.Created)
			assert.Equal(t, 1, report.HeldByReason["online_only"])
			assert.Empty(t, loadEvents(t, tx, "ICSE"))
			require.Len(t, loadHeld(t, tx), 1)
		})
	}
}

func TestRun_Apply_HybridConferenceUsesItsPhysicalVenue(t *testing.T) {
	// Acceptance: hybrid ones use their physical venue.
	for _, place := range []string{
		"Rio de Janeiro, Brazil (hybrid)",
		"Hybrid: Rio de Janeiro, Brazil",
		"Rio de Janeiro, Brazil / Online",
		"Online and Rio de Janeiro, Brazil",
		"Rio de Janeiro, Brazil (and online)",
	} {
		t.Run(place, func(t *testing.T) {
			tx := beginTx(t)
			repo := newFixtureRepo(t, withPlace(place))

			report, err := runApply(t, tx, repo, rio)

			require.NoError(t, err)
			assert.Equal(t, 1, report.Created)
			events := loadEvents(t, tx, "ICSE")
			require.Len(t, events, 1)
			assert.Equal(t, "Rio de Janeiro", events[0].City)
			assert.Equal(t, "Brazil", events[0].Country)
		})
	}
}

func TestRun_Apply_HoldsInvalidWebsiteWithReasonCode(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, strings.Replace(cleanConference, "https://conf.researchr.org/home/icse-2026", "not a url", 1))

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.HeldByReason["website"])
	assert.Empty(t, loadEvents(t, tx, "ICSE"))
}

func TestRun_Apply_StagedRecordIsMarkedResolvedOnceItBecomesClean(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, strings.Replace(cleanConference, "April 12-18, 2026", "TBD", 1))
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	require.Len(t, loadHeld(t, tx), 1)
	writeFile(t, filepath.Join(repo, "_data", "conferences.yml"), cleanConference)
	commitAll(t, repo)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Created)
	var open int64
	require.NoError(t, tx.Table("import_held_records").Where("resolved_at IS NULL").Count(&open).Error)
	assert.Zero(t, open)
}

// withPlace is the clean conference with only its place replaced.
func withPlace(place string) string {
	return strings.Replace(cleanConference, "place: Rio de Janeiro, Brazil", fmt.Sprintf("place: %q", place), 1)
}

// --- Idempotent re-runs and source matching (#11) ---

type provenanceRow struct {
	SourceKey      string
	EventID        uint
	Checksum       string
	UpstreamCommit string
	State          string
	FirstImported  bool
	LastSeenSet    bool
}

func loadProvenance(t *testing.T, tx *gorm.DB) []provenanceRow {
	t.Helper()
	var rows []provenanceRow
	require.NoError(t, tx.Raw(`SELECT source_key, event_id, checksum, upstream_commit, state,
		first_imported_at IS NOT NULL AS first_imported, last_seen_at IS NOT NULL AS last_seen_set
		FROM import_records ORDER BY id`).Scan(&rows).Error)
	return rows
}

func TestRun_Apply_StoresProvenanceAndPayloadChecksumPerRecord(t *testing.T) {
	// Acceptance: provenance and the original payload checksum are stored per record.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	rows := loadProvenance(t, tx)
	require.Len(t, rows, 1)
	assert.Equal(t, importedID(t, tx), rows[0].EventID)
	assert.NotEmpty(t, rows[0].SourceKey)
	assert.Regexp(t, `^[0-9a-f]{64}$`, rows[0].Checksum)
	assert.Equal(t, report.Commit, rows[0].UpstreamCommit)
	assert.Equal(t, "active", rows[0].State)
	assert.True(t, rows[0].FirstImported)
	assert.True(t, rows[0].LastSeenSet)
}

func TestRun_Apply_SecondRunOfAnUnchangedCommitChangesNoEventDeadlineOrAuditRow(t *testing.T) {
	// Acceptance: a second run of an unchanged commit performs zero Event and Deadline changes.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	events, deadlines, audits, provenance := count(t, tx, "events"), count(t, tx, "deadlines"), count(t, tx, "audit_logs"), count(t, tx, "import_records")
	var updatedAt time.Time
	require.NoError(t, tx.Raw(`SELECT updated_at FROM events WHERE id = ?`, importedID(t, tx)).Scan(&updatedAt).Error)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Unchanged)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, 0, report.Updated)
	assert.Equal(t, events, count(t, tx, "events"))
	assert.Equal(t, deadlines, count(t, tx, "deadlines"))
	assert.Equal(t, audits, count(t, tx, "audit_logs"))
	assert.Equal(t, provenance, count(t, tx, "import_records"))
	var after time.Time
	require.NoError(t, tx.Raw(`SELECT updated_at FROM events WHERE id = ?`, importedID(t, tx)).Scan(&after).Error)
	assert.True(t, updatedAt.Equal(after))
}

func TestRun_Apply_ReportDistinguishesCreatedUpdatedAndUnchanged(t *testing.T) {
	// Acceptance: the report distinguishes created, updated and unchanged.
	tx := beginTx(t)
	report, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)

	assert.Equal(t, 1, report.Created)
	encoded, err := json.Marshal(report)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"created":1`)
	assert.Contains(t, string(encoded), `"updated":0`)
	assert.Contains(t, string(encoded), `"unchanged":0`)
	assert.Contains(t, report.Text(), "updated=0")
}

func TestRun_DryRun_WritesNoProvenance(t *testing.T) {
	tx := beginTx(t)
	before := count(t, tx, "import_records")

	_, err := runDry(t, tx, newFixtureRepo(t, cleanConference), rio, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, before, count(t, tx, "import_records"))
}

func TestRun_Apply_MatchesByStoredSourceKeyEvenWhenAnAdminChangedTheWebsite(t *testing.T) {
	// Match order, step 1: the stored source key wins over everything else.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET website_url = 'https://admin.example.org/icse', name = 'ICSE (renamed)' WHERE id = ?`, importedID(t, tx)).Error)
	events := count(t, tx, "events")

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, events, count(t, tx, "events"))
}

func TestRun_Apply_MatchesByCanonicalURLWhenThereIsNoProvenanceAndRelinksIt(t *testing.T) {
	// Match order, step 2: exact canonical URL within the Source (case, www, trailing slash and fragment ignored).
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	id := importedID(t, tx)
	require.NoError(t, tx.Exec(`DELETE FROM import_records`).Error) // an Event imported before provenance existed
	require.NoError(t, tx.Exec(`UPDATE events SET name = 'ICSE (renamed by admin)' WHERE id = ?`, id).Error)
	variant := strings.Replace(cleanConference, "https://conf.researchr.org/home/icse-2026", "HTTPS://www.Conf.Researchr.org/home/icse-2026/#top", 1)
	events := count(t, tx, "events")

	report, err := runApply(t, tx, newFixtureRepo(t, variant), rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, events, count(t, tx, "events"))
	rows := loadProvenance(t, tx)
	require.Len(t, rows, 1)
	assert.Equal(t, id, rows[0].EventID)
}

func TestRun_Apply_SameWebsiteInADifferentYearIsADifferentConference(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	next := strings.Replace(strings.Replace(cleanConference, "year: 2026", "year: 2027", 1), "April 12-18, 2026", "April 11-17, 2027", 1)

	report, err := runApply(t, tx, newFixtureRepo(t, next), rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Created)
	assert.Len(t, loadEvents(t, tx, "ICSE"), 2)
}

func TestRun_Apply_SourceKeyMatchBeatsAnotherEventHoldingTheSameWebsite(t *testing.T) {
	// Order matters: provenance (step 1) is consulted before the URL (step 2).
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	first := importedID(t, tx)
	// A second imported Event takes over the upstream website; the first keeps its provenance.
	require.NoError(t, tx.Exec(`UPDATE events SET website_url = 'https://admin.example.org/old' WHERE id = ?`, first).Error)
	require.NoError(t, tx.Exec(`INSERT INTO events (name, slug, country, city, latitude, longitude, start_date, end_date, website_url, status, year, source_id, created_by_id, last_updated_by_id)
		SELECT 'Other', 'other-2026', 'Brazil', 'Rio', 0, 0, NOW(), NOW(), 'https://conf.researchr.org/home/icse-2026', 'approved', 2026, source_id, created_by_id, created_by_id FROM events WHERE id = ?`, first).Error)
	events := count(t, tx, "events")

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, events, count(t, tx, "events"))
	assert.Equal(t, first, loadProvenance(t, tx)[0].EventID)
}

// --- Syncing changes and conflicts (#12) ---

func withNote(note string) string {
	return strings.Replace(cleanConference, "Abstract due a week earlier", note, 1)
}

func eventField(t *testing.T, tx *gorm.DB, column string) string {
	t.Helper()
	var v string
	require.NoError(t, tx.Raw(`SELECT `+column+`::text FROM events WHERE name = 'ICSE'`).Scan(&v).Error)
	return v
}

type conflictRow struct {
	Field, BaseValue, CurrentValue, UpstreamValue string
	ResolvedAt                                    *time.Time
}

func loadConflicts(t *testing.T, tx *gorm.DB) []conflictRow {
	t.Helper()
	var rows []conflictRow
	require.NoError(t, tx.Raw(`SELECT field, base_value, current_value, upstream_value, resolved_at FROM import_conflicts ORDER BY field`).Scan(&rows).Error)
	return rows
}

func TestRun_Apply_UpstreamChangeToAnUntouchedFieldUpdatesItWithAFieldLevelAuditDiff(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)

	report, err := runApply(t, tx, newFixtureRepo(t, withNote("Abstract due two weeks earlier")), rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Updated)
	assert.Equal(t, importer.OutcomeUpdated, report.Records[0].Outcome)
	assert.Equal(t, "Abstract due two weeks earlier", loadEvents(t, tx, "ICSE")[0].Note)

	var audits []struct {
		Action      string
		ChangedByID uint
		Diff        string
	}
	require.NoError(t, tx.Raw(`SELECT action, changed_by_id, diff::text AS diff FROM audit_logs
		WHERE entity_type = 'event' AND entity_id = ? ORDER BY id`, importedID(t, tx)).Scan(&audits).Error)
	require.Len(t, audits, 2)
	assert.Equal(t, "updated", audits[1].Action)
	var sysID uint
	require.NoError(t, tx.Raw(`SELECT system_user_id FROM sources WHERE key = 'se-deadlines'`).Scan(&sysID).Error)
	assert.Equal(t, sysID, audits[1].ChangedByID)
	var diff map[string]struct{ Before, After string }
	require.NoError(t, json.Unmarshal([]byte(audits[1].Diff), &diff))
	assert.Equal(t, map[string]struct{ Before, After string }{
		"note": {"Abstract due a week earlier", "Abstract due two weeks earlier"},
	}, diff)
}

func TestRun_Apply_AdminEditedFieldSurvivesReimportWhenUpstreamIsUnchanged(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET note = 'Edited by an admin' WHERE id = ?`, importedID(t, tx)).Error)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Unchanged)
	assert.Equal(t, "Edited by an admin", loadEvents(t, tx, "ICSE")[0].Note)
	assert.Empty(t, loadConflicts(t, tx))
}

func TestRun_Apply_FieldChangedOnBothSidesRecordsAConflictAndKeepsTheAdminValue(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET note = 'Edited by an admin' WHERE id = ?`, importedID(t, tx)).Error)
	upstream := newFixtureRepo(t, withNote("Upstream rewrote this"))

	report, err := runApply(t, tx, upstream, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Conflicts)
	assert.Equal(t, importer.OutcomeConflict, report.Records[0].Outcome)
	assert.Equal(t, "Edited by an admin", loadEvents(t, tx, "ICSE")[0].Note)
	assert.Equal(t, []conflictRow{{Field: "note", BaseValue: "Abstract due a week earlier",
		CurrentValue: "Edited by an admin", UpstreamValue: "Upstream rewrote this"}}, loadConflicts(t, tx))

	_, err = runApply(t, tx, upstream, rio)
	require.NoError(t, err)
	assert.Len(t, loadConflicts(t, tx), 1, "a re-run refreshes the open conflict instead of duplicating it")
}

func TestRun_Apply_AppliesUntouchedFieldsAndConflictsOnEditedOnesInTheSameRun(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET note = 'Edited by an admin' WHERE id = ?`, importedID(t, tx)).Error)
	changed := strings.Replace(withNote("Upstream rewrote this"), "April 12-18, 2026", "April 13-19, 2026", 1)

	report, err := runApply(t, tx, newFixtureRepo(t, changed), rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Updated)
	assert.Contains(t, eventField(t, tx, "start_date"), "2026-04-13")
	assert.Equal(t, "Edited by an admin", loadEvents(t, tx, "ICSE")[0].Note)
	require.Len(t, loadConflicts(t, tx), 1)
	assert.Equal(t, "note", loadConflicts(t, tx)[0].Field)
}

func TestRun_Apply_ConflictResolvesItselfWhenTheFieldsAgreeAgain(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET note = 'Edited by an admin' WHERE id = ?`, importedID(t, tx)).Error)
	_, err = runApply(t, tx, newFixtureRepo(t, withNote("Upstream rewrote this")), rio)
	require.NoError(t, err)

	_, err = runApply(t, tx, newFixtureRepo(t, withNote("Edited by an admin")), rio)

	require.NoError(t, err)
	rows := loadConflicts(t, tx)
	require.Len(t, rows, 1)
	assert.NotNil(t, rows[0].ResolvedAt)
}

func TestRun_Apply_EventWithoutAKnownBaselineTurnsDifferencesIntoConflicts(t *testing.T) {
	// An Event imported before baselines were stored: we cannot tell who changed what, so we never overwrite.
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE import_records SET synced = NULL`).Error)

	report, err := runApply(t, tx, newFixtureRepo(t, withNote("Upstream rewrote this")), rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Conflicts)
	assert.Equal(t, "Abstract due a week earlier", loadEvents(t, tx, "ICSE")[0].Note)
}

func TestRun_Apply_AdminSetCoordinatesSurviveAChangedGeocode(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET latitude = -22.95, longitude = -43.21 WHERE id = ?`, importedID(t, tx)).Error)
	require.NoError(t, tx.Exec(`UPDATE geocode_cache SET latitude = -23.5, longitude = -46.6`).Error)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Unchanged)
	assert.Equal(t, "-22.95", eventField(t, tx, "latitude"))
	assert.Empty(t, loadConflicts(t, tx))
}

func TestRun_Apply_LowerConfidenceGeocodeDoesNotReplaceMoreExactCoordinates(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	// Pretend the stored coordinates came from an address-level result, then the cache now only knows the city.
	require.NoError(t, tx.Exec(`UPDATE import_records SET synced = jsonb_set(synced, '{precision}', '"address"')`).Error)
	require.NoError(t, tx.Exec(`UPDATE geocode_cache SET latitude = -23.5, longitude = -46.6`).Error)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Unchanged)
	assert.Equal(t, "-22.9", eventField(t, tx, "latitude"))
}

func TestRun_Apply_ChangedPlaceMovesUntouchedCoordinatesWithIt(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	lisbon := fakeGeocoder{known: map[string]importer.Location{
		"Lisbon, Portugal": {Latitude: 38.7, Longitude: -9.1, Precision: importer.PrecisionCity, Provider: "fake"}}}

	report, err := runApply(t, tx, newFixtureRepo(t, strings.Replace(cleanConference, "Rio de Janeiro, Brazil", "Lisbon, Portugal", 1)), lisbon)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Updated)
	assert.Equal(t, "Lisbon", eventField(t, tx, "city"))
	assert.Equal(t, "38.7", eventField(t, tx, "latitude"))
}

func TestRun_DryRun_ReportsPendingUpdatesAndConflictsWithoutWritingThem(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)

	report, err := runDry(t, tx, newFixtureRepo(t, withNote("Upstream rewrote this")), rio, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, 1, report.Updated)
	assert.Equal(t, "Abstract due a week earlier", loadEvents(t, tx, "ICSE")[0].Note)
}

func TestRun_Apply_AdminEditedTierAndTopicsAreNotImporterOwnedSoTheEventIsUnchanged(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET tier = 'A' WHERE id = ?`, importedID(t, tx)).Error)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Unchanged)
}

func TestMigration_SeedsTheBaselineOfEventsImportedBeforeSyncExisted(t *testing.T) {
	// The seeded baseline must equal what sync.go would store, or the first re-run would report phantom changes.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	var stored string
	require.NoError(t, tx.Raw(`SELECT synced::text FROM import_records`).Scan(&stored).Error)
	require.NoError(t, tx.Exec(`UPDATE import_records SET synced = NULL`).Error)

	_, file, _, _ := runtime.Caller(0)
	sqlText, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../migrations/022_seed_import_sync_baseline.sql"))
	require.NoError(t, err)
	up := strings.SplitN(strings.SplitN(string(sqlText), "-- +goose StatementBegin", 2)[1], "-- +goose StatementEnd", 2)[0]
	require.NoError(t, tx.Exec(up).Error)

	var seeded map[string]string
	var seededRaw string
	require.NoError(t, tx.Raw(`SELECT synced::text FROM import_records`).Scan(&seededRaw).Error)
	require.NoError(t, json.Unmarshal([]byte(seededRaw), &seeded))
	var want map[string]string
	require.NoError(t, json.Unmarshal([]byte(stored), &want))
	delete(want, "precision")
	assert.Equal(t, want, seeded)

	report, err := runApply(t, tx, newFixtureRepo(t, withNote("Upstream rewrote this")), rio)
	require.NoError(t, err)
	assert.Equal(t, 1, report.Updated, "a seeded Event syncs untouched fields instead of conflicting")
}

// --- Deadline sync (#13) ---

// deadlineHistory is a Deadline row with the link a supersede leaves behind.
type deadlineHistory struct {
	ID             uint
	Date           string
	IsActive       bool
	SupersededByID *uint
}

func loadDeadlineHistory(t *testing.T, tx *gorm.DB) []deadlineHistory {
	t.Helper()
	var rows []deadlineHistory
	require.NoError(t, tx.Raw(`SELECT d.id, to_char(d.date, 'YYYY-MM-DD') AS date, d.is_active, d.superseded_by_id
		FROM deadlines d JOIN events e ON e.id = d.event_id WHERE e.name = 'ICSE' ORDER BY d.id`).Scan(&rows).Error)
	return rows
}

func deadlineAudits(t *testing.T, tx *gorm.DB, deadlineID uint) []string {
	t.Helper()
	var actions []string
	require.NoError(t, tx.Raw(`SELECT action FROM audit_logs WHERE entity_type = 'deadline' AND entity_id = ? ORDER BY id`, deadlineID).Scan(&actions).Error)
	return actions
}

func applyDeadlines(t *testing.T, tx *gorm.DB, list string) importer.Report {
	t.Helper()
	report, err := runApply(t, tx, newFixtureRepo(t, withDeadlines(list)), rio)
	require.NoError(t, err)
	return report
}

func TestRun_Apply_ChangedDeadlineSupersedesTheOldOneAndKeepsHistory(t *testing.T) {
	tx := beginTx(t)
	applyDeadlines(t, tx, `["2025-07-18 23:59"]`)

	report := applyDeadlines(t, tx, `["2025-08-01 23:59"]`)

	rows := loadDeadlineHistory(t, tx)
	require.Len(t, rows, 2)
	assert.False(t, rows[0].IsActive)
	require.NotNil(t, rows[0].SupersededByID)
	assert.Equal(t, rows[1].ID, *rows[0].SupersededByID)
	assert.True(t, rows[1].IsActive)
	assert.Equal(t, "2025-08-01", rows[1].Date)
	assert.Equal(t, "2025-07-18", rows[0].Date, "the old row is never edited in place")
	assert.Equal(t, []string{"deadline_added", "deadline_superseded"}, deadlineAudits(t, tx, rows[0].ID))
	assert.Equal(t, []string{"deadline_added"}, deadlineAudits(t, tx, rows[1].ID))
	assert.Equal(t, 1, report.Updated)
	assert.Equal(t, []string{"deadlines"}, report.Records[0].UpdatedFields)
}

func TestRun_Apply_AddedUpstreamDeadlineIsInsertedAndTheOthersAreUntouched(t *testing.T) {
	tx := beginTx(t)
	applyDeadlines(t, tx, `["2025-07-18 23:59"]`)
	before := loadDeadlineHistory(t, tx)

	applyDeadlines(t, tx, `["2025-07-18 23:59", "2025-09-01 12:00"]`)

	rows := loadDeadlineHistory(t, tx)
	require.Len(t, rows, 2)
	assert.Equal(t, before[0], rows[0], "an unchanged deadline is not touched")
	assert.Equal(t, []string{"deadline_added"}, deadlineAudits(t, tx, rows[0].ID))
	assert.True(t, rows[1].IsActive)
	assert.Equal(t, "2025-09-01", rows[1].Date)
	assert.Equal(t, []string{"deadline_added"}, deadlineAudits(t, tx, rows[1].ID))
}

func TestRun_Apply_RemovedUpstreamDeadlineIsDeactivatedNotDeleted(t *testing.T) {
	tx := beginTx(t)
	applyDeadlines(t, tx, `["2025-07-18 23:59", "2025-09-01 12:00"]`)

	report := applyDeadlines(t, tx, `["2025-07-18 23:59"]`)

	rows := loadDeadlineHistory(t, tx)
	require.Len(t, rows, 2)
	assert.True(t, rows[0].IsActive)
	assert.False(t, rows[1].IsActive)
	assert.Nil(t, rows[1].SupersededByID)
	assert.Equal(t, []string{"deadline_added", "deadline_cancelled"}, deadlineAudits(t, tx, rows[1].ID))
	assert.Equal(t, 1, report.Updated)
}

func TestRun_Apply_UnchangedDeadlinesWriteNothing(t *testing.T) {
	tx := beginTx(t)
	applyDeadlines(t, tx, `["2025-07-18 23:59", "2025-09-01 12:00"]`)
	audits := count(t, tx, "audit_logs")

	report := applyDeadlines(t, tx, `["2025-09-01 12:00", "2025-07-18 23:59"]`)

	assert.Equal(t, 1, report.Unchanged, "order alone is not a change")
	assert.Equal(t, audits, count(t, tx, "audit_logs"))
	assert.Len(t, loadDeadlineHistory(t, tx), 2)
}

func TestRun_Apply_AmbiguousDeadlineChangeIsReportedAndNothingIsGuessed(t *testing.T) {
	tx := beginTx(t)
	applyDeadlines(t, tx, `["2025-07-18 23:59", "2025-09-01 12:00"]`)
	before := loadDeadlineHistory(t, tx)

	report := applyDeadlines(t, tx, `["2025-08-01 23:59", "2025-10-01 12:00"]`)

	assert.Equal(t, before, loadDeadlineHistory(t, tx), "no pairing by position")
	assert.Equal(t, 1, report.Conflicts)
	assert.Equal(t, []string{"deadlines"}, report.Records[0].ConflictFields)
	conflicts := loadConflicts(t, tx)
	require.Len(t, conflicts, 1)
	assert.Equal(t, "deadlines", conflicts[0].Field)
	assert.Contains(t, conflicts[0].CurrentValue, "2025-07-18")
	assert.Contains(t, conflicts[0].UpstreamValue, "2025-10-01")

	applyDeadlines(t, tx, `["2025-07-18 23:59", "2025-09-01 12:00"]`)
	assert.NotNil(t, loadConflicts(t, tx)[0].ResolvedAt, "the conflict closes once upstream agrees again")
}

func TestRun_Apply_DeadlinesAnAdminAddedAreLeftToTheAdmin(t *testing.T) {
	tx := beginTx(t)
	applyDeadlines(t, tx, `["2025-07-18 23:59"]`)
	var adminID uint
	require.NoError(t, tx.Raw(`SELECT id FROM users WHERE role = 'admin' ORDER BY id LIMIT 1`).Scan(&adminID).Error)
	require.NoError(t, tx.Exec(`INSERT INTO deadlines (event_id, type, description, date, is_active, created_by_id, created_at, updated_at)
		VALUES (?, 'paper', 'Extended', '2025-12-01', true, ?, NOW(), NOW())`, importedID(t, tx), adminID).Error)
	before := loadDeadlineHistory(t, tx)

	report := applyDeadlines(t, tx, `["2025-08-01 23:59"]`)

	assert.Equal(t, before, loadDeadlineHistory(t, tx))
	assert.Equal(t, 1, report.Unchanged)
}

func TestRun_DryRun_ReportsDeadlineChangesWithoutWritingThem(t *testing.T) {
	tx := beginTx(t)
	applyDeadlines(t, tx, `["2025-07-18 23:59"]`)

	report, err := runDry(t, tx, newFixtureRepo(t, withDeadlines(`["2025-08-01 23:59"]`)), rio, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, 1, report.Updated)
	assert.Len(t, loadDeadlineHistory(t, tx), 1)
}

func TestRun_Apply_FieldAndDeadlineChangesInOneRunWriteOneEventAuditEntry(t *testing.T) {
	tx := beginTx(t)
	applyDeadlines(t, tx, `["2025-07-18 23:59"]`)
	changed := strings.Replace(withDeadlines(`["2025-08-01 23:59"]`), "April 12-18, 2026", "April 13-19, 2026", 1)

	_, err := runApply(t, tx, newFixtureRepo(t, changed), rio)

	require.NoError(t, err)
	var updates int64
	require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'event' AND entity_id = ? AND action = 'updated'`, importedID(t, tx)).Scan(&updates).Error)
	assert.Equal(t, int64(1), updates)
}

// --- Duplicates and URL-change matching (#14) ---

// insertManual adds a manually submitted Event (no Source), as the public form would.
func insertManual(t *testing.T, tx *gorm.DB, name string, year int, website, status string) uint {
	t.Helper()
	var id uint
	require.NoError(t, tx.Raw(`INSERT INTO events (name, slug, country, city, latitude, longitude, start_date, end_date, website_url, status, year, created_by_id, last_updated_by_id)
		SELECT ?, ?, 'Brazil', 'Rio de Janeiro', -22.9, -43.2, '2026-04-12', '2026-04-18', ?, ?, ?, system_user_id, system_user_id
		FROM sources WHERE key = 'se-deadlines' RETURNING id`,
		name, strings.ToLower(name)+"-manual", website, status, year).Scan(&id).Error)
	return id
}

type reviewRow struct {
	ID, EventID, RelatedEventID uint
	Kind, Reason                string
	ResolvedAt                  *time.Time
}

func loadReviews(t *testing.T, tx *gorm.DB) []reviewRow {
	t.Helper()
	var rows []reviewRow
	require.NoError(t, tx.Raw(`SELECT id, event_id, related_event_id, kind, reason, resolved_at FROM import_reviews ORDER BY id`).Scan(&rows).Error)
	return rows
}

func TestRun_Apply_LikelyDuplicateOfAManualEventIsReportedNotMergedAndWaitsPending(t *testing.T) {
	cases := map[string]struct{ name, website string }{
		"same name and year, other website": {"ICSE", "https://other.example.org/icse"},
		"same website and year, other name": {"Intl Conf SE", "https://conf.researchr.org/home/icse-2026/"},
	}
	for label, tc := range cases {
		t.Run(label, func(t *testing.T) {
			tx := beginTx(t)
			manual := insertManual(t, tx, tc.name, 2026, tc.website, "approved")

			report, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)

			require.NoError(t, err)
			assert.Equal(t, 1, report.Duplicates)
			assert.Equal(t, 0, report.Created)
			require.Len(t, report.Records, 1)
			assert.Equal(t, importer.OutcomeDuplicate, report.Records[0].Outcome)
			assert.Contains(t, report.Records[0].PossibleMatch, fmt.Sprintf("#%d", manual))
			assert.Contains(t, report.Records[0].PossibleMatch, tc.name)

			var imported uint
			require.NoError(t, tx.Raw(`SELECT id FROM events WHERE source_id IS NOT NULL`).Scan(&imported).Error)
			var status string
			require.NoError(t, tx.Raw(`SELECT status FROM events WHERE id = ?`, imported).Scan(&status).Error)
			assert.Equal(t, "pending", status)
			var manualRow struct{ Name, WebsiteURL, Status string }
			require.NoError(t, tx.Raw(`SELECT name, website_url, status FROM events WHERE id = ?`, manual).Scan(&manualRow).Error)
			assert.Equal(t, tc.name, manualRow.Name, "the manual Event is never overwritten")
			assert.Equal(t, tc.website, manualRow.WebsiteURL)
			assert.Equal(t, "approved", manualRow.Status)

			reviews := loadReviews(t, tx)
			require.Len(t, reviews, 1)
			assert.Equal(t, "duplicate", reviews[0].Kind)
			assert.Equal(t, imported, reviews[0].EventID)
			assert.Equal(t, manual, reviews[0].RelatedEventID)
			assert.Nil(t, reviews[0].ResolvedAt)
		})
	}
}

func TestRun_Apply_RerunKeepsTheDuplicateAwaitingAnAdminAndChangesNothing(t *testing.T) {
	tx := beginTx(t)
	insertManual(t, tx, "ICSE", 2026, "https://other.example.org/icse", "approved")
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	events, reviews := count(t, tx, "events"), count(t, tx, "import_reviews")

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, events, count(t, tx, "events"))
	assert.Equal(t, reviews, count(t, tx, "import_reviews"))
	var pending int64
	require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM events WHERE source_id IS NOT NULL AND status = 'pending'`).Scan(&pending).Error)
	assert.Equal(t, int64(1), pending, "the importer never approves it")
}

func TestRun_Apply_DuplicateReviewClosesOnceAnAdminDecidesTheEvent(t *testing.T) {
	tx := beginTx(t)
	insertManual(t, tx, "ICSE", 2026, "https://other.example.org/icse", "approved")
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET status = 'approved' WHERE source_id IS NOT NULL`).Error)

	_, err = runApply(t, tx, repo, rio)

	require.NoError(t, err)
	reviews := loadReviews(t, tx)
	require.Len(t, reviews, 1)
	assert.NotNil(t, reviews[0].ResolvedAt)
}

func TestRun_DryRun_ReportsTheDuplicateAndWritesNothing(t *testing.T) {
	tx := beginTx(t)
	insertManual(t, tx, "ICSE", 2026, "https://other.example.org/icse", "pending")
	events := count(t, tx, "events")

	report, err := runDry(t, tx, newFixtureRepo(t, cleanConference), rio, importer.DefaultLimits())

	require.NoError(t, err)
	assert.Equal(t, 1, report.Duplicates)
	assert.Equal(t, events, count(t, tx, "events"))
	assert.Zero(t, count(t, tx, "import_reviews"))
}

func TestRun_Apply_ManualEventsThatAreNotLikelyDuplicatesDoNotHoldTheRecord(t *testing.T) {
	cases := map[string]func(t *testing.T, tx *gorm.DB){
		"another year": func(t *testing.T, tx *gorm.DB) {
			insertManual(t, tx, "ICSE", 2027, "https://conf.researchr.org/home/icse-2026", "approved")
		},
		"rejected": func(t *testing.T, tx *gorm.DB) {
			insertManual(t, tx, "ICSE", 2026, "https://x.example.org", "rejected")
		},
		"different event": func(t *testing.T, tx *gorm.DB) {
			insertManual(t, tx, "FSE", 2026, "https://fse.example.org", "approved")
		},
	}
	for label, setup := range cases {
		t.Run(label, func(t *testing.T) {
			tx := beginTx(t)
			setup(t, tx)

			report, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)

			require.NoError(t, err)
			assert.Equal(t, 1, report.Created)
			assert.Equal(t, 0, report.Duplicates)
		})
	}
}

func TestRun_Apply_LikelyDuplicateOfAnotherSourcesEventIsHeldToo(t *testing.T) {
	tx := beginTx(t)
	other := insertManual(t, tx, "ICSE", 2026, "https://other.example.org/icse", "approved")
	require.NoError(t, tx.Exec(`INSERT INTO sources (key, name) VALUES ('wikicfp', 'WikiCFP')`).Error)
	require.NoError(t, tx.Exec(`UPDATE events SET source_id = (SELECT id FROM sources WHERE key = 'wikicfp') WHERE id = ?`, other).Error)

	report, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Duplicates)
	assert.Equal(t, 0, report.Created)
}

// urlChanged is cleanConference after upstream moved the website.
func urlChanged() string {
	return strings.Replace(cleanConference, "https://conf.researchr.org/home/icse-2026", "https://icse2026.example.org", 1)
}

func TestRun_Apply_ChangedUpstreamURLIsNotAutoMatchedAndWaitsForAdminApproval(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	old := importedID(t, tx)

	report, err := runApply(t, tx, newFixtureRepo(t, urlChanged()), rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, 1, report.Duplicates)
	assert.Equal(t, importer.ReviewKind("url_change"), report.Records[0].MatchKind)
	assert.Contains(t, report.Records[0].PossibleMatch, fmt.Sprintf("#%d", old))
	rows := loadEvents(t, tx, "ICSE")
	require.Len(t, rows, 2)
	assert.Equal(t, "https://conf.researchr.org/home/icse-2026", rows[0].WebsiteURL, "old Event untouched")
	assert.Equal(t, "approved", rows[0].Status)
	assert.Equal(t, "pending", rows[1].Status)
	reviews := loadReviews(t, tx)
	require.Len(t, reviews, 1)
	assert.Equal(t, "url_change", reviews[0].Kind)
	assert.Equal(t, old, reviews[0].RelatedEventID)
}

func TestApproveMatch_AppliesTheURLChangeToTheOldEventOnTheNextRun(t *testing.T) {
	tx := beginTx(t)
	_, err := runApply(t, tx, newFixtureRepo(t, cleanConference), rio)
	require.NoError(t, err)
	old := importedID(t, tx)
	repo := newFixtureRepo(t, urlChanged())
	_, err = runApply(t, tx, repo, rio)
	require.NoError(t, err)
	var admin uint
	require.NoError(t, tx.Raw(`SELECT id FROM users WHERE role = 'admin' ORDER BY id LIMIT 1`).Scan(&admin).Error)
	if admin == 0 {
		require.NoError(t, tx.Raw(`SELECT system_user_id FROM sources WHERE key = 'se-deadlines'`).Scan(&admin).Error)
	}

	require.NoError(t, importer.ApproveMatch(context.Background(), tx, loadReviews(t, tx)[0].ID, admin))
	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Created)
	assert.Equal(t, 1, report.Updated)
	var website, status string
	require.NoError(t, tx.Raw(`SELECT website_url, status FROM events WHERE id = ?`, old).Row().Scan(&website, &status))
	assert.Equal(t, "https://icse2026.example.org", website)
	assert.Equal(t, "approved", status)
	rows := loadEvents(t, tx, "ICSE")
	require.Len(t, rows, 2)
	assert.Equal(t, "rejected", rows[1].Status, "the pending duplicate is retired")
	reviews := loadReviews(t, tx)
	assert.NotNil(t, reviews[0].ResolvedAt)
	var audits int64
	require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'event' AND entity_id = ? AND action = 'rejected' AND changed_by_id = ?`, rows[1].ID, admin).Scan(&audits).Error)
	assert.Equal(t, int64(1), audits)
}

// --- Flagging Events missing upstream (#15) ---

const secondConference = `
- name: FSE
  description: Foundations of Software Engineering
  year: 2026
  link: https://conf.researchr.org/home/fse-2026
  date: April 12-18, 2026
  place: Rio de Janeiro, Brazil
  tags: [CO]
  deadline: ["2025-07-18 23:59"]
`

// rewriteUpstream rewrites the fixture repo so it holds only conferences, as a new commit.
func rewriteUpstream(t *testing.T, repo, conferences string) {
	t.Helper()
	writeFile(t, filepath.Join(repo, "_data", "conferences.yml"), conferences)
	commitAll(t, repo)
}

func provenanceState(t *testing.T, tx *gorm.DB, eventName string) string {
	t.Helper()
	var state string
	require.NoError(t, tx.Raw(`SELECT ir.state FROM import_records ir JOIN events e ON e.id = ir.event_id WHERE e.name = ?`, eventName).Scan(&state).Error)
	return state
}

func TestRun_Apply_RecordAbsentFromALaterRunIsMarkedMissingAndItsEventStaysVisible(t *testing.T) {
	// Acceptance: a record absent from a later run is marked missing and its Event stays visible.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference+secondConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	rewriteUpstream(t, repo, cleanConference)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.Missing)
	assert.Equal(t, "missing", provenanceState(t, tx, "FSE"))
	assert.Equal(t, "active", provenanceState(t, tx, "ICSE"))
	fse := loadEvents(t, tx, "FSE")
	require.Len(t, fse, 1)
	assert.Equal(t, "approved", fse[0].Status, "the Event is neither hidden nor changed")
	var deleted bool
	require.NoError(t, tx.Raw(`SELECT deleted_at IS NOT NULL FROM events WHERE id = ?`, fse[0].ID).Scan(&deleted).Error)
	assert.False(t, deleted)
}

func TestRun_Apply_ReportListsMissingRecordsAndKeepsListingThemOnLaterRuns(t *testing.T) {
	// Acceptance: the report lists missing records.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference+secondConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	rewriteUpstream(t, repo, cleanConference)

	first, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	second, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)

	for _, report := range []importer.Report{first, second} {
		require.Len(t, report.MissingRecords, 1)
		assert.Equal(t, "FSE", report.MissingRecords[0].Name)
		assert.Contains(t, report.Text(), "FSE")
	}
}

func TestRun_Apply_RecordThatReappearsReturnsToActive(t *testing.T) {
	// Acceptance: a record that reappears returns to active state.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference+secondConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	rewriteUpstream(t, repo, cleanConference)
	_, err = runApply(t, tx, repo, rio)
	require.NoError(t, err)
	rewriteUpstream(t, repo, cleanConference+secondConference)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Missing)
	assert.Empty(t, report.MissingRecords)
	assert.Equal(t, "active", provenanceState(t, tx, "FSE"))
}

func TestRun_Apply_MarkingMissingAndReturningToActiveEachWriteOneAuditEntry(t *testing.T) {
	// Acceptance: marking missing writes an audit entry (once, however many runs see it missing).
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference+secondConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	fseID := loadEvents(t, tx, "FSE")[0].ID
	auditCount := func() int64 {
		var n int64
		require.NoError(t, tx.Raw(`SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'event' AND entity_id = ?`, fseID).Scan(&n).Error)
		return n
	}
	before := auditCount()
	rewriteUpstream(t, repo, cleanConference)

	_, err = runApply(t, tx, repo, rio)
	require.NoError(t, err)
	assert.Equal(t, before+1, auditCount())
	var entry struct {
		Action string
		Reason string
		User   string
	}
	require.NoError(t, tx.Raw(`SELECT a.action, a.reason, u.email AS "user" FROM audit_logs a JOIN users u ON u.id = a.changed_by_id
		WHERE a.entity_type = 'event' AND a.entity_id = ? ORDER BY a.id DESC LIMIT 1`, fseID).Scan(&entry).Error)
	assert.Equal(t, "updated", entry.Action)
	assert.Contains(t, entry.Reason, "no longer in the source")

	_, err = runApply(t, tx, repo, rio)
	require.NoError(t, err)
	assert.Equal(t, before+1, auditCount(), "a run that sees it still missing writes nothing")

	rewriteUpstream(t, repo, cleanConference+secondConference)
	_, err = runApply(t, tx, repo, rio)
	require.NoError(t, err)
	assert.Equal(t, before+2, auditCount())
}

func TestRun_Apply_HeldRecordStillUpstreamIsNotMarkedMissing(t *testing.T) {
	// A record that is present upstream but held for review this run was seen.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	rewriteUpstream(t, repo, strings.Replace(cleanConference, "April 12-18, 2026", "TBD", 1))

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 1, report.HeldForReview)
	assert.Equal(t, 0, report.Missing)
	assert.Equal(t, "active", provenanceState(t, tx, "ICSE"))
}

func TestRun_Apply_AnEmptyUpstreamDoesNotFlagEveryEventMissing(t *testing.T) {
	// A broken or emptied data file must not mass-flag the catalogue.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	rewriteUpstream(t, repo, "[]\n")

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Missing)
	assert.Equal(t, "active", provenanceState(t, tx, "ICSE"))
}

func TestRun_Apply_ARelinkedRecordIsNotMarkedMissing(t *testing.T) {
	// An Event matched by website (its stored key differs from the row's key) was seen.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE import_records SET source_key = 'old-key'`).Error)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Missing)
	assert.Equal(t, "active", provenanceState(t, tx, "ICSE"))
}

func TestRun_DryRun_ReportsMissingRecordsButChangesNothing(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference+secondConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	rewriteUpstream(t, repo, cleanConference)
	audits := count(t, tx, "audit_logs")

	report, err := runDry(t, tx, repo, rio, importer.DefaultLimits())

	require.NoError(t, err)
	require.Len(t, report.MissingRecords, 1)
	assert.Equal(t, "active", provenanceState(t, tx, "FSE"))
	assert.Equal(t, audits, count(t, tx, "audit_logs"))
}

func TestRun_Apply_AMissingEventAnAdminRejectedIsNotFlagged(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference+secondConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	require.NoError(t, tx.Exec(`UPDATE events SET status = 'rejected' WHERE name = 'FSE'`).Error)
	rewriteUpstream(t, repo, cleanConference)

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	assert.Equal(t, 0, report.Missing)
}

func TestRun_Apply_AMalformedRowStopsMissingDetectionBecauseItsKeyIsUnknown(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference+secondConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	rewriteUpstream(t, repo, cleanConference+"\n- name: Bad\n  year: not-a-number\n  tags: [CO]\n")

	report, err := runApply(t, tx, repo, rio)

	require.NoError(t, err)
	require.Equal(t, 1, report.Failed, "the malformed row is reported")
	assert.Equal(t, 0, report.Missing)
	assert.NotEmpty(t, report.MissingCheckSkipped, "the report says the check did not run")
	assert.Equal(t, "active", provenanceState(t, tx, "FSE"))
}

func TestReviewStore_ListMissing_ListsFlaggedEventsForAdminsAndNothingElse(t *testing.T) {
	// Acceptance (parent spec): a missing Event is "flagged for admin review", so an admin can list it.
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference+secondConference)
	_, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	store := importer.NewReviewStore(tx)
	before, err := store.ListMissing(context.Background())
	require.NoError(t, err)
	assert.Empty(t, before, "nothing is missing while both rows are upstream")
	rewriteUpstream(t, repo, cleanConference)
	_, err = runApply(t, tx, repo, rio)
	require.NoError(t, err)

	missing, err := store.ListMissing(context.Background())

	require.NoError(t, err)
	require.Len(t, missing, 1)
	assert.Equal(t, "FSE", missing[0].Event.Name)
	assert.Equal(t, loadEvents(t, tx, "FSE")[0].ID, missing[0].Event.ID)
	assert.Equal(t, "https://conf.researchr.org/home/fse-2026", missing[0].Event.WebsiteURL)
	assert.Equal(t, "se-deadlines", missing[0].Source)
	assert.False(t, missing[0].MissingSince.IsZero())

	rewriteUpstream(t, repo, cleanConference+secondConference)
	_, err = runApply(t, tx, repo, rio)
	require.NoError(t, err)
	after, err := store.ListMissing(context.Background())
	require.NoError(t, err)
	assert.Empty(t, after, "a record that is back upstream leaves the list")
}
