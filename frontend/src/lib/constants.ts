const APP_VERSION = "0.2.0"
const GITHUB_REPO_URL = "https://github.com/yuryalencar/research-events"
const GITHUB_PROFILE_URL = "https://github.com/yuryalencar"
const ADMIN_EMAIL = "yuryalencar19@gmail.com"

// --- Filter constants ---

const MIN_FILTER_YEAR = 2000

// TIERS mirrors the events_tier_check CHECK constraint in the backend.
const TIERS: readonly string[] = ["A*", "A", "B", "C", "unranked"]

// MAX_TOPICS mirrors maxTopicsPerEvent in backend/internal/service/event.go:
// an Event carries between 1 and MAX_TOPICS Topics.
const MAX_TOPICS = 5

// MAX_TOPIC_NAME_LENGTH mirrors maxTopicNameLength in backend/internal/service/topic.go.
const MAX_TOPIC_NAME_LENGTH = 255


// Length limits for the optional Event text fields — mirror the backend
// (internal/service/event.go), which counts characters, not bytes.
const MAX_FULL_NAME_LENGTH = 300
const MAX_SUMMARY_LENGTH = 280
const MAX_NOTE_LENGTH = 500

export { APP_VERSION, GITHUB_REPO_URL, GITHUB_PROFILE_URL, ADMIN_EMAIL, MIN_FILTER_YEAR, TIERS, MAX_TOPICS, MAX_TOPIC_NAME_LENGTH, MAX_FULL_NAME_LENGTH, MAX_SUMMARY_LENGTH, MAX_NOTE_LENGTH }
