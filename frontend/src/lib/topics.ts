import type { Topic } from "@/types/api"

// --- Public API ---

// pickableTopics returns the Topics a form may show as choices: every active
// Topic, plus any retired Topic that is already selected (so an admin reviewing
// an Event can still see and uncheck it). Retired Topics nobody selected are
// hidden because they cannot be chosen for new Events.
function pickableTopics(topics: Topic[], selectedSlugs: string[]): Topic[] {
  return topics.filter((topic) => !topic.retired_at || selectedSlugs.includes(topic.slug))
}

// --- Export ---

export { pickableTopics }
