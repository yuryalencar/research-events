import { apiRequest } from "./client"
import type { Topic } from "@/types/api"

// --- Types ---

interface ListTopicsOptions {
  includeRetired?: boolean
}

// --- Public API ---

// listTopics fetches the admin-managed Topic list, sorted by name. Public
// request — the submit form and the globe filters both need it without an account.
// By default only active Topics come back; includeRetired also returns the
// retired ones (with retired_at), which the filters and the review picker need
// for Topics that existing Events still carry.
async function listTopics(options: ListTopicsOptions = {}): Promise<Topic[]> {
  if (options.includeRetired) {
    return apiRequest<Topic[]>("/api/v1/topics?include_retired=true")
  }
  return apiRequest<Topic[]>("/api/v1/topics")
}

// --- Export ---

export { listTopics }
export type { ListTopicsOptions }
