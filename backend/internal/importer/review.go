package importer

import (
	"context"
	"errors"
	"fmt"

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
