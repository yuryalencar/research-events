package importer

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Outcome of one record in a run.
type Outcome string

const (
	OutcomeCreated   Outcome = "created"          // in dry run: would be created
	OutcomeUnchanged Outcome = "unchanged"        // already imported with identical data
	OutcomeUpdated   Outcome = "updated"          // importer-owned fields changed (applied from upstream)
	OutcomeConflict  Outcome = "conflict"         // changed upstream and by an admin; the admin's value is kept
	OutcomeDuplicate Outcome = "duplicate_review" // may duplicate another Event: pending until an admin decides
	OutcomeHeld      Outcome = "held_for_review"
	OutcomeSkipped   Outcome = "skipped"
	OutcomeFailed    Outcome = "failed"
)

type RecordReport struct {
	Name    string  `json:"name"`
	Outcome Outcome `json:"outcome"`
	Reason  string  `json:"reason,omitempty"`
	// ReasonCodes are the stable categories behind Reason (held records only).
	ReasonCodes []string `json:"reason_codes,omitempty"`
	OutOfScope  bool     `json:"out_of_scope,omitempty"`
	// EventID is the Event this record created or was matched to (apply mode).
	EventID uint `json:"event_id,omitempty"`
	// PossibleMatch names an existing Event that looks like this record but was not
	// matched by key or website. It is only reported, never merged.
	PossibleMatch string `json:"possible_match,omitempty"`
	// MatchKind says what the possible match is: "duplicate" or "url_change".
	MatchKind ReviewKind `json:"match_kind,omitempty"`

	// Fields an update changed, and fields left in conflict (updated/conflict outcomes).
	UpdatedFields  []string `json:"updated_fields,omitempty"`
	ConflictFields []string `json:"conflict_fields,omitempty"`

	reasons []heldReason // code + text pairs, stored with a staged record

	// Parsed values, shown so an admin can check them before anything is applied.
	StartDate  string   `json:"start_date,omitempty"`
	EndDate    string   `json:"end_date,omitempty"`
	DateSuffix string   `json:"date_suffix,omitempty"` // co-location suffix, kept as provenance
	Deadlines  []string `json:"deadlines,omitempty"`
	City       string   `json:"city,omitempty"`
	Region     string   `json:"region,omitempty"`
	Country    string   `json:"country,omitempty"`
	Latitude   float64  `json:"latitude,omitempty"`
	Longitude  float64  `json:"longitude,omitempty"`
}

// Report is the result of a run: human-readable via Text, machine-readable via JSON.
type Report struct {
	RunID         uint      `json:"run_id"`
	Source        string    `json:"source"`
	Commit        string    `json:"commit"`
	Mode          Mode      `json:"mode"`
	StartedAt     time.Time `json:"started_at"`
	FinishedAt    time.Time `json:"finished_at"`
	Discovered    int       `json:"discovered"`
	Created       int       `json:"created"`
	Updated       int       `json:"updated"`
	Unchanged     int       `json:"unchanged"`
	Conflicts     int       `json:"conflicts"`
	HeldForReview int       `json:"held_for_review"`
	// Duplicates counts records waiting for an admin because they may duplicate an
	// existing Event (or be its URL change); they are not part of HeldForReview.
	Duplicates int `json:"duplicates"`
	Skipped    int `json:"skipped"`
	// OutOfScope counts journals and workshops; they are also part of Skipped.
	OutOfScope int `json:"out_of_scope"`
	// HeldByReason counts held records per reason code. A record held for
	// several reasons is counted under each, so the sum can exceed HeldForReview.
	HeldByReason map[string]int `json:"held_by_reason"`
	Failed       int            `json:"failed"`
	// Missing counts imported Events whose upstream row is gone (including ones
	// flagged by earlier runs); they stay visible and are listed in MissingRecords.
	Missing        int             `json:"missing"`
	MissingRecords []MissingRecord `json:"missing_records,omitempty"`
	// MissingCheckSkipped explains why absence was not checked, so "0 missing" is never
	// mistaken for "checked and none".
	MissingCheckSkipped string         `json:"missing_check_skipped,omitempty"`
	Geocoder            GeocodeStats   `json:"geocoder"`
	Records             []RecordReport `json:"records"`
}

func (r *Report) add(rec RecordReport) {
	r.Records = append(r.Records, rec)
	switch rec.Outcome {
	case OutcomeCreated:
		r.Created++
	case OutcomeUpdated:
		r.Updated++
	case OutcomeUnchanged:
		r.Unchanged++
	case OutcomeConflict:
		r.Conflicts++
	case OutcomeDuplicate:
		r.Duplicates++
	case OutcomeHeld:
		r.HeldForReview++
		if r.HeldByReason == nil {
			r.HeldByReason = map[string]int{}
		}
		for _, code := range rec.ReasonCodes {
			r.HeldByReason[code]++
		}
	case OutcomeSkipped:
		r.Skipped++
		if rec.OutOfScope {
			r.OutOfScope++
		}
	case OutcomeFailed:
		r.Failed++
	}
}

func (r *Report) addMissing(m MissingRecord) {
	r.Missing++
	r.MissingRecords = append(r.MissingRecords, m)
}

// Text renders the report for a human.
func (r Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Import run #%d (%s, %s) @ commit %s\n", r.RunID, r.Source, r.Mode, r.Commit)
	fmt.Fprintf(&b, "discovered=%d created=%d updated=%d unchanged=%d conflicts=%d duplicates=%d held_for_review=%d skipped=%d out_of_scope=%d failed=%d\n",
		r.Discovered, r.Created, r.Updated, r.Unchanged, r.Conflicts, r.Duplicates, r.HeldForReview, r.Skipped, r.OutOfScope, r.Failed)
	if len(r.HeldByReason) > 0 {
		codes := make([]string, 0, len(r.HeldByReason))
		for code := range r.HeldByReason {
			codes = append(codes, code)
		}
		sort.Strings(codes)
		parts := make([]string, 0, len(codes))
		for _, code := range codes {
			parts = append(parts, fmt.Sprintf("%s=%d", code, r.HeldByReason[code]))
		}
		fmt.Fprintf(&b, "held by reason: %s\n", strings.Join(parts, " "))
	}
	if r.MissingCheckSkipped != "" {
		fmt.Fprintf(&b, "%s\n", r.MissingCheckSkipped)
	}
	if r.Missing > 0 {
		fmt.Fprintf(&b, "missing upstream (Events stay visible, please review): %d\n", r.Missing)
		for _, m := range r.MissingRecords {
			fmt.Fprintf(&b, "  ! %s (event #%d)\n", m.Name, m.EventID)
		}
	}
	fmt.Fprintf(&b, "geocoder: cache_hits=%d provider_calls=%d not_found=%d ambiguous=%d failures=%d\n",
		r.Geocoder.CacheHits, r.Geocoder.ProviderCalls, r.Geocoder.NotFound, r.Geocoder.Ambiguous, r.Geocoder.Failures)
	for _, rec := range r.Records {
		fmt.Fprintf(&b, "  - %s: %s", rec.Name, rec.Outcome)
		if rec.Reason != "" {
			fmt.Fprintf(&b, " (%s)", rec.Reason)
		}
		b.WriteString("\n")
		if rec.PossibleMatch != "" {
			fmt.Fprintf(&b, "      %s match (not merged): %s\n", rec.MatchKind, rec.PossibleMatch)
		}
		if rec.StartDate != "" {
			fmt.Fprintf(&b, "      dates: %s to %s", rec.StartDate, rec.EndDate)
			if rec.DateSuffix != "" {
				fmt.Fprintf(&b, " [%s]", rec.DateSuffix)
			}
			b.WriteString("\n")
		}
		if len(rec.Deadlines) > 0 {
			fmt.Fprintf(&b, "      deadlines: %s\n", strings.Join(rec.Deadlines, "; "))
		}
		if rec.City != "" {
			fmt.Fprintf(&b, "      place: %s, %s", rec.City, rec.Country)
			if rec.Latitude != 0 || rec.Longitude != 0 {
				fmt.Fprintf(&b, " (%.4f, %.4f)", rec.Latitude, rec.Longitude)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}
