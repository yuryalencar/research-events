"use client"

import type { JSX } from "react"
import Link from "next/link"
import { useLocale, useTranslations } from "next-intl"

import { Badge } from "@/components/ui/badge"
import { useImportRuns } from "@/hooks/useImportRuns"
import type { ImportRunDetail, ImportRunRecord, ImportRunSummary } from "@/types/api"

// --- Types & Props ---

interface ImportRunsPageProps {
  locale: string
  onAuthError: () => void
}

interface RunCardProps {
  run: ImportRunSummary
  isOpen: boolean
  isLoadingReport: boolean
  report: ImportRunDetail | null
  onToggle: (id: number) => void
}

interface ReportViewProps {
  report: ImportRunDetail
}

interface StatProps {
  label: string
  value: number
}

const STATUS_KEYS = {
  succeeded: "statusSucceeded",
  failed: "statusFailed",
  running: "statusRunning",
} as const satisfies Record<ImportRunSummary["status"], string>

// --- Component ---

// ImportRunsPage lists the importer's runs (ticket #17) and lets an admin open the
// stored report of each: the counts and what happened to every record.
function ImportRunsPage({ locale, onAuthError }: ImportRunsPageProps): JSX.Element {
  const t = useTranslations("manage.importRuns")
  const tRoot = useTranslations()
  const { runs, phase, openRunId, report, isLoadingReport, error, toggleReport } = useImportRuns(onAuthError)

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
      {phase === "ready" && runs.length === 0 && <p className="text-sm text-muted-foreground">{t("empty")}</p>}

      {phase === "ready" && runs.length > 0 && (
        <ul className="flex flex-col gap-4">
          {runs.map((run) => (
            <RunCard
              key={run.id}
              run={run}
              isOpen={openRunId === run.id}
              isLoadingReport={isLoadingReport}
              report={openRunId === run.id ? report : null}
              onToggle={(id) => void toggleReport(id)}
            />
          ))}
        </ul>
      )}
    </div>
  )
}

// --- Sub-components ---

function RunCard({ run, isOpen, isLoadingReport, report, onToggle }: RunCardProps): JSX.Element {
  const t = useTranslations("manage.importRuns")
  const locale = useLocale()
  return (
    <li className="flex flex-col gap-3 rounded-lg border border-border bg-card p-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-medium text-foreground">
          #{run.id} · {run.source}
        </span>
        <Badge>{t(STATUS_KEYS[run.status])}</Badge>
        <span className="text-xs text-muted-foreground">
          {t("modeLabel")}: {t(`mode_${run.mode}`)} · {t("startedLabel")}: {new Date(run.started_at).toLocaleString(locale)}
        </span>
      </div>
      {run.commit && (
        <p className="text-xs text-muted-foreground">
          {t("commitLabel")}: <code>{run.commit.slice(0, 12)}</code>
        </p>
      )}
      {run.error && (
        <p className="text-xs text-red-500">
          {t("errorLabel")}: {run.error}
        </p>
      )}
      <dl className="grid grid-cols-2 gap-2 sm:grid-cols-5">
        <Stat label={t("discoveredLabel")} value={run.discovered} />
        <Stat label={t("createdLabel")} value={run.created} />
        <Stat label={t("updatedLabel")} value={run.updated} />
        <Stat label={t("heldLabel")} value={run.held_for_review} />
        <Stat label={t("failedLabel")} value={run.failed} />
      </dl>
      <div>
        <button
          type="button"
          onClick={() => onToggle(run.id)}
          disabled={isLoadingReport}
          className="rounded-md border border-border px-3 py-1.5 text-xs text-foreground hover:bg-muted disabled:opacity-50"
        >
          {isOpen ? t("hideReport") : t("viewReport")}
        </button>
      </div>
      {isOpen && report && <ReportView report={report} />}
    </li>
  )
}

const OUTCOMES: ReadonlySet<string> = new Set(["created", "unchanged", "updated", "conflict", "duplicate_review", "held_for_review", "skipped", "failed"])

const REASON_CODES: ReadonlySet<string> = new Set(["website", "deadline", "date", "location", "online_only"])

// reasonText shows a record's reason in the admin's language when its stable reason
// codes are known, and falls back to the backend's own text otherwise.
function reasonText(record: ImportRunRecord, t: (key: string) => string): string {
  if (record.out_of_scope) return t("reason_out_of_scope")
  const codes = record.reason_codes ?? []
  if (codes.length > 0 && codes.every((code) => REASON_CODES.has(code))) {
    return codes.map((code) => t(`reason_${code}`)).join("; ")
  }
  return record.reason ?? ""
}

function ReportView({ report }: ReportViewProps): JSX.Element {
  const t = useTranslations("manage.importRuns")
  const data = report.report
  if (!data) return <p className="text-xs text-muted-foreground">{t("reportNoData")}</p>
  return (
    <section className="flex flex-col gap-3 border-t border-border pt-3" aria-label={t("reportTitle")}>
      <dl className="grid grid-cols-2 gap-2 sm:grid-cols-5">
        <Stat label={t("unchangedLabel")} value={data.unchanged} />
        <Stat label={t("conflictsLabel")} value={data.conflicts} />
        <Stat label={t("duplicatesLabel")} value={data.duplicates} />
        <Stat label={t("skippedLabel")} value={data.skipped} />
        <Stat label={t("missingLabel")} value={data.missing} />
      </dl>
      <h3 className="text-sm font-semibold text-foreground">{t("recordsTitle")}</h3>
      <ul className="flex flex-col gap-1 text-xs text-muted-foreground">
        {(data.records ?? []).map((record, index) => (
          <li key={`${record.name}-${index}`}>
            <span className="font-medium text-foreground">{record.name}</span> · {OUTCOMES.has(record.outcome) ? t(`outcome_${record.outcome}`) : record.outcome}
            {reasonText(record, t) ? ` (${reasonText(record, t)})` : ""}
          </li>
        ))}
      </ul>
    </section>
  )
}

function Stat({ label, value }: StatProps): JSX.Element {
  return (
    <div className="flex flex-col">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm font-medium text-foreground">{value}</dd>
    </div>
  )
}

// --- Export ---

export { ImportRunsPage }
export type { ImportRunsPageProps }
