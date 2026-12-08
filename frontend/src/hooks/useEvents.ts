import { useEffect, useRef, useState } from "react"
import { useTranslations } from "next-intl"

import { listEvents } from "@/lib/api/events"
import { handleApiError } from "@/lib/api/errors"
import type { EventListItem, EventTier, ListEventsParams } from "@/types/api"
import type { EventFilters } from "./useFilters"

// --- Types ---

interface UseEventsReturn {
  events: EventListItem[]
  isLoading: boolean
}

// --- Helpers ---

// toListEventsParams converts camelCase EventFilters (frontend state) to the
// snake_case ListEventsParams the API expects. Only includes optional fields
// when they are explicitly set, so the query string stays clean.
function toListEventsParams(filters: EventFilters): ListEventsParams {
  const params: ListEventsParams = { pagination: "off" }
  if (filters.year !== undefined) params.year = filters.year
  if (filters.topic !== undefined) params.topic = filters.topic
  if (filters.tier !== undefined) params.tier = filters.tier as EventTier
  if (filters.country !== undefined) params.country = filters.country
  if (filters.firstDeadlineMonth !== undefined) params.first_deadline_month = filters.firstDeadlineMonth
  return params
}

// --- Hook ---

// useEvents fetches all approved events matching the given filters, with
// pagination disabled so every matching event is returned in one response
// (see specs/frontend/globe-filters.md). Re-fetches whenever a filter value
// changes. On failure, shows a translated toast and leaves events empty.
function useEvents(filters: EventFilters): UseEventsReturn {
  // 1. State declarations
  const [events, setEvents] = useState<EventListItem[]>([])
  const [isLoading, setIsLoading] = useState(true)

  // 2. Refs — useTranslations() returns a new function reference on every
  // render. Keeping it in a ref means it never appears in the useEffect dep
  // array, so state updates don't trigger spurious re-fetches.
  const t = useTranslations()
  const tRef = useRef(t)
  useEffect(() => {
    tRef.current = t
  }, [t])

  // 3. Destructure to primitives so the dep array uses stable scalar values
  // instead of the filter object reference (which changes on every render).
  const { year, topic, tier, country, firstDeadlineMonth } = filters

  // Flag loading during render the moment a filter changes, so the effect below
  // only talks to the network and never sets state synchronously.
  const filterKey = [year, topic, tier, country, firstDeadlineMonth].join("|")
  const [seenFilterKey, setSeenFilterKey] = useState(filterKey)
  if (seenFilterKey !== filterKey) {
    setSeenFilterKey(filterKey)
    setIsLoading(true)
  }

  useEffect(() => {
    let isMounted = true

    listEvents(toListEventsParams({ year, topic, tier, country, firstDeadlineMonth }))
      .then((result) => {
        if (isMounted) setEvents(result.data)
      })
      .catch((error: unknown) => {
        handleApiError(error, tRef.current)
      })
      .finally(() => {
        if (isMounted) setIsLoading(false)
      })

    return () => {
      isMounted = false
    }
  }, [year, topic, tier, country, firstDeadlineMonth])

  // 4. Return
  return { events, isLoading }
}

// --- Export ---

export { useEvents }
export type { UseEventsReturn }
