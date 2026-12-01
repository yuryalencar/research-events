package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/yuryalencar/research-events/internal/model"
)

// maxTopicNameLength mirrors topics.name VARCHAR(255).
const maxTopicNameLength = 255

// maxTopicSlugLength mirrors topics.slug VARCHAR(100). A 255-character name can
// derive a longer slug, so TopicSlug rejects it up front (a clean 400) instead of
// letting Postgres fail the insert (a 500).
const maxTopicSlugLength = 100

// --- Public functions ---

// FP: pure function
// NormalizeTopicName trims the name and collapses inner whitespace runs, then
// checks it is non-empty and fits the column.
// A pure function depends only on its arguments and has no side effects, so the
// same input always yields the same output — no mocks needed to test it.
func NormalizeTopicName(name string) (string, error) {
	normalized := strings.Join(strings.Fields(name), " ")
	if normalized == "" {
		return "", errors.New("name is required")
	}
	if len([]rune(normalized)) > maxTopicNameLength {
		return "", errors.New("name must be at most 255 characters")
	}
	return normalized, nil
}

// FP: pure function
// TopicSlug derives the stable API key from a Topic name: lowercase letters and
// digits, runs of anything else collapsed into a single hyphen.
// Pure: no I/O. Keeping slug derivation out of the repository means the rule is
// testable in isolation and the DB layer only stores what it is given.
func TopicSlug(name string) (string, error) {
	var b strings.Builder
	pendingHyphen := false
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if pendingHyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			pendingHyphen = false
			b.WriteRune(r)
			continue
		}
		pendingHyphen = true
	}
	if b.Len() == 0 {
		return "", errors.New("name must contain at least one letter or digit")
	}
	if b.Len() > maxTopicSlugLength {
		return "", errors.New("name is too long to derive a slug of at most 100 characters")
	}
	return b.String(), nil
}

// FP: no side effects
// BuildTopicCreatedAuditLog only computes the audit entry for a new Topic; it
// never writes it. "No side effects" means calling this function changes nothing
// outside itself, so calling it twice is harmless and tests need no database.
// The repository persists the returned row in the same transaction as the Topic.
func BuildTopicCreatedAuditLog(topicID, adminID uint, name, slug string) (model.AuditLog, error) {
	return buildTopicAuditLog(topicID, adminID, model.AuditActionCreated, map[string]any{
		"name": name,
		"slug": slug,
	})
}

// FP: no side effects
// BuildTopicRenamedAuditLog computes the before/after diff of a rename without
// touching storage. Keeping the diff computation free of I/O means the same
// inputs always give the same entry, which is what makes the audit trail
// reproducible and the function trivially testable.
func BuildTopicRenamedAuditLog(topicID, adminID uint, oldName, newName string) (model.AuditLog, error) {
	return buildTopicAuditLog(topicID, adminID, model.AuditActionUpdated, map[string]any{
		"name": map[string]string{"before": oldName, "after": newName},
	})
}

// FP: no side effects
// BuildTopicRetiredAuditLog computes the audit entry for retiring a Topic and
// does nothing else. Because building the entry is separate from saving it, a
// failed save can never leave a half-built entry behind, and the entry can be
// inspected in a test before anything is persisted.
func BuildTopicRetiredAuditLog(topicID, adminID uint, name string) (model.AuditLog, error) {
	return buildTopicAuditLog(topicID, adminID, model.AuditActionRetired, map[string]any{
		"name":    name,
		"retired": true,
	})
}

// --- Private functions ---

// FP: pure function
// buildTopicAuditLog is the shared constructor for Topic audit entries, so the
// three public builders cannot drift apart on entity type or diff encoding.
// Pure: depends only on its arguments. The marshal error is returned, never
// discarded, so the caller can abort the whole change instead of losing the diff.
func buildTopicAuditLog(topicID, adminID uint, action model.AuditAction, diff map[string]any) (model.AuditLog, error) {
	encoded, err := json.Marshal(diff)
	if err != nil {
		return model.AuditLog{}, fmt.Errorf("encode topic audit diff: %w", err)
	}
	return model.AuditLog{
		EntityType:  model.AuditEntityTopic,
		EntityID:    topicID,
		Action:      action,
		ChangedByID: adminID,
		Diff:        model.JSONB(encoded),
	}, nil
}
