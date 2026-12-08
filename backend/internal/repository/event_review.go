package repository

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/yuryalencar/research-events/internal/model"
)

// --- Public methods ---

func (r *eventRepository) Review(ctx context.Context, updated model.Event, auditLog model.AuditLog) (model.Event, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Retired Topics the Event already has may stay; new ones may not be added.
		var current []model.Topic
		if err := tx.Model(&model.Event{Model: gorm.Model{ID: updated.ID}}).Association("Topics").Find(&current); err != nil {
			return err
		}
		keep := make(map[string]bool, len(current))
		for _, topic := range current {
			keep[topic.Slug] = true
		}

		topics, err := resolveTopics(tx, updated.Topics, keep)
		if err != nil {
			return err
		}
		updated.Topics = topics

		// updated.CreatedBy/LastUpdatedBy/Deadlines are still populated from the
		// reload that produced "existing" (see ApplyReview's caller). Without
		// Omit(clause.Associations), GORM would re-save those associations and
		// overwrite our explicit LastUpdatedByID with the association struct's ID.
		if err := tx.Omit(clause.Associations).Save(&updated).Error; err != nil {
			return err
		}
		// Replace swaps the event_topics rows for exactly this set: links to
		// Topics no longer listed are removed, new ones added, the rest kept.
		if err := tx.Model(&updated).Association("Topics").Replace(topics); err != nil {
			return err
		}
		// An admin decided the Event, so any open import review of it is decided too.
		if updated.Status != model.EventStatusPending {
			err := tx.Exec(`UPDATE import_reviews SET resolved_at = NOW(), resolved_by_id = ?, updated_at = NOW()
				WHERE event_id = ? AND resolved_at IS NULL`, auditLog.ChangedByID, updated.ID).Error
			if err != nil {
				return err
			}
		}
		return tx.Create(&auditLog).Error
	})
	if err != nil {
		return model.Event{}, err
	}

	return r.findByIDWithActiveDeadlines(ctx, updated.ID)
}
