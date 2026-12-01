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
	audits *mocks.MockAuditRepository
	mux    http.Handler
}

func newTopicHandlerFixture(t *testing.T) topicHandlerFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := topicHandlerFixture{
		topics: mocks.NewMockTopicRepository(ctrl),
		audits: mocks.NewMockAuditRepository(ctrl),
	}
	h := handler.NewAdminTopicHandler(f.topics, f.audits, testLogger)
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

func TestAdminTopicHandler_Create_DerivesSlugAndWritesAudit(t *testing.T) {
	f := newTopicHandlerFixture(t)
	f.topics.EXPECT().Create(gomock.Any(), model.Topic{Slug: "machine-learning", Name: "Machine Learning"}).
		Return(model.Topic{ID: 9, Slug: "machine-learning", Name: "Machine Learning"}, nil)
	f.audits.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(func(_ any, a model.AuditLog) error {
		assert.Equal(t, model.AuditEntityTopic, a.EntityType)
		assert.Equal(t, model.AuditActionCreated, a.Action)
		assert.Equal(t, uint(9), a.EntityID)
		assert.Equal(t, uint(1), a.ChangedByID)
		return nil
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
	f.topics.EXPECT().Create(gomock.Any(), gomock.Any()).Return(model.Topic{}, repository.ErrTopicNameTaken)

	rec := f.do(http.MethodPost, "/api/v1/admin/topics", `{"name":"Security"}`)

	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "TOPIC_NAME_TAKEN", responseCode(t, rec))
}

func TestAdminTopicHandler_Rename_KeepsSlugAndWritesAuditWithBeforeAfter(t *testing.T) {
	f := newTopicHandlerFixture(t)
	f.topics.EXPECT().FindByID(gomock.Any(), uint(4)).Return(model.Topic{ID: 4, Slug: "security", Name: "Security"}, nil)
	f.topics.EXPECT().Rename(gomock.Any(), uint(4), "Cyber Security").
		Return(model.Topic{ID: 4, Slug: "security", Name: "Cyber Security"}, nil)
	f.audits.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(func(_ any, a model.AuditLog) error {
		assert.Equal(t, model.AuditActionUpdated, a.Action)
		assert.JSONEq(t, `{"name":{"before":"Security","after":"Cyber Security"}}`, string(a.Diff))
		return nil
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
	t.Run("unknown topic is 404", func(t *testing.T) {
		f := newTopicHandlerFixture(t)
		f.topics.EXPECT().FindByID(gomock.Any(), uint(4)).Return(model.Topic{}, repository.ErrNotFound)
		rec := f.do(http.MethodPatch, "/api/v1/admin/topics/4", `{"name":"X"}`)
		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.Equal(t, "TOPIC_NOT_FOUND", responseCode(t, rec))
	})
	t.Run("name used by another topic is 409", func(t *testing.T) {
		f := newTopicHandlerFixture(t)
		f.topics.EXPECT().FindByID(gomock.Any(), uint(4)).Return(model.Topic{ID: 4, Name: "Security"}, nil)
		f.topics.EXPECT().Rename(gomock.Any(), uint(4), "Other").Return(model.Topic{}, repository.ErrTopicNameTaken)
		rec := f.do(http.MethodPatch, "/api/v1/admin/topics/4", `{"name":"Other"}`)
		assert.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, "TOPIC_NAME_TAKEN", responseCode(t, rec))
	})
	t.Run("same name is 409 TOPIC_UNCHANGED and writes nothing", func(t *testing.T) {
		f := newTopicHandlerFixture(t)
		f.topics.EXPECT().FindByID(gomock.Any(), uint(4)).Return(model.Topic{ID: 4, Name: "Security"}, nil)
		rec := f.do(http.MethodPatch, "/api/v1/admin/topics/4", `{"name":" Security "}`)
		assert.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, "TOPIC_UNCHANGED", responseCode(t, rec))
	})
}

func TestAdminTopicHandler_Retire_StampsTimeAndWritesAudit(t *testing.T) {
	f := newTopicHandlerFixture(t)
	retiredAt := time.Now()
	f.topics.EXPECT().Retire(gomock.Any(), uint(4), gomock.Any()).
		Return(model.Topic{ID: 4, Slug: "security", Name: "Security", RetiredAt: &retiredAt}, nil)
	f.audits.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(func(_ any, a model.AuditLog) error {
		assert.Equal(t, model.AuditActionRetired, a.Action)
		assert.Equal(t, uint(4), a.EntityID)
		return nil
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
	t.Run("unknown topic is 404", func(t *testing.T) {
		f := newTopicHandlerFixture(t)
		f.topics.EXPECT().Retire(gomock.Any(), uint(4), gomock.Any()).Return(model.Topic{}, repository.ErrNotFound)
		rec := f.do(http.MethodPost, "/api/v1/admin/topics/4/retire", "")
		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.Equal(t, "TOPIC_NOT_FOUND", responseCode(t, rec))
	})
	t.Run("already retired is 409 and writes no audit", func(t *testing.T) {
		f := newTopicHandlerFixture(t)
		f.topics.EXPECT().Retire(gomock.Any(), uint(4), gomock.Any()).Return(model.Topic{}, repository.ErrTopicRetired)
		rec := f.do(http.MethodPost, "/api/v1/admin/topics/4/retire", "")
		assert.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, "TOPIC_ALREADY_RETIRED", responseCode(t, rec))
	})
}
