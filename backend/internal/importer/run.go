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

	runID, err := createRun(ctx, db, deps.Source.Key(), opts.Mode, report.StartedAt)
	if err != nil {
		return report, err
	}
	report.RunID = runID

	runErr := execute(ctx, db, deps, opts, &report)

	report.FinishedAt = time.Now().UTC()
	if finishErr := finishRun(ctx, db, report, runErr); finishErr != nil {
		runErr = errors.Join(runErr, finishErr)
	}
	return report, runErr
}

// execute clones, reads, parses and classifies. In apply mode it also creates
// an Event for every clean record; in dry run it never writes Events.
func execute(ctx context.Context, db *gorm.DB, deps Deps, opts Options, report *Report) error {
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
	geo := cachedGeocoder{db: db, provider: deps.Geocoder, stats: &report.Geocoder}
	src, err := loadSource(ctx, db, deps.Source.Key())
	if err != nil {
		return err
	}
	run := runContext{src: src, topics: deps.Source.TopicSlugs(), mode: opts.Mode, commit: clone.commit, runID: report.RunID}
	if _, err := loadTopics(ctx, db, run.topics); err != nil {
		return err // systemic: abort once instead of failing every record
	}
	for _, res := range results {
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
			if err := stageHeld(ctx, db, run.src, report.RunID, *res.Record, &rec); err != nil {
				return err
			}
		}
		report.add(rec)
	}
	return nil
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

// settle applies the duplicate check to a clean record and, in apply mode,
// creates the Event when it is new or syncs it when already imported. It adjusts
// rec's outcome: unchanged, updated (untouched fields took upstream's value),
// conflict (a field changed upstream and by an admin), skipped (removed by an
// admin) or failed.
// Only a cancelled context is returned as an error.
func settle(ctx context.Context, db *gorm.DB, run runContext, c candidate, rec *RecordReport) error {
	var existing *model.Event
	var possible string
	var plan syncPlan
	var err error
	if run.mode == ModeApply {
		// Each record gets its own transaction: one bad insert must not undo
		// the events already created, nor stop the rest of the run.
		var p placement
		p, err = createEvent(ctx, db, run, c)
		if !p.created {
			existing = p.event
		}
		possible, plan = p.possible, p.sync
	} else {
		existing, possible, err = findMatch(ctx, db, run.src, c.Record)
		if err == nil && existing != nil && !isRemoved(*existing) {
			plan, err = planFor(ctx, db, *existing, c) // dry run: report what would happen
		}
	}
	if existing == nil {
		rec.PossibleMatch = possible
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		rec.Outcome, rec.Reason = OutcomeFailed, fmt.Sprintf("could not create event: %v", err)
	case existing != nil && isRemoved(*existing):
		rec.Outcome, rec.Reason = OutcomeSkipped, "previously imported, then rejected or removed by an admin (not re-created)"
	case existing != nil:
		describeSync(rec, plan)
	}
	return nil
}

// describeSync turns a sync plan into the record's outcome. Updated wins over
// conflict when both happen, because something was written; the conflicting
// fields are still listed.
func describeSync(rec *RecordReport, plan syncPlan) {
	rec.UpdatedFields, rec.ConflictFields = plan.changeNames(), plan.conflictNames()
	switch {
	case len(plan.Changes) > 0:
		rec.Outcome = OutcomeUpdated
		rec.Reason = "updated from the source: " + strings.Join(rec.UpdatedFields, ", ")
		if len(plan.Conflicts) > 0 {
			rec.Reason += "; conflicts kept for review: " + strings.Join(rec.ConflictFields, ", ")
		}
	case len(plan.Conflicts) > 0:
		rec.Outcome = OutcomeConflict
		rec.Reason = "changed upstream and by an admin, the admin's value is kept: " + strings.Join(rec.ConflictFields, ", ")
	default:
		rec.Outcome, rec.Reason = OutcomeUnchanged, "already imported, nothing to sync"
	}
}
