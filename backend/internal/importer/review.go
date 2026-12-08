package importer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// ErrReviewNotApprovable means the review is missing, already resolved, or is not a
// URL change (a duplicate of a manual Event is never merged, only approved or rejected
// as an Event through the normal review queue).
var ErrReviewNotApprovable = errors.New("review cannot be approved as a match")

// ApproveMatch applies a proposed URL-change match after an admin approved it: the
// upstream record's identity moves to the old Event, and the pending Event the
// importer created for it is rejected (audited under the admin). The old Event is not
// edited here: the next run finds it by the new source key and syncs the new website
// like any other upstream change, so an admin's own edits still win.
func ApproveMatch(ctx context.Context, db *gorm.DB, reviewID, adminID uint) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rv struct {
			EventID, RelatedEventID, SourceID uint
		}
		err := tx.Raw(`SELECT event_id, related_event_id, source_id FROM import_reviews
			WHERE id = ? AND kind = ? AND resolved_at IS NULL FOR UPDATE`, reviewID, reviewURLChange).Scan(&rv).Error
		if err != nil {
			return err
		}
		if rv.EventID == 0 {
			return ErrReviewNotApprovable
		}
		var rec struct{ SourceKey, Checksum, UpstreamCommit string }
		err = tx.Raw(`SELECT source_key, checksum, upstream_commit FROM import_records WHERE event_id = ?`, rv.EventID).Scan(&rec).Error
		if err != nil {
			return err
		}
		if rec.SourceKey == "" {
			return fmt.Errorf("event #%d has no import record to move", rv.EventID)
		}
		// import_records is bookkeeping, not Event data: one identity per Event, so the
		// new key is freed from the retired Event before the old Event takes it over.
		if err := tx.Exec(`DELETE FROM import_records WHERE event_id = ?`, rv.EventID).Error; err != nil {
			return err
		}
		res := tx.Exec(`UPDATE import_records SET source_key = ?, checksum = ?, upstream_commit = ?, updated_at = NOW()
			WHERE event_id = ?`, rec.SourceKey, rec.Checksum, rec.UpstreamCommit, rv.RelatedEventID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			err := tx.Exec(`INSERT INTO import_records (source_id, source_key, event_id, checksum, upstream_commit)
				VALUES (?, ?, ?, ?, ?)`, rv.SourceID, rec.SourceKey, rv.RelatedEventID, rec.Checksum, rec.UpstreamCommit).Error
			if err != nil {
				return err
			}
		}
		err = tx.Model(&model.Event{}).Where("id = ?", rv.EventID).
			Updates(map[string]any{"status": model.EventStatusRejected, "last_updated_by_id": adminID}).Error
		if err != nil {
			return err
		}
		reason := fmt.Sprintf("admin approved the match with event #%d (changed upstream URL)", rv.RelatedEventID)
		if err := tx.Create(&model.AuditLog{
			EntityType:  model.AuditEntityEvent,
			EntityID:    rv.EventID,
			Action:      model.AuditActionRejected,
			ChangedByID: adminID,
			Reason:      &reason,
		}).Error; err != nil {
			return err
		}
		return resolveReviews(ctx, tx, rv.EventID, &adminID)
	})
}

// OpenReview is an unresolved review with both Events identified, for an admin to read.
type OpenReview struct {
	ID              uint          `json:"id"`
	Kind            ReviewKind    `json:"kind"`
	Reason          string        `json:"reason"`
	Event           ReviewedEvent `json:"event"`
	Related         ReviewedEvent `json:"related_event"`
	SourceKey       string        `json:"source_key"`        // which Source the pending Event came from
	SourceRecordKey string        `json:"source_record_key"` // that Source's own key for the upstream row
	CreatedAt       time.Time     `json:"created_at"`
}

// ReviewedEvent is the part of an Event an admin needs to compare two records.
type ReviewedEvent struct {
	ID         uint   `json:"id"`
	Name       string `json:"name"`
	Year       int    `json:"year"`
	WebsiteURL string `json:"website_url"`
	Status     string `json:"status"`
}

// ReviewStore is what the admin endpoints use: it lists open reviews and approves
// URL-change matches against the database.
type ReviewStore struct{ db *gorm.DB }

func NewReviewStore(db *gorm.DB) *ReviewStore { return &ReviewStore{db: db} }

// ListOpen returns unresolved reviews, oldest first.
func (s *ReviewStore) ListOpen(ctx context.Context) ([]OpenReview, error) {
	var rows []struct {
		ID                       uint
		Kind                     ReviewKind
		Reason                   string
		CreatedAt                time.Time
		EID, RID                 uint
		EName, RName, EURL, RURL string
		EYear, RYear             int
		EStatus, RStatus         string
		SourceKey, RecordKey     string
	}
	err := s.db.WithContext(ctx).Raw(`SELECT r.id, r.kind, r.reason, r.created_at,
			e.id AS e_id, e.name AS e_name, e.year AS e_year, e.website_url AS e_url, e.status AS e_status,
			o.id AS r_id, o.name AS r_name, o.year AS r_year, o.website_url AS r_url, o.status AS r_status,
			src.key AS source_key, COALESCE(rec.source_key, '') AS record_key
		FROM import_reviews r
		JOIN events e ON e.id = r.event_id
		JOIN events o ON o.id = r.related_event_id
		JOIN sources src ON src.id = r.source_id
		LEFT JOIN import_records rec ON rec.event_id = r.event_id
		WHERE r.resolved_at IS NULL ORDER BY r.id`).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]OpenReview, 0, len(rows))
	for _, r := range rows {
		out = append(out, OpenReview{ID: r.ID, Kind: r.Kind, Reason: r.Reason, CreatedAt: r.CreatedAt,
			SourceKey: r.SourceKey, SourceRecordKey: r.RecordKey,
			Event:   ReviewedEvent{r.EID, r.EName, r.EYear, r.EURL, r.EStatus},
			Related: ReviewedEvent{r.RID, r.RName, r.RYear, r.RURL, r.RStatus}})
	}
	return out, nil
}

// MissingEvent is an imported Event whose upstream row has disappeared: it stays
// visible and waits for an admin to look at it (ticket #15).
type MissingEvent struct {
	Event        ReviewedEvent `json:"event"`
	Source       string        `json:"source"`
	SourceRecord string        `json:"source_record_key"`
	MissingSince time.Time     `json:"missing_since"`
}

// ListMissing returns the Events flagged missing upstream, longest-missing first.
// Rejected or removed Events are left out: an admin already decided about them.
// import_records.updated_at is when the flag was set: a missing row is never seen
// again, so nothing else touches it until it reappears.
func (s *ReviewStore) ListMissing(ctx context.Context) ([]MissingEvent, error) {
	var rows []struct {
		EID          uint
		Name         string
		Year         int
		URL          string
		Status       string
		Source       string
		RecordKey    string
		MissingSince time.Time
	}
	err := s.db.WithContext(ctx).Raw(`SELECT e.id AS e_id, e.name, e.year, e.website_url AS url, e.status,
			src.name AS source, ir.source_key AS record_key, ir.updated_at AS missing_since
		FROM import_records ir
		JOIN events e ON e.id = ir.event_id AND e.deleted_at IS NULL AND e.status <> ?
		JOIN sources src ON src.id = ir.source_id
		WHERE ir.state = ? ORDER BY ir.updated_at, ir.id`, model.EventStatusRejected, stateMissing).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]MissingEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, MissingEvent{
			Event:        ReviewedEvent{ID: r.EID, Name: r.Name, Year: r.Year, WebsiteURL: r.URL, Status: r.Status},
			Source:       r.Source,
			SourceRecord: r.RecordKey,
			MissingSince: r.MissingSince,
		})
	}
	return out, nil
}

// ApproveMatch is the method form of the package function, for injection.
func (s *ReviewStore) ApproveMatch(ctx context.Context, reviewID, adminID uint) error {
	return ApproveMatch(ctx, s.db, reviewID, adminID)
}
