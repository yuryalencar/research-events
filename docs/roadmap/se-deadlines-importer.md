# SE Deadlines Importer Roadmap

## Status

Product decisions resolved in a grilling session (2026-12-01); see
[Resolved Decisions](#resolved-decisions). Vocabulary follows `GLOSSARY.md`
(**Event**, **Topic**, **Source**, **Imported event**, **Official website**).
Next: the formal backend spec and TDD plan. Where a section below still says
"proposed", the Resolved Decisions table wins.

## Goal

Build an idempotent Go importer for the conference dataset maintained at
<https://github.com/se-deadlines/se-deadlines.github.io>.

For every import run, the application will clone the upstream project into a
temporary directory, parse `_data/conferences.yml`, normalize and enrich its
records, and persist compatible events and deadlines in ReSEARCH Events. Later
runs must detect existing imported records and synchronize changes instead of
creating duplicates.

The importer must preserve the project's existing rules:

- Event and deadline changes are audited.
- Deadlines are immutable: a changed deadline creates a replacement and
  deactivates the old row.
- Imports are repeatable and safe to resume.
- Ambiguous source data is reported for human review rather than guessed.
- A dry run shows intended changes without modifying the database.

## Current Compatibility Assessment

The upstream dataset is partially compatible with the current database, but
records cannot be inserted directly.

Fields that map directly or with simple conversion:

| Upstream | ReSEARCH Events | Adaptation |
|---|---|---|
| `name` | `events.name` | Direct mapping |
| `year` | `events.year` | Validate against the parsed start date |
| `link` | `events.website_url` | Direct mapping |
| Deadline date/time | `deadlines.date`, `deadlines.time` | Split the timestamp |
| AoE deadline convention | `deadlines.timezone` | Store `AoE` |

Fields requiring normalization or enrichment:

| Upstream | ReSEARCH Events | Problem |
|---|---|---|
| `date` | `start_date`, `end_date` | Source is free-form text |
| `place` | `city`, `country` | Source is free-form and sometimes incomplete |
| No coordinates | `latitude`, `longitude` | Coordinates are mandatory locally |
| No slug | `slug` | Must be generated with collision handling |
| No topic | `topics` | Each Source declares the Topics for its events (se-deadlines: Software Engineering) |
| No tier | `tier` | Default to `unranked` |
| No contributor | `created_by_id` | Use a dedicated importer system user |
| Deadline meaning | `deadlines.type` | Default to `paper`, description "Submission deadline" |

Fields that cannot currently be preserved (Day 7 adds the first two):

- Upstream `description` (the long official name) → new `events.full_name`.
- Upstream `note` → new `events.note` (short plain text, max 500 characters).
- Venue and track tags: not stored. Venue tag `CO` filters to conferences;
  track tags are kept only in provenance. Neither becomes a Topic.
- Import provenance: there is no source record identity or synchronization
  metadata.
- Journal, workshop and online-only entries: out of scope for now (skipped
  and reported).

## Proposed Source Acquisition

Each run should:

1. Create a unique temporary directory using the operating system's temporary
   directory mechanism.
2. Shallow-clone the default branch of the upstream repository.
3. Record the resolved commit SHA.
4. Read `_data/conferences.yml` and `_data/types.yml`.
5. Perform parsing, validation, normalization, enrichment, and persistence.
6. Remove the temporary clone when the command finishes, including after an
   error when possible.

The source repository URL and branch should be configurable, which allows tests
to use a local fixture repository without network access.

If an upstream record disappears, the importer should not delete the local
event automatically. It should mark the source record as missing and include it
in the import report for administrator review.

## Proposed Source Identity and Provenance

The upstream dataset does not provide a stable record ID. A generated identity
is therefore required.

Initial source key proposal:

```text
sha256(normalized name + year + canonical URL)
```

Because all three values can change, matching should occur in stages:

1. Exact stored source key.
2. Exact canonical URL match within the same source.
3. Exact normalized name and year match.
4. Possible fuzzy match reported for manual review; never update automatically.

The importer should store enough provenance to synchronize safely:

- Source name and repository URL.
- Source key.
- Upstream commit SHA.
- Original source payload or its checksum.
- First-imported and last-synchronized timestamps.
- Last-seen upstream timestamp.
- Synchronization state such as active, missing, invalid, or needs review.
- Link to the local event when one has been created or matched.

Potential manually submitted duplicates must be reported. They must not be
linked to an upstream record or overwritten without administrator approval.

## Proposed Ownership and Update Rules

Imported fields and community-maintained fields need explicit ownership so a
sync does not erase reviewed local corrections.

Proposed rules:

- Record the upstream payload independently from the local event.
- On first import, populate all safe mapped fields from upstream.
- On later imports, compare the previous upstream snapshot with the new one.
- Automatically update a local field only if it has not been changed locally
  since the previous synchronization.
- If both upstream and a local user changed the same field, record a conflict
  for administrator review.
- Never overwrite community-maintained coordinates with a lower-confidence
  geocoding result.
- Every applied change writes an AuditLog entry.
- Use a dedicated system user, such as
  `se-deadlines-importer@system.local`, as the audit actor.

Clean records are published automatically as `approved` and carry an
"imported" marker (see ADR 0001). Records failing any clean check are created
as `pending` with the review reason. A record is clean when all hold: dates
parsed without guessing and the parsed year matches the source year; location
resolved with city-level confidence or better; valid http(s) website URL; no
suspected duplicate; at least one valid deadline.

## Coordinate and Location Enrichment

### Normalization pipeline

1. Trim whitespace and normalize punctuation.
2. Split known place forms into city, optional region, and country.
3. Normalize country names to a consistent representation.
4. Check a local location cache using the normalized place.
5. Query a geocoding provider only on a cache miss.
6. Store the result, provider metadata, and confidence.
7. Route ambiguous or low-confidence results to manual review.

Examples:

- `Dublin, Ireland` becomes city `Dublin`, country `Ireland`.
- `Oakland, California, United States` becomes city `Oakland`, region
  `California`, country `United States`.
- `Rio de Janeiro` is ambiguous in the source representation. A provider may
  infer Brazil, but the importer must record that inference and its confidence.

### Geocoding abstraction

Use a provider-neutral interface so the importer is not coupled to one vendor.
Nominatim is the proposed first implementation.

The interface should support:

- A normalized query containing city, region, and country.
- Latitude and longitude.
- Provider name and provider result ID.
- Confidence or match quality.
- Provider-normalized city, region, and country.
- Raw response metadata needed for diagnostics, without sensitive data.

Nominatim-specific behavior must respect its rate limit and usage policy. Calls
should be serialized or throttled, identify the application with an appropriate
User-Agent, retry only transient errors with backoff, and rely on the local
cache to avoid repeated queries.

Provider failures must not abort the entire import. The record remains staged
with a failure reason and can be resumed later.

## Event Date Adaptation

The source stores event dates as free-form strings. The parser should recognize
formats incrementally, including:

- `October 5, 2026`
- `April 25 - May 1, 2027`
- `July 5 - 9, 2026`
- Values with suffixes such as `with ICSE 2026` or `co-located with FSE`

Rules:

- A single date maps to identical start and end dates.
- A range maps to separate start and end dates.
- If the first part omits a month, inherit the end date's month.
- If the first part omits a year, inherit the explicit year.
- Remove only recognized contextual suffixes; preserve the original text in
  provenance.
- Never fabricate a date for `TBD`, a missing date, or an unrecognized format.
- Compare the parsed start year with the upstream `year` and report conflicts.
- Prefer the parsed start year for the local `events.year` only after the
  conflict policy is approved.

Records without a usable event date remain staged and are not inserted into the
current `events` table.

## Scope: Conferences Only

Only rows tagged `CO` (conference) are imported. Journal (`JO`) and workshop
(`WO`) rows are skipped and counted in the report as out of scope. Online-only
conferences stay staged and off the globe; hybrid ones use their physical
venue. Journals, if ever added, get their own structure rather than nullable
event locations.

## Full Name, Summary, Note and Topics

- `events.full_name`: the upstream `description`, imported.
- `events.summary`: optional, max 280 characters, written by us; never copied
  from upstream. Imported events have none until someone writes one.
- `events.note`: the upstream `note`, imported; protected once an admin edits it.
- **Topics** replace the single `domain` string: an admin-managed list joined
  to events many-to-many. Existing `computer_science` events migrate to a
  "Computer Science" Topic. Each Source declares the Topics its events get.
- Upstream track and venue tags never become Topics.

## Deadline Adaptation and Synchronization

For each upstream deadline:

- Parse `YYYY-MM-DD HH:MM` into local date and time fields.
- Store timezone as `AoE` according to the upstream convention.
- Preserve source order in provenance.
- Use `type=other` unless the source provides enough unambiguous information to
  select abstract, paper, notification, or camera-ready.
- Use a meaningful fallback description such as `Submission deadline`.
- Treat `TBA` and rolling `%y`/`%Y` templates as staged values until explicit
  product behavior is approved.

On synchronization:

- An unchanged deadline remains unchanged.
- A changed deadline uses the existing supersede workflow: insert a new active
  row and deactivate the old row.
- A newly added upstream deadline creates a new active deadline.
- A removed upstream deadline is marked inactive with an audit record; it is
  never physically deleted.
- Ambiguous matching among multiple deadlines must be reported rather than
  resolved by position alone.

## Slugs and Duplicate Handling

Generate a slug from the normalized conference name and event year. If that
slug conflicts, add a stable short suffix derived from the source key.

Duplicate detection should report:

- Exact source-key matches.
- Exact canonical-URL matches.
- Exact normalized name/year matches.
- Same name/year with different URLs.
- Likely matches against manually submitted events.

Automatic merging is allowed only for an existing record already linked to the
same upstream source identity. Every other possible duplicate requires review.

## Import Command

Proposed command:

```bash
cd backend
go run ./cmd/import-se-deadlines --dry-run
go run ./cmd/import-se-deadlines --apply
go run ./cmd/import-se-deadlines --apply --resume <run-id>
```

Initial modes:

- `--dry-run`: clone, parse, normalize, enrich from cache where possible, and
  report changes without database writes or paid/external geocoding unless
  explicitly enabled.
- `--apply`: persist staging results and apply safe creates/updates.
- `--resume`: continue an interrupted run without repeating completed records.

An HTTP endpoint is intentionally out of scope for the first version. A local
or scheduled CLI reduces authentication and operational risk.

## Transactions, Idempotency, and Recovery

- Create an import-run record before processing source records.
- Process each conference in its own database transaction so one invalid record
  does not roll back the entire dataset.
- Store per-record status and error details.
- Use source keys and checksums to make rerunning the same commit idempotent.
- A second run of the same unchanged commit must produce zero event/deadline
  mutations.
- Retry transient clone, geocoder, and database failures with bounded backoff.
- Do not retry deterministic YAML, validation, or parsing errors automatically.
- Support continuation from the last safely completed record.
- Preserve the original payload or checksum for diagnostics and conflict
  detection.

## Import Report

Every run should produce a human-readable and machine-readable summary:

- Upstream repository and commit SHA.
- Run ID, start/end time, and execution mode.
- Total records discovered.
- Created, updated, unchanged, skipped, missing, and failed counts.
- Records awaiting location, date, duplicate, or conflict review.
- Deadlines added, superseded, deactivated, and unchanged.
- Geocoder cache hits, provider calls, ambiguous results, and failures.
- Warnings for year/date mismatches and unknown tags.

The command should return a non-zero exit status for source-wide or
infrastructure failures. Individual invalid records should be reported but
should not necessarily fail the entire run.

## Security and Operational Requirements

- Never execute scripts or code from the cloned repository.
- Read only the expected data files.
- Clone into a unique, bounded temporary directory.
- Set clone and geocoding timeouts.
- Limit YAML input size and record counts to prevent accidental resource
  exhaustion.
- Validate URLs and all parsed values before persistence.
- Do not log database credentials or geocoder secrets.
- Follow the upstream repository's license and attribution requirements. The
  current repository does not visibly include a license file, so redistribution
  permission must be clarified before production import.

## Development Phases

Each development phase below should become one or more independently approved
Red-Green-Refactor cycles in the formal implementation plan. The scope is
intentionally small enough to complete incrementally over multiple days.

### Day 1 — Source acquisition

- Define the source-fetcher interface.
- Implement safe shallow clone into a temporary directory.
- Resolve and record the commit SHA.
- Guarantee cleanup.
- Add tests using a local Git fixture.

Deliverable: the command can acquire a source snapshot without parsing it.

### Day 2 — YAML parsing

- Define raw upstream conference and tag types.
- Parse `conferences.yml` and `types.yml`.
- Validate required source fields.
- Retain raw values for diagnostics.
- Report YAML and structural errors.

Deliverable: a typed, validated in-memory source dataset.

### Day 3 — Event-date parsing

- Implement pure parsers for single dates and date ranges.
- Handle recognized co-location suffixes.
- Detect `TBD`, missing, malformed, and year-conflicting values.
- Add table-driven tests from real upstream examples.

Deliverable: normalized start/end dates or an explicit review reason.

### Day 4 — Place normalization

- Parse common city/country and city/region/country forms.
- Normalize country aliases.
- Represent ambiguous and incomplete places explicitly.
- Add table-driven tests using real source values.

Deliverable: normalized location queries without external network calls.

### Day 5 — Coordinate provider and cache

- Define the provider-neutral geocoder interface.
- Add the location-cache model and repository.
- Implement Nominatim with throttling, identification, timeouts, and bounded
  retries.
- Define confidence thresholds and manual-review results.

Deliverable: repeatable coordinates with provider metadata and caching.

### Day 6 — Import staging and provenance schema

- Add import runs and per-source-record tables.
- Store source identity, checksum, commit, status, and local event link.
- Add conflict/review reason representation.
- Test migration constraints and repositories.

Deliverable: source records can be staged without creating public events.

### Day 7 — Event schema extensions

- Add `full_name`, `summary`, `note`, and the Topics tables (replacing `domain`,
  with data migration). No event kind, tag tables, or nullable location.
- Update models, validation, API responses, and frontend types as required.
- Preserve behavior for existing events.

Deliverable: the local model can represent upstream data without avoidable loss.


### Day 8 — New-event import

- Build normalized event values using pure service functions.
- Generate collision-safe slugs.
- Create or resolve the importer system user.
- Insert pending events transactionally.
- Write creation audit records.

Deliverable: valid staged records can create pending local events.

### Day 9 — Initial deadline import

- Convert timestamps to date, time, and AoE timezone.
- Apply safe deadline-type and description defaults.
- Insert deadlines and audit entries.
- Handle multiple and unsupported deadline values.

Deliverable: newly imported events include their compatible deadlines.

### Day 10 — Existing-record synchronization

- Match exact source identities.
- Compare previous source snapshots to new snapshots.
- Detect local-versus-upstream field conflicts.
- Apply only safe importer-owned updates.
- Write field-level audit diffs.

Deliverable: changed upstream events update safely and unchanged runs are
idempotent.

### Day 11 — Immutable deadline synchronization

- Match existing imported deadlines.
- Add new deadlines.
- Supersede changed deadlines.
- Deactivate removed deadlines without deletion.
- Report ambiguous deadline matches.

Deliverable: upstream deadline changes preserve complete local history.

### Day 12 — Duplicate and manual-review workflow

- Detect likely matches with manually submitted events.
- Record date, location, tag, and ownership conflicts.
- Provide a review report or administrative integration contract.
- Prevent automatic merges outside exact linked source identities.

Deliverable: ambiguous records are actionable and never silently merged.

### Day 13 — CLI orchestration and reporting

- Connect acquisition, parsing, staging, enrichment, and persistence.
- Implement dry-run, apply, and resume modes.
- Add text and JSON reports.
- Define meaningful process exit codes.

Deliverable: an operator can run and inspect a complete import safely.

### Day 14 — End-to-end verification and operations

- Run integration tests against a test PostgreSQL database and fixture Git
  repository.
- Verify rerun idempotency.
- Verify recovery from partial failure.
- Test representative malformed and ambiguous records.
- Document local execution, scheduled execution, geocoder policy, monitoring,
  and rollback procedures.

Deliverable: the importer is ready for a controlled first production dry run.

## Resolved Decisions

| # | Decision |
|---|---|
| 1 | Clean records auto-approve with an "imported" marker; others stay pending (ADR 0001) |
| 2 | A changed upstream URL is re-matched by name and year only after admin approval |
| 3 | Fields changed by a human are protected; a differing upstream value becomes a conflict |
| 4 | Nominatim is the first geocoder, behind a provider-neutral interface, cached |
| 5 | City-level precision or better is confident; coarser goes to review |
| 6 | Journals, workshops and online-only events are out of scope for now |
| 7 | Add `full_name`, `summary`, `note` and Topics; no tag tables, no event kind |
| 8 | Source tags never become Topics; each Source declares its Topics |
| 9 | Unlabelled upstream deadlines default to type `paper`, "Submission deadline" |
| 10 | A record missing upstream stays visible and is flagged for admin review |
| 11 | One non-login system user per Source, owned by the project owner |
| 12 | Written upstream permission gates the first production import; imported events show attribution; development is not blocked |
| 13 | No further edge cases raised |

Also decided: imported **Tier** is `unranked`; manual events are never
auto-merged with imported ones (duplicates are reported and the imported row
waits in review); the importer runs as a daily scheduled CLI, can be run by
hand, and stores each run's report for admins; one upstream row becomes one
Event.

## Future Work

- "Events near me" discovery
- Grouping rows into Tracks under one Event
- Journals as a separate structure
- Showing online-only events
- A ranking Source that fills Tier
- More Topics (security, modelling, ...)
- A routine that fills locations the importer could not resolve confidently

## Next Step

Convert this roadmap into the formal backend spec under `specs/backend/`, run
the five-gate spec approval checklist, and obtain explicit `spec approved`
confirmation before implementation planning or production code begins.
