package repository_test

// Ticket #2 "Topics replace Domain": the topics table is seeded by migration and
// listed through TopicRepository (seam 2 — repository against the real test DB).

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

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

// auditCreated / auditRenamed / auditRetired build the audit rows the handler
// would pass in; the repository must persist them in the same transaction.
func auditCreated(adminID uint) func(model.Topic) (model.AuditLog, error) {
	return func(created model.Topic) (model.AuditLog, error) {
		return model.AuditLog{EntityType: model.AuditEntityTopic, EntityID: created.ID, Action: model.AuditActionCreated, ChangedByID: adminID}, nil
	}
}

func auditRenamed(adminID uint) func(before, after model.Topic) (model.AuditLog, error) {
	return func(before, after model.Topic) (model.AuditLog, error) {
		diff := `{"name":{"before":"` + before.Name + `","after":"` + after.Name + `"}}`
		return model.AuditLog{EntityType: model.AuditEntityTopic, EntityID: after.ID, Action: model.AuditActionUpdated, ChangedByID: adminID, Diff: model.JSONB(diff)}, nil
	}
}

func auditRetired(adminID uint) func(model.Topic) (model.AuditLog, error) {
	return func(retired model.Topic) (model.AuditLog, error) {
		return model.AuditLog{EntityType: model.AuditEntityTopic, EntityID: retired.ID, Action: model.AuditActionRetired, ChangedByID: adminID}, nil
	}
}

// topicAuditActions returns the audit actions recorded for a Topic, oldest first.
func topicAuditActions(t *testing.T, tx *gorm.DB, topicID uint) []string {
	t.Helper()
	var actions []string
	require.NoError(t, tx.Model(&model.AuditLog{}).
		Where("entity_type = ? AND entity_id = ?", model.AuditEntityTopic, topicID).
		Order("id ASC").Pluck("action", &actions).Error)
	return actions
}

func TestTopicRepository_Create_PersistsTheTopicAndItsAuditRow(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")
	repo := repository.NewTopicRepository(tx)

	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"}, auditCreated(admin.ID))

	require.NoError(t, err)
	assert.NotZero(t, created.ID)
	found, err := repo.FindByID(context.Background(), created.ID)
	require.NoError(t, err)
	assert.Equal(t, "Security", found.Name)
	assert.Nil(t, found.RetiredAt)
	assert.Equal(t, []string{"created"}, topicAuditActions(t, tx, created.ID))
}

func TestTopicRepository_Create_RollsBackTheTopicWhenTheAuditRowFails(t *testing.T) {
	// "Every change writes an audit entry": no audit row means no change.
	tx, rollback := beginTx(t)
	defer rollback()
	repo := repository.NewTopicRepository(tx)

	_, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"}, auditCreated(0)) // user 0 violates the FK

	require.Error(t, err)
	all, listErr := repo.ListAll(context.Background())
	require.NoError(t, listErr)
	for _, topic := range all {
		assert.NotEqual(t, "security", topic.Slug, "the Topic must not survive a failed audit write")
	}
}

func TestTopicRepository_Create_RejectsDuplicateNameIgnoringCase(t *testing.T) {
	// Acceptance criterion: "Duplicate Topic names are rejected"
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")
	repo := repository.NewTopicRepository(tx)
	_, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"}, auditCreated(admin.ID))
	require.NoError(t, err)

	_, err = repo.Create(context.Background(), model.Topic{Slug: "security-2", Name: "SECURITY"}, auditCreated(admin.ID))

	assert.ErrorIs(t, err, repository.ErrTopicNameTaken)
}

func TestTopicRepository_Create_RejectsDuplicateSlug(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")
	repo := repository.NewTopicRepository(tx)
	_, err := repo.Create(context.Background(), model.Topic{Slug: "c", Name: "C"}, auditCreated(admin.ID))
	require.NoError(t, err)

	_, err = repo.Create(context.Background(), model.Topic{Slug: "c", Name: "C++"}, auditCreated(admin.ID))

	assert.ErrorIs(t, err, repository.ErrTopicNameTaken)
}

func TestTopicRepository_Rename_ChangesNameKeepsSlugAndAuditsBeforeAfter(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"}, auditCreated(admin.ID))
	require.NoError(t, err)

	renamed, err := repo.Rename(context.Background(), created.ID, "Cyber Security", auditRenamed(admin.ID))

	require.NoError(t, err)
	assert.Equal(t, "Cyber Security", renamed.Name)
	assert.Equal(t, "security", renamed.Slug, "slug is the stable API key and must not change on rename")
	assert.Equal(t, []string{"created", "updated"}, topicAuditActions(t, tx, created.ID))
	var diff string
	require.NoError(t, tx.Raw("SELECT diff::text FROM audit_logs WHERE entity_type='topic' AND entity_id=? AND action='updated'", created.ID).Scan(&diff).Error)
	assert.JSONEq(t, `{"name":{"before":"Security","after":"Cyber Security"}}`, diff, "the before name comes from the locked row")
}

func TestTopicRepository_Rename_SameNameReturnsErrTopicUnchangedAndWritesNoAudit(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"}, auditCreated(admin.ID))
	require.NoError(t, err)

	_, err = repo.Rename(context.Background(), created.ID, "Security", auditRenamed(admin.ID))

	assert.ErrorIs(t, err, repository.ErrTopicUnchanged)
	assert.Equal(t, []string{"created"}, topicAuditActions(t, tx, created.ID))
}

func TestTopicRepository_Rename_AllowsChangingOnlyTheCase(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "ai", Name: "ai"}, auditCreated(admin.ID))
	require.NoError(t, err)

	renamed, err := repo.Rename(context.Background(), created.ID, "AI", auditRenamed(admin.ID))

	require.NoError(t, err)
	assert.Equal(t, "AI", renamed.Name)
}

func TestTopicRepository_Rename_RejectsNameUsedByAnotherTopicAndWritesNoAudit(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"}, auditCreated(admin.ID))
	require.NoError(t, err)

	_, err = repo.Rename(context.Background(), created.ID, "software engineering", auditRenamed(admin.ID))

	assert.ErrorIs(t, err, repository.ErrTopicNameTaken)
	assert.Equal(t, []string{"created"}, topicAuditActions(t, tx, created.ID))
}

func TestTopicRepository_Rename_UnknownTopicReturnsNotFound(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")

	_, err := repository.NewTopicRepository(tx).Rename(context.Background(), 999999, "Whatever", auditRenamed(admin.ID))

	assert.ErrorIs(t, err, repository.ErrNotFound)
}

func TestTopicRepository_Retire_HidesTheTopicFromListButNotFromListAllAndAudits(t *testing.T) {
	// Acceptance criterion: retired Topics cannot be chosen for new Events.
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"}, auditCreated(admin.ID))
	require.NoError(t, err)
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	retired, err := repo.Retire(context.Background(), created.ID, at, auditRetired(admin.ID))

	require.NoError(t, err)
	require.NotNil(t, retired.RetiredAt)
	assert.True(t, retired.RetiredAt.Equal(at))
	assert.Equal(t, []string{"created", "retired"}, topicAuditActions(t, tx, created.ID))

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
	admin := newReviewer(t, tx, "admin@example.com")

	_, err := repository.NewTopicRepository(tx).Retire(context.Background(), 999999, time.Now(), auditRetired(admin.ID))

	assert.ErrorIs(t, err, repository.ErrNotFound)
}

func TestTopicRepository_Retire_AlreadyRetiredReturnsErrTopicAlreadyRetiredAndWritesNoAudit(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"}, auditCreated(admin.ID))
	require.NoError(t, err)
	_, err = repo.Retire(context.Background(), created.ID, time.Now(), auditRetired(admin.ID))
	require.NoError(t, err)

	_, err = repo.Retire(context.Background(), created.ID, time.Now(), auditRetired(admin.ID))

	assert.ErrorIs(t, err, repository.ErrTopicAlreadyRetired)
	assert.Equal(t, []string{"created", "retired"}, topicAuditActions(t, tx, created.ID))
}

func TestTopicRepository_Retire_DoesNotRevertOnALaterRename(t *testing.T) {
	// Regression: a full-row Save on rename used to be able to clear retired_at.
	tx, rollback := beginTx(t)
	defer rollback()
	admin := newReviewer(t, tx, "admin@example.com")
	repo := repository.NewTopicRepository(tx)
	created, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"}, auditCreated(admin.ID))
	require.NoError(t, err)
	_, err = repo.Retire(context.Background(), created.ID, time.Now(), auditRetired(admin.ID))
	require.NoError(t, err)

	renamed, err := repo.Rename(context.Background(), created.ID, "Cyber Security", auditRenamed(admin.ID))

	require.NoError(t, err)
	assert.NotNil(t, renamed.RetiredAt, "renaming a retired Topic keeps it retired")
}

func TestTopicRepository_Create_RollsBackWhenBuildingTheAuditRowFails(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	repo := repository.NewTopicRepository(tx)
	boom := errors.New("cannot build audit")

	_, err := repo.Create(context.Background(), model.Topic{Slug: "security", Name: "Security"},
		func(model.Topic) (model.AuditLog, error) { return model.AuditLog{}, boom })

	require.ErrorIs(t, err, boom)
	all, listErr := repo.ListAll(context.Background())
	require.NoError(t, listErr)
	for _, topic := range all {
		assert.NotEqual(t, "security", topic.Slug)
	}
}
