package main

// Ticket #2 "Topics replace Domain" — seam 1: the HTTP surface through
// BuildHandler against the real test database.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/yuryalencar/research-events/internal/health"
)

func TestBuildHandler_ListTopics_ReturnsSeededTopicsPublicly(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()

	h := BuildHandler(testConfig(), tx, health.NewRegistry(), discardLogger, noop.NewTracerProvider())

	// Public endpoint: no auth cookie on purpose.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/topics", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var body struct {
		Data []struct {
			ID   uint   `json:"id"`
			Slug string `json:"slug"`
			Name string `json:"name"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))

	nameBySlug := map[string]string{}
	for _, topic := range body.Data {
		assert.NotZero(t, topic.ID)
		nameBySlug[topic.Slug] = topic.Name
	}
	assert.Equal(t, "Computer Science", nameBySlug["computer-science"])
	assert.Equal(t, "Software Engineering", nameBySlug["software-engineering"])
}
