package handler_test

// Ticket #3 "Admin manages Topics" — seam: HTTP handlers with mocked repositories.
// Auth (401/403) is wired by the router and covered in cmd/api.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/yuryalencar/research-events/internal/handler"
	"github.com/yuryalencar/research-events/internal/middleware"
	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/repository"
	"github.com/yuryalencar/research-events/internal/repository/mocks"
)

type topicHandlerFixture struct {
	topics *mocks.MockTopicRepository
	mux    http.Handler
}

func newTopicHandlerFixture(t *testing.T) topicHandlerFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := topicHandlerFixture{topics: mocks.NewMockTopicRepository(ctrl)}
	h := handler.NewAdminTopicHandler(f.topics, testLogger)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/topics", h.List)
	mux.HandleFunc("POST /api/v1/admin/topics", h.Create)
	mux.HandleFunc("PATCH /api/v1/admin/topics/{id}", h.Rename)
	mux.HandleFunc("POST /api/v1/admin/topics/{id}/retire", h.Retire)
	f.mux = mux
	return f
}

func (f topicHandlerFixture) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(middleware.WithAuthUser(req.Context(), middleware.AuthUser{ID: 1, Role: "admin", Name: "Admin"}))
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec
}

func TestAdminTopicHandler_List_IncludesRetiredTopics(t *testing.T) {
	f := newTopicHandlerFixture(t)
	retiredAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	f.topics.EXPECT().ListAll(gomock.Any()).Return([]model.Topic{
		{ID: 1, Slug: "cs", Name: "CS"},
		{ID: 2, Slug: "old", Name: "Old", RetiredAt: &retiredAt},
	}, nil)

	rec := f.do(http.MethodGet, "/api/v1/admin/topics", "")

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String() // responseCode drains the recorder, so read first
	assert.Equal(t, "TOPICS_LISTED", responseCode(t, rec))
	assert.Contains(t, body, `"retired_at":"2026-01-02T03:04:05Z"`)
	assert.Contains(t, body, `"retired_at":null`)
}

func TestAdminTopicHandler_Create_DerivesSlugAndPassesAnAuditBuilder(t *testing.T) {
	f := newTopicHandlerFixture(t)
	f.topics.EXPECT().Create(gomock.Any(), model.Topic{Slug: "machine-learning", Name: "Machine Learning"}, gomock.Any()).
		DoAndReturn(func(_ any, topic model.Topic, auditFor func(model.Topic) (model.AuditLog, error)) (model.Topic, error) {
			created := model.Topic{ID: 9, Slug: topic.Slug, Name: topic.Name}
			// The repository persists this row in the same transaction as the Topic.
			a, err := auditFor(created)
			require.NoError(t, err)
			assert.Equal(t, model.AuditEntityTopic, a.EntityType)
			assert.Equal(t, model.AuditActionCreated, a.Action)
			assert.Equal(t, uint(9), a.EntityID)
			assert.Equal(t, uint(1), a.ChangedByID)
			return created, nil
		})

	rec := f.do(http.MethodPost, "/api/v1/admin/topics", `{"name":"  Machine   Learning "}`)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	body := rec.Body.String()
	assert.Equal(t, "TOPIC_CREATED", responseCode(t, rec))
	assert.Contains(t, body, `"slug":"machine-learning"`)
}

func TestAdminTopicHandler_Create_InvalidInput_Returns400(t *testing.T) {
	for name, body := range map[string]string{
		"blank name":     `{"name":"   "}`,
		"missing name":   `{}`,
		"malformed JSON": `{`,
		"no letters":     `{"name":"!!!"}`,
		"slug too long":  `{"name":"` + strings.Repeat("a", 101) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newTopicHandlerFixture(t) // no repo calls expected

			rec := f.do(http.MethodPost, "/api/v1/admin/topics", body)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Equal(t, "VALIDATION_ERROR", responseCode(t, rec))
		})
	}
}

func TestAdminTopicHandler_Create_DuplicateName_Returns409(t *testing.T) {
	// Acceptance criterion: duplicate Topic names are rejected.
	f := newTopicHandlerFixture(t)
	f.topics.EXPECT().Create(gomock.Any(), gomock.Any(), gomock.Any()).Return(model.Topic{}, repository.ErrTopicNameTaken)

	rec := f.do(http.MethodPost, "/api/v1/admin/topics", `{"name":"Security"}`)

	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "TOPIC_NAME_TAKEN", responseCode(t, rec))
}

func TestAdminTopicHandler_Rename_PassesAnAuditBuilderWithBeforeAndAfter(t *testing.T) {
	f := newTopicHandlerFixture(t)
	f.topics.EXPECT().Rename(gomock.Any(), uint(4), "Cyber Security", gomock.Any()).
		DoAndReturn(func(_ any, _ uint, _ string, auditFor func(before, after model.Topic) (model.AuditLog, error)) (model.Topic, error) {
			before := model.Topic{ID: 4, Slug: "security", Name: "Security"}
			after := model.Topic{ID: 4, Slug: "security", Name: "Cyber Security"}
			a, err := auditFor(before, after)
			require.NoError(t, err)
			assert.Equal(t, model.AuditActionUpdated, a.Action)
			assert.JSONEq(t, `{"name":{"before":"Security","after":"Cyber Security"}}`, string(a.Diff))
			return after, nil
		})

	rec := f.do(http.MethodPatch, "/api/v1/admin/topics/4", `{"name":"Cyber Security"}`)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "TOPIC_RENAMED", responseCode(t, rec))
}

func TestAdminTopicHandler_Rename_Failures(t *testing.T) {
	t.Run("invalid id is 400", func(t *testing.T) {
		rec := newTopicHandlerFixture(t).do(http.MethodPatch, "/api/v1/admin/topics/abc", `{"name":"X"}`)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
	t.Run("blank name is 400", func(t *testing.T) {
		rec := newTopicHandlerFixture(t).do(http.MethodPatch, "/api/v1/admin/topics/4", `{"name":" "}`)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"unknown topic is 404":              {repository.ErrNotFound, http.StatusNotFound, "TOPIC_NOT_FOUND"},
		"name used by another topic is 409": {repository.ErrTopicNameTaken, http.StatusConflict, "TOPIC_NAME_TAKEN"},
		"same name is 409 TOPIC_UNCHANGED":  {repository.ErrTopicUnchanged, http.StatusConflict, "TOPIC_UNCHANGED"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTopicHandlerFixture(t)
			f.topics.EXPECT().Rename(gomock.Any(), uint(4), "Other", gomock.Any()).Return(model.Topic{}, tc.err)
			rec := f.do(http.MethodPatch, "/api/v1/admin/topics/4", `{"name":"Other"}`)
			assert.Equal(t, tc.status, rec.Code)
			assert.Equal(t, tc.code, responseCode(t, rec))
		})
	}
}

func TestAdminTopicHandler_Retire_PassesAnAuditBuilder(t *testing.T) {
	f := newTopicHandlerFixture(t)
	f.topics.EXPECT().Retire(gomock.Any(), uint(4), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ any, _ uint, at time.Time, auditFor func(model.Topic) (model.AuditLog, error)) (model.Topic, error) {
			retired := model.Topic{ID: 4, Slug: "security", Name: "Security", RetiredAt: &at}
			a, err := auditFor(retired)
			require.NoError(t, err)
			assert.Equal(t, model.AuditActionRetired, a.Action)
			assert.Equal(t, uint(4), a.EntityID)
			return retired, nil
		})

	rec := f.do(http.MethodPost, "/api/v1/admin/topics/4/retire", "")

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "TOPIC_RETIRED", responseCode(t, rec))
}

func TestAdminTopicHandler_Retire_Failures(t *testing.T) {
	t.Run("invalid id is 400", func(t *testing.T) {
		rec := newTopicHandlerFixture(t).do(http.MethodPost, "/api/v1/admin/topics/abc/retire", "")
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"unknown topic is 404":   {repository.ErrNotFound, http.StatusNotFound, "TOPIC_NOT_FOUND"},
		"already retired is 409": {repository.ErrTopicAlreadyRetired, http.StatusConflict, "TOPIC_ALREADY_RETIRED"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTopicHandlerFixture(t)
			f.topics.EXPECT().Retire(gomock.Any(), uint(4), gomock.Any(), gomock.Any()).Return(model.Topic{}, tc.err)
			rec := f.do(http.MethodPost, "/api/v1/admin/topics/4/retire", "")
			assert.Equal(t, tc.status, rec.Code)
			assert.Equal(t, tc.code, responseCode(t, rec))
		})
	}
}
