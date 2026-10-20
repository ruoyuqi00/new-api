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
import { zodResolver } from '@hookform/resolvers/zod'
import { useId, useMemo } from 'react'
import { Controller, FormProvider, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import type { Option } from '@/components/multi-select'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldDescription,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'

import { ensurePromptRoutingCounterId } from './lib/rule-identity'
import {
  createPromptRoutingSchemas,
  EMPTY_PROMPT_ROUTING_RULE,
  type PromptRoutingRule,
  type PromptRoutingRuleInput,
} from './lib/schema'
import { RuleRequestLimitFields } from './rule-request-limit-fields'
import { RuleSelectionFields } from './rule-selection-fields'

type Props = {
  rule: PromptRoutingRule | null
  rules: PromptRoutingRule[]
  conflict: boolean
  groups: Option[]
  models: Option[]
  channels: Option[]
  onClose: () => void
  onDiscard: () => void
  onSave: (rule: PromptRoutingRule) => void
}

export function PromptRoutingRuleEditor(props: Props) {
  const { t } = useTranslation()
  const id = useId()
  const schema = useMemo(() => createPromptRoutingSchemas(t).rule, [t])
  const form = useForm<PromptRoutingRuleInput, unknown, PromptRoutingRule>({
    resolver: zodResolver(schema),
    defaultValues: props.rule ?? EMPTY_PROMPT_ROUTING_RULE,
  })
  const onSubmit = (rule: PromptRoutingRule) => {
    if (props.conflict) return
    if (
      props.rules.some(
        (existing) =>
          existing.name !== props.rule?.name && existing.name === rule.name
      )
    ) {
      form.setError('name', { message: t('Rule names must be unique') })
      return
    }
    const normalized = ensurePromptRoutingCounterId(rule)
    if (
      normalized.id &&
      props.rules.some(
        (existing) =>
          existing.name !== props.rule?.name && existing.id === normalized.id
      )
    ) {
      form.setError('root', { message: t('Rule IDs must be unique') })
      return
    }
    props.onSave(normalized)
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !props.conflict) props.onClose()
      }}
      title={props.rule ? t('Edit Rule') : t('Add Rule')}
      description={t(
        'Changes are applied to the draft. Save all rules to publish.'
      )}
      showCloseButton={!props.conflict}
      footer={
        <>
          <Button
            type='button'
            variant='outline'
            onClick={props.conflict ? props.onDiscard : props.onClose}
          >
            {props.conflict ? t('Discard draft') : t('Cancel')}
          </Button>
          <Button type='submit' form={id} disabled={props.conflict}>
            {t('Apply to draft')}
          </Button>
        </>
      }
    >
      <FormProvider {...form}>
        <form id={id} onSubmit={form.handleSubmit(onSubmit)}>
          <FieldGroup>
            {props.conflict && (
              <Alert variant='destructive'>
                <AlertDescription>
                  {t(
                    'Saved rules changed elsewhere. Discard the draft to reload before saving.'
                  )}
                </AlertDescription>
              </Alert>
            )}
            <div className='grid gap-4 sm:grid-cols-2'>
              <Field data-invalid={!!form.formState.errors.name}>
                <FieldLabel htmlFor={`${id}-name`}>{t('Rule Name')}</FieldLabel>
                <Input
                  id={`${id}-name`}
                  autoComplete='off'
                  {...form.register('name')}
                  aria-invalid={!!form.formState.errors.name}
                />
                <FieldError errors={[form.formState.errors.name]} />
              </Field>
              <Field data-invalid={!!form.formState.errors.priority}>
                <FieldLabel htmlFor={`${id}-priority`}>
                  {t('Priority')}
                </FieldLabel>
                <Input
                  id={`${id}-priority`}
                  type='number'
                  min={-1000000}
                  max={1000000}
                  step={1}
                  {...form.register('priority', { valueAsNumber: true })}
                  aria-invalid={!!form.formState.errors.priority}
                />
                <FieldError errors={[form.formState.errors.priority]} />
              </Field>
            </div>
            <Controller
              control={form.control}
              name='enabled'
              render={({ field }) => (
                <Field orientation='horizontal'>
                  <FieldLabel htmlFor={`${id}-enabled`}>
                    {t('Enable rule')}
                  </FieldLabel>
                  <Switch
                    id={`${id}-enabled`}
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                </Field>
              )}
            />
            <RuleSelectionFields
              id={id}
              groups={props.groups}
              models={props.models}
              channels={props.channels}
            />
            <RuleRequestLimitFields id={id} />
            <FieldError errors={[form.formState.errors.root]} />
            <Controller
              control={form.control}
              name='match_type'
              render={({ field }) => (
                <Field>
                  <FieldLabel id={`${id}-match`}>{t('Match type')}</FieldLabel>
                  <ToggleGroup
                    value={[field.value]}
                    onValueChange={(values) => {
                      if (values[0]) field.onChange(values[0])
                    }}
                    variant='outline'
                    aria-labelledby={`${id}-match`}
                  >
                    <ToggleGroupItem value='contains'>
                      {t('Keyword')}
                    </ToggleGroupItem>
                    <ToggleGroupItem value='regex'>
                      {t('Regular expression')}
                    </ToggleGroupItem>
                  </ToggleGroup>
                </Field>
              )}
            />
            <Field data-invalid={!!form.formState.errors.pattern}>
              <FieldLabel htmlFor={`${id}-pattern`}>
                {t('Match pattern')}
              </FieldLabel>
              <Textarea
                id={`${id}-pattern`}
                {...form.register('pattern')}
                aria-invalid={!!form.formState.errors.pattern}
                className='min-h-24 font-mono text-sm'
              />
              <FieldDescription>
                {t(
                  'Regex uses Go RE2. Use the draft tester to check syntax and matching.'
                )}
              </FieldDescription>
              <FieldError errors={[form.formState.errors.pattern]} />
            </Field>
            <Controller
              control={form.control}
              name='case_sensitive'
              render={({ field }) => (
                <Field orientation='horizontal'>
                  <FieldLabel htmlFor={`${id}-case`}>
                    {t('Case sensitive')}
                  </FieldLabel>
                  <Switch
                    id={`${id}-case`}
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                </Field>
              )}
            />
          </FieldGroup>
        </form>
      </FormProvider>
    </Dialog>
  )
}
