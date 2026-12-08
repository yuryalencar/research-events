import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook } from "@testing-library/react"

import { useAuthRedirect } from "./useAuthRedirect"

const replace = vi.fn()

vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }))
vi.mock("next-intl", () => ({ useLocale: () => "pt" }))

describe("useAuthRedirect", () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
  })

  it("forgets the stored manage user and sends the visitor to the localized login page", () => {
    localStorage.setItem("manage_user", "{}")
    const { result } = renderHook(() => useAuthRedirect())

    result.current()

    expect(localStorage.getItem("manage_user")).toBeNull()
    expect(replace).toHaveBeenCalledWith("/pt/manage")
  })
})
