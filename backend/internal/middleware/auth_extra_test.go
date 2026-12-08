package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/yuryalencar/research-events/internal/middleware"
	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/repository"
	"github.com/yuryalencar/research-events/internal/repository/mocks"
)

// Every way a bearer of an access_token cookie can still be turned away.
func TestRequireAuth_RejectsTokensThatAreNotUsable(t *testing.T) {
	sign := func(method jwt.SigningMethod, claims jwt.MapClaims, key any) string {
		s, err := jwt.NewWithClaims(method, claims).SignedString(key)
		require.NoError(t, err)
		return s
	}
	future := time.Now().Add(time.Hour).Unix()
	secret := []byte(testJWTSecret)

	cases := map[string]struct {
		token string
		repo  func(*mocks.MockUserRepository)
	}{
		"signed without an HMAC method": {token: sign(jwt.SigningMethodNone, jwt.MapClaims{"sub": "1", "exp": future}, jwt.UnsafeAllowNoneSignatureType)},
		"no expiry claim":               {token: sign(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1"}, secret)},
		"subject is not a number":       {token: sign(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "abc", "exp": future}, secret)},
		"user no longer exists": {
			token: sign(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "9", "exp": future, "jti": "j"}, secret),
			repo: func(r *mocks.MockUserRepository) {
				r.EXPECT().FindByID(gomock.Any(), uint(9)).Return(model.User{}, repository.ErrNotFound)
			},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo := mocks.NewMockUserRepository(ctrl)
			if c.repo != nil {
				c.repo(repo)
			}
			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("must not reach the handler") })
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.AddCookie(&http.Cookie{Name: "access_token", Value: c.token})
			rec := httptest.NewRecorder()

			middleware.NewAuthMiddleware(testJWTSecret, repo).RequireAuth(next).ServeHTTP(rec, req)

			assert.Equal(t, http.StatusUnauthorized, rec.Code)
		})
	}
}

func TestRateLimiter_KeysByTheWholeAddressWhenItHasNoPort(t *testing.T) {
	limiter := middleware.NewRateLimiter(0, 1)
	handler := limiter.Limit(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "unix-socket"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assert.Equal(t, want, rec.Code, "request %d", i+1)
	}
}
