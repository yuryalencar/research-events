# Operations: the event importer

The importer (`backend/cmd/import`) reads the se-deadlines Source and creates or
syncs Events. It is a CLI, never an HTTP endpoint. Production runs it daily as a
scheduled GitHub Actions workflow; maintainers can also run it by hand.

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
error or the production gate below. GitHub marks a non-zero run as failed.

## Scheduling (GitHub Actions)

`.github/workflows/import.yml` runs the importer daily at **05:00 UTC** and on
demand. It is free (no Render Cron Job needed). Scheduled runs use
`-apply -geocode`; the workflow runs with `ENV=production`.

**Run it by hand:** GitHub → Actions → *Import events* → **Run workflow**. Pick
`dry-run` (report only, the default) or `apply`, and whether to geocode. The report
is printed in the run's summary.

Setup, once, in GitHub → Settings → Environments → `Production` → Environment secrets
(the workflow job uses `environment: Production`):
1. `DATABASE_URL`: the Neon **direct** (non-pooled) connection string.
2. `NOMINATIM_USER_AGENT`: e.g. `research-events-importer/1.0 (contact: <maintainer email>)`.
3. Do **not** create `IMPORT_PERMISSION_REF` until permission is recorded (next section).

Until `IMPORT_PERMISSION_REF` exists, scheduled runs skip with a notice (they do not
fail), and a manual `apply` fails at the gate. A manual `dry-run` always works.

Good to know:
- Scheduled workflows only run from the default branch, and GitHub pauses them
  after 60 days without repository activity; re-enable under Actions if that happens.
- Runs are serialised (`concurrency: import`), and time out after 30 minutes. A
  cancelled or timed-out apply can be continued with `-apply -resume <run id>`.
- Run times can start several minutes late when GitHub is busy.

## Production permission gate

se-deadlines declares no license, so we need its maintainers' **written permission**
before the first production import. The CLI enforces this:

- `ENV=production` + `-apply` + empty `IMPORT_PERMISSION_REF` → refuses, exit `2`.
- Dry runs are never blocked, and neither is any non-production environment.
  The gate keys off `ENV`; if `ENV` is unset it counts as development, so always
  set `ENV=production` on any production-pointing job (the workflow does).

To record permission: get it in writing (issue comment or email from the
maintainers), store the link or note somewhere durable (for example a comment on
issue #1), then add it as the `IMPORT_PERMISSION_REF` repository secret. Until then scheduled runs
skip and manual applies are refused.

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
- **GitHub Actions:** the *Import events* run history shows failed (non-zero exit)
  runs and logs. GitHub emails the repository owner when a scheduled run fails.
- **Healthy run:** an unchanged upstream commit changes nothing (zero created and
  updated). A run that discovers far fewer records than usual deserves a look.

## Rollback

Nothing is deleted automatically, so rollback is deliberate:

1. **Stop further imports:** disable the *Import events* workflow in the Actions tab, or delete the
   `IMPORT_PERMISSION_REF` secret (the gate then refuses applies).
2. **Hide bad data:** in the admin review screens, reject or edit affected
   Events; every change is audited under the Source's system user.
3. **Last resort, restore the database** from a Neon point-in-time restore to
   before the run (note it also drops submissions made since).
4. Deadlines are immutable (superseded rows are only deactivated), so history
   of a bad run stays inspectable.
