package handler_test

// Failure paths of the remaining handlers: a repository that errors, a body with an
// unparsable date, and requests that reached a handler without an authenticated user.
// The success paths live next to each handler's own test file.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/handler"
	"github.com/yuryalencar/research-events/internal/health"
	"github.com/yuryalencar/research-events/internal/importer"
	"github.com/yuryalencar/research-events/internal/middleware"
	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/repository"
	"github.com/yuryalencar/research-events/internal/repository/mocks"
	"github.com/yuryalencar/research-events/internal/service"
)

// --- Admin event review ---

func TestAdminEventHandler_Review_Failures(t *testing.T) {
	newRig := func(t *testing.T) (*mocks.MockEventRepository, http.Handler) {
		ctrl := gomock.NewController(t)
		repo := mocks.NewMockEventRepository(ctrl)
		return repo, reviewMux(handler.NewAdminEventHandler(repo, testLogger))
	}
	serve := func(mux http.Handler, req *http.Request) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	t.Run("401 without an authenticated user", func(t *testing.T) {
		_, mux := newRig(t)
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/events/7/review", strings.NewReader(`{"action":"approve"}`))
		assert.Equal(t, http.StatusUnauthorized, serve(mux, req))
	})
	t.Run("400 for an unparsable start date in the edits", func(t *testing.T) {
		_, mux := newRig(t)
		body := map[string]any{"action": "approve", "event": map[string]any{"start_date": "tomorrow"}}
		assert.Equal(t, http.StatusBadRequest, serve(mux, reviewReq(t, 7, "admin", 1, body)))
	})
	t.Run("400 for an unparsable end date in the edits", func(t *testing.T) {
		_, mux := newRig(t)
		body := map[string]any{"action": "approve", "event": map[string]any{"end_date": "tomorrow"}}
		assert.Equal(t, http.StatusBadRequest, serve(mux, reviewReq(t, 7, "admin", 1, body)))
	})
	t.Run("500 when the event cannot be loaded", func(t *testing.T) {
		repo, mux := newRig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(7)).Return(model.Event{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, serve(mux, reviewReq(t, 7, "admin", 1, map[string]any{"action": "approve"})))
	})
	t.Run("500 when the slug lookup fails", func(t *testing.T) {
		repo, mux := newRig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(7)).Return(existingEvent(), nil)
		repo.EXPECT().FindActiveBySlug(gomock.Any(), "NEWSLUG").Return(model.Event{}, errBoom)
		body := map[string]any{"action": "approve", "event": map[string]any{"slug": "NEWSLUG"}}
		assert.Equal(t, http.StatusInternalServerError, serve(mux, reviewReq(t, 7, "admin", 1, body)))
	})
	t.Run("500 when the review cannot be saved", func(t *testing.T) {
		repo, mux := newRig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(7)).Return(existingEvent(), nil)
		repo.EXPECT().Review(gomock.Any(), gomock.Any(), gomock.Any()).Return(model.Event{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, serve(mux, reviewReq(t, 7, "admin", 1, map[string]any{"action": "approve"})))
	})
}

// --- Public event submission and deadlines ---

func TestEventHandler_Submit_Failures(t *testing.T) {
	run := func(t *testing.T, body map[string]any, arrange func(*mocks.MockEventRepository)) int {
		ctrl := gomock.NewController(t)
		repo := mocks.NewMockEventRepository(ctrl)
		if arrange != nil {
			arrange(repo)
		}
		rec := httptest.NewRecorder()
		handler.NewEventHandler(repo, testLogger).Submit(rec, submitReq(t, body))
		return rec.Code
	}
	with := func(key string, value any) map[string]any {
		body := validSubmitBody()
		body[key] = value
		return body
	}

	t.Run("400 for an unparsable start date", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, run(t, with("start_date", "soon"), nil))
	})
	t.Run("400 for an unparsable end date", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, run(t, with("end_date", "later"), nil))
	})
	t.Run("400 for a deadline with an unparsable date", func(t *testing.T) {
		deadlines := []map[string]any{{"type": "paper", "description": "Main", "date": "someday"}}
		assert.Equal(t, http.StatusBadRequest, run(t, with("deadlines", deadlines), nil))
	})
	t.Run("500 when the slug lookup fails", func(t *testing.T) {
		code := run(t, validSubmitBody(), func(r *mocks.MockEventRepository) {
			r.EXPECT().FindActiveBySlug(gomock.Any(), gomock.Any()).Return(model.Event{}, errBoom)
		})
		assert.Equal(t, http.StatusInternalServerError, code)
	})
	t.Run("500 when the event cannot be saved", func(t *testing.T) {
		code := run(t, validSubmitBody(), func(r *mocks.MockEventRepository) {
			r.EXPECT().FindActiveBySlug(gomock.Any(), gomock.Any()).Return(model.Event{}, repository.ErrNotFound)
			r.EXPECT().Submit(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(model.Event{}, errBoom)
		})
		assert.Equal(t, http.StatusInternalServerError, code)
	})
}

func TestEventHandler_DeadlineEndpoints_Failures(t *testing.T) {
	rig := func(t *testing.T) (*mocks.MockEventRepository, *handler.EventHandler) {
		ctrl := gomock.NewController(t)
		repo := mocks.NewMockEventRepository(ctrl)
		return repo, handler.NewEventHandler(repo, testLogger)
	}
	status := func(call func(http.ResponseWriter, *http.Request), req *http.Request) int {
		rec := httptest.NewRecorder()
		call(rec, req)
		return rec.Code
	}

	t.Run("add: 500 when the event lookup fails", func(t *testing.T) {
		repo, h := rig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(1)).Return(model.Event{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, status(h.AddDeadlines, addDeadlinesReq(t, "1", validAddDeadlinesBody())))
	})
	t.Run("add: 500 when the deadlines cannot be saved", func(t *testing.T) {
		repo, h := rig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(1)).Return(approvedEvent(1), nil)
		repo.EXPECT().AddDeadlines(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(model.Event{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, status(h.AddDeadlines, addDeadlinesReq(t, "1", validAddDeadlinesBody())))
	})
	t.Run("cancel: 500 when the deadline lookup fails", func(t *testing.T) {
		repo, h := rig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(1)).Return(approvedEvent(1), nil)
		repo.EXPECT().FindDeadlineByID(gomock.Any(), uint(1), uint(2)).Return(model.Deadline{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, status(h.CancelDeadline, cancelDeadlineReq(t, "1", "2", validCancelDeadlineBody())))
	})
	t.Run("cancel: 500 when the cancellation cannot be saved", func(t *testing.T) {
		repo, h := rig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(1)).Return(approvedEvent(1), nil)
		repo.EXPECT().FindDeadlineByID(gomock.Any(), uint(1), uint(2)).Return(activeDeadline(2, 1), nil)
		repo.EXPECT().CancelDeadline(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(model.Event{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, status(h.CancelDeadline, cancelDeadlineReq(t, "1", "2", validCancelDeadlineBody())))
	})
	t.Run("supersede: 500 when the deadline lookup fails", func(t *testing.T) {
		repo, h := rig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(1)).Return(approvedEvent(1), nil)
		repo.EXPECT().FindDeadlineByID(gomock.Any(), uint(1), uint(2)).Return(model.Deadline{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, status(h.Supersede, supersedeDeadlineReq(t, "1", "2", validSupersedeDeadlineBody())))
	})
	t.Run("supersede: 500 when the new deadline cannot be saved", func(t *testing.T) {
		repo, h := rig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(1)).Return(approvedEvent(1), nil)
		repo.EXPECT().FindDeadlineByID(gomock.Any(), uint(1), uint(2)).Return(activeDeadline(2, 1), nil)
		repo.EXPECT().SupersedeDeadline(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(model.Event{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, status(h.Supersede, supersedeDeadlineReq(t, "1", "2", validSupersedeDeadlineBody())))
	})
}

// --- Topics ---

func TestAdminTopicHandler_Failures(t *testing.T) {
	t.Run("list: 500 when the repository fails", func(t *testing.T) {
		f := newTopicHandlerFixture(t)
		f.topics.EXPECT().ListAll(gomock.Any()).Return(nil, errBoom)
		assert.Equal(t, http.StatusInternalServerError, f.do(http.MethodGet, "/api/v1/admin/topics", "").Code)
	})
	t.Run("create: 500 when the repository fails", func(t *testing.T) {
		f := newTopicHandlerFixture(t)
		f.topics.EXPECT().Create(gomock.Any(), gomock.Any(), gomock.Any()).Return(model.Topic{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, f.do(http.MethodPost, "/api/v1/admin/topics", `{"name":"Security"}`).Code)
	})
	t.Run("rename: 500 when the repository fails", func(t *testing.T) {
		f := newTopicHandlerFixture(t)
		f.topics.EXPECT().Rename(gomock.Any(), uint(3), "Security", gomock.Any()).Return(model.Topic{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, f.do(http.MethodPatch, "/api/v1/admin/topics/3", `{"name":"Security"}`).Code)
	})
	t.Run("retire: 500 when the repository fails", func(t *testing.T) {
		f := newTopicHandlerFixture(t)
		f.topics.EXPECT().Retire(gomock.Any(), uint(3), gomock.Any(), gomock.Any()).Return(model.Topic{}, errBoom)
		assert.Equal(t, http.StatusInternalServerError, f.do(http.MethodPost, "/api/v1/admin/topics/3/retire", "").Code)
	})
	t.Run("401 on every write without an authenticated user", func(t *testing.T) {
		f := newTopicHandlerFixture(t)
		for _, c := range []struct{ method, path string }{
			{http.MethodPost, "/api/v1/admin/topics"},
			{http.MethodPatch, "/api/v1/admin/topics/3"},
			{http.MethodPost, "/api/v1/admin/topics/3/retire"},
		} {
			rec := httptest.NewRecorder()
			f.mux.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, strings.NewReader(`{"name":"X"}`)))
			assert.Equal(t, http.StatusUnauthorized, rec.Code, c.path)
		}
	})
}

func TestTopicHandler_List_500WhenTheRepositoryFails(t *testing.T) {
	for _, query := range []string{"", "?include_retired=true"} {
		ctrl := gomock.NewController(t)
		repo := mocks.NewMockTopicRepository(ctrl)
		repo.EXPECT().List(gomock.Any()).Return(nil, errBoom).AnyTimes()
		repo.EXPECT().ListAll(gomock.Any()).Return(nil, errBoom).AnyTimes()
		rec := httptest.NewRecorder()
		handler.NewTopicHandler(repo, testLogger).List(rec, httptest.NewRequest(http.MethodGet, "/api/v1/topics"+query, nil))
		assert.Equal(t, http.StatusInternalServerError, rec.Code, query)
	}
}

// --- Own password, import reviews, health ---

func TestUserHandler_UpdatePassword_Failures(t *testing.T) {
	const current, strong = "Current@123", "NewPass@123"
	send := func(t *testing.T, newPassword string, arrange func(*mocks.MockUserRepository)) int {
		ctrl := gomock.NewController(t)
		repo := mocks.NewMockUserRepository(ctrl)
		arrange(repo)
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/users/me/password", updatePasswordRequest(current, newPassword, newPassword))
		req = req.WithContext(middleware.WithAuthUser(req.Context(), middleware.AuthUser{ID: 4, Role: "admin", Name: "Me"}))
		rec := httptest.NewRecorder()
		updatePasswordMux(handler.NewUserHandler(repo, testLogger)).ServeHTTP(rec, req)
		return rec.Code
	}
	me := func(t *testing.T) model.User {
		hash := mustHashPassword(t, current)
		return model.User{Model: gorm.Model{ID: 4}, PasswordHash: &hash}
	}

	t.Run("500 when the user cannot be loaded", func(t *testing.T) {
		code := send(t, strong, func(r *mocks.MockUserRepository) {
			r.EXPECT().FindByID(gomock.Any(), uint(4)).Return(model.User{}, errBoom)
		})
		assert.Equal(t, http.StatusInternalServerError, code)
	})
	t.Run("500 when the new password cannot be hashed", func(t *testing.T) {
		long := "Aa@" + strings.Repeat("x", 80)
		code := send(t, long, func(r *mocks.MockUserRepository) { r.EXPECT().FindByID(gomock.Any(), uint(4)).Return(me(t), nil) })
		assert.Equal(t, http.StatusInternalServerError, code)
	})
	t.Run("500 when the new hash cannot be saved", func(t *testing.T) {
		code := send(t, strong, func(r *mocks.MockUserRepository) {
			r.EXPECT().FindByID(gomock.Any(), uint(4)).Return(me(t), nil)
			r.EXPECT().UpdatePassword(gomock.Any(), uint(4), gomock.Any()).Return(errBoom)
		})
		assert.Equal(t, http.StatusInternalServerError, code)
	})
}

func TestAdminImportReviewHandler_Failures(t *testing.T) {
	t.Run("list: 500 when the store fails", func(t *testing.T) {
		rec := doImportReview(&fakeImportReviews{openErr: errBoom}, http.MethodGet, "/api/v1/admin/import-reviews")
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
	})
	t.Run("approve: 500 when the store fails", func(t *testing.T) {
		rec := doImportReview(&fakeImportReviews{err: errBoom}, http.MethodPost, "/api/v1/admin/import-reviews/3/approve-match")
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
	})
	t.Run("approve: 401 without an authenticated user", func(t *testing.T) {
		h := handler.NewAdminImportReviewHandler(&fakeImportReviews{}, testLogger)
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/v1/admin/import-reviews/{id}/approve-match", h.ApproveMatch)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/import-reviews/3/approve-match", nil))
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})
	var _ importer.OpenReview // the fake still satisfies the handler's interface
}

func TestHealthHandler_RejectsNonGetRequests(t *testing.T) {
	h := handler.NewHealthHandler(health.NewRegistry(), "1.0.0")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/health", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}

// --- Auth ---

func TestAuthHandler_Failures(t *testing.T) {
	const secret = authTestSecret
	rig := func(t *testing.T) (*mocks.MockUserRepository, *handler.AuthHandler) {
		ctrl := gomock.NewController(t)
		repo := mocks.NewMockUserRepository(ctrl)
		return repo, handler.NewAuthHandler(repo, secret, testLogger)
	}
	code := func(call func(http.ResponseWriter, *http.Request), req *http.Request) int {
		rec := httptest.NewRecorder()
		call(rec, req)
		return rec.Code
	}
	refreshReq := func(token string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh-token", nil)
		req.AddCookie(&http.Cookie{Name: "refresh_token", Value: token})
		return req
	}
	logoutReq := func(token string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		req.AddCookie(&http.Cookie{Name: "access_token", Value: token})
		return req
	}

	t.Run("login: 400 for a body that is not JSON", func(t *testing.T) {
		_, h := rig(t)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString("{"))
		assert.Equal(t, http.StatusBadRequest, code(h.Login, req))
	})
	t.Run("login: a wrong password on the fifth attempt locks the account, and storage errors do not change the answer", func(t *testing.T) {
		repo, h := rig(t)
		user := validAdminUser(t)
		user.FailedLoginAttempts = 4
		repo.EXPECT().FindByEmail(gomock.Any(), user.Email).Return(user, nil)
		repo.EXPECT().LockAccount(gomock.Any(), user.ID).Return(errBoom)
		repo.EXPECT().IncrementFailedAttempts(gomock.Any(), user.ID).Return(errBoom)
		assert.Equal(t, http.StatusUnauthorized, code(h.Login, loginReq(t, user.Email, "wrong")))
	})
	t.Run("login: 500 when the tokens cannot be stored", func(t *testing.T) {
		repo, h := rig(t)
		user := validAdminUser(t)
		repo.EXPECT().FindByEmail(gomock.Any(), user.Email).Return(user, nil)
		repo.EXPECT().UpdateTokens(gomock.Any(), user.ID, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(errBoom)
		assert.Equal(t, http.StatusInternalServerError, code(h.Login, loginReq(t, user.Email, "secret")))
	})
	t.Run("login: still 200 when resetting the failure counter fails", func(t *testing.T) {
		repo, h := rig(t)
		user := validAdminUser(t)
		repo.EXPECT().FindByEmail(gomock.Any(), user.Email).Return(user, nil)
		repo.EXPECT().UpdateTokens(gomock.Any(), user.ID, gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
		repo.EXPECT().ResetFailedAttempts(gomock.Any(), user.ID).Return(errBoom)
		assert.Equal(t, http.StatusOK, code(h.Login, loginReq(t, user.Email, "secret")))
	})

	t.Run("refresh: 401 when the user is gone", func(t *testing.T) {
		repo, h := rig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(9)).Return(model.User{}, repository.ErrNotFound)
		assert.Equal(t, http.StatusUnauthorized, code(h.RefreshToken, refreshReq("9.abcdef")))
	})
	t.Run("refresh: a reused token clears the session even if clearing fails", func(t *testing.T) {
		repo, h := rig(t)
		repo.EXPECT().FindByID(gomock.Any(), uint(9)).Return(model.User{Model: gorm.Model{ID: 9}}, nil)
		repo.EXPECT().ClearTokens(gomock.Any(), uint(9)).Return(errBoom)
		assert.Equal(t, http.StatusUnauthorized, code(h.RefreshToken, refreshReq("9.abcdef")))
	})
	t.Run("refresh: 401 when the stored refresh token has expired", func(t *testing.T) {
		repo, h := rig(t)
		token := "9.abcdef"
		hash := hashRefresh(token)
		repo.EXPECT().FindByID(gomock.Any(), uint(9)).Return(model.User{Model: gorm.Model{ID: 9}, RefreshTokenHash: &hash}, nil)
		assert.Equal(t, http.StatusUnauthorized, code(h.RefreshToken, refreshReq(token)))
	})
	t.Run("refresh: 500 when the rotated tokens cannot be stored", func(t *testing.T) {
		repo, h := rig(t)
		token := "9.abcdef"
		hash := hashRefresh(token)
		future := timeInOneHour()
		user := validAdminUser(t)
		user.ID, user.RefreshTokenHash, user.RefreshTokenExpiresAt = 9, &hash, &future
		repo.EXPECT().FindByID(gomock.Any(), uint(9)).Return(user, nil)
		repo.EXPECT().UpdateTokens(gomock.Any(), uint(9), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(errBoom)
		assert.Equal(t, http.StatusInternalServerError, code(h.RefreshToken, refreshReq(token)))
	})

	t.Run("logout: 401 for a token that is not signed with HMAC", func(t *testing.T) {
		_, h := rig(t)
		token, err := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"sub": "1"}).SignedString(jwt.UnsafeAllowNoneSignatureType)
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, code(h.Logout, logoutReq(token)))
	})
	t.Run("logout: 401 when the subject is not a number", func(t *testing.T) {
		_, h := rig(t)
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "abc"}).SignedString([]byte(secret))
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, code(h.Logout, logoutReq(token)))
	})
	t.Run("logout: still 200 when clearing the stored tokens fails", func(t *testing.T) {
		repo, h := rig(t)
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "5"}).SignedString([]byte(secret))
		require.NoError(t, err)
		repo.EXPECT().ClearTokens(gomock.Any(), uint(5)).Return(errBoom)
		assert.Equal(t, http.StatusOK, code(h.Logout, logoutReq(token)))
	})
}

var _ = json.Marshal // keep encoding/json available to tests in this file that build raw bodies

// hashRefresh and timeInOneHour keep the refresh-token cases above readable.
func hashRefresh(token string) string { return service.HashRefreshToken(token) }

func timeInOneHour() time.Time { return time.Now().Add(time.Hour) }
