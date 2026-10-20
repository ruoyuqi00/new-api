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
import { Copy01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  getArtworkPresentation,
  hasArtworkMarkup,
} from '../lib/artwork-answers'
import type { QualityMonitorResult } from '../types'
import { AnswerPreview } from './answer-preview'

const statusLabels = {
  passed: 'Passed',
  failed: 'Answer did not match',
  ungraded: 'Needs review',
  error: 'Call failed',
  skipped: 'Skipped',
} as const

const statusStyles = {
  passed: 'border-success/30 bg-success/10 text-success',
  failed: 'border-warning/30 bg-warning/10 text-warning',
  ungraded: 'border-info/30 bg-info/10 text-info',
  error: 'border-destructive/30 bg-destructive/10 text-destructive',
  skipped: 'border-muted-foreground/25 text-muted-foreground',
}

export function ResultStatus(props: {
  status: QualityMonitorResult['status']
}) {
  const { t } = useTranslation()
  return (
    <Badge
      variant='outline'
      className={cn('shrink-0', statusStyles[props.status])}
    >
      {t(statusLabels[props.status])}
    </Badge>
  )
}

export function ResultDetails(props: {
  result: QualityMonitorResult
  isAdmin: boolean
}) {
  const { t } = useTranslation()
  const result = props.result
  const presentation = useMemo(
    () => getArtworkPresentation(result.prompt, result.answer),
    [result.prompt, result.answer]
  )
  const artworks = presentation.artworks
  const [sourceOpen, setSourceOpen] = useState(false)
  const artworkAnswer = presentation.isArtwork
  const copyAnswer = artworkAnswer ? artworks[0]?.source : result.answer
  let missingArtworkLabel = t('No complete HTML or SVG was returned')
  if (!result.answer) {
    missingArtworkLabel =
      result.status === 'error' ? t('Call failed') : t('No answer returned')
  } else if (hasArtworkMarkup(result.answer)) {
    missingArtworkLabel = t('Animation preview unavailable')
  }
  const outputTokens =
    result.usage_source === 'estimated' ? null : result.output_tokens
  let routingLabel = t('No prompt rule applied; using normal routing')
  if (result.prompt_routing_applied) {
    routingLabel = t('Prompt rule applied')
  } else if (result.prompt_routing_matched) {
    routingLabel = t('Rule matched; target unavailable, using normal routing')
  }
  return (
    <div className='bg-muted/25 grid min-w-0 gap-4 rounded-xl border p-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <span className='text-muted-foreground text-xs'>
          {t('Reasoning effort')}: {result.reasoning_effort}
        </span>
        {((props.isAdmin && artworks.length > 0) || !artworkAnswer) && (
          <Button
            type='button'
            variant='outline'
            size='sm'
            disabled={!copyAnswer}
            onClick={async () => {
              const copied = await copyToClipboard(copyAnswer || '')
              if (copied) toast.success(t('Copied'))
              else toast.error(t('Failed to copy'))
            }}
          >
            <HugeiconsIcon
              icon={Copy01Icon}
              data-icon='inline-start'
              aria-hidden='true'
            />
            {t('Copy answer')}
          </Button>
        )}
      </div>
      {result.review_status && (
        <div className='flex flex-wrap items-center gap-2 text-xs'>
          <Badge variant='secondary'>{t('Manually reviewed')}</Badge>
          <ResultStatus status={result.review_status} />
          <span className='text-muted-foreground'>
            {t('Automatic verdict')}:
          </span>
          <ResultStatus status={result.status} />
          {result.reviewed_at ? (
            <time
              className='text-muted-foreground'
              dateTime={new Date(result.reviewed_at * 1000).toISOString()}
            >
              {new Date(result.reviewed_at * 1000).toLocaleString()}
            </time>
          ) : null}
        </div>
      )}
      {artworks.length > 0 && <AnswerPreview artworks={artworks} />}
      {artworkAnswer && artworks.length === 0 && (
        <p className='text-muted-foreground rounded-xl border p-6 text-center text-sm'>
          {missingArtworkLabel}
        </p>
      )}
      <dl className='grid min-w-0 gap-4'>
        <div>
          <dt className='text-muted-foreground mb-1.5 text-xs font-medium'>
            {t('Question')}
          </dt>
          <dd className='[overflow-wrap:anywhere] break-words whitespace-pre-wrap'>
            {result.prompt}
          </dd>
        </div>
        {(!artworkAnswer || result.expected_answer) && (
          <div>
            <dt className='text-muted-foreground mb-1.5 text-xs font-medium'>
              {t('Reference answer')}
            </dt>
            <dd className='[overflow-wrap:anywhere] break-words whitespace-pre-wrap'>
              {result.expected_answer || t('Not provided')}
            </dd>
          </div>
        )}
        {!artworkAnswer && (
          <div>
            <dt className='text-muted-foreground mb-1.5 text-xs font-medium'>
              {t('Actual answer')}
            </dt>
            <dd className='bg-background/50 max-h-96 overflow-y-auto rounded-lg border p-3 font-mono text-xs leading-relaxed [overflow-wrap:anywhere] break-words whitespace-pre-wrap'>
              {result.answer || t('No answer returned')}
            </dd>
          </div>
        )}
      </dl>
      {props.isAdmin && artworks.length > 0 && (
        <Collapsible open={sourceOpen} onOpenChange={setSourceOpen}>
          <CollapsibleTrigger
            render={<Button type='button' variant='outline' size='sm' />}
          >
            {sourceOpen ? t('Hide source') : t('View source')}
          </CollapsibleTrigger>
          <CollapsibleContent>
            {sourceOpen && (
              <pre className='bg-background/50 mt-3 max-h-96 overflow-y-auto rounded-lg border p-3 font-mono text-xs leading-relaxed [overflow-wrap:anywhere] whitespace-pre-wrap'>
                {artworks[0].source}
              </pre>
            )}
          </CollapsibleContent>
        </Collapsible>
      )}
      {result.status === 'failed' && !result.review_status && (
        <p className='text-warning text-xs'>
          {t(
            'The reply did not meet this question’s matching rule. This does not indicate an API failure.'
          )}
        </p>
      )}
      {result.answer_truncated && (
        <p className='text-warning text-xs'>
          {t('Answer truncated at the storage limit')}
        </p>
      )}
      {props.isAdmin && (
        <dl className='text-muted-foreground grid gap-2 text-xs sm:grid-cols-3'>
          <div>
            <dt>{t('Channel ID')}</dt>
            <dd className='text-foreground'>{result.channel_id ?? '—'}</dd>
          </div>
          <div>
            <dt>{t('Reported model')}</dt>
            <dd className='text-foreground break-all'>
              {result.actual_response_model || '—'}
            </dd>
          </div>
          <div>
            <dt>{t('Output tokens')}</dt>
            <dd className='text-foreground'>{formatNumber(outputTokens)}</dd>
          </div>
          {outputTokens == null && (
            <p className='sm:col-span-3'>
              {t('Token usage unavailable for this result')}
            </p>
          )}
          {result.prompt_routing_reason && (
            <div className='sm:col-span-3'>
              <dt>{t('Prompt routing')}</dt>
              <dd className='text-foreground mt-1 [overflow-wrap:anywhere]'>
                {routingLabel}
                {result.prompt_routing_rule_name && (
                  <> · {result.prompt_routing_rule_name}</>
                )}
                {result.prompt_routing_target_channel_id ? (
                  <>
                    {' '}
                    · {t('Channel ID')}:{' '}
                    {result.prompt_routing_target_channel_id}
                  </>
                ) : null}
              </dd>
              {result.prompt_routing_limit_bypassed && (
                <dd className='mt-1'>
                  {t('Monitoring does not use customer rule counts')}
                </dd>
              )}
            </div>
          )}
          {result.error && (
            <div className='sm:col-span-3'>
              <dt>{t('Internal error')}</dt>
              <dd className='text-foreground mt-1 [overflow-wrap:anywhere] break-words whitespace-pre-wrap'>
                {result.error}
              </dd>
            </div>
          )}
          {result.review_note && (
            <div className='sm:col-span-3'>
              <dt>{t('Review note (admin only)')}</dt>
              <dd className='text-foreground mt-1 [overflow-wrap:anywhere] whitespace-pre-wrap'>
                {result.review_note}
              </dd>
            </div>
          )}
        </dl>
      )}
    </div>
  )
}
