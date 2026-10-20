/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useUpdateOption } from '../../hooks/use-update-option'
import { refreshPromptRoutingDraft } from './lib/draft-state'
import {
  createPromptRoutingSchemas,
  type PromptRoutingRule,
} from './lib/schema'

export function usePromptRoutingDraft(raw: string, editorOpen: boolean) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const schema = useMemo(() => createPromptRoutingSchemas(t).rules, [t])
  const savedRules = useMemo(() => {
    try {
      const values: unknown = JSON.parse(raw)
      if (!Array.isArray(values)) return null
      return schema.parse(
        values.map((value: unknown) => {
          if (!value || typeof value !== 'object' || Array.isArray(value)) {
            return value
          }
          return { case_sensitive: false, ...value }
        })
      )
    } catch {
      return null
    }
  }, [raw, schema])
  const serializedSaved = savedRules ? JSON.stringify(savedRules) : ''
  const [rules, setRules] = useState<PromptRoutingRule[]>(savedRules ?? [])
  const [baseline, setBaseline] = useState(serializedSaved)
  const [conflict, setConflict] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const previousRaw = useRef(raw)
  const serializedDraft = JSON.stringify(rules)
  const dirty = baseline !== serializedDraft

  useEffect(() => {
    if (raw === previousRaw.current) return
    previousRaw.current = raw
    const refreshed = refreshPromptRoutingDraft(
      { rules, baseline, conflict },
      savedRules,
      editorOpen
    )
    setRules(refreshed.rules)
    setBaseline(refreshed.baseline)
    setConflict(refreshed.conflict)
  }, [raw, savedRules, rules, baseline, conflict, editorOpen])

  const save = async () => {
    if (!savedRules || conflict || editorOpen || updateOption.isPending) return
    const parsed = schema.safeParse(rules)
    if (!parsed.success) {
      setSaveError(parsed.error.issues[0]?.message ?? t('Failed to save'))
      return
    }
    const value = JSON.stringify(parsed.data)
    setSaveError(null)
    try {
      await updateOption.mutateAsync({
        key: 'prompt_routing_setting.rules',
        value,
      })
      setBaseline(value)
    } catch (error) {
      setSaveError(error instanceof Error ? error.message : t('Failed to save'))
    }
  }

  const discard = () => {
    setRules(savedRules ?? [])
    setBaseline(serializedSaved)
    setConflict(false)
    setSaveError(null)
  }

  return {
    rules,
    setRules,
    dirty,
    conflict,
    saveError,
    loadError: !savedRules,
    saving: updateOption.isPending,
    save,
    discard,
  }
}
