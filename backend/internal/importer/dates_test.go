package importer_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/yuryalencar/research-events/internal/importer"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// Table-driven, using value shapes seen in se-deadlines' `date` field.
func TestParseEventDate(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		sourceYear int
		start, end time.Time
		suffix     string
		reason     string // substring of the review reason; empty means clean
	}{
		{name: "single date", raw: "October 5, 2026", sourceYear: 2026, start: day(2026, 10, 5), end: day(2026, 10, 5)},
		{name: "range in one month", raw: "April 12-18, 2026", sourceYear: 2026, start: day(2026, 4, 12), end: day(2026, 4, 18)},
		{name: "range with spaces", raw: "July 5 - 9, 2026", sourceYear: 2026, start: day(2026, 7, 5), end: day(2026, 7, 9)},
		{name: "range across months", raw: "April 25 - May 1, 2027", sourceYear: 2027, start: day(2027, 4, 25), end: day(2027, 5, 1)},
		{name: "en dash", raw: "June 28 – July 2, 2026", sourceYear: 2026, start: day(2026, 6, 28), end: day(2026, 7, 2)},
		{name: "first part missing year inherits the explicit year", raw: "June 28 - July 2, 2026", sourceYear: 2026, start: day(2026, 6, 28), end: day(2026, 7, 2)},
		{name: "range across years, start inherits the year before", raw: "December 28 - January 2, 2027", sourceYear: 2026, start: day(2026, 12, 28), end: day(2027, 1, 2)},
		{name: "both years explicit", raw: "December 28, 2026 - January 2, 2027", sourceYear: 2026, start: day(2026, 12, 28), end: day(2027, 1, 2)},
		{name: "abbreviated months", raw: "Sept. 14-18, 2026", sourceYear: 2026, start: day(2026, 9, 14), end: day(2026, 9, 18)},
		{name: "parenthesised co-location suffix is stripped and kept", raw: "April 12-18, 2026 (co-located with ICSE 2026)", sourceYear: 2026, start: day(2026, 4, 12), end: day(2026, 4, 18), suffix: "co-located with ICSE 2026"},
		{name: "bare with-suffix is stripped and kept", raw: "April 12-18, 2026 with ICSE 2026", sourceYear: 2026, start: day(2026, 4, 12), end: day(2026, 4, 18), suffix: "with ICSE 2026"},
		{name: "non co-location parenthetical is not mislabelled as a suffix", raw: "April 12-18, 2026 (Hybrid)", sourceYear: 2026, reason: "unrecognised"},
		{name: "TBD", raw: "TBD", sourceYear: 2026, reason: "TBD"},
		{name: "missing", raw: "  ", sourceYear: 2026, reason: "missing"},
		{name: "no year is never guessed", raw: "April 12-18", sourceYear: 2026, reason: "year"},
		{name: "unrecognised format", raw: "spring 2026", sourceYear: 2026, reason: "unrecognised"},
		{name: "impossible day", raw: "February 30, 2026", sourceYear: 2026, reason: "unrecognised"},
		{name: "end before start", raw: "April 18-12, 2026", sourceYear: 2026, reason: "before"},
		{name: "year mismatch keeps the parsed dates", raw: "April 12-18, 2027", sourceYear: 2026, start: day(2027, 4, 12), end: day(2027, 4, 18), reason: "year mismatch"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := importer.ParseEventDate(tc.raw, tc.sourceYear)
			if tc.reason == "" {
				assert.Empty(t, got.Reason)
			} else {
				assert.Contains(t, got.Reason, tc.reason)
			}
			assert.Equal(t, tc.start, got.Start)
			assert.Equal(t, tc.end, got.End)
			assert.Equal(t, tc.suffix, got.Suffix)
			assert.Equal(t, tc.raw, got.Raw)
		})
	}
}

func TestParseEventDate_SameInputTwiceGivesSameOutput(t *testing.T) {
	assert.Equal(t, importer.ParseEventDate("April 12-18, 2026", 2026), importer.ParseEventDate("April 12-18, 2026", 2026))
}
