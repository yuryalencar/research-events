package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// --- Deadline sync ---
//
// Deadlines are immutable (CLAUDE.md): a re-import never edits a row. It compares
// the Event's active importer-created paper Deadlines with the upstream list as
// two multisets, ignoring order:
//
//	same on both sides        untouched
//	only upstream            added (insert a new active row)
//	only in the Event        removed (deactivate, nothing deleted)
//	exactly one of each      changed (insert the new row, deactivate the old one
//	                         and link old.superseded_by_id to it)
//	several of one side and  ambiguous: pairing them would mean guessing which old
//	at least one of the      deadline became which new one (by position, say), so
//	other                    nothing is written and it is reported for review
//
// If an admin added or replaced an active paper Deadline, the importer no longer
// owns the Event's Deadlines and leaves them all alone.

// fieldDeadlines names the deadline set in an import conflict.
const fieldDeadlines = "deadlines"

// deadlineSwap is a changed deadline: Old is replaced by New.
type deadlineSwap struct {
	Old model.Deadline
	New parsedDeadline
}

// deadlinePlan is what a run would do to one Event's Deadlines.
type deadlinePlan struct {
	Added      []parsedDeadline
	Superseded []deadlineSwap
	Removed    []model.Deadline
	Ambiguous  *fieldDiff // set instead of the above when the match cannot be decided
}

func (p deadlinePlan) changed() bool {
	return len(p.Added)+len(p.Superseded)+len(p.Removed) > 0
}

// deadlineKey is the identity of a deadline: when it falls, not which row holds it.
func deadlineKey(date, clock, zone string) string { return date + " " + clock + " " + zone }

func parsedKey(p parsedDeadline) string {
	return deadlineKey(p.Date.Format(deadlineDateLayout), p.Time, p.Timezone)
}

func rowKey(d model.Deadline) string {
	return deadlineKey(d.Date.Format(deadlineDateLayout), deref(d.Time), deref(d.Timezone))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// planDeadlines decides what a run does to the Event's active Deadlines. It reads
// and writes nothing. Every Deadline in current must be importer-owned.
func planDeadlines(current []model.Deadline, upstream []parsedDeadline) deadlinePlan {
	// Cancel out deadlines present on both sides, one for one (duplicates count).
	byKey := map[string][]int{}
	for i, d := range current {
		byKey[rowKey(d)] = append(byKey[rowKey(d)], i)
	}
	var newOnes []parsedDeadline
	matched := map[int]bool{}
	for _, p := range upstream {
		if idx := byKey[parsedKey(p)]; len(idx) > 0 {
			matched[idx[0]] = true
			byKey[parsedKey(p)] = idx[1:]
		} else {
			newOnes = append(newOnes, p)
		}
	}
	var gone []model.Deadline
	for i, d := range current {
		if !matched[i] {
			gone = append(gone, d)
		}
	}

	switch {
	case len(gone) == 0:
		return deadlinePlan{Added: newOnes}
	case len(newOnes) == 0:
		return deadlinePlan{Removed: gone}
	case len(gone) == 1 && len(newOnes) == 1:
		return deadlinePlan{Superseded: []deadlineSwap{{Old: gone[0], New: newOnes[0]}}}
	}
	var cur, up []string
	for _, d := range gone {
		cur = append(cur, rowKey(d))
	}
	for _, p := range newOnes {
		up = append(up, parsedKey(p))
	}
	return deadlinePlan{Ambiguous: &fieldDiff{
		Field: fieldDeadlines, Current: strings.Join(cur, "; "), Upstream: strings.Join(up, "; "),
	}}
}

// planDeadlinesFor loads the Event's active paper Deadlines and plans against the
// candidate. An Event whose Deadlines an admin touched gets an empty plan.
func planDeadlinesFor(ctx context.Context, db *gorm.DB, eventID, owner uint, c candidate) (deadlinePlan, error) {
	var current []model.Deadline
	err := db.WithContext(ctx).Where("event_id = ? AND type = ? AND is_active", eventID, model.DeadlineTypePaper).
		Order("id").Find(&current).Error
	if err != nil {
		return deadlinePlan{}, fmt.Errorf("load deadlines: %w", err)
	}
	for _, d := range current {
		if d.CreatedByID != owner {
			return deadlinePlan{}, nil
		}
	}
	return planDeadlines(current, c.Deadlines), nil
}

// newDeadline builds the row for an upstream deadline.
func newDeadline(src sourceRow, eventID uint, p parsedDeadline) model.Deadline {
	return model.Deadline{
		EventID:     eventID,
		Type:        model.DeadlineTypePaper,
		Description: deadlineDescription,
		Date:        p.Date,
		Time:        &p.Time,
		Timezone:    &p.Timezone,
		IsActive:    true,
		CreatedByID: src.SystemUserID,
	}
}

// insertDeadline creates the row for an upstream deadline and its audit entry.
func insertDeadline(tx *gorm.DB, src sourceRow, eventID uint, p parsedDeadline) (model.Deadline, error) {
	d := newDeadline(src, eventID, p)
	if err := tx.Omit("CreatedBy").Create(&d).Error; err != nil {
		return d, err
	}
	return d, auditDeadline(tx, src, d.ID, model.AuditActionDeadlineAdded, nil)
}

func auditDeadline(tx *gorm.DB, src sourceRow, id uint, action model.AuditAction, diff any) error {
	entry := model.AuditLog{EntityType: model.AuditEntityDeadline, EntityID: id, Action: action, ChangedByID: src.SystemUserID}
	if diff != nil {
		raw, err := json.Marshal(diff)
		if err != nil {
			return err
		}
		entry.Diff = raw
	}
	return tx.Create(&entry).Error
}

// applyDeadlines writes a plan inside the caller's transaction. Each change gets a
// Deadline audit entry, and the Event is attributed to the system user once
// (eventAttributed: applySync already did that in this transaction).
func applyDeadlines(ctx context.Context, tx *gorm.DB, src sourceRow, e model.Event, plan deadlinePlan, eventAttributed bool) error {
	if !plan.changed() {
		return nil
	}
	tx = tx.WithContext(ctx)
	for _, p := range plan.Added {
		if _, err := insertDeadline(tx, src, e.ID, p); err != nil {
			return err
		}
	}
	for _, s := range plan.Superseded {
		d, err := insertDeadline(tx, src, e.ID, s.New)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.Deadline{}).Where("id = ?", s.Old.ID).
			Updates(map[string]any{"is_active": false, "superseded_by_id": d.ID}).Error; err != nil {
			return err
		}
		diff := map[string]map[string]string{"deadline": {"before": rowKey(s.Old), "after": parsedKey(s.New)}}
		if err := auditDeadline(tx, src, s.Old.ID, model.AuditActionDeadlineSuperseded, diff); err != nil {
			return err
		}
	}
	for _, d := range plan.Removed {
		if err := tx.Model(&model.Deadline{}).Where("id = ?", d.ID).Update("is_active", false).Error; err != nil {
			return err
		}
		if err := auditDeadline(tx, src, d.ID, model.AuditActionDeadlineCancelled, nil); err != nil {
			return err
		}
	}
	if eventAttributed {
		return nil
	}
	if err := tx.Model(&model.Event{}).Where("id = ?", e.ID).Update("last_updated_by_id", src.SystemUserID).Error; err != nil {
		return err
	}
	diff := map[string]map[string]uint{"last_updated_by_id": {"before": e.LastUpdatedByID, "after": src.SystemUserID}}
	raw, err := json.Marshal(diff)
	if err != nil {
		return err
	}
	return tx.Create(&model.AuditLog{
		EntityType: model.AuditEntityEvent, EntityID: e.ID, Action: model.AuditActionUpdated,
		ChangedByID: src.SystemUserID, Diff: raw,
	}).Error
}
