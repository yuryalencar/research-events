import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, act } from "@testing-library/react"

import { useSubmitWizard } from "./useSubmitWizard"
import { submitEvent } from "@/lib/api/events"
import { ApiError } from "@/lib/api/client"
import type { SubmitEventResult } from "@/types/api"

// Validation now stores its errors in React state, so it must run inside act() for the
// re-rendered errors to be visible; this returns the validity flag it computed.
function runValidation(result: { current: { validateStep2: () => boolean } }): boolean {
  let valid = false
  act(() => {
    valid = result.current.validateStep2()
  })
  return valid
}

vi.mock("@/lib/api/events", () => ({
  submitEvent: vi.fn(),
}))

// --- Fixtures ---

// Complete valid Step 2 data; individual tests override the field under test.
const validStep2Data = {
  submitterName: "Alice",
  submitterEmail: "alice@example.com",
  name: "International Conference on Software Engineering 2026",
  slug: "ICSE2026",
  topics: ["computer-science", "software-engineering"] as string[],
  tier: "" as const,
  startDate: "2026-05-01",
  endDate: "2026-05-05",
  websiteUrl: "https://icse2026.org",
  country: "Brazil",
  city: "São Paulo",
  latitude: -23.55 as number | null,
  longitude: -46.63 as number | null,
}

const mockSubmitResult: SubmitEventResult = {
  id: 1,
  name: "International Conference on Software Engineering 2026",
  full_name: "",
  summary: "",
  note: "",
  slug: "ICSE2026",
  country: "Brazil",
  city: "São Paulo",
  latitude: -23.55,
  longitude: -46.63,
  start_date: "2026-05-01",
  end_date: "2026-05-05",
  website_url: "https://icse2026.org",
  topics: [{ id: 1, slug: "computer-science", name: "Computer Science" }],
  tier: "unranked",
  status: "pending",
  created_by: { id: 1, name: "Alice", email: "alice@example.com" },
  deadlines: [],
  created_at: "2026-01-01T00:00:00Z",
}

// Populate all Step 2 fields in a single act() block.
function fillStep2(result: ReturnType<typeof useSubmitWizard>): void {
  Object.entries(validStep2Data).forEach(([key, value]) =>
    result.updateField(key as Parameters<typeof result.updateField>[0], value)
  )
}

// --- Tests ---

describe("useSubmitWizard", () => {
  beforeEach(() => {
    vi.mocked(submitEvent).mockReset()
  })

  // --- validateStep2 ---
  // Spec: "Client-side validation (on 'Continue to Step 3')"

  it("validateStep2 returns false and sets error when submitter name is empty", () => {
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.updateField("submitterName", "")
    })

    expect(runValidation(result)).toBe(false)
    expect(result.current.errors.submitterName).toBeTruthy()
  })

  it("validateStep2 returns false and sets error when submitter email is empty", () => {
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.updateField("submitterEmail", "")
    })

    expect(runValidation(result)).toBe(false)
    expect(result.current.errors.submitterEmail).toBeTruthy()
  })

  it("validateStep2 returns false and sets error when slug contains invalid characters", () => {
    // Spec: "Slug matches ^[A-Za-z0-9_-]+$"
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.updateField("slug", "ICSE 2026!")
    })

    expect(runValidation(result)).toBe(false)
    expect(result.current.errors.slug).toBeTruthy()
  })

  it("validateStep2 returns false and sets error when end date is before start date", () => {
    // Spec: "End date ≥ start date"
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.updateField("endDate", "2026-04-01")
    })

    expect(runValidation(result)).toBe(false)
    expect(result.current.errors.endDate).toBeTruthy()
  })

  it("validateStep2 returns false and sets error when latitude is null (no pin dropped)", () => {
    // Spec: "Lat/lng must be set (pin dropped on map)"
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.updateField("latitude", null)
    })

    expect(runValidation(result)).toBe(false)
    expect(result.current.errors.location).toBeTruthy()
  })

  it("validateStep2 returns false and sets a topics error when no Topic is chosen", () => {
    // Ticket #2: an Event needs at least one Topic.
    const { result } = renderHook(() => useSubmitWizard())
    act(() => fillStep2(result.current))
    act(() => result.current.updateField("topics", []))

    expect(runValidation(result)).toBe(false)
    expect(result.current.errors.topics).toBeTruthy()
  })

  it("validateStep2 returns false and sets a topics error when more than 5 Topics are chosen", () => {
    const { result } = renderHook(() => useSubmitWizard())
    act(() => fillStep2(result.current))
    act(() => result.current.updateField("topics", ["a", "b", "c", "d", "e", "f"]))

    expect(runValidation(result)).toBe(false)
    expect(result.current.errors.topics).toBeTruthy()
  })

  it("starts with no Topic chosen, so the contributor must pick one", () => {
    const { result } = renderHook(() => useSubmitWizard())

    expect(result.current.formData.topics).toEqual([])
  })

  it("validateStep2 returns true and clears errors for a fully valid payload", () => {
    const { result } = renderHook(() => useSubmitWizard())

    act(() => fillStep2(result.current))

    expect(runValidation(result)).toBe(true)
    expect(Object.keys(result.current.errors)).toHaveLength(0)
  })

  // --- submit ---
  // Spec: "POST /api/v1/events/submit called with correct payload shape"

  it("submit calls submitEvent with the correct payload shape", async () => {
    vi.mocked(submitEvent).mockResolvedValue(mockSubmitResult)
    const { result } = renderHook(() => useSubmitWizard())

    act(() => fillStep2(result.current))

    await act(async () => {
      await result.current.submit(true) // skipDeadlines = true → deadlines: []
    })

    expect(submitEvent).toHaveBeenCalledWith({
      name: validStep2Data.name,
      slug: validStep2Data.slug,
      country: validStep2Data.country,
      city: validStep2Data.city,
      latitude: validStep2Data.latitude,
      longitude: validStep2Data.longitude,
      start_date: validStep2Data.startDate,
      end_date: validStep2Data.endDate,
      website_url: validStep2Data.websiteUrl,
      topics: validStep2Data.topics,
      submitter: {
        name: validStep2Data.submitterName,
        email: validStep2Data.submitterEmail,
      },
      deadlines: [],
    })
  })

  // --- Full name, Summary and Note (issue #4) ---

  it("submit includes full_name, summary and note when provided", async () => {
    vi.mocked(submitEvent).mockResolvedValue(mockSubmitResult)
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.updateField("fullName", "Intl Conf on SE")
      result.current.updateField("summary", "About it.")
      result.current.updateField("note", "Abstract due Jan 15")
    })
    await act(async () => {
      await result.current.submit(true)
    })

    expect(submitEvent).toHaveBeenCalledWith(
      expect.objectContaining({ full_name: "Intl Conf on SE", summary: "About it.", note: "Abstract due Jan 15" }),
    )
  })

  it("submit omits full_name, summary and note when left blank", async () => {
    vi.mocked(submitEvent).mockResolvedValue(mockSubmitResult)
    const { result } = renderHook(() => useSubmitWizard())

    act(() => fillStep2(result.current))
    await act(async () => {
      await result.current.submit(true)
    })

    const payload = vi.mocked(submitEvent).mock.calls[0][0]
    expect(payload).not.toHaveProperty("full_name")
    expect(payload).not.toHaveProperty("summary")
    expect(payload).not.toHaveProperty("note")
  })

  it("validateStep2 rejects a summary over 280 characters and a note over 500", () => {
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.updateField("summary", "a".repeat(281))
      result.current.updateField("note", "a".repeat(501))
    })
    act(() => {
      result.current.validateStep2()
    })

    expect(result.current.errors.summary).toBeDefined()
    expect(result.current.errors.note).toBeDefined()
  })

  it("validateStep2 accepts a summary of exactly 280 characters and a note of exactly 500", () => {
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.updateField("summary", "a".repeat(280))
      result.current.updateField("note", "a".repeat(500))
    })

    let valid = false
    act(() => {
      valid = result.current.validateStep2()
    })
    expect(valid).toBe(true)
  })

  it("validateStep2 measures length after trimming, matching what is sent", () => {
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.updateField("summary", "a".repeat(280) + "   ")
    })

    let valid = false
    act(() => {
      valid = result.current.validateStep2()
    })
    expect(valid).toBe(true)
  })

  it("submit sets submittedEvent on 201 success", async () => {
    // Spec: "201 → success screen with event details"
    vi.mocked(submitEvent).mockResolvedValue(mockSubmitResult)
    const { result } = renderHook(() => useSubmitWizard())

    act(() => fillStep2(result.current))

    await act(async () => {
      await result.current.submit(true)
    })

    expect(result.current.submittedEvent).toEqual(mockSubmitResult)
  })

  it("submit sets slug error and returns to step 2 on 409", async () => {
    // Spec: "409 → Return to Step 2; slug field shows 'This slug is already taken'"
    vi.mocked(submitEvent).mockRejectedValue(
      new ApiError("EVENT_ALREADY_SUBMITTED", 409, "an event with this slug has already been submitted")
    )
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.goToStep(3)
    })

    await act(async () => {
      await result.current.submit(true)
    })

    expect(result.current.step).toBe(2)
    expect(result.current.errors.slug).toBeTruthy()
  })

  it("submit sets bannerError and returns to step 2 on 400", async () => {
    // Spec: "400 → Return to Step 2; per-field errors shown"
    vi.mocked(submitEvent).mockRejectedValue(
      new ApiError("VALIDATION_ERROR", 400, "website_url must be a valid URL")
    )
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.goToStep(3)
    })

    await act(async () => {
      await result.current.submit(true)
    })

    expect(result.current.step).toBe(2)
    expect(result.current.bannerError).toBeTruthy()
  })

  it("submit sets bannerError and stays on step 3 on 429", async () => {
    // Spec: "429 → banner on Step 3"
    vi.mocked(submitEvent).mockRejectedValue(
      new ApiError("RATE_LIMIT_EXCEEDED", 429, "too many submissions")
    )
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.goToStep(3)
    })

    await act(async () => {
      await result.current.submit(true)
    })

    expect(result.current.step).toBe(3)
    expect(result.current.bannerError).toBeTruthy()
  })

  it("submit sets bannerError and stays on step 3 on network error", async () => {
    // Spec: "Network error → banner on Step 3"
    vi.mocked(submitEvent).mockRejectedValue(
      new ApiError("NETWORK_ERROR", 0, "could not connect to the server")
    )
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      fillStep2(result.current)
      result.current.goToStep(3)
    })

    await act(async () => {
      await result.current.submit(true)
    })

    expect(result.current.step).toBe(3)
    expect(result.current.bannerError).toBeTruthy()
  })

  // --- Deadline management ---
  // Spec: "Step 3 allows adding/removing deadline rows"

  it("addDeadline appends a new empty deadline row", () => {
    const { result } = renderHook(() => useSubmitWizard())

    act(() => result.current.addDeadline())

    expect(result.current.formData.deadlines).toHaveLength(1)
    expect(result.current.formData.deadlines[0].type).toBe("")
    expect(result.current.formData.deadlines[0].description).toBe("")
    expect(result.current.formData.deadlines[0].date).toBe("")
  })

  it("removeDeadline removes the correct row by id", () => {
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      result.current.addDeadline()
      result.current.addDeadline()
    })

    const idToRemove = result.current.formData.deadlines[0].id

    act(() => result.current.removeDeadline(idToRemove))

    expect(result.current.formData.deadlines).toHaveLength(1)
    expect(result.current.formData.deadlines[0].id).not.toBe(idToRemove)
  })

  it("updateDeadline updates the correct field on the correct row", () => {
    const { result } = renderHook(() => useSubmitWizard())

    act(() => {
      result.current.addDeadline()
      result.current.addDeadline()
    })

    const targetId = result.current.formData.deadlines[1].id

    act(() => result.current.updateDeadline(targetId, "description", "Research track"))

    expect(result.current.formData.deadlines[1].description).toBe("Research track")
    expect(result.current.formData.deadlines[0].description).toBe("") // first row unchanged
  })
})
