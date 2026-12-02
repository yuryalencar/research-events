package importer

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GeocodeStats are the geocoder counters shown in the run report.
type GeocodeStats struct {
	CacheHits     int `json:"cache_hits"`
	ProviderCalls int `json:"provider_calls"`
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
}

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
		return Location{}, err
	case err != nil:
		c.stats.Failures++
		return Location{}, err
	}

	// DoNothing on conflict: two runs racing to cache the same place is harmless.
	if err := c.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&geocodeCacheRow{
		PlaceKey: place.Key(), City: place.City, Region: place.Region, Country: place.Country,
		Latitude: loc.Latitude, Longitude: loc.Longitude,
		Precision: loc.Precision.String(), Provider: loc.Provider,
	}).Error; err != nil {
		return loc, fmt.Errorf("%w: write: %v", errCacheStore, err)
	}
	return loc, nil
}
