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
import { Controller, useFormContext, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import {
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

import type { PromptRoutingRuleInput } from './lib/schema'

export function RuleRequestLimitFields(props: { id: string }) {
  const { t } = useTranslation()
  const form = useFormContext<PromptRoutingRuleInput>()
  const limitEnabled = useWatch({
    control: form.control,
    name: 'limit_enabled',
  })
  return (
    <FieldGroup>
      <Controller
        control={form.control}
        name='limit_enabled'
        render={({ field }) => (
          <Field orientation='horizontal'>
            <FieldContent>
              <FieldLabel htmlFor={`${props.id}-limit`}>
                {t('Limit preferred requests per customer')}
              </FieldLabel>
              <FieldDescription>
                {t(
                  'Counts persist across conversations. Client-provided identifiers are reused; without one, requests share the YuAPI account budget.'
                )}
              </FieldDescription>
            </FieldContent>
            <Switch
              id={`${props.id}-limit`}
              checked={field.value ?? false}
              onCheckedChange={field.onChange}
            />
          </Field>
        )}
      />
      {limitEnabled && (
        <Field data-invalid={!!form.formState.errors.max_requests}>
          <FieldLabel htmlFor={`${props.id}-max-requests`}>
            {t('Maximum preferred requests')}
          </FieldLabel>
          <Input
            id={`${props.id}-max-requests`}
            type='number'
            min={1}
            max={1000000}
            step={1}
            {...form.register('max_requests', { valueAsNumber: true })}
            aria-invalid={!!form.formState.errors.max_requests}
          />
          <FieldDescription>
            {t(
              'Turning off routing or this limit preserves usage. Re-enabling resumes the same counter.'
            )}
          </FieldDescription>
          <FieldError errors={[form.formState.errors.max_requests]} />
        </Field>
      )}
    </FieldGroup>
  )
}
