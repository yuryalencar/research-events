package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// --- Held records ---

// HeldRecord is an upstream row the importer could not publish cleanly. It is not an
// Event (an Event needs a real place and real dates, and we never invent them), so the
// queue only shows it with the reasons; the fix belongs upstream or in a Submission.
type HeldRecord struct {
	ID         uint         `json:"id"`
	Name       string       `json:"name"`
	Year       int          `json:"year"`
	WebsiteURL string       `json:"website_url"`
	SourceKey  string       `json:"source_key"`
	Reasons    []heldReason `json:"reasons"`
	CreatedAt  time.Time    `json:"created_at"`
}

// ListHeld returns the unresolved held records, oldest first.
func (s *ReviewStore) ListHeld(ctx context.Context) ([]HeldRecord, error) {
	var rows []struct {
		ID         uint
		Name       string
		Year       int
		WebsiteURL string
		SourceKey  string
		Reasons    []byte
		CreatedAt  time.Time
	}
	err := s.db.WithContext(ctx).Raw(`SELECT h.id, h.name, h.year, h.website_url, src.key AS source_key,
			h.reasons, h.created_at
		FROM import_held_records h JOIN sources src ON src.id = h.source_id
		WHERE h.resolved_at IS NULL ORDER BY h.id`).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]HeldRecord, 0, len(rows))
	for _, r := range rows {
		var reasons []heldReason
		if err := json.Unmarshal(r.Reasons, &reasons); err != nil {
			return nil, fmt.Errorf("decode reasons of held record #%d: %w", r.ID, err)
		}
		out = append(out, HeldRecord{ID: r.ID, Name: r.Name, Year: r.Year, WebsiteURL: r.WebsiteURL,
			SourceKey: r.SourceKey, Reasons: reasons, CreatedAt: r.CreatedAt})
	}
	return out, nil
}

// --- Conflicts ---

// ConflictChoice is the side an admin picks when upstream and a human disagree.
type ConflictChoice string

const (
	ChoiceCurrent  ConflictChoice = "current"  // keep what the Event holds now
	ChoiceUpstream ConflictChoice = "upstream" // take what the Source says
)

var (
	// ErrConflictNotFound means the conflict does not exist or is already resolved.
	ErrConflictNotFound = errors.New("import conflict not found or already resolved")
	// ErrInvalidChoice means the choice is neither "current" nor "upstream".
	ErrInvalidChoice = errors.New("choice must be 'current' or 'upstream'")
	// ErrChoiceNotApplicable means upstream cannot be written for this conflict (an
	// ambiguous deadline match has no single value to apply).
	ErrChoiceNotApplicable = errors.New("the upstream value cannot be applied to this conflict")
)

// OpenConflict is a field changed upstream and by a human; the Event keeps the human value.
type OpenConflict struct {
	ID              uint          `json:"id"`
	Field           string        `json:"field"`
	BaseValue       string        `json:"base_value"`
	CurrentValue    string        `json:"current_value"`
	UpstreamValue   string        `json:"upstream_value"`
	Event           ReviewedEvent `json:"event"`
	SourceKey       string        `json:"source_key"`
	SourceRecordKey string        `json:"source_record_key"`
	CreatedAt       time.Time     `json:"created_at"`
}

// ListConflicts returns the unresolved conflicts, oldest first.
func (s *ReviewStore) ListConflicts(ctx context.Context) ([]OpenConflict, error) {
	var rows []struct {
		ID                             uint
		Field, BaseValue, CurrentValue string
		UpstreamValue                  string
		CreatedAt                      time.Time
		EID                            uint
		EName, EURL, EStatus           string
		EYear                          int
		SourceKey, RecordKey           string
	}
	err := s.db.WithContext(ctx).Raw(`SELECT c.id, c.field, c.base_value, c.current_value, c.upstream_value, c.created_at,
			e.id AS e_id, e.name AS e_name, e.year AS e_year, e.website_url AS e_url, e.status AS e_status,
			src.key AS source_key, COALESCE(rec.source_key, '') AS record_key
		FROM import_conflicts c
		JOIN events e ON e.id = c.event_id
		JOIN sources src ON src.id = c.source_id
		LEFT JOIN import_records rec ON rec.event_id = c.event_id
		WHERE c.resolved_at IS NULL ORDER BY c.id`).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]OpenConflict, 0, len(rows))
	for _, r := range rows {
		out = append(out, OpenConflict{ID: r.ID, Field: r.Field, BaseValue: r.BaseValue,
			CurrentValue: r.CurrentValue, UpstreamValue: r.UpstreamValue, CreatedAt: r.CreatedAt,
			Event:     ReviewedEvent{r.EID, r.EName, r.EYear, r.EURL, r.EStatus},
			SourceKey: r.SourceKey, SourceRecordKey: r.RecordKey})
	}
	return out, nil
}

// ResolveConflict settles one conflict with the admin's choice, in one transaction.
//
// Either way the sync baseline for the field becomes the upstream value, which is what
// makes the decision stick: a human value that differs from the baseline while upstream
// equals it is "only a human changed it", so later runs keep it silently. Only a new
// upstream change raises a new conflict.
func (s *ReviewStore) ResolveConflict(ctx context.Context, id uint, choice ConflictChoice, adminID uint) error {
	if choice != ChoiceCurrent && choice != ChoiceUpstream {
		return ErrInvalidChoice
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cf struct {
			EventID                       uint
			Field, CurrentValue, Upstream string
		}
		err := tx.Raw(`SELECT event_id, field, current_value, upstream_value AS upstream FROM import_conflicts
			WHERE id = ? AND resolved_at IS NULL FOR UPDATE`, id).Scan(&cf).Error
		if err != nil {
			return err
		}
		if cf.EventID == 0 {
			return ErrConflictNotFound
		}
		// The diff always names the field, so a "kept" decision is as readable in the
		// audit trail as a change: it records which upstream value was turned down.
		diff := map[string]map[string]string{
			cf.Field: {"kept": cf.CurrentValue, "declined_upstream": cf.Upstream},
		}
		reason := fmt.Sprintf("admin resolved the import conflict on %s: kept the current value", cf.Field)
		if choice == ChoiceUpstream {
			columns, err := upstreamColumns(cf.Field, cf.Upstream)
			if err != nil {
				return err
			}
			columns["last_updated_by_id"] = adminID
			if err := tx.Model(&model.Event{}).Where("id = ?", cf.EventID).Updates(columns).Error; err != nil {
				return err
			}
			diff[cf.Field] = map[string]string{"before": cf.CurrentValue, "after": cf.Upstream}
			reason = fmt.Sprintf("admin resolved the import conflict on %s: took the upstream value", cf.Field)
		}
		raw, err := json.Marshal(diff)
		if err != nil {
			return err
		}
		if err := tx.Create(&model.AuditLog{
			EntityType:  model.AuditEntityEvent,
			EntityID:    cf.EventID,
			Action:      model.AuditActionUpdated,
			ChangedByID: adminID,
			Diff:        raw,
			Reason:      &reason,
		}).Error; err != nil {
			return err
		}
		if cf.Field != fieldDeadlines {
			err := tx.Exec(`UPDATE import_records SET synced = jsonb_set(COALESCE(synced, '{}'::jsonb), ARRAY[?]::text[], to_jsonb(?::text)),
				updated_at = NOW() WHERE event_id = ?`, cf.Field, cf.Upstream, cf.EventID).Error
			if err != nil {
				return err
			}
		}
		return tx.Exec(`UPDATE import_conflicts SET resolved_at = NOW(), updated_at = NOW() WHERE id = ?`, id).Error
	})
}

// upstreamColumns maps a conflicted field and its upstream text back to Event columns.
func upstreamColumns(field, upstream string) (map[string]any, error) {
	for _, f := range syncFields {
		if f.key != field || f.geocoded {
			continue
		}
		switch field {
		case fieldStartDate, fieldEndDate:
			at, err := time.Parse(time.RFC3339, upstream)
			if err != nil {
				return nil, fmt.Errorf("decode upstream %s %q: %w", field, upstream, err)
			}
			return map[string]any{field: at}, nil
		default:
			return map[string]any{field: upstream}, nil
		}
	}
	return nil, ErrChoiceNotApplicable
}

// --- Declining a URL-change match ---

// DeclineMatch is the admin saying "these are two different conferences": the pending
// Event is published (approved, audited under the admin) and its review is closed. The
// old Event is untouched, and the importer matches each by its own source key from now on.
func (s *ReviewStore) DeclineMatch(ctx context.Context, reviewID, adminID uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rv struct{ EventID, RelatedEventID uint }
		err := tx.Raw(`SELECT event_id, related_event_id FROM import_reviews
			WHERE id = ? AND kind = ? AND resolved_at IS NULL FOR UPDATE`, reviewID, reviewURLChange).Scan(&rv).Error
		if err != nil {
			return err
		}
		if rv.EventID == 0 {
			return ErrReviewNotApprovable
		}
		err = tx.Model(&model.Event{}).Where("id = ?", rv.EventID).
			Updates(map[string]any{"status": model.EventStatusApproved, "last_updated_by_id": adminID}).Error
		if err != nil {
			return err
		}
		reason := fmt.Sprintf("admin declined the match with event #%d: a different conference", rv.RelatedEventID)
		if err := tx.Create(&model.AuditLog{
			EntityType:  model.AuditEntityEvent,
			EntityID:    rv.EventID,
			Action:      model.AuditActionApproved,
			ChangedByID: adminID,
			Reason:      &reason,
		}).Error; err != nil {
			return err
		}
		return resolveReviews(ctx, tx, rv.EventID, &adminID)
	})
}
