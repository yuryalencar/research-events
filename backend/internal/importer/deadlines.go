package importer

import (
	"fmt"
	"strings"
	"time"
)

// Deadlines from se-deadlines are always Anywhere on Earth, and unlabelled ones
// are the paper submission deadline.
const (
	deadlineTimezone    = "AoE"
	deadlineDescription = "Submission deadline"
	deadlineLayout      = "2006-01-02 15:04"
	deadlineDateLayout  = "2006-01-02"
)

// ParsedDeadline is one usable upstream deadline, already split into the
// parts a Deadline stores.
type ParsedDeadline struct {
	Date     time.Time // midnight UTC of the calendar day
	Time     string    // "HH:MM"
	Timezone string
}

// Label renders the deadline the way the report shows it.
func (d ParsedDeadline) Label() string {
	return fmt.Sprintf("%s %s %s", d.Date.Format(deadlineDateLayout), d.Time, d.Timezone)
}

// ParseDeadlines turns the Source's raw deadline entries into ParsedDeadlines,
// keeping source order. Every entry that cannot be used adds a reason; such
// entries are never guessed or dropped silently, so the caller holds the whole
// record for review when any reason comes back.
func ParseDeadlines(raw []string) ([]ParsedDeadline, []string) {
	if len(raw) == 0 {
		return nil, []string{"no deadline"}
	}
	parsed := make([]ParsedDeadline, 0, len(raw))
	var reasons []string
	for _, entry := range raw {
		entry = strings.TrimSpace(entry)
		lower := strings.ToLower(entry)
		switch {
		case strings.Contains(lower, "rolling"):
			reasons = append(reasons, fmt.Sprintf("rolling deadline %q needs review", entry))
		case lower == "tba" || lower == "tbd":
			reasons = append(reasons, "deadline is TBA")
		default:
			t, err := time.Parse(deadlineLayout, entry)
			if err != nil {
				reasons = append(reasons, fmt.Sprintf("deadline %q is not YYYY-MM-DD HH:MM", entry))
				continue
			}
			parsed = append(parsed, ParsedDeadline{
				Date:     time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC),
				Time:     t.Format("15:04"),
				Timezone: deadlineTimezone,
			})
		}
	}
	return parsed, reasons
}
