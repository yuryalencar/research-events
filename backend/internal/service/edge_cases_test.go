package service_test

// Rejections and branches the per-feature tests do not reach: malformed tokens and
// query strings, out-of-range coordinates, and review edits touching every field.
// Pure functions again: input in, error or value out.

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/service"
)

func TestParseRefreshTokenUserID_RejectsANonNumericOrOverflowingID(t *testing.T) {
	for _, token := range []string{"abc.payload", "99999999999999999999999.payload"} {
		_, err := service.ParseRefreshTokenUserID(token)
		require.Error(t, err, token)
	}
}

func TestValidateSubmitEventInput_RejectsAnUnparsableWebsiteURL(t *testing.T) {
	input := validSubmitInput()
	input.WebsiteURL = "http://[::1"
	require.Error(t, service.ValidateSubmitEventInput(input))
}

func TestValidateAddDeadlinesInput_NamesTheMissingDeadlineField(t *testing.T) {
	date := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	cases := map[string]service.DeadlineInput{
		"type":        {Description: "d", Date: date},
		"description": {Type: "camera_ready", Date: date},
		"date":        {Type: "camera_ready", Description: "d"},
	}
	for field, deadline := range cases {
		input := validAddDeadlinesInput()
		input.Deadlines = []service.DeadlineInput{deadline}
		err := service.ValidateAddDeadlinesInput(input)
		require.Error(t, err, field)
		assert.Contains(t, err.Error(), field)
	}
}

func TestValidateListEventsQuery_RejectsBadBoundingBoxes(t *testing.T) {
	for name, bbox := range map[string]string{
		"longitude out of range": "-200,0,10,10",
		"min lng not below max":  "10,0,10,10",
		"min lat not below max":  "0,10,10,10",
		"not numbers":            "a,b,c,d",
	} {
		_, err := service.ValidateListEventsQuery(service.RawListEventsQuery{BBox: bbox}, 2026)
		assert.Error(t, err, name)
	}
}

func TestValidateListUsersQuery_RejectsBadPagination(t *testing.T) {
	for name, raw := range map[string]service.RawListUsersQuery{
		"page zero":          {Page: "0"},
		"page not a number":  {Page: "x"},
		"page size zero":     {PageSize: "0"},
		"page size too big":  {PageSize: "101"},
		"page size not a no": {PageSize: "x"},
	} {
		_, err := service.ValidateListUsersQuery(raw)
		assert.Error(t, err, name)
	}
}

func TestReview_EditsEveryFieldAndRecordsEachInTheAuditDiff(t *testing.T) {
	existing := approvedEvent()
	str := func(s string) *string { return &s }
	num := func(f float64) *float64 { return &f }
	end := existing.EndDate.AddDate(0, 0, 1)
	edits := service.EventEditInput{
		Slug: str("new-slug"), Country: str("Portugal"), City: str("Porto"),
		Latitude: num(41.15), Longitude: num(-8.61), EndDate: &end, WebsiteURL: str("https://new.example.org"),
	}
	reviewer := model.User{Role: model.UserRoleAdmin}
	reviewer.ID = 3

	updated := service.ApplyReview(existing, service.ReviewEventInput{Action: "approve", Event: &edits}, reviewer)
	log, err := service.BuildReviewAuditLog(existing, updated, reviewer, nil)
	require.NoError(t, err)

	assert.Equal(t, "new-slug", updated.Slug)
	assert.Equal(t, "Porto", updated.City)
	var diff map[string]any
	require.NoError(t, json.Unmarshal(log.Diff, &diff))
	for _, key := range []string{"slug", "country", "city", "latitude", "longitude", "website_url"} {
		assert.Contains(t, diff, key)
	}
}

func TestValidateListUsersQuery_AcceptsExplicitPageAndPageSize(t *testing.T) {
	got, err := service.ValidateListUsersQuery(service.RawListUsersQuery{Page: "3", PageSize: "50"})
	require.NoError(t, err)
	assert.Equal(t, 3, got.Page)
	assert.Equal(t, 50, got.PageSize)
}
