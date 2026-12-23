import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

import { cleanupHostAuditHistory, getHostAuditHistory } from '../api'

const queryKey = ['system-info', 'host-audit-logins'] as const
const pageSize = 50
const selectClass =
  'bg-background border-input focus-visible:ring-ring rounded-md border px-2 py-1.5 focus-visible:ring-2'

export function HostAuditLogins() {
  const { t, i18n } = useTranslation()
  const client = useQueryClient()
  const [day, setDay] = useState('')
  const [kind, setKind] = useState('')
  const [ip, setIP] = useState('')
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const [cleanup, setCleanup] = useState(false)
  const [before, setBefore] = useState('')
  const today = new Date(Date.now() + 8 * 60 * 60 * 1000)
    .toISOString()
    .slice(0, 10)
  const filters = { day, kind, ip, page }
  const query = useQuery({
    queryKey: [...queryKey, filters],
    queryFn: () => getHostAuditHistory(filters),
    refetchInterval: (query) => (query.state.data === null ? false : 60_000),
  })
  const purge = useMutation({
    mutationFn: cleanupHostAuditHistory,
    onSuccess: () => {
      setCleanup(false)
      setBefore('')
      setDay('')
      setPage(1)
      void client.invalidateQueries({ queryKey })
      toast.success(t('SSH audit cleanup requested.'))
    },
    onError: () => toast.error(t('Could not clean up SSH login records.')),
  })
  const history = query.data
  if (history === null) return null

  const lastPage = Math.max(1, Math.ceil((history?.total ?? 0) / pageSize))
  const days = [
    ...new Set([today, ...(history?.days ?? []), ...(day ? [day] : [])]),
  ]
  const dateFormat = new Intl.DateTimeFormat(i18n.resolvedLanguage, {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  })

  return (
    <section aria-labelledby='ssh-login-history' className='space-y-3'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div>
          <h3 id='ssh-login-history' className='text-sm font-medium'>
            {t('SSH login history')}
          </h3>
          <p className='text-muted-foreground text-xs'>
            {t(
              'SSH authentication records (UTC+8). Connections blocked before authentication do not appear here.'
            )}
          </p>
        </div>
        <Button
          variant='outline'
          size='sm'
          disabled={!history}
          onClick={() => setCleanup(true)}
        >
          {t('Delete old SSH records')}
        </Button>
      </div>
      <form
        className='flex flex-wrap items-end gap-2 text-sm'
        onSubmit={(event) => {
          event.preventDefault()
          setIP(search.trim())
          setPage(1)
          if (page === 1 && search.trim() === ip) void query.refetch()
        }}
      >
        <label className='grid gap-1'>
          {t('Date')}
          <select
            className={selectClass}
            value={day}
            onChange={(event) => {
              setDay(event.target.value)
              setPage(1)
            }}
          >
            <option value=''>{t('Latest')}</option>
            {days.map((value) => (
              <option key={value} value={value}>
                {value}
              </option>
            ))}
          </select>
        </label>
        <label className='grid gap-1'>
          {t('Event type')}
          <select
            className={selectClass}
            value={kind}
            onChange={(event) => {
              setKind(event.target.value)
              setPage(1)
            }}
          >
            <option value=''>{t('All events')}</option>
            <option value='ssh_success'>{t('SSH login succeeded')}</option>
            <option value='ssh_failure'>{t('SSH login failed')}</option>
          </select>
        </label>
        <label className='grid gap-1'>
          {t('Source IP')}
          <Input
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            maxLength={45}
            autoComplete='off'
          />
        </label>
        <Button type='submit' variant='outline' size='sm'>
          {t('Search')}
        </Button>
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {t('Refresh')}
        </Button>
      </form>
      {query.isPending && (
        <p className='text-muted-foreground text-sm' role='status'>
          {t('Loading')}
        </p>
      )}
      {query.isError && (
        <p className='text-muted-foreground text-sm' role='status'>
          {t(
            'Could not load SSH login history. Check the IP filter and try again.'
          )}
        </p>
      )}
      {history && (
        <p className='text-muted-foreground text-xs'>
          {history.day || today} ·{' '}
          {t('Matching records: {{count}}', { count: history.total })}
        </p>
      )}
      {history?.events.length === 0 && (
        <p className='text-muted-foreground text-sm'>
          {t('No matching host security events.')}
        </p>
      )}
      {history && history.events.length > 0 && (
        <Table>
          <TableHeader>
            <TableRow className='[&_[data-slot=table-head]]:text-foreground!'>
              <TableHead>{t('Time')}</TableHead>
              <TableHead>{t('Event type')}</TableHead>
              <TableHead>{t('Source IP')}</TableHead>
              <TableHead>{t('Username')}</TableHead>
              <TableHead>{t('Authentication method')}</TableHead>
              <TableHead>{t('Client port')}</TableHead>
              <TableHead>{t('SSH server port')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {history.events.map((event) => (
              <TableRow key={event.id}>
                <TableCell>
                  {dateFormat.format(event.timestamp * 1000)}
                </TableCell>
                <TableCell>
                  <Badge
                    variant={
                      event.kind === 'ssh_failure' ? 'destructive' : 'outline'
                    }
                  >
                    {event.kind === 'ssh_success'
                      ? t('SSH login succeeded')
                      : t('SSH login failed')}
                  </Badge>
                </TableCell>
                <TableCell className='font-mono'>{event.ip}</TableCell>
                <TableCell>{event.username || '—'}</TableCell>
                <TableCell>{event.authentication || '—'}</TableCell>
                <TableCell>{event.remote_port ?? '—'}</TableCell>
                <TableCell>{event.local_port ?? '—'}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {history && (page > 1 || lastPage > 1) && (
        <div className='flex items-center justify-end gap-2'>
          <Button
            variant='outline'
            size='sm'
            disabled={page === 1}
            onClick={() => setPage(page - 1)}
          >
            {t('Previous')}
          </Button>
          <span className='text-muted-foreground text-xs tabular-nums'>
            {page} / {lastPage}
          </span>
          <Button
            variant='outline'
            size='sm'
            disabled={page >= lastPage}
            onClick={() => setPage(page + 1)}
          >
            {t('Next')}
          </Button>
        </div>
      )}
      <ConfirmDialog
        open={cleanup}
        onOpenChange={setCleanup}
        title={t('Delete old SSH records')}
        desc={t(
          'Delete archived SSH login records before the selected date (UTC+8). Records on that date, system logs, and firewall blocks are kept.'
        )}
        disabled={!before || before > today}
        destructive
        isLoading={purge.isPending}
        confirmText={t('Delete')}
        handleConfirm={() => purge.mutate(before)}
      >
        <label className='grid gap-1 text-sm'>
          {t('Keep records starting on')}
          <Input
            type='date'
            max={today}
            value={before}
            onChange={(event) => setBefore(event.target.value)}
          />
        </label>
      </ConfirmDialog>
    </section>
  )
}
