package importer

import (
	"fmt"
	"strings"
)

// Place is a Source's free-form location split into city, optional region and
// country. Reason is empty when the place is complete enough to geocode;
// otherwise it says why the record must wait for review.
type Place struct {
	Raw     string
	City    string
	Region  string
	Country string
	Reason  string
}

// countryAliases maps common spellings to one canonical country name, so the
// geocode cache is keyed the same way whichever spelling a Source uses.
var countryAliases = map[string]string{
	"usa": "United States", "us": "United States", "u.s.": "United States", "u.s.a.": "United States",
	"united states of america": "United States",
	"uk":                       "United Kingdom", "u.k.": "United Kingdom", "great britain": "United Kingdom",
	"the netherlands": "Netherlands", "holland": "Netherlands",
	"czech republic": "Czechia",
	"korea":          "South Korea", "republic of korea": "South Korea",
	"turkey": "Türkiye",
	"uae":    "United Arab Emirates",
}

// NormalizePlace is a pure function: it never calls a geocoder.
// Incomplete or unusable places come back with a Reason rather than a guess.
func NormalizePlace(raw string) Place {
	out := Place{Raw: raw}
	text := strings.TrimSpace(raw)
	switch strings.ToLower(text) {
	case "":
		out.Reason = "place missing"
		return out
	case "tbd", "tba":
		out.Reason = "place is TBD"
		return out
	case "online", "virtual", "remote", "online only":
		out.Reason = "online-only conference (stays off the globe)"
		return out
	}

	parts := strings.Split(text, ",")
	for i := range parts {
		parts[i] = strings.Join(strings.Fields(parts[i]), " ")
	}
	switch len(parts) {
	case 1:
		out.City = parts[0]
		out.Reason = fmt.Sprintf("place %q has no country", raw)
	case 2:
		out.City, out.Country = parts[0], canonicalCountry(parts[1])
	case 3:
		out.City, out.Region, out.Country = parts[0], parts[1], canonicalCountry(parts[2])
	default:
		out.Reason = fmt.Sprintf("unrecognised place format %q", raw)
		return out
	}
	if out.Reason == "" && (out.City == "" || out.Country == "") {
		out.Reason = fmt.Sprintf("place %q has no country", raw)
	}
	// "Austin, TX": a two-letter code that is not a country alias is a state, so the country is missing.
	if out.Reason == "" && out.Region == "" && len(out.Country) == 2 {
		out.Reason = fmt.Sprintf("place %q has no country (%q looks like a state code)", raw, out.Country)
	}
	return out
}

func canonicalCountry(name string) string {
	if canonical, ok := countryAliases[strings.ToLower(name)]; ok {
		return canonical
	}
	return name
}

// Query is the normalised string handed to a geocoder.
func (p Place) Query() string {
	parts := make([]string, 0, 3)
	for _, s := range []string{p.City, p.Region, p.Country} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", ")
}

// Key is the geocode-cache key: the normalised query, lower-cased.
func (p Place) Key() string { return strings.ToLower(p.Query()) }
