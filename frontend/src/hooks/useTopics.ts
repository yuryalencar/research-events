import { useEffect, useRef, useState } from "react"
import { useTranslations } from "next-intl"

import { listTopics } from "@/lib/api/topics"
import type { ListTopicsOptions } from "@/lib/api/topics"
import { handleApiError } from "@/lib/api/errors"
import type { Topic } from "@/types/api"

// --- Types ---

interface UseTopicsReturn {
  topics: Topic[]
  isLoading: boolean
}

// --- Hook ---

// useTopics loads the admin-managed Topic list once on mount, for the submit
// form, the review form and the globe filters. On failure it shows a translated
// toast and leaves the list empty, so the page stays usable without Topics.
function useTopics({ includeRetired = false }: ListTopicsOptions = {}): UseTopicsReturn {
  // 1. State declarations
  const [topics, setTopics] = useState<Topic[]>([])
  const [isLoading, setIsLoading] = useState(true)

  // 2. Refs — keep the translator out of the fetch effect's deps (see useEvents).
  // The ref is refreshed inside an effect, not during render, so React never
  // sees a ref write while rendering.
  const t = useTranslations()
  const tRef = useRef(t)
  useEffect(() => {
    tRef.current = t
  })

  // 3. Effects
  useEffect(() => {
    let isMounted = true

    listTopics(includeRetired ? { includeRetired: true } : undefined)
      .then((result) => {
        if (isMounted) setTopics(result)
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
  }, [includeRetired])

  // 4. Return
  return { topics, isLoading }
}

// --- Export ---

export { useTopics }
export type { UseTopicsReturn }
