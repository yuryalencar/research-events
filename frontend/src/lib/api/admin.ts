import { apiPrivateRequest, apiPrivateRequestWithMeta } from "./client"
import type {
  ReviewEventInput,
  ReviewEventResult,
  UnlockUserResult,
  ListAdminUsersParams,
  AdminUserListItem,
  ApiMeta,
  RegisterAdminUserInput,
  RegisterAdminUserResult,
  ChangeUserRoleResult,
  ResetUserPasswordInput,
  ResetUserPasswordResult,
  Topic,
  ConflictChoice,
  HeldRecord,
  ImportConflict,
  ImportReview,
  ImportRunDetail,
  ImportRunSummary,
  MissingEvent,
} from "@/types/api"

// --- Public API ---

// reviewEvent approves or rejects a pending event, optionally editing its
// fields in the same request. Admin/moderator only.
async function reviewEvent(id: number, input: ReviewEventInput): Promise<ReviewEventResult> {
  return apiPrivateRequest<ReviewEventResult>(`/api/v1/admin/events/${id}/review`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

// unlockUser clears a locked account's failed-login state. Admin/moderator
// only; a user cannot unlock themselves (enforced by the backend).
async function unlockUser(id: number): Promise<UnlockUserResult> {
  return apiPrivateRequest<UnlockUserResult>(`/api/v1/admin/users/${id}/unlock`, {
    method: "PATCH",
  })
}

// listAdminUsers fetches a paginated, filtered list of users.
// Undefined params are omitted from the query string entirely.
async function listAdminUsers(params: ListAdminUsersParams = {}): Promise<{ data: AdminUserListItem[]; meta: ApiMeta }> {
  const qs = new URLSearchParams()
  if (params.roles?.length) qs.set("roles", params.roles.join(","))
  if (params.search !== undefined) qs.set("search", params.search)
  if (params.locked !== undefined) qs.set("locked", String(params.locked))
  if (params.include_deleted !== undefined) qs.set("include_deleted", String(params.include_deleted))
  if (params.page !== undefined) qs.set("page", String(params.page))
  if (params.page_size !== undefined) qs.set("page_size", String(params.page_size))
  if (params.pagination !== undefined) qs.set("pagination", params.pagination)

  const query = qs.toString()
  const path = query ? `/api/v1/admin/users?${query}` : "/api/v1/admin/users"
  return apiPrivateRequestWithMeta<AdminUserListItem[]>(path)
}

// registerAdminUser creates a new admin or moderator account. Admin only.
async function registerAdminUser(input: RegisterAdminUserInput): Promise<RegisterAdminUserResult> {
  return apiPrivateRequest<RegisterAdminUserResult>("/api/v1/admin/users", {
    method: "POST",
    body: JSON.stringify(input),
  })
}

// changeUserRole updates a user's role and invalidates their session. Admin only.
async function changeUserRole(id: number, role: string): Promise<ChangeUserRoleResult> {
  return apiPrivateRequest<ChangeUserRoleResult>(`/api/v1/admin/users/${id}/role`, {
    method: "PATCH",
    body: JSON.stringify({ role }),
  })
}

// resetUserPassword sets a new password for any user without requiring the
// current password. Invalidates the target user's session. Admin only.
async function resetUserPassword(id: number, input: ResetUserPasswordInput): Promise<ResetUserPasswordResult> {
  return apiPrivateRequest<ResetUserPasswordResult>(`/api/v1/admin/users/${id}/password`, {
    method: "PATCH",
    body: JSON.stringify(input),
  })
}

// listAdminTopics fetches every Topic, retired ones included. Admin only.
async function listAdminTopics(): Promise<Topic[]> {
  return apiPrivateRequest<Topic[]>("/api/v1/admin/topics")
}

// createTopic adds a Topic; the backend derives its slug from the name. Admin only.
async function createTopic(name: string): Promise<Topic> {
  return apiPrivateRequest<Topic>("/api/v1/admin/topics", {
    method: "POST",
    body: JSON.stringify({ name }),
  })
}

// renameTopic changes a Topic's name; its slug never changes. Admin only.
async function renameTopic(id: number, name: string): Promise<Topic> {
  return apiPrivateRequest<Topic>(`/api/v1/admin/topics/${id}`, {
    method: "PATCH",
    body: JSON.stringify({ name }),
  })
}

// retireTopic keeps a Topic on its existing Events but stops it being chosen
// for new ones. Admin only.
async function retireTopic(id: number): Promise<Topic> {
  return apiPrivateRequest<Topic>(`/api/v1/admin/topics/${id}/retire`, { method: "POST" })
}

// listImportReviews fetches the imported Events waiting on an admin because they
// may duplicate another Event. Admin/moderator only.
async function listImportReviews(): Promise<ImportReview[]> {
  return apiPrivateRequest<ImportReview[]>("/api/v1/admin/import-reviews")
}

// listMissingImportEvents fetches imported Events whose upstream row disappeared.
// They stay visible; this is the admin's list to look at them. Admin/moderator only.
async function listMissingImportEvents(): Promise<MissingEvent[]> {
  return apiPrivateRequest<MissingEvent[]>("/api/v1/admin/import-reviews/missing")
}

// approveImportMatch confirms that a pending imported Event is an existing Event
// under a new upstream URL (url_change reviews only). Admin/moderator only.
async function approveImportMatch(id: number): Promise<void> {
  await apiPrivateRequest<null>(`/api/v1/admin/import-reviews/${id}/approve-match`, { method: "POST" })
}

// declineImportMatch says the pending imported Event is a different conference:
// it is published and the review closes. Admin only.
async function declineImportMatch(id: number): Promise<void> {
  await apiPrivateRequest<null>(`/api/v1/admin/import-reviews/${id}/decline-match`, { method: "POST" })
}

// listHeldImportRecords fetches upstream rows held back, with the reason each was held. Admin only.
async function listHeldImportRecords(): Promise<HeldRecord[]> {
  return apiPrivateRequest<HeldRecord[]>("/api/v1/admin/import-reviews/held")
}

// listImportConflicts fetches fields changed upstream and by a human. Admin only.
async function listImportConflicts(): Promise<ImportConflict[]> {
  return apiPrivateRequest<ImportConflict[]>("/api/v1/admin/import-reviews/conflicts")
}

// resolveImportConflict settles a conflict by keeping the current value or taking the upstream one. Admin only.
async function resolveImportConflict(id: number, choice: ConflictChoice): Promise<void> {
  await apiPrivateRequest<null>(`/api/v1/admin/import-reviews/conflicts/${id}/resolve`, {
    method: "POST",
    body: JSON.stringify({ choice }),
  })
}

// listImportRuns fetches the most recent import runs, newest first. Admin only.
async function listImportRuns(): Promise<ImportRunSummary[]> {
  return apiPrivateRequest<ImportRunSummary[]>("/api/v1/admin/import-runs")
}

// getImportRun fetches one run with its stored report. Admin only.
async function getImportRun(id: number): Promise<ImportRunDetail> {
  return apiPrivateRequest<ImportRunDetail>(`/api/v1/admin/import-runs/${id}`)
}

// --- Export ---

export {
  reviewEvent,
  unlockUser,
  listAdminUsers,
  registerAdminUser,
  changeUserRole,
  resetUserPassword,
  listAdminTopics,
  createTopic,
  renameTopic,
  retireTopic,
  listImportReviews,
  listMissingImportEvents,
  approveImportMatch,
  declineImportMatch,
  listHeldImportRecords,
  listImportConflicts,
  resolveImportConflict,
  listImportRuns,
  getImportRun,
}
