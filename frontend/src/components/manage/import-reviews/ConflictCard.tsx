import type { JSX } from "react"
import Link from "next/link"
import { useTranslations } from "next-intl"

import { Badge } from "@/components/ui/badge"
import type { ConflictChoice, ImportConflict } from "@/types/api"

// --- Types & Props ---

interface ConflictCardProps {
  conflict: ImportConflict
  isActing: boolean
  locale: string
  onResolve: (id: number, choice: ConflictChoice) => void
}

interface ValueBoxProps {
  label: string
  value: string
}

// FIELDS are the conflict fields that have a translated label under importReviews.fields.
const FIELDS = ["name", "full_name", "note", "website_url", "city", "country", "start_date", "end_date", "deadlines"] as const

// --- Component ---

// ConflictCard shows one field that both the Source and a person changed, with the
// two candidate values side by side. "deadlines" is an ambiguous deadline match with
// no single upstream value to write, so only "keep current" is offered for it.
function ConflictCard({ conflict, isActing, locale, onResolve }: ConflictCardProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  const canUseUpstream = conflict.field !== "deadlines"
  const fieldLabel = (FIELDS as readonly string[]).includes(conflict.field)
    ? t(`fields.${conflict.field as (typeof FIELDS)[number]}`)
    : conflict.field

  return (
    <li className="flex flex-col gap-4 rounded-xl border border-border p-4" data-testid={`import-conflict-${conflict.id}`}>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="outline">{fieldLabel}</Badge>
        <p className="text-xs text-muted-foreground">
          {conflict.event.name} #{conflict.event.id} · {t("sourceRecordLabel")}: {conflict.source_key}
          {conflict.source_record_key ? ` / ${conflict.source_record_key}` : ""}
        </p>
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        <ValueBox label={t("conflictCurrent")} value={conflict.current_value} />
        <ValueBox label={t("conflictUpstream")} value={conflict.upstream_value} />
      </div>
      <p className="text-xs text-muted-foreground">
        {t("conflictBase")}: {conflict.base_value || t("emptyValue")}
      </p>

      <div className="flex flex-wrap items-center justify-end gap-2">
        <Link
          href={`/${locale}/events/${conflict.event.id}`}
          className="rounded-md border border-border px-3 py-1.5 text-xs text-foreground hover:bg-muted"
        >
          {t("viewEvent")}
        </Link>
        <button
          type="button"
          onClick={() => onResolve(conflict.id, "current")}
          disabled={isActing}
          className="rounded-md border border-border px-3 py-1.5 text-xs text-foreground hover:bg-muted disabled:opacity-50"
        >
          {t("keepCurrentButton")}
        </button>
        {canUseUpstream && (
          <button
            type="button"
            onClick={() => onResolve(conflict.id, "upstream")}
            disabled={isActing}
            className="rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:opacity-90 disabled:opacity-50"
          >
            {isActing ? t("working") : t("useUpstreamButton")}
          </button>
        )}
      </div>
    </li>
  )
}

// --- Sub-components ---

function ValueBox({ label, value }: ValueBoxProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  return (
    <div className="flex min-w-0 flex-col gap-1 rounded-lg bg-muted/40 p-3">
      <span className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{label}</span>
      <span className="break-words text-sm text-foreground">{value || t("emptyValue")}</span>
    </div>
  )
}

// --- Export ---

export { ConflictCard }
export type { ConflictCardProps }
