package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/yuryalencar/research-events/internal/importer"
)

// --- Types ---

// ImportRunService is what the handler needs to read stored import runs.
type ImportRunService interface {
	List(ctx context.Context) ([]importer.RunSummary, error)
	Get(ctx context.Context, id uint) (importer.RunDetail, error)
}

// AdminImportRunHandler lets admins read the stored report of each import run.
// Read only: no endpoint starts an import. Protect with RequireAuth + RequireRole("admin").
type AdminImportRunHandler struct {
	runs   ImportRunService
	logger *slog.Logger
}

// --- Constructor ---

func NewAdminImportRunHandler(runs ImportRunService, logger *slog.Logger) *AdminImportRunHandler {
	return &AdminImportRunHandler{runs: runs, logger: logger}
}

// --- Public methods ---

// List handles GET /api/v1/admin/import-runs.
func (h *AdminImportRunHandler) List(w http.ResponseWriter, r *http.Request) {
	runs, err := h.runs.List(r.Context())
	if err != nil {
		h.logger.Error("list import runs", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not list import runs")
		return
	}
	writeSuccess(w, http.StatusOK, "IMPORT_RUNS_LISTED", runs)
}

// Get handles GET /api/v1/admin/import-runs/{id}: one run with its full report.
func (h *AdminImportRunHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseImportID(w, r)
	if !ok {
		return
	}
	run, err := h.runs.Get(r.Context(), id)
	switch {
	case errors.Is(err, importer.ErrRunNotFound):
		writeError(w, http.StatusNotFound, "IMPORT_RUN_NOT_FOUND", "no import run with this id")
	case err != nil:
		h.logger.Error("get import run", "error", err, "run_id", id)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not load the import run")
	default:
		writeSuccess(w, http.StatusOK, "IMPORT_RUN_LOADED", run)
	}
}
