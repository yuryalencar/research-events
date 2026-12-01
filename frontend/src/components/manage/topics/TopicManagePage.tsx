"use client"

import { useState } from "react"
import type { JSX, FormEvent } from "react"
import Link from "next/link"
import { useTranslations } from "next-intl"

import { Badge } from "@/components/ui/badge"
import { useAdminTopics } from "@/hooks/useAdminTopics"
import { MAX_TOPIC_NAME_LENGTH } from "@/lib/constants"
import type { Topic } from "@/types/api"

// --- Types & Props ---

interface TopicManagePageProps {
  locale: string
  onAuthError: () => void
}

interface TopicRowProps {
  topic: Topic
  isSaving: boolean
  onRename: (id: number, name: string) => Promise<boolean>
  onAskRetire: (topic: Topic) => void
  onStartEdit: () => void // lets the page clear a stale error before a new action
}

interface RetireConfirmProps {
  topic: Topic
  isSaving: boolean
  onCancel: () => void
  onConfirm: () => void
}

// --- Component ---

// TopicManagePage is the admin screen for ticket #3: add, rename and retire
// Topics without a release. All state lives in useAdminTopics; this file only
// renders it. Retire is confirmed in a modal because it cannot be undone here.
function TopicManagePage({ locale, onAuthError }: TopicManagePageProps): JSX.Element {
  const t = useTranslations("manage.topics")
  const tRoot = useTranslations()
  const { topics, phase, isSaving, error, create, rename, retire, clearError } = useAdminTopics(onAuthError)

  const [newName, setNewName] = useState("")
  const [retiring, setRetiring] = useState<Topic | null>(null)

  async function handleCreate(event: FormEvent<HTMLFormElement>): Promise<void> {
    event.preventDefault()
    if (newName.trim() === "") return
    if (await create(newName)) setNewName("")
  }

  async function handleConfirmRetire(): Promise<void> {
    if (!retiring) return
    await retire(retiring.id)
    setRetiring(null)
  }

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-6 px-4 py-8 sm:px-6">
      <div className="flex flex-col gap-1">
        <Link href={`/${locale}/manage/admin`} className="text-xs text-muted-foreground hover:text-foreground">
          {t("backLink")}
        </Link>
        <h1 className="text-xl font-semibold text-foreground">{t("title")}</h1>
      </div>

      {/* Create form */}
      <form onSubmit={handleCreate} className="flex flex-col gap-2 rounded-xl border border-border p-4">
        <label htmlFor="new-topic-name" className="text-xs font-medium text-muted-foreground">
          {t("createLabel")}
        </label>
        <div className="flex flex-col gap-2 sm:flex-row">
          <input
            id="new-topic-name"
            value={newName}
            maxLength={MAX_TOPIC_NAME_LENGTH}
            placeholder={t("createPlaceholder")}
            onChange={(e) => {
              setNewName(e.target.value)
              clearError()
            }}
            className="flex-1 rounded-md border border-border bg-background px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-primary"
          />
          <button
            type="submit"
            disabled={isSaving || newName.trim() === ""}
            className="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground transition-opacity hover:opacity-90 disabled:opacity-50"
          >
            {t("createButton")}
          </button>
        </div>
        <p className="text-xs text-muted-foreground">{t("nameHint")}</p>
      </form>

      {error && (
        <p role="alert" className="text-sm text-red-500">
          {tRoot(error)}
        </p>
      )}

      {phase === "loading" && <p className="text-sm text-muted-foreground">{t("loading")}</p>}
      {phase === "error" && <p className="text-sm text-red-500">{t("errorLoad")}</p>}
      {phase === "ready" && topics.length === 0 && <p className="text-sm text-muted-foreground">{t("empty")}</p>}

      {phase === "ready" && topics.length > 0 && (
        <ul className="flex flex-col gap-2">
          {topics.map((topic) => (
            <TopicRow
              key={topic.id}
              topic={topic}
              isSaving={isSaving}
              onRename={rename}
              onAskRetire={setRetiring}
              onStartEdit={clearError}
            />
          ))}
        </ul>
      )}

      {retiring && (
        <RetireConfirm
          topic={retiring}
          isSaving={isSaving}
          onCancel={() => setRetiring(null)}
          onConfirm={handleConfirmRetire}
        />
      )}
    </div>
  )
}

// --- Sub-components ---

function TopicRow({ topic, isSaving, onRename, onAskRetire, onStartEdit }: TopicRowProps): JSX.Element {
  const t = useTranslations("manage.topics")
  const [isEditing, setIsEditing] = useState(false)
  const [draft, setDraft] = useState(topic.name)
  const isRetired = Boolean(topic.retired_at)

  async function handleSave(): Promise<void> {
    if (await onRename(topic.id, draft)) setIsEditing(false)
  }

  return (
    <li className="flex flex-col gap-3 rounded-xl border border-border p-4 sm:flex-row sm:items-center sm:justify-between">
      <div className="flex min-w-0 flex-col gap-1">
        {isEditing ? (
          <input
            aria-label={t("renameButton")}
            value={draft}
            maxLength={MAX_TOPIC_NAME_LENGTH}
            onChange={(e) => setDraft(e.target.value)}
            className="rounded-md border border-border bg-background px-3 py-1.5 text-sm focus:outline-none focus:ring-2 focus:ring-primary"
          />
        ) : (
          <span className="truncate text-sm font-medium text-foreground">{topic.name}</span>
        )}
        <span className="text-xs text-muted-foreground">
          {t("slugLabel")}: <code>{topic.slug}</code>
        </span>
      </div>

      <div className="flex items-center gap-2">
        <Badge variant={isRetired ? "secondary" : "outline"}>
          {isRetired ? t("statusRetired") : t("statusActive")}
        </Badge>

        {isEditing ? (
          <>
            <button
              type="button"
              onClick={handleSave}
              disabled={isSaving || draft.trim() === ""}
              className="rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground disabled:opacity-50"
            >
              {t("saveButton")}
            </button>
            <button
              type="button"
              onClick={() => {
                setDraft(topic.name)
                setIsEditing(false)
              }}
              className="rounded-md border border-border px-3 py-1.5 text-xs text-foreground hover:bg-muted"
            >
              {t("cancelButton")}
            </button>
          </>
        ) : (
          <>
            <button
              type="button"
              onClick={() => {
                onStartEdit()
                setIsEditing(true)
              }}
              className="rounded-md border border-border px-3 py-1.5 text-xs text-foreground hover:bg-muted"
            >
              {t("renameButton")}
            </button>
            {!isRetired && (
              <button
                type="button"
                onClick={() => {
                  onStartEdit()
                  onAskRetire(topic)
                }}
                disabled={isSaving}
                className="rounded-md border border-red-300 px-3 py-1.5 text-xs text-red-600 hover:bg-red-50 disabled:opacity-50"
              >
                {t("retireButton")}
              </button>
            )}
          </>
        )}
      </div>
    </li>
  )
}

function RetireConfirm({ topic, isSaving, onCancel, onConfirm }: RetireConfirmProps): JSX.Element {
  const t = useTranslations("manage.topics")
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4">
      <div role="dialog" aria-modal="true" className="w-full max-w-sm rounded-xl border border-border bg-card p-6 shadow-lg">
        <h2 className="mb-2 text-base font-semibold text-foreground">{t("retireConfirmTitle")}</h2>
        <p className="mb-6 text-sm text-muted-foreground">{t("retireConfirmBody", { name: topic.name })}</p>
        <div className="flex justify-end gap-3">
          <button
            type="button"
            onClick={onCancel}
            disabled={isSaving}
            className="rounded-md border border-border px-4 py-2 text-sm text-foreground hover:bg-muted disabled:opacity-50"
          >
            {t("cancelButton")}
          </button>
          <button
            type="button"
            onClick={onConfirm}
            disabled={isSaving}
            className="rounded-md bg-red-600 px-4 py-2 text-sm font-medium text-white hover:opacity-90 disabled:opacity-50"
          >
            {t("retireConfirmButton")}
          </button>
        </div>
      </div>
    </div>
  )
}

// --- Export ---

export { TopicManagePage }
export type { TopicManagePageProps }
