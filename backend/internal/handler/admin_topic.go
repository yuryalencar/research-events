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

// --- Types ---

// AdminTopicHandler handles admin-scoped Topic management endpoints.
// Must be protected by RequireAuth + RequireRole("admin") in the route registration.
type AdminTopicHandler struct {
	topicRepo repository.TopicRepository
	auditRepo repository.AuditRepository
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

func NewAdminTopicHandler(
	topicRepo repository.TopicRepository,
	auditRepo repository.AuditRepository,
	logger *slog.Logger,
) *AdminTopicHandler {
	return &AdminTopicHandler{topicRepo: topicRepo, auditRepo: auditRepo, logger: logger}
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
	admin, ok := middleware.AuthUserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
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

	created, err := h.topicRepo.Create(r.Context(), model.Topic{Slug: slug, Name: name})
	if errors.Is(err, repository.ErrTopicNameTaken) {
		writeError(w, http.StatusConflict, "TOPIC_NAME_TAKEN", "a topic with this name already exists")
		return
	}
	if err != nil {
		h.logger.Error("failed to create topic", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	h.writeAudit(r, service.BuildTopicCreatedAuditLog(created.ID, admin.ID, created.Name, created.Slug))
	writeSuccess(w, http.StatusCreated, "TOPIC_CREATED", toAdminTopicResponse(created))
}

// Rename handles PATCH /api/v1/admin/topics/{id}. The slug never changes.
func (h *AdminTopicHandler) Rename(w http.ResponseWriter, r *http.Request) {
	admin, ok := middleware.AuthUserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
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

	// Fetch first: the audit diff needs the old name.
	existing, err := h.topicRepo.FindByID(r.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, http.StatusNotFound, "TOPIC_NOT_FOUND", "topic not found")
		return
	}
	if err != nil {
		h.logger.Error("failed to fetch topic for rename", "topic_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}
	if existing.Name == name {
		writeError(w, http.StatusConflict, "TOPIC_UNCHANGED", "topic already has this name")
		return
	}

	renamed, err := h.topicRepo.Rename(r.Context(), id, name)
	if errors.Is(err, repository.ErrTopicNameTaken) {
		writeError(w, http.StatusConflict, "TOPIC_NAME_TAKEN", "a topic with this name already exists")
		return
	}
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, http.StatusNotFound, "TOPIC_NOT_FOUND", "topic not found")
		return
	}
	if err != nil {
		h.logger.Error("failed to rename topic", "topic_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	h.writeAudit(r, service.BuildTopicRenamedAuditLog(id, admin.ID, existing.Name, renamed.Name))
	writeSuccess(w, http.StatusOK, "TOPIC_RENAMED", toAdminTopicResponse(renamed))
}

// Retire handles POST /api/v1/admin/topics/{id}/retire.
// The Topic stays on existing Events but cannot be chosen for new ones.
func (h *AdminTopicHandler) Retire(w http.ResponseWriter, r *http.Request) {
	admin, ok := middleware.AuthUserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	id, ok := parseTopicID(w, r)
	if !ok {
		return
	}

	retired, err := h.topicRepo.Retire(r.Context(), id, time.Now().UTC())
	switch {
	case errors.Is(err, repository.ErrNotFound):
		writeError(w, http.StatusNotFound, "TOPIC_NOT_FOUND", "topic not found")
		return
	case errors.Is(err, repository.ErrTopicRetired):
		writeError(w, http.StatusConflict, "TOPIC_ALREADY_RETIRED", "topic is already retired")
		return
	case err != nil:
		h.logger.Error("failed to retire topic", "topic_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	h.writeAudit(r, service.BuildTopicRetiredAuditLog(id, admin.ID, retired.Name))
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

// writeAudit persists an audit entry. Like the other admin handlers, a failure
// is logged but does not undo the change that already succeeded.
func (h *AdminTopicHandler) writeAudit(r *http.Request, entry model.AuditLog) {
	if err := h.auditRepo.Create(r.Context(), entry); err != nil {
		h.logger.Error("failed to write audit log for topic change", "topic_id", entry.EntityID, "action", entry.Action, "error", err)
	}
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
