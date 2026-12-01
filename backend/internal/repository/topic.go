package repository

//go:generate mockgen -source=topic.go -destination=mocks/mock_topic.go -package=mocks

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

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
	// Create inserts a Topic. Returns ErrTopicNameTaken on a name or slug clash.
	Create(ctx context.Context, topic model.Topic) (model.Topic, error)
	// Rename changes the name only — the slug is the stable API key.
	// Returns ErrNotFound or ErrTopicNameTaken.
	Rename(ctx context.Context, id uint, name string) (model.Topic, error)
	// Retire stamps retired_at. Returns ErrNotFound, or ErrTopicRetired if it
	// was already retired.
	Retire(ctx context.Context, id uint, at time.Time) (model.Topic, error)
}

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
	// No big WHERE needed: topics is a small admin-managed list (a handful of
	// rows), unlike events which can grow large.
	if err := r.db.WithContext(ctx).Where("retired_at IS NULL").Order("name ASC").Find(&topics).Error; err != nil {
		return nil, err
	}
	return topics, nil
}

func (r *topicRepository) ListAll(ctx context.Context) ([]model.Topic, error) {
	var topics []model.Topic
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

func (r *topicRepository) Create(ctx context.Context, topic model.Topic) (model.Topic, error) {
	if err := r.db.WithContext(ctx).Create(&topic).Error; err != nil {
		return model.Topic{}, translateTopicError(err)
	}
	return topic, nil
}

func (r *topicRepository) Rename(ctx context.Context, id uint, name string) (model.Topic, error) {
	// Update only the name column: a full-row Save could overwrite a retired_at
	// written concurrently by Retire and silently un-retire the Topic.
	result := r.db.WithContext(ctx).Model(&model.Topic{}).Where("id = ?", id).Update("name", name)
	if result.Error != nil {
		return model.Topic{}, translateTopicError(result.Error)
	}
	if result.RowsAffected == 0 {
		return model.Topic{}, ErrNotFound
	}
	return r.FindByID(ctx, id)
}

func (r *topicRepository) Retire(ctx context.Context, id uint, at time.Time) (model.Topic, error) {
	// The retired_at IS NULL guard makes retiring atomic: of two concurrent
	// retires only one updates a row, and the first timestamp is never overwritten.
	result := r.db.WithContext(ctx).Model(&model.Topic{}).
		Where("id = ? AND retired_at IS NULL", id).Update("retired_at", at)
	if result.Error != nil {
		return model.Topic{}, result.Error
	}
	if result.RowsAffected == 0 {
		// Either the Topic does not exist or it was already retired.
		if _, err := r.FindByID(ctx, id); err != nil {
			return model.Topic{}, err
		}
		return model.Topic{}, ErrTopicRetired
	}
	return r.FindByID(ctx, id)
}

// --- Private functions ---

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
