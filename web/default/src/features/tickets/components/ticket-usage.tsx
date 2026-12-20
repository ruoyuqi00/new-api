import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatQuota } from '@/lib/format'

import { listTicketUsageReferences } from '../api'
import type { TicketUsageReference } from '../types'

function UsageRecord(props: { record: TicketUsageReference }) {
  const { t } = useTranslation()
  const record = props.record
  return (
    <div className='min-w-0 flex-1 space-y-1 text-sm'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <span className='font-medium break-all'>
          {record.model_name || '—'}
        </span>
        <span className='font-medium tabular-nums'>
          {formatQuota(record.quota)}
        </span>
      </div>
      <div className='text-muted-foreground text-xs'>
        {new Date(record.created_at * 1000).toLocaleString()} ·{' '}
        {t('Input Tokens')} {record.prompt_tokens.toLocaleString()} ·{' '}
        {t('Output Tokens')} {record.completion_tokens.toLocaleString()}
      </div>
      <div className='text-muted-foreground text-xs break-all'>
        {record.request_id}
      </div>
    </div>
  )
}

export function TicketUsagePicker(props: {
  selected: TicketUsageReference[]
  onChange: (records: TicketUsageReference[]) => void
}) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState(false)
  const [search, setSearch] = useState('')
  const [requestId, setRequestId] = useState('')
  const query = useQuery({
    queryKey: ['ticket-usage-records', requestId],
    queryFn: () => listTicketUsageReferences(requestId),
    enabled: expanded,
  })
  return (
    <div className='grid gap-2'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <span className='text-sm font-medium'>
          {t('Related usage records')} ({props.selected.length}/5)
        </span>
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={() => setExpanded(!expanded)}
        >
          {expanded ? t('Collapse') : t('Select usage records')}
        </Button>
      </div>
      {props.selected.map((record) => (
        <div
          key={record.request_id}
          className='bg-muted/40 flex items-center gap-2 rounded-md p-2'
        >
          <UsageRecord record={record} />
          <Button
            type='button'
            size='sm'
            variant='ghost'
            onClick={() =>
              props.onChange(
                props.selected.filter(
                  (item) => item.request_id !== record.request_id
                )
              )
            }
          >
            {t('Remove')}
          </Button>
        </div>
      ))}
      {expanded && (
        <div className='grid gap-2 rounded-md border p-3'>
          <p className='text-muted-foreground text-xs'>
            {t('Select recent usage or search by request ID')}
          </p>
          <div className='flex gap-2'>
            <Input
              value={search}
              maxLength={64}
              placeholder={t('Request ID')}
              onChange={(event) => setSearch(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') {
                  event.preventDefault()
                  setRequestId(search.trim())
                }
              }}
            />
            <Button
              type='button'
              variant='outline'
              onClick={() => setRequestId(search.trim())}
            >
              {t('Search')}
            </Button>
          </div>
          <div className='max-h-56 space-y-2 overflow-y-auto'>
            {query.isLoading && (
              <p className='text-muted-foreground text-sm'>{t('Loading...')}</p>
            )}
            {query.isError && (
              <div className='flex items-center gap-2 text-sm'>
                <span className='text-destructive'>{t('Failed to load')}</span>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  onClick={() => void query.refetch()}
                >
                  {t('Retry')}
                </Button>
              </div>
            )}
            {query.isSuccess && query.data.length === 0 && (
              <p className='text-muted-foreground text-sm'>
                {t('No usage records found')}
              </p>
            )}
            {query.data?.map((record) => {
              const selected = props.selected.some(
                (item) => item.request_id === record.request_id
              )
              return (
                <div
                  key={record.request_id}
                  className='flex items-center gap-2 rounded-md border p-2'
                >
                  <UsageRecord record={record} />
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={selected || props.selected.length >= 5}
                    onClick={() => props.onChange([...props.selected, record])}
                  >
                    {selected ? t('Selected') : t('Select')}
                  </Button>
                </div>
              )
            })}
          </div>
        </div>
      )}
    </div>
  )
}

export function TicketRelatedUsage(props: { records: TicketUsageReference[] }) {
  const { t } = useTranslation()
  if (props.records.length === 0) return null
  return (
    <div className='border-border bg-card grid gap-3 rounded-lg border p-4'>
      <h2 className='font-semibold'>{t('Related usage records')}</h2>
      <p className='text-muted-foreground text-xs'>
        {t('Usage as recorded when the ticket was created')}
      </p>
      {props.records.map((record) => (
        <div
          key={record.request_id}
          className='flex flex-wrap items-center gap-3 rounded-md border p-3'
        >
          <UsageRecord record={record} />
          <Link
            to='/usage-logs/$section'
            params={{ section: 'common' }}
            search={{
              requestId: record.request_id,
              type: ['2'],
              startTime: (record.created_at - 86400) * 1000,
              endTime: (record.created_at + 86400) * 1000,
            }}
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('Usage Logs')}
          </Link>
        </div>
      ))}
    </div>
  )
}
