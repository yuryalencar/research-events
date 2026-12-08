package importer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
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
	Checksum  string // sha256 of the upstream payload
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

// importEvent places one clean record, in a single transaction.
//
// New conference: it inserts one approved Imported event with its Topic links,
// Deadlines and audit entries. Approval without review is the ADR 0001 exception:
// it applies only here, never to public Submissions.
//
// Already imported: it creates nothing, so re-running never duplicates. Unless an
// admin rejected or removed the Event, it merges upstream changes into the
// importer-owned fields (see sync.go).
func importEvent(ctx context.Context, db *gorm.DB, run runContext, c candidate) (placement, error) {
	src := run.src
	var result placement
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		found, suspect, err := findMatch(ctx, tx, src, c.Record)
		if err != nil {
			return err
		}
		if found != nil {
			result = placement{event: found}
			if err := recordProvenance(ctx, tx, run, found.ID, c, nil); err != nil {
				return err
			}
			if found.Status != model.EventStatusPending || isRemoved(*found) {
				// An admin approved, rejected or removed it: any open review is decided.
				if err := resolveReviews(ctx, tx, found.ID, nil); err != nil {
					return err
				}
			}
			if isRemoved(*found) {
				return nil // an admin's rejection or removal is final: nothing is synced
			}
			plan, err := planFor(ctx, tx, *found, src.SystemUserID, c)
			if err != nil {
				return err
			}
			result.sync = plan
			return applySync(ctx, tx, run, *found, c, plan)
		}
		slug, err := freeSlug(ctx, tx, src, c.Record)
		if err != nil {
			return err
		}
		topics, err := loadTopics(ctx, tx, run.topics)
		if err != nil {
			return err
		}

		// A likely duplicate is never published without an admin (ADR 0001): it is
		// created pending, with the other record named in its review.
		status := model.EventStatusApproved
		if suspect != nil {
			status = model.EventStatusPending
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
			Status:          status,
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
		result = placement{event: &event, created: true, suspect: suspect}
		created := model.AuditLog{
			EntityType:  model.AuditEntityEvent,
			EntityID:    event.ID,
			Action:      model.AuditActionCreated,
			ChangedByID: src.SystemUserID,
		}
		var reviewReason string
		if suspect != nil {
			reviewReason = suspect.reason()
			created.Reason = &reviewReason
		}
		if err := tx.Create(&created).Error; err != nil {
			return err
		}
		if suspect != nil {
			if err := tx.Exec(`INSERT INTO import_reviews (source_id, event_id, related_event_id, run_id, kind, reason)
				VALUES (?, ?, ?, ?, ?, ?)`, src.ID, event.ID, suspect.Event.ID, run.runID, suspect.Kind, reviewReason).Error; err != nil {
				return err
			}
		}
		if err := createDeadlines(tx, src, event.ID, c.Deadlines); err != nil {
			return err
		}
		if err := recordProvenance(ctx, tx, run, event.ID, c, upstreamValues(c)); err != nil {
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
		if _, err := insertDeadline(tx, src, eventID, p); err != nil {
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
func stageHeld(ctx context.Context, db *gorm.DB, run runContext, rec Record, out *RecordReport) error {
	src, runID := run.src, run.runID
	reasons, err := json.Marshal(out.reasons)
	if err == nil {
		var raw []byte
		if raw, err = json.Marshal(rec); err == nil {
			err = retry(ctx, run.retry, isTransientDB, func() error {
				return db.WithContext(ctx).Exec(`
				INSERT INTO import_held_records (source_id, run_id, name, year, website_url, reasons, record)
				VALUES (?, ?, ?, ?, ?, ?::jsonb, ?::jsonb)
				ON CONFLICT (source_id, name, year, website_url) DO UPDATE
				SET run_id = EXCLUDED.run_id, reasons = EXCLUDED.reasons, record = EXCLUDED.record,
				    resolved_at = NULL, updated_at = NOW()`,
					src.ID, runID, rec.Name, rec.Year, rec.WebsiteURL, string(reasons), string(raw)).Error
			})
		}
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil && isTransientDB(err):
		return fmt.Errorf("database unavailable while staging %q: %w", rec.Name, err)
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

// placement is what importEvent did with a candidate: it either created a new
// Event (created) or found the conference already imported (event, created=false).
type placement struct {
	event   *model.Event
	created bool
	suspect *suspicion // an existing Event this one may duplicate (created pending, never merged)
	sync    syncPlan
}

// runContext is what stays fixed for a whole run: the Source row, its Topic
// slugs and the mode. Bundling them keeps settle and importEvent signatures short.
type runContext struct {
	src    sourceRow
	topics []string
	mode   Mode
	commit string // upstream commit of this run
	runID  uint
	retry  RetryPolicy
	seen   seenSet // filled while the run goes; a map, so copies of runContext share it
}

// loadTopics returns the Source's Topics, or an error naming the slugs when any
// is missing or retired. Run calls it once up front so a systemic problem aborts
// the run with one clear error, and importEvent calls it again inside its transaction.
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

// isRemoved reports whether an admin rejected or removed the Event: such an
// Event must not be re-published by a later import.
func isRemoved(e model.Event) bool {
	return e.Status == model.EventStatusRejected || e.DeletedAt.Valid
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

// freeSlug picks the slug a new Event gets. Candidates are tried in a fixed order
// (plain, then plain+suffix) and the first one no live (pending or approved) Event
// holds wins; a rejected or removed Event frees its slug. The suffix comes from the
// record's identity, so the same upstream row always gets the same slug.
func freeSlug(ctx context.Context, db *gorm.DB, src sourceRow, rec Record) (string, error) {
	base := baseSlug(rec.Name, rec.Year)
	for _, slug := range []string{base, base + "-" + slugSuffix(src.Key, rec)} {
		var rows []model.Event
		// Unscoped: include soft-deleted rows, so the check sees every row sharing the slug.
		if err := db.WithContext(ctx).Unscoped().Where("slug = ?", slug).Find(&rows).Error; err != nil {
			return "", err
		}
		if !holdsActive(rows) {
			return slug, nil
		}
	}
	return "", errors.New("slug " + base + " and its suffixed variant are both taken by other events")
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

// resolveReviews closes the open review of an Event once an admin has decided it
// (approved or rejected it, or approved its match). by is nil when the decision was
// seen in the Event's status rather than made through ApproveMatch.
func resolveReviews(ctx context.Context, tx *gorm.DB, eventID uint, by *uint) error {
	return tx.WithContext(ctx).Exec(`UPDATE import_reviews SET resolved_at = NOW(), resolved_by_id = ?, updated_at = NOW()
		WHERE event_id = ? AND resolved_at IS NULL`, by, eventID).Error
}
