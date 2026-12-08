import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, act } from "@testing-library/react"

import { useRegisterUser } from "./useRegisterUser"
import { registerAdminUser } from "@/lib/api/admin"
import { ApiError } from "@/lib/api/client"

vi.mock("@/lib/api/admin", () => ({ registerAdminUser: vi.fn() }))

function filled(onAuthError = vi.fn()) {
  const hook = renderHook(() => useRegisterUser(onAuthError))
  act(() => {
    hook.result.current.setName("Ada")
    hook.result.current.setEmail("ada@example.org")
    hook.result.current.setRole("moderator")
    hook.result.current.setPassword("NewPass@1")
    hook.result.current.setConfirmPassword("NewPass@1")
  })
  return { ...hook, onAuthError }
}

describe("useRegisterUser", () => {
  beforeEach(() => vi.clearAllMocks())

  it("cannot submit until every field is valid, and does nothing if forced", async () => {
    const { result } = renderHook(() => useRegisterUser(vi.fn()))
    expect(result.current.canSubmit).toBe(false)
    await act(() => result.current.submit())
    expect(registerAdminUser).not.toHaveBeenCalled()
  })

  it("flags a password mismatch once the confirmation has text", () => {
    const { result } = filled()
    act(() => result.current.setConfirmPassword("other"))
    expect(result.current.passwordMismatch).toBe(true)
    expect(result.current.canSubmit).toBe(false)
  })

  it("toggles the two visibility switches and the confirmation step", () => {
    const { result } = filled()
    act(() => result.current.toggleShowPassword())
    act(() => result.current.toggleShowConfirm())
    act(() => result.current.openConfirm())
    expect(result.current.showPassword).toBe(true)
    expect(result.current.showConfirm).toBe(true)
    expect(result.current.phase).toBe("confirm")
    act(() => result.current.closeConfirm())
    expect(result.current.phase).toBe("idle")
  })

  it("registers the user and keeps the result", async () => {
    const created = { user: { id: 9 } }
    vi.mocked(registerAdminUser).mockResolvedValue(created as never)
    const { result } = filled()

    await act(() => result.current.submit())

    expect(registerAdminUser).toHaveBeenCalledWith({ name: "Ada", email: "ada@example.org", password: "NewPass@1", role: "moderator" })
    expect(result.current.phase).toBe("success")
    expect(result.current.registeredUser).toEqual(created)
  })

  it("shows a translated error and keeps the form when registration fails", async () => {
    vi.mocked(registerAdminUser).mockRejectedValue(new ApiError("EMAIL_ALREADY_EXISTS", 409, "dup"))
    const { result, onAuthError } = filled()
    await act(() => result.current.submit())
    expect(result.current.phase).toBe("error")
    expect(result.current.error).toMatch(/^errors\./)
    expect(onAuthError).not.toHaveBeenCalled()
  })

  it("reports an auth error to the page when the session is dead", async () => {
    vi.mocked(registerAdminUser).mockRejectedValue(new ApiError("TOKEN_EXPIRED", 401, "expired"))
    const { result, onAuthError } = filled()
    await act(() => result.current.submit())
    expect(onAuthError).toHaveBeenCalledTimes(1)
  })

  it("uses the unknown error for a failure that is not an ApiError", async () => {
    vi.mocked(registerAdminUser).mockRejectedValue(new Error("network"))
    const { result } = filled()
    await act(() => result.current.submit())
    expect(result.current.error).toBe("errors.UNKNOWN")
  })

  it("reset clears the form and the outcome", async () => {
    vi.mocked(registerAdminUser).mockResolvedValue({ user: { id: 9 } } as never)
    const { result } = filled()
    await act(() => result.current.submit())
    act(() => result.current.reset())
    expect(result.current.name).toBe("")
    expect(result.current.phase).toBe("idle")
    expect(result.current.registeredUser).toBeNull()
  })
})
