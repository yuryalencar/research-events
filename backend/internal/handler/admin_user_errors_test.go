package handler_test

// The failure paths of the admin user endpoints: a database that errors, a body that is
// not JSON, a request that reached the handler without an authenticated user.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/handler"
	"github.com/yuryalencar/research-events/internal/middleware"
	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/repository"
	"github.com/yuryalencar/research-events/internal/repository/mocks"
)

var errBoom = errors.New("database is down")

type adminUserRig struct {
	handler *handler.AdminUserHandler
	users   *mocks.MockUserRepository
	audits  *mocks.MockAuditRepository
	mux     *http.ServeMux
}

func newAdminUserRig(t *testing.T) adminUserRig {
	t.Helper()
	ctrl := gomock.NewController(t)
	users := mocks.NewMockUserRepository(ctrl)
	audits := mocks.NewMockAuditRepository(ctrl)
	h := handler.NewAdminUserHandler(users, audits, testLogger)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/users", h.List)
	mux.HandleFunc("POST /api/v1/admin/users", h.Register)
	mux.HandleFunc("PATCH /api/v1/admin/users/{id}/role", h.ChangeRole)
	mux.HandleFunc("PATCH /api/v1/admin/users/{id}/password", h.ResetPassword)
	mux.HandleFunc("PATCH /api/v1/admin/users/{id}/unlock", h.Unlock)
	return adminUserRig{handler: h, users: users, audits: audits, mux: mux}
}

// do sends a request as admin #1, or with no authenticated user at all when anonymous is true.
func (r adminUserRig) do(method, path, body string, anonymous bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if !anonymous {
		req = req.WithContext(middleware.WithAuthUser(req.Context(), middleware.AuthUser{ID: 1, Role: "admin", Name: "Admin"}))
	}
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	return rec
}

func targetUser(role model.UserRole) model.User {
	return model.User{Model: gorm.Model{ID: 2}, Name: "T", Email: "t@example.org", Role: role}
}

const strongPassword = `"NewPass@123"`

func TestAdminUserHandler_List_500WhenTheRepositoryFails(t *testing.T) {
	rig := newAdminUserRig(t)
	rig.users.EXPECT().List(gomock.Any(), gomock.Any()).Return(nil, int64(0), errBoom)
	assert.Equal(t, http.StatusInternalServerError, rig.do(http.MethodGet, "/api/v1/admin/users", "", false).Code)
}

func TestAdminUserHandler_Register_Failures(t *testing.T) {
	body := `{"name":"Ada","email":"ada@example.org","password":"NewPass@123","role":"moderator"}`

	t.Run("400 when the body is not JSON", func(t *testing.T) {
		rig := newAdminUserRig(t)
		assert.Equal(t, http.StatusBadRequest, rig.do(http.MethodPost, "/api/v1/admin/users", "{", false).Code)
	})
	t.Run("500 when checking the email fails", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().ExistsByEmail(gomock.Any(), "ada@example.org").Return(false, errBoom)
		assert.Equal(t, http.StatusInternalServerError, rig.do(http.MethodPost, "/api/v1/admin/users", body, false).Code)
	})
	t.Run("500 when the password cannot be hashed", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().ExistsByEmail(gomock.Any(), gomock.Any()).Return(false, nil)
		// bcrypt refuses passwords longer than 72 bytes.
		long := `{"name":"Ada","email":"ada@example.org","password":"Aa@` + strings.Repeat("x", 80) + `","role":"moderator"}`
		assert.Equal(t, http.StatusInternalServerError, rig.do(http.MethodPost, "/api/v1/admin/users", long, false).Code)
	})
	t.Run("500 when the user cannot be saved", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().ExistsByEmail(gomock.Any(), gomock.Any()).Return(false, nil)
		rig.users.EXPECT().Create(gomock.Any(), gomock.Any()).Return(model.User{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, rig.do(http.MethodPost, "/api/v1/admin/users", body, false).Code)
	})
	t.Run("still 201 when only the audit entry cannot be written", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().ExistsByEmail(gomock.Any(), gomock.Any()).Return(false, nil)
		rig.users.EXPECT().Create(gomock.Any(), gomock.Any()).Return(targetUser(model.UserRoleModerator), nil)
		rig.audits.EXPECT().Create(gomock.Any(), gomock.Any()).Return(errBoom)
		assert.Equal(t, http.StatusCreated, rig.do(http.MethodPost, "/api/v1/admin/users", body, false).Code)
	})
}

func TestAdminUserHandler_ChangeRole_Failures(t *testing.T) {
	path := "/api/v1/admin/users/2/role"
	body := `{"role":"admin"}`

	t.Run("401 without an authenticated user", func(t *testing.T) {
		rig := newAdminUserRig(t)
		assert.Equal(t, http.StatusUnauthorized, rig.do(http.MethodPatch, path, body, true).Code)
	})
	t.Run("400 when the body is not JSON", func(t *testing.T) {
		rig := newAdminUserRig(t)
		assert.Equal(t, http.StatusBadRequest, rig.do(http.MethodPatch, path, "{", false).Code)
	})
	t.Run("500 when the user cannot be loaded", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().FindByID(gomock.Any(), uint(2)).Return(model.User{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, rig.do(http.MethodPatch, path, body, false).Code)
	})
	t.Run("500 when the role cannot be saved", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().FindByID(gomock.Any(), uint(2)).Return(targetUser(model.UserRoleModerator), nil)
		rig.users.EXPECT().UpdateRole(gomock.Any(), uint(2), model.UserRoleAdmin).Return(errBoom)
		assert.Equal(t, http.StatusInternalServerError, rig.do(http.MethodPatch, path, body, false).Code)
	})
	t.Run("still 200 when clearing tokens and the audit entry both fail", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().FindByID(gomock.Any(), uint(2)).Return(targetUser(model.UserRoleModerator), nil)
		rig.users.EXPECT().UpdateRole(gomock.Any(), uint(2), model.UserRoleAdmin).Return(nil)
		rig.users.EXPECT().ClearTokens(gomock.Any(), uint(2)).Return(errBoom)
		rig.audits.EXPECT().Create(gomock.Any(), gomock.Any()).Return(errBoom)
		assert.Equal(t, http.StatusOK, rig.do(http.MethodPatch, path, body, false).Code)
	})
}

func TestAdminUserHandler_ResetPassword_Failures(t *testing.T) {
	path := "/api/v1/admin/users/2/password"
	body := `{"new_password":` + strongPassword + `,"new_password_confirmation":` + strongPassword + `}`

	t.Run("401 without an authenticated user", func(t *testing.T) {
		rig := newAdminUserRig(t)
		assert.Equal(t, http.StatusUnauthorized, rig.do(http.MethodPatch, path, body, true).Code)
	})
	t.Run("500 when the user cannot be loaded", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().FindByID(gomock.Any(), uint(2)).Return(model.User{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, rig.do(http.MethodPatch, path, body, false).Code)
	})
	t.Run("500 when the password cannot be hashed", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().FindByID(gomock.Any(), uint(2)).Return(targetUser(model.UserRoleModerator), nil)
		long := `"Aa@` + strings.Repeat("x", 80) + `"`
		tooLong := `{"new_password":` + long + `,"new_password_confirmation":` + long + `}`
		assert.Equal(t, http.StatusInternalServerError, rig.do(http.MethodPatch, path, tooLong, false).Code)
	})
	t.Run("still 200 when clearing tokens and the audit entry both fail", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().FindByID(gomock.Any(), uint(2)).Return(targetUser(model.UserRoleModerator), nil)
		rig.users.EXPECT().UpdatePassword(gomock.Any(), uint(2), gomock.Any()).Return(nil)
		rig.users.EXPECT().ClearTokens(gomock.Any(), uint(2)).Return(errBoom)
		rig.audits.EXPECT().Create(gomock.Any(), gomock.Any()).Return(errBoom)
		assert.Equal(t, http.StatusOK, rig.do(http.MethodPatch, path, body, false).Code)
	})
}

func TestAdminUserHandler_Unlock_Failures(t *testing.T) {
	path := "/api/v1/admin/users/2/unlock"
	locked := targetUser(model.UserRoleModerator)
	now := time.Now()
	locked.LockedAt = &now

	t.Run("401 without an authenticated user", func(t *testing.T) {
		rig := newAdminUserRig(t)
		assert.Equal(t, http.StatusUnauthorized, rig.do(http.MethodPatch, path, "", true).Code)
	})
	t.Run("500 when the user cannot be loaded", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().FindByID(gomock.Any(), uint(2)).Return(model.User{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, rig.do(http.MethodPatch, path, "", false).Code)
	})
	t.Run("404 when the user does not exist", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().FindByID(gomock.Any(), uint(2)).Return(model.User{}, repository.ErrNotFound)
		assert.Equal(t, http.StatusNotFound, rig.do(http.MethodPatch, path, "", false).Code)
	})
	t.Run("500 when the account cannot be unlocked", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().FindByID(gomock.Any(), uint(2)).Return(locked, nil)
		rig.users.EXPECT().Unlock(gomock.Any(), uint(2)).Return(errBoom)
		assert.Equal(t, http.StatusInternalServerError, rig.do(http.MethodPatch, path, "", false).Code)
	})
	t.Run("still 200 when only the audit entry cannot be written", func(t *testing.T) {
		rig := newAdminUserRig(t)
		rig.users.EXPECT().FindByID(gomock.Any(), uint(2)).Return(locked, nil)
		rig.users.EXPECT().Unlock(gomock.Any(), uint(2)).Return(nil)
		rig.audits.EXPECT().Create(gomock.Any(), gomock.Any()).Return(errBoom)
		assert.Equal(t, http.StatusOK, rig.do(http.MethodPatch, path, "", false).Code)
	})
}
