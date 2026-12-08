package importer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// --- Identity helpers (pure) ---

// canonicalURL makes two spellings of one website compare equal: scheme, "www.",
// letter case of the host, a trailing slash and a #fragment are ignored.
// Anything that does not parse is compared as trimmed, lower-cased text.
func canonicalURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return strings.ToLower(raw)
	}
	out := strings.TrimPrefix(strings.ToLower(u.Host), "www.") + strings.TrimRight(u.EscapedPath(), "/")
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out
}

// normalisedName keeps only lower-case letters and digits, so "ICSE", "I.C.S.E." and
// "icse " are one name.
func normalisedName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// payloadChecksum fingerprints the upstream payload exactly as the Source gave it
// (%#v prints every field in declaration order, so the text, and the hash, are
// stable, and unlike json.Marshal it has no error to discard).
func payloadChecksum(rec Record) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%#v", rec)))
	return hex.EncodeToString(sum[:])
}

// --- Matching ---

// suspicion is an existing Event an upstream record might be the same conference as.
// It is only ever reported: the record gets its own pending Event and an admin decides.
type suspicion struct {
	Kind  ReviewKind
	Event model.Event
}

// ReviewKind says what an import review is about.
type ReviewKind string

const (
	reviewDuplicate ReviewKind = "duplicate"  // looks like a manual Submission or another Source's Event
	reviewURLChange ReviewKind = "url_change" // looks like this Source's own Event under another website
)

// describe names the other record so an admin can find it.
func (s suspicion) describe() string {
	return fmt.Sprintf("%s (event #%d, %s)", s.Event.Name, s.Event.ID, s.Event.WebsiteURL)
}

// reason tells an admin why the record waits.
func (s suspicion) reason() string {
	if s.Kind == reviewURLChange {
		return "same name and year as an Event imported under another website (possible URL change): " + s.describe()
	}
	return "likely duplicate of an Event not imported from this Source: " + s.describe()
}

// findMatch looks for the Event an upstream record was already imported as, within
// the same Source only (a Submission or another Source's Event is never a match).
// Stages, in order:
//  1. the stored source key (provenance), which survives admin edits to name or website;
//  2. the exact canonical website, within the same year (one website can host several
//     years, and those are different conferences).
//
// Nothing else is ever a match. Without one, the record is a new Event, and findMatch
// reports what it might be a duplicate of, for an admin to decide:
//   - url_change: the same name and year from this Source under another website;
//   - duplicate: a live Event of the same year that is not from this Source with the same name or website.
//
// Removed (rejected or soft-deleted) Events still match, so an admin's decision
// survives re-runs.
func findMatch(ctx context.Context, db *gorm.DB, src sourceRow, rec Record) (found *model.Event, suspect *suspicion, err error) {
	var byKey []model.Event
	err = db.WithContext(ctx).Unscoped().Preload("Topics").
		Joins("JOIN import_records ir ON ir.event_id = events.id").
		Where("ir.source_id = ? AND ir.source_key = ?", src.ID, rec.SourceKey).
		Find(&byKey).Error
	if err != nil || len(byKey) > 0 {
		return firstOf(byKey), nil, err
	}

	var sameYear []model.Event
	err = db.WithContext(ctx).Unscoped().Preload("Topics").
		Where("source_id = ? AND year = ?", src.ID, rec.Year).Find(&sameYear).Error
	if err != nil {
		return nil, nil, err
	}
	var byURL []model.Event
	for _, e := range sameYear {
		if canonicalURL(e.WebsiteURL) == canonicalURL(rec.WebsiteURL) {
			byURL = append(byURL, e)
		}
	}
	if len(byURL) > 0 {
		return preferLive(byURL), nil, nil
	}
	for _, e := range sameYear {
		if !isRemoved(e) && normalisedName(e.Name) == normalisedName(rec.Name) {
			return nil, &suspicion{reviewURLChange, e}, nil
		}
	}

	var manual []model.Event
	err = db.WithContext(ctx).
		Where("(source_id IS NULL OR source_id <> ?) AND year = ? AND status <> ?", src.ID, rec.Year, model.EventStatusRejected).
		Order("id").Find(&manual).Error // soft-deleted rows are excluded by GORM
	if err != nil {
		return nil, nil, err
	}
	for _, e := range manual {
		if normalisedName(e.Name) == normalisedName(rec.Name) || canonicalURL(e.WebsiteURL) == canonicalURL(rec.WebsiteURL) {
			return nil, &suspicion{reviewDuplicate, e}, nil
		}
	}
	return nil, nil, nil
}

func firstOf(rows []model.Event) *model.Event {
	if len(rows) == 0 {
		return nil
	}
	return &rows[0]
}

// preferLive returns a live row over a rejected or removed one.
func preferLive(rows []model.Event) *model.Event {
	for i := range rows {
		if !isRemoved(rows[i]) {
			return &rows[i]
		}
	}
	return &rows[0]
}

// --- Provenance ---

// recordProvenance stores (first time) and refreshes provenance for an Event the
// importer created or recognised. It never touches the Event, so re-running an
// unchanged commit changes nothing on Events or Deadlines. ON CONFLICT DO NOTHING
// keeps the original checksum and commit ("original payload"), and also makes a
// website match against an Event that already has another key harmless.
//
// baseline is the importer-owned values just written for a newly created Event; nil
// (an Event we only recognised) leaves the baseline unknown until a sync proves it.
// It is only stored with a new row: for an existing row ON CONFLICT DO NOTHING drops
// it, and applySync owns every later baseline write.
func recordProvenance(ctx context.Context, tx *gorm.DB, run runContext, eventID uint, c candidate, baseline fieldValues) error {
	var synced *string
	if baseline != nil {
		raw, err := json.Marshal(baseline)
		if err != nil {
			return err
		}
		s := string(raw)
		synced = &s
	}
	tx = tx.WithContext(ctx)
	err := tx.Exec(`INSERT INTO import_records (source_id, source_key, event_id, checksum, upstream_commit, synced)
		VALUES (?, ?, ?, ?, ?, ?::jsonb) ON CONFLICT DO NOTHING`,
		run.src.ID, c.Record.SourceKey, eventID, c.Checksum, run.commit, synced).Error
	if err != nil {
		return err
	}
	return tx.Exec(`UPDATE import_records SET last_seen_at = NOW(), updated_at = NOW() WHERE event_id = ?`, eventID).Error
}
