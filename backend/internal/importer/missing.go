package importer

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// importState is the lifecycle of an import_records row. A named type (like
// model.EventStatus) stops a swapped from/to or a stray string from compiling.
type importState string

const (
	stateActive  importState = "active"
	stateMissing importState = "missing"
)

const (
	reasonMissing   = "no longer in the source (upstream row disappeared); the Event stays visible, please review"
	reasonReappears = "back in the source"
)

// MissingRecord is an imported Event whose upstream row is no longer in the Source.
// The Event itself stays visible; an admin decides what to do with it.
type MissingRecord struct {
	EventID uint   `json:"event_id"`
	Name    string `json:"name"`
}

// seenSet is what a run saw upstream: the Source keys of every parsed row (clean,
// held or duplicate alike) and the Events they were matched to. An Event is "seen"
// by either, because a row matched by website keeps its older stored key.
// The maps are shared by every copy of runContext, so callers use markKey and
// markEvent instead of touching them.
type seenSet struct {
	keys   map[string]struct{}
	events map[uint]struct{}
}

func newSeenSet() seenSet {
	return seenSet{keys: map[string]struct{}{}, events: map[uint]struct{}{}}
}

func (s seenSet) markKey(key string) { s.keys[key] = struct{}{} }
func (s seenSet) markEvent(id uint)  { s.events[id] = struct{}{} }
func (s seenSet) sees(p provenance) bool {
	_, byKey := s.keys[p.Key]
	_, byEvent := s.events[p.EventID]
	return byKey || byEvent
}

// provenance is one import_records row joined with its Event, as the missing check needs it.
type provenance struct {
	EventID uint
	Key     string
	State   importState
	Name    string
	Removed bool // rejected or soft-deleted: an admin already decided about it
}

func loadProvenance(ctx context.Context, db *gorm.DB, sourceID uint) ([]provenance, error) {
	var rows []provenance
	err := db.WithContext(ctx).Raw(`SELECT ir.event_id, ir.source_key AS key, ir.state, e.name,
			(e.status = ? OR e.deleted_at IS NOT NULL) AS removed
		FROM import_records ir JOIN events e ON e.id = ir.event_id
		WHERE ir.source_id = ? AND ir.state IN (?, ?) ORDER BY ir.id`,
		model.EventStatusRejected, sourceID, stateActive, stateMissing).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("load provenance for missing check: %w", err)
	}
	return rows, nil
}

// canTrustAbsence says whether "not in this run" means "gone upstream". An empty
// upstream is more likely a broken file than a Source that dropped everything, and a
// row that failed to parse has no key, so it cannot be told apart from a vanished one.
func canTrustAbsence(report Report) bool {
	return report.Discovered > 0 && report.Failed == 0
}

// syncMissing compares the run's seen set with the Source's provenance rows.
//
//	active  and not seen -> missing   (audited, listed in the report)
//	missing and not seen -> stays missing, listed again, nothing written
//	missing and seen     -> active    (audited)
//
// Nothing is deleted or hidden: only the provenance state changes. Rejected or
// removed Events are skipped. Dry run reports what would be flagged and writes nothing.
func syncMissing(ctx context.Context, db *gorm.DB, run runContext, report *Report) error {
	rows, err := retryDB(ctx, run.retry, func() ([]provenance, error) { return loadProvenance(ctx, db, run.src.ID) })
	if err != nil {
		return err
	}
	apply := run.mode == ModeApply
	for _, r := range rows {
		if r.Removed {
			continue
		}
		switch {
		case !run.seen.sees(r):
			if apply && r.State == stateActive {
				if err := setImportState(ctx, db, run, r.EventID, stateActive, stateMissing, reasonMissing); err != nil {
					return err
				}
			}
			report.addMissing(MissingRecord{EventID: r.EventID, Name: r.Name})
		case apply && r.State == stateMissing:
			if err := setImportState(ctx, db, run, r.EventID, stateMissing, stateActive, reasonReappears); err != nil {
				return err
			}
		}
	}
	return nil
}

// setImportState moves one provenance row between states and audits it, atomically.
// The audit action is "updated" with a diff, like every other importer change.
// import_records has one row per Event (UNIQUE event_id), so event_id identifies it.
func setImportState(ctx context.Context, db *gorm.DB, run runContext, eventID uint, from, to importState, reason string) error {
	diff, err := json.Marshal(map[string]map[string]importState{"import_state": {"before": from, "after": to}})
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		update := tx.Exec(`UPDATE import_records SET state = ?, updated_at = NOW() WHERE event_id = ? AND source_id = ? AND state = ?`,
			to, eventID, run.src.ID, from)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected == 0 {
			return nil // nothing moved, so there is nothing to audit
		}
		if to == stateActive {
			// A row back in the source is, by definition, seen now.
			if err := tx.Exec(`UPDATE import_records SET last_seen_at = NOW() WHERE event_id = ?`, eventID).Error; err != nil {
				return err
			}
		}
		return tx.Create(&model.AuditLog{
			EntityType:  model.AuditEntityEvent,
			EntityID:    eventID,
			Action:      model.AuditActionUpdated,
			ChangedByID: run.src.SystemUserID,
			Diff:        diff,
			Reason:      &reason,
		}).Error
	})
}
