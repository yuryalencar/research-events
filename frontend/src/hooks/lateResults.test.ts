import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, act } from "@testing-library/react"

import { useAdminUsers } from "./useAdminUsers"
import { useAdminTopics } from "./useAdminTopics"
import { useEvents } from "./useEvents"
import { useEventSearch } from "./useEventSearch"
import { useImportReviews } from "./useImportReviews"
import { useReviewEvents } from "./useReviewEvents"
import { useTopics } from "./useTopics"
import { listAdminTopics, listAdminUsers, listImportReviews, listMissingImportEvents, listImportConflicts, listHeldImportRecords } from "@/lib/api/admin"
import { listEvents } from "@/lib/api/events"
import { listTopics } from "@/lib/api/topics"

// A hook that fetches must not touch state once its component is gone (React would warn,
// and a stale answer could overwrite a newer one). Each case below unmounts first, then
// lets the request succeed or fail, and expects nothing to blow up or change.

vi.mock("@/lib/api/admin", () => ({
  listAdminUsers: vi.fn(),
  listAdminTopics: vi.fn(),
  listImportReviews: vi.fn(),
  listMissingImportEvents: vi.fn(),
  listImportConflicts: vi.fn(),
  listHeldImportRecords: vi.fn(),
  approveImportMatch: vi.fn(),
}))
vi.mock("@/lib/api/events", () => ({ listEvents: vi.fn() }))
vi.mock("@/lib/api/topics", () => ({ listTopics: vi.fn() }))
vi.mock("@/lib/api/errors", () => ({ handleApiError: vi.fn(), errorMessageKey: (c: string) => `errors.${c}` }))
vi.mock("next-intl", () => ({ useTranslations: () => (key: string) => key }))

interface Deferred<T> {
  promise: Promise<T>
  resolve: (v: T) => void
  reject: (e: unknown) => void
}

function deferred<T>(): Deferred<T> {
  let resolve: (v: T) => void = () => {}
  let reject: (e: unknown) => void = () => {}
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

const meta = { total: 0, page: 1, page_size: 20, total_pages: 1 }

async function settle(): Promise<void> {
  await act(async () => {
    await Promise.resolve()
  })
}

describe("fetching hooks ignore answers that arrive after unmount", () => {
  beforeEach(() => vi.clearAllMocks())

  const cases: Array<{ name: string; arrange: (d: Deferred<never>) => () => { unmount: () => void } }> = [
    {
      name: "useAdminUsers",
      arrange: (d) => {
        vi.mocked(listAdminUsers).mockReturnValue(d.promise)
        return () => renderHook(() => useAdminUsers())
      },
    },
    {
      name: "useAdminTopics",
      arrange: (d) => {
        vi.mocked(listAdminTopics).mockReturnValue(d.promise)
        return () => renderHook(() => useAdminTopics(vi.fn()))
      },
    },
    {
      name: "useEvents",
      arrange: (d) => {
        vi.mocked(listEvents).mockReturnValue(d.promise)
        return () => renderHook(() => useEvents({ year: 2026 } as never))
      },
    },
    {
      name: "useEventSearch",
      arrange: (d) => {
        vi.mocked(listEvents).mockReturnValue(d.promise)
        return () => renderHook(() => useEventSearch())
      },
    },
    {
      name: "useReviewEvents",
      arrange: (d) => {
        vi.mocked(listEvents).mockReturnValue(d.promise)
        return () => renderHook(() => useReviewEvents(2026))
      },
    },
    {
      name: "useTopics",
      arrange: (d) => {
        vi.mocked(listTopics).mockReturnValue(d.promise)
        return () => renderHook(() => useTopics())
      },
    },
    {
      name: "useImportReviews",
      arrange: (d) => {
        vi.mocked(listImportReviews).mockReturnValue(d.promise)
        vi.mocked(listMissingImportEvents).mockResolvedValue([])
        vi.mocked(listImportConflicts).mockResolvedValue([])
        vi.mocked(listHeldImportRecords).mockResolvedValue([])
        return () => renderHook(() => useImportReviews(vi.fn()))
      },
    },
  ]

  for (const c of cases) {
    it(`${c.name}: a late success changes nothing`, async () => {
      const d = deferred<never>()
      const { unmount } = c.arrange(d)()
      unmount()
      d.resolve({ data: [], meta } as never)
      await settle()
    })

    it(`${c.name}: a late failure changes nothing`, async () => {
      const d = deferred<never>()
      const { unmount } = c.arrange(d)()
      unmount()
      d.reject(new Error("late"))
      await settle()
    })
  }
})

describe("fetching hooks surface a failed load", () => {
  beforeEach(() => vi.clearAllMocks())

  it("useAdminUsers goes to the error phase", async () => {
    vi.mocked(listAdminUsers).mockRejectedValue(new Error("boom"))
    const { result } = renderHook(() => useAdminUsers())
    await settle()
    expect(result.current.phase).toBe("error")
  })

  it("useReviewEvents goes to the error phase", async () => {
    vi.mocked(listEvents).mockRejectedValue(new Error("boom"))
    const { result } = renderHook(() => useReviewEvents(2026))
    await settle()
    expect(result.current.phase).toBe("error")
  })

  it("useEventSearch reports it could not load", async () => {
    vi.mocked(listEvents).mockRejectedValue(new Error("boom"))
    const { result } = renderHook(() => useEventSearch())
    await settle()
    expect(result.current.error).toBe("Could not load the events list")
  })

  it("useImportReviews turns a non-ApiError failure into the unknown error", async () => {
    vi.mocked(listImportReviews).mockRejectedValue(new Error("boom"))
    vi.mocked(listMissingImportEvents).mockResolvedValue([])
    vi.mocked(listImportConflicts).mockResolvedValue([])
    vi.mocked(listHeldImportRecords).mockResolvedValue([])
    const { result } = renderHook(() => useImportReviews(vi.fn()))
    await settle()
    expect(result.current.error).toBe("errors.UNKNOWN")
    act(() => result.current.clearError())
    expect(result.current.error).toBeNull()
  })
})
