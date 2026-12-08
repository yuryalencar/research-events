"use client"

import type { JSX } from "react"
import { useTranslations } from "next-intl"

import { useTopics } from "@/hooks/useTopics"
import { MAX_TOPICS } from "@/lib/constants"
import { pickableTopics } from "@/lib/topics"

// --- Types & Props ---

interface TopicPickerProps {
  selected: string[] // Topic slugs
  onChange: (slugs: string[]) => void
  hasError?: boolean
  // includeRetired is for the admin review form: an Event may already carry a
  // retired Topic, which must stay visible (and uncheckable). Retired Topics
  // nobody selected are always hidden — they cannot be chosen for new Events.
  includeRetired?: boolean
}

// --- Component ---

// TopicPicker lets a user choose between 1 and MAX_TOPICS Topics from the
// admin-managed list. Shared by the public submit form and the admin review
// form so both enforce the same limits. Once MAX_TOPICS are chosen the
// remaining checkboxes are disabled, so the limit is visible rather than only
// reported as an error after the fact.
function TopicPicker({ selected, onChange, hasError = false, includeRetired = false }: TopicPickerProps): JSX.Element {
  const t = useTranslations("submit.step2")
  const { topics, isLoading } = useTopics({ includeRetired })

  const atLimit = selected.length >= MAX_TOPICS

  const toggle = (slug: string): void => {
    onChange(selected.includes(slug) ? selected.filter((s) => s !== slug) : [...selected, slug])
  }

  if (isLoading) {
    return <p className="text-sm text-muted-foreground">{t("topicsLoading")}</p>
  }

  return (
    <fieldset
      className={`flex flex-col gap-1.5 rounded-md border p-3 ${hasError ? "border-red-400" : "border-border"}`}
    >
      <legend className="sr-only">{t("topics")}</legend>
      {pickableTopics(topics, selected).map((topic) => {
        const checked = selected.includes(topic.slug)
        return (
          <label key={topic.id} className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={checked}
              disabled={!checked && atLimit}
              onChange={() => toggle(topic.slug)}
            />
            {topic.name}
            {topic.retired_at && (
              <span className="text-xs text-muted-foreground">{t("topicRetiredSuffix")}</span>
            )}
          </label>
        )
      })}
      <p className="text-xs text-muted-foreground">{t("topicsHint", { max: MAX_TOPICS })}</p>
    </fieldset>
  )
}

// --- Export ---

export { TopicPicker }
export type { TopicPickerProps }
