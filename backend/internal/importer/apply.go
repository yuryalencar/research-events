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

// sourceRow is the Source's database row: its key and the audit actor.
type sourceRow struct {
	ID           uint
	Key          string
	SystemUserID uint
}

func loadSource(ctx context.Context, db *gorm.DB, key string) (sourceRow, error) {
	var row struct {
		ID           uint
		Key          string
		SystemUserID *uint // NULL until the Source has its system user
	}
	err := db.WithContext(ctx).Raw(`SELECT id, key, system_user_id FROM sources WHERE key = ?`, key).Scan(&row).Error
	if err != nil {
		return sourceRow{}, fmt.Errorf("load source: %w", err)
	}
	if row.ID == 0 || row.SystemUserID == nil {
		return sourceRow{}, fmt.Errorf("source %q has no system user", key)
	}
	return sourceRow{ID: row.ID, Key: row.Key, SystemUserID: *row.SystemUserID}, nil
}

// createEvent inserts one approved Imported event, its Topic links and its audit
// entry in a single transaction. Approval without review is the ADR 0001
// exception: it applies only here, never to public Submissions.
//
// If the conference was already imported it creates nothing and returns the
// existing Event instead, so re-running an import never duplicates.
func createEvent(ctx context.Context, db *gorm.DB, src sourceRow, topicSlugs []string, c candidate) (*model.Event, error) {
	var existing *model.Event
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		slug, found, err := place(tx, src, c.Record)
		if err != nil {
			return err
		}
		if found != nil {
			existing = found
			return nil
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
			Tier:            model.EventTierUnranked,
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
	return existing, err
}

// findImported returns the Event this candidate was already imported as, or nil.
// Read-only, so a dry run can report duplicates too.
func findImported(ctx context.Context, db *gorm.DB, src sourceRow, c candidate) (*model.Event, error) {
	_, found, err := place(db.WithContext(ctx), src, c.Record)
	return found, err
}

// sameData reports whether an existing Event holds exactly the values a fresh
// import would write. Anything an admin edited (or upstream changed) shows up as a difference.
func sameData(e model.Event, c candidate) bool {
	return e.Name == c.Record.Name && e.FullName == c.Record.FullName && e.Note == c.Record.Note &&
		e.WebsiteURL == c.Record.WebsiteURL && e.Year == c.Record.Year &&
		e.City == c.Place.City && e.Country == c.Place.Country &&
		e.Latitude == c.Location.Latitude && e.Longitude == c.Location.Longitude &&
		e.StartDate.Equal(c.Date.Start) && e.EndDate.Equal(c.Date.End)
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

// place decides where a record lands. Candidate slugs are tried in a fixed
// order (plain, then plain+suffix); at each one an active Event either
//   - is this same conference from this Source (same Source, name, year and website)
//     -> already imported: return it, create nothing;
//   - is some other Event (a Submission, another Source, or a different conference
//     with the same name) -> try the next slug;
//   - does not exist -> the slug is free.
//
// Because the order and the suffix are deterministic, a re-run finds its own events.
func place(tx *gorm.DB, src sourceRow, rec Record) (string, *model.Event, error) {
	base := baseSlug(rec.Name, rec.Year)
	for _, slug := range []string{base, base + "-" + slugSuffix(src.Key, rec)} {
		var found []model.Event
		err := tx.Where("slug = ? AND status IN ?", slug,
			[]model.EventStatus{model.EventStatusPending, model.EventStatusApproved}).Limit(1).Find(&found).Error
		if err != nil {
			return "", nil, err
		}
		if len(found) == 0 {
			return slug, nil, nil
		}
		e := found[0]
		if e.SourceID != nil && *e.SourceID == src.ID && e.Name == rec.Name && e.Year == rec.Year && e.WebsiteURL == rec.WebsiteURL {
			return slug, &e, nil
		}
	}
	return "", nil, errors.New("slug " + base + " and its suffixed variant are both taken by other events")
}
