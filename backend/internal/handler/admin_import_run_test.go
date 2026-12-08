package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/handler"
	"github.com/yuryalencar/research-events/internal/importer"
)

type fakeImportRuns struct {
	list   []importer.RunSummary
	detail importer.RunDetail
	err    error
}

func (f fakeImportRuns) List(context.Context) ([]importer.RunSummary, error) { return f.list, f.err }
func (f fakeImportRuns) Get(context.Context, uint) (importer.RunDetail, error) {
	return f.detail, f.err
}

func doImportRun(f fakeImportRuns, path string) *httptest.ResponseRecorder {
	h := handler.NewAdminImportRunHandler(f, testLogger)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/import-runs", h.List)
	mux.HandleFunc("GET /api/v1/admin/import-runs/{id}", h.Get)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestAdminImportRunHandler_List(t *testing.T) {
	t.Run("returns the runs", func(t *testing.T) {
		rec := doImportRun(fakeImportRuns{list: []importer.RunSummary{{ID: 5, Source: "se-deadlines", Mode: importer.ModeApply, Status: "succeeded", Created: 2}}}, "/api/v1/admin/import-runs")
		require.Equal(t, http.StatusOK, rec.Code)
		var body struct {
			Code string
			Data []map[string]any
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "IMPORT_RUNS_LISTED", body.Code)
		assert.EqualValues(t, 5, body.Data[0]["id"])
		assert.EqualValues(t, 2, body.Data[0]["created"])
	})
	t.Run("500 when the store fails", func(t *testing.T) {
		assert.Equal(t, http.StatusInternalServerError, doImportRun(fakeImportRuns{err: errors.New("db")}, "/api/v1/admin/import-runs").Code)
	})
}

func TestAdminImportRunHandler_Get(t *testing.T) {
	t.Run("returns the run with its stored report", func(t *testing.T) {
		f := fakeImportRuns{detail: importer.RunDetail{RunSummary: importer.RunSummary{ID: 5}, Report: json.RawMessage(`{"created":2}`)}}
		rec := doImportRun(f, "/api/v1/admin/import-runs/5")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"report":{"created":2}`)
	})
	t.Run("404 for an unknown run", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, doImportRun(fakeImportRuns{err: importer.ErrRunNotFound}, "/api/v1/admin/import-runs/5").Code)
	})
	t.Run("400 for a bad id", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, doImportRun(fakeImportRuns{}, "/api/v1/admin/import-runs/abc").Code)
	})
	t.Run("500 when the store fails", func(t *testing.T) {
		assert.Equal(t, http.StatusInternalServerError, doImportRun(fakeImportRuns{err: errors.New("db")}, "/api/v1/admin/import-runs/5").Code)
	})
}
