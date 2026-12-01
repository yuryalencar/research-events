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
