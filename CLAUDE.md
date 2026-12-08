# ReSEARCH Events

A collaborative, open-source platform that aggregates research conferences and events in software engineering and computer science. Researchers can discover events on an interactive 3D globe, filter by year/location, and submit new events for admin review.

> **Learning project** — prioritize readable, idiomatic code. Explain WHY patterns are used, mention trade-offs when multiple approaches exist, and add short comments when introducing new Go concepts (goroutines, interfaces, channels).
> 
> **Functional programming goal** — the service layer follows functional programming principles (pure functions, immutability, no side effects). Every function written in `internal/service/` must have a `// FP: <concept>` comment above it naming the principle applied, and Claude must explain that concept the first time it appears in a session.

---

## Tech Stack

| Layer | Technology |
|---|---|
| Frontend | Next.js 15 (App Router), React 19, TypeScript 5, Tailwind CSS v4 |
| Globe / Map | Globe.gl (3D WebGL) + fallback 2D Leaflet map view |
| Location picker | Leaflet embedded in the submission form — submitter drops a pin to set lat/lng directly; no geocoding API needed |
| i18n | next-intl (App Router native, SSR-compatible) |
| Backend | Go 1.22+, `net/http` stdlib (no HTTP framework) |
| ORM | GORM v2 + Goose (migrations) |
| Database | PostgreSQL 16 |
| Auth | JWT (stateless) — admin/moderator only, stored in HTTP-only cookies |
| Deploy | Vercel (frontend) + Render (backend) + Neon (managed Postgres) |
| Monitoring | Sentry (error tracking + performance) — frontend and backend |
| Tracing | OpenTelemetry SDK for Go → exports traces to Sentry |
| Health check | Custom `GET /health` endpoint (built in Go — learning exercise) |
| Dev tools | pnpm, Docker Compose (local Postgres), Air (Go hot reload) |
| Go testing | `testing` stdlib + testify (assert/require) + gomock (generated mocks) |
| Frontend testing | Vitest (unit tests for logic and hooks only — no component rendering) |

---

## Project Structure

```
/
├── frontend/
│   ├── src/
│   │   ├── app/
│   │   │   └── [locale]/                  # next-intl locale segment (e.g. /en/, /pt/)
│   │   │       ├── layout.tsx
│   │   │       ├── page.tsx               # Globe homepage
│   │   │       ├── events/
│   │   │       │   ├── [id]/page.tsx      # Event detail (deadlines + audit trail)
│   │   │       │   └── submit/page.tsx    # Public submission form (with map picker)
│   │   │       └── admin/
│   │   │           └── review/page.tsx    # Admin review queue
│   │   ├── components/
│   │   │   ├── ui/                        # Primitives: Button, Input, Badge, Modal
│   │   │   ├── globe/                     # Globe.gl wrapper + pin logic
│   │   │   ├── map/                       # Leaflet location picker (submission form only)
│   │   │   ├── events/                    # EventCard, EventFilters, DeadlineList, AuditTrail
│   │   │   └── admin/                     # ReviewCard, ApproveButton
│   │   ├── lib/
│   │   │   ├── api.ts                     # Typed fetch client for Go backend
│   │   │   ├── constants.ts               # APP_VERSION and shared constants
│   │   │   └── utils.ts
│   │   ├── hooks/                         # useEvents, useGlobeState, useFilters
│   │   ├── types/
│   │   │   └── api.ts                     # Types generated from backend OpenAPI spec
│   │   └── messages/                      # i18n translation files
│   │       ├── en.json                    # English (source of truth)
│   │       ├── pt.json                    # Portuguese
│   │       ├── es.json                    # Spanish
│   │       └── de.json                    # German
│   ├── middleware.ts                       # next-intl locale detection middleware
│   ├── i18n.ts                            # next-intl config
│   ├── tailwind.config.ts
│   └── package.json
│
├── backend/
│   ├── cmd/
│   │   └── api/
│   │       └── main.go                    # Entry point — wires config, DB, routes
│   ├── internal/
│   │   ├── handler/                       # HTTP handlers (one file per resource)
│   │   │   └── health.go                  # GET /health — liveness + dependency checks
│   │   ├── service/                       # Business logic layer
│   │   ├── repository/                    # GORM queries (one file per model)
│   │   ├── model/                         # Domain structs + GORM tags
│   │   │   ├── event.go                   # Event, EventStatus
│   │   │   ├── deadline.go                # Deadline + DeadlineHistory
│   │   │   ├── user.go                    # User (admin | moderator | contributor)
│   │   │   └── audit_log.go               # AuditLog (full change history)
│   │   ├── middleware/                    # JWT auth, CORS, request logging, rate-limit
│   │   ├── health/                        # Health checker — extensible checker interface
│   │   │   ├── health.go                  # HealthChecker, Check interface, response types
│   │   │   ├── db.go                      # DatabaseChecker (pings Postgres)
│   │   │   └── checker.go                 # Registry — add new checkers without changing handler
│   │   ├── observability/                 # OpenTelemetry + Sentry bootstrap
│   │   │   ├── otel.go                    # OTel tracer provider setup
│   │   │   └── sentry.go                  # Sentry SDK init
│   │   └── config/                        # Env parsing via godotenv
│   ├── migrations/                        # Goose SQL files (sequential: 001_, 002_...)
│   ├── go.mod
│   └── go.sum
│
├── ai-sessions/                           # AI session summaries for context recovery
│   └── YYYY-MM-DD-session-title.md        # One file per session
│
├── specs/                                 # Spec files — one per feature, written before any code
│   ├── backend/                           # YAML specs + curl files per endpoint
│   │   ├── auth-login.yaml                # Spec file
│   │   └── auth-login.curl.sh             # curl examples — generated after spec approval
│   └── frontend/                          # Markdown specs for frontend features
├── README.md                              # Index: all specs + sessions (one-line descriptions)
├── RELEASES.md                            # Release notes (one entry per version)
├── docker-compose.yml                     # Local Postgres only
├── Makefile                               # Unified commands for both services
└── CLAUDE.md
```

---

## Commands

```bash
# Frontend
cd frontend && pnpm dev             # Dev server → http://localhost:3000
cd frontend && pnpm build           # Production build
cd frontend && pnpm typecheck       # tsc --noEmit (run before every commit)
cd frontend && pnpm lint            # ESLint

# Backend
cd backend && air                   # Hot reload dev server → :8080
cd backend && go run ./cmd/api      # Run without hot reload
cd backend && go test ./...         # All tests
cd backend && go vet ./...          # Static analysis (must pass, zero warnings)

# Infrastructure
docker compose up -d                # Start local Postgres on :5432
make migrate-up                     # Run pending Goose migrations
make migrate-down                   # Roll back last migration
make generate-types                 # Regenerate frontend/src/types/api.ts from OpenAPI spec
make generate-mocks                 # Regenerate all gomock files from interfaces
```

---

## Code Style

### TypeScript
- **Strict mode always** — `tsconfig.json` must have `"strict": true`; never disable it
- No `any` — use `unknown` and narrow with type guards; `@ts-ignore` is banned
- Prefer `interface` for object shapes; `type` for unions/intersections
- Always type function return values explicitly
- Use `satisfies` operator to validate objects against a type without widening
- Enums are banned — use `as const` objects: `const STATUS = { PENDING: 'pending' } as const`
- Never hand-write API types — regenerate `src/types/api.ts` from the OpenAPI spec (`make generate-types`)

### React / Next.js
- ES modules only (`import/export`), never CommonJS
- Destructure imports: `import { useState } from "react"`
- React Server Components by default; add `"use client"` only for interactivity or browser APIs
- Globe.gl and Leaflet must both be loaded with `dynamic(() => import(...), { ssr: false })` — both require browser APIs
- Files: `.tsx` for components, `.ts` for logic/utilities
- Error boundaries on every route segment (`error.tsx` file)

### i18n (next-intl)
- All user-facing strings go through `useTranslations()` (client) or `getTranslations()` (server) — no hardcoded UI strings
- Translation keys use dot notation: `"events.card.deadlineLabel"`
- Supported locales: `en` (English), `pt` (Portuguese), `es` (Spanish), `de` (German)
- `en.json` is the source of truth; all other locales must have every matching key — no missing keys allowed
- Locale segment: `app/[locale]/` — all routes are nested inside this

### Go
- Follow standard Go conventions: `gofmt`, `go vet`, zero warnings
- Errors are values — always handle them, never discard with `_`
- Return `(result, error)` tuples; check the error immediately after the call
- Use `context.Context` as first parameter in every function that does I/O
- Keep `main.go` minimal: parse config → open DB → register routes → start server
- No `init()` functions — always use explicit initialization
- Interfaces belong in the consumer package, not the provider
- Structured logging with `slog` (not `fmt.Println` or `log.Printf`)
- GORM: always use `.WithContext(ctx)`; never `.Find()` without a `WHERE` clause on large tables

### Functional Programming in Go (service layer)

Go is not a functional language, but functional principles apply cleanly to the `internal/service/` layer where business logic lives. This is a deliberate learning goal — the handler and repository layers follow standard Go idioms; the service layer follows FP discipline.

**Scope:** FP rules apply strictly to `internal/service/`. Handler and repository layers follow standard Go idioms.

---

**Core principles enforced in `internal/service/`:**

**1. Pure functions**
A function is pure if: given the same inputs it always returns the same output, and it has no side effects (no mutation of external state, no I/O, no globals). Pure functions are trivially testable — no mocks needed, just input → output.
```go
// FP: pure function
// A pure function depends only on its arguments and has no observable side effects.
// This means: no DB calls, no HTTP, no global state — just data in, data out.
// Pure functions are the easiest code to test and reason about.
func applyEventDefaults(e Event, year int) Event {
    if e.Year == 0 {
        e.Year = year
    }
    return e // returns a new value, never mutates the input
}
```

**2. Immutability**
Never mutate a struct passed as a parameter. Always return a new copy with the changes applied. In Go, structs are value types — returning a modified copy is idiomatic and safe.
```go
// FP: immutability
// Instead of modifying the event we received, we construct and return a new one.
// The caller's original value is untouched. This prevents a whole class of bugs
// where shared state is modified unexpectedly across function boundaries.
func approveEvent(e Event, byUser User, at time.Time) Event {
    return Event{
        ID:              e.ID,
        Status:          StatusApproved,
        LastUpdatedByID: byUser.ID,
        UpdatedAt:       at,
    }
}
```

**3. Separation of computation from side effects**
Side effects (DB writes, HTTP calls, logging) belong in the handler or repository layer — never inside a service function that computes a result. Service functions receive data, compute a result, and return it. The caller decides what to do with it.
```go
// FP: no side effects
// This function only computes the audit entry — it does not write it to the DB.
// The handler receives this value and decides when and how to persist it.
// Separating computation from I/O makes each piece independently testable.
func buildAuditEntry(entity string, id uint, action string, diff map[string]any, by User) AuditLog {
    return AuditLog{EntityType: entity, EntityID: id, Action: action, Diff: diff, ChangedByID: by.ID}
}
```

---

**`// FP: <concept>` comment rule — mandatory for every function in `internal/service/`**

Every function must have an `// FP:` comment directly above its signature. Valid tags:
- `// FP: pure function`
- `// FP: immutability`
- `// FP: no side effects`
- `// FP: function composition`
- `// FP: first-class function`

**Teaching rule — applies every time, not just the first:**
After every `// FP:` comment, Claude must add a 1–2 line prose explanation directly in the code comment explaining:
1. What this concept means in plain language
2. Why it matters / what problem it prevents

The explanation lives in the code, not in chat — so it's always visible when reading the file later.

**Violation examples — Claude must never write these in `internal/service/`:**
```go
// BAD: service method that writes to DB directly (side effect)
func (s *EventService) Submit(ctx context.Context, e Event) error {
    s.db.Create(&e) // ← side effect inside service — move this to repository
    return nil
}

// BAD: mutating the input struct
func enrichEvent(e *Event, year int) {
    e.Year = year // ← mutation — return a new Event instead
}
```

---

## Local Development

**Always run the app against the local test database — never production.** `backend/.env` contains an active production `DATABASE_URL`, so a bare `go run ./cmd/api` connects to production. Override it explicitly:

```bash
# Backend → local test DB (docker compose postgres_test on :5433)
cd backend && DATABASE_URL="postgres://postgres:postgres@localhost:5433/research_events_test?sslmode=disable" go run ./cmd/api
# Frontend → that backend
cd frontend && BACKEND_URL=http://localhost:8080 pnpm dev
make migrate-test-up   # keep the test DB migrated (never `make migrate-up` with a production DATABASE_URL exported)
```

**Development logins:** two users exist only in the local test database: `dev@research-events.test` (role `admin`) and `dev-moderator@research-events.test` (role `moderator`, for 403 checks). Their passwords and the DB URL are in the git-ignored **`.test-user`** file at the repo root — read it from there; never commit it or copy the password into docs, chat or code. Use these users for manual testing, `/demo` recordings and browser checks. Manual testing and `/demo` runs write real rows into this database, while repository and API tests expect only the two seeded Topics and run inside rolled-back transactions — **delete demo data when you are done** (e.g. extra `topics` rows and their `audit_logs`), or tests that create the same Topic will fail. If the file or user is missing, recreate it: insert an admin into `postgres_test` with a bcrypt (cost 12) hash and rewrite `.test-user`.

---

## Monitoring & Observability

### Sentry
- Initialised on both frontend (`instrumentation.ts`) and backend (`internal/observability/sentry.go`) at startup
- **Frontend:** captures unhandled errors, React render errors, and slow page loads via `@sentry/nextjs`
- **Backend:** captures panics, unhandled errors, and slow requests via `sentry-go`; integrated as middleware so every request gets a Sentry transaction
- `tracesSampleRate`: `1.0` in development, `0.2` in production — never set to `0`
- Never log sensitive data (passwords, JWT tokens, emails) to Sentry — scrub them in `BeforeSend`
- Every captured error must include: environment, release version, and request context

### OpenTelemetry (Go backend)
- Instrumented at the handler level via OTel HTTP middleware — every request gets a trace span automatically
- Manual spans for: database queries, external HTTP calls, and any operation over 100ms
- Span naming convention: `resource.action` — e.g. `event.submit`, `deadline.supersede`, `db.query`
- Traces exported to Sentry via OTLP exporter (`internal/observability/otel.go`)
- Always pass `context.Context` through the call stack so spans propagate correctly — never start a new root span mid-request
- Required span attributes: `http.method`, `http.route`, `db.operation` (for DB spans), `error` (bool)

---

## Architecture Rules

- Frontend talks to backend only via REST — no direct DB access from Next.js
- Backend validates all input — never trust the frontend
- JWT stored in HTTP-only cookie only — never in localStorage or a JS-readable cookie
- Admin routes (`/admin/*`) protected by JWT middleware on both frontend (redirect) and backend (401)
- Event submissions always created with `status=pending` — never auto-approved (the only exception is a clean **Imported event**; see `docs/adr/0001-auto-approve-clean-imported-events.md`)
- **Deadlines are immutable once created** — never UPDATE a deadline row; always INSERT a new one and mark the old as `is_active=false`
- **Every state change writes an AuditLog row** — this is non-negotiable; do not skip it even in tests
- An Event has 1 to 5 **Topics** (many-to-many via `event_topics`, referenced by slug) — never hardcode Topic-specific logic outside of validation; the list comes from `GET /api/v1/topics`
- Globe viewport filtering uses bounding box queries on `latitude`/`longitude` columns (ensure they are indexed)

---

## File Patterns

Every file type in this project follows a strict internal structure. Claude must generate all files conforming to these templates — no exceptions. Consistency makes the codebase readable by anyone familiar with the project conventions.

---

### Go — Handler (`internal/handler/*.go`)

```go
package handler

import (
    // stdlib first, then third-party, then internal — separated by blank lines
    "context"
    "encoding/json"
    "net/http"

    "go.uber.org/zap"

    "github.com/yourname/research-events/internal/service"
    "github.com/yourname/research-events/internal/model"
)

// --- Types ---

// EventHandler holds dependencies for event-related HTTP handlers.
// Dependencies are always injected via constructor — never use globals.
type EventHandler struct {
    eventService service.EventService
    logger       *slog.Logger
}

// --- Constructor ---

// NewEventHandler creates a new EventHandler with its required dependencies.
func NewEventHandler(eventService service.EventService, logger *slog.Logger) *EventHandler {
    return &EventHandler{
        eventService: eventService,
        logger:       logger,
    }
}

// --- Public methods (one per route) ---

// Submit handles POST /api/v1/events/submit.
// Public endpoint — no authentication required.
func (h *EventHandler) Submit(w http.ResponseWriter, r *http.Request) {
    // 1. Parse and validate input
    // 2. Call service
    // 3. Write response
}

// --- Private functions (helpers used only in this file) ---

func (h *EventHandler) writeJSON(w http.ResponseWriter, status int, data any) {
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(status)
    json.NewEncoder(w).Encode(data)
}
```

---

### Go — Service (`internal/service/*.go`)

Interface lives at the top of the file, implementation below. No separate `_interface.go` file.

```go
package service

import (
    "context"

    "github.com/yourname/research-events/internal/model"
    "github.com/yourname/research-events/internal/repository"
)

// --- Interface ---

// EventService defines the business logic contract for events.
// Interfaces belong in the consumer package — here, service defines its own contract
// so the handler layer depends on the interface, not the concrete type.
type EventService interface {
    Submit(ctx context.Context, input SubmitEventInput) (model.Event, error)
    Approve(ctx context.Context, id uint, byUser model.User) (model.Event, error)
}

// --- Types ---

type eventService struct {
    repo   repository.EventRepository
    audits repository.AuditRepository
}

// SubmitEventInput groups all inputs for the Submit operation.
// Input structs are always defined in the service layer, not the handler.
type SubmitEventInput struct {
    Name      string
    Country   string
    City      string
    Latitude  float64
    Longitude float64
    StartDate time.Time
    EndDate   time.Time
    Topics    []string // Topic slugs, 1 to 5
    Website   string
    Submitter SubmitterInput
}

type SubmitterInput struct {
    Name  string
    Email string
}

// --- Constructor ---

func NewEventService(repo repository.EventRepository, audits repository.AuditRepository) EventService {
    return &eventService{repo: repo, audits: audits}
}

// --- Public methods ---

// FP: no side effects
// Submit computes the new event and contributor state; persistence is handled by the caller chain.
// The service layer never calls repo directly for writes — it returns values for the handler to persist.
func (s *eventService) Submit(ctx context.Context, input SubmitEventInput) (model.Event, error) {
    // implementation
}

// --- Private functions ---

// FP: pure function
// validateSubmitInput checks all required fields and returns a descriptive error if any fail.
// Pure: depends only on input, no I/O, always returns the same result for the same input.
func validateSubmitInput(input SubmitEventInput) error {
    // implementation
}
```

---

### Go — Repository (`internal/repository/*.go`)

Same interface-first pattern as service. Repository methods accept and return domain model types — never raw GORM models upward.

```go
package repository

import (
    "context"

    "gorm.io/gorm"

    "github.com/yourname/research-events/internal/model"
)

// --- Interface ---

type EventRepository interface {
    FindByID(ctx context.Context, id uint) (model.Event, error)
    Save(ctx context.Context, event model.Event) (model.Event, error)
    FindByBBox(ctx context.Context, bbox BBoxFilter) ([]model.Event, error)
}

// --- Types ---

type eventRepository struct {
    db *gorm.DB
}

type BBoxFilter struct {
    MinLng, MinLat, MaxLng, MaxLat float64
    Year                           int
}

// --- Constructor ---

func NewEventRepository(db *gorm.DB) EventRepository {
    return &eventRepository{db: db}
}

// --- Public methods ---

func (r *eventRepository) FindByID(ctx context.Context, id uint) (model.Event, error) {
    // always use .WithContext(ctx)
}

// --- Private functions ---
```

---

### Go — Model (`internal/model/*.go`)

```go
package model

import (
    "time"

    "gorm.io/gorm"
)

// --- Types ---

// EventStatus represents the review lifecycle of an event.
// Using a named string type (not iota) keeps values readable in DB and JSON.
type EventStatus string

const (
    EventStatusPending  EventStatus = "pending"
    EventStatusApproved EventStatus = "approved"
    EventStatusRejected EventStatus = "rejected"
)

// Event represents a research conference or event.
type Event struct {
    gorm.Model                          // embeds ID, CreatedAt, UpdatedAt, DeletedAt
    Name            string      `gorm:"not null"`
    Slug            string      `gorm:"uniqueIndex;not null"`
    Country         string      `gorm:"not null"`
    City            string      `gorm:"not null"`
    Latitude        float64     `gorm:"not null"`
    Longitude       float64     `gorm:"not null"`
    StartDate       time.Time   `gorm:"not null"`
    EndDate         time.Time   `gorm:"not null"`
    WebsiteURL      string      `gorm:"not null"`
    Topics          []Topic     `gorm:"many2many:event_topics"`
    Status          EventStatus `gorm:"not null;default:pending"`
    Year            int         `gorm:"not null;index"`
    CreatedByID     uint
    CreatedBy       User `gorm:"foreignKey:CreatedByID"`
    LastUpdatedByID uint
    LastUpdatedBy   User `gorm:"foreignKey:LastUpdatedByID"`
}
```

---

### Go — Test (`*_test.go`)

```go
package service_test  // always use external test package (_test suffix) to test the public API

import (
    "context"
    "testing"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"
    "go.uber.org/mock/gomock"

    "github.com/yourname/research-events/internal/model"
    "github.com/yourname/research-events/internal/repository/mocks"
)

// One describe block per public function being tested.
// Nested t.Run() per scenario — name describes behaviour, not implementation.

func TestEventService_Submit(t *testing.T) {
    // --- Setup shared across sub-tests ---
    ctrl := gomock.NewController(t)
    defer ctrl.Finish()

    t.Run("creates contributor when email does not exist", func(t *testing.T) {
        // Arrange
        mockRepo := mocks.NewMockEventRepository(ctrl)
        mockRepo.EXPECT().FindUserByEmail(gomock.Any(), "new@example.com").Return(model.User{}, ErrNotFound)

        svc := NewEventService(mockRepo)

        // Act
        result, err := svc.Submit(context.Background(), validInput)

        // Assert
        require.NoError(t, err)                                  // require stops on failure — use for preconditions
        assert.Equal(t, model.EventStatusPending, result.Status) // assert continues — use for outcome checks
        assert.Equal(t, "New User", result.CreatedBy.Name)
    })

    t.Run("links existing contributor when email already exists", func(t *testing.T) {
        // ...
    })

    t.Run("returns validation error when name is empty", func(t *testing.T) {
        // ...
    })
}
```

---

### TypeScript — Component (`components/**/*.tsx`)

```tsx
// --- Types & Props ---
// All types and interfaces specific to this component live at the top.
// Shared types go in src/types/ — never defined inline mid-file.

interface EventCardProps {
  event: Event
  onSelect: (id: string) => void
}

interface DeadlineRowProps {
  deadline: Deadline
  showHistory: boolean
}

// --- Component ---
// Main exported component comes right after its prop types.
// "use client" directive (if needed) goes at the very top of the file, before imports.

function EventCard({ event, onSelect }: EventCardProps) {
  // state, handlers, and effects follow the hook pattern (see Hook template)

  return (
    <div>
      <DeadlineRow deadline={event.deadlines[0]} showHistory={false} />
    </div>
  )
}

// --- Sub-components ---
// Components used only by this file live below the main component.
// If a sub-component grows complex enough to need its own file, extract it.

function DeadlineRow({ deadline, showHistory }: DeadlineRowProps) {
  return <div>{deadline.date}</div>
}

// --- Export ---
// Named export at the bottom. Never use default exports — they make refactoring harder
// and break auto-import in most editors.

export { EventCard }
export type { EventCardProps }
```

---

### TypeScript — Hook (`hooks/use*.ts`)

```ts
// --- Types ---
interface UseFiltersReturn {
  filters: EventFilters
  setYear: (year: number) => void
  setTopic: (topic: string | undefined) => void
  reset: () => void
}

// --- Hook ---
function useFilters(initialYear: number): UseFiltersReturn {
  // 1. State declarations — all useState / useReducer at the top
  const [year, setYear] = useState(initialYear)
  const [topic, setTopic] = useState<string | undefined>(undefined)

  // 2. Derived values — useMemo / computed values from state
  const filters = useMemo<EventFilters>(() => ({ year, topic }), [year, topic])

  // 3. Handlers — event handlers and callbacks
  const handleSetYear = useCallback((y: number) => setYear(y), [])
  const reset = useCallback(() => {
    setYear(initialYear)
    setTopic(undefined)
  }, [initialYear])

  // 4. Effects — useEffect always last, one per concern
  useEffect(() => {
    // side effect here
  }, [filters])

  // 5. Return — always return a named object, never a tuple (except for simple toggle hooks)
  return { filters, setYear: handleSetYear, setTopic, reset }
}

// --- Export ---
export { useFilters }
export type { UseFiltersReturn }
```

---

### TypeScript — Test (`*.test.ts` — Vitest)

```ts
import { describe, it, expect, beforeEach, vi } from 'vitest'

// One describe block per function or hook being tested.
// Nested describe or it() per scenario — name describes behaviour.

describe('useFilters', () => {
  describe('setYear', () => {
    it('updates the year filter and recomputes derived filters', () => {
      // Arrange
      const { result } = renderHook(() => useFilters(2026))

      // Act
      act(() => result.current.setYear(2027))

      // Assert
      expect(result.current.filters.year).toBe(2027)
    })
  })

  describe('reset', () => {
    it('restores all filters to their initial values', () => {
      // ...
    })
  })
})
```

---

### File Naming

| Type | Convention | Example |
|---|---|---|
| Next.js routes | kebab-case (Next.js enforced) | `app/[locale]/events/[id]/page.tsx` |
| React components | PascalCase | `EventCard.tsx`, `DeadlineRow.tsx` |
| Hooks | camelCase with `use` prefix | `useFilters.ts`, `useGlobeState.ts` |
| Utilities / lib | camelCase | `formatDate.ts`, `api.ts` |
| Test files | same name + `.test.ts(x)` | `useFilters.test.ts`, `EventCard.test.tsx` |
| Go source | snake_case | `event_service.go`, `event_handler.go` |
| Go test | same name + `_test.go` | `event_service_test.go` |
| Go mock | `mock_` prefix | `mock_event_repository.go` |
| Backend spec | `kebab-resource-action.yaml` + `.curl.sh` | `events-submit.yaml`, `events-submit.curl.sh` |
| Frontend spec | `kebab-feature-name.md` | `event-export.md`, `globe-filters.md` |
| AI session | `YYYY-MM-DD-kebab-title.md` | `2026-01-15-event-submission-feature.md` |

---

## Git Workflow

- Branch naming: `feature/short-description`, `fix/short-description`
- Conventional commits: `feat:`, `fix:`, `refactor:`, `test:`, `docs:`
  - `test:` commits should appear **before** the `feat:` commit they enable (Red before Green)
- One logical change per commit — never bundle unrelated files
- PRs require `go test ./...`, `go vet ./...`, `pnpm typecheck` and `pnpm test` to pass with zero failures
- **Never add a `Co-Authored-By: Claude` trailer to commit messages** — commit as the human author only

---

## Release Protocol

A release is created when a meaningful set of features is complete and all tests pass. There is no fixed cadence — release when the work warrants it.

### Version numbering

`vMAJOR.MINOR.PATCH` — follow semantic versioning loosely:
- **PATCH** (`0.1.x`) — bug fixes, small improvements, no new user-facing features
- **MINOR** (`0.x.0`) — new user-facing features or meaningful capability additions
- **MAJOR** (`x.0.0`) — reserved for breaking changes or a significant platform milestone

### Release checklist — in this order

1. **Run the full test suite** — both projects must be green before any release step:
   ```bash
   cd backend && go test ./... && go vet ./...
   cd frontend && pnpm typecheck && pnpm test --run
   ```

2. **Bump the version in two places:**
   - `frontend/package.json` → `"version": "X.Y.Z"`
   - `frontend/src/lib/constants.ts` → `APP_VERSION = "X.Y.Z"` (shown in the Info Modal)

3. **Write the `RELEASES.md` entry** at the top of the file, above the previous version:
   - Cover everything shipped since the last release (backend endpoints + frontend features)
   - Group by area (Backend, Frontend) with bullet points per change
   - Reference the spec files for detail — `RELEASES.md` is a summary, not a spec

4. **Update `README.md`:**
   - Add a row to the **Releases** table: version, date, one-line highlights
   - Add a row to the **Specs** table for any new spec files included in this release

5. **Commit with conventional format:**
   ```
   chore: release vX.Y.Z — <short description of what shipped>
   ```
   This commit includes only the version bumps + RELEASES.md + README.md changes. Feature code must already be committed separately before this step.

### What belongs in RELEASES.md

- New API endpoints (method + path + one-line description)
- New frontend pages or major UI sections
- New shared utilities or hooks that change how future features are built
- i18n additions (new locales or new namespaces)
- Infrastructure or observability changes visible in production
- Bug fixes that affected production behaviour

Do **not** include: refactors with no behaviour change, test additions, docs-only commits, or internal tooling changes invisible to users.

---

## Learning Goals

This project has two explicit learning tracks running in parallel. Claude must support both actively.

### Go
- When introducing a Go concept for the first time (interfaces, goroutines, channels, defer, embedding, generics), add a short comment block explaining what it is and why Go does it this way
- Mention idiomatic Go alternatives when a non-idiomatic approach is used
- Explain error handling patterns (`errors.Is`, `errors.As`, wrapping) when they appear

### Functional Programming
- Every function in `internal/service/` carries an `// FP:` comment (see FP section for full rules)
- When writing a service function, always explain in chat: what FP concept it uses, what it prevents, and what the imperative (non-FP) version would look like — so the contrast is clear
- If a piece of logic could be written in both FP and non-FP style, show both briefly and explain the trade-off before committing to the FP version

### General
- Prefer verbose clarity over terse cleverness — optimize for understanding, not line count
- When there are multiple valid approaches, name them and explain why one was chosen
- Tests are also learning material — test names and structure should be readable as documentation

---

## Deployment Notes

- **Frontend (Vercel):** Set `NEXT_PUBLIC_API_URL` env var pointing to the Render backend
- **Backend (Render):** `DATABASE_URL`, `JWT_SECRET` are set as environment variables in the Render dashboard
- **Migrations:** Run `make migrate-up` as part of the deploy pipeline before the new binary starts


## Agent skills

### Issue tracker

Issues live in GitHub Issues for yuryalencar/research-events (via `gh`). See `docs/agents/issue-tracker.md`.

### Triage labels

Default five-label vocabulary (needs-triage, needs-info, ready-for-agent, ready-for-human, wontfix). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `GLOSSARY.md` + `docs/adr/` at the repo root. See `docs/agents/domain.md`.
