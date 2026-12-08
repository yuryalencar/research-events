package service_test

// Ticket #3 "Admin manages Topics" — seam: service pure functions.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/service"
)

func TestNormalizeTopicName(t *testing.T) {
	t.Run("trims surrounding whitespace and collapses inner runs", func(t *testing.T) {
		got, err := service.NormalizeTopicName("  Machine   Learning \t")
		require.NoError(t, err)
		assert.Equal(t, "Machine Learning", got)
	})

	t.Run("rejects an empty or blank name", func(t *testing.T) {
		for _, in := range []string{"", "   ", "\t\n"} {
			_, err := service.NormalizeTopicName(in)
			assert.Error(t, err, "input %q", in)
		}
	})

	t.Run("rejects a name longer than 255 characters", func(t *testing.T) {
		_, err := service.NormalizeTopicName(strings.Repeat("a", 256))
		assert.Error(t, err)
	})

	t.Run("is pure: same input gives the same output", func(t *testing.T) {
		a, _ := service.NormalizeTopicName(" Security ")
		b, _ := service.NormalizeTopicName(" Security ")
		assert.Equal(t, a, b)
	})
}

func TestTopicSlug(t *testing.T) {
	cases := map[string]string{
		"Security":                      "security",
		"Software Engineering":          "software-engineering",
		"  Human–Computer  Interaction": "human-computer-interaction",
		"AI & Machine Learning!":        "ai-machine-learning",
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := service.TopicSlug(name)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}

	t.Run("rejects a name whose slug would exceed the 100-character column", func(t *testing.T) {
		_, err := service.TopicSlug(strings.Repeat("a", 101))
		assert.Error(t, err)
	})

	t.Run("accepts a name whose slug is exactly 100 characters", func(t *testing.T) {
		got, err := service.TopicSlug(strings.Repeat("a", 100))
		require.NoError(t, err)
		assert.Len(t, got, 100)
	})

	t.Run("rejects a name with no letters or digits", func(t *testing.T) {
		_, err := service.TopicSlug("!!!")
		assert.Error(t, err)
	})
}

// Acceptance criterion: "Every change writes an audit entry".

func TestBuildTopicAuditLog(t *testing.T) {
	t.Run("created records the new name and slug", func(t *testing.T) {
		got, err := service.BuildTopicCreatedAuditLog(7, 1, "Security", "security")
		require.NoError(t, err)

		assert.Equal(t, model.AuditEntityTopic, got.EntityType)
		assert.Equal(t, model.AuditActionCreated, got.Action)
		assert.Equal(t, uint(7), got.EntityID)
		assert.Equal(t, uint(1), got.ChangedByID)
		assert.JSONEq(t, `{"name":"Security","slug":"security"}`, string(got.Diff))
	})

	t.Run("renamed records before and after", func(t *testing.T) {
		got, err := service.BuildTopicRenamedAuditLog(7, 1, "Security", "Cyber Security")
		require.NoError(t, err)

		assert.Equal(t, model.AuditEntityTopic, got.EntityType)
		assert.Equal(t, model.AuditActionUpdated, got.Action)
		assert.JSONEq(t, `{"name":{"before":"Security","after":"Cyber Security"}}`, string(got.Diff))
	})

	t.Run("retired uses the retired action", func(t *testing.T) {
		got, err := service.BuildTopicRetiredAuditLog(7, 1, "Security")
		require.NoError(t, err)

		assert.Equal(t, model.AuditEntityTopic, got.EntityType)
		assert.Equal(t, model.AuditActionRetired, got.Action)
		assert.JSONEq(t, `{"name":"Security","retired":true}`, string(got.Diff))
	})
}
