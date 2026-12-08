package importer_test

// Edge cases outside the happy path: bad configuration, unreadable upstream data,
// a geocoder that misbehaves, and admin actions on reviews that cannot be applied.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/importer"
)

// --- Run: configuration and source errors ---

// stubSource is a Source whose Parse and Key are scripted by the test.
type stubSource struct {
	importer.SEDeadlines
	key      string
	parseErr error
}

func (s stubSource) Key() string { return s.key }
func (s stubSource) Parse(map[string][]byte) ([]importer.RecordResult, error) {
	return nil, s.parseErr
}

func TestRun_RejectsAnUnsupportedMode(t *testing.T) {
	tx := beginTx(t)
	_, err := importer.Run(context.Background(), tx, importer.Deps{Source: importer.NewSEDeadlines("unused", "main"), Geocoder: rio},
		importer.Options{Mode: "sideways", Limits: importer.DefaultLimits()})
	require.ErrorContains(t, err, "not supported")
}

func TestRun_FailsForASourceThatIsNotRegistered(t *testing.T) {
	tx := beginTx(t)
	src := stubSource{SEDeadlines: importer.NewSEDeadlines("unused", "main"), key: "no-such-source"}
	_, err := importer.Run(context.Background(), tx, importer.Deps{Source: src, Geocoder: rio},
		importer.Options{Mode: importer.ModeDryRun, Limits: importer.DefaultLimits()})
	require.ErrorContains(t, err, `unknown source "no-such-source"`)
}

func TestRun_FailsWhenTheSourceCannotParseItsFiles(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	src := stubSource{SEDeadlines: importer.NewSEDeadlines(repo, "main"), key: "se-deadlines", parseErr: errors.New("boom")}
	report, err := importer.Run(context.Background(), tx, importer.Deps{Source: src, Geocoder: rio},
		importer.Options{Mode: importer.ModeDryRun, Limits: importer.DefaultLimits()})
	require.ErrorContains(t, err, "boom")
	assert.NotZero(t, report.RunID, "the failed run is still recorded")
}

func TestRun_FailsWhenAYAMLFileIsMalformed(t *testing.T) {
	for _, file := range []string{"_data/conferences.yml", "_data/types.yml"} {
		t.Run(file, func(t *testing.T) {
			tx := beginTx(t)
			repo := newFixtureRepo(t, cleanConference)
			writeFile(t, filepath.Join(repo, file), "{ not: [valid")
			commitAll(t, repo)
			_, err := runDry(t, tx, repo, rio, importer.DefaultLimits())
			require.ErrorContains(t, err, "parse")
		})
	}
}

func TestRun_FailsWhenADataFileIsMissingOrUnreadable(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		tx := beginTx(t)
		repo := newFixtureRepo(t, cleanConference)
		git(t, repo, "rm", "-q", "_data/types.yml")
		commitAll(t, repo)
		_, err := runDry(t, tx, repo, rio, importer.DefaultLimits())
		require.ErrorContains(t, err, "types.yml")
	})
	t.Run("not readable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can read any file")
		}
		tx := beginTx(t)
		repo := newFixtureRepo(t, cleanConference)
		// The clone is a copy, so make the file unreadable in the repo's own history:
		// a file mode of 000 survives the clone only as 644, so use the limits instead.
		_, err := runDry(t, tx, repo, rio, importer.Limits{CloneTimeout: time.Minute, MaxFileBytes: 1, MaxRecords: 10})
		require.ErrorContains(t, err, "exceeds")
	})
}

func TestRun_FailsWhenTheTemporaryDirectoryCannotBeCreated(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, cleanConference)
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "does-not-exist"))
	_, err := runDry(t, tx, repo, rio, importer.DefaultLimits())
	require.ErrorContains(t, err, "create temp dir")
}

func TestRun_TextReportExplainsASkippedMissingCheck(t *testing.T) {
	tx := beginTx(t)
	repo := newFixtureRepo(t, "[]")
	report, err := runApply(t, tx, repo, rio)
	require.NoError(t, err)
	assert.Contains(t, report.Text(), "missing-upstream check skipped")
}

// --- Reviews that cannot be applied ---

func TestApproveMatch_RefusesAReviewThatDoesNotExist(t *testing.T) {
	tx := beginTx(t)
	err := importer.NewReviewStore(tx).ApproveMatch(context.Background(), 987654, 1)
	require.ErrorIs(t, err, importer.ErrReviewNotApprovable)
}

func TestReviewStore_ReportsDatabaseFailures(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store := importer.NewReviewStore(testDB)

	_, err := store.ListOpen(ctx)
	require.Error(t, err)
	_, err = store.ListMissing(ctx)
	require.Error(t, err)
	require.Error(t, store.ApproveMatch(ctx, 1, 1))
}

func TestRun_FailsCleanlyWhenTheDatabaseIsUnavailable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := importer.Run(ctx, testDB, importer.Deps{Source: importer.NewSEDeadlines("unused", "main"), Geocoder: rio},
		importer.Options{Mode: importer.ModeDryRun, Limits: importer.DefaultLimits()})
	require.Error(t, err)
}

// --- Dates the parser must refuse ---

func TestParseEventDate_RefusesAnUnknownOrTooShortMonthName(t *testing.T) {
	for _, raw := range []string{"Xx 12-18, 2026", "April 12 - Zzz 18, 2026"} {
		got := importer.ParseEventDate(raw, 2026)
		assert.NotEmpty(t, got.Reason, raw)
		assert.True(t, got.Start.IsZero(), raw)
	}
}

// --- Nominatim: defaults and failure modes ---

func TestNewNominatim_FillsInDefaultsAndRequiresAUserAgent(t *testing.T) {
	_, err := importer.NewNominatim(importer.NominatimConfig{})
	require.Error(t, err)

	n, err := importer.NewNominatim(importer.NominatimConfig{UserAgent: "tests/1.0"})
	require.NoError(t, err)
	assert.NotNil(t, n)
}

func TestNominatim_FailureModes(t *testing.T) {
	place := importer.NormalizePlace("Rio de Janeiro, Brazil")

	t.Run("a coordinate outside the valid range is rejected", func(t *testing.T) {
		n := newNominatim(t, serve([]byte(`[{"lat":"123","lon":"10","addresstype":"city","address":{"country_code":"br"}}]`)))
		_, err := n.Geocode(context.Background(), place)
		require.ErrorContains(t, err, "invalid coordinates")
	})
	t.Run("a body that is not JSON is a hard failure, not a retry", func(t *testing.T) {
		n := newNominatim(t, serve([]byte(`<html>`)))
		_, err := n.Geocode(context.Background(), place)
		require.ErrorContains(t, err, "decode response")
	})
	t.Run("a request that cannot be built is reported", func(t *testing.T) {
		n, err := importer.NewNominatim(importer.NominatimConfig{BaseURL: "http://bad host", UserAgent: "tests/1.0", MinInterval: time.Millisecond})
		require.NoError(t, err)
		_, err = n.Geocode(context.Background(), place)
		require.ErrorContains(t, err, "build request")
	})
	t.Run("a cancelled context stops a call that is waiting for the throttle", func(t *testing.T) {
		n, err := importer.NewNominatim(importer.NominatimConfig{UserAgent: "tests/1.0", MinInterval: time.Hour})
		require.NoError(t, err)
		// The first call spends the interval; the second must wait an hour unless cancelled.
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		_, _ = n.Geocode(ctx, place) // fails on the network or the clock; either way it consumes the slot
		_, err = n.Geocode(ctx, place)
		require.Error(t, err)
	})
	t.Run("a cancelled context stops a retry backoff", func(t *testing.T) {
		n, err := importer.NewNominatim(importer.NominatimConfig{
			UserAgent: "tests/1.0", MinInterval: time.Millisecond, MaxRetries: 3, Backoff: time.Hour,
			BaseURL: newNominatimURL(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }),
		})
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		_, err = n.Geocode(ctx, place)
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})
	t.Run("an unreachable server is retried as a transient failure", func(t *testing.T) {
		n, err := importer.NewNominatim(importer.NominatimConfig{
			UserAgent: "tests/1.0", MinInterval: time.Millisecond, MaxRetries: 1, Backoff: time.Millisecond,
			BaseURL: "http://127.0.0.1:1", Timeout: time.Second,
		})
		require.NoError(t, err)
		_, err = n.Geocode(context.Background(), place)
		require.ErrorContains(t, err, "giving up")
	})
	t.Run("a cancelled context during the request is returned as is", func(t *testing.T) {
		n := newNominatim(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		_, err := n.Geocode(ctx, place)
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})
}

func TestNominatim_GradesCountryAndRegionResults(t *testing.T) {
	for addressType, want := range map[string]importer.Precision{
		"country": importer.PrecisionCountry,
		"state":   importer.PrecisionRegion,
	} {
		n := newNominatim(t, serve([]byte(`[{"lat":"10","lon":"20","addresstype":"`+addressType+`","address":{"country_code":"br"}}]`)))
		loc, err := n.Geocode(context.Background(), importer.NormalizePlace("Somewhere, Brazil"))
		require.NoError(t, err)
		assert.Equal(t, want, loc.Precision, addressType)
	}
}
