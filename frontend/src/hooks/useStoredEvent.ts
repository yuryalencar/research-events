import { useMemo, useSyncExternalStore } from "react"

import type { EventListItem } from "@/types/api"

// --- Types ---

type StoredEventStatus = "loading" | "ready" | "missing"

interface UseStoredEventReturn {
  event: EventListItem | null
  status: StoredEventStatus
}

// --- Hook ---

// useStoredEvent reads an Event the previous page left in sessionStorage.
//
// sessionStorage is an external store, so it is read with useSyncExternalStore
// instead of useState + useEffect: no setState inside an effect, and the server
// snapshot (undefined) makes the first render say "loading" on both server and
// client, so hydration matches. "missing" covers both an absent and an unparsable
// entry; the caller decides where to send the user.
function useStoredEvent(key: string): UseStoredEventReturn {
  const raw = useSyncExternalStore(
    () => () => {}, // the value only changes by navigating, never while mounted
    () => sessionStorage.getItem(key),
    () => undefined,
  )

  return useMemo<UseStoredEventReturn>(() => {
    if (raw === undefined) return { event: null, status: "loading" }
    if (raw === null) return { event: null, status: "missing" }
    try {
      return { event: JSON.parse(raw) as EventListItem, status: "ready" }
    } catch {
      return { event: null, status: "missing" }
    }
  }, [raw])
}

// --- Export ---

export { useStoredEvent }
export type { StoredEventStatus, UseStoredEventReturn }
