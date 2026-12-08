import { useState, useEffect, useCallback, useRef } from "react"

import { listImportReviews, listMissingImportEvents, approveImportMatch } from "@/lib/api/admin"
import { ApiError } from "@/lib/api/client"
import { errorMessageKey } from "@/lib/api/errors"
import { isAuthErrorCode } from "@/lib/api/authCodes"
import type { ImportReview, MissingEvent } from "@/types/api"

// --- Types ---

type ImportReviewsPhase = "loading" | "ready" | "error"

interface UseImportReviewsReturn {
  reviews: ImportReview[]
  missing: MissingEvent[] // imported Events whose upstream row disappeared (#15)
  phase: ImportReviewsPhase
  approvingId: number | null // the review whose approval is in flight
  error: string | null // an `errors.*` i18n key, never raw backend text
  approveMatch: (id: number) => Promise<boolean>
  clearError: () => void
}

// --- Hook ---

// useImportReviews loads the open import reviews, the Events missing upstream and lets an admin approve a
// URL-change match. A successful approval removes the review from the local list
// (the backend resolves it), so no refetch is needed. Duplicate reviews have no
// action here: they close when an admin approves or rejects the pending Event.
function useImportReviews(onAuthError: () => void): UseImportReviewsReturn {
  // 1. State
  const [reviews, setReviews] = useState<ImportReview[]>([])
  const [missing, setMissing] = useState<MissingEvent[]>([])
  const [phase, setPhase] = useState<ImportReviewsPhase>("loading")
  const [approvingId, setApprovingId] = useState<number | null>(null)
  const [error, setError] = useState<string | null>(null)

  // Ref keeps onAuthError out of effect/callback deps (callers pass inline fns).
  const onAuthErrorRef = useRef(onAuthError)
  useEffect(() => {
    onAuthErrorRef.current = onAuthError
  })

  const handleFailure = useCallback((err: unknown): void => {
    const code = err instanceof ApiError ? err.code : "UNKNOWN"
    setError(errorMessageKey(code))
    if (isAuthErrorCode(code)) onAuthErrorRef.current()
  }, [])

  // 2. Initial load
  useEffect(() => {
    let isMounted = true
    // Both lists load together: the page shows them as two sections of one screen.
    Promise.all([listImportReviews(), listMissingImportEvents()])
      .then(([reviewList, missingList]) => {
        if (!isMounted) return
        setReviews(reviewList)
        setMissing(missingList)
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

  // 3. Actions
  const approveMatch = useCallback(
    async (id: number): Promise<boolean> => {
      setApprovingId(id)
      setError(null)
      try {
        await approveImportMatch(id)
        setReviews((current) => current.filter((review) => review.id !== id))
        return true
      } catch (err) {
        handleFailure(err)
        return false
      } finally {
        setApprovingId(null)
      }
    },
    [handleFailure],
  )
  const clearError = useCallback(() => setError(null), [])

  // 4. Return
  return { reviews, missing, phase, approvingId, error, approveMatch, clearError }
}

// --- Export ---

export { useImportReviews }
export type { UseImportReviewsReturn, ImportReviewsPhase }
