package importer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/yuryalencar/research-events/internal/importer"
)

// Table-driven, using value shapes seen in se-deadlines' `place` field.
func TestNormalizePlace(t *testing.T) {
	tests := []struct {
		name                  string
		raw                   string
		city, region, country string
		query                 string
		reason                string // substring; empty means resolvable
	}{
		{name: "city and country", raw: "Dublin, Ireland", city: "Dublin", country: "Ireland", query: "Dublin, Ireland"},
		{name: "city, region and country", raw: "Oakland, California, United States", city: "Oakland", region: "California", country: "United States", query: "Oakland, California, United States"},
		{name: "extra whitespace is trimmed", raw: "  Rio de Janeiro ,  Brazil ", city: "Rio de Janeiro", country: "Brazil", query: "Rio de Janeiro, Brazil"},
		{name: "USA alias", raw: "Seattle, WA, USA", city: "Seattle", region: "WA", country: "United States", query: "Seattle, WA, United States"},
		{name: "UK alias", raw: "Edinburgh, UK", city: "Edinburgh", country: "United Kingdom", query: "Edinburgh, United Kingdom"},
		{name: "The Netherlands alias", raw: "Amsterdam, The Netherlands", city: "Amsterdam", country: "Netherlands", query: "Amsterdam, Netherlands"},
		{name: "city only is incomplete", raw: "Rio de Janeiro", reason: "country"},
		{name: "state abbreviation instead of country is incomplete", raw: "Austin, TX", reason: "country"},
		{name: "online only", raw: "Online", reason: "online"},
		{name: "virtual only", raw: "Virtual", reason: "online"},
		{name: "TBD", raw: "TBD", reason: "TBD"},
		{name: "missing", raw: "", reason: "missing"},
		{name: "empty part", raw: "Dublin, ", reason: "country"},
		{name: "too many parts", raw: "A, B, C, D, E", reason: "unrecognised"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := importer.NormalizePlace(tc.raw)
			if tc.reason == "" {
				assert.Empty(t, got.Reason)
				assert.Equal(t, tc.city, got.City)
				assert.Equal(t, tc.region, got.Region)
				assert.Equal(t, tc.country, got.Country)
				assert.Equal(t, tc.query, got.Query())
			} else {
				assert.Contains(t, got.Reason, tc.reason)
			}
			assert.Equal(t, tc.raw, got.Raw)
		})
	}
}

func TestPlaceKey_IsCaseAndSpacingInsensitive(t *testing.T) {
	a := importer.NormalizePlace("Rio de Janeiro, Brazil").Key()
	b := importer.NormalizePlace("rio  de janeiro ,BRAZIL").Key()
	assert.Equal(t, a, b)
}
