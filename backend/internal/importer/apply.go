package importer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// candidate is a clean record with everything needed to create its Event.
type candidate struct {
	Record    Record
	Place     Place
	Date      EventDate
	Location  Location
	Deadlines []parsedDeadline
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
// If the conference was already imported it creates nothing and reports that
// outcome with the existing Event, so re-running an import never duplicates.
func createEvent(ctx context.Context, db *gorm.DB, run runContext, c candidate) (placement, error) {
	src := run.src
	var result placement
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		slug, found, err := resolvePlacement(ctx, tx, src, c.Record)
		if err != nil {
			return err
		}
		if found != nil {
			result = placement{event: found}
			return nil
		}
		topics, err := loadTopics(ctx, tx, run.topics)
		if err != nil {
			return err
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
		result = placement{event: &event, created: true}
		if err := tx.Create(&model.AuditLog{
			EntityType:  model.AuditEntityEvent,
			EntityID:    event.ID,
			Action:      model.AuditActionCreated,
			ChangedByID: src.SystemUserID,
		}).Error; err != nil {
			return err
		}
		if err := createDeadlines(tx, src, event.ID, c.Deadlines); err != nil {
			return err
		}
		return resolveHeld(tx, src, c.Record)
	})
	return result, err
}

// createDeadlines inserts one active paper Deadline per parsed deadline, in
// source order, each with its own audit entry (every state change is audited).
func createDeadlines(tx *gorm.DB, src sourceRow, eventID uint, parsed []parsedDeadline) error {
	for _, p := range parsed {
		d := model.Deadline{
			EventID:     eventID,
			Type:        model.DeadlineTypePaper,
			Description: deadlineDescription,
			Date:        p.Date,
			Time:        &p.Time,
			Timezone:    &p.Timezone,
			IsActive:    true,
			CreatedByID: src.SystemUserID,
		}
		if err := tx.Omit("CreatedBy").Create(&d).Error; err != nil {
			return err
		}
		if err := tx.Create(&model.AuditLog{
			EntityType:  model.AuditEntityDeadline,
			EntityID:    d.ID,
			Action:      model.AuditActionDeadlineAdded,
			ChangedByID: src.SystemUserID,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

// --- Held records ---

// Reason codes group review reasons for the report. They are stable strings
// (they appear in stored reports), unlike the human-readable texts.
const (
	ReasonWebsite    = "website"
	ReasonDeadline   = "deadline"
	ReasonDate       = "date"
	ReasonLocation   = "location"
	ReasonOnlineOnly = "online_only"
)

// heldReason is one failed check: a stable code plus the text an admin reads.
type heldReason struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// stageHeld stores a held record in import_held_records instead of creating an
// Event: an Event needs real dates and a real place, and we never invent them.
// The row is upserted by the record's identity, so re-runs refresh it rather than
// duplicate it. A failure marks just this record failed; only cancellation aborts.
func stageHeld(ctx context.Context, db *gorm.DB, src sourceRow, runID uint, rec Record, out *RecordReport) error {
	reasons, err := json.Marshal(out.reasons)
	if err == nil {
		var raw []byte
		if raw, err = json.Marshal(rec); err == nil {
			err = db.WithContext(ctx).Exec(`
				INSERT INTO import_held_records (source_id, run_id, name, year, website_url, reasons, record)
				VALUES (?, ?, ?, ?, ?, ?::jsonb, ?::jsonb)
				ON CONFLICT (source_id, name, year, website_url) DO UPDATE
				SET run_id = EXCLUDED.run_id, reasons = EXCLUDED.reasons, record = EXCLUDED.record,
				    resolved_at = NULL, updated_at = NOW()`,
				src.ID, runID, rec.Name, rec.Year, rec.WebsiteURL, string(reasons), string(raw)).Error
		}
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		out.Outcome, out.Reason = OutcomeFailed, fmt.Sprintf("could not stage held record: %v", err)
	}
	return nil
}

// resolveHeld marks a previously staged record as resolved once it was imported cleanly.
func resolveHeld(tx *gorm.DB, src sourceRow, rec Record) error {
	return tx.Exec(`UPDATE import_held_records SET resolved_at = NOW(), updated_at = NOW()
		WHERE source_id = ? AND name = ? AND year = ? AND website_url = ? AND resolved_at IS NULL`,
		src.ID, rec.Name, rec.Year, rec.WebsiteURL).Error
}

// placement is what createEvent did with a candidate: it either created a new
// Event (created) or found the conference already imported (event, created=false).
type placement struct {
	event   *model.Event
	created bool
}

// runContext is what stays fixed for a whole run: the Source row, its Topic
// slugs and the mode. Bundling them keeps settle and createEvent signatures short.
type runContext struct {
	src    sourceRow
	topics []string
	mode   Mode
}

// loadTopics returns the Source's Topics, or an error naming the slugs when any
// is missing or retired. Run calls it once up front so a systemic problem aborts
// the run with one clear error, and createEvent calls it again inside its transaction.
func loadTopics(ctx context.Context, db *gorm.DB, slugs []string) ([]model.Topic, error) {
	var topics []model.Topic
	if err := db.WithContext(ctx).Where("slug IN ? AND retired_at IS NULL", slugs).Find(&topics).Error; err != nil {
		return nil, err
	}
	if len(topics) != len(slugs) {
		return nil, fmt.Errorf("source topics %v are not all available (missing or retired)", slugs)
	}
	return topics, nil
}

// findImported returns the Event this candidate was already imported as, or nil.
// Read-only, so a dry run can report duplicates too.
func findImported(ctx context.Context, db *gorm.DB, src sourceRow, c candidate) (*model.Event, error) {
	_, found, err := resolvePlacement(ctx, db, src, c.Record)
	return found, err
}

// sameData reports whether an existing Event holds exactly what a fresh import
// would write, Tier and Topics included. Anything an admin edited (or upstream
// changed) shows up as a difference.
func sameData(e model.Event, c candidate, topicSlugs []string) bool {
	return e.Name == c.Record.Name && e.FullName == c.Record.FullName && e.Note == c.Record.Note &&
		e.WebsiteURL == c.Record.WebsiteURL && e.Year == c.Record.Year &&
		e.City == c.Place.City && e.Country == c.Place.Country &&
		e.Latitude == c.Location.Latitude && e.Longitude == c.Location.Longitude &&
		e.StartDate.Equal(c.Date.Start) && e.EndDate.Equal(c.Date.End) &&
		e.Tier == model.EventTierUnranked && sameTopics(e.Topics, topicSlugs)
}

func sameTopics(topics []model.Topic, slugs []string) bool {
	have := make([]string, 0, len(topics))
	for _, t := range topics {
		have = append(have, t.Slug)
	}
	want := append([]string(nil), slugs...)
	sort.Strings(have)
	sort.Strings(want)
	return slices.Equal(have, want)
}

// isRemoved reports whether an admin rejected or removed the Event: such an
// Event must not be re-published by a later import.
func isRemoved(e model.Event) bool {
	return e.Status == model.EventStatusRejected || e.DeletedAt.Valid
}

// isSameConference is the identity of an Imported event: same Source, name,
// year and website. Two conferences that only share a name are different.
func isSameConference(e model.Event, src sourceRow, rec Record) bool {
	return e.SourceID != nil && *e.SourceID == src.ID &&
		e.Name == rec.Name && e.Year == rec.Year && e.WebsiteURL == rec.WebsiteURL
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

// resolvePlacement decides where a record lands. Candidate slugs are tried in a
// fixed order (plain, then plain+suffix). At each slug:
//   - this same conference from this Source exists, in ANY state (including
//     rejected or soft-deleted, so an admin's decision survives re-runs)
//     -> return it, create nothing;
//   - some other Event holds the slug as pending or approved (a Submission,
//     another Source, a different conference with the same name) -> next slug;
//   - otherwise the slug is free (a rejected Event frees its slug for others).
//
// Because the order and the suffix are deterministic, a re-run finds its own events.
func resolvePlacement(ctx context.Context, db *gorm.DB, src sourceRow, rec Record) (string, *model.Event, error) {
	base := baseSlug(rec.Name, rec.Year)
	for _, slug := range []string{base, base + "-" + slugSuffix(src.Key, rec)} {
		var rows []model.Event
		// Unscoped: include soft-deleted rows, which still record that we imported it.
		err := db.WithContext(ctx).Unscoped().Preload("Topics").Where("slug = ?", slug).Find(&rows).Error
		if err != nil {
			return "", nil, err
		}
		if mine := pickOwn(rows, src, rec); mine != nil {
			return slug, mine, nil
		}
		if !holdsActive(rows) {
			return slug, nil, nil
		}
	}
	return "", nil, errors.New("slug " + base + " and its suffixed variant are both taken by other events")
}

// pickOwn returns this conference's row among the rows sharing a slug,
// preferring a live one over a rejected or removed one.
func pickOwn(rows []model.Event, src sourceRow, rec Record) *model.Event {
	var removed *model.Event
	for i := range rows {
		if !isSameConference(rows[i], src, rec) {
			continue
		}
		if !isRemoved(rows[i]) {
			return &rows[i]
		}
		removed = &rows[i]
	}
	return removed
}

// holdsActive reports whether any row is a live (pending or approved) Event.
func holdsActive(rows []model.Event) bool {
	for _, e := range rows {
		if !e.DeletedAt.Valid && e.Status != model.EventStatusRejected {
			return true
		}
	}
	return false
}
