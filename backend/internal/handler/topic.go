package handler

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/repository"
)

// --- Types ---

// TopicHandler holds dependencies for Topic-related HTTP handlers.
type TopicHandler struct {
	topicRepo repository.TopicRepository
	logger    *slog.Logger
}

// topicResponse is the public JSON shape of a Topic, shared by the topics
// endpoint and the `topics` array embedded in every Event response.
type topicResponse struct {
	ID   uint   `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	// RetiredAt is only present for retired Topics (omitted otherwise), so the
	// frontend can hide them from pickers while still showing them on Events.
	RetiredAt *time.Time `json:"retired_at,omitempty"`
}

// --- Constructor ---

func NewTopicHandler(topicRepo repository.TopicRepository, logger *slog.Logger) *TopicHandler {
	return &TopicHandler{topicRepo: topicRepo, logger: logger}
}

// --- Public methods ---

// List handles GET /api/v1/topics.
// Public endpoint — the submit form and the filters need the Topic list
// without an account. By default only active Topics are returned;
// ?include_retired=true adds the retired ones (with retired_at), which the
// filters and the review picker need for Topics that existing Events carry.
func (h *TopicHandler) List(w http.ResponseWriter, r *http.Request) {
	var (
		topics []model.Topic
		err    error
	)
	if r.URL.Query().Get("include_retired") == "true" {
		topics, err = h.topicRepo.ListAll(r.Context())
	} else {
		topics, err = h.topicRepo.List(r.Context())
	}
	if err != nil {
		h.logger.Error("failed to list topics", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	writeSuccess(w, http.StatusOK, "TOPICS_LISTED", toTopicResponses(topics))
}

// --- Private functions ---

// toTopicResponses maps domain Topics to their JSON shape. It always returns a
// non-nil slice so an empty list encodes as [] rather than null.
func toTopicResponses(topics []model.Topic) []topicResponse {
	out := make([]topicResponse, 0, len(topics))
	for _, topic := range topics {
		out = append(out, topicResponse{ID: topic.ID, Slug: topic.Slug, Name: topic.Name, RetiredAt: topic.RetiredAt})
	}
	return out
}
