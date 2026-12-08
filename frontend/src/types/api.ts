/**
 * Hand-written request/response types for the backend API, transcribed from
 * specs/backend/*.yaml. This is a deliberate, temporary exception to the
 * "never hand-write API types" rule (see CLAUDE.md) — there is no OpenAPI
 * spec to run `make generate-types` against yet. Replace this file once that
 * tooling exists.
 */

// --- Shared ---

interface ApiMeta {
  page: number
  total: number
}

type EventStatus = "pending" | "approved" | "rejected"

type EventTier = "A*" | "A" | "B" | "C" | "unranked"

type DeadlineType = "abstract" | "paper" | "notification" | "camera_ready" | "other"

interface UserSummary {
  id: number
  name: string
  email: string
}

interface DeadlineResponse {
  id: number
  type: DeadlineType
  description: string
  date: string
  time: string | null
  timezone: string | null
  is_optional: boolean
  is_active: boolean
  superseded_by_id: number | null
}

// --- Topics: GET /api/v1/topics ---

// A Topic is a research area an Event belongs to (see GLOSSARY.md). slug is the
// stable key sent to and from the API; name is the label shown in the UI.
interface Topic {
  id: number
  slug: string
  name: string
  // Set (ISO timestamp) once an admin retires the Topic. A retired Topic stays on
  // its existing Events but cannot be chosen for new ones. Only present on the
  // admin list and on GET /topics?include_retired=true.
  retired_at?: string | null
}

// --- Import reviews: GET /api/v1/admin/import-reviews ---

// An imported Event that waits for an admin because it may be the same conference
// as another Event. "duplicate": the other Event is a Submission or another Source's.
// "url_change": it is the same Source's Event under another website.
type ImportReviewKind = "duplicate" | "url_change"

interface ReviewedEvent {
  id: number
  name: string
  year: number
  website_url: string
  status: EventStatus
}

interface ImportReview {
  id: number
  kind: ImportReviewKind
  reason: string
  event: ReviewedEvent // the pending imported Event
  related_event: ReviewedEvent // the existing Event it looks like
  source_key: string // which Source the pending Event came from
  source_record_key: string // that Source's own key for the upstream row
  created_at: string
}

// ImportConflict is a field changed upstream and by a human since the last sync.
// The Event keeps the human value until an admin chooses a side (ticket #16).
// ImportConflictField lists the Event fields an import can conflict on.
type ImportConflictField =
  | "name"
  | "full_name"
  | "note"
  | "website_url"
  | "city"
  | "country"
  | "start_date"
  | "end_date"
  | "deadlines"

interface ImportConflict {
  id: number
  field: ImportConflictField
  base_value: string
  current_value: string
  upstream_value: string
  event: ReviewedEvent
  source_key: string
  source_record_key: string
  created_at: string
}

type ConflictChoice = "current" | "upstream"

// HeldReason is one failed clean check of a held record, with a stable code.
interface HeldReason {
  code: string
  text: string
}

// HeldRecord is an upstream row that could not be published cleanly. It is not an
// Event: nothing is invented, so the queue only shows what was wrong.
interface HeldRecord {
  id: number
  name: string
  year: number
  website_url: string
  source_key: string
  reasons: HeldReason[]
  created_at: string
}

// MissingEvent is an imported Event whose upstream row disappeared (ticket #15).
// It stays visible on the map; an admin decides what to do with it.
interface MissingEvent {
  event: ReviewedEvent
  source: string // name of the Source it was imported from
  source_record_key: string // that Source's own key for the upstream row
  missing_since: string
}

// --- Events: GET /api/v1/events ---

interface ListEventsParams {
  year?: number
  topic?: string // Topic slug; matches Events having it among any of their Topics
  country?: string
  status?: EventStatus
  tier?: EventTier
  first_deadline_month?: number
  bbox?: string
  page?: number
  page_size?: number
  pagination?: "on" | "off"
}

// ImportedFrom is the marker and attribution of an Imported event ("Data from <name>" + link).
interface ImportedFrom {
  name: string
  url: string
}

interface EventListItem {
  id: number
  name: string
  full_name: string // "" when not provided
  summary: string // "" when not provided; max 280 characters
  note: string // "" when not provided; max 500 characters, plain text
  slug: string
  country: string
  city: string
  latitude: number
  longitude: number
  start_date: string
  end_date: string
  website_url: string
  topics: Topic[]
  status: EventStatus
  tier: EventTier
  year: number
  imported_from: ImportedFrom | null // null for events submitted by a person
  created_by: UserSummary
  last_updated_by: UserSummary
  deadlines: DeadlineResponse[]
  created_at: string
  updated_at: string
}

// --- Events: POST /api/v1/events/submit ---

interface SubmitterInput {
  name: string
  email: string
}

interface DeadlineInput {
  type: DeadlineType
  description: string
  date: string
  is_optional?: boolean
  time?: string
  timezone?: string
}

interface SubmitEventInput {
  name: string
  full_name?: string
  summary?: string
  note?: string
  slug: string
  country: string
  city: string
  latitude: number
  longitude: number
  start_date: string
  end_date: string
  website_url: string
  topics: string[] // Topic slugs, 1 to 5
  tier?: EventTier
  submitter: SubmitterInput
  deadlines?: DeadlineInput[]
}

interface SubmitEventResult {
  id: number
  name: string
  full_name: string
  summary: string
  note: string
  slug: string
  country: string
  city: string
  latitude: number
  longitude: number
  start_date: string
  end_date: string
  website_url: string
  topics: Topic[]
  tier: EventTier
  status: "pending"
  created_by: UserSummary
  deadlines: DeadlineResponse[]
  created_at: string
}

// --- Events: POST /api/v1/events/{id}/deadlines ---

interface AddDeadlinesInput {
  submitter: SubmitterInput
  deadlines: DeadlineInput[]
}

type AddDeadlinesResult = EventListItem

// --- Events: PATCH /api/v1/events/{eventId}/deadlines/{deadlineId}/cancel ---

interface CancelDeadlineInput {
  submitter: SubmitterInput
}

type CancelDeadlineResult = EventListItem

// --- Events: POST /api/v1/events/{eventId}/deadlines/{deadlineId}/supersede ---

interface SupersedeDeadlineInput {
  submitter: SubmitterInput
  date: string
  time?: string
  timezone?: string
}

type SupersedeDeadlineResult = EventListItem

// --- Auth: POST /api/v1/auth/login ---

interface LoginInput {
  email: string
  password: string
}

interface AuthResult {
  token: string
  role: string
  user: UserSummary
}

type LoginResult = AuthResult

// --- Auth: POST /api/v1/auth/refresh-token ---

type RefreshTokenResult = AuthResult

// --- Admin: PATCH /api/v1/admin/events/{id}/review ---

interface ReviewEventEditInput {
  name?: string
  full_name?: string
  summary?: string
  note?: string
  slug?: string
  country?: string
  city?: string
  latitude?: number
  longitude?: number
  start_date?: string
  end_date?: string
  website_url?: string
  topics?: string[] // replaces the Event's whole Topic set
  tier?: EventTier
}

interface ReviewEventInput {
  action: "approve" | "reject"
  reason?: string
  event?: ReviewEventEditInput
}

type ReviewEventResult = EventListItem

// --- Admin: GET /api/v1/admin/users ---

interface ListAdminUsersParams {
  roles?: string[]
  search?: string
  locked?: boolean
  include_deleted?: boolean
  page?: number
  page_size?: number
  pagination?: "on" | "off"
}

interface AdminUserListItem {
  id: number
  name: string
  email: string
  role: string
  created_at: string
  locked_at: string | null
  deleted_at: string | null
}

// Shared user shape returned by all admin user action endpoints.
interface AdminUserActionUser {
  id: number
  name: string
  email: string
  role: string
}

// --- Admin: POST /api/v1/admin/users ---

interface RegisterAdminUserInput {
  name: string
  email: string
  password: string
  role: string
}

interface RegisterAdminUserResult {
  user: AdminUserActionUser & { created_at: string }
}

// --- Admin: PATCH /api/v1/admin/users/{id}/role ---

interface ChangeUserRoleInput {
  role: string
}

interface ChangeUserRoleResult {
  user: AdminUserActionUser
}

// --- Admin: PATCH /api/v1/admin/users/{id}/password ---

interface ResetUserPasswordInput {
  new_password: string
  new_password_confirmation: string
}

interface ResetUserPasswordResult {
  user: AdminUserActionUser
}

// --- Admin: PATCH /api/v1/admin/users/{id}/unlock ---

interface UnlockUserResult {
  user: UserSummary & { role: string }
}

// --- Health: GET /health ---

interface HealthCheckResult {
  status: "healthy" | "unhealthy"
  latency_ms?: number
  error?: string
}

interface HealthResult {
  status: "healthy" | "unhealthy"
  version: string
  timestamp: string
  uptime: string
  checks: Record<string, HealthCheckResult>
}

// --- Import runs: GET /api/v1/admin/import-runs ---

// One import run as listed to admins. Counts come from the stored report; a run
// that died early shows zeros and its error text.
interface ImportRunSummary {
  id: number
  source: string
  mode: "dry-run" | "apply"
  status: "running" | "succeeded" | "failed"
  commit: string
  error: string
  started_at: string
  finished_at: string | null
  discovered: number
  created: number
  updated: number
  held_for_review: number
  failed: number
}

interface ImportRunRecord {
  name: string
  outcome: string
  reason?: string
  reason_codes?: string[] // stable categories behind reason (held records)
  out_of_scope?: boolean // a journal or workshop, skipped
}

// The part of the stored report the screen shows; the full JSON has more.
interface ImportRunReport {
  unchanged: number
  conflicts: number
  duplicates: number
  skipped: number
  missing: number
  records: ImportRunRecord[] | null // null when the run died before reading any record
}

// GET /api/v1/admin/import-runs/{id}: the summary plus the stored report
// (null when the run died before storing one).
interface ImportRunDetail extends ImportRunSummary {
  report: ImportRunReport | null
}

// --- Export ---

export type {
  ImportRunSummary,
  ImportRunRecord,
  ImportRunReport,
  ImportRunDetail,
  ApiMeta,
  EventStatus,
  EventTier,
  ImportedFrom,
  DeadlineType,
  UserSummary,
  DeadlineResponse,
  Topic,
  ImportReview,
  ImportReviewKind,
  ImportConflict,
  ImportConflictField,
  ConflictChoice,
  HeldReason,
  HeldRecord,
  MissingEvent,
  ReviewedEvent,
  ListEventsParams,
  EventListItem,
  SubmitterInput,
  DeadlineInput,
  SubmitEventInput,
  SubmitEventResult,
  AddDeadlinesInput,
  AddDeadlinesResult,
  CancelDeadlineInput,
  CancelDeadlineResult,
  SupersedeDeadlineInput,
  SupersedeDeadlineResult,
  LoginInput,
  AuthResult,
  LoginResult,
  RefreshTokenResult,
  ReviewEventEditInput,
  ReviewEventInput,
  ReviewEventResult,
  ListAdminUsersParams,
  AdminUserListItem,
  AdminUserActionUser,
  RegisterAdminUserInput,
  RegisterAdminUserResult,
  ChangeUserRoleInput,
  ChangeUserRoleResult,
  ResetUserPasswordInput,
  ResetUserPasswordResult,
  UnlockUserResult,
  HealthCheckResult,
  HealthResult,
}
