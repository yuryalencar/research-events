package importer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GeocodeStats are the geocoder counters shown in the run report.
type GeocodeStats struct {
	CacheHits     int `json:"cache_hits"`
	ProviderCalls int `json:"provider_calls"`
	NotFound      int `json:"not_found"`
	Ambiguous     int `json:"ambiguous"`
	Failures      int `json:"failures"`
}

// errCacheStore marks a failure of our own database, not of the provider. It
// fails the whole run instead of staging a single record.
var errCacheStore = errors.New("geocode cache unavailable")

type geocodeCacheRow struct {
	PlaceKey  string
	City      string
	Region    string
	Country   string
	Latitude  float64
	Longitude float64
	Precision string
	Provider  string
	Status    string
	CheckedAt time.Time
}

const (
	cacheFound    = "found"
	cacheNotFound = "not_found"

	// notFoundTTL is how long a "not found" answer is trusted. Found answers never expire.
	notFoundTTL = 30 * 24 * time.Hour
)

func (geocodeCacheRow) TableName() string { return "geocode_cache" }

// cachedGeocoder answers from the geocode_cache table first and only then asks
// the provider (if any). It is the Geocoder that Run hands to classification.
// Writing the cache is not an Event write, so it is allowed in a dry run.
type cachedGeocoder struct {
	db       *gorm.DB
	provider Geocoder // nil: cache only
	stats    *GeocodeStats
}

func (c cachedGeocoder) Geocode(ctx context.Context, place Place) (Location, error) {
	var row geocodeCacheRow
	err := c.db.WithContext(ctx).Where("place_key = ?", place.Key()).Take(&row).Error
	switch {
	case err == nil && row.Status == cacheNotFound && time.Since(row.CheckedAt) > notFoundTTL:
		// Expired "not found": fall through and ask the provider again.
	case err == nil && row.Status == cacheNotFound:
		c.stats.CacheHits++
		c.stats.NotFound++
		return Location{}, ErrPlaceNotFound
	case err == nil:
		c.stats.CacheHits++
		return Location{Latitude: row.Latitude, Longitude: row.Longitude,
			Precision: parsePrecision(row.Precision), Provider: row.Provider}, nil
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return Location{}, fmt.Errorf("%w: read: %v", errCacheStore, err)
	}

	if c.provider == nil {
		return Location{}, ErrGeocodingDisabled
	}

	c.stats.ProviderCalls++
	loc, err := c.provider.Geocode(ctx, place)
	switch {
	case errors.Is(err, ErrAmbiguousPlace):
		c.stats.Ambiguous++
		return Location{}, err
	case errors.Is(err, ErrPlaceNotFound):
		c.stats.NotFound++
		return Location{}, errors.Join(err, c.store(ctx, place, Location{}, cacheNotFound))
	case err != nil:
		c.stats.Failures++
		return Location{}, err
	}

	if err := c.store(ctx, place, loc, cacheFound); err != nil {
		return loc, err
	}
	return loc, nil
}

// store upserts a cache entry. Upsert (not DoNothing) so a refreshed, expired
// "not found" row is replaced; two runs racing on the same place stay harmless.
func (c cachedGeocoder) store(ctx context.Context, place Place, loc Location, status string) error {
	err := c.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "place_key"}}, UpdateAll: true,
	}).Create(&geocodeCacheRow{
		PlaceKey: place.Key(), City: place.City, Region: place.Region, Country: place.Country,
		Latitude: loc.Latitude, Longitude: loc.Longitude,
		Precision: loc.Precision.String(), Provider: loc.Provider,
		Status: status, CheckedAt: time.Now().UTC(),
	}).Error
	if err != nil {
		return fmt.Errorf("%w: write: %v", errCacheStore, err)
	}
	return nil
}
