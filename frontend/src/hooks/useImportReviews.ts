import { useState, useEffect, useCallback, useRef } from "react"

import {
  listImportReviews,
  listMissingImportEvents,
  listHeldImportRecords,
  listImportConflicts,
  approveImportMatch,
  declineImportMatch,
  resolveImportConflict,
  reviewEvent,
} from "@/lib/api/admin"
import { ApiError } from "@/lib/api/client"
import { errorMessageKey } from "@/lib/api/errors"
import { isAuthErrorCode } from "@/lib/api/authCodes"
import type { ConflictChoice, HeldRecord, ImportConflict, ImportReview, MissingEvent, ReviewEventInput } from "@/types/api"

// --- Types ---

type ImportReviewsPhase = "loading" | "ready" | "error"

interface UseImportReviewsReturn {
  reviews: ImportReview[] // duplicates and URL changes, each waiting on an admin
  conflicts: ImportConflict[] // fields changed upstream and by a human
  held: HeldRecord[] // upstream rows held back (read-only: nothing is invented)
  missing: MissingEvent[] // imported Events whose upstream row disappeared (#15)
  phase: ImportReviewsPhase
  actingId: number | null // the review or conflict whose action is in flight
  error: string | null // an `errors.*` i18n key, never raw backend text
  approveMatch: (id: number) => Promise<boolean>
  declineMatch: (id: number) => Promise<boolean>
  resolveConflict: (id: number, choice: ConflictChoice) => Promise<boolean>
  decideEvent: (reviewId: number, decision: ReviewEventInput) => Promise<boolean>
  clearError: () => void
}

// --- Hook ---

// useImportReviews loads everything the import queue shows (reviews, conflicts, held
// records, Events missing upstream) and runs the admin's actions. A successful action
// removes its item from the local list (the backend resolves it), so no refetch is needed.
// Held records have no action: they are not Events, so there is nothing to approve.
function useImportReviews(onAuthError: () => void): UseImportReviewsReturn {
  // 1. State
  const [reviews, setReviews] = useState<ImportReview[]>([])
  const [conflicts, setConflicts] = useState<ImportConflict[]>([])
  const [held, setHeld] = useState<HeldRecord[]>([])
  const [missing, setMissing] = useState<MissingEvent[]>([])
  const [phase, setPhase] = useState<ImportReviewsPhase>("loading")
  const [actingId, setActingId] = useState<number | null>(null)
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
    // All lists load together: the page shows them as sections of one screen.
    Promise.all([listImportReviews(), listMissingImportEvents(), listImportConflicts(), listHeldImportRecords()])
      .then(([reviewList, missingList, conflictList, heldList]) => {
        if (!isMounted) return
        setReviews(reviewList)
        setMissing(missingList)
        setConflicts(conflictList)
        setHeld(heldList)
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
  // run is the shared shape of every action: mark the item busy, call the API, and
  // on success let the caller drop the item locally.
  const run = useCallback(
    async (id: number, call: () => Promise<unknown>, onDone: () => void): Promise<boolean> => {
      setActingId(id)
      setError(null)
      try {
        await call()
        onDone()
        return true
      } catch (err) {
        handleFailure(err)
        return false
      } finally {
        setActingId(null)
      }
    },
    [handleFailure],
  )

  const dropReview = useCallback((id: number) => setReviews((current) => current.filter((review) => review.id !== id)), [])

  const approveMatch = useCallback((id: number) => run(id, () => approveImportMatch(id), () => dropReview(id)), [run, dropReview])
  const declineMatch = useCallback((id: number) => run(id, () => declineImportMatch(id), () => dropReview(id)), [run, dropReview])
  const resolveConflict = useCallback(
    (id: number, choice: ConflictChoice) =>
      run(
        id,
        () => resolveImportConflict(id, choice),
        () => setConflicts((current) => current.filter((c) => c.id !== id)),
      ),
    [run],
  )
  // decideEvent approves or rejects the pending Event of a review through the normal
  // review endpoint; the backend closes the review when the Event leaves "pending".
  const decideEvent = useCallback(
    (reviewId: number, decision: ReviewEventInput) => {
      const review = reviews.find((r) => r.id === reviewId)
      if (!review) return Promise.resolve(false)
      return run(reviewId, () => reviewEvent(review.event.id, decision), () => dropReview(reviewId))
    },
    [reviews, run, dropReview],
  )
  const clearError = useCallback(() => setError(null), [])

  // 4. Return
  return { reviews, conflicts, held, missing, phase, actingId, error, approveMatch, declineMatch, resolveConflict, decideEvent, clearError }
}

// --- Export ---

export { useImportReviews }
export type { UseImportReviewsReturn, ImportReviewsPhase }
