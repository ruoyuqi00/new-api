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
import { ArrowDown, ArrowUp } from 'lucide-react'
import { Controller, useFormContext, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { MultiSelect, type Option } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  FieldGroup,
} from '@/components/ui/field'

import type { PromptRoutingRule } from './lib/schema'

type Props = {
  id: string
  groups: Option[]
  models: Option[]
  channels: Option[]
}

export function RuleSelectionFields(props: Props) {
  const { t } = useTranslation()
  const form = useFormContext<PromptRoutingRule>()
  const channelIds = useWatch({ control: form.control, name: 'channel_ids' })
  const moveChannel = (index: number, offset: number) => {
    const next = [...channelIds]
    const target = index + offset
    ;[next[index], next[target]] = [next[target], next[index]]
    form.setValue('channel_ids', next, {
      shouldDirty: true,
      shouldValidate: true,
    })
  }
  return (
    <FieldGroup>
      <Controller
        control={form.control}
        name='groups'
        render={({ field, fieldState }) => (
          <Field data-invalid={fieldState.invalid}>
            <FieldLabel htmlFor={`${props.id}-groups`}>
              {t('Applicable groups')}
            </FieldLabel>
            <MultiSelect
              id={`${props.id}-groups`}
              options={props.groups}
              selected={field.value}
              onChange={field.onChange}
              placeholder={t('Select groups')}
              maxVisibleChips={5}
            />
            <FieldError errors={[fieldState.error]} />
          </Field>
        )}
      />
      <Controller
        control={form.control}
        name='models'
        render={({ field, fieldState }) => (
          <Field data-invalid={fieldState.invalid}>
            <FieldLabel htmlFor={`${props.id}-models`}>
              {t('Applicable models')}
            </FieldLabel>
            <MultiSelect
              id={`${props.id}-models`}
              options={props.models}
              selected={field.value}
              onChange={field.onChange}
              placeholder={t('Select models')}
              maxVisibleChips={5}
            />
            <FieldError errors={[fieldState.error]} />
          </Field>
        )}
      />
      <Controller
        control={form.control}
        name='channel_ids'
        render={({ field, fieldState }) => (
          <Field data-invalid={fieldState.invalid}>
            <FieldLabel htmlFor={`${props.id}-channels`}>
              {t('Target channels')}
            </FieldLabel>
            <MultiSelect
              id={`${props.id}-channels`}
              options={props.channels}
              selected={field.value.map(String)}
              onChange={(values) => field.onChange(values.map(Number))}
              placeholder={t('Select target channels')}
              maxVisibleChips={5}
            />
            <FieldDescription>
              {t(
                'Channels are tried in this order. Unavailable targets fall back to normal routing.'
              )}
            </FieldDescription>
            <FieldError errors={[fieldState.error]} />
          </Field>
        )}
      />
      {channelIds.length > 0 && (
        <ol className='grid gap-2'>
          {channelIds.map((channelId, index) => (
            <li
              key={channelId}
              className='flex min-w-0 items-center gap-2 text-sm'
            >
              <span className='text-muted-foreground shrink-0 tabular-nums'>
                {index + 1}.
              </span>
              <span className='min-w-0 flex-1 break-words'>
                {props.channels.find(
                  (channel) => channel.value === String(channelId)
                )?.label ?? `#${channelId}`}
              </span>
              <Button
                type='button'
                size='icon-sm'
                variant='ghost'
                aria-label={t('Move channel up')}
                disabled={index === 0}
                onClick={() => moveChannel(index, -1)}
              >
                <ArrowUp aria-hidden='true' />
              </Button>
              <Button
                type='button'
                size='icon-sm'
                variant='ghost'
                aria-label={t('Move channel down')}
                disabled={index === channelIds.length - 1}
                onClick={() => moveChannel(index, 1)}
              >
                <ArrowDown aria-hidden='true' />
              </Button>
            </li>
          ))}
        </ol>
      )}
    </FieldGroup>
  )
}
