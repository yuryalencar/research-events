package repository_test

// Ticket #2 "Topics replace Domain": the topics table is seeded by migration and
// listed through TopicRepository (seam 2 — repository against the real test DB).

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/model"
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

// --- Ticket #3 "Admin manages Topics" ---

func TestTopicRepository_Create_PersistsTheTopic(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	repo := repository.NewTopicRepository(tx)

	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"})

	require.NoError(t, err)
	assert.NotZero(t, created.ID)
	found, err := repo.FindByID(context.Background(), created.ID)
	require.NoError(t, err)
	assert.Equal(t, "Security", found.Name)
	assert.Nil(t, found.RetiredAt)
}

func TestTopicRepository_Create_RejectsDuplicateNameIgnoringCase(t *testing.T) {
	// Acceptance criterion: "Duplicate Topic names are rejected"
	tx, rollback := beginTx(t)
	defer rollback()
	repo := repository.NewTopicRepository(tx)
	_, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"})
	require.NoError(t, err)

	_, err = repo.Create(context.Background(), model.Topic{Slug: "security-2", Name: "SECURITY"})

	assert.ErrorIs(t, err, repository.ErrTopicNameTaken)
}

func TestTopicRepository_Create_RejectsDuplicateSlug(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	repo := repository.NewTopicRepository(tx)
	_, err := repo.Create(context.Background(), model.Topic{Slug: "ai-ml", Name: "AI ML"})
	require.NoError(t, err)

	_, err = repo.Create(context.Background(), model.Topic{Slug: "ai-ml", Name: "AI & ML"})

	assert.ErrorIs(t, err, repository.ErrTopicNameTaken)
}

func TestTopicRepository_Rename_ChangesNameAndKeepsSlug(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"})
	require.NoError(t, err)

	renamed, err := repo.Rename(context.Background(), created.ID, "Cyber Security")

	require.NoError(t, err)
	assert.Equal(t, "Cyber Security", renamed.Name)
	assert.Equal(t, "security", renamed.Slug, "slug is the stable API key and must not change on rename")
}

func TestTopicRepository_Rename_RejectsNameUsedByAnotherTopic(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"})
	require.NoError(t, err)

	_, err = repo.Rename(context.Background(), created.ID, "software engineering")

	assert.ErrorIs(t, err, repository.ErrTopicNameTaken)
}

func TestTopicRepository_Rename_UnknownTopicReturnsNotFound(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	_, err := repository.NewTopicRepository(tx).Rename(context.Background(), 999999, "Whatever")

	assert.ErrorIs(t, err, repository.ErrNotFound)
}

func TestTopicRepository_Retire_HidesTheTopicFromListButNotFromListAll(t *testing.T) {
	// Acceptance criterion: retired Topics cannot be chosen for new Events.
	tx, rollback := beginTx(t)
	defer rollback()
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"})
	require.NoError(t, err)
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	retired, err := repo.Retire(context.Background(), created.ID, at)

	require.NoError(t, err)
	require.NotNil(t, retired.RetiredAt)
	assert.True(t, retired.RetiredAt.Equal(at))

	active, err := repo.List(context.Background())
	require.NoError(t, err)
	for _, topic := range active {
		assert.NotEqual(t, "security", topic.Slug, "List must only return active Topics")
	}
	all, err := repo.ListAll(context.Background())
	require.NoError(t, err)
	slugs := make([]string, 0, len(all))
	for _, topic := range all {
		slugs = append(slugs, topic.Slug)
	}
	assert.Contains(t, slugs, "security")
}

func TestTopicRepository_Retire_UnknownTopicReturnsNotFound(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	_, err := repository.NewTopicRepository(tx).Retire(context.Background(), 999999, time.Now())

	assert.ErrorIs(t, err, repository.ErrNotFound)
}

func TestTopicRepository_Retire_AlreadyRetiredReturnsErrTopicRetired(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"})
	require.NoError(t, err)
	_, err = repo.Retire(context.Background(), created.ID, time.Now())
	require.NoError(t, err)

	_, err = repo.Retire(context.Background(), created.ID, time.Now())

	assert.ErrorIs(t, err, repository.ErrTopicRetired)
}
