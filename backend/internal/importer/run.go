package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

// RunStatus is where an import run stands. A named type (like Mode) keeps stray
// strings out of the status column.
type RunStatus string

const (
	RunRunning   RunStatus = "running"
	RunSucceeded RunStatus = "succeeded"
	RunFailed    RunStatus = "failed"
)

// Run is the single entry point for an import: Source and Geocoder are injected,
// the database handle is passed in, and a Report comes back. The CLI is a thin
// wrapper around it, and tests drive it directly.
//
// The run record is written first so a run that dies early still leaves a trace.
// The returned Report carries the RunID even when err != nil.
func Run(ctx context.Context, db *gorm.DB, deps Deps, opts Options) (Report, error) {
	report := Report{Source: deps.Source.Key(), Mode: opts.Mode, StartedAt: time.Now().UTC()}

	if opts.Mode != ModeDryRun && opts.Mode != ModeApply {
		return report, fmt.Errorf("mode %q is not supported yet", opts.Mode)
	}

	var runID uint
	var err error
	if opts.ResumeRunID != 0 {
		runID, report.StartedAt, err = reopenRun(ctx, db, deps.Source.Key(), opts)
	} else {
		runID, err = createRun(ctx, db, deps.Source.Key(), opts.Mode, report.StartedAt, opts.Retry)
	}
	if err != nil {
		return report, err
	}
	report.RunID = runID

	runErr := execute(ctx, db, deps, opts, &report)

	report.FinishedAt = time.Now().UTC()
	if finishErr := finishRun(ctx, db, report, runErr, opts.Retry); finishErr != nil {
		runErr = errors.Join(runErr, finishErr)
	}
	return report, runErr
}

// execute clones, reads, parses and classifies. In apply mode it also creates
// an Event for every clean record; in dry run it never writes Events.
func execute(ctx context.Context, db *gorm.DB, deps Deps, opts Options, report *Report) error {
	clone, cleanup, err := cloneWithRetry(ctx, deps.Source.RepoURL(), deps.Source.Branch(), opts.Limits.CloneTimeout, opts.Retry)
	defer cleanup() // runs on success and on error
	if err != nil {
		return err
	}
	report.Commit = clone.commit
	if err := pinCommit(ctx, db, report.RunID, clone.commit, opts.ResumeRunID != 0, opts.Retry); err != nil {
		return err
	}
	done, err := retryDB(ctx, opts.Retry, func() (map[string]RecordReport, error) { return loadCompleted(ctx, db, report.RunID) })
	if err != nil {
		return err
	}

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
	geo := cachedGeocoder{db: db, provider: deps.Geocoder, stats: &report.Geocoder}
	src, err := retryDB(ctx, opts.Retry, func() (sourceRow, error) { return loadSource(ctx, db, deps.Source.Key()) })
	if err != nil {
		return err
	}
	run := runContext{retry: opts.Retry, src: src, topics: deps.Source.TopicSlugs(), mode: opts.Mode, commit: clone.commit, runID: report.RunID, seen: newSeenSet()}
	if _, err := retryDB(ctx, opts.Retry, func() ([]model.Topic, error) { return loadTopics(ctx, db, run.topics) }); err != nil {
		return err // systemic: abort once instead of failing every record
	}
	for _, res := range results {
		if res.Record != nil {
			run.seen.markKey(res.Record.SourceKey)
			if prior, ok := done[res.Record.SourceKey]; ok {
				// Finished in the interrupted run: keep its outcome, do not touch it again.
				if prior.EventID != 0 {
					run.seen.markEvent(prior.EventID)
				}
				report.add(prior)
				continue
			}
		}
		rec, cand, err := classify(ctx, geo, res)
		if err != nil {
			return err // whole-run failure: cancellation or our own cache database
		}
		if cand != nil {
			if err := settle(ctx, db, run, *cand, &rec); err != nil {
				return err
			}
		}
		if rec.Outcome == OutcomeHeld && run.mode == ModeApply {
			if err := stageHeld(ctx, db, run, *res.Record, &rec); err != nil {
				return err
			}
		}
		report.add(rec)
		if run.mode == ModeApply && res.Record != nil && rec.Outcome != OutcomeFailed {
			if err := markCompleted(ctx, db, report.RunID, res.Record.SourceKey, rec, opts.Retry); err != nil {
				return err
			}
		}
	}
	if !canTrustAbsence(*report) {
		report.MissingCheckSkipped = "missing-upstream check skipped: the source had no records or some rows failed to parse"
		return nil
	}
	return syncMissing(ctx, db, run, report)
}

// classify decides what would happen to one row. A row is clean only when its
// website is a valid URL, it has at least one deadline and every entry usable, its dates parse without guessing
// and match the source year, and its location resolves to city level or better
// (ADR 0001). Every failed check adds a reason; nothing is ever guessed.
func classify(ctx context.Context, geo Geocoder, res RecordResult) (RecordReport, *candidate, error) {
	switch {
	case res.Err != nil:
		return RecordReport{Name: res.Name, Outcome: OutcomeFailed, Reason: res.Err.Error()}, nil, nil
	case res.Skipped != "":
		return RecordReport{Name: res.Name, Outcome: OutcomeSkipped, Reason: res.Skipped, OutOfScope: true}, nil, nil
	}
	rec := res.Record
	out := RecordReport{Name: rec.Name}
	var reasons []heldReason
	var loc Location

	if !validHTTPURL(rec.WebsiteURL) {
		reasons = append(reasons, heldReason{ReasonWebsite, "invalid website URL"})
	}
	deadlines, deadlineReasons := parseDeadlines(rec.Deadlines)
	for _, text := range deadlineReasons {
		reasons = append(reasons, heldReason{ReasonDeadline, text})
	}
	for _, d := range deadlines {
		out.Deadlines = append(out.Deadlines, d.label())
	}

	date := ParseEventDate(rec.Date, rec.Year)
	if !date.Start.IsZero() {
		out.StartDate, out.EndDate = date.Start.Format("2006-01-02"), date.End.Format("2006-01-02")
	}
	out.DateSuffix = date.Suffix
	if date.Reason != "" {
		reasons = append(reasons, heldReason{ReasonDate, date.Reason})
	}

	place := NormalizePlace(rec.Place)
	if place.Reason != "" {
		code := ReasonLocation
		if place.OnlineOnly {
			code = ReasonOnlineOnly
		}
		reasons = append(reasons, heldReason{code, place.Reason})
	} else {
		out.City, out.Region, out.Country = place.City, place.Region, place.Country
		var err error
		loc, err = geo.Geocode(ctx, place)
		if ctx.Err() != nil || errors.Is(err, errCacheStore) {
			return out, nil, errors.Join(ctx.Err(), err)
		}
		if reason := locationReason(loc, err); reason != "" {
			reasons = append(reasons, heldReason{ReasonLocation, reason})
		} else {
			out.Latitude, out.Longitude = loc.Latitude, loc.Longitude
		}
	}

	if len(reasons) > 0 {
		texts := make([]string, 0, len(reasons))
		for _, r := range reasons {
			texts = append(texts, r.Text)
			if !slices.Contains(out.ReasonCodes, r.Code) {
				out.ReasonCodes = append(out.ReasonCodes, r.Code)
			}
		}
		out.Outcome, out.Reason, out.reasons = OutcomeHeld, strings.Join(texts, "; "), reasons
		return out, nil, nil
	}
	out.Outcome = OutcomeCreated
	return out, &candidate{Record: *rec, Place: place, Date: date, Location: loc, Deadlines: deadlines, Checksum: payloadChecksum(*rec)}, nil
}

// locationReason turns a geocoding outcome into a review reason ("" means confident).
func locationReason(loc Location, err error) string {
	switch {
	case errors.Is(err, ErrPlaceNotFound):
		return "location not found by the geocoder"
	case errors.Is(err, ErrAmbiguousPlace):
		return "location is ambiguous (several candidates)"
	case errors.Is(err, ErrGeocodingDisabled):
		return "location not in the cache and geocoding is not enabled"
	case err != nil:
		return fmt.Sprintf("location lookup failed (geocoder error: %v)", err)
	case loc.Precision < PrecisionCity:
		return fmt.Sprintf("location resolved only to %s level, city level needed", loc.Precision)
	}
	return ""
}

// --- Run records ---

func createRun(ctx context.Context, db *gorm.DB, sourceKey string, mode Mode, started time.Time, policy RetryPolicy) (uint, error) {
	var id uint
	err := retry(ctx, policy, isTransientDB, func() error {
		return db.WithContext(ctx).Raw(
			`INSERT INTO import_runs (source_id, mode, started_at)
		 SELECT id, ?, ? FROM sources WHERE key = ? RETURNING id`,
			string(mode), started, sourceKey).Scan(&id).Error
	})
	if err != nil {
		return 0, fmt.Errorf("create import run: %w", err)
	}
	if id == 0 {
		return 0, fmt.Errorf("unknown source %q", sourceKey)
	}
	return id, nil
}

func finishRun(ctx context.Context, db *gorm.DB, report Report, runErr error, policy RetryPolicy) error {
	status, msg := RunSucceeded, ""
	if runErr != nil {
		status, msg = RunFailed, runErr.Error()
	}
	payload, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("encode report: %w", err)
	}
	// The run may have been interrupted by a cancelled context; its failure must still be recorded.
	detached := context.WithoutCancel(ctx)
	err = retry(detached, policy, isTransientDB, func() error {
		return db.WithContext(detached).Exec(
			`UPDATE import_runs SET status = ?, commit_sha = ?, error = ?, report = ?::jsonb,
			        finished_at = ?, updated_at = NOW() WHERE id = ?`,
			status, report.Commit, msg, string(payload), report.FinishedAt, report.RunID).Error
	})
	if err != nil {
		return fmt.Errorf("finish import run: %w", err)
	}
	return nil
}

// settle applies the duplicate check to a clean record and, in apply mode,
// creates the Event when it is new or syncs it when already imported. It adjusts
// rec's outcome: unchanged, updated (untouched fields took upstream's value),
// conflict (a field changed upstream and by an admin), skipped (removed by an
// admin) or failed.
// Only a cancelled context is returned as an error.
func settle(ctx context.Context, db *gorm.DB, run runContext, c candidate, rec *RecordReport) error {
	var existing, placed *model.Event
	var suspect *suspicion
	var plan syncPlan
	var err error
	if run.mode == ModeApply {
		// Each record gets its own transaction: one bad insert must not undo
		// the events already created, nor stop the rest of the run.
		var p placement
		err = retry(ctx, run.retry, isTransientDB, func() error {
			var e error
			p, e = importEvent(ctx, db, run, c)
			return e
		})
		placed = p.event
		if !p.created {
			existing = p.event
		}
		suspect, plan = p.suspect, p.sync
	} else {
		existing, suspect, err = findMatch(ctx, db, run.src, c.Record)
		if err == nil && existing != nil && !isRemoved(*existing) {
			plan, err = planFor(ctx, db, *existing, run.src.SystemUserID, c) // dry run: report what would happen
		}
	}
	if existing != nil {
		run.seen.markEvent(existing.ID)
	}
	if placed != nil && err == nil {
		rec.EventID = placed.ID
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil && isTransientDB(err):
		return fmt.Errorf("database unavailable while importing %q: %w", rec.Name, err) // whole-run failure
	case err != nil:
		rec.Outcome, rec.Reason = OutcomeFailed, fmt.Sprintf("could not create event: %v", err)
	case existing == nil && suspect != nil:
		// Created pending (apply) or would be (dry run): never merged, never published.
		rec.Outcome, rec.Reason = OutcomeDuplicate, suspect.reason()
		rec.PossibleMatch, rec.MatchKind = suspect.describe(), suspect.Kind
	case existing != nil && isRemoved(*existing):
		rec.Outcome, rec.Reason = OutcomeSkipped, "previously imported, then rejected or removed by an admin (not re-created)"
	case existing != nil:
		rec.Outcome, rec.Reason = plan.outcome()
		rec.UpdatedFields, rec.ConflictFields = plan.updated(), names(plan.conflicted())
	}
	return nil
}

// --- Resuming ---

// reopenRun validates a resume request and puts the run back to "running".
// Only an apply run of the same Source can be resumed, and only when it did not
// finish cleanly: it failed, it died while running, or it succeeded with some
// records failed (those are retried). The check and the change are one UPDATE, so
// two resumes started together cannot both win.
func reopenRun(ctx context.Context, db *gorm.DB, sourceKey string, opts Options) (uint, time.Time, error) {
	cannot := func(why string) (uint, time.Time, error) {
		return 0, time.Time{}, fmt.Errorf("cannot resume run %d: %s", opts.ResumeRunID, why)
	}
	if opts.Mode != ModeApply {
		return cannot("only apply runs can be resumed")
	}
	var started []time.Time
	err := retry(ctx, opts.Retry, isTransientDB, func() error {
		started = nil
		return db.WithContext(ctx).Raw(`UPDATE import_runs r SET status = ?, error = '', finished_at = NULL, updated_at = NOW()
			FROM sources s
			WHERE r.id = ? AND s.id = r.source_id AND s.key = ? AND r.mode = ?
			  AND (r.status <> ? OR COALESCE((r.report->>'failed')::int, 0) > 0)
			  AND r.status <> ?
			RETURNING r.started_at`, RunRunning, opts.ResumeRunID, sourceKey, ModeApply, RunSucceeded, RunRunning).Scan(&started).Error
	})
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("reopen run: %w", err)
	}
	if len(started) == 0 {
		return cannot("no such apply run for this source, or it already finished cleanly")
	}
	return opts.ResumeRunID, started[0], nil
}

// pinCommit stores the upstream commit on the run as soon as it is known, so an
// interrupted run still says which version it was working on. On a resume it
// refuses a different commit: records finished against another version of the
// Source must not be mixed with records read from this one.
func pinCommit(ctx context.Context, db *gorm.DB, runID uint, commit string, resuming bool, policy RetryPolicy) error {
	if resuming {
		var pinned string
		err := retry(ctx, policy, isTransientDB, func() error {
			return db.WithContext(ctx).Raw(`SELECT commit_sha FROM import_runs WHERE id = ?`, runID).Scan(&pinned).Error
		})
		if err != nil {
			return fmt.Errorf("read run commit: %w", err)
		}
		if pinned != "" && pinned != commit {
			return fmt.Errorf("upstream moved from %s to %s since run %d started; start a new run instead of resuming", pinned, commit, runID)
		}
	}
	err := retry(ctx, policy, isTransientDB, func() error {
		return db.WithContext(ctx).Exec(`UPDATE import_runs SET commit_sha = ? WHERE id = ?`, commit, runID).Error
	})
	if err != nil {
		return fmt.Errorf("store run commit: %w", err)
	}
	return nil
}

// loadCompleted returns the outcomes of the records this run already finished, by source key.
func loadCompleted(ctx context.Context, db *gorm.DB, runID uint) (map[string]RecordReport, error) {
	var rows []struct {
		SourceKey string
		Outcome   []byte
	}
	if err := db.WithContext(ctx).Raw(`SELECT source_key, outcome FROM import_run_records WHERE run_id = ?`, runID).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("load finished records: %w", err)
	}
	done := make(map[string]RecordReport, len(rows))
	for _, r := range rows {
		var rec RecordReport
		if err := json.Unmarshal(r.Outcome, &rec); err != nil {
			return nil, fmt.Errorf("decode finished record %q: %w", r.SourceKey, err)
		}
		done[r.SourceKey] = rec
	}
	return done, nil
}

// markCompleted remembers that a record is finished, so a resume skips it.
func markCompleted(ctx context.Context, db *gorm.DB, runID uint, key string, rec RecordReport, policy RetryPolicy) error {
	payload, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode finished record: %w", err)
	}
	var eventID *uint
	if rec.EventID != 0 {
		eventID = &rec.EventID
	}
	err = retry(ctx, policy, isTransientDB, func() error {
		return db.WithContext(ctx).Exec(`INSERT INTO import_run_records (run_id, source_key, event_id, outcome)
			VALUES (?, ?, ?, ?::jsonb) ON CONFLICT (run_id, source_key) DO UPDATE SET outcome = EXCLUDED.outcome, event_id = EXCLUDED.event_id`,
			runID, key, eventID, string(payload)).Error
	})
	if err != nil {
		return fmt.Errorf("store finished record: %w", err)
	}
	return nil
}
