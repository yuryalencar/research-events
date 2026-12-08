# Agent Environment Roadmap

## Status

Findings from the `/retro` run after ticket #2 (Topics replace Domain,
2026-12-01). These change the repo's environment, not product behaviour, so
they live outside the SE Deadlines Importer roadmap. Ordered by severity.

## Tasks

### 1. Keep development away from production data

- [ ] Point `backend/.env` `DATABASE_URL` at local Postgres (`localhost:5432`).
- [ ] Move the Neon production URL out of the repo directory.
- [ ] Rotate the Neon credential if the file was ever shared.
- [ ] Make `cmd/api` refuse a non-local `DATABASE_URL` when `ENV=development`,
  with a test.

Done when `go run ./cmd/api` and `make migrate-up` cannot reach production.

### 2. Add a guardrail

- [ ] Add CI running `go vet ./...`, `go test ./...` (Postgres 16 service
  container), `pnpm typecheck` and `pnpm vitest run`.
- [ ] Fix the 20 existing `pnpm lint` errors, or record a baseline that fails
  only on new errors.
- [ ] Add a pre-commit hook (`/setup-pre-commit`) running typecheck and tests.
- [ ] Add a check that every `internal/service/` function carries an `// FP:`
  comment.
- [ ] Add a check that the four locale files have identical keys.

Done when a failing commit gate blocks the merge.

### 3. Shrink `CLAUDE.md` (1,223 lines)

- [ ] Keep stack, commands, architecture rules and pointers in `CLAUDE.md`.
- [ ] Move file templates, spec formats and the release protocol into `docs/`
  behind one-line pointers.
- [ ] Remove or supersede the Pair Programming phase gates (the skill flow
  `/implement`, `/tdd`, `/code-review` replaced them).
- [x] Fix the stale Fly.io lines (deploy is Render, with Neon and Vercel).

Done when `CLAUDE.md` is short enough to read in one pass.

### 4. Add `CODING_STANDARDS.md` for the reviewer

- [ ] Write the judgement-call rules: FP comments with explanation, shared
  constants live in `lib/constants.ts`, no duplicated magic numbers, i18n key
  parity.
- [ ] Point `/code-review` at it.

Done when `/code-review` reads this file, not `CLAUDE.md`.

### 5. Catch stale docs after a rename

- [ ] Add a step to the implementation flow: grep `specs/`, `docs/` and
  `CLAUDE.md` for the renamed term.

Done when a rename leaves no reference in specs, curl files or docs.

### 6. Document local setup

- [ ] Write a "local setup" doc covering: Docker must be running,
  `TEST_DATABASE_URL` for host runs (default `host.orb.internal` only works in
  the OrbStack VM), reinstalling `node_modules` per platform.
- [ ] Or change the test DB default to `localhost:5433` to match the Makefile.
- [ ] Point `CLAUDE.md` at the doc.

### 7. Small fixes

- [ ] Commit the `chmod +x` on `.claude/hooks/block-dangerous-git.sh`.
- [ ] Add a check that the hook is executable.
- [ ] Fix `TestUserRepository_LockAccount_SetsLockedAt` to compare against the
  database clock (`NOW()`), not the host clock.
