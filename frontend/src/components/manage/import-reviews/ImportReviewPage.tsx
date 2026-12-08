"use client"

import { useState } from "react"
import type { JSX } from "react"
import Link from "next/link"
import { useTranslations } from "next-intl"

import { Badge } from "@/components/ui/badge"
import { useImportReviews } from "@/hooks/useImportReviews"
import type { ImportReview, MissingEvent, ReviewedEvent } from "@/types/api"

// --- Types & Props ---

interface ImportReviewPageProps {
  locale: string
  onAuthError: () => void
}

interface ReviewCardProps {
  review: ImportReview
  isApproving: boolean
  locale: string
  onAskApprove: (review: ImportReview) => void
}

interface MissingCardProps {
  item: MissingEvent
  locale: string
}

interface EventSideProps {
  label: string
  event: ReviewedEvent
}

interface ApproveConfirmProps {
  review: ImportReview
  isApproving: boolean
  onCancel: () => void
  onConfirm: () => void
}

// --- Component ---

// ImportReviewPage lists imported Events that wait on an admin because they may be
// the same conference as an existing Event (ticket #14). Both records are shown side
// by side. A URL-change match can be approved here; a possible duplicate is decided
// by approving or rejecting the pending Event in the normal review queue.
function ImportReviewPage({ locale, onAuthError }: ImportReviewPageProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  const tRoot = useTranslations()
  const { reviews, missing, phase, approvingId, error, approveMatch, clearError } = useImportReviews(onAuthError)
  const [confirming, setConfirming] = useState<ImportReview | null>(null)

  async function handleConfirm(): Promise<void> {
    if (!confirming) return
    await approveMatch(confirming.id)
    setConfirming(null)
  }

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6 px-4 py-8 sm:px-6">
      <div className="flex flex-col gap-1">
        <Link href={`/${locale}/manage/admin`} className="text-xs text-muted-foreground hover:text-foreground">
          {t("backLink")}
        </Link>
        <h1 className="text-xl font-semibold text-foreground">{t("title")}</h1>
      </div>

      {error && (
        <p role="alert" className="text-sm text-red-500">
          {tRoot(error)}
        </p>
      )}

      {phase === "loading" && <p className="text-sm text-muted-foreground">{t("loading")}</p>}
      {phase === "error" && <p className="text-sm text-red-500">{t("errorLoad")}</p>}
      {phase === "ready" && reviews.length === 0 && missing.length === 0 && <p className="text-sm text-muted-foreground">{t("empty")}</p>}

      {phase === "ready" && reviews.length > 0 && (
        <ul className="flex flex-col gap-4">
          {reviews.map((review) => (
            <ReviewCard
              key={review.id}
              review={review}
              isApproving={approvingId === review.id}
              locale={locale}
              onAskApprove={(r) => {
                clearError()
                setConfirming(r)
              }}
            />
          ))}
        </ul>
      )}

      {phase === "ready" && missing.length > 0 && (
        <section className="flex flex-col gap-3" aria-labelledby="missing-upstream-title">
          <h2 id="missing-upstream-title" className="text-base font-semibold text-foreground">
            {t("missingTitle")}
          </h2>
          <p className="text-xs text-muted-foreground">{t("missingHint")}</p>
          <ul className="flex flex-col gap-3">
            {missing.map((item) => (
              <MissingCard key={item.event.id} item={item} locale={locale} />
            ))}
          </ul>
        </section>
      )}

      {confirming && (
        <ApproveConfirm
          review={confirming}
          isApproving={approvingId === confirming.id}
          onCancel={() => setConfirming(null)}
          onConfirm={handleConfirm}
        />
      )}
    </div>
  )
}

// --- Sub-components ---

function ReviewCard({ review, isApproving, locale, onAskApprove }: ReviewCardProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  const isUrlChange = review.kind === "url_change"

  return (
    <li className="flex flex-col gap-4 rounded-xl border border-border p-4" data-testid={`import-review-${review.id}`}>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="outline">{isUrlChange ? t("kindUrlChange") : t("kindDuplicate")}</Badge>
        <p className="text-xs text-muted-foreground">{review.reason}</p>
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        <EventSide label={t("waitingLabel")} event={review.event} />
        <EventSide label={t("existingLabel")} event={review.related_event} />
      </div>

      <p className="text-xs text-muted-foreground">{isUrlChange ? t("hintUrlChange") : t("hintDuplicate")}</p>

      <div className="flex flex-wrap items-center justify-end gap-2">
        <Link
          href={`/${locale}/manage/admin`}
          className="rounded-md border border-border px-3 py-1.5 text-xs text-foreground hover:bg-muted"
        >
          {t("queueLink")}
        </Link>
        {isUrlChange && (
          <button
            type="button"
            onClick={() => onAskApprove(review)}
            disabled={isApproving}
            className="rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50"
          >
            {isApproving ? t("approving") : t("approveButton")}
          </button>
        )}
      </div>
    </li>
  )
}

function MissingCard({ item, locale }: MissingCardProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  return (
    <li className="flex flex-col gap-3 rounded-xl border border-border p-4" data-testid={`import-missing-${item.event.id}`}>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="outline">{t("missingTitle")}</Badge>
        <p className="text-xs text-muted-foreground">
          {t("sourceLabel")}: {item.source} · {t("missingSince")}: {new Date(item.missing_since).toLocaleDateString(locale)}
        </p>
      </div>
      <EventSide label={t("existingLabel")} event={item.event} />
      <div className="flex justify-end">
        <Link
          href={`/${locale}/events/${item.event.id}`}
          className="rounded-md border border-border px-3 py-1.5 text-xs text-foreground hover:bg-muted"
        >
          {t("viewEvent")}
        </Link>
      </div>
    </li>
  )
}

function EventSide({ label, event }: EventSideProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  return (
    <div className="flex min-w-0 flex-col gap-1 rounded-lg bg-muted/40 p-3">
      <span className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{label}</span>
      <span className="truncate text-sm font-medium text-foreground">
        {event.name} <span className="text-muted-foreground">#{event.id}</span>
      </span>
      <span className="text-xs text-muted-foreground">
        {t("yearLabel")}: {event.year} · {t("statusLabel")}: {event.status}
      </span>
      <a
        href={event.website_url}
        target="_blank"
        rel="noopener noreferrer"
        className="truncate text-xs text-primary hover:underline"
      >
        {event.website_url}
      </a>
    </div>
  )
}

function ApproveConfirm({ review, isApproving, onCancel, onConfirm }: ApproveConfirmProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4">
      <div role="dialog" aria-modal="true" className="w-full max-w-sm rounded-xl border border-border bg-card p-6 shadow-lg">
        <h2 className="mb-2 text-base font-semibold text-foreground">{t("confirmTitle")}</h2>
        <p className="mb-6 text-sm text-muted-foreground">
          {t("confirmBody", { pending: review.event.name, existing: review.related_event.name })}
        </p>
        <div className="flex justify-end gap-3">
          <button
            type="button"
            onClick={onCancel}
            disabled={isApproving}
            className="rounded-md border border-border px-4 py-2 text-sm text-foreground hover:bg-muted disabled:opacity-50"
          >
            {t("cancelButton")}
          </button>
          <button
            type="button"
            onClick={onConfirm}
            disabled={isApproving}
            className="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50"
          >
            {t("confirmButton")}
          </button>
        </div>
      </div>
    </div>
  )
}

// --- Export ---

export { ImportReviewPage }
export type { ImportReviewPageProps }
