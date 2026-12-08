"use client"

import type { JSX } from "react"
import { useEffect } from "react"
import { useRouter } from "next/navigation"
import { useLocale, useTranslations } from "next-intl"

import { ReviewWizard } from "@/components/manage/review/ReviewWizard"
import { useSessionGuard } from "@/hooks/useSessionGuard"
import { useStoredEvent } from "@/hooks/useStoredEvent"

// --- Component ---

export default function ModeratorReviewPage(): JSX.Element {
  const t = useTranslations("manage.dashboard")
  const locale = useLocale()
  const router = useRouter()

  const { user } = useSessionGuard("moderator")
  const { event, status } = useStoredEvent("manage_review_event")

  // Event guard runs only once the auth guard has resolved a valid user.
  useEffect(() => {
    if (user && status === "missing") router.replace(`/${locale}/manage/moderator`)
  }, [user, status, locale, router])

  if (!user || !event) {
    return (
      <main className="flex min-h-screen items-center justify-center bg-background">
        <p className="text-sm text-muted-foreground">{t("loading")}</p>
      </main>
    )
  }

  return <ReviewWizard event={event} user={user} />
}
