import { describe, it, expect, vi } from "vitest"

import { apiPrivateRequest, apiPrivateRequestWithMeta } from "./client"
import {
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
} from "./admin"
import type {
  ReviewEventInput,
  ReviewEventResult,
  UnlockUserResult,
  AdminUserListItem,
  RegisterAdminUserInput,
  RegisterAdminUserResult,
  ChangeUserRoleResult,
  ResetUserPasswordResult,
  Topic,
} from "@/types/api"

vi.mock("./client", () => ({
  apiPrivateRequest: vi.fn(),
  apiPrivateRequestWithMeta: vi.fn(),
}))

describe("reviewEvent", () => {
  it("patches /api/v1/admin/events/{id}/review via apiPrivateRequest", async () => {
    const input: ReviewEventInput = { action: "approve" }
    const result = {} as ReviewEventResult
    vi.mocked(apiPrivateRequest).mockResolvedValue(result)

    const data = await reviewEvent(1, input)

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/events/1/review", {
      method: "PATCH",
      body: JSON.stringify(input),
    })
    expect(data).toEqual(result)
  })
})

describe("unlockUser", () => {
  it("patches /api/v1/admin/users/{id}/unlock via apiPrivateRequest", async () => {
    const result = {} as UnlockUserResult
    vi.mocked(apiPrivateRequest).mockResolvedValue(result)

    const data = await unlockUser(1)

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/users/1/unlock", {
      method: "PATCH",
    })
    expect(data).toEqual(result)
  })
})

describe("listAdminUsers", () => {
  it("gets /api/v1/admin/users with all provided params serialised into the query string", async () => {
    const result = { data: [] as AdminUserListItem[], meta: { page: 1, total: 0 } }
    vi.mocked(apiPrivateRequestWithMeta).mockResolvedValue(result)

    const data = await listAdminUsers({
      roles: ["admin", "moderator"],
      search: "alice",
      locked: true,
      include_deleted: false,
      page: 2,
      page_size: 10,
    })

    expect(apiPrivateRequestWithMeta).toHaveBeenCalledWith(
      "/api/v1/admin/users?roles=admin%2Cmoderator&search=alice&locked=true&include_deleted=false&page=2&page_size=10",
    )
    expect(data).toEqual(result)
  })

  it("omits params that are not provided from the query string", async () => {
    const result = { data: [] as AdminUserListItem[], meta: { page: 1, total: 0 } }
    vi.mocked(apiPrivateRequestWithMeta).mockResolvedValue(result)

    await listAdminUsers({ search: "bob" })

    expect(apiPrivateRequestWithMeta).toHaveBeenCalledWith(
      "/api/v1/admin/users?search=bob",
    )
  })
})

describe("registerAdminUser", () => {
  it("posts /api/v1/admin/users with the correct body via apiPrivateRequest", async () => {
    const input: RegisterAdminUserInput = {
      name: "Alice",
      email: "alice@example.com",
      password: "Secure@1",
      role: "moderator",
    }
    const result = {} as RegisterAdminUserResult
    vi.mocked(apiPrivateRequest).mockResolvedValue(result)

    const data = await registerAdminUser(input)

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/users", {
      method: "POST",
      body: JSON.stringify(input),
    })
    expect(data).toEqual(result)
  })
})

describe("changeUserRole", () => {
  it("patches /api/v1/admin/users/{id}/role with the correct body via apiPrivateRequest", async () => {
    const result = {} as ChangeUserRoleResult
    vi.mocked(apiPrivateRequest).mockResolvedValue(result)

    const data = await changeUserRole(5, "moderator")

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/users/5/role", {
      method: "PATCH",
      body: JSON.stringify({ role: "moderator" }),
    })
    expect(data).toEqual(result)
  })
})

describe("resetUserPassword", () => {
  it("patches /api/v1/admin/users/{id}/password with the correct body via apiPrivateRequest", async () => {
    const result = {} as ResetUserPasswordResult
    vi.mocked(apiPrivateRequest).mockResolvedValue(result)

    const data = await resetUserPassword(5, {
      new_password: "NewPass@1",
      new_password_confirmation: "NewPass@1",
    })

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/users/5/password", {
      method: "PATCH",
      body: JSON.stringify({
        new_password: "NewPass@1",
        new_password_confirmation: "NewPass@1",
      }),
    })
    expect(data).toEqual(result)
  })
})

// --- Topic management (ticket #3) ---

describe("listAdminTopics", () => {
  it("gets /api/v1/admin/topics via apiPrivateRequest", async () => {
    const topics: Topic[] = [{ id: 1, slug: "security", name: "Security", retired_at: null }]
    vi.mocked(apiPrivateRequest).mockResolvedValue(topics)

    const data = await listAdminTopics()

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/topics")
    expect(data).toEqual(topics)
  })
})

describe("createTopic", () => {
  it("posts the name to /api/v1/admin/topics", async () => {
    vi.mocked(apiPrivateRequest).mockResolvedValue({ id: 3, slug: "security", name: "Security", retired_at: null })

    await createTopic("Security")

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/topics", {
      method: "POST",
      body: JSON.stringify({ name: "Security" }),
    })
  })
})

describe("renameTopic", () => {
  it("patches the name to /api/v1/admin/topics/{id}", async () => {
    vi.mocked(apiPrivateRequest).mockResolvedValue({ id: 3, slug: "security", name: "Cyber", retired_at: null })

    await renameTopic(3, "Cyber")

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/topics/3", {
      method: "PATCH",
      body: JSON.stringify({ name: "Cyber" }),
    })
  })
})

describe("retireTopic", () => {
  it("posts to /api/v1/admin/topics/{id}/retire", async () => {
    vi.mocked(apiPrivateRequest).mockResolvedValue({ id: 3, slug: "security", name: "Security", retired_at: "2026-12-01T10:00:00Z" })

    await retireTopic(3)

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/topics/3/retire", { method: "POST" })
  })
})

describe("listImportReviews", () => {
  it("gets /api/v1/admin/import-reviews via apiPrivateRequest", async () => {
    vi.mocked(apiPrivateRequest).mockResolvedValue([])

    const data = await listImportReviews()

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/import-reviews")
    expect(data).toEqual([])
  })
})

describe("listMissingImportEvents", () => {
  it("gets /api/v1/admin/import-reviews/missing via apiPrivateRequest", async () => {
    vi.mocked(apiPrivateRequest).mockResolvedValue([])

    const data = await listMissingImportEvents()

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/import-reviews/missing")
    expect(data).toEqual([])
  })
})

describe("approveImportMatch", () => {
  it("posts /api/v1/admin/import-reviews/{id}/approve-match via apiPrivateRequest", async () => {
    vi.mocked(apiPrivateRequest).mockResolvedValue(null)

    await approveImportMatch(5)

    expect(apiPrivateRequest).toHaveBeenCalledWith("/api/v1/admin/import-reviews/5/approve-match", { method: "POST" })
  })
})

describe("listAdminUsers query string", () => {
  it("includes every filter that is set, and none that is not", async () => {
    vi.mocked(apiPrivateRequestWithMeta).mockResolvedValue({ data: [], meta: {} as never })

    await listAdminUsers({ roles: ["admin", "moderator"], locked: true, include_deleted: true, page: 2, page_size: 20, pagination: "on", search: "ada" })
    await listAdminUsers()

    const urls = vi.mocked(apiPrivateRequestWithMeta).mock.calls.slice(-2).map((c) => c[0])
    expect(urls[0]).toBe("/api/v1/admin/users?roles=admin%2Cmoderator&search=ada&locked=true&include_deleted=true&page=2&page_size=20&pagination=on")
    expect(urls[1]).toBe("/api/v1/admin/users")
  })
})
