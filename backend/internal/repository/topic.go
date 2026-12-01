package repository

//go:generate mockgen -source=topic.go -destination=mocks/mock_topic.go -package=mocks

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/yuryalencar/research-events/internal/model"
)

// --- Interface ---

// TopicRepository defines persistence operations for the Topic model.
type TopicRepository interface {
	// List returns every ACTIVE (not retired) Topic sorted by name ascending.
	// This is what Event pickers and filters use.
	List(ctx context.Context) ([]model.Topic, error)
	// ListAll returns every Topic, retired ones included, sorted by name. Admin only.
	ListAll(ctx context.Context) ([]model.Topic, error)
	// FindByID returns ErrNotFound when no Topic has that ID.
	FindByID(ctx context.Context, id uint) (model.Topic, error)
	// Create inserts a Topic and its audit row in ONE transaction, so there is
	// never a change without its audit entry. auditFor receives the stored Topic
	// (with its new ID) and returns the row to persist — a first-class function
	// keeps audit-building pure and in the service layer.
	// Returns ErrTopicNameTaken on a name or slug clash.
	Create(ctx context.Context, topic model.Topic, auditFor func(created model.Topic) (model.AuditLog, error)) (model.Topic, error)
	// Rename changes the name only (the slug is the stable API key) and writes
	// the audit row atomically. The row is locked first, so `before` is exact.
	// Returns ErrNotFound, ErrTopicNameTaken or ErrTopicUnchanged.
	Rename(ctx context.Context, id uint, name string, auditFor func(before, after model.Topic) (model.AuditLog, error)) (model.Topic, error)
	// Retire stamps retired_at and writes the audit row atomically.
	// Returns ErrNotFound, or ErrTopicAlreadyRetired if it was already retired.
	Retire(ctx context.Context, id uint, at time.Time, auditFor func(retired model.Topic) (model.AuditLog, error)) (model.Topic, error)
}

// --- Errors ---

// ErrUnknownTopic is returned when an Event is saved with a Topic slug that has
// no row in the topics table.
var ErrUnknownTopic = errors.New("topic is not recognized")

// ErrRetiredTopic is returned when an Event is saved with a retired Topic it
// does not already carry. Retired Topics stay on existing Events only.
var ErrRetiredTopic = errors.New("topic is retired")

// ErrTopicNameTaken is returned when a Topic's name (case-insensitive) or slug
// collides with another Topic's.
var ErrTopicNameTaken = errors.New("topic name is already taken")

// ErrTopicAlreadyRetired is returned when retiring a Topic that is already retired.
var ErrTopicAlreadyRetired = errors.New("topic is already retired")

// ErrTopicUnchanged is returned when renaming a Topic to the name it already has.
var ErrTopicUnchanged = errors.New("topic already has this name")

// --- Types ---

type topicRepository struct {
	db *gorm.DB
}

// --- Constructor ---

func NewTopicRepository(db *gorm.DB) TopicRepository {
	return &topicRepository{db: db}
}

// --- Public methods ---

func (r *topicRepository) List(ctx context.Context) ([]model.Topic, error) {
	var topics []model.Topic
	// Filtering on retired_at keeps this to active Topics only; the table is a
	// small admin-managed list, so no index or pagination is needed.
	if err := r.db.WithContext(ctx).Where("retired_at IS NULL").Order("name ASC").Find(&topics).Error; err != nil {
		return nil, err
	}
	return topics, nil
}

func (r *topicRepository) ListAll(ctx context.Context) ([]model.Topic, error) {
	var topics []model.Topic
	// No WHERE: topics is a small admin-managed list, unlike events.
	if err := r.db.WithContext(ctx).Order("name ASC").Find(&topics).Error; err != nil {
		return nil, err
	}
	return topics, nil
}

func (r *topicRepository) FindByID(ctx context.Context, id uint) (model.Topic, error) {
	var topic model.Topic
	err := r.db.WithContext(ctx).First(&topic, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Topic{}, ErrNotFound
	}
	return topic, err
}

func (r *topicRepository) Create(ctx context.Context, topic model.Topic, auditFor func(created model.Topic) (model.AuditLog, error)) (model.Topic, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&topic).Error; err != nil {
			return translateTopicError(err)
		}
		return createAudit(tx, func() (model.AuditLog, error) { return auditFor(topic) })
	})
	if err != nil {
		return model.Topic{}, err
	}
	return topic, nil
}

func (r *topicRepository) Rename(ctx context.Context, id uint, name string, auditFor func(before, after model.Topic) (model.AuditLog, error)) (model.Topic, error) {
	var after model.Topic
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		before, err := lockTopic(tx, id)
		if err != nil {
			return err
		}
		if before.Name == name {
			return ErrTopicUnchanged
		}
		// Update only the name column so a concurrent retire is never overwritten.
		if err := tx.Model(&model.Topic{}).Where("id = ?", id).Update("name", name).Error; err != nil {
			return translateTopicError(err)
		}
		after = before
		after.Name = name
		return createAudit(tx, func() (model.AuditLog, error) { return auditFor(before, after) })
	})
	if err != nil {
		return model.Topic{}, err
	}
	return r.FindByID(ctx, id)
}

func (r *topicRepository) Retire(ctx context.Context, id uint, at time.Time, auditFor func(retired model.Topic) (model.AuditLog, error)) (model.Topic, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		topic, err := lockTopic(tx, id)
		if err != nil {
			return err
		}
		if topic.RetiredAt != nil {
			return ErrTopicAlreadyRetired
		}
		if err := tx.Model(&model.Topic{}).Where("id = ?", id).Update("retired_at", at).Error; err != nil {
			return err
		}
		topic.RetiredAt = &at
		return createAudit(tx, func() (model.AuditLog, error) { return auditFor(topic) })
	})
	if err != nil {
		return model.Topic{}, err
	}
	return r.FindByID(ctx, id)
}

// --- Private functions ---

// lockTopic loads a Topic with SELECT ... FOR UPDATE, so concurrent renames and
// retires of the same Topic queue up instead of racing on stale data.
func lockTopic(tx *gorm.DB, id uint) (model.Topic, error) {
	var topic model.Topic
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&topic, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Topic{}, ErrNotFound
	}
	return topic, err
}

// createAudit builds the audit row and inserts it inside the caller's transaction.
// A build error is returned, which rolls the whole change back: no audit, no change.
func createAudit(tx *gorm.DB, build func() (model.AuditLog, error)) error {
	entry, err := build()
	if err != nil {
		return err
	}
	return tx.Create(&entry).Error
}

// translateTopicError maps Postgres unique-violation (SQLSTATE 23505) to the
// domain error. errors.As walks the wrap chain looking for a *pgconn.PgError —
// the idiomatic way to inspect a typed error rather than matching strings.
func translateTopicError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrTopicNameTaken
	}
	return err
}
