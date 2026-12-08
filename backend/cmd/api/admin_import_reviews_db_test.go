package main

// Ticket #16 "Admin review queue for imports": access rules end to end through
// BuildHandler against the real test database.

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/model"
)

func TestBuildHandler_ImportReviews_AnonymousGets401AndNonAdminGets403(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	moderator := loginAs(t, tx, model.UserRoleModerator, "mod-ir@example.com")
	contributor := loginAs(t, tx, model.UserRoleContributor, "contrib-ir@example.com")

	routes := []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/admin/import-reviews", ""},
		{http.MethodGet, "/api/v1/admin/import-reviews/missing", ""},
		{http.MethodGet, "/api/v1/admin/import-reviews/held", ""},
		{http.MethodGet, "/api/v1/admin/import-runs", ""},
		{http.MethodGet, "/api/v1/admin/import-runs/1", ""},
		{http.MethodGet, "/api/v1/admin/import-reviews/conflicts", ""},
		{http.MethodPost, "/api/v1/admin/import-reviews/1/approve-match", ""},
		{http.MethodPost, "/api/v1/admin/import-reviews/1/decline-match", ""},
		{http.MethodPost, "/api/v1/admin/import-reviews/conflicts/1/resolve", `{"choice":"current"}`},
	}
	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			assert.Equal(t, http.StatusUnauthorized, topicsRequest(t, tx, nil, rt.method, rt.path, rt.body).Code)
			assert.Equal(t, http.StatusForbidden, topicsRequest(t, tx, moderator, rt.method, rt.path, rt.body).Code)
			assert.Equal(t, http.StatusForbidden, topicsRequest(t, tx, contributor, rt.method, rt.path, rt.body).Code)
		})
	}
}

func TestBuildHandler_ImportReviews_AdminReachesTheQueue(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := loginAs(t, tx, model.UserRoleAdmin, "admin-ir@example.com")

	for _, path := range []string{"", "/missing", "/held", "/conflicts"} {
		rec := topicsRequest(t, tx, admin, http.MethodGet, "/api/v1/admin/import-reviews"+path, "")
		require.Equal(t, http.StatusOK, rec.Code, path)
	}
	missing := topicsRequest(t, tx, admin, http.MethodPost, "/api/v1/admin/import-reviews/conflicts/999999/resolve", `{"choice":"current"}`)
	assert.Equal(t, http.StatusNotFound, missing.Code)
}

func TestBuildHandler_ImportRuns_AdminReadsTheListAndANotFoundRun(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := loginAs(t, tx, model.UserRoleAdmin, "admin-runs@example.com")

	assert.Equal(t, http.StatusOK, topicsRequest(t, tx, admin, http.MethodGet, "/api/v1/admin/import-runs", "").Code)
	assert.Equal(t, http.StatusNotFound, topicsRequest(t, tx, admin, http.MethodGet, "/api/v1/admin/import-runs/999999", "").Code)
}
