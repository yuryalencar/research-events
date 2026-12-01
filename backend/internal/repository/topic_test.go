package repository_test

// Ticket #2 "Topics replace Domain": the topics table is seeded by migration and
// listed through TopicRepository (seam 2 — repository against the real test DB).

import (
	"context"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/repository"
)

func TestTopicRepository_List_ReturnsSeededTopicsSortedByName(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	repo := repository.NewTopicRepository(tx)

	got, err := repo.List(context.Background())

	require.NoError(t, err)

	nameBySlug := make(map[string]string, len(got))
	names := make([]string, 0, len(got))
	for _, topic := range got {
		nameBySlug[topic.Slug] = topic.Name
		names = append(names, topic.Name)
	}
	assert.Equal(t, "Computer Science", nameBySlug["computer-science"])
	assert.Equal(t, "Software Engineering", nameBySlug["software-engineering"])
	assert.True(t, sort.StringsAreSorted(names), "topics must be sorted by name, got %v", names)
}
