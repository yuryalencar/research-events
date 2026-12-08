import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, act } from "@testing-library/react"

import { useReviewWizard, buildEventPatch } from "./useReviewWizard"
import { reviewEvent } from "@/lib/api/admin"
import type { EventListItem, EventTier } from "@/types/api"

vi.mock("@/lib/api/admin", () => ({
  reviewEvent: vi.fn(),
}))

// --- Fixtures ---

const makeEvent = (overrides: Partial<EventListItem> = {}): EventListItem => ({
  id: 7,
  name: "ICSE 2026",
  full_name: "",
  summary: "",
  note: "",
  slug: "icse-2026",
  country: "Canada",
  city: "Toronto",
  latitude: 43.65,
  longitude: -79.38,
  start_date: "2026-05-10",
  end_date: "2026-05-15",
  website_url: "https://icse2026.example.com",
  topics: [{ id: 2, slug: "software-engineering", name: "Software Engineering" }],
  status: "pending",
  tier: "A*",
  year: 2026,
  created_by: { id: 3, name: "Carol", email: "carol@example.com" },
  last_updated_by: { id: 3, name: "Carol", email: "carol@example.com" },
  imported_from: null,
  deadlines: [],
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
  ...overrides,
})

const makeUser = () =>
  ({ id: 1, name: "Admin User", role: "admin" as const, email: "admin@example.com" })

describe("buildEventPatch — remaining fields", () => {
  const event = makeEvent()
  const form = (over: Record<string, unknown>) => ({
    name: event.name, fullName: event.full_name, summary: event.summary, note: event.note,
    country: event.country, city: event.city, latitude: event.latitude, longitude: event.longitude,
    startDate: event.start_date, endDate: event.end_date, websiteUrl: event.website_url,
    topics: ["software-engineering"], tier: "" as const, ...over,
  })

  it("includes the summary and the country when they change", () => {
    expect(buildEventPatch(event, form({ summary: "New", country: "Brazil" }))).toEqual({ summary: "New", country: "Brazil" })
  })

  it("sends a tier that differs from the original and skips one that matches", () => {
    expect(buildEventPatch(event, form({ tier: "A" }))).toEqual({ tier: "A" })
    expect(buildEventPatch(event, form({ tier: "A*" }))).toBeUndefined()
  })

  it("treats a missing original tier as empty", () => {
    expect(buildEventPatch(makeEvent({ tier: undefined as never }), form({ tier: "B" }))).toEqual({ tier: "B" })
  })
})

describe("useReviewWizard — extra paths", () => {
  beforeEach(() => {
    vi.mocked(reviewEvent).mockReset()
  })

  it("rejects text fields that are over their limits", () => {
    const { result } = renderHook(() => useReviewWizard(makeEvent(), makeUser()))
    act(() => {
      result.current.updateField("fullName", "x".repeat(1000))
      result.current.updateField("summary", "x".repeat(1000))
      result.current.updateField("note", "x".repeat(1000))
    })
    let ok = true
    act(() => { ok = result.current.validateStep1() })
    expect(ok).toBe(false)
    expect(Object.keys(result.current.errors).sort()).toEqual(["fullName", "note", "summary"])
  })

  it("starts with an empty tier when the event has none", () => {
    const { result } = renderHook(() => useReviewWizard(makeEvent({ tier: undefined as never }), makeUser()))
    expect(result.current.formData.tier).toBe("")
  })

  it("approve without edits or a note sends just the action", async () => {
    vi.mocked(reviewEvent).mockResolvedValue(makeEvent({ status: "approved" }))
    const event = makeEvent()
    const { result } = renderHook(() => useReviewWizard(event, makeUser()))
    await act(async () => { await result.current.approve("  ") })
    expect(reviewEvent).toHaveBeenCalledWith(event.id, { action: "approve" })
  })

  it("approve shows the generic banner when the failure is not an Error", async () => {
    vi.mocked(reviewEvent).mockRejectedValue("boom")
    const { result } = renderHook(() => useReviewWizard(makeEvent(), makeUser()))
    await act(async () => { await result.current.approve("") })
    expect(result.current.bannerError).toBe("Unknown error")
  })

  it("reject carries the edits and shows the generic banner for a non-Error failure", async () => {
    vi.mocked(reviewEvent).mockRejectedValue("boom")
    const { result } = renderHook(() => useReviewWizard(makeEvent(), makeUser()))
    act(() => { result.current.updateField("city", "Vancouver") })
    await act(async () => { await result.current.reject("duplicate") })
    expect(reviewEvent).toHaveBeenCalledWith(7, { action: "reject", reason: "duplicate", event: { city: "Vancouver" } })
    expect(result.current.bannerError).toBe("Unknown error")
  })
})
