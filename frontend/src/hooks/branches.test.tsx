import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, act, waitFor } from "@testing-library/react"
import { renderToString } from "react-dom/server"
import { createElement } from "react"

vi.mock("next/navigation", () => ({
  useRouter: vi.fn(),
  useSearchParams: vi.fn(),
  usePathname: vi.fn(),
}))
vi.mock("@/lib/api/admin", () => ({
  listAdminUsers: vi.fn(),
  listAdminTopics: vi.fn(),
  changeUserRole: vi.fn(),
  resetUserPassword: vi.fn(),
  unlockUser: vi.fn(),
}))

import { useRouter, useSearchParams, usePathname } from "next/navigation"
import { useSelectedEvent } from "./useSelectedEvent"
import { useLoadingMessage } from "./useLoadingMessage"
import { useMediaQuery } from "./useMediaQuery"
import { useAdminUsers } from "./useAdminUsers"
import { useAdminTopics } from "./useAdminTopics"
import { useUserCard } from "./useUserCard"
import { listAdminUsers, listAdminTopics, changeUserRole } from "@/lib/api/admin"
import type { EventListItem } from "@/types/api"

const router = { replace: vi.fn() }

function event(id: number, slug = `event-${id}`): EventListItem {
  return { id, slug, name: `Event ${id}` } as EventListItem
}

describe("useSelectedEvent — URL resolution", () => {
  beforeEach(() => {
    router.replace = vi.fn()
    vi.mocked(useRouter).mockReturnValue(router as never)
    vi.mocked(usePathname).mockReturnValue("/en")
  })

  it("does nothing when the URL names no event", () => {
    vi.mocked(useSearchParams).mockReturnValue(new URLSearchParams("") as never)
    const { result } = renderHook(() => useSelectedEvent([event(1)]))
    expect(result.current.selectedEvent).toBeNull()
    expect(router.replace).not.toHaveBeenCalled()
  })

  it("resolves the URL slug only once, however often the events change", () => {
    vi.mocked(useSearchParams).mockReturnValue(new URLSearchParams("event=event-1") as never)
    const { result, rerender } = renderHook(({ events }) => useSelectedEvent(events), {
      initialProps: { events: [event(1)] },
    })
    expect(result.current.selectedEvent?.id).toBe(1)
    act(() => result.current.closeDetail())
    rerender({ events: [event(1), event(2)] })
    expect(result.current.selectedEvent).toBeNull()
  })
})

describe("useLoadingMessage", () => {
  it("returns no message when it has none to show", () => {
    const { result } = renderHook(() => useLoadingMessage(false, { messages: [] }))
    expect(result.current.message).toBeUndefined()
  })
})

describe("useMediaQuery on the server", () => {
  it("renders as not matching, because the server has no viewport", () => {
    function Probe() {
      return createElement("span", null, String(useMediaQuery("(min-width: 1px)")))
    }
    expect(renderToString(createElement(Probe))).toContain("false")
  })
})

describe("useAdminUsers — deleted filter", () => {
  it("asks for deleted users once the filter is applied", async () => {
    vi.mocked(listAdminUsers).mockResolvedValue({ data: [], meta: { total: 0, page: 1, page_size: 20, total_pages: 1 } } as never)
    const { result } = renderHook(() => useAdminUsers())
    await waitFor(() => expect(result.current.phase).toBe("ready"))
    act(() => result.current.toggleDeleted())
    act(() => result.current.apply())
    await waitFor(() => expect(listAdminUsers).toHaveBeenLastCalledWith(expect.objectContaining({ include_deleted: true })))
  })
})

describe("useAdminTopics — unknown failures", () => {
  it("maps a failure that is not an ApiError to the unknown error", async () => {
    vi.mocked(listAdminTopics).mockRejectedValue(new Error("boom"))
    const { result } = renderHook(() => useAdminTopics(vi.fn()))
    await waitFor(() => expect(result.current.phase).toBe("error"))
    expect(result.current.error).toBe("errors.UNKNOWN")
  })
})

describe("useUserCard — error without a code", () => {
  it("falls back to the unknown error for a plain Error", async () => {
    vi.mocked(changeUserRole).mockRejectedValue(new Error("plain"))
    const user = { id: 1, name: "A", email: "a@x.org", role: "moderator", created_at: "", locked_at: null, deleted_at: null }
    const { result } = renderHook(() => useUserCard(user, vi.fn(), vi.fn()))
    act(() => result.current.setSelectedRole("admin"))
    await act(() => result.current.submitRoleChange())
    expect(result.current.roleError).toBe("errors.UNKNOWN")
  })
})
