package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// --- Importer-owned fields ---
//
// A re-import is a three-way merge per field, like `git merge`:
//
//	base     what the importer last wrote (import_records.synced), the common ancestor
//	current  what the Event holds now (a human may have edited it)
//	upstream what the Source says now
//
// current == base means no human touched the field, so upstream may overwrite it.
// current != base and upstream == base means only the human changed it: keep it.
// All three differ: both sides changed it, which is a conflict for an admin.
//
// Only fields the importer writes are merged. Tier, Topics, Summary, Status and
// Deadlines belong to people (or to a later ticket) and are never touched here.

const (
	fieldName        = "name"
	fieldFullName    = "full_name"
	fieldNote        = "note"
	fieldWebsite     = "website_url"
	fieldCity        = "city"
	fieldCountry     = "country"
	fieldStartDate   = "start_date"
	fieldEndDate     = "end_date"
	fieldCoordinates = "coordinates"

	// keyPrecision is not a field: it stores how exact the baseline coordinates are.
	keyPrecision = "precision"
)

// fieldValues maps a field key to its canonical text. Text keeps the baseline
// storable as JSON and makes "same value" a plain string comparison.
type fieldValues map[string]string

// syncField says how to read one field from an Event and from a candidate, and
// which Event columns a candidate value is written to.
type syncField struct {
	key     string
	fromRow func(model.Event) string
	fromRec func(candidate) string
	columns func(candidate) map[string]any
	// geocoded marks a value that comes from a geocoder, not from the Source's own
	// data: a human's value wins silently (no conflict) and precision is compared.
	geocoded bool
}

func textField(key, column string, get func(model.Event) string, rec func(candidate) string) syncField {
	return syncField{key: key, fromRow: get, fromRec: rec,
		columns: func(c candidate) map[string]any { return map[string]any{column: rec(c)} }}
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func dateField(key, column string, get func(model.Event) time.Time, rec func(candidate) time.Time) syncField {
	return syncField{
		key:     key,
		fromRow: func(e model.Event) string { return formatTime(get(e)) },
		fromRec: func(c candidate) string { return formatTime(rec(c)) },
		columns: func(c candidate) map[string]any { return map[string]any{column: rec(c)} },
	}
}

func coordinates(lat, lng float64) string { return fmt.Sprintf("%.6f,%.6f", lat, lng) }

// syncFields is ordered, so audit diffs and reports list fields consistently.
var syncFields = []syncField{
	textField(fieldName, "name", func(e model.Event) string { return e.Name }, func(c candidate) string { return c.Record.Name }),
	textField(fieldFullName, "full_name", func(e model.Event) string { return e.FullName }, func(c candidate) string { return c.Record.FullName }),
	textField(fieldNote, "note", func(e model.Event) string { return e.Note }, func(c candidate) string { return c.Record.Note }),
	textField(fieldWebsite, "website_url", func(e model.Event) string { return e.WebsiteURL }, func(c candidate) string { return c.Record.WebsiteURL }),
	textField(fieldCity, "city", func(e model.Event) string { return e.City }, func(c candidate) string { return c.Place.City }),
	textField(fieldCountry, "country", func(e model.Event) string { return e.Country }, func(c candidate) string { return c.Place.Country }),
	dateField(fieldStartDate, "start_date", func(e model.Event) time.Time { return e.StartDate }, func(c candidate) time.Time { return c.Date.Start }),
	dateField(fieldEndDate, "end_date", func(e model.Event) time.Time { return e.EndDate }, func(c candidate) time.Time { return c.Date.End }),
	{
		key:      fieldCoordinates,
		geocoded: true,
		fromRow:  func(e model.Event) string { return coordinates(e.Latitude, e.Longitude) },
		fromRec:  func(c candidate) string { return coordinates(c.Location.Latitude, c.Location.Longitude) },
		columns: func(c candidate) map[string]any {
			return map[string]any{"latitude": c.Location.Latitude, "longitude": c.Location.Longitude}
		},
	},
}

// precision is the grade of the stored coordinates; missing or unknown reads as the lowest.
func (v fieldValues) precision() Precision { return parsePrecision(v[keyPrecision]) }

func eventValues(e model.Event) fieldValues {
	out := fieldValues{}
	for _, f := range syncFields {
		out[f.key] = f.fromRow(e)
	}
	return out
}

// upstreamValues is the baseline a candidate would produce, precision included.
func upstreamValues(c candidate) fieldValues {
	out := fieldValues{keyPrecision: c.Location.Precision.String()}
	for _, f := range syncFields {
		out[f.key] = f.fromRec(c)
	}
	return out
}

// --- Planning (pure) ---

// fieldDiff is one field seen from all three sides of the merge. For a change,
// Current is the value being replaced and Upstream the new one.
type fieldDiff struct{ Field, Base, Current, Upstream string }

// syncPlan is the outcome of merging one candidate into one Event.
type syncPlan struct {
	Changes   []fieldDiff  // untouched fields upstream changed: to be written
	Conflicts []fieldDiff  // changed on both sides: kept as the human left them
	Baseline  fieldValues  // what to store as the new common ancestor
	Deadlines deadlinePlan // Deadlines sync by their own rules (deadline_sync.go)
}

// updated lists everything a run writes to the Event: fields and, if any, deadlines.
func (p syncPlan) updated() []string {
	out := names(p.Changes)
	if p.Deadlines.changed() {
		out = append(out, fieldDeadlines)
	}
	return out
}

// conflicted lists the open conflicts, an ambiguous deadline match included.
func (p syncPlan) conflicted() []fieldDiff {
	if p.Deadlines.Ambiguous != nil {
		return append(append([]fieldDiff{}, p.Conflicts...), *p.Deadlines.Ambiguous)
	}
	return p.Conflicts
}

// planSync decides, field by field, what a run may do. It reads nothing and writes
// nothing, so every rule is a plain input/output case. A nil base means "unknown":
// no field can be proven untouched, so any difference is a conflict.
//
// Coordinates have one extra rule: human-set coordinates are never replaced by a
// geocode (they win silently, without a conflict, because the geocoder is not an
// upstream opinion), and a lower-precision geocode never replaces more exact ones.
func planSync(base, current, upstream fieldValues) syncPlan {
	plan := syncPlan{Baseline: fieldValues{}}
	for _, f := range syncFields {
		key := f.key
		cur, up := current[key], upstream[key]
		b, known := base[key]
		switch {
		case cur == up:
			plan.Baseline[key] = up
		case known && cur == b:
			if f.geocoded && upstream.precision() < base.precision() {
				plan.Baseline[key] = b
				continue
			}
			plan.Changes = append(plan.Changes, fieldDiff{key, b, cur, up})
			plan.Baseline[key] = up
		case f.geocoded:
			if known {
				plan.Baseline[key] = b
			}
		case known && up == b:
			plan.Baseline[key] = b // only a human changed it
		default:
			plan.Conflicts = append(plan.Conflicts, fieldDiff{key, b, cur, up})
			if known {
				plan.Baseline[key] = b
			}
		}
	}
	// The baseline precision follows the coordinates it describes.
	switch {
	case plan.Baseline[fieldCoordinates] == "":
	case plan.Baseline[fieldCoordinates] == upstream[fieldCoordinates]:
		plan.Baseline[keyPrecision] = upstream[keyPrecision]
	case base[keyPrecision] != "":
		plan.Baseline[keyPrecision] = base[keyPrecision]
	}
	return plan
}

// planFor loads the stored baseline of an Event and plans the merge. It writes nothing.
func planFor(ctx context.Context, db *gorm.DB, e model.Event, owner uint, c candidate) (syncPlan, error) {
	// Scan into a struct rather than .Row().Scan(): a failed query then comes back as
	// an ordinary error, and an Event without a provenance row simply has no baseline.
	var stored struct{ Synced []byte }
	err := db.WithContext(ctx).Raw(`SELECT synced FROM import_records WHERE event_id = ?`, e.ID).Scan(&stored).Error
	if err != nil {
		return syncPlan{}, fmt.Errorf("load sync baseline: %w", err)
	}
	var base fieldValues
	if len(stored.Synced) > 0 {
		if err := json.Unmarshal(stored.Synced, &base); err != nil {
			return syncPlan{}, fmt.Errorf("decode sync baseline: %w", err)
		}
	}
	plan := planSync(base, eventValues(e), upstreamValues(c))
	plan.Deadlines, err = planDeadlinesFor(ctx, db, e.ID, owner, c)
	return plan, err
}

// --- Applying ---

// applySync writes a plan inside the caller's transaction: the changed columns, one
// audit entry carrying the field-level diff (attributed to the Source's system
// user), the new baseline, and the open conflicts.
func applySync(ctx context.Context, tx *gorm.DB, run runContext, e model.Event, c candidate, plan syncPlan) error {
	tx = tx.WithContext(ctx)
	src := run.src
	if len(plan.Changes) > 0 {
		updates := map[string]any{"last_updated_by_id": src.SystemUserID}
		diff := map[string]map[string]string{}
		for _, ch := range plan.Changes {
			diff[ch.Field] = map[string]string{"before": ch.Current, "after": ch.Upstream}
			for _, f := range syncFields {
				if f.key == ch.Field {
					for col, v := range f.columns(c) {
						updates[col] = v
					}
				}
			}
		}
		if err := tx.Model(&model.Event{}).Where("id = ?", e.ID).Updates(updates).Error; err != nil {
			return err
		}
		raw, err := json.Marshal(diff)
		if err != nil {
			return err
		}
		if err := tx.Create(&model.AuditLog{
			EntityType:  model.AuditEntityEvent,
			EntityID:    e.ID,
			Action:      model.AuditActionUpdated,
			ChangedByID: src.SystemUserID,
			Diff:        raw,
		}).Error; err != nil {
			return err
		}
	}
	baseline, err := json.Marshal(plan.Baseline)
	if err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE import_records SET synced = ?::jsonb, updated_at = NOW(),
		last_synced_at = CASE WHEN ? THEN NOW() ELSE last_synced_at END WHERE event_id = ?`,
		string(baseline), len(plan.Changes) > 0, e.ID).Error; err != nil {
		return err
	}
	if err := applyDeadlines(ctx, tx, src, e, plan.Deadlines, len(plan.Changes) > 0); err != nil {
		return err
	}
	return recordConflicts(ctx, tx, run, e.ID, plan.conflicted())
}

// recordConflicts upserts the open conflicts of an Event and closes the ones that no
// longer apply (an admin or a later upstream change made the sides agree again).
func recordConflicts(ctx context.Context, tx *gorm.DB, run runContext, eventID uint, conflicts []fieldDiff) error {
	tx = tx.WithContext(ctx)
	fields := names(conflicts)
	for _, cf := range conflicts {
		err := tx.Exec(`INSERT INTO import_conflicts (source_id, event_id, run_id, field, base_value, current_value, upstream_value, upstream_commit)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (event_id, field) WHERE resolved_at IS NULL DO UPDATE
			SET run_id = EXCLUDED.run_id, base_value = EXCLUDED.base_value, current_value = EXCLUDED.current_value,
			    upstream_value = EXCLUDED.upstream_value, upstream_commit = EXCLUDED.upstream_commit, updated_at = NOW()`,
			run.src.ID, eventID, run.runID, cf.Field, cf.Base, cf.Current, cf.Upstream, run.commit).Error
		if err != nil {
			return err
		}
	}
	// "NOT IN ()" is invalid SQL, so an empty list becomes [""]: no field is ever
	// named "", which makes the clause true for every open conflict of the Event.
	if len(fields) == 0 {
		fields = []string{""}
	}
	return tx.Exec(`UPDATE import_conflicts SET resolved_at = NOW(), updated_at = NOW()
		WHERE event_id = ? AND resolved_at IS NULL AND field NOT IN ?`, eventID, fields).Error
}

// names lists the fields of a set of diffs, for reports and SQL filters.
func names(diffs []fieldDiff) []string {
	out := make([]string, 0, len(diffs))
	for _, d := range diffs {
		out = append(out, d.Field)
	}
	return out
}

// outcome says what a plan means for the report. Updated wins over conflict when
// both happen, because something was written; conflicting fields are still listed.
func (p syncPlan) outcome() (Outcome, string) {
	switch {
	case len(p.updated()) > 0:
		reason := "updated from the source: " + strings.Join(p.updated(), ", ")
		if len(p.conflicted()) > 0 {
			reason += "; conflicts kept for review: " + strings.Join(names(p.conflicted()), ", ")
		}
		return OutcomeUpdated, reason
	case len(p.conflicted()) > 0:
		return OutcomeConflict, "changed upstream and by an admin (or an ambiguous deadline match), current value is kept: " + strings.Join(names(p.conflicted()), ", ")
	}
	return OutcomeUnchanged, "already imported, nothing to sync"
}
