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
import {
  ArrowLeft01Icon,
  ArrowRight01Icon,
  Clock01Icon,
} from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { Maximize2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from '@/components/ui/empty'

import type { QualityMonitorResult } from '../types'
import { GalleryAnswer } from './gallery-answer'
import { ResultDetails, ResultStatus } from './result-details'
import { ResultReview } from './result-review'

type ResultsHistoryProps = {
  items: QualityMonitorResult[]
  total: number
  page: number
  pageSize: number
  isAdmin: boolean
  isFetching: boolean
  onPageChange: (page: number) => void
}

export function ResultsHistory(props: ResultsHistoryProps) {
  const { t } = useTranslation()
  const [opened, setOpened] = useState<QualityMonitorResult | null>(null)
  const pages = Math.max(1, Math.ceil(props.total / props.pageSize))
  const selected = opened
    ? (props.items.find((result) => result.id === opened.id) ?? opened)
    : undefined
  return (
    <div className='flex min-w-0 flex-col gap-4'>
      <div className='text-muted-foreground flex flex-wrap items-center justify-between gap-2 text-xs'>
        <span>{t('Answer history')}</span>
        <span>
          {t('Newest first')} · {t('{{count}} results', { count: props.total })}
        </span>
      </div>
      {props.items.length === 0 && (
        <Empty>
          <EmptyHeader>
            <EmptyTitle>{t('No probe results yet')}</EmptyTitle>
            <EmptyDescription>
              {t(
                'Try another group or model, or check again after a probe completes.'
              )}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}
      <div className='grid min-w-0 gap-4 md:grid-cols-2 xl:grid-cols-3'>
        {props.items.map((result, index) => (
          <article
            key={result.id}
            className='bg-card flex min-w-0 flex-col rounded-2xl border p-3 shadow-xs'
          >
            <div className='mb-3 flex flex-wrap items-center gap-2 px-1'>
              <span className='text-muted-foreground font-mono text-[10px] tabular-nums'>
                {String((props.page - 1) * props.pageSize + index + 1).padStart(
                  2,
                  '0'
                )}
              </span>
              <span
                className={
                  index === 0 && props.page === 1
                    ? 'text-primary text-xs font-medium'
                    : 'text-muted-foreground text-xs'
                }
              >
                {index === 0 && props.page === 1
                  ? t('Latest probe')
                  : t('Probe record')}
              </span>
              <span className='ml-auto'>
                <ResultStatus status={result.review_status || result.status} />
              </span>
            </div>
            <div className='relative'>
              <GalleryAnswer
                result={result}
                suspended={selected !== undefined}
              />
              <button
                type='button'
                className='focus-visible:ring-ring absolute inset-0 rounded-xl outline-none focus-visible:ring-2 focus-visible:ring-offset-2'
                aria-label={`${t('Enlarge result')} · ${result.model} · ${new Date(result.created_at * 1000).toLocaleString()}`}
                onClick={() => setOpened(result)}
              />
            </div>
            <div className='mt-3 flex min-w-0 items-center gap-2 px-1'>
              <div className='min-w-0 flex-1'>
                <p
                  className='truncate font-mono text-xs font-medium'
                  title={result.model}
                >
                  {result.model}
                </p>
                <div className='text-muted-foreground mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px]'>
                  <HugeiconsIcon
                    icon={Clock01Icon}
                    className='size-3 shrink-0'
                    aria-hidden='true'
                  />
                  <time
                    dateTime={new Date(result.created_at * 1000).toISOString()}
                  >
                    {new Date(result.created_at * 1000).toLocaleString()}
                  </time>
                </div>
              </div>
              <Button
                type='button'
                variant='outline'
                size='icon-sm'
                aria-label={t('Enlarge result')}
                onClick={() => setOpened(result)}
              >
                <Maximize2 className='size-4' aria-hidden='true' />
              </Button>
            </div>
            <p
              className='text-muted-foreground mt-2 line-clamp-1 px-1 text-xs [overflow-wrap:anywhere]'
              title={result.prompt}
            >
              {result.prompt}
            </p>
            {props.isAdmin &&
              result.answer.trim() &&
              result.status !== 'error' &&
              result.status !== 'skipped' && (
                <div className='mt-3 border-t pt-2'>
                  <Button
                    type='button'
                    variant='ghost'
                    size='sm'
                    onClick={() => setOpened(result)}
                  >
                    {t('Review answer')}
                  </Button>
                </div>
              )}
          </article>
        ))}
      </div>
      <div className='flex flex-wrap items-center justify-between gap-3 pt-2'>
        <p className='text-muted-foreground text-xs'>
          {t('Page {{page}} of {{pages}} · {{count}} results', {
            page: props.page,
            pages,
            count: props.total,
          })}
        </p>
        <div className='flex gap-2'>
          <Button
            type='button'
            variant='outline'
            size='sm'
            disabled={props.page <= 1 || props.isFetching}
            onClick={() => props.onPageChange(props.page - 1)}
          >
            <HugeiconsIcon
              icon={ArrowLeft01Icon}
              data-icon='inline-start'
              aria-hidden='true'
            />
            {t('Previous page')}
          </Button>
          <Button
            type='button'
            variant='outline'
            size='sm'
            disabled={props.page >= pages || props.isFetching}
            onClick={() => props.onPageChange(props.page + 1)}
          >
            {t('Next page')}
            <HugeiconsIcon
              icon={ArrowRight01Icon}
              data-icon='inline-end'
              aria-hidden='true'
            />
          </Button>
        </div>
      </div>
      <p className='text-muted-foreground text-xs leading-relaxed'>
        {t(
          'Results reflect each question, not overall model identity or capability. Each plan keeps the latest 20 results per group, model, and question; older results are deleted automatically.'
        )}
      </p>
      <Dialog
        open={selected !== undefined}
        onOpenChange={(open) => {
          if (!open) setOpened(null)
        }}
      >
        <DialogContent className='max-h-[92svh] overflow-y-auto sm:max-w-6xl'>
          {selected && (
            <>
              <DialogHeader className='pr-8'>
                <DialogTitle>{selected.group}</DialogTitle>
                <DialogDescription className='break-all'>
                  {selected.model} ·{' '}
                  {new Date(selected.created_at * 1000).toLocaleString()}
                </DialogDescription>
              </DialogHeader>
              <ResultDetails
                key={selected.id}
                result={selected}
                isAdmin={props.isAdmin}
              />
              {props.isAdmin && (
                <ResultReview
                  key={`${selected.id}:${selected.review_status}:${selected.reviewed_at}:${selected.review_note}`}
                  result={selected}
                />
              )}
            </>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}
