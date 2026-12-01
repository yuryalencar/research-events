package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/yuryalencar/research-events/internal/middleware"
	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/repository"
	"github.com/yuryalencar/research-events/internal/service"
)

// topicNameTakenMessage covers both a duplicate name and a slug collision
// (e.g. "C" and "C++" both slug to "c"), so it names both.
const topicNameTakenMessage = "a topic with this name or slug already exists"

// --- Types ---

// AdminTopicHandler handles admin-scoped Topic management endpoints.
// Must be protected by RequireAuth + RequireRole("admin") in the route registration.
type AdminTopicHandler struct {
	topicRepo repository.TopicRepository
	logger    *slog.Logger
}

// adminTopicResponse is the admin JSON shape of a Topic. Unlike the public
// topicResponse it exposes retired_at, so the manage screen can show retired ones.
type adminTopicResponse struct {
	ID        uint       `json:"id"`
	Slug      string     `json:"slug"`
	Name      string     `json:"name"`
	RetiredAt *time.Time `json:"retired_at"`
}

// topicNameInput is the body of both create and rename.
type topicNameInput struct {
	Name string `json:"name"`
}

// --- Constructor ---

// NewAdminTopicHandler creates an AdminTopicHandler with its required dependencies.
// The TopicRepository writes each audit row in the same transaction as the change,
// so the handler needs no AuditRepository of its own.
func NewAdminTopicHandler(topicRepo repository.TopicRepository, logger *slog.Logger) *AdminTopicHandler {
	return &AdminTopicHandler{topicRepo: topicRepo, logger: logger}
}

// --- Public methods ---

// List handles GET /api/v1/admin/topics — every Topic, retired included.
func (h *AdminTopicHandler) List(w http.ResponseWriter, r *http.Request) {
	topics, err := h.topicRepo.ListAll(r.Context())
	if err != nil {
		h.logger.Error("failed to list topics for admin", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	data := make([]adminTopicResponse, 0, len(topics))
	for _, topic := range topics {
		data = append(data, toAdminTopicResponse(topic))
	}
	writeSuccess(w, http.StatusOK, "TOPICS_LISTED", data)
}

// Create handles POST /api/v1/admin/topics. The slug is derived from the name.
func (h *AdminTopicHandler) Create(w http.ResponseWriter, r *http.Request) {
	admin, ok := requireAuthUser(w, r)
	if !ok {
		return
	}

	name, ok := h.parseName(w, r)
	if !ok {
		return
	}
	slug, err := service.TopicSlug(name)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	created, err := h.topicRepo.Create(r.Context(), model.Topic{Slug: slug, Name: name},
		func(created model.Topic) (model.AuditLog, error) {
			return service.BuildTopicCreatedAuditLog(created.ID, admin.ID, created.Name, created.Slug)
		})
	if errors.Is(err, repository.ErrTopicNameTaken) {
		writeError(w, http.StatusConflict, "TOPIC_NAME_TAKEN", topicNameTakenMessage)
		return
	}
	if err != nil {
		h.logger.Error("failed to create topic", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	writeSuccess(w, http.StatusCreated, "TOPIC_CREATED", toAdminTopicResponse(created))
}

// Rename handles PATCH /api/v1/admin/topics/{id}. The slug never changes.
func (h *AdminTopicHandler) Rename(w http.ResponseWriter, r *http.Request) {
	admin, ok := requireAuthUser(w, r)
	if !ok {
		return
	}
	id, ok := parseTopicID(w, r)
	if !ok {
		return
	}
	name, ok := h.parseName(w, r)
	if !ok {
		return
	}

	// The repository locks the row, so the audit diff's "before" name is exact.
	renamed, err := h.topicRepo.Rename(r.Context(), id, name,
		func(before, after model.Topic) (model.AuditLog, error) {
			return service.BuildTopicRenamedAuditLog(id, admin.ID, before.Name, after.Name)
		})
	switch {
	case errors.Is(err, repository.ErrNotFound):
		writeError(w, http.StatusNotFound, "TOPIC_NOT_FOUND", "topic not found")
		return
	case errors.Is(err, repository.ErrTopicNameTaken):
		writeError(w, http.StatusConflict, "TOPIC_NAME_TAKEN", topicNameTakenMessage)
		return
	case errors.Is(err, repository.ErrTopicUnchanged):
		writeError(w, http.StatusConflict, "TOPIC_UNCHANGED", "topic already has this name")
		return
	case err != nil:
		h.logger.Error("failed to rename topic", "topic_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	writeSuccess(w, http.StatusOK, "TOPIC_RENAMED", toAdminTopicResponse(renamed))
}

// Retire handles POST /api/v1/admin/topics/{id}/retire.
// The Topic stays on existing Events but cannot be chosen for new ones.
func (h *AdminTopicHandler) Retire(w http.ResponseWriter, r *http.Request) {
	admin, ok := requireAuthUser(w, r)
	if !ok {
		return
	}
	id, ok := parseTopicID(w, r)
	if !ok {
		return
	}

	retired, err := h.topicRepo.Retire(r.Context(), id, time.Now().UTC(),
		func(retired model.Topic) (model.AuditLog, error) {
			return service.BuildTopicRetiredAuditLog(id, admin.ID, retired.Name)
		})
	switch {
	case errors.Is(err, repository.ErrNotFound):
		writeError(w, http.StatusNotFound, "TOPIC_NOT_FOUND", "topic not found")
		return
	case errors.Is(err, repository.ErrTopicAlreadyRetired):
		writeError(w, http.StatusConflict, "TOPIC_ALREADY_RETIRED", "topic is already retired")
		return
	case err != nil:
		h.logger.Error("failed to retire topic", "topic_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	writeSuccess(w, http.StatusOK, "TOPIC_RETIRED", toAdminTopicResponse(retired))
}

// --- Private functions ---

// parseName decodes and normalizes the {"name": ...} body, writing a 400 itself
// on failure. The bool tells the caller whether to continue.
func (h *AdminTopicHandler) parseName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var input topicNameInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid request body")
		return "", false
	}
	name, err := service.NormalizeTopicName(input.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return "", false
	}
	return name, true
}

// requireAuthUser returns the authenticated user RequireAuth put on the context,
// writing a 401 itself if it is missing (a safety net: the route chain should
// already guarantee it). The bool tells the caller whether to continue.
func requireAuthUser(w http.ResponseWriter, r *http.Request) (middleware.AuthUser, bool) {
	user, ok := middleware.AuthUserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
	}
	return user, ok
}

func parseTopicID(w http.ResponseWriter, r *http.Request) (uint, bool) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", ":id must be a valid integer")
		return 0, false
	}
	return uint(id), true
}

func toAdminTopicResponse(topic model.Topic) adminTopicResponse {
	return adminTopicResponse{ID: topic.ID, Slug: topic.Slug, Name: topic.Name, RetiredAt: topic.RetiredAt}
}
