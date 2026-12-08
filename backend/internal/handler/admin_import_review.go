package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/yuryalencar/research-events/internal/importer"
)

// --- Types ---

// ImportReviewService is what the handler needs from the importer. It is declared
// here, in the consumer package, so tests can swap in a fake.
type ImportReviewService interface {
	ListOpen(ctx context.Context) ([]importer.OpenReview, error)
	ListMissing(ctx context.Context) ([]importer.MissingEvent, error)
	ApproveMatch(ctx context.Context, reviewID, adminID uint) error
	DeclineMatch(ctx context.Context, reviewID, adminID uint) error
	ListHeld(ctx context.Context) ([]importer.HeldRecord, error)
	ListConflicts(ctx context.Context) ([]importer.OpenConflict, error)
	ResolveConflict(ctx context.Context, id uint, choice importer.ConflictChoice, adminID uint) error
}

// AdminImportReviewHandler serves the admin queue of imported Events that wait
// because they may duplicate another Event, plus held records and conflicts.
// Protect it with RequireAuth + RequireRole("admin"): moderators get 403.
type AdminImportReviewHandler struct {
	reviews ImportReviewService
	logger  *slog.Logger
}

// --- Constructor ---

func NewAdminImportReviewHandler(reviews ImportReviewService, logger *slog.Logger) *AdminImportReviewHandler {
	return &AdminImportReviewHandler{reviews: reviews, logger: logger}
}

// --- Public methods ---

// List handles GET /api/v1/admin/import-reviews.
func (h *AdminImportReviewHandler) List(w http.ResponseWriter, r *http.Request) {
	reviews, err := h.reviews.ListOpen(r.Context())
	if err != nil {
		h.logger.Error("list import reviews", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not list import reviews")
		return
	}
	writeSuccess(w, http.StatusOK, "IMPORT_REVIEWS_LISTED", reviews)
}

// ListMissing handles GET /api/v1/admin/import-reviews/missing: imported Events whose
// upstream row disappeared. They stay visible; this is the admin's flag to look at them.
func (h *AdminImportReviewHandler) ListMissing(w http.ResponseWriter, r *http.Request) {
	missing, err := h.reviews.ListMissing(r.Context())
	if err != nil {
		h.logger.Error("list missing imported events", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not list events missing upstream")
		return
	}
	writeSuccess(w, http.StatusOK, "IMPORT_MISSING_LISTED", missing)
}

// ApproveMatch handles POST /api/v1/admin/import-reviews/{id}/approve-match:
// the admin confirms that the pending Event is the old Event under a new URL.
func (h *AdminImportReviewHandler) ApproveMatch(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", ":id must be a valid integer")
		return
	}
	user, ok := requireAuthUser(w, r)
	if !ok {
		return
	}
	err = h.reviews.ApproveMatch(r.Context(), uint(id), user.ID)
	switch {
	case errors.Is(err, importer.ErrReviewNotApprovable):
		writeError(w, http.StatusNotFound, "IMPORT_REVIEW_NOT_FOUND", "no open URL-change review with this id")
	case err != nil:
		h.logger.Error("approve import match", "error", err, "review_id", id)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not approve the match")
	default:
		writeSuccess(w, http.StatusOK, "IMPORT_MATCH_APPROVED", nil)
	}
}

// DeclineMatch handles POST /api/v1/admin/import-reviews/{id}/decline-match:
// the admin says the pending Event is a different conference, so it is published.
func (h *AdminImportReviewHandler) DeclineMatch(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", ":id must be a valid integer")
		return
	}
	user, ok := requireAuthUser(w, r)
	if !ok {
		return
	}
	err = h.reviews.DeclineMatch(r.Context(), uint(id), user.ID)
	switch {
	case errors.Is(err, importer.ErrReviewNotApprovable):
		writeError(w, http.StatusNotFound, "IMPORT_REVIEW_NOT_FOUND", "no open URL-change review with this id")
	case err != nil:
		h.logger.Error("decline import match", "error", err, "review_id", id)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not decline the match")
	default:
		writeSuccess(w, http.StatusOK, "IMPORT_MATCH_DECLINED", nil)
	}
}

// ListHeld handles GET /api/v1/admin/import-reviews/held: upstream rows that could
// not be published cleanly, with the reason each was held.
func (h *AdminImportReviewHandler) ListHeld(w http.ResponseWriter, r *http.Request) {
	held, err := h.reviews.ListHeld(r.Context())
	if err != nil {
		h.logger.Error("list held import records", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not list held records")
		return
	}
	writeSuccess(w, http.StatusOK, "IMPORT_HELD_LISTED", held)
}

// ListConflicts handles GET /api/v1/admin/import-reviews/conflicts.
func (h *AdminImportReviewHandler) ListConflicts(w http.ResponseWriter, r *http.Request) {
	conflicts, err := h.reviews.ListConflicts(r.Context())
	if err != nil {
		h.logger.Error("list import conflicts", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not list import conflicts")
		return
	}
	writeSuccess(w, http.StatusOK, "IMPORT_CONFLICTS_LISTED", conflicts)
}

// resolveConflictRequest is the body of POST .../conflicts/{id}/resolve.
type resolveConflictRequest struct {
	Choice importer.ConflictChoice `json:"choice"`
}

// ResolveConflict handles POST /api/v1/admin/import-reviews/conflicts/{id}/resolve
// with {"choice": "current" | "upstream"}.
func (h *AdminImportReviewHandler) ResolveConflict(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", ":id must be a valid integer")
		return
	}
	var body resolveConflictRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "request body must be valid JSON")
		return
	}
	user, ok := requireAuthUser(w, r)
	if !ok {
		return
	}
	err = h.reviews.ResolveConflict(r.Context(), uint(id), body.Choice, user.ID)
	switch {
	case errors.Is(err, importer.ErrConflictNotFound):
		writeError(w, http.StatusNotFound, "IMPORT_CONFLICT_NOT_FOUND", "no open import conflict with this id")
	case errors.Is(err, importer.ErrInvalidChoice), errors.Is(err, importer.ErrChoiceNotApplicable):
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case err != nil:
		h.logger.Error("resolve import conflict", "error", err, "conflict_id", id)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not resolve the conflict")
	default:
		writeSuccess(w, http.StatusOK, "IMPORT_CONFLICT_RESOLVED", nil)
	}
}
