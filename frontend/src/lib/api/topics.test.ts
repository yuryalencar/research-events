import { describe, it, expect, vi } from "vitest"

import { apiRequest } from "./client"
import { listTopics } from "./topics"
import type { Topic } from "@/types/api"

vi.mock("./client", () => ({
  apiRequest: vi.fn(),
}))

describe("listTopics", () => {
  it("fetches the public Topic list from /api/v1/topics", async () => {
    const topics: Topic[] = [
      { id: 1, slug: "computer-science", name: "Computer Science" },
      { id: 2, slug: "software-engineering", name: "Software Engineering" },
    ]
    vi.mocked(apiRequest).mockResolvedValue(topics)

    const result = await listTopics()

    expect(apiRequest).toHaveBeenCalledWith("/api/v1/topics")
    expect(result).toEqual(topics)
  })
})

describe("listTopics with includeRetired", () => {
  it("asks for retired Topics too with ?include_retired=true", async () => {
    vi.mocked(apiRequest).mockResolvedValue([])

    await listTopics({ includeRetired: true })

    expect(apiRequest).toHaveBeenCalledWith("/api/v1/topics?include_retired=true")
  })
})
