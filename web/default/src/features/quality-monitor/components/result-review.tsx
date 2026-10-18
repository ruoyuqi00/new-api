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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'

import { reviewQualityMonitorResult } from '../api'
import type { QualityMonitorResult } from '../types'

export function ResultReview(props: { result: QualityMonitorResult }) {
  const { t } = useTranslation()
  const id = useId()
  const queryClient = useQueryClient()
  const [status, setStatus] = useState<'' | 'passed' | 'failed'>(
    props.result.review_status || ''
  )
  const [note, setNote] = useState(props.result.review_note || '')
  const review = useMutation({
    mutationFn: reviewQualityMonitorResult,
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: ['quality-monitor', 'results'],
      })
      toast.success(t('Review saved'))
    },
  })
  const canReview =
    Boolean(props.result.answer.trim()) &&
    props.result.status !== 'error' &&
    props.result.status !== 'skipped'
  if (!canReview && !props.result.review_status) return null
  return (
    <form
      className='border-primary/20 bg-primary/5 mt-3 grid gap-4 rounded-xl border p-4'
      onSubmit={(event) => {
        event.preventDefault()
        review.mutate({ id: props.result.id, status, note })
      }}
    >
      <div>
        <h3 className='text-sm font-semibold'>{t('Manual review')}</h3>
        <p className='text-muted-foreground mt-1 text-xs'>
          {t(
            'Review the answer or animation. The automatic verdict and original answer are preserved.'
          )}
        </p>
      </div>
      <div className='grid gap-3 sm:grid-cols-[12rem_1fr]'>
        <Field>
          <FieldLabel htmlFor={`${id}-verdict`}>
            {t('Review verdict')}
          </FieldLabel>
          <NativeSelect
            id={`${id}-verdict`}
            value={status}
            disabled={review.isPending}
            onChange={(event) => {
              const value = event.target.value
              if (value === '' || value === 'passed' || value === 'failed') {
                setStatus(value)
              }
            }}
          >
            <NativeSelectOption value=''>
              {t('Use automatic verdict')}
            </NativeSelectOption>
            <NativeSelectOption value='passed' disabled={!canReview}>
              {t('Passed')}
            </NativeSelectOption>
            <NativeSelectOption value='failed' disabled={!canReview}>
              {t('Answer did not match')}
            </NativeSelectOption>
          </NativeSelect>
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-note`}>
            {t('Review note (admin only)')}
          </FieldLabel>
          <Textarea
            id={`${id}-note`}
            value={note}
            maxLength={2000}
            disabled={review.isPending || !status}
            onChange={(event) => setNote(event.target.value)}
            className='min-h-20'
          />
        </Field>
      </div>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <p className='text-muted-foreground text-xs'>
          {props.result.reviewed_by
            ? t('Last reviewed by admin #{{id}}', {
                id: props.result.reviewed_by,
              })
            : t('Not reviewed yet')}
        </p>
        <Button
          type='submit'
          size='sm'
          disabled={review.isPending || (!canReview && Boolean(status))}
        >
          {review.isPending ? t('Saving...') : t('Save review')}
        </Button>
      </div>
    </form>
  )
}
