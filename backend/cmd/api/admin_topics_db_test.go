package main

// Ticket #3 "Admin manages Topics" — acceptance criteria end to end through
// BuildHandler against the real test database.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace/noop"
	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/health"
	"github.com/yuryalencar/research-events/internal/model"
)

// loginAs inserts a user with the role and returns a valid access_token cookie.
func loginAs(t *testing.T, tx *gorm.DB, role model.UserRole, email string) *http.Cookie {
	t.Helper()
	jti := "jti-" + email
	hash := "x"
	user := model.User{Name: "T " + string(role), Email: email, PasswordHash: &hash, Role: role, AccessTokenJTI: &jti}
	require.NoError(t, tx.Create(&user).Error)
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"jti": jti, "sub": strconv.FormatUint(uint64(user.ID), 10), "role": string(role),
		"exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte(testConfig().JWTSecret))
	require.NoError(t, err)
	return &http.Cookie{Name: "access_token", Value: token}
}

func topicsRequest(t *testing.T, tx *gorm.DB, cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := BuildHandler(testConfig(), tx, health.NewRegistry(), discardLogger, noop.NewTracerProvider())
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestBuildHandler_AdminTopics_AnonymousGets401AndNonAdminGets403(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	moderator := loginAs(t, tx, model.UserRoleModerator, "mod@example.com")

	routes := []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/admin/topics", ""},
		{http.MethodPost, "/api/v1/admin/topics", `{"name":"Security"}`},
		{http.MethodPatch, "/api/v1/admin/topics/1", `{"name":"Security"}`},
		{http.MethodPost, "/api/v1/admin/topics/1/retire", ""},
	}
	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			anon := topicsRequest(t, tx, nil, rt.method, rt.path, rt.body)
			assert.Equal(t, http.StatusUnauthorized, anon.Code)

			mod := topicsRequest(t, tx, moderator, rt.method, rt.path, rt.body)
			assert.Equal(t, http.StatusForbidden, mod.Code)
		})
	}
}

func TestBuildHandler_AdminTopics_LifecycleWritesAnAuditEntryPerChange(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	admin := loginAs(t, tx, model.UserRoleAdmin, "admin@example.com")

	create := topicsRequest(t, tx, admin, http.MethodPost, "/api/v1/admin/topics", `{"name":"Security"}`)
	require.Equal(t, http.StatusCreated, create.Code, create.Body.String())
	var created struct {
		Data struct {
			ID   uint   `json:"id"`
			Slug string `json:"slug"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(create.Body.Bytes(), &created))
	id := strconv.FormatUint(uint64(created.Data.ID), 10)

	rename := topicsRequest(t, tx, admin, http.MethodPatch, "/api/v1/admin/topics/"+id, `{"name":"Cyber Security"}`)
	require.Equal(t, http.StatusOK, rename.Code, rename.Body.String())
	assert.Contains(t, rename.Body.String(), `"slug":"security"`)

	retire := topicsRequest(t, tx, admin, http.MethodPost, "/api/v1/admin/topics/"+id+"/retire", "")
	require.Equal(t, http.StatusOK, retire.Code, retire.Body.String())

	var actions []string
	require.NoError(t, tx.Model(&model.AuditLog{}).
		Where("entity_type = ? AND entity_id = ?", model.AuditEntityTopic, created.Data.ID).
		Order("id ASC").Pluck("action", &actions).Error)
	assert.Equal(t, []string{"created", "updated", "retired"}, actions)

	// Retired: hidden from the public list and refused for new Events,
	// but still visible to admins.
	public := topicsRequest(t, tx, nil, http.MethodGet, "/api/v1/topics", "")
	assert.NotContains(t, public.Body.String(), `"security"`)
	adminList := topicsRequest(t, tx, admin, http.MethodGet, "/api/v1/admin/topics", "")
	assert.Contains(t, adminList.Body.String(), `"slug":"security"`)
	submit := postSubmit(t, tx, submitBody("TOPICS-LIFECYCLE", []string{"security"}))
	assert.Equal(t, http.StatusBadRequest, submit.Code)
}

func TestBuildHandler_AdminTopics_DuplicateNameIsRejectedCaseInsensitively(t *testing.T) {
	// Kept in its own test: a unique violation aborts the test's wrapping
	// transaction, so nothing else can run after it on the same tx.
	tx, rollback := beginTx(t)
	defer rollback()
	admin := loginAs(t, tx, model.UserRoleAdmin, "admin@example.com")

	first := topicsRequest(t, tx, admin, http.MethodPost, "/api/v1/admin/topics", `{"name":"Security"}`)
	require.Equal(t, http.StatusCreated, first.Code, first.Body.String())

	dup := topicsRequest(t, tx, admin, http.MethodPost, "/api/v1/admin/topics", `{"name":"security"}`)

	assert.Equal(t, http.StatusConflict, dup.Code, dup.Body.String())
}
