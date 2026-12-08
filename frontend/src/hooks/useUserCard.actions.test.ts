import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, act } from "@testing-library/react"

import { useUserCard } from "./useUserCard"
import { changeUserRole, resetUserPassword, unlockUser } from "@/lib/api/admin"
import { ApiError } from "@/lib/api/client"
import type { AdminUserListItem } from "@/types/api"

vi.mock("@/lib/api/admin", () => ({
  changeUserRole: vi.fn(),
  resetUserPassword: vi.fn(),
  unlockUser: vi.fn(),
}))

const user: AdminUserListItem = {
  id: 5, name: "Bo", email: "bo@example.org", role: "moderator",
  created_at: "2026-01-01T00:00:00Z", locked_at: "2026-02-01T00:00:00Z", deleted_at: null,
}

function setup() {
  const onRoleChanged = vi.fn()
  const onUnlocked = vi.fn()
  const hook = renderHook(() => useUserCard(user, onRoleChanged, onUnlocked))
  return { ...hook, onRoleChanged, onUnlocked }
}

describe("useUserCard", () => {
  beforeEach(() => vi.clearAllMocks())

  it("starts collapsed, locked and with the user's own role", () => {
    const { result } = setup()
    expect(result.current.isExpanded).toBe(false)
    expect(result.current.isLocked).toBe(true)
    expect(result.current.currentRole).toBe("moderator")
    expect(result.current.canApplyRole).toBe(false)
  })

  it("toggles the card and the two password visibility switches", () => {
    const { result } = setup()
    act(() => result.current.toggleExpanded())
    act(() => result.current.toggleShowNew())
    act(() => result.current.toggleShowConfirm())
    expect(result.current.isExpanded).toBe(true)
    expect(result.current.showNew).toBe(true)
    expect(result.current.showConfirm).toBe(true)
  })

  describe("role change", () => {
    it("does nothing while the selected role equals the current one", async () => {
      const { result } = setup()
      await act(() => result.current.submitRoleChange())
      expect(changeUserRole).not.toHaveBeenCalled()
    })

    it("applies the new role, tells the parent and closes the confirmation", async () => {
      vi.mocked(changeUserRole).mockResolvedValue({} as never)
      const { result, onRoleChanged } = setup()
      act(() => result.current.setSelectedRole("admin"))
      act(() => result.current.openRoleConfirm())
      expect(result.current.roleConfirmOpen).toBe(true)

      await act(() => result.current.submitRoleChange())

      expect(changeUserRole).toHaveBeenCalledWith(5, "admin")
      expect(result.current.currentRole).toBe("admin")
      expect(result.current.rolePhase).toBe("success")
      expect(result.current.roleConfirmOpen).toBe(false)
      expect(onRoleChanged).toHaveBeenCalledWith("admin")
    })

    it("keeps the old role and shows a translated error when the change fails", async () => {
      vi.mocked(changeUserRole).mockRejectedValue(new ApiError("FORBIDDEN", 403, "no"))
      const { result } = setup()
      act(() => result.current.setSelectedRole("admin"))

      await act(() => result.current.submitRoleChange())

      expect(result.current.rolePhase).toBe("error")
      expect(result.current.roleError).toMatch(/^errors\./)
      expect(result.current.selectedRole).toBe("moderator")
    })

    it("falls back to the unknown error for something that is not an Error", async () => {
      vi.mocked(changeUserRole).mockRejectedValue("boom")
      const { result } = setup()
      act(() => result.current.setSelectedRole("admin"))
      await act(() => result.current.submitRoleChange())
      expect(result.current.roleError).toBe("errors.UNKNOWN")
    })

    it("closes the confirmation without applying", () => {
      const { result } = setup()
      act(() => result.current.openRoleConfirm())
      act(() => result.current.closeRoleConfirm())
      expect(result.current.roleConfirmOpen).toBe(false)
    })
  })

  describe("password reset", () => {
    function fill(result: ReturnType<typeof setup>["result"], pw = "NewPass@1", confirm = "NewPass@1") {
      act(() => result.current.setNewPassword(pw))
      act(() => result.current.setConfirmPassword(confirm))
    }

    it("flags a mismatch only once the confirmation has text", () => {
      const { result } = setup()
      expect(result.current.passwordMismatch).toBe(false)
      fill(result, "NewPass@1", "other")
      expect(result.current.passwordMismatch).toBe(true)
      expect(result.current.canApplyPassword).toBe(false)
    })

    it("does nothing while the password is not valid", async () => {
      const { result } = setup()
      await act(() => result.current.submitPasswordReset())
      expect(resetUserPassword).not.toHaveBeenCalled()
    })

    it("resets the password and clears both fields", async () => {
      vi.mocked(resetUserPassword).mockResolvedValue({} as never)
      const { result } = setup()
      fill(result)
      act(() => result.current.openPasswordConfirm())

      await act(() => result.current.submitPasswordReset())

      expect(resetUserPassword).toHaveBeenCalledWith(5, { new_password: "NewPass@1", new_password_confirmation: "NewPass@1" })
      expect(result.current.passwordPhase).toBe("success")
      expect(result.current.newPassword).toBe("")
      expect(result.current.confirmPassword).toBe("")
      expect(result.current.passwordConfirmOpen).toBe(false)
    })

    it("keeps the typed password and shows an error when the reset fails", async () => {
      vi.mocked(resetUserPassword).mockRejectedValue(new ApiError("INTERNAL_ERROR", 500, "boom"))
      const { result } = setup()
      fill(result)
      await act(() => result.current.submitPasswordReset())
      expect(result.current.passwordPhase).toBe("error")
      expect(result.current.passwordError).toBe("errors.INTERNAL_ERROR")
      expect(result.current.newPassword).toBe("NewPass@1")
    })

    it("closes the confirmation without applying", () => {
      const { result } = setup()
      act(() => result.current.openPasswordConfirm())
      act(() => result.current.closePasswordConfirm())
      expect(result.current.passwordConfirmOpen).toBe(false)
    })
  })

  describe("unlock", () => {
    it("unlocks the account and tells the parent", async () => {
      vi.mocked(unlockUser).mockResolvedValue({} as never)
      const { result, onUnlocked } = setup()
      await act(() => result.current.submitUnlock())
      expect(result.current.isLocked).toBe(false)
      expect(result.current.unlockPhase).toBe("success")
      expect(onUnlocked).toHaveBeenCalled()
    })

    it("stays locked and shows an error when unlocking fails", async () => {
      vi.mocked(unlockUser).mockRejectedValue(new ApiError("INTERNAL_ERROR", 500, "boom"))
      const { result } = setup()
      await act(() => result.current.submitUnlock())
      expect(result.current.isLocked).toBe(true)
      expect(result.current.unlockPhase).toBe("error")
      expect(result.current.unlockError).toBe("errors.INTERNAL_ERROR")
    })
  })
})
