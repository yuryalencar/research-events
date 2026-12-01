import { useState, useEffect, useCallback, useRef } from "react"

import { listAdminTopics, createTopic, renameTopic, retireTopic } from "@/lib/api/admin"
import { ApiError } from "@/lib/api/client"
import { errorMessageKey } from "@/lib/api/errors"
import type { Topic } from "@/types/api"

// --- Types ---

type AdminTopicsPhase = "loading" | "ready" | "error"

interface UseAdminTopicsReturn {
  topics: Topic[]
  phase: AdminTopicsPhase
  isSaving: boolean
  error: string | null // an `errors.*` i18n key, never raw backend text
  create: (name: string) => Promise<boolean>
  rename: (id: number, name: string) => Promise<boolean>
  retire: (id: number) => Promise<boolean>
  clearError: () => void
}

// Codes that indicate a dead session — warrant a redirect to login.
const AUTH_ERROR_CODES = new Set(["TOKEN_MISSING", "TOKEN_EXPIRED", "TOKEN_INVALID"])

// --- Helpers ---

// sortByName keeps the list in the same order the backend returns (name ASC),
// so a Topic that was just created or renamed lands in the right place without
// a refetch. Returns a new array — the input is never mutated.
function sortByName(topics: Topic[]): Topic[] {
  return [...topics].sort((a, b) => a.name.localeCompare(b.name))
}

// --- Hook ---

// useAdminTopics loads every Topic (retired included) and exposes create / rename /
// retire. Each action patches the local list from the API response instead of
// refetching. Actions resolve to true on success; on failure they set `error` to
// a translated key and resolve to false so the caller can keep its form open.
function useAdminTopics(onAuthError: () => void): UseAdminTopicsReturn {
  // 1. State
  const [topics, setTopics] = useState<Topic[]>([])
  const [phase, setPhase] = useState<AdminTopicsPhase>("loading")
  const [isSaving, setIsSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  // Ref keeps onAuthError out of effect/callback deps (callers pass inline fns).
  const onAuthErrorRef = useRef(onAuthError)
  useEffect(() => {
    onAuthErrorRef.current = onAuthError
  })

  const handleFailure = useCallback((err: unknown): void => {
    const code = err instanceof ApiError ? err.code : "UNKNOWN"
    setError(errorMessageKey(code))
    if (AUTH_ERROR_CODES.has(code)) onAuthErrorRef.current()
  }, [])

  // 2. Initial load
  useEffect(() => {
    let isMounted = true
    listAdminTopics()
      .then((result) => {
        if (!isMounted) return
        setTopics(sortByName(result))
        setPhase("ready")
      })
      .catch((err: unknown) => {
        if (!isMounted) return
        handleFailure(err)
        setPhase("error")
      })
    return () => {
      isMounted = false
    }
  }, [handleFailure])

  // 3. Actions — one shared runner so saving/error handling lives in one place.
  const run = useCallback(
    async (action: () => Promise<Topic>, apply: (current: Topic[], result: Topic) => Topic[]): Promise<boolean> => {
      setIsSaving(true)
      setError(null)
      try {
        const result = await action()
        setTopics((current) => sortByName(apply(current, result)))
        return true
      } catch (err) {
        handleFailure(err)
        return false
      } finally {
        setIsSaving(false)
      }
    },
    [handleFailure],
  )

  const create = useCallback(
    (name: string) => run(() => createTopic(name), (current, created) => [...current, created]),
    [run],
  )
  const rename = useCallback(
    (id: number, name: string) =>
      run(() => renameTopic(id, name), (current, updated) => current.map((t) => (t.id === id ? updated : t))),
    [run],
  )
  const retire = useCallback(
    (id: number) =>
      run(() => retireTopic(id), (current, updated) => current.map((t) => (t.id === id ? updated : t))),
    [run],
  )
  const clearError = useCallback(() => setError(null), [])

  // 4. Return
  return { topics, phase, isSaving, error, create, rename, retire, clearError }
}

// --- Export ---

export { useAdminTopics }
export type { UseAdminTopicsReturn, AdminTopicsPhase }
