import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, waitFor, act } from "@testing-library/react"

import { useImportReviews } from "./useImportReviews"
import {
  listImportReviews,
  listMissingImportEvents,
  approveImportMatch,
  declineImportMatch,
  listHeldImportRecords,
  listImportConflicts,
  resolveImportConflict,
  reviewEvent,
} from "@/lib/api/admin"
import { ApiError } from "@/lib/api/client"
import type { HeldRecord, ImportConflict, ImportReview, MissingEvent } from "@/types/api"

vi.mock("@/lib/api/admin", () => ({
  listImportReviews: vi.fn(),
  listMissingImportEvents: vi.fn(),
  approveImportMatch: vi.fn(),
  declineImportMatch: vi.fn(),
  listHeldImportRecords: vi.fn(),
  listImportConflicts: vi.fn(),
  resolveImportConflict: vi.fn(),
  reviewEvent: vi.fn(),
}))

function review(id: number, kind: ImportReview["kind"]): ImportReview {
  return {
    id,
    kind,
    reason: "r",
    event: { id: id * 10, name: "ICSE", year: 2026, website_url: "https://new.example.org", status: "pending" },
    related_event: { id: id * 10 + 1, name: "ICSE", year: 2026, website_url: "https://old.example.org", status: "approved" },
    source_key: "se-deadlines",
    source_record_key: "icse-2026",
    created_at: "2026-12-08T00:00:00Z",
  }
}

function conflict(id: number): ImportConflict {
  return {
    id,
    field: "note",
    base_value: "old",
    current_value: "mine",
    upstream_value: "theirs",
    event: { id: 50, name: "ICSE", year: 2026, website_url: "https://x.example.org", status: "approved" },
    source_key: "se-deadlines",
    source_record_key: "icse-2026",
    created_at: "2026-12-08T00:00:00Z",
  }
}

function held(id: number): HeldRecord {
  return {
    id,
    name: "MSR",
    year: 2026,
    website_url: "https://msr.example.org",
    source_key: "se-deadlines",
    reasons: [{ code: "date", text: "date is TBD" }],
    created_at: "2026-12-08T00:00:00Z",
  }
}

function missingEvent(id: number): MissingEvent {
  return {
    event: { id, name: "FSE", year: 2026, website_url: "https://fse.example.org", status: "approved" },
    source: "se-deadlines",
    source_record_key: "fse-2026",
    missing_since: "2026-12-08T00:00:00Z",
  }
}

const noop = () => {}

async function loaded(onAuthError = noop) {
  vi.mocked(listImportReviews).mockResolvedValue([review(1, "url_change"), review(2, "duplicate")])
  vi.mocked(listMissingImportEvents).mockResolvedValue([missingEvent(7)])
  vi.mocked(listImportConflicts).mockResolvedValue([conflict(3), conflict(4)])
  vi.mocked(listHeldImportRecords).mockResolvedValue([held(9)])
  const hook = renderHook(() => useImportReviews(onAuthError))
  await waitFor(() => expect(hook.result.current.phase).toBe("ready"))
  return hook
}

describe("useImportReviews", () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(listImportConflicts).mockResolvedValue([])
    vi.mocked(listHeldImportRecords).mockResolvedValue([])
  })

  describe("loading", () => {
    it("starts loading, then exposes the open reviews", async () => {
      const { result } = await loaded()
      expect(result.current.reviews.map((r) => r.id)).toEqual([1, 2])
    })

    it("also exposes the Events missing upstream", async () => {
      const { result } = await loaded()
      expect(result.current.missing.map((m) => m.event.id)).toEqual([7])
    })

    it("moves to the error phase when the missing list cannot be loaded", async () => {
      vi.mocked(listImportReviews).mockResolvedValue([])
      vi.mocked(listMissingImportEvents).mockRejectedValue(new ApiError("INTERNAL_ERROR", 500, "boom"))
      const { result } = renderHook(() => useImportReviews(noop))
      await waitFor(() => expect(result.current.phase).toBe("error"))
    })

    it("moves to the error phase when the list cannot be loaded", async () => {
      vi.mocked(listMissingImportEvents).mockResolvedValue([])
      vi.mocked(listImportReviews).mockRejectedValue(new ApiError("INTERNAL_ERROR", 500, "boom"))
      const { result } = renderHook(() => useImportReviews(noop))
      await waitFor(() => expect(result.current.phase).toBe("error"))
    })

    it("calls onAuthError when the session is dead", async () => {
      const onAuthError = vi.fn()
      vi.mocked(listMissingImportEvents).mockResolvedValue([])
      vi.mocked(listImportReviews).mockRejectedValue(new ApiError("TOKEN_EXPIRED", 401, "expired"))
      renderHook(() => useImportReviews(onAuthError))
      await waitFor(() => expect(onAuthError).toHaveBeenCalledTimes(1))
    })
  })

  describe("approveMatch", () => {
    it("removes the approved review and resolves true", async () => {
      vi.mocked(approveImportMatch).mockResolvedValue(undefined)
      const { result } = await loaded()

      let ok = false
      await act(async () => {
        ok = await result.current.approveMatch(1)
      })

      expect(ok).toBe(true)
      expect(approveImportMatch).toHaveBeenCalledWith(1)
      expect(result.current.reviews.map((r) => r.id)).toEqual([2])
    })

    it("keeps the review and sets a translated error key when the approval fails", async () => {
      vi.mocked(approveImportMatch).mockRejectedValue(new ApiError("IMPORT_REVIEW_NOT_FOUND", 404, "gone"))
      const { result } = await loaded()

      let ok = true
      await act(async () => {
        ok = await result.current.approveMatch(1)
      })

      expect(ok).toBe(false)
      expect(result.current.error).toBe("errors.IMPORT_REVIEW_NOT_FOUND")
      expect(result.current.reviews).toHaveLength(2)
      expect(result.current.actingId).toBeNull()
    })
  })
  describe("conflicts and held records", () => {
    it("exposes the open conflicts and the held records", async () => {
      const { result } = await loaded()
      expect(result.current.conflicts.map((c) => c.id)).toEqual([3, 4])
      expect(result.current.held.map((h) => h.id)).toEqual([9])
    })
  })

  describe("declineMatch", () => {
    it("removes the declined review", async () => {
      vi.mocked(declineImportMatch).mockResolvedValue(undefined)
      const { result } = await loaded()

      let ok = false
      await act(async () => {
        ok = await result.current.declineMatch(1)
      })

      expect(ok).toBe(true)
      expect(declineImportMatch).toHaveBeenCalledWith(1)
      expect(result.current.reviews.map((r) => r.id)).toEqual([2])
    })

    it("keeps the review and reports a translated error on failure", async () => {
      vi.mocked(declineImportMatch).mockRejectedValue(new ApiError("IMPORT_REVIEW_NOT_FOUND", 404, "gone"))
      const { result } = await loaded()
      await act(async () => {
        await result.current.declineMatch(1)
      })
      expect(result.current.error).toBe("errors.IMPORT_REVIEW_NOT_FOUND")
      expect(result.current.reviews).toHaveLength(2)
    })
  })

  describe("resolveConflict", () => {
    it("sends the chosen side and removes the conflict", async () => {
      vi.mocked(resolveImportConflict).mockResolvedValue(undefined)
      const { result } = await loaded()

      let ok = false
      await act(async () => {
        ok = await result.current.resolveConflict(3, "upstream")
      })

      expect(ok).toBe(true)
      expect(resolveImportConflict).toHaveBeenCalledWith(3, "upstream")
      expect(result.current.conflicts.map((c) => c.id)).toEqual([4])
    })

    it("keeps the conflict and reports a translated error on failure", async () => {
      vi.mocked(resolveImportConflict).mockRejectedValue(new ApiError("IMPORT_CONFLICT_NOT_FOUND", 404, "gone"))
      const { result } = await loaded()
      await act(async () => {
        await result.current.resolveConflict(3, "current")
      })
      expect(result.current.error).toBe("errors.IMPORT_CONFLICT_NOT_FOUND")
      expect(result.current.conflicts).toHaveLength(2)
    })
  })

  describe("decideEvent", () => {
    it("approves the held Event and removes its review", async () => {
      vi.mocked(reviewEvent).mockResolvedValue({} as never)
      const { result } = await loaded()

      let ok = false
      await act(async () => {
        ok = await result.current.decideEvent(2, { action: "approve" })
      })

      expect(ok).toBe(true)
      expect(reviewEvent).toHaveBeenCalledWith(20, { action: "approve" })
      expect(result.current.reviews.map((r) => r.id)).toEqual([1])
    })

    it("rejects with a reason", async () => {
      vi.mocked(reviewEvent).mockResolvedValue({} as never)
      const { result } = await loaded()
      await act(async () => {
        await result.current.decideEvent(2, { action: "reject", reason: "duplicate" })
      })
      expect(reviewEvent).toHaveBeenCalledWith(20, { action: "reject", reason: "duplicate" })
    })

    it("keeps the review when the decision fails", async () => {
      vi.mocked(reviewEvent).mockRejectedValue(new ApiError("INTERNAL_ERROR", 500, "boom"))
      const { result } = await loaded()
      let ok = true
      await act(async () => {
        ok = await result.current.decideEvent(2, { action: "approve" })
      })
      expect(ok).toBe(false)
      expect(result.current.reviews).toHaveLength(2)
    })
  })
})
