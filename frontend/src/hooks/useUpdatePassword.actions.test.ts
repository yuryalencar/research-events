import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, act } from "@testing-library/react"

import { useUpdatePassword } from "./useUpdatePassword"
import { updatePassword } from "@/lib/api/users"
import { ApiError } from "@/lib/api/client"

vi.mock("@/lib/api/users", () => ({ updatePassword: vi.fn() }))
vi.mock("@/lib/api/errors", () => ({ handleApiError: vi.fn() }))

const t = (key: string): string => key

describe("useUpdatePassword actions", () => {
  beforeEach(() => vi.clearAllMocks())

  it("toggles the three visibility switches", () => {
    const { result } = renderHook(() => useUpdatePassword(t))
    act(() => result.current.toggleShowCurrent())
    act(() => result.current.toggleShowNew())
    act(() => result.current.toggleShowConfirm())
    expect(result.current.showCurrent && result.current.showNew && result.current.showConfirm).toBe(true)
  })

  it("calls onAuthError when the session died during the update", async () => {
    vi.mocked(updatePassword).mockRejectedValue(new ApiError("TOKEN_EXPIRED", 401, "expired"))
    const onAuthError = vi.fn()
    const { result } = renderHook(() => useUpdatePassword(t, onAuthError))
    act(() => {
      result.current.setCurrentPassword("Old@1234")
      result.current.setNewPassword("NewPass@1")
      result.current.setConfirmPassword("NewPass@1")
    })

    await act(() => result.current.submit())

    expect(onAuthError).toHaveBeenCalledTimes(1)
    expect(result.current.phase).toBe("idle")
  })
})
