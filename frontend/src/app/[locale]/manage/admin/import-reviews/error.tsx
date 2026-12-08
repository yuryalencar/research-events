"use client"

import type { JSX } from "react"
import { useTranslations } from "next-intl"

// --- Types & Props ---

interface ImportReviewsErrorProps {
  error: Error & { digest?: string }
  reset: () => void
}

// --- Component ---

// Error boundary for the import review route segment (CLAUDE.md: every route
// segment has an error.tsx). Next.js requires a default export for this file.
export default function ImportReviewsError({ reset }: ImportReviewsErrorProps): JSX.Element {
  const t = useTranslations("manage.importReviews")

  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-4 bg-background px-4">
      <p className="text-sm text-red-500">{t("crashMessage")}</p>
      <button
        type="button"
        onClick={reset}
        className="rounded-md border border-border px-4 py-2 text-sm text-foreground hover:bg-muted"
      >
        {t("crashRetry")}
      </button>
    </main>
  )
}
