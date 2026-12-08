import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, waitFor } from "@testing-library/react"

import { useSessionGuard } from "./useSessionGuard"
import { validateSession } from "@/lib/api/users"
import { ApiError } from "@/lib/api/client"

const replace = vi.fn()

// One stable router object: the hook lists it in its effect deps, like the real useRouter.
const router = { replace }
vi.mock("next/navigation", () => ({ useRouter: () => router }))
vi.mock("next-intl", () => ({ useLocale: () => "en" }))
vi.mock("@/lib/api/users", () => ({ validateSession: vi.fn() }))

const admin = { id: 1, name: "Ada", email: "ada@example.org", role: "admin" }

describe("useSessionGuard", () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    vi.mocked(validateSession).mockResolvedValue(admin as never)
  })

  it("sends a visitor with no stored user to the login page", () => {
    renderHook(() => useSessionGuard("admin"))
    expect(replace).toHaveBeenCalledWith("/en/manage")
  })

  it("sends a user with another role to that role's dashboard", () => {
    localStorage.setItem("manage_user", JSON.stringify({ ...admin, role: "moderator" }))
    renderHook(() => useSessionGuard("admin"))
    expect(replace).toHaveBeenCalledWith("/en/manage/moderator")
  })

  it("returns the stored user at once and validates the token in the background", async () => {
    localStorage.setItem("manage_user", JSON.stringify(admin))
    const { result } = renderHook(() => useSessionGuard("admin"))
    await waitFor(() => expect(result.current.user).toEqual(admin))
    expect(validateSession).toHaveBeenCalledTimes(1)
    expect(replace).not.toHaveBeenCalled()
  })

  it("forgets the user and goes to login when the token is dead", async () => {
    localStorage.setItem("manage_user", JSON.stringify(admin))
    vi.mocked(validateSession).mockRejectedValue(new ApiError("TOKEN_EXPIRED", 401, "expired"))
    renderHook(() => useSessionGuard("admin"))
    await waitFor(() => expect(replace).toHaveBeenCalledWith("/en/manage"))
    expect(localStorage.getItem("manage_user")).toBeNull()
  })

  it("keeps the session when validation fails for a reason that is not an auth error", async () => {
    localStorage.setItem("manage_user", JSON.stringify(admin))
    vi.mocked(validateSession).mockRejectedValue(new ApiError("INTERNAL_ERROR", 500, "boom"))
    const { result } = renderHook(() => useSessionGuard("admin"))
    await waitFor(() => expect(validateSession).toHaveBeenCalled())
    await Promise.resolve()
    expect(replace).not.toHaveBeenCalled()
    expect(result.current.user).toEqual(admin)
  })

  it("ignores a late auth failure after the page unmounted", async () => {
    localStorage.setItem("manage_user", JSON.stringify(admin))
    let reject: (e: unknown) => void = () => {}
    vi.mocked(validateSession).mockReturnValue(new Promise((_, r) => (reject = r)))
    const { unmount } = renderHook(() => useSessionGuard("admin"))
    unmount()
    reject(new ApiError("TOKEN_EXPIRED", 401, "expired"))
    await Promise.resolve()
    expect(replace).not.toHaveBeenCalled()
  })

  it("treats unreadable stored data as no session", () => {
    localStorage.setItem("manage_user", "{not json")
    renderHook(() => useSessionGuard("admin"))
    expect(replace).toHaveBeenCalledWith("/en/manage")
    expect(localStorage.getItem("manage_user")).toBeNull()
  })
})
