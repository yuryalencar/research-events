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
	// ResumeRunID, when set, continues that earlier apply run instead of starting a
	// new one: records it already finished are skipped, the rest are processed.
	ResumeRunID uint
	// Retry bounds the retries of transient clone and database errors. The zero value
	// tries once; geocoder retries are configured on the geocoder itself.
	Retry RetryPolicy
}

// --- Source, geocoder ---

// Record is one upstream row, already mapped to our vocabulary by a Source.
type Record struct {
	// SourceKey is the Source's stable identity for the row (matching step 1).
	SourceKey  string
	Name       string
	FullName   string
	Year       int
	WebsiteURL string
	Place      string
	Date       string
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
	// TopicSlugs are the Topics every Event imported from this Source belongs to.
	TopicSlugs() []string
	// DataFiles are the only paths read from the clone, relative to its root.
	DataFiles() []string
	Parse(files map[string][]byte) ([]RecordResult, error)
}

// Precision grades how exact a geocoding result is. Order matters:
// a result is confident when it is at least PrecisionCity.
type Precision int

const (
	PrecisionUnknown Precision = iota
	PrecisionCountry
	PrecisionRegion
	PrecisionCity
	PrecisionAddress
)

var precisionNames = map[Precision]string{
	PrecisionUnknown: "unknown", PrecisionCountry: "country", PrecisionRegion: "region",
	PrecisionCity: "city", PrecisionAddress: "address",
}

func (p Precision) String() string { return precisionNames[p] }

func parsePrecision(s string) Precision {
	for p, name := range precisionNames {
		if name == s {
			return p
		}
	}
	return PrecisionUnknown
}

// Location is a geocoding result.
type Location struct {
	Latitude, Longitude float64
	Precision           Precision
	Provider            string
}

var (
	// ErrPlaceNotFound means the geocoder has no answer for the place.
	ErrPlaceNotFound = errors.New("place not found")
	// ErrAmbiguousPlace means the geocoder found several different candidates.
	ErrAmbiguousPlace = errors.New("place is ambiguous")
	// ErrGeocodingDisabled means the place is not cached and no provider was supplied.
	ErrGeocodingDisabled = errors.New("geocoding is not enabled")
)

// Geocoder is provider-neutral so Nominatim can be replaced later. It receives
// an already-normalised Place, never a raw string.
type Geocoder interface {
	Geocode(ctx context.Context, place Place) (Location, error)
}

// Deps are the collaborators injected into Run. A nil Geocoder means
// "cache only": known places resolve, unknown ones wait for review.
type Deps struct {
	Source   Source
	Geocoder Geocoder
}
