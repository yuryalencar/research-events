package importer

import (
	"fmt"
	"strings"
	"time"
)

// Outcome of one record in a run.
type Outcome string

const (
	OutcomeCreated   Outcome = "created"   // in dry run: would be created
	OutcomeUnchanged Outcome = "unchanged" // already imported with identical data
	OutcomeHeld      Outcome = "held_for_review"
	OutcomeSkipped   Outcome = "skipped"
	OutcomeFailed    Outcome = "failed"
)

type RecordReport struct {
	Name    string  `json:"name"`
	Outcome Outcome `json:"outcome"`
	Reason  string  `json:"reason,omitempty"`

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
	RunID         uint           `json:"run_id"`
	Source        string         `json:"source"`
	Commit        string         `json:"commit"`
	Mode          Mode           `json:"mode"`
	StartedAt     time.Time      `json:"started_at"`
	FinishedAt    time.Time      `json:"finished_at"`
	Discovered    int            `json:"discovered"`
	Created       int            `json:"created"`
	Unchanged     int            `json:"unchanged"`
	HeldForReview int            `json:"held_for_review"`
	Skipped       int            `json:"skipped"`
	Failed        int            `json:"failed"`
	Geocoder      GeocodeStats   `json:"geocoder"`
	Records       []RecordReport `json:"records"`
}

func (r *Report) add(rec RecordReport) {
	r.Records = append(r.Records, rec)
	switch rec.Outcome {
	case OutcomeCreated:
		r.Created++
	case OutcomeUnchanged:
		r.Unchanged++
	case OutcomeHeld:
		r.HeldForReview++
	case OutcomeSkipped:
		r.Skipped++
	case OutcomeFailed:
		r.Failed++
	}
}

// Text renders the report for a human.
func (r Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Import run #%d (%s, %s) @ commit %s\n", r.RunID, r.Source, r.Mode, r.Commit)
	fmt.Fprintf(&b, "discovered=%d created=%d unchanged=%d held_for_review=%d skipped=%d failed=%d\n",
		r.Discovered, r.Created, r.Unchanged, r.HeldForReview, r.Skipped, r.Failed)
	fmt.Fprintf(&b, "geocoder: cache_hits=%d provider_calls=%d not_found=%d ambiguous=%d failures=%d\n",
		r.Geocoder.CacheHits, r.Geocoder.ProviderCalls, r.Geocoder.NotFound, r.Geocoder.Ambiguous, r.Geocoder.Failures)
	for _, rec := range r.Records {
		fmt.Fprintf(&b, "  - %s: %s", rec.Name, rec.Outcome)
		if rec.Reason != "" {
			fmt.Fprintf(&b, " (%s)", rec.Reason)
		}
		b.WriteString("\n")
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
