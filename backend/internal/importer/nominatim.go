package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const (
	nominatimPublicURL = "https://nominatim.openstreetmap.org"
	maxGeocodeResponse = 1 << 20 // 1 MiB: a search answer is a few KB; anything bigger is hostile or broken
)

// NominatimConfig configures the Nominatim adapter. The public instance's usage
// policy requires an identifying User-Agent and at most one request per second.
type NominatimConfig struct {
	BaseURL     string        // default: the public instance
	UserAgent   string        // required: identifies this application
	MinInterval time.Duration // minimum gap between requests (default 1s)
	MaxRetries  int           // retries after the first attempt, transient errors only
	Backoff     time.Duration // first retry delay; doubles each retry (default 2s)
	Timeout     time.Duration // per-request timeout (default 10s)
}

// Nominatim is a Geocoder backed by OpenStreetMap's Nominatim search API.
type Nominatim struct {
	cfg    NominatimConfig
	client *http.Client

	mu   sync.Mutex // serialises requests so the throttle is honoured
	last time.Time
}

func NewNominatim(cfg NominatimConfig) (*Nominatim, error) {
	if cfg.UserAgent == "" {
		return nil, errors.New("nominatim: a User-Agent identifying the application is required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = nominatimPublicURL
	}
	if cfg.MinInterval == 0 {
		cfg.MinInterval = time.Second
	}
	if cfg.Backoff == 0 {
		cfg.Backoff = 2 * time.Second
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	return &Nominatim{cfg: cfg, client: &http.Client{Timeout: cfg.Timeout}}, nil
}

type nominatimResult struct {
	Lat         string `json:"lat"`
	Lon         string `json:"lon"`
	AddressType string `json:"addresstype"`
	Address     struct {
		CountryCode string `json:"country_code"`
	} `json:"address"`
}

// errTransient marks failures worth retrying (network errors, 429, 5xx).
var errTransient = errors.New("transient geocoder error")

func (n *Nominatim) Geocode(ctx context.Context, place Place) (Location, error) {
	var lastErr error
	delay := n.cfg.Backoff
	for attempt := 0; attempt <= n.cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			if err := sleep(ctx, delay); err != nil {
				return Location{}, err
			}
			delay *= 2
		}
		results, err := n.search(ctx, place.Query())
		if err == nil {
			return interpret(results)
		}
		if !errors.Is(err, errTransient) {
			return Location{}, err // deterministic: retrying cannot help
		}
		lastErr = err
	}
	return Location{}, fmt.Errorf("nominatim: giving up after %d attempts: %w", n.cfg.MaxRetries+1, lastErr)
}

// search performs one throttled request.
func (n *Nominatim) search(ctx context.Context, query string) ([]nominatimResult, error) {
	if err := n.wait(ctx); err != nil {
		return nil, err
	}
	q := url.Values{"q": {query}, "format": {"jsonv2"}, "addressdetails": {"1"}, "limit": {"2"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, n.cfg.BaseURL+"/search?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("nominatim: build request: %w", err)
	}
	req.Header.Set("User-Agent", n.cfg.UserAgent)

	resp, err := n.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %v", errTransient, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return nil, fmt.Errorf("%w: status %d", errTransient, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("nominatim: unexpected status %d", resp.StatusCode)
	}
	var results []nominatimResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxGeocodeResponse)).Decode(&results); err != nil {
		return nil, fmt.Errorf("nominatim: decode response: %w", err)
	}
	return results, nil
}

// wait blocks until MinInterval has passed since the previous request started.
// Holding the mutex while sleeping is deliberate: it serialises callers.
func (n *Nominatim) wait(ctx context.Context) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if gap := n.cfg.MinInterval - time.Since(n.last); gap > 0 {
		if err := sleep(ctx, gap); err != nil {
			return err
		}
	}
	n.last = time.Now()
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// interpret picks the best candidate. Candidates in different countries are
// ambiguous; several in one country are fine, the first is Nominatim's best.
func interpret(results []nominatimResult) (Location, error) {
	if len(results) == 0 {
		return Location{}, ErrPlaceNotFound
	}
	best := results[0]
	for _, r := range results[1:] {
		if r.Address.CountryCode != best.Address.CountryCode {
			return Location{}, ErrAmbiguousPlace
		}
	}
	lat, errLat := strconv.ParseFloat(best.Lat, 64)
	lon, errLon := strconv.ParseFloat(best.Lon, 64)
	if errLat != nil || errLon != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return Location{}, fmt.Errorf("nominatim: invalid coordinates %q, %q", best.Lat, best.Lon)
	}
	return Location{Latitude: lat, Longitude: lon, Precision: precisionOf(best.AddressType), Provider: "nominatim"}, nil
}

// precisionOf maps Nominatim's address type to our precision grades.
func precisionOf(addressType string) Precision {
	switch addressType {
	case "country":
		return PrecisionCountry
	case "state", "region", "province", "county", "state_district":
		return PrecisionRegion
	case "city", "town", "village", "municipality", "district", "city_district",
		"suburb", "borough", "hamlet", "locality", "neighbourhood", "quarter":
		return PrecisionCity
	case "building", "house", "house_number", "road", "street", "amenity", "office",
		"shop", "tourism", "leisure", "man_made", "university", "college", "school":
		return PrecisionAddress
	}
	// Unknown types (island, archipelago, continent...) are never assumed to be
	// confident: they stay below city level and wait for review.
	return PrecisionUnknown
}
