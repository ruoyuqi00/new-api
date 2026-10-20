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
import { useQuery } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from '@/components/ui/empty'

import {
  SettingsPageActionsPortal,
  SettingsPageFormActions,
  SettingsPageTitleStatusPortal,
} from '../../components/settings-page-context'
import { SettingsSection } from '../../components/settings-section'
import { getPromptRoutingOptions } from './api'
import { PromptRoutingDraftTester } from './draft-tester'
import { getPromptRoutingScopeOptions } from './lib/options'
import type { PromptRoutingRule } from './lib/schema'
import { PromptRoutingMasterSwitch } from './routing-master-switch'
import { PromptRoutingRuleCard } from './rule-card'
import { PromptRoutingRuleEditor } from './rule-editor-dialog'
import { usePromptRoutingDraft } from './use-prompt-routing-draft'

type Props = { rulesJson: string; enabled: boolean }

export function PromptRoutingSection(props: Props) {
  const { t } = useTranslation()
  const [editing, setEditing] = useState<{
    rule: PromptRoutingRule | null
  } | null>(null)
  const draft = usePromptRoutingDraft(props.rulesJson, editing !== null)
  const query = useQuery({
    queryKey: ['prompt-routing-options'],
    queryFn: getPromptRoutingOptions,
  })
  const scopeOptions = useMemo(
    () => getPromptRoutingScopeOptions(query.data ?? [], draft.rules),
    [query.data, draft.rules]
  )
  const channelOptions = useMemo(() => {
    const channels = new Map(
      (query.data ?? []).map((channel) => [
        channel.id,
        {
          value: String(channel.id),
          label: `#${channel.id} ${channel.name}${channel.status === 1 ? '' : ` · ${t('Disabled')}`}`,
        },
      ])
    )
    for (const rule of draft.rules) {
      for (const id of rule.channel_ids) {
        if (!channels.has(id)) {
          channels.set(id, {
            value: String(id),
            label: t('Channel #{{id}} unavailable', { id }),
          })
        }
      }
    }
    return [...channels.values()]
  }, [query.data, draft.rules, t])
  const orderedRules = useMemo(
    () =>
      draft.rules
        .map((rule, index) => ({ rule, index }))
        .sort((a, b) => b.rule.priority - a.rule.priority || a.index - b.index),
    [draft.rules]
  )
  const editDisabled = draft.saving || draft.loadError || draft.conflict
  const applyRule = (rule: PromptRoutingRule) => {
    if (!editing || draft.conflict || draft.loadError) return
    const originalName = editing.rule?.name
    draft.setRules((current) => {
      if (!originalName) return [...current, rule]
      return current.map((value) =>
        value.name === originalName ? rule : value
      )
    })
    setEditing(null)
  }
  const discardDraft = () => {
    setEditing(null)
    draft.discard()
  }
  const moveRule = (position: number, offset: number) => {
    const current = orderedRules[position]
    const target = orderedRules[position + offset]
    if (!current || !target || current.rule.priority !== target.rule.priority) {
      return
    }
    draft.setRules((rules) => {
      const next = [...rules]
      ;[next[current.index], next[target.index]] = [
        next[target.index],
        next[current.index],
      ]
      return next
    })
  }
  return (
    <SettingsSection title={t('Prompt Routing')}>
      <PromptRoutingMasterSwitch enabled={props.enabled} />
      <SettingsPageTitleStatusPortal>
        {(draft.dirty || editing) && !draft.loadError && (
          <Badge variant='secondary'>{t('Unsaved changes')}</Badge>
        )}
      </SettingsPageTitleStatusPortal>
      <SettingsPageActionsPortal>
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={editDisabled || draft.rules.length >= 100}
          onClick={() => setEditing({ rule: null })}
        >
          <Plus aria-hidden='true' />
          {t('Add Rule')}
        </Button>
      </SettingsPageActionsPortal>
      <SettingsPageFormActions
        onSave={draft.save}
        onReset={discardDraft}
        isSaving={draft.saving}
        isSaveDisabled={
          !draft.dirty || draft.loadError || draft.conflict || editing !== null
        }
        isResetDisabled={!draft.dirty && !draft.conflict && editing === null}
        saveLabel='Save all rules'
        resetLabel='Discard draft'
      />
      <Alert>
        <AlertDescription className='grid gap-2 text-xs'>
          <p>
            {t(
              'Route the latest user text by keyword or regex. Higher priorities run first; list order breaks ties.'
            )}
          </p>
          <p>
            {t(
              'Supports Chat Completions, Responses, Claude Messages and Gemini generateContent. Stateful Responses requests bypass these rules.'
            )}
          </p>
          <p>
            {t(
              'Request models and prices stay unchanged. Unmatched or unavailable targets use normal routing; matches do not update channel affinity.'
            )}
          </p>
          <p>
            {t(
              'Request caps limit preferred routing only. Normal routing may still choose the same channel.'
            )}
          </p>
        </AlertDescription>
      </Alert>
      {draft.loadError && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t('Saved routing rules are invalid. They have not been replaced.')}
          </AlertDescription>
        </Alert>
      )}
      {draft.conflict && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t(
              'Saved rules changed elsewhere. Discard the draft to reload before saving.'
            )}
          </AlertDescription>
        </Alert>
      )}
      {draft.saveError && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t('Failed to save')}: {draft.saveError}
          </AlertDescription>
        </Alert>
      )}
      {query.isPending && (
        <p role='status' className='text-muted-foreground text-sm'>
          {t('Loading channel options...')}
        </p>
      )}
      {query.isError && (
        <Alert variant='destructive'>
          <AlertDescription className='flex flex-wrap items-center justify-between gap-2'>
            <span>{t('Failed to load routing options')}</span>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => void query.refetch()}
              disabled={query.isFetching}
            >
              {t('Retry')}
            </Button>
          </AlertDescription>
        </Alert>
      )}
      {!draft.loadError && (
        <>
          <div className='flex flex-wrap items-center justify-between gap-2 text-sm'>
            <span className='text-muted-foreground'>
              {t('{{count}} rules', { count: draft.rules.length })} / 100
            </span>
            <span className='text-muted-foreground text-xs'>
              {t('Move rules to change the order within the same priority.')}
            </span>
          </div>
          {draft.rules.length === 0 ? (
            <Empty className='border'>
              <EmptyHeader>
                <EmptyTitle>{t('No rules yet')}</EmptyTitle>
                <EmptyDescription>
                  {t('Normal routing applies until an enabled rule matches.')}
                </EmptyDescription>
              </EmptyHeader>
            </Empty>
          ) : (
            <div className='grid gap-3'>
              {orderedRules.map(({ rule, index }, position) => (
                <PromptRoutingRuleCard
                  key={rule.id || rule.name}
                  rule={rule}
                  channels={channelOptions}
                  canMoveUp={
                    position > 0 &&
                    orderedRules[position - 1]?.rule.priority === rule.priority
                  }
                  canMoveDown={
                    position < orderedRules.length - 1 &&
                    orderedRules[position + 1]?.rule.priority === rule.priority
                  }
                  disabled={editDisabled}
                  onToggle={(enabled) =>
                    draft.setRules((rules) =>
                      rules.map((value, i) =>
                        i === index ? { ...value, enabled } : value
                      )
                    )
                  }
                  onEdit={() => setEditing({ rule })}
                  onDelete={() =>
                    draft.setRules((rules) =>
                      rules.filter((_, i) => i !== index)
                    )
                  }
                  onMove={(offset) => moveRule(position, offset)}
                />
              ))}
            </div>
          )}
          <PromptRoutingDraftTester
            rules={draft.rules}
            groups={scopeOptions.groups}
            models={scopeOptions.models}
            disabled={draft.saving}
          />
        </>
      )}
      {editing && (
        <PromptRoutingRuleEditor
          rule={editing.rule}
          rules={draft.rules}
          conflict={draft.conflict}
          groups={scopeOptions.groups}
          models={scopeOptions.models}
          channels={channelOptions}
          onClose={() => setEditing(null)}
          onDiscard={discardDraft}
          onSave={applyRule}
        />
      )}
    </SettingsSection>
  )
}
