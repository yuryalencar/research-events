package main

// Ticket #2 "Topics replace Domain" — seam 1: submit / list / review exposing
// Topics through BuildHandler against the real test database.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace/noop"
	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/health"
)

// topicResp mirrors the Topic JSON shape embedded in event responses.
type topicResp struct {
	ID   uint   `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

func topicSlugs(topics []topicResp) []string {
	slugs := make([]string, 0, len(topics))
	for _, topic := range topics {
		slugs = append(slugs, topic.Slug)
	}
	return slugs
}

// submitBody returns a valid submit payload with the given Topic slugs.
func submitBody(slug string, topics []string) map[string]any {
	return map[string]any{
		"name":        "Topics Test Conference",
		"slug":        slug,
		"country":     "Brazil",
		"city":        "Recife",
		"latitude":    -8.0476,
		"longitude":   -34.8770,
		"start_date":  "2027-09-21",
		"end_date":    "2027-09-25",
		"website_url": "https://example.com",
		"topics":      topics,
		"submitter":   map[string]string{"name": "Topic Tester", "email": "topic-tester@example.com"},
	}
}

// postSubmit sends body to the public submit endpoint and returns the recorder.
func postSubmit(t *testing.T, tx *gorm.DB, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	h := BuildHandler(testConfig(), tx, health.NewRegistry(), discardLogger, noop.NewTracerProvider())

	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/events/submit", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestBuildHandler_Submit_WithSeveralTopics_ReturnsThemInTheResponse(t *testing.T) {
	// Ticket #2 criterion: "Submit ... responses expose Topics"
	tx, rollback := beginTx(t)
	defer rollback()

	rec := postSubmit(t, tx, submitBody("TOPICS-SUBMIT-1", []string{"computer-science", "software-engineering"}))

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	var body struct {
		Data struct {
			Topics []topicResp `json:"topics"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.ElementsMatch(t, []string{"computer-science", "software-engineering"}, topicSlugs(body.Data.Topics))
	for _, topic := range body.Data.Topics {
		assert.NotEmpty(t, topic.Name)
	}
}

func TestBuildHandler_Submit_WithUnknownTopic_ReturnsValidationError(t *testing.T) {
	// Pins the rejection of a slug that has no row in topics (the repository
	// resolves slugs inside the submit transaction).
	tx, rollback := beginTx(t)
	defer rollback()

	rec := postSubmit(t, tx, submitBody("TOPICS-UNKNOWN", []string{"computer-science", "astrology"}))

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "astrology")
}

// listEvents calls GET /api/v1/events with query and decodes the data/meta.
func listEvents(t *testing.T, tx *gorm.DB, query string) (events []struct {
	Slug   string      `json:"slug"`
	Topics []topicResp `json:"topics"`
}, total int64) {
	t.Helper()
	h := BuildHandler(testConfig(), tx, health.NewRegistry(), discardLogger, noop.NewTracerProvider())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/events?"+query, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var body struct {
		Data []struct {
			Slug   string      `json:"slug"`
			Topics []topicResp `json:"topics"`
		} `json:"data"`
		Meta struct {
			Total int64 `json:"total"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body.Data, body.Meta.Total
}

func TestBuildHandler_List_FilterByTopic_MatchesAnyOfAnEventsTopics(t *testing.T) {
	// Ticket #2 criterion: "Filtering by a Topic returns Events that have it among several Topics"
	tx, rollback := beginTx(t)
	defer rollback()

	require.Equal(t, http.StatusCreated, postSubmit(t, tx, submitBody("MULTI-TOPIC", []string{"computer-science", "software-engineering"})).Code)
	require.Equal(t, http.StatusCreated, postSubmit(t, tx, submitBody("CS-ONLY", []string{"computer-science"})).Code)

	// status=pending because public submissions always wait for review.
	bySE, totalSE := listEvents(t, tx, "status=pending&topic=software-engineering")
	require.Len(t, bySE, 1)
	assert.Equal(t, "MULTI-TOPIC", bySE[0].Slug)
	assert.Equal(t, int64(1), totalSE)
	assert.ElementsMatch(t, []string{"computer-science", "software-engineering"}, topicSlugs(bySE[0].Topics),
		"the response still lists ALL of the event's Topics, not only the filtered one")

	byCS, totalCS := listEvents(t, tx, "status=pending&topic=computer-science")
	assert.Len(t, byCS, 2, "an event with two Topics must appear once, not once per Topic")
	assert.Equal(t, int64(2), totalCS)
}

func TestBuildHandler_List_FilterByUnrelatedTopic_ReturnsNoEvents(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	require.Equal(t, http.StatusCreated, postSubmit(t, tx, submitBody("CS-ONLY-2", []string{"computer-science"})).Code)

	got, total := listEvents(t, tx, "status=pending&topic=software-engineering")

	assert.Empty(t, got)
	assert.Equal(t, int64(0), total)
}

func TestBuildHandler_Submit_WithRetiredTopic_ReturnsValidationError(t *testing.T) {
	// Ticket #3 criterion: "Retired Topics ... cannot be chosen for new [Events]"
	tx, rollback := beginTx(t)
	defer rollback()
	require.NoError(t, tx.Exec("UPDATE topics SET retired_at = NOW() WHERE slug = 'software-engineering'").Error)

	rec := postSubmit(t, tx, submitBody("TOPICS-RETIRED", []string{"computer-science", "software-engineering"}))

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "software-engineering")
}

func TestBuildHandler_ListTopics_HidesRetiredTopics(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	require.NoError(t, tx.Exec("UPDATE topics SET retired_at = NOW() WHERE slug = 'software-engineering'").Error)

	h := BuildHandler(testConfig(), tx, health.NewRegistry(), discardLogger, noop.NewTracerProvider())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/topics", nil))

	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "software-engineering")
	assert.Contains(t, rec.Body.String(), "computer-science")
}

func TestBuildHandler_ListTopics_IncludeRetired_ReturnsRetiredTopicsWithRetiredAt(t *testing.T) {
	// The filter panel and the review picker still need retired Topics that
	// existing Events carry; they opt in with ?include_retired=true.
	tx, rollback := beginTx(t)
	defer rollback()
	require.NoError(t, tx.Exec("UPDATE topics SET retired_at = NOW() WHERE slug = 'software-engineering'").Error)

	h := BuildHandler(testConfig(), tx, health.NewRegistry(), discardLogger, noop.NewTracerProvider())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/topics?include_retired=true", nil))

	require.Equal(t, http.StatusOK, rec.Code)
	var body struct {
		Data []struct {
			Slug      string  `json:"slug"`
			RetiredAt *string `json:"retired_at"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	retiredAtBySlug := map[string]*string{}
	for _, topic := range body.Data {
		retiredAtBySlug[topic.Slug] = topic.RetiredAt
	}
	require.Contains(t, retiredAtBySlug, "software-engineering")
	assert.NotNil(t, retiredAtBySlug["software-engineering"])
	assert.Nil(t, retiredAtBySlug["computer-science"])
}
