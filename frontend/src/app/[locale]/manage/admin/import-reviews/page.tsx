"use client"

import type { JSX } from "react"
import { useTranslations, useLocale } from "next-intl"

import { useAuthRedirect } from "@/hooks/useAuthRedirect"
import { useSessionGuard } from "@/hooks/useSessionGuard"
import { ImportReviewPage } from "@/components/manage/import-reviews/ImportReviewPage"

// --- Component ---

export default function AdminImportReviewsPage(): JSX.Element {
  const t = useTranslations("manage")
  const locale = useLocale()
  const handleAuthError = useAuthRedirect()
  const { user } = useSessionGuard("admin")

  if (!user) {
    return (
      <main className="flex min-h-screen items-center justify-center bg-background">
        <p className="text-sm text-muted-foreground">{t("dashboard.loading")}</p>
      </main>
    )
  }

  return (
    <main className="min-h-screen bg-background">
      <ImportReviewPage locale={locale} onAuthError={handleAuthError} />
    </main>
  )
}
