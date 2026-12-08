"use client"

import { useState } from "react"
import type { JSX } from "react"
import Link from "next/link"
import { useTranslations } from "next-intl"

import { Badge } from "@/components/ui/badge"
import { useImportReviews } from "@/hooks/useImportReviews"
import { ConflictCard } from "./ConflictCard"
import { HeldCard } from "./HeldCard"
import type { ImportReview, MissingEvent, ReviewedEvent } from "@/types/api"

// --- Types & Props ---

interface ImportReviewPageProps {
  locale: string
  onAuthError: () => void
}

type ReviewAction = "approveMatch" | "declineMatch" | "approveEvent" | "rejectEvent"

interface PendingAction {
  action: ReviewAction
  review: ImportReview
}

interface ReviewCardProps {
  review: ImportReview
  isActing: boolean
  locale: string
  onAsk: (action: ReviewAction, review: ImportReview) => void
}

interface MissingCardProps {
  item: MissingEvent
  locale: string
}

interface EventSideProps {
  label: string
  event: ReviewedEvent
}

interface ActionConfirmProps {
  pending: PendingAction
  isActing: boolean
  onCancel: () => void
  onConfirm: (reason: string) => void
}

const CONFIRM_KEYS = {
  approveMatch: { title: "confirmTitle", body: "confirmBody", button: "confirmButton" },
  declineMatch: { title: "confirmDeclineTitle", body: "confirmDeclineBody", button: "declineButton" },
  approveEvent: { title: "confirmApproveEventTitle", body: "confirmApproveEventBody", button: "approveEventButton" },
  rejectEvent: { title: "confirmRejectEventTitle", body: "confirmRejectEventBody", button: "rejectEventButton" },
} as const satisfies Record<ReviewAction, { title: string; body: string; button: string }>

// --- Component ---

// ImportReviewPage is the admin queue for imports (tickets #14, #15, #16): possible
// duplicates and URL changes (both records side by side, each with its Source record),
// field conflicts, held records and Events missing upstream. Every action is confirmed
// and audited by the backend.
function ImportReviewPage({ locale, onAuthError }: ImportReviewPageProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  const tRoot = useTranslations()
  const { reviews, conflicts, held, missing, phase, actingId, error, approveMatch, declineMatch, resolveConflict, decideEvent, clearError } =
    useImportReviews(onAuthError)
  const [confirming, setConfirming] = useState<PendingAction | null>(null)

  async function handleConfirm(reason: string): Promise<void> {
    if (!confirming) return
    const { action, review } = confirming
    // One entry per action, so a new ReviewAction cannot be forgotten here (the
    // Record type makes the compiler check it, like CONFIRM_KEYS above).
    const run: Record<ReviewAction, () => Promise<boolean>> = {
      approveMatch: () => approveMatch(review.id),
      declineMatch: () => declineMatch(review.id),
      approveEvent: () => decideEvent(review.id, { action: "approve" }),
      rejectEvent: () => decideEvent(review.id, { action: "reject", reason }),
    }
    await run[action]()
    setConfirming(null)
  }

  const isEmpty = reviews.length === 0 && conflicts.length === 0 && held.length === 0 && missing.length === 0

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
      {phase === "ready" && isEmpty && <p className="text-sm text-muted-foreground">{t("empty")}</p>}

      {phase === "ready" && reviews.length > 0 && (
        <ul className="flex flex-col gap-4">
          {reviews.map((review) => (
            <ReviewCard
              key={review.id}
              review={review}
              isActing={actingId === review.id}
              locale={locale}
              onAsk={(action, r) => {
                clearError()
                setConfirming({ action, review: r })
              }}
            />
          ))}
        </ul>
      )}

      {phase === "ready" && conflicts.length > 0 && (
        <section className="flex flex-col gap-3" aria-labelledby="import-conflicts-title">
          <h2 id="import-conflicts-title" className="text-base font-semibold text-foreground">
            {t("conflictsTitle")}
          </h2>
          <p className="text-xs text-muted-foreground">{t("conflictsHint")}</p>
          <ul className="flex flex-col gap-3">
            {conflicts.map((conflict) => (
              <ConflictCard
                key={conflict.id}
                conflict={conflict}
                isActing={actingId === conflict.id}
                locale={locale}
                onResolve={(id, choice) => {
                  clearError()
                  void resolveConflict(id, choice)
                }}
              />
            ))}
          </ul>
        </section>
      )}

      {phase === "ready" && held.length > 0 && (
        <section className="flex flex-col gap-3" aria-labelledby="import-held-title">
          <h2 id="import-held-title" className="text-base font-semibold text-foreground">
            {t("heldTitle")}
          </h2>
          <p className="text-xs text-muted-foreground">{t("heldHint")}</p>
          <ul className="flex flex-col gap-3">
            {held.map((record) => (
              <HeldCard key={record.id} record={record} />
            ))}
          </ul>
        </section>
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
        <ActionConfirm
          // key resets the reason box whenever a different action opens
          key={`${confirming.action}-${confirming.review.id}`}
          pending={confirming}
          isActing={actingId === confirming.review.id}
          onCancel={() => setConfirming(null)}
          onConfirm={handleConfirm}
        />
      )}
    </div>
  )
}

// --- Sub-components ---

function ReviewCard({ review, isActing, locale, onAsk }: ReviewCardProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  const isUrlChange = review.kind === "url_change"
  const buttonClass = "rounded-md border border-border px-3 py-1.5 text-xs text-foreground hover:bg-muted disabled:opacity-50"
  const primaryClass = "rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50"

  return (
    <li className="flex flex-col gap-4 rounded-xl border border-border p-4" data-testid={`import-review-${review.id}`}>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="outline">{isUrlChange ? t("kindUrlChange") : t("kindDuplicate")}</Badge>
        <p className="text-xs text-muted-foreground">{review.reason}</p>
      </div>
      <p className="text-xs text-muted-foreground">
        {t("sourceRecordLabel")}: {review.source_key}
        {review.source_record_key ? ` / ${review.source_record_key}` : ""}
      </p>

      <div className="grid gap-3 sm:grid-cols-2">
        <EventSide label={t("waitingLabel")} event={review.event} />
        <EventSide label={t("existingLabel")} event={review.related_event} />
      </div>

      <p className="text-xs text-muted-foreground">{isUrlChange ? t("hintUrlChange") : t("hintDuplicate")}</p>

      <div className="flex flex-wrap items-center justify-end gap-2">
        <Link href={`/${locale}/events/${review.event.id}`} className={buttonClass}>
          {t("viewEvent")}
        </Link>
        {isUrlChange ? (
          <>
            <button type="button" onClick={() => onAsk("declineMatch", review)} disabled={isActing} className={buttonClass}>
              {t("declineButton")}
            </button>
            <button type="button" onClick={() => onAsk("approveMatch", review)} disabled={isActing} className={primaryClass}>
              {isActing ? t("approving") : t("approveButton")}
            </button>
          </>
        ) : (
          <>
            <button type="button" onClick={() => onAsk("rejectEvent", review)} disabled={isActing} className={buttonClass}>
              {t("rejectEventButton")}
            </button>
            <button type="button" onClick={() => onAsk("approveEvent", review)} disabled={isActing} className={primaryClass}>
              {isActing ? t("working") : t("approveEventButton")}
            </button>
          </>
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
          {t("sourceLabel")}: {item.source}
          {item.source_record_key ? ` / ${item.source_record_key}` : ""} · {t("missingSince")}: {new Date(item.missing_since).toLocaleDateString(locale)}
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

function ActionConfirm({ pending, isActing, onCancel, onConfirm }: ActionConfirmProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  const [reason, setReason] = useState("")
  const keys = CONFIRM_KEYS[pending.action]
  const needsReason = pending.action === "rejectEvent"
  const canConfirm = !isActing && (!needsReason || reason.trim().length > 0)

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4">
      <div role="dialog" aria-modal="true" className="w-full max-w-sm rounded-xl border border-border bg-card p-6 shadow-lg">
        <h2 className="mb-2 text-base font-semibold text-foreground">{t(keys.title)}</h2>
        <p className="mb-4 text-sm text-muted-foreground">
          {t(keys.body, { pending: pending.review.event.name, existing: pending.review.related_event.name })}
        </p>
        {needsReason && (
          <label className="mb-4 flex flex-col gap-1 text-xs text-muted-foreground">
            {t("reasonLabel")}
            <textarea
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              rows={3}
              maxLength={500}
              className="rounded-md border border-border bg-background p-2 text-sm text-foreground"
            />
            {reason.trim().length === 0 && <span>{t("reasonRequired")}</span>}
          </label>
        )}
        <div className="flex justify-end gap-3">
          <button
            type="button"
            onClick={onCancel}
            disabled={isActing}
            className="rounded-md border border-border px-4 py-2 text-sm text-foreground hover:bg-muted disabled:opacity-50"
          >
            {t("cancelButton")}
          </button>
          <button
            type="button"
            onClick={() => onConfirm(reason.trim())}
            disabled={!canConfirm}
            className="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50"
          >
            {t(keys.button)}
          </button>
        </div>
      </div>
    </div>
  )
}

// --- Export ---

export { ImportReviewPage }
export type { ImportReviewPageProps }
