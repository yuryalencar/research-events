package importer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// candidate is a clean record with everything needed to create its Event.
type candidate struct {
	Record   Record
	Place    Place
	Date     EventDate
	Location Location
}

// sourceRow is the Source's database row: the attribution and the audit actor.
type sourceRow struct {
	ID           uint
	Key          string
	SystemUserID uint
}

func loadSource(ctx context.Context, db *gorm.DB, key string) (sourceRow, error) {
	var src sourceRow
	err := db.WithContext(ctx).Raw(
		`SELECT id, key, COALESCE(system_user_id, 0) AS system_user_id FROM sources WHERE key = ?`, key).Scan(&src).Error
	if err != nil {
		return sourceRow{}, fmt.Errorf("load source: %w", err)
	}
	if src.ID == 0 || src.SystemUserID == 0 {
		return sourceRow{}, fmt.Errorf("source %q has no system user", key)
	}
	return src, nil
}

// createEvent inserts one approved Imported event, its Topic links and its audit
// entry in a single transaction. Approval without review is the ADR 0001
// exception: it applies only here, never to public Submissions.
func createEvent(ctx context.Context, db *gorm.DB, src sourceRow, topicSlugs []string, c candidate) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		slug, err := uniqueSlug(tx, src.Key, c.Record)
		if err != nil {
			return err
		}
		var topics []model.Topic
		if err := tx.Where("slug IN ? AND retired_at IS NULL", topicSlugs).Find(&topics).Error; err != nil {
			return err
		}
		if len(topics) != len(topicSlugs) {
			return fmt.Errorf("source topics %v not all available", topicSlugs)
		}

		event := model.Event{
			Name:            c.Record.Name,
			FullName:        c.Record.FullName,
			Note:            c.Record.Note,
			Slug:            slug,
			Country:         c.Place.Country,
			City:            c.Place.City,
			Latitude:        c.Location.Latitude,
			Longitude:       c.Location.Longitude,
			StartDate:       c.Date.Start,
			EndDate:         c.Date.End,
			WebsiteURL:      c.Record.WebsiteURL,
			Status:          model.EventStatusApproved,
			Year:            c.Record.Year,
			Tier:            "unranked",
			SourceID:        &src.ID,
			CreatedByID:     src.SystemUserID,
			LastUpdatedByID: src.SystemUserID,
			Topics:          topics,
		}
		// Omit("Topics.*") links the existing Topic rows without re-inserting them.
		if err := tx.Omit("Topics.*").Create(&event).Error; err != nil {
			return err
		}
		return tx.Create(&model.AuditLog{
			EntityType:  model.AuditEntityEvent,
			EntityID:    event.ID,
			Action:      model.AuditActionCreated,
			ChangedByID: src.SystemUserID,
		}).Error
	})
}

// --- Slugs ---

var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

// baseSlug turns "ICSE" + 2026 into "icse-2026".
func baseSlug(name string, year int) string {
	s := strings.Trim(nonSlugChars.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if s == "" {
		s = "event"
	}
	return fmt.Sprintf("%s-%d", s, year)
}

// slugSuffix is derived from the record's identity, not from a counter or the
// clock, so the same upstream row always gets the same slug.
func slugSuffix(sourceKey string, rec Record) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{sourceKey, rec.Name, fmt.Sprint(rec.Year), rec.WebsiteURL}, "\x00")))
	return hex.EncodeToString(sum[:])[:6]
}

// uniqueSlug returns the plain slug, or the plain slug plus a stable short
// suffix when an active (pending/approved) Event already holds it.
func uniqueSlug(tx *gorm.DB, sourceKey string, rec Record) (string, error) {
	slug := baseSlug(rec.Name, rec.Year)
	taken, err := slugTaken(tx, slug)
	if err != nil || !taken {
		return slug, err
	}
	slug += "-" + slugSuffix(sourceKey, rec)
	taken, err = slugTaken(tx, slug)
	if err != nil {
		return "", err
	}
	if taken {
		return "", errors.New("slug " + slug + " is already taken")
	}
	return slug, nil
}

func slugTaken(tx *gorm.DB, slug string) (bool, error) {
	var n int64
	err := tx.Model(&model.Event{}).
		Where("slug = ? AND status IN ?", slug, []model.EventStatus{model.EventStatusPending, model.EventStatusApproved}).
		Count(&n).Error
	return n > 0, err
}
