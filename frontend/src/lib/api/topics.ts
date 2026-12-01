import { apiRequest } from "./client"
import type { Topic } from "@/types/api"

// --- Public API ---

// listTopics fetches the admin-managed Topic list, sorted by name. Public
// request — the submit form and the globe filters both need it without an account.
async function listTopics(): Promise<Topic[]> {
  return apiRequest<Topic[]>("/api/v1/topics")
}

// --- Export ---

export { listTopics }
