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
import { useMutation } from '@tanstack/react-query'
import { useId, useMemo } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import type { Option } from '@/components/multi-select'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Combobox } from '@/components/ui/combobox'
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Textarea } from '@/components/ui/textarea'

import { testPromptRouting } from './api'
import {
  createPromptRoutingSchemas,
  type PromptRoutingRule,
  type PromptRoutingTestValues,
} from './lib/schema'

type Props = {
  rules: PromptRoutingRule[]
  groups: Option[]
  models: Option[]
  disabled: boolean
}

export function PromptRoutingDraftTester(props: Props) {
  const { t } = useTranslation()
  const id = useId()
  const schemas = useMemo(() => createPromptRoutingSchemas(t), [t])
  const form = useForm<PromptRoutingTestValues>({
    resolver: zodResolver(schemas.tester),
    defaultValues: { text: '', group: '', model: '' },
  })
  const mutation = useMutation({ mutationFn: testPromptRouting })
  const currentValues = form.watch()
  const currentInput = JSON.stringify({ rules: props.rules, ...currentValues })
  const submittedInput = mutation.variables
    ? JSON.stringify({
        rules: JSON.parse(mutation.variables.rules),
        text: mutation.variables.text,
        group: mutation.variables.group,
        model: mutation.variables.model,
      })
    : null
  const resultIsCurrent = currentInput === submittedInput
  const onSubmit = (values: PromptRoutingTestValues) => {
    const parsed = schemas.rules.safeParse(props.rules)
    if (!parsed.success) {
      form.setError('root', { message: parsed.error.issues[0]?.message })
      return
    }
    form.clearErrors('root')
    mutation.mutate({ rules: JSON.stringify(parsed.data), ...values })
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Test draft rules')}</CardTitle>
        <CardDescription>
          {t(
            'Tests text matching only, ignoring the master switch, usage counts and channel health. No upstream request, charge or request-cap usage.'
          )}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form id={id} onSubmit={form.handleSubmit(onSubmit)}>
          <fieldset disabled={props.disabled || mutation.isPending}>
            <FieldGroup>
              <div className='grid gap-4 sm:grid-cols-2'>
                <Controller
                  control={form.control}
                  name='group'
                  render={({ field, fieldState }) => (
                    <Field data-invalid={fieldState.invalid}>
                      <FieldLabel htmlFor={`${id}-group`}>
                        {t('Group')}
                      </FieldLabel>
                      <Combobox
                        id={`${id}-group`}
                        options={props.groups}
                        value={field.value}
                        onValueChange={(value) => field.onChange(value ?? '')}
                        placeholder={t('Select a group')}
                      />
                      <FieldError errors={[fieldState.error]} />
                    </Field>
                  )}
                />
                <Controller
                  control={form.control}
                  name='model'
                  render={({ field, fieldState }) => (
                    <Field data-invalid={fieldState.invalid}>
                      <FieldLabel htmlFor={`${id}-model`}>
                        {t('Model')}
                      </FieldLabel>
                      <Combobox
                        id={`${id}-model`}
                        options={props.models}
                        value={field.value}
                        onValueChange={(value) => field.onChange(value ?? '')}
                        placeholder={t('Select a model')}
                      />
                      <FieldError errors={[fieldState.error]} />
                    </Field>
                  )}
                />
              </div>
              <Field data-invalid={!!form.formState.errors.text}>
                <FieldLabel htmlFor={`${id}-text`}>
                  {t('Latest user text')}
                </FieldLabel>
                <Textarea
                  id={`${id}-text`}
                  className='min-h-28'
                  {...form.register('text')}
                  aria-invalid={!!form.formState.errors.text}
                />
                <FieldError errors={[form.formState.errors.text]} />
              </Field>
              <FieldError errors={[form.formState.errors.root]} />
            </FieldGroup>
          </fieldset>
        </form>
      </CardContent>
      <CardFooter className='flex-col items-stretch gap-3 sm:items-start'>
        <Button
          type='submit'
          form={id}
          disabled={props.disabled || mutation.isPending}
          className='sm:w-auto'
        >
          {mutation.isPending ? t('Testing...') : t('Test draft rules')}
        </Button>
        <div aria-live='polite' className='w-full'>
          {mutation.isError && resultIsCurrent && (
            <Alert variant='destructive'>
              <AlertDescription>
                {t('Draft test failed')}
                {mutation.error.message ? `: ${mutation.error.message}` : ''}
              </AlertDescription>
            </Alert>
          )}
          {mutation.isSuccess && resultIsCurrent && (
            <Alert>
              <AlertDescription>
                {mutation.data.matched
                  ? t('Matched rule: {{name}}', {
                      name: mutation.data.rule_name,
                    })
                  : t('No rule matched. Normal routing applies.')}
                {mutation.data.matched && (
                  <p className='mt-1 break-words'>
                    {t('Target channel IDs')}:{' '}
                    {mutation.data.channel_ids?.join(' → ')}
                  </p>
                )}
              </AlertDescription>
            </Alert>
          )}
          {(mutation.isSuccess || mutation.isError) && !resultIsCurrent && (
            <p className='text-muted-foreground text-sm'>
              {t('Draft or test input changed. Run the test again.')}
            </p>
          )}
        </div>
      </CardFooter>
    </Card>
  )
}
