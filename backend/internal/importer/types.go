package importer

import (
	"context"
	"errors"
	"time"
)

// --- Modes and limits ---

// Mode says whether a run may write Events. Only dry run exists so far.
type Mode string

const (
	ModeDryRun Mode = "dry-run"
	ModeApply  Mode = "apply"
)

// Limits bound what a hostile or broken upstream can make us consume.
type Limits struct {
	CloneTimeout time.Duration
	MaxFileBytes int64
	MaxRecords   int
}

func DefaultLimits() Limits {
	return Limits{CloneTimeout: 2 * time.Minute, MaxFileBytes: 5 << 20, MaxRecords: 10000}
}

// Options configures one run.
type Options struct {
	Mode   Mode
	Limits Limits
}

// --- Source, geocoder ---

// Record is one upstream row, already mapped to our vocabulary by a Source.
type Record struct {
	Name       string
	FullName   string
	Year       int
	WebsiteURL string
	Place      string
	Note       string
	Deadlines  []string
}

// RecordResult is one parsed row: a Record, a skip (out of scope) or a parse error.
type RecordResult struct {
	Name    string
	Record  *Record
	Skipped string // non-empty: out-of-scope reason
	Err     error  // non-nil: malformed row
}

// Source knows where its data lives and how to read it. It never touches the
// network or the filesystem itself, so a new Source is a small, pure parser.
// Interfaces belong to the consumer (this package), so Source is declared here.
type Source interface {
	Key() string
	RepoURL() string
	Branch() string
	// DataFiles are the only paths read from the clone, relative to its root.
	DataFiles() []string
	Parse(files map[string][]byte) ([]RecordResult, error)
}

// Precision grades how exact a geocoding result is.
type Precision int

const (
	PrecisionUnknown Precision = iota
	PrecisionCountry
	PrecisionCity
	PrecisionAddress
)

// Location is a geocoding result.
type Location struct {
	Latitude, Longitude float64
	Precision           Precision
}

// ErrPlaceNotFound means the geocoder has no answer for the place.
var ErrPlaceNotFound = errors.New("place not found")

// Geocoder is provider-neutral so Nominatim can be replaced later.
type Geocoder interface {
	Geocode(ctx context.Context, place string) (Location, error)
}

// UnavailableGeocoder answers nothing; records stay held for review.
// It stands in until the real geocoder lands.
type UnavailableGeocoder struct{}

func (UnavailableGeocoder) Geocode(context.Context, string) (Location, error) {
	return Location{}, ErrPlaceNotFound
}

// Deps are the collaborators injected into Run.
type Deps struct {
	Source   Source
	Geocoder Geocoder
}
