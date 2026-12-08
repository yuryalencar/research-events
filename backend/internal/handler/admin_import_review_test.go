package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/handler"
	"github.com/yuryalencar/research-events/internal/importer"
	"github.com/yuryalencar/research-events/internal/middleware"
)

type fakeImportReviews struct {
	open     []importer.OpenReview
	openErr  error
	missing  []importer.MissingEvent
	err      error
	approved [2]uint
}

func (f *fakeImportReviews) ListOpen(context.Context) ([]importer.OpenReview, error) {
	return f.open, f.openErr
}

func (f *fakeImportReviews) ListMissing(context.Context) ([]importer.MissingEvent, error) {
	return f.missing, f.err
}

func (f *fakeImportReviews) ApproveMatch(_ context.Context, reviewID, adminID uint) error {
	f.approved = [2]uint{reviewID, adminID}
	return f.err
}

func doImportReview(f *fakeImportReviews, method, path string) *httptest.ResponseRecorder {
	h := handler.NewAdminImportReviewHandler(f, testLogger)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/import-reviews", h.List)
	mux.HandleFunc("GET /api/v1/admin/import-reviews/missing", h.ListMissing)
	mux.HandleFunc("POST /api/v1/admin/import-reviews/{id}/approve-match", h.ApproveMatch)
	req := httptest.NewRequest(method, path, nil)
	req = req.WithContext(middleware.WithAuthUser(req.Context(), middleware.AuthUser{ID: 7, Role: "admin", Name: "Admin"}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestAdminImportReviewHandler_List_IdentifiesBothRecords(t *testing.T) {
	f := &fakeImportReviews{open: []importer.OpenReview{{
		ID: 3, Kind: "duplicate", Reason: "likely duplicate",
		Event:   importer.ReviewedEvent{ID: 10, Name: "ICSE", Status: "pending"},
		Related: importer.ReviewedEvent{ID: 4, Name: "ICSE", Status: "approved"},
	}}}

	rec := doImportReview(f, http.MethodGet, "/api/v1/admin/import-reviews")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"code":"IMPORT_REVIEWS_LISTED","data":[{"id":3,"kind":"duplicate","reason":"likely duplicate",
		"event":{"id":10,"name":"ICSE","year":0,"website_url":"","status":"pending"},
		"related_event":{"id":4,"name":"ICSE","year":0,"website_url":"","status":"approved"},
		"created_at":"0001-01-01T00:00:00Z"}]}`, rec.Body.String())
}

func TestAdminImportReviewHandler_ApproveMatch(t *testing.T) {
	t.Run("approves as the signed-in admin", func(t *testing.T) {
		f := &fakeImportReviews{}
		rec := doImportReview(f, http.MethodPost, "/api/v1/admin/import-reviews/3/approve-match")
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, [2]uint{3, 7}, f.approved)
	})
	t.Run("404 when the review is missing, resolved or not a URL change", func(t *testing.T) {
		f := &fakeImportReviews{err: importer.ErrReviewNotApprovable}
		rec := doImportReview(f, http.MethodPost, "/api/v1/admin/import-reviews/3/approve-match")
		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.Contains(t, rec.Body.String(), "IMPORT_REVIEW_NOT_FOUND")
	})
	t.Run("400 for a non-numeric id", func(t *testing.T) {
		rec := doImportReview(&fakeImportReviews{}, http.MethodPost, "/api/v1/admin/import-reviews/x/approve-match")
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

func TestAdminImportReviewHandler_ListMissing_ReturnsEventsMissingUpstream(t *testing.T) {
	f := &fakeImportReviews{missing: []importer.MissingEvent{{
		Event:  importer.ReviewedEvent{ID: 5, Name: "FSE", Year: 2026, WebsiteURL: "https://fse.example.org", Status: "approved"},
		Source: "se-deadlines",
	}}}

	rec := doImportReview(f, http.MethodGet, "/api/v1/admin/import-reviews/missing")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"code":"IMPORT_MISSING_LISTED","data":[{
		"event":{"id":5,"name":"FSE","year":2026,"website_url":"https://fse.example.org","status":"approved"},
		"source":"se-deadlines","missing_since":"0001-01-01T00:00:00Z"}]}`, rec.Body.String())
}

func TestAdminImportReviewHandler_ListMissing_500WhenTheStoreFails(t *testing.T) {
	rec := doImportReview(&fakeImportReviews{err: assert.AnError}, http.MethodGet, "/api/v1/admin/import-reviews/missing")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}
