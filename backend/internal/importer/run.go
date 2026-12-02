package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Run is the single entry point for an import: Source and Geocoder are injected,
// the database handle is passed in, and a Report comes back. The CLI is a thin
// wrapper around it, and tests drive it directly.
//
// The run record is written first so a run that dies early still leaves a trace.
// The returned Report carries the RunID even when err != nil.
func Run(ctx context.Context, db *gorm.DB, deps Deps, opts Options) (Report, error) {
	report := Report{Source: deps.Source.Key(), Mode: opts.Mode, StartedAt: time.Now().UTC()}

	if opts.Mode != ModeDryRun {
		return report, fmt.Errorf("mode %q is not supported yet", opts.Mode)
	}

	runID, err := createRun(ctx, db, deps.Source.Key(), opts.Mode, report.StartedAt)
	if err != nil {
		return report, err
	}
	report.RunID = runID

	runErr := execute(ctx, deps, opts, &report)

	report.FinishedAt = time.Now().UTC()
	if finishErr := finishRun(ctx, db, report, runErr); finishErr != nil {
		runErr = errors.Join(runErr, finishErr)
	}
	return report, runErr
}

// execute clones, reads, parses and classifies. It never writes Events.
func execute(ctx context.Context, deps Deps, opts Options, report *Report) error {
	clone, cleanup, err := cloneRepo(ctx, deps.Source.RepoURL(), deps.Source.Branch(), opts.Limits.CloneTimeout)
	defer cleanup() // runs on success and on error
	if err != nil {
		return err
	}
	report.Commit = clone.commit

	files, err := readDataFiles(clone.dir, deps.Source.DataFiles(), opts.Limits.MaxFileBytes)
	if err != nil {
		return err
	}
	results, err := deps.Source.Parse(files)
	if err != nil {
		return err
	}
	if len(results) > opts.Limits.MaxRecords {
		return fmt.Errorf("source has %d records, limit is %d", len(results), opts.Limits.MaxRecords)
	}

	report.Discovered = len(results)
	for _, res := range results {
		report.add(classify(ctx, deps.Geocoder, res))
	}
	return nil
}

// classify decides what would happen to one row. A row is clean only when its
// website is a valid URL, it has a deadline and its location resolves to city
// level or better (ADR 0001). Date parsing joins these checks in a later ticket.
func classify(ctx context.Context, geo Geocoder, res RecordResult) RecordReport {
	switch {
	case res.Err != nil:
		return RecordReport{Name: res.Name, Outcome: OutcomeFailed, Reason: res.Err.Error()}
	case res.Skipped != "":
		return RecordReport{Name: res.Name, Outcome: OutcomeSkipped, Reason: res.Skipped}
	}
	rec := res.Record
	if !validHTTPURL(rec.WebsiteURL) {
		return RecordReport{Name: rec.Name, Outcome: OutcomeHeld, Reason: "invalid website URL"}
	}
	if len(rec.Deadlines) == 0 {
		return RecordReport{Name: rec.Name, Outcome: OutcomeHeld, Reason: "no deadline"}
	}
	loc, err := geo.Geocode(ctx, rec.Place)
	if err != nil || loc.Precision < PrecisionCity {
		return RecordReport{Name: rec.Name, Outcome: OutcomeHeld, Reason: "location not resolved at city level"}
	}
	return RecordReport{Name: rec.Name, Outcome: OutcomeCreated}
}

// --- Run records ---

func createRun(ctx context.Context, db *gorm.DB, sourceKey string, mode Mode, started time.Time) (uint, error) {
	var id uint
	err := db.WithContext(ctx).Raw(
		`INSERT INTO import_runs (source_id, mode, started_at)
		 SELECT id, ?, ? FROM sources WHERE key = ? RETURNING id`,
		string(mode), started, sourceKey).Scan(&id).Error
	if err != nil {
		return 0, fmt.Errorf("create import run: %w", err)
	}
	if id == 0 {
		return 0, fmt.Errorf("unknown source %q", sourceKey)
	}
	return id, nil
}

func finishRun(ctx context.Context, db *gorm.DB, report Report, runErr error) error {
	status, msg := "succeeded", ""
	if runErr != nil {
		status, msg = "failed", runErr.Error()
	}
	payload, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("encode report: %w", err)
	}
	err = db.WithContext(ctx).Exec(
		`UPDATE import_runs SET status = ?, commit_sha = ?, error = ?, report = ?::jsonb,
		        finished_at = ?, updated_at = NOW() WHERE id = ?`,
		status, report.Commit, msg, string(payload), report.FinishedAt, report.RunID).Error
	if err != nil {
		return fmt.Errorf("finish import run: %w", err)
	}
	return nil
}
