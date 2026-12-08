import type { JSX } from "react"
import { useTranslations } from "next-intl"

import { Badge } from "@/components/ui/badge"
import type { HeldRecord } from "@/types/api"

// --- Types & Props ---

interface HeldCardProps {
  record: HeldRecord
}

// --- Component ---

// HeldCard shows an upstream row the importer held back and why. It has no actions:
// a held record is not an Event, and the importer never invents the missing data.
function HeldCard({ record }: HeldCardProps): JSX.Element {
  const t = useTranslations("manage.importReviews")
  return (
    <li className="flex flex-col gap-3 rounded-xl border border-border p-4" data-testid={`import-held-${record.id}`}>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="outline">{t("heldTitle")}</Badge>
        <p className="text-sm font-medium text-foreground">
          {record.name} <span className="text-muted-foreground">{record.year}</span>
        </p>
        <p className="text-xs text-muted-foreground">
          {t("sourceLabel")}: {record.source_key}
        </p>
      </div>
      {record.website_url && (
        <a
          href={record.website_url}
          target="_blank"
          rel="noopener noreferrer"
          className="truncate text-xs text-primary hover:underline"
        >
          {record.website_url}
        </a>
      )}
      <div className="flex flex-col gap-1">
        <span className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{t("heldReasonsLabel")}</span>
        <ul className="list-disc pl-5 text-xs text-foreground">
          {record.reasons.map((reason) => (
            <li key={`${reason.code}-${reason.text}`}>{reason.text}</li>
          ))}
        </ul>
      </div>
    </li>
  )
}

// --- Export ---

export { HeldCard }
export type { HeldCardProps }
