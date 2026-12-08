package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/handler"
	"github.com/yuryalencar/research-events/internal/importer"
	"github.com/yuryalencar/research-events/internal/middleware"
)

type fakeImportReviews struct {
	open      []importer.OpenReview
	openErr   error
	missing   []importer.MissingEvent
	held      []importer.HeldRecord
	conflicts []importer.OpenConflict
	err       error
	approved  [2]uint
	declined  [2]uint
	resolved  struct {
		id     uint
		choice importer.ConflictChoice
		admin  uint
	}
}

func (f *fakeImportReviews) ListHeld(context.Context) ([]importer.HeldRecord, error) {
	return f.held, f.err
}

func (f *fakeImportReviews) ListConflicts(context.Context) ([]importer.OpenConflict, error) {
	return f.conflicts, f.err
}

func (f *fakeImportReviews) DeclineMatch(_ context.Context, reviewID, adminID uint) error {
	f.declined = [2]uint{reviewID, adminID}
	return f.err
}

func (f *fakeImportReviews) ResolveConflict(_ context.Context, id uint, choice importer.ConflictChoice, adminID uint) error {
	f.resolved.id, f.resolved.choice, f.resolved.admin = id, choice, adminID
	return f.err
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
	return doImportReviewBody(f, method, path, "")
}

func doImportReviewBody(f *fakeImportReviews, method, path, body string) *httptest.ResponseRecorder {
	h := handler.NewAdminImportReviewHandler(f, testLogger)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/import-reviews", h.List)
	mux.HandleFunc("GET /api/v1/admin/import-reviews/missing", h.ListMissing)
	mux.HandleFunc("POST /api/v1/admin/import-reviews/{id}/approve-match", h.ApproveMatch)
	mux.HandleFunc("GET /api/v1/admin/import-reviews/held", h.ListHeld)
	mux.HandleFunc("GET /api/v1/admin/import-reviews/conflicts", h.ListConflicts)
	mux.HandleFunc("POST /api/v1/admin/import-reviews/{id}/decline-match", h.DeclineMatch)
	mux.HandleFunc("POST /api/v1/admin/import-reviews/conflicts/{id}/resolve", h.ResolveConflict)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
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
		"source_key":"","source_record_key":"","created_at":"0001-01-01T00:00:00Z"}]}`, rec.Body.String())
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
		"source":"se-deadlines","source_record_key":"","missing_since":"0001-01-01T00:00:00Z"}]}`, rec.Body.String())
}

func TestAdminImportReviewHandler_ListMissing_500WhenTheStoreFails(t *testing.T) {
	rec := doImportReview(&fakeImportReviews{err: assert.AnError}, http.MethodGet, "/api/v1/admin/import-reviews/missing")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestAdminImportReviewHandler_ListHeldAndConflicts(t *testing.T) {
	t.Run("held records come with their reasons", func(t *testing.T) {
		f := &fakeImportReviews{held: []importer.HeldRecord{{ID: 2, Name: "FSE", Year: 2026, SourceKey: "se-deadlines"}}}
		rec := doImportReview(f, http.MethodGet, "/api/v1/admin/import-reviews/held")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"code":"IMPORT_HELD_LISTED"`)
		assert.Contains(t, rec.Body.String(), `"source_key":"se-deadlines"`)
	})
	t.Run("conflicts name the field and both values", func(t *testing.T) {
		f := &fakeImportReviews{conflicts: []importer.OpenConflict{{ID: 4, Field: "note", CurrentValue: "mine", UpstreamValue: "theirs"}}}
		rec := doImportReview(f, http.MethodGet, "/api/v1/admin/import-reviews/conflicts")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"code":"IMPORT_CONFLICTS_LISTED"`)
		assert.Contains(t, rec.Body.String(), `"upstream_value":"theirs"`)
	})
	t.Run("500 when the store fails", func(t *testing.T) {
		for _, path := range []string{"held", "conflicts"} {
			rec := doImportReview(&fakeImportReviews{err: assert.AnError}, http.MethodGet, "/api/v1/admin/import-reviews/"+path)
			assert.Equal(t, http.StatusInternalServerError, rec.Code, path)
		}
	})
}

func TestAdminImportReviewHandler_DeclineMatch(t *testing.T) {
	t.Run("declines as the signed-in admin", func(t *testing.T) {
		f := &fakeImportReviews{}
		rec := doImportReview(f, http.MethodPost, "/api/v1/admin/import-reviews/3/decline-match")
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, [2]uint{3, 7}, f.declined)
	})
	t.Run("404 when the review is gone", func(t *testing.T) {
		rec := doImportReview(&fakeImportReviews{err: importer.ErrReviewNotApprovable}, http.MethodPost, "/api/v1/admin/import-reviews/3/decline-match")
		assert.Equal(t, http.StatusNotFound, rec.Code)
	})
	t.Run("400 for a non-numeric id, 500 for a store failure", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, doImportReview(&fakeImportReviews{}, http.MethodPost, "/api/v1/admin/import-reviews/x/decline-match").Code)
		assert.Equal(t, http.StatusInternalServerError, doImportReview(&fakeImportReviews{err: assert.AnError}, http.MethodPost, "/api/v1/admin/import-reviews/3/decline-match").Code)
	})
}

func TestAdminImportReviewHandler_ResolveConflict(t *testing.T) {
	const path = "/api/v1/admin/import-reviews/conflicts/5/resolve"
	t.Run("resolves with the chosen side as the signed-in admin", func(t *testing.T) {
		f := &fakeImportReviews{}
		rec := doImportReviewBody(f, http.MethodPost, path, `{"choice":"upstream"}`)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), "IMPORT_CONFLICT_RESOLVED")
		assert.Equal(t, uint(5), f.resolved.id)
		assert.Equal(t, importer.ChoiceUpstream, f.resolved.choice)
		assert.Equal(t, uint(7), f.resolved.admin)
	})
	t.Run("404 when the conflict is gone", func(t *testing.T) {
		rec := doImportReviewBody(&fakeImportReviews{err: importer.ErrConflictNotFound}, http.MethodPost, path, `{"choice":"current"}`)
		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.Contains(t, rec.Body.String(), "IMPORT_CONFLICT_NOT_FOUND")
	})
	t.Run("400 for a bad choice, a bad body, a bad id or an unapplicable choice", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, doImportReviewBody(&fakeImportReviews{err: importer.ErrInvalidChoice}, http.MethodPost, path, `{"choice":"both"}`).Code)
		assert.Equal(t, http.StatusBadRequest, doImportReviewBody(&fakeImportReviews{}, http.MethodPost, path, `not json`).Code)
		assert.Equal(t, http.StatusBadRequest, doImportReviewBody(&fakeImportReviews{}, http.MethodPost, "/api/v1/admin/import-reviews/conflicts/x/resolve", `{"choice":"current"}`).Code)
		assert.Equal(t, http.StatusBadRequest, doImportReviewBody(&fakeImportReviews{err: importer.ErrChoiceNotApplicable}, http.MethodPost, path, `{"choice":"upstream"}`).Code)
	})
	t.Run("500 for a store failure", func(t *testing.T) {
		assert.Equal(t, http.StatusInternalServerError, doImportReviewBody(&fakeImportReviews{err: assert.AnError}, http.MethodPost, path, `{"choice":"current"}`).Code)
	})
}
