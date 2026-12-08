import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, waitFor, act } from "@testing-library/react"

import { useImportRuns } from "./useImportRuns"
import { listImportRuns, getImportRun } from "@/lib/api/admin"
import { ApiError } from "@/lib/api/client"
import type { ImportRunDetail, ImportRunSummary } from "@/types/api"

vi.mock("@/lib/api/admin", () => ({
  listImportRuns: vi.fn(),
  getImportRun: vi.fn(),
}))

function summary(id: number): ImportRunSummary {
  return {
    id,
    source: "se-deadlines",
    mode: "apply",
    status: "succeeded",
    commit: "abc123",
    error: "",
    started_at: "2026-12-08T00:00:00Z",
    finished_at: "2026-12-08T00:01:00Z",
    discovered: 3,
    created: 2,
    updated: 0,
    held_for_review: 1,
    failed: 0,
  }
}

function detail(id: number): ImportRunDetail {
  return { ...summary(id), report: { unchanged: 0, conflicts: 0, duplicates: 0, skipped: 0, missing: 0, records: [{ name: "ICSE", outcome: "created" }] } }
}

beforeEach(() => {
  vi.resetAllMocks()
})

describe("useImportRuns", () => {
  it("loads the list of runs", async () => {
    vi.mocked(listImportRuns).mockResolvedValue([summary(2), summary(1)])
    const { result } = renderHook(() => useImportRuns(vi.fn()))
    expect(result.current.phase).toBe("loading")
    await waitFor(() => expect(result.current.phase).toBe("ready"))
    expect(result.current.runs.map((r) => r.id)).toEqual([2, 1])
  })

  it("reports a load failure as an i18n key and signals auth errors", async () => {
    vi.mocked(listImportRuns).mockRejectedValue(new ApiError("TOKEN_EXPIRED", 401, "x"))
    const onAuthError = vi.fn()
    const { result } = renderHook(() => useImportRuns(onAuthError))
    await waitFor(() => expect(result.current.phase).toBe("error"))
    expect(result.current.error).toMatch(/^errors\./)
    expect(onAuthError).toHaveBeenCalled()
  })

  it("opens a run's report on demand and closes it again", async () => {
    vi.mocked(listImportRuns).mockResolvedValue([summary(1)])
    vi.mocked(getImportRun).mockResolvedValue(detail(1))
    const { result } = renderHook(() => useImportRuns(vi.fn()))
    await waitFor(() => expect(result.current.phase).toBe("ready"))

    await act(async () => {
      await result.current.toggleReport(1)
    })
    expect(result.current.openRunId).toBe(1)
    expect(result.current.report?.report?.records?.[0].name).toBe("ICSE")

    await act(async () => {
      await result.current.toggleReport(1)
    })
    expect(result.current.openRunId).toBeNull()
    expect(result.current.report).toBeNull()
  })

  it("opens the report of a run that died before reading any record (records is null)", async () => {
    vi.mocked(listImportRuns).mockResolvedValue([summary(1)])
    vi.mocked(getImportRun).mockResolvedValue({ ...summary(1), report: { unchanged: 0, conflicts: 0, duplicates: 0, skipped: 0, missing: 0, records: null } })
    const { result } = renderHook(() => useImportRuns(vi.fn()))
    await waitFor(() => expect(result.current.phase).toBe("ready"))

    await act(async () => {
      await result.current.toggleReport(1)
    })
    expect(result.current.openRunId).toBe(1)
    expect(result.current.report?.report?.records).toBeNull()
  })

  it("keeps the report closed and sets an error when it cannot be loaded", async () => {
    vi.mocked(listImportRuns).mockResolvedValue([summary(1)])
    vi.mocked(getImportRun).mockRejectedValue(new ApiError("IMPORT_RUN_NOT_FOUND", 404, "x"))
    const { result } = renderHook(() => useImportRuns(vi.fn()))
    await waitFor(() => expect(result.current.phase).toBe("ready"))

    await act(async () => {
      await result.current.toggleReport(1)
    })
    expect(result.current.openRunId).toBeNull()
    expect(result.current.error).toBe("errors.IMPORT_RUN_NOT_FOUND")
  })
})
