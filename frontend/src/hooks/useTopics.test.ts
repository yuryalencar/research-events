import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, waitFor } from "@testing-library/react"

import { useTopics } from "./useTopics"
import { listTopics } from "@/lib/api/topics"
import { handleApiError } from "@/lib/api/errors"
import type { Topic } from "@/types/api"

vi.mock("@/lib/api/topics", () => ({
  listTopics: vi.fn(),
}))

vi.mock("@/lib/api/errors", () => ({
  handleApiError: vi.fn(),
}))

vi.mock("next-intl", () => ({
  useTranslations: () => (key: string) => key,
}))

const topics: Topic[] = [
  { id: 1, slug: "computer-science", name: "Computer Science" },
  { id: 2, slug: "software-engineering", name: "Software Engineering" },
]

describe("useTopics", () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it("starts loading with no Topics, then exposes the fetched Topic list", async () => {
    vi.mocked(listTopics).mockResolvedValue(topics)

    const { result } = renderHook(() => useTopics())

    expect(result.current.isLoading).toBe(true)
    expect(result.current.topics).toEqual([])

    await waitFor(() => expect(result.current.isLoading).toBe(false))

    expect(result.current.topics).toEqual(topics)
  })

  it("reports the error and leaves the list empty when the fetch fails", async () => {
    vi.mocked(listTopics).mockRejectedValue(new Error("network error"))

    const { result } = renderHook(() => useTopics())

    await waitFor(() => expect(result.current.isLoading).toBe(false))

    expect(handleApiError).toHaveBeenCalled()
    expect(result.current.topics).toEqual([])
  })

  it("passes includeRetired through to the API when asked", async () => {
    vi.mocked(listTopics).mockResolvedValue(topics)

    const { result } = renderHook(() => useTopics({ includeRetired: true }))
    await waitFor(() => expect(result.current.isLoading).toBe(false))

    expect(listTopics).toHaveBeenCalledWith({ includeRetired: true })
  })
})
