package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/yuryalencar/research-events/internal/importer"
	"github.com/yuryalencar/research-events/internal/middleware"
)

// --- Types ---

// ImportReviewService is what the handler needs from the importer. It is declared
// here, in the consumer package, so tests can swap in a fake.
type ImportReviewService interface {
	ListOpen(ctx context.Context) ([]importer.OpenReview, error)
	ApproveMatch(ctx context.Context, reviewID, adminID uint) error
}

// AdminImportReviewHandler serves the admin queue of imported Events that wait
// because they may duplicate another Event. Protect it with RequireAuth +
// RequireRole("admin", "moderator").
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
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"reviews": reviews})
}

// ApproveMatch handles POST /api/v1/admin/import-reviews/{id}/approve-match:
// the admin confirms that the pending Event is the old Event under a new URL.
func (h *AdminImportReviewHandler) ApproveMatch(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", ":id must be a valid integer")
		return
	}
	user, ok := middleware.AuthUserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	err = h.reviews.ApproveMatch(r.Context(), uint(id), user.ID)
	switch {
	case errors.Is(err, importer.ErrReviewNotApprovable):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no open URL-change review with this id")
	case err != nil:
		h.logger.Error("approve import match", "error", err, "review_id", id)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not approve the match")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
