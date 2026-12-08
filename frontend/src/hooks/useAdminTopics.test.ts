import { describe, it, expect, vi, beforeEach } from "vitest"
import { renderHook, waitFor, act } from "@testing-library/react"

import { useAdminTopics } from "./useAdminTopics"
import { listAdminTopics, createTopic, renameTopic, retireTopic } from "@/lib/api/admin"
import { ApiError } from "@/lib/api/client"
import type { Topic } from "@/types/api"

vi.mock("@/lib/api/admin", () => ({
  listAdminTopics: vi.fn(),
  createTopic: vi.fn(),
  renameTopic: vi.fn(),
  retireTopic: vi.fn(),
}))

const cs: Topic = { id: 1, slug: "computer-science", name: "Computer Science", retired_at: null }
const se: Topic = { id: 2, slug: "software-engineering", name: "Software Engineering", retired_at: null }
const noop = () => {}

async function loaded(onAuthError = noop) {
  vi.mocked(listAdminTopics).mockResolvedValue([cs, se])
  const hook = renderHook(() => useAdminTopics(onAuthError))
  await waitFor(() => expect(hook.result.current.phase).toBe("ready"))
  return hook
}

describe("useAdminTopics", () => {
  beforeEach(() => vi.clearAllMocks())

  describe("loading", () => {
    it("starts in the loading phase and then exposes the Topics", async () => {
      vi.mocked(listAdminTopics).mockResolvedValue([cs, se])

      const { result } = renderHook(() => useAdminTopics(noop))
      expect(result.current.phase).toBe("loading")

      await waitFor(() => expect(result.current.phase).toBe("ready"))
      expect(result.current.topics).toEqual([cs, se])
    })

    it("moves to the error phase when the list cannot be loaded", async () => {
      vi.mocked(listAdminTopics).mockRejectedValue(new ApiError("INTERNAL_ERROR", 500, "boom"))

      const { result } = renderHook(() => useAdminTopics(noop))

      await waitFor(() => expect(result.current.phase).toBe("error"))
    })

    it("calls onAuthError when the session is dead", async () => {
      const onAuthError = vi.fn()
      vi.mocked(listAdminTopics).mockRejectedValue(new ApiError("TOKEN_EXPIRED", 401, "expired"))

      renderHook(() => useAdminTopics(onAuthError))

      await waitFor(() => expect(onAuthError).toHaveBeenCalledTimes(1))
    })
  })

  describe("create", () => {
    it("adds the new Topic to the list, kept sorted by name", async () => {
      const security: Topic = { id: 3, slug: "security", name: "Security", retired_at: null }
      vi.mocked(createTopic).mockResolvedValue(security)
      const { result } = await loaded()

      let ok = false
      await act(async () => {
        ok = await result.current.create("Security")
      })

      expect(ok).toBe(true)
      expect(createTopic).toHaveBeenCalledWith("Security")
      expect(result.current.topics.map((t) => t.slug)).toEqual(["computer-science", "security", "software-engineering"])
    })

    it("returns false and exposes a translated error key when the name is taken", async () => {
      vi.mocked(createTopic).mockRejectedValue(new ApiError("TOPIC_NAME_TAKEN", 409, "taken"))
      const { result } = await loaded()

      let ok = true
      await act(async () => {
        ok = await result.current.create("Security")
      })

      expect(ok).toBe(false)
      expect(result.current.error).toBe("errors.TOPIC_NAME_TAKEN")
      expect(result.current.topics).toHaveLength(2)
    })
  })

  describe("rename", () => {
    it("replaces the Topic in the list, keeping its slug", async () => {
      vi.mocked(renameTopic).mockResolvedValue({ ...cs, name: "Computing" })
      const { result } = await loaded()

      await act(async () => {
        await result.current.rename(1, "Computing")
      })

      expect(renameTopic).toHaveBeenCalledWith(1, "Computing")
      const renamed = result.current.topics.find((t) => t.id === 1)
      expect(renamed?.name).toBe("Computing")
      expect(renamed?.slug).toBe("computer-science")
    })

    it("exposes the error key and leaves the list untouched on failure", async () => {
      vi.mocked(renameTopic).mockRejectedValue(new ApiError("TOPIC_UNCHANGED", 409, "same"))
      const { result } = await loaded()

      await act(async () => {
        await result.current.rename(1, "Computer Science")
      })

      expect(result.current.error).toBe("errors.TOPIC_UNCHANGED")
      expect(result.current.topics.find((t) => t.id === 1)?.name).toBe("Computer Science")
    })
  })

  describe("retire", () => {
    it("marks the Topic retired but keeps it in the list", async () => {
      vi.mocked(retireTopic).mockResolvedValue({ ...se, retired_at: "2026-12-01T10:00:00Z" })
      const { result } = await loaded()

      await act(async () => {
        await result.current.retire(2)
      })

      expect(retireTopic).toHaveBeenCalledWith(2)
      expect(result.current.topics.find((t) => t.id === 2)?.retired_at).toBe("2026-12-01T10:00:00Z")
      expect(result.current.topics).toHaveLength(2)
    })
  })

  describe("clearError", () => {
    it("clears a previous error", async () => {
      vi.mocked(createTopic).mockRejectedValue(new ApiError("TOPIC_NAME_TAKEN", 409, "taken"))
      const { result } = await loaded()
      await act(async () => {
        await result.current.create("Security")
      })
      expect(result.current.error).not.toBeNull()

      act(() => result.current.clearError())

      expect(result.current.error).toBeNull()
    })
  })
})
