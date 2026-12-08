# Deprecated CLAUDE.md sections (backup)

Backup of process sections removed from `CLAUDE.md` because this workflow is now driven by skills (`/implement`, `/tdd`, `/code-review`). Copied verbatim from `CLAUDE.md` as of 2026-12-04. Nothing was deleted from `CLAUDE.md` when this file was created.

Sections backed up:
- TDD Practices
- Spec-Driven Development
- Pair Programming Workflow

---

## TDD Practices

This project follows **strict Red-Green-Refactor TDD**. No production code is written before a failing test exists for it.

### The cycle — always in this order
1. **Red** — write a failing test that describes the behaviour you want
2. **Green** — write the minimum production code to make it pass
3. **Refactor** — clean up without changing behaviour; tests must stay green

Never skip step 1. If you are about to write production code without a failing test, stop and write the test first.

---

### Go — libraries and rules

**Libraries:** `testing` stdlib + `github.com/stretchr/testify` (assert/require) + `go.uber.org/mock/gomock` (generated mocks)

**Mock generation**
- Every repository interface must have a generated mock: `mockgen -source=internal/repository/event.go -destination=internal/repository/mocks/mock_event.go`
- Mocks live in `internal/repository/mocks/` and `internal/service/mocks/`
- Never hand-write mocks — always regenerate with `make generate-mocks` after an interface changes
- Run `make generate-mocks` before writing any service or handler test

**Test file structure**
- Tests live alongside source: `event_service.go` → `event_service_test.go`
- Use table-driven tests with `t.Run()` for all non-trivial cases
- Use `require` (stops on failure) for setup/preconditions; `assert` (continues) for multiple assertions in the same case
- Test names describe behaviour, not implementation: `TestEventService_Submit_CreatesContributorWhenEmailNotFound`, not `TestSubmit`

**What to test per layer**

| Layer | Tool | What to test |
|---|---|---|
| `repository/` | Real DB via `dockertest` or test Postgres | Queries return correct rows; constraints enforced |
| `service/` | gomock for repository mocks | Business logic, edge cases, error paths |
| `handler/` | `net/http/httptest` + gomock for service mocks | HTTP status codes, request parsing, response envelope |
| `middleware/` | `net/http/httptest` | JWT validation, CORS headers, rate-limit rejection |

**Required test cases per feature** — every new feature must cover:
- Happy path
- Input validation failure
- Not found / empty result
- Unauthorized / forbidden (where auth applies)
- AuditLog is written (assert the mock was called with the correct args)
- Service functions are pure — test the same input twice and assert identical output (no hidden state)

---

### Frontend — Vitest

**Scope:** logic and hooks only — no component rendering tests (no React Testing Library)

**What to test:**
- Custom hooks (`useFilters`, `useGlobeState`, `useEvents`) — test state transitions and return values
- `lib/api.ts` — mock `fetch` and assert correct URLs, headers, error handling
- Pure utility functions in `lib/utils.ts`
- `as const` enum helpers and type guards in `src/types/`

**What NOT to test with Vitest:**
- Component rendering or DOM structure — these are covered by Playwright E2E
- Next.js routing or middleware — test those with Playwright

**Test file location:** colocated — `useFilters.ts` → `useFilters.test.ts`

**Naming:** same behaviour-first convention — `it('returns only active deadlines for the current year')`

---

### Commit gate

Before every commit all of the following must pass with zero failures:
```bash
go test ./...        # all Go unit tests
go vet ./...         # static analysis
pnpm typecheck       # tsc --noEmit
pnpm test            # Vitest
```

---

## Spec-Driven Development

Every feature starts with a spec. No feature enters the pair programming workflow without an approved spec file in `specs/`. Bugs are exempt from this rule.

### Directory structure

```
specs/
├── backend/          # One YAML file per backend endpoint or domain operation
│   └── auth-login.yaml
└── frontend/         # One Markdown file per frontend feature
    └── event-export.md
```

### Spec naming

| Type | Convention | Example |
|---|---|---|
| Backend spec | `kebab-resource-action.yaml` | `auth-login.yaml`, `events-submit.yaml` |
| Frontend spec | `kebab-feature-name.md` | `event-export.md`, `globe-filters.md` |

---

### Backend spec format (`specs/backend/*.yaml`)

```yaml
endpoint: POST /api/v1/auth/login

description: >
  Authenticates an admin or moderator and returns a JWT stored in an HTTP-only cookie.

request:
  body:
    email: string (required)
    password: string (required)

responses:
  200:
    description: Authentication successful
    body:
      token: string
      expires_in: 3600
  400:
    description: Missing or empty fields
    body:
      error:
        code: VALIDATION_ERROR
        message: "email and password are required"
  401:
    description: Invalid credentials
    body:
      error:
        code: INVALID_CREDENTIALS
        message: "invalid credentials"
    note: >
      Always return 401 for both wrong password AND non-existent email.
      Never reveal whether the email exists in the system.

rules:
  - Passwords hashed with bcrypt at cost 12 — never store plaintext
  - JWT stored in HTTP-only cookie only — never returned in response body
  - Rate-limit to 10 attempts per IP per minute

permissions:
  - Public endpoint — no authentication required to attempt login
  - Only users with role admin or moderator can successfully authenticate

border_cases:
  - Empty email field → 400
  - Empty password field → 400
  - Valid email format but not in DB → 401 (same response as wrong password)
  - Correct email, wrong password → 401
  - Correct credentials but role = contributor → 401 (contributors cannot log in yet)
  - Malformed JSON body → 400

definition_of_done:
  - Returns 200 + cookie on valid admin credentials
  - Returns 401 for wrong password (no information about email existence)
  - Returns 401 for non-existent email (same response shape as wrong password)
  - Returns 401 for contributor role attempting login
  - Returns 400 for missing fields
  - bcrypt cost is 12 (verified in test)
  - JWT is in HTTP-only cookie, not in response body
  - All border cases above have a corresponding test case
```

---

### Frontend spec format (`specs/frontend/*.md`)

```markdown
# Event Export

## Description
Allows admins to export event data for a selected period as a CSV file delivered via email.

## Behaviour
- Only admin role can trigger an export
- Export is asynchronous — returns 202 + jobId immediately, email sent when complete
- Email contains a download link that expires in 24 hours

## Rules
- Maximum 1 active export per admin at a time — reject if one is already running
- If no events match the selected period → export file contains headers only, no data rows
- Results over 50 000 rows are paginated into files of 10 000 rows each
- Export link expires after 24 hours — expired links return 410 Gone

## Permissions
- `admin` role only — moderators and contributors cannot trigger exports

## Error cases
| Scenario | Expected behaviour |
|---|---|
| Export already in progress | 409 Conflict + message |
| No data in selected period | 202 + empty file (headers only) |
| Expired download link | 410 Gone |
| Unauthenticated request | 401 |
| Moderator attempts export | 403 Forbidden |

## Border / corner cases
- What if the admin logs out mid-export? → job continues, email still sent
- What if the email fails to send? → job marked failed, admin can retry from UI
- What if >50k rows AND only 1 active export allowed? → pagination happens transparently

## Definition of done
- [ ] 202 + jobId returned immediately on valid export request
- [ ] Email with download link sent on completion
- [ ] Link expires after exactly 24 hours
- [ ] Second export attempt while first is running → 409
- [ ] Empty period → file with headers only, no error
- [ ] 50 001 rows → two files generated (50 000 + 1)
- [ ] All error cases in the table above have a test
- [ ] Moderator request → 403 (tested)
```

---

### Spec approval checklist

Before a spec is approved and the workflow moves to Phase 1, Claude must verify all five gates:

1. **Permissions mapped** — every role that can and cannot perform this action is explicit
2. **All error cases mapped** — every non-happy-path has a defined HTTP status + response shape
3. **Business rules approved** — the human has explicitly confirmed all rules (e.g. bcrypt cost, expiry time, limits)
4. **Definition of done is checkable** — every item in DoD is a concrete, verifiable statement (not "works correctly")
5. **Border/corner cases reviewed** — Claude must explicitly ask: *"Are there any edge cases not covered here?"* before approving

If any gate fails, Claude revises the spec and presents it again. Claude must not proceed to Phase 1 until all five gates pass and the human says **"spec approved"**.

After the human approves the spec, Claude immediately generates the corresponding `*.curl.sh` file alongside the spec:

```bash
# specs/backend/auth-login.curl.sh
#!/bin/bash
# Auth: Login
# Spec: specs/backend/auth-login.yaml

BASE_URL="${BASE_URL:-http://localhost:8080}"

# 200 — successful login
curl -s -X POST "$BASE_URL/api/v1/auth/login" \
  -H "Content-Type: application/json" \
  -d '{"email":"admin@example.com","password":"secret"}' | jq .

# 400 — missing fields
curl -s -X POST "$BASE_URL/api/v1/auth/login" \
  -H "Content-Type: application/json" \
  -d '{"email":""}' | jq .

# 401 — wrong password
curl -s -X POST "$BASE_URL/api/v1/auth/login" \
  -H "Content-Type: application/json" \
  -d '{"email":"admin@example.com","password":"wrong"}' | jq .

# 401 — non-existent email (same response — never reveals existence)
curl -s -X POST "$BASE_URL/api/v1/auth/login" \
  -H "Content-Type: application/json" \
  -d '{"email":"ghost@example.com","password":"secret"}' | jq .
```

Rules for curl files:
- One curl per response code defined in the spec — every case covered, not just the happy path
- `BASE_URL` defaults to `localhost:8080`, overridable via env var
- Pipe through `jq .` for readable output
- Comment above each curl states the expected HTTP status and scenario
- Frontend uses these files as the integration contract reference

---

---

## Pair Programming Workflow

This is the mandatory process for every feature. Bugs skip Phase 0 (Spec) and start at Phase 1 (Discovery). Claude is the coding partner — the human drives intent and approval, Claude drives implementation.

```
Feature: Phase 0 → 1 → 2 → 3 → 4 → 5 → 6
Bug fix:           Phase 1 → 2 → 3 → 4 → 5 → 6
```

---

### Phase 0 — Spec (features only)

When the human names a feature to build, Claude interviews them to write the spec together. Claude asks all necessary questions in a single message — covering behaviour, rules, permissions, error cases, and definition of done — then drafts the spec file.

The spec interview covers:
- What does this feature do and who uses it?
- What are the inputs and outputs?
- What roles can access this? What roles are explicitly blocked?
- What are the business rules and constraints?
- What happens in every error scenario?
- What border/corner cases exist?
- What does "done" look like — concretely and verifiably?

After drafting, Claude runs the **spec approval checklist** (see Spec-Driven Development section). Once all five gates pass, Claude writes the spec file to `specs/backend/` or `specs/frontend/` and asks: **"Spec written. Do you approve it so we can move to Phase 1?"**

Do not proceed until the human says **"spec approved"** or equivalent.

---

### Phase 1 — Discovery

Claude asks any remaining implementation questions not answered by the spec — focusing on:
- Which existing files, services, or models does this touch?
- Are there any dependencies or constraints not captured in the spec?
- Any implementation preferences for this specific feature?

Do not ask questions already answered in the spec. Do not ask questions one at a time.

---

### Phase 2 — Plan (requires human approval before proceeding)

Claude produces a written plan containing:

1. **Interfaces and signatures** — every function, method, and type that will be created or changed, with full signatures (no implementation yet)
2. **Test list** — every test case derived directly from the spec's error cases, border cases, and definition of done, named using the behaviour-first convention, grouped by layer
3. **File list** — every file that will be created or modified
4. **Cycle breakdown** — the sequence of Red-Green-Refactor cycles, one per logical unit

Claude asks: **"Does this plan look correct? Should I proceed to Phase 3?"**

Do not write any code until the human approves.

---

### Phase 3 — Red (failing tests first)

For each unit in the approved plan, in order:

1. Write the test file — test cases must trace directly to spec items (reference the spec rule or DoD item in the test name or comment)
2. Show the actual output of running the tests — they must all fail
3. Ask: **"Tests are red. Should I proceed to Green?"**

Do not write production code during this phase.

---

### Phase 4 — Green (minimum production code)

For each unit, in order:

1. Write the minimum production code to make the tests pass
2. Show the actual output of running the tests — they must all pass
3. Ask: **"Tests are green. Should I proceed to Refactor?"**

---

### Phase 5 — Refactor

1. Clean up: naming, structure, duplication — no behaviour changes
2. Run the tests again — must still be green
3. Show a brief summary of what was refactored and why
4. Ask: **"Refactor done. Move to the next unit or is this feature complete?"**

---

### Phase 6 — Documentation (requires human approval)

After Phase 5 is complete, Claude asks:
**"Feature is done. Should I write the docs? (Phase 6)"**

The human may decline if the feature is too trivial.

**Bug fix** → add a `bug_fix:` section to the relevant spec file, or create a new spec if none exists:
- Symptom + root cause + fix + how to verify + curl that proves it's fixed

**AI session** → `ai-sessions/YYYY-MM-DD-session-title.md`:
- Goal + decisions made + state at end + context to restore

After any session summary, update `README.md` index with a one-line entry.

Note: all feature contracts live in the spec files — no separate `docs/` folders exist.

---

### Hard rules

- **Never skip a phase.** Features: 0 → 1 → 2 → 3 → 4 → 5 → 6. Bugs: 1 → 2 → 3 → 4 → 5 → 6.
- **No code without an approved spec** — for features. Bugs are exempt.
- **Test cases must trace to spec** — every test references the spec rule, error case, or DoD item it covers.
- **Never bundle units** — each function or method gets its own Red-Green-Refactor cycle.
- **Always show actual test output** — never claim tests pass or fail without showing it.
- **One approval per phase transition** — never move forward without an explicit "yes" or "proceed".
- **If new unknowns appear mid-phase** — stop, return to the appropriate earlier phase, resolve, then continue.
- **FP rule** — every `internal/service/` function gets an `// FP:` comment with inline explanation.

