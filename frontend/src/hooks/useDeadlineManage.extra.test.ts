import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, act } from "@testing-library/react"

import { useDeadlineManage } from "./useDeadlineManage"
import { cancelDeadline, supersedeDeadline, addDeadlines } from "@/lib/api/events"
import type { DeadlineResponse, EventListItem, DeadlineType } from "@/types/api"

vi.mock("@/lib/api/events", () => ({
  cancelDeadline: vi.fn(),
  supersedeDeadline: vi.fn(),
  addDeadlines: vi.fn(),
  // keep other exports from the module intact
  listEvents: vi.fn(),
  submitEvent: vi.fn(),
}))

// --- Fixtures ---

function makeDeadline(overrides: Partial<DeadlineResponse> = {}): DeadlineResponse {
  return {
    id: 1,
    type: "abstract",
    description: "Research track",
    date: "2026-09-01",
    time: null,
    timezone: null,
    is_optional: false,
    is_active: true,
    superseded_by_id: null,
    ...overrides,
  }
}

function makeEvent(deadlines: DeadlineResponse[] = []): EventListItem {
  return {
    id: 1,
    name: "ICSE 2026",
    full_name: "",
    summary: "",
    note: "",
    slug: "ICSE2026",
    country: "Brazil",
    city: "São Paulo",
    latitude: -23.55,
    longitude: -46.63,
    start_date: "2026-05-01",
    end_date: "2026-11-30",
    website_url: "https://icse2026.org",
    topics: [{ id: 1, slug: "computer-science", name: "Computer Science" }],
    status: "approved",
    tier: "A*",
    year: 2026,
    created_by: { id: 1, name: "Alice", email: "alice@example.com" },
    last_updated_by: { id: 1, name: "Alice", email: "alice@example.com" },
    imported_from: null,
    deadlines,
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
  }
}

// --- Extra paths ---

describe("useDeadlineManage — extra paths", () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const done = makeEvent([])
    vi.mocked(supersedeDeadline).mockResolvedValue(done)
    vi.mocked(addDeadlines).mockResolvedValue(done)
  })

  function fillContributor(result: { current: ReturnType<typeof useDeadlineManage> }): void {
    act(() => {
      result.current.updateContributor("name", "Alice")
      result.current.updateContributor("email", "alice@example.com")
    })
  }

  it("ignores start, revert supersede and revert cancel for a deadline that is not active", () => {
    const { result } = renderHook(() => useDeadlineManage(makeEvent([makeDeadline({ id: 1 })])))
    act(() => {
      result.current.startSupersede(99)
      result.current.revertSupersede(99)
      result.current.revertCancel(99)
    })
    expect(result.current.deadlineStates[99]).toBeUndefined()
  })

  it("sends time and timezone when a superseding edit includes them", async () => {
    const { result } = renderHook(() => useDeadlineManage(makeEvent([makeDeadline({ id: 10, date: "2026-09-01" })])))
    fillContributor(result)
    act(() => {
      result.current.startSupersede(10)
      result.current.updateSupersede(10, "date", "2026-10-01")
      result.current.updateSupersede(10, "time", "23:59")
      result.current.updateSupersede(10, "timezone", "AoE")
    })

    await act(async () => {
      await result.current.submitChanges()
    })

    expect(supersedeDeadline).toHaveBeenCalledWith(1, 10, expect.objectContaining({ date: "2026-10-01", time: "23:59", timezone: "AoE" }))
  })

  it("sends time and timezone for a new deadline that has them", async () => {
    const { result } = renderHook(() => useDeadlineManage(makeEvent([])))
    fillContributor(result)
    act(() => result.current.addNewDeadline())
    const localId = result.current.newDeadlines[0].localId
    act(() => {
      result.current.updateNewDeadline(localId, "type", "paper")
      result.current.updateNewDeadline(localId, "description", "Main")
      result.current.updateNewDeadline(localId, "date", "2026-04-01")
      result.current.updateNewDeadline(localId, "time", "12:00")
      result.current.updateNewDeadline(localId, "timezone", "UTC")
    })

    await act(async () => {
      await result.current.submitChanges()
    })

    expect(addDeadlines).toHaveBeenCalledWith(1, expect.objectContaining({
      deadlines: [expect.objectContaining({ time: "12:00", timezone: "UTC" })],
    }))
  })

  it("reports a network error when the failure is not an ApiError", async () => {
    vi.mocked(addDeadlines).mockRejectedValue(new Error("offline"))
    const { result } = renderHook(() => useDeadlineManage(makeEvent([])))
    fillContributor(result)
    act(() => result.current.addNewDeadline())
    const localId = result.current.newDeadlines[0].localId
    act(() => {
      result.current.updateNewDeadline(localId, "type", "paper")
      result.current.updateNewDeadline(localId, "description", "Main")
      result.current.updateNewDeadline(localId, "date", "2026-04-01")
    })

    await act(async () => {
      await result.current.submitChanges()
    })

    expect(result.current.apiError).toBe("NETWORK_ERROR")
    expect(result.current.pageState).toBe("editing")
  })

  it("ignores a superseding card whose original deadline vanished", async () => {
    const { rerender, result } = renderHook(({ ev }) => useDeadlineManage(ev), {
      initialProps: { ev: makeEvent([makeDeadline({ id: 10 })]) },
    })
    fillContributor(result)
    act(() => result.current.startSupersede(10))
    rerender({ ev: makeEvent([]) })
    await act(async () => {
      await result.current.submitChanges()
    })
    expect(supersedeDeadline).not.toHaveBeenCalled()
  })
})
