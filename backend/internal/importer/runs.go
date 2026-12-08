package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ErrRunNotFound means no import run has this id.
var ErrRunNotFound = errors.New("import run not found")

// RunSummary is one line of the admin's list of runs. The counts come from the
// stored report; a run that died before storing one shows zeros and its error.
type RunSummary struct {
	ID            uint       `json:"id"`
	Source        string     `json:"source"`
	Mode          Mode       `json:"mode"`
	Status        RunStatus  `json:"status"`
	Commit        string     `json:"commit"`
	Error         string     `json:"error"`
	StartedAt     time.Time  `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	Discovered    int        `json:"discovered"`
	Created       int        `json:"created"`
	Updated       int        `json:"updated"`
	HeldForReview int        `json:"held_for_review"`
	Failed        int        `json:"failed"`
}

// RunDetail is one run with its whole stored report (the Report JSON as written).
type RunDetail struct {
	RunSummary
	Report json.RawMessage `json:"report"`
}

// RunStore reads stored import runs for admins.
type RunStore struct{ db *gorm.DB }

func NewRunStore(db *gorm.DB) *RunStore { return &RunStore{db: db} }

const runColumns = `r.id, s.key AS source, r.mode, r.status, r.commit_sha AS commit, r.error,
	r.started_at, r.finished_at,
	COALESCE((r.report->>'discovered')::int, 0) AS discovered,
	COALESCE((r.report->>'created')::int, 0) AS created,
	COALESCE((r.report->>'updated')::int, 0) AS updated,
	COALESCE((r.report->>'held_for_review')::int, 0) AS held_for_review,
	COALESCE((r.report->>'failed')::int, 0) AS failed`

// listLimit caps the list: runs are daily, so this is the last few months.
const listLimit = 100

// List returns the most recent runs, newest first.
func (s *RunStore) List(ctx context.Context) ([]RunSummary, error) {
	runs := []RunSummary{}
	err := s.db.WithContext(ctx).Raw(`SELECT `+runColumns+` FROM import_runs r JOIN sources s ON s.id = r.source_id
		ORDER BY r.started_at DESC, r.id DESC LIMIT ?`, listLimit).Scan(&runs).Error
	if err != nil {
		return nil, fmt.Errorf("list import runs: %w", err)
	}
	return runs, nil
}

// Get returns one run with its stored report.
func (s *RunStore) Get(ctx context.Context, id uint) (RunDetail, error) {
	var row struct {
		RunSummary
		Report []byte
	}
	err := s.db.WithContext(ctx).Raw(`SELECT `+runColumns+`, r.report FROM import_runs r JOIN sources s ON s.id = r.source_id
		WHERE r.id = ?`, id).Scan(&row).Error
	if err != nil {
		return RunDetail{}, fmt.Errorf("load import run: %w", err)
	}
	if row.ID == 0 {
		return RunDetail{}, ErrRunNotFound
	}
	report := json.RawMessage("null") // a run that died before storing a report
	if len(row.Report) > 0 {
		report = row.Report
	}
	return RunDetail{RunSummary: row.RunSummary, Report: report}, nil
}
