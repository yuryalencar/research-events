package importer

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// EventDate is the result of parsing a Source's free-form event date.
// Reason is empty when the date is usable; otherwise it says why the record
// must wait for review. Start/End may still be set when Reason is a year
// mismatch, so the report can show what was parsed.
type EventDate struct {
	Raw    string
	Start  time.Time
	End    time.Time
	Suffix string // recognised co-location suffix, kept for provenance
	Reason string
}

var (
	// "(co-located with FSE)" or a trailing "with ICSE 2026" / "co-located with FSE".
	// Other parentheticals such as "(Hybrid)" are deliberately not stripped: they
	// are not co-location, so the date stays unrecognised and the record is held.
	parenSuffix = regexp.MustCompile(`(?i)\s*\(((?:co-?located\s+)?with\s.*?)\)\s*$`)
	withSuffix  = regexp.MustCompile(`(?i)[\s,;]+((?:co-?located\s+)?with\s+.+)$`)

	// Month D[, YYYY] [- [Month] D[, YYYY]]
	datePattern = regexp.MustCompile(
		`^(?P<m1>[A-Za-z]+)\.?\s+(?P<d1>\d{1,2})(?:,?\s*(?P<y1>\d{4}))?` +
			`(?:\s*[-–—]\s*(?:(?P<m2>[A-Za-z]+)\.?\s+)?(?P<d2>\d{1,2})(?:,?\s*(?P<y2>\d{4}))?)?$`)

	months = map[string]time.Month{
		"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
		"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
	}
)

// ParseEventDate is a pure function: same input, same output, no I/O.
// It never guesses: TBD, missing, year-less and unrecognised values come back
// with a Reason and zero dates.
func ParseEventDate(raw string, sourceYear int) EventDate {
	out := EventDate{Raw: raw}
	text := strings.TrimSpace(raw)
	switch strings.ToLower(text) {
	case "":
		out.Reason = "event date missing"
		return out
	case "tbd", "tba", "to be determined", "to be announced":
		out.Reason = "event date is TBD"
		return out
	}

	text, out.Suffix = splitSuffix(text)

	m := datePattern.FindStringSubmatch(text)
	if m == nil {
		out.Reason = fmt.Sprintf("unrecognised event date format %q", raw)
		return out
	}
	g := func(name string) string { return m[datePattern.SubexpIndex(name)] }

	m1, ok1 := monthOf(g("m1"))
	m2, ok2 := m1, true // second part inherits the first part's month when omitted
	if g("m2") != "" {
		m2, ok2 = monthOf(g("m2"))
	}
	if !ok1 || !ok2 {
		out.Reason = fmt.Sprintf("unrecognised event date format %q", raw)
		return out
	}
	d1, _ := strconv.Atoi(g("d1"))
	d2 := d1 // a single date ends the day it starts
	if g("d2") != "" {
		d2, _ = strconv.Atoi(g("d2"))
	}
	y1, y2 := atoiOrZero(g("y1")), atoiOrZero(g("y2"))

	// A part without a year inherits the explicit one; never the Source's year.
	switch {
	case y1 == 0 && y2 == 0:
		out.Reason = fmt.Sprintf("event date %q has no year", raw)
		return out
	case y2 == 0:
		y2 = y1
	case y1 == 0:
		y1 = y2
		// "December 28 - January 2, 2027": the start can only be the year before.
		if m1 > m2 {
			y1--
		}
	}

	start, endOK1 := validDay(y1, m1, d1)
	end, endOK2 := validDay(y2, m2, d2)
	if !endOK1 || !endOK2 {
		out.Reason = fmt.Sprintf("unrecognised event date %q (no such day)", raw)
		return out
	}
	if end.Before(start) {
		out.Reason = fmt.Sprintf("event end date is before its start date in %q", raw)
		return out
	}
	out.Start, out.End = start, end
	if sourceYear != 0 && start.Year() != sourceYear {
		out.Reason = fmt.Sprintf("year mismatch: dates say %d, source says %d", start.Year(), sourceYear)
	}
	return out
}

// splitSuffix removes a recognised co-location suffix and returns it separately.
func splitSuffix(text string) (string, string) {
	if m := parenSuffix.FindStringSubmatch(text); m != nil {
		return strings.TrimSpace(text[:len(text)-len(m[0])]), strings.TrimSpace(m[1])
	}
	if m := withSuffix.FindStringSubmatch(text); m != nil {
		return strings.TrimSpace(text[:len(text)-len(m[0])]), strings.TrimSpace(m[1])
	}
	return text, ""
}

func monthOf(name string) (time.Month, bool) {
	name = strings.ToLower(name)
	if len(name) < 3 {
		return 0, false
	}
	mo, ok := months[name[:3]]
	return mo, ok
}

func atoiOrZero(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// validDay builds a date and rejects days that roll over (February 30).
func validDay(y int, m time.Month, d int) (time.Time, bool) {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return t, t.Year() == y && t.Month() == m && t.Day() == d
}
