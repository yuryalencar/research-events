import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, act } from "@testing-library/react"

import { useSubmitWizard } from "./useSubmitWizard"
import type { WizardFormData } from "./useSubmitWizard"
import { submitEvent } from "@/lib/api/events"
import { ApiError } from "@/lib/api/client"

vi.mock("@/lib/api/events", () => ({ submitEvent: vi.fn() }))

const valid: Partial<WizardFormData> = {
  submitterName: "Alice",
  submitterEmail: "alice@example.com",
  name: "ICSE",
  slug: "ICSE2026",
  topics: ["software-engineering"],
  startDate: "2026-05-01",
  endDate: "2026-05-05",
  websiteUrl: "https://icse2026.org",
  country: "Brazil",
  city: "Rio",
  latitude: -22.9,
  longitude: -43.2,
}

function wizard(overrides: Partial<WizardFormData> = {}) {
  const hook = renderHook(() => useSubmitWizard())
  act(() => {
    for (const [k, v] of Object.entries({ ...valid, ...overrides })) {
      hook.result.current.updateField(k as keyof WizardFormData, v)
    }
  })
  return hook
}

describe("useSubmitWizard validation", () => {
  beforeEach(() => {
    vi.mocked(submitEvent).mockReset()
  })

  const cases: Array<[string, Partial<WizardFormData>, string]> = [
    ["a malformed email", { submitterEmail: "not-an-email" }, "submitterEmail"],
    ["an empty event name", { name: "  " }, "name"],
    ["a full name over the limit", { fullName: "x".repeat(1000) }, "fullName"],
    ["a summary over the limit", { summary: "x".repeat(1000) }, "summary"],
    ["a note over the limit", { note: "x".repeat(1000) }, "note"],
    ["an empty slug", { slug: "" }, "slug"],
    ["no topic", { topics: [] }, "topics"],
    ["too many topics", { topics: ["a", "b", "c", "d", "e", "f", "g"] }, "topics"],
    ["no start date", { startDate: "" }, "startDate"],
    ["no end date", { endDate: "" }, "endDate"],
    ["an empty website", { websiteUrl: "" }, "websiteUrl"],
    ["a website without http(s)", { websiteUrl: "ftp://x.org" }, "websiteUrl"],
    ["no country", { country: "" }, "country"],
    ["an empty city", { city: " " }, "city"],
    ["no pin on the map", { latitude: null, longitude: null }, "location"],
  ]

  for (const [label, override, field] of cases) {
    it(`rejects ${label}`, () => {
      const { result } = wizard(override)
      let ok = true
      act(() => {
        ok = result.current.validateStep2()
      })
      expect(ok).toBe(false)
      expect(result.current.errors[field]).toBeTruthy()
    })
  }

  it("accepts a complete form", () => {
    const { result } = wizard()
    let ok = false
    act(() => {
      ok = result.current.validateStep2()
    })
    expect(ok).toBe(true)
  })

  describe("submit", () => {
    it("sends tier, optional text and deadlines, and drops deadlines when skipped", async () => {
      vi.mocked(submitEvent).mockResolvedValue({ id: 1 } as never)
      const { result } = wizard({ tier: "A*", fullName: " Full ", summary: "S", note: "N" })
      act(() => result.current.addDeadline())
      const id = result.current.formData.deadlines[0].id
      act(() => result.current.updateDeadline(id, "date", "2026-01-01"))

      await act(() => result.current.submit())
      const withDeadlines = vi.mocked(submitEvent).mock.calls[0][0]
      expect(withDeadlines).toMatchObject({ tier: "A*", full_name: "Full", summary: "S", note: "N" })
      expect(withDeadlines.deadlines).toHaveLength(1)

      await act(() => result.current.submit(true))
      expect(vi.mocked(submitEvent).mock.calls[1][0].deadlines).toEqual([])
    })

    it("removes a deadline row", () => {
      const { result } = wizard()
      act(() => result.current.addDeadline())
      const id = result.current.formData.deadlines[0].id
      act(() => result.current.removeDeadline(id))
      expect(result.current.formData.deadlines).toHaveLength(0)
    })

    it("shows the server message in a banner for other API errors (429)", async () => {
      vi.mocked(submitEvent).mockRejectedValue(new ApiError("RATE_LIMITED", 429, "slow down"))
      const { result } = wizard()
      await act(async () => {
        await result.current.submit(true)
      })
      expect(result.current.bannerError).toBe("slow down")
      expect(result.current.isSubmitting).toBe(false)
    })

    it("shows a generic banner for a failure that is not an ApiError", async () => {
      vi.mocked(submitEvent).mockRejectedValue(new Error("network"))
      const { result } = wizard()
      await act(async () => {
        await result.current.submit(true)
      })
      expect(result.current.bannerError).toMatch(/unexpected error/i)
    })
  })
})
