package repository

//go:generate mockgen -source=topic.go -destination=mocks/mock_topic.go -package=mocks

import (
	"context"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// --- Interface ---

// TopicRepository defines persistence operations for the Topic model.
type TopicRepository interface {
	// List returns every Topic sorted by name ascending.
	List(ctx context.Context) ([]model.Topic, error)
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
	// No WHERE clause is fine here: topics is a small admin-managed list
	// (a handful of rows), unlike events which can grow large.
	if err := r.db.WithContext(ctx).Order("name ASC").Find(&topics).Error; err != nil {
		return nil, err
	}
	return topics, nil
}
