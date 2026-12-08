package importer

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// Provenance states stored in import_records.state.
const (
	stateActive  = "active"
	stateMissing = "missing"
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
type seenSet struct {
	keys   map[string]bool
	events map[uint]bool
}

func newSeenSet() seenSet { return seenSet{keys: map[string]bool{}, events: map[uint]bool{}} }

func (s seenSet) sees(key string, eventID uint) bool { return s.keys[key] || s.events[eventID] }

// syncMissing compares the run's seen set with the Source's provenance rows.
//
//	active  and not seen -> missing   (audited, listed in the report)
//	missing and seen     -> active    (audited)
//	missing and not seen -> stays missing, listed again, nothing written
//
// Nothing is deleted or hidden: only the provenance state changes. Rejected or
// removed Events are skipped, since an admin already decided about them. Dry run
// reports what would be flagged and writes nothing.
func syncMissing(ctx context.Context, db *gorm.DB, run runContext, report *Report) error {
	var rows []struct {
		EventID uint
		Key     string
		State   string
		Name    string
		Status  string
		Deleted bool
	}
	err := db.WithContext(ctx).Raw(`SELECT ir.event_id, ir.source_key AS key, ir.state, e.name, e.status,
			e.deleted_at IS NOT NULL AS deleted
		FROM import_records ir JOIN events e ON e.id = ir.event_id
		WHERE ir.source_id = ? AND ir.state IN (?, ?) ORDER BY ir.id`, run.src.ID, stateActive, stateMissing).Scan(&rows).Error
	if err != nil {
		return fmt.Errorf("load provenance for missing check: %w", err)
	}
	for _, r := range rows {
		if r.Deleted || r.Status == string(model.EventStatusRejected) {
			continue
		}
		sees := run.seen.sees(r.Key, r.EventID)
		switch {
		case !sees && r.State == stateActive:
			if run.mode == ModeApply {
				if err := setImportState(ctx, db, run, r.EventID, stateActive, stateMissing, "no longer in the source (upstream row disappeared); the Event stays visible, please review"); err != nil {
					return err
				}
			}
			report.addMissing(MissingRecord{EventID: r.EventID, Name: r.Name})
		case !sees:
			report.addMissing(MissingRecord{EventID: r.EventID, Name: r.Name})
		case r.State == stateMissing && run.mode == ModeApply:
			if err := setImportState(ctx, db, run, r.EventID, stateMissing, stateActive, "back in the source"); err != nil {
				return err
			}
		}
	}
	return nil
}

// setImportState moves one provenance row between states and audits it, atomically.
// The audit action is "updated" with a diff, like every other importer change.
func setImportState(ctx context.Context, db *gorm.DB, run runContext, eventID uint, from, to, reason string) error {
	diff, err := json.Marshal(map[string]map[string]string{"import_state": {"before": from, "after": to}})
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(`UPDATE import_records SET state = ?, last_seen_at = CASE WHEN ? = 'active' THEN NOW() ELSE last_seen_at END,
			updated_at = NOW() WHERE event_id = ? AND state = ?`, to, to, eventID, from)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error // nothing moved: no audit entry either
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
