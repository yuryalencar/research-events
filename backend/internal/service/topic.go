package service

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"

	"github.com/yuryalencar/research-events/internal/model"
)

// maxTopicNameLength mirrors topics.name VARCHAR(255).
const maxTopicNameLength = 255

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
	return b.String(), nil
}

// FP: no side effects
// BuildTopicCreatedAuditLog only computes the audit entry for a new Topic; the
// handler decides when to persist it. Separating computation from I/O keeps each
// piece independently testable.
func BuildTopicCreatedAuditLog(topicID, adminID uint, name, slug string) model.AuditLog {
	return buildTopicAuditLog(topicID, adminID, model.AuditActionCreated, map[string]any{
		"name": name,
		"slug": slug,
	})
}

// FP: no side effects
// BuildTopicRenamedAuditLog computes the before/after diff of a rename.
// Nothing is written here — the caller persists the returned value.
func BuildTopicRenamedAuditLog(topicID, adminID uint, oldName, newName string) model.AuditLog {
	return buildTopicAuditLog(topicID, adminID, model.AuditActionUpdated, map[string]any{
		"name": map[string]string{"before": oldName, "after": newName},
	})
}

// FP: no side effects
// BuildTopicRetiredAuditLog computes the audit entry for retiring a Topic.
func BuildTopicRetiredAuditLog(topicID, adminID uint, name string) model.AuditLog {
	return buildTopicAuditLog(topicID, adminID, model.AuditActionRetired, map[string]any{
		"name":    name,
		"retired": true,
	})
}

// --- Private functions ---

// FP: pure function
// buildTopicAuditLog is the shared constructor for Topic audit entries, so the
// three public builders cannot drift apart on entity type or diff encoding.
func buildTopicAuditLog(topicID, adminID uint, action model.AuditAction, diff map[string]any) model.AuditLog {
	// Marshal cannot fail for maps of strings, bools and string maps; if it ever
	// did, an empty diff is still a valid audit row, so we fall back to it
	// rather than losing the entry.
	encoded, err := json.Marshal(diff)
	if err != nil {
		encoded = nil
	}
	return model.AuditLog{
		EntityType:  model.AuditEntityTopic,
		EntityID:    topicID,
		Action:      action,
		ChangedByID: adminID,
		Diff:        model.JSONB(encoded),
	}
}
