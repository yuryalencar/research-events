# Operations: the event importer

The importer (`backend/cmd/import`) reads the se-deadlines Source and creates or
syncs Events. It is a CLI, never an HTTP endpoint. Production runs it daily as a
Render Cron Job; maintainers can also run it by hand.

## Running it

| Goal | Command (from `backend/`) |
|---|---|
| Dry run (default, writes no Events) | `DATABASE_URL=<test db> go run ./cmd/import` |
| Apply | `... go run ./cmd/import -apply` |
| Allow geocoder calls on cache misses | add `-geocode` |
| Resume an interrupted apply run | `-apply -resume <run id>` |
| Machine-readable report | add `-json` |

**Local runs use the test database only** (`postgres://postgres:postgres@localhost:5433/research_events_test?sslmode=disable`).
The CLI reads `DATABASE_URL` from the environment and deliberately ignores
`backend/.env`, which points at production. Use a local clone as `-repo <path>`
to avoid hitting GitHub.

Exit status: `0` success (individual bad records are reported, not fatal), `1`
whole-run failure (source unreachable, database down), `2` usage/configuration
error or the production gate below. Render marks a non-zero cron run as failed.

## Scheduling (Render)

`render.yaml` at the repo root declares one Cron Job, `research-events-importer`,
running `./bin/import -apply -geocode` daily at **05:00 UTC** (Render cron
schedules are UTC). The API web service is not part of the blueprint.

Setup, once:
1. In Render: **New → Blueprint**, pick this repo; it creates the cron job.
2. Set the secrets marked `sync: false`: `DATABASE_URL` (the same Neon database
   as the API) and `NOMINATIM_USER_AGENT`.
3. Do **not** add `IMPORT_PERMISSION_REF` until permission is recorded (next section).
   The blueprint omits it on purpose: a placeholder value would open the gate.
4. Trigger a manual run from the dashboard to verify (see Monitoring).

The cron build needs `git` at run time (the importer clones the Source). Render's
native runtimes include it; if a run fails with `git clone` "executable not
found", switch the job to a Docker runtime that installs git.

## Production permission gate

se-deadlines declares no license, so we need its maintainers' **written permission**
before the first production import. The CLI enforces this:

- `ENV=production` + `-apply` + empty `IMPORT_PERMISSION_REF` → refuses, exit `2`.
- Dry runs are never blocked, and neither is any non-production environment.
  The gate keys off `ENV`; if `ENV` is unset it counts as development, so always
  set `ENV=production` on any production-pointing job (the blueprint does).

To record permission: get it in writing (issue comment or email from the
maintainers), store the link or note somewhere durable (for example a comment on
issue #1), then add `IMPORT_PERMISSION_REF` with that link to the cron job in the Render dashboard. Until
then the scheduled job exits `2` each day, which is expected.

Imported Events always show attribution ("Data from se-deadlines", linking to the
Source) on the event page.

## Geocoder policy

Nominatim (public instance) is the first provider. Its usage policy applies:
at most 1 request per second (the client is throttled), a real `User-Agent`
identifying the app with a contact (`NOMINATIM_USER_AGENT`), no bulk abuse.
Results are cached by normalised place: found answers never expire, "not found"
answers expire after 30 days, ambiguous answers and transient failures are never
cached. Daily runs therefore only geocode new places. A provider outage stages
the affected records for review and the run continues. If we outgrow the public
instance, implement another `Geocoder`; nothing else changes.

## Monitoring

- **Run report:** admins read each run's stored report on the import runs screen
  (`/manage`, import runs). Check counts for failed records, held records and
  geocoder failures.
- **Render:** the cron job's run history shows failed (non-zero exit) runs and
  logs; enable failure notifications on the job.
- **Healthy run:** an unchanged upstream commit changes nothing (zero created and
  updated). A run that discovers far fewer records than usual deserves a look.

## Rollback

Nothing is deleted automatically, so rollback is deliberate:

1. **Stop further imports:** suspend the cron job in Render, or unset
   `IMPORT_PERMISSION_REF` (the gate then refuses applies).
2. **Hide bad data:** in the admin review screens, reject or edit affected
   Events; every change is audited under the Source's system user.
3. **Last resort, restore the database** from a Neon point-in-time restore to
   before the run (note it also drops submissions made since).
4. Deadlines are immutable (superseded rows are only deactivated), so history
   of a bad run stays inspectable.
