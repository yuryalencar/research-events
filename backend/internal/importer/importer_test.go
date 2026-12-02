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

// fakeGeocoder resolves a fixed set of places at city precision.
type fakeGeocoder struct{ known map[string]importer.Location }

func (f fakeGeocoder) Geocode(_ context.Context, place string) (importer.Location, error) {
	if loc, ok := f.known[place]; ok {
		return loc, nil
	}
	return importer.Location{}, importer.ErrPlaceNotFound
}

var rio = fakeGeocoder{known: map[string]importer.Location{
	"Rio de Janeiro, Brazil": {Latitude: -22.9, Longitude: -43.2, Precision: importer.PrecisionCity},
}}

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
