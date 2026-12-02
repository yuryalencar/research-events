package importer_test

// Contract test for the Nominatim adapter: it runs against responses recorded
// from the real API (testdata/), served by a local httptest server. The live
// API is never called from tests.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/importer"
)

func recorded(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	return b
}

func newNominatim(t *testing.T, h http.HandlerFunc) *importer.Nominatim {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	n, err := importer.NewNominatim(importer.NominatimConfig{
		BaseURL: srv.URL, UserAgent: "research-events-test/1.0 (contract test)",
		MinInterval: time.Millisecond, MaxRetries: 2, Backoff: time.Millisecond, Timeout: time.Second,
	})
	require.NoError(t, err)
	return n
}

func serve(body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}
}

func TestNominatim_ResolvesARecordedCityResponse(t *testing.T) {
	var gotUA, gotQuery string
	n := newNominatim(t, func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotQuery = r.Header.Get("User-Agent"), r.URL.Query().Get("q")
		serve(recorded(t, "nominatim_rio.json"))(w, r)
	})

	loc, err := n.Geocode(context.Background(), importer.NormalizePlace("Rio de Janeiro, Brazil"))

	require.NoError(t, err)
	assert.InDelta(t, -22.911, loc.Latitude, 0.001)
	assert.InDelta(t, -43.209, loc.Longitude, 0.001)
	assert.Equal(t, importer.PrecisionCity, loc.Precision)
	assert.Equal(t, "nominatim", loc.Provider)
	assert.Equal(t, "Rio de Janeiro, Brazil", gotQuery)
	assert.Contains(t, gotUA, "research-events-test") // identifies the application
}

func TestNominatim_ReportsACountryOnlyResultAsCountryPrecision(t *testing.T) {
	n := newNominatim(t, serve(recorded(t, "nominatim_country.json")))

	loc, err := n.Geocode(context.Background(), importer.NormalizePlace("Somewhere, Brazil"))

	require.NoError(t, err)
	assert.Equal(t, importer.PrecisionCountry, loc.Precision)
}

func TestNominatim_EmptyResponseIsPlaceNotFound(t *testing.T) {
	n := newNominatim(t, serve([]byte("[]")))

	_, err := n.Geocode(context.Background(), importer.NormalizePlace("Nowhere, Brazil"))

	assert.ErrorIs(t, err, importer.ErrPlaceNotFound)
}

func TestNominatim_CandidatesInDifferentCountriesAreAmbiguous(t *testing.T) {
	body := `[{"lat":"1","lon":"1","addresstype":"city","address":{"country_code":"us"}},
	          {"lat":"2","lon":"2","addresstype":"city","address":{"country_code":"ca"}}]`
	n := newNominatim(t, serve([]byte(body)))

	_, err := n.Geocode(context.Background(), importer.NormalizePlace("London, Somewhere"))

	assert.ErrorIs(t, err, importer.ErrAmbiguousPlace)
}

func TestNominatim_RetriesTransientErrorsThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	n := newNominatim(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		serve(recorded(t, "nominatim_rio.json"))(w, r)
	})

	_, err := n.Geocode(context.Background(), importer.NormalizePlace("Rio de Janeiro, Brazil"))

	require.NoError(t, err)
	assert.EqualValues(t, 3, calls.Load())
}

func TestNominatim_GivesUpAfterBoundedRetries(t *testing.T) {
	var calls atomic.Int32
	n := newNominatim(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	})

	_, err := n.Geocode(context.Background(), importer.NormalizePlace("Rio de Janeiro, Brazil"))

	require.Error(t, err)
	assert.NotErrorIs(t, err, importer.ErrPlaceNotFound)
	assert.EqualValues(t, 3, calls.Load()) // first try + 2 retries
}

func TestNominatim_DoesNotRetryClientErrors(t *testing.T) {
	var calls atomic.Int32
	n := newNominatim(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	})

	_, err := n.Geocode(context.Background(), importer.NormalizePlace("Rio de Janeiro, Brazil"))

	require.Error(t, err)
	assert.EqualValues(t, 1, calls.Load())
}

func TestNominatim_ThrottlesConsecutiveCalls(t *testing.T) {
	var times []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		times = append(times, time.Now())
		serve([]byte("[]"))(w, r)
	}))
	t.Cleanup(srv.Close)
	n, err := importer.NewNominatim(importer.NominatimConfig{
		BaseURL: srv.URL, UserAgent: "ua", MinInterval: 80 * time.Millisecond, Timeout: time.Second,
	})
	require.NoError(t, err)

	n.Geocode(context.Background(), importer.NormalizePlace("A, Brazil"))
	n.Geocode(context.Background(), importer.NormalizePlace("B, Brazil"))

	require.Len(t, times, 2)
	assert.GreaterOrEqual(t, times[1].Sub(times[0]), 75*time.Millisecond)
}

func TestNewNominatim_RequiresAUserAgent(t *testing.T) {
	_, err := importer.NewNominatim(importer.NominatimConfig{BaseURL: "http://x"})
	assert.Error(t, err)
}

func TestNominatim_UnknownAddressTypeIsNotTreatedAsConfident(t *testing.T) {
	body := `[{"lat":"-3.1","lon":"-60.0","addresstype":"archipelago","address":{"country_code":"br"}}]`
	n := newNominatim(t, serve([]byte(body)))

	loc, err := n.Geocode(context.Background(), importer.NormalizePlace("Somewhere, Brazil"))

	require.NoError(t, err)
	assert.Less(t, loc.Precision, importer.PrecisionCity)
}

func TestNominatim_BuildingResultIsAddressPrecision(t *testing.T) {
	body := `[{"lat":"-3.1","lon":"-60.0","addresstype":"building","address":{"country_code":"br"}}]`
	n := newNominatim(t, serve([]byte(body)))

	loc, err := n.Geocode(context.Background(), importer.NormalizePlace("Somewhere, Brazil"))

	require.NoError(t, err)
	assert.Equal(t, importer.PrecisionAddress, loc.Precision)
}
