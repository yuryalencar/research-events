import { useState, useEffect, useCallback, useRef } from "react"

import { listImportRuns, getImportRun } from "@/lib/api/admin"
import { ApiError } from "@/lib/api/client"
import { errorMessageKey } from "@/lib/api/errors"
import { isAuthErrorCode } from "@/lib/api/authCodes"
import type { ImportRunDetail, ImportRunSummary } from "@/types/api"

// --- Types ---

type ImportRunsPhase = "loading" | "ready" | "error"

interface UseImportRunsReturn {
  runs: ImportRunSummary[]
  phase: ImportRunsPhase
  openRunId: number | null // the run whose report is showing
  report: ImportRunDetail | null
  isLoadingReport: boolean
  error: string | null // an `errors.*` i18n key, never raw backend text
  toggleReport: (id: number) => Promise<void>
}

// --- Hook ---

// useImportRuns loads the list of import runs and, on demand, one run's stored
// report. Only one report is open at a time; opening the open one closes it.
function useImportRuns(onAuthError: () => void): UseImportRunsReturn {
  // 1. State
  const [runs, setRuns] = useState<ImportRunSummary[]>([])
  const [phase, setPhase] = useState<ImportRunsPhase>("loading")
  const [openRunId, setOpenRunId] = useState<number | null>(null)
  const [report, setReport] = useState<ImportRunDetail | null>(null)
  const [isLoadingReport, setIsLoadingReport] = useState(false)
  const [error, setError] = useState<string | null>(null)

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
    listImportRuns()
      .then((list) => {
        if (!isMounted) return
        setRuns(list)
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
  const toggleReport = useCallback(
    async (id: number): Promise<void> => {
      setError(null)
      if (openRunId === id) {
        setOpenRunId(null)
        setReport(null)
        return
      }
      setIsLoadingReport(true)
      try {
        const detail = await getImportRun(id)
        setReport(detail)
        setOpenRunId(id)
      } catch (err) {
        handleFailure(err)
        setOpenRunId(null)
        setReport(null)
      } finally {
        setIsLoadingReport(false)
      }
    },
    [openRunId, handleFailure],
  )

  // 4. Return
  return { runs, phase, openRunId, report, isLoadingReport, error, toggleReport }
}

// --- Export ---

export { useImportRuns }
export type { UseImportRunsReturn }
