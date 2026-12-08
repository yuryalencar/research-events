import { describe, it, expect, beforeEach } from "vitest"
import { renderHook } from "@testing-library/react"

import { useStoredEvent } from "@/hooks/useStoredEvent"

const KEY = "stored_event_test"

describe("useStoredEvent", () => {
  beforeEach(() => {
    sessionStorage.clear()
  })

  it("returns the parsed event when sessionStorage holds one", () => {
    sessionStorage.setItem(KEY, JSON.stringify({ id: 7, slug: "icse-2026" }))

    const { result } = renderHook(() => useStoredEvent(KEY))

    expect(result.current.status).toBe("ready")
    expect(result.current.event).toMatchObject({ id: 7, slug: "icse-2026" })
  })

  it("reports missing when nothing is stored", () => {
    const { result } = renderHook(() => useStoredEvent(KEY))

    expect(result.current).toEqual({ event: null, status: "missing" })
  })

  it("reports missing when the stored value is not valid JSON", () => {
    sessionStorage.setItem(KEY, "{not json")

    const { result } = renderHook(() => useStoredEvent(KEY))

    expect(result.current).toEqual({ event: null, status: "missing" })
  })
})
