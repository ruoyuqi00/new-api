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
import { RefreshCw, ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatTimestampToDate } from '@/lib/format'

import { getHostAuditSnapshot } from '../api'
import type { HostAuditKind } from '../types'
import { HostAuditLogins } from './host-audit-logins'

const eventLabels = {
  ssh_success: 'SSH login succeeded',
  ssh_failure: 'SSH login failed',
  ban: 'Fail2ban ban',
  unban: 'Fail2ban unban',
} as const satisfies Record<HostAuditKind, string>
const pageSize = 15
const permanentFirewallSource = 'firewall:permanent'

export function HostAuditPanel() {
  const { t } = useTranslation()
  const [filter, setFilter] = useState('all')
  const [page, setPage] = useState(0)
  const query = useQuery({
    queryKey: ['system-info', 'host-audit'],
    queryFn: getHostAuditSnapshot,
    refetchInterval: (query) => (query.state.data === null ? false : 60_000),
  })
  const snapshot = query.data
  if (snapshot === null) return null
  const events = snapshot?.events ?? []
  const historyEnabled = snapshot?.login_history_enabled
  const permanentBlocks = events.filter(
    (event) => event.kind === 'ban' && event.jail === permanentFirewallSource
  )
  const filtered = events
    .map((event, index) => ({ event, index }))
    .filter(
      ({ event }) =>
        event.jail !== permanentFirewallSource &&
        (!historyEnabled || event.kind === 'ban' || event.kind === 'unban') &&
        (filter === 'all' || event.kind === filter)
    )
  const lastPage = Math.max(0, Math.ceil(filtered.length / pageSize) - 1)
  const currentPage = Math.min(page, lastPage)
  const visible = filtered.slice(
    currentPage * pageSize,
    (currentPage + 1) * pageSize
  )
  const ready = snapshot?.state === 'ready'
  const stale =
    ready &&
    Boolean(
      snapshot.collected_at && Date.now() / 1000 - snapshot.collected_at > 300
    )

  return (
    <Card id='host-security-audit' className='scroll-mt-4'>
      <CardHeader className='flex flex-row items-start justify-between gap-3'>
        <div className='min-w-0 space-y-1.5'>
          <CardTitle className='flex items-center gap-2'>
            <ShieldCheck className='size-4' aria-hidden='true' />
            {t('Host security audit')}
          </CardTitle>
          <CardDescription>
            {t('Recent SSH login and Fail2ban events from the host.')}
          </CardDescription>
        </div>
        <Button
          variant='outline'
          size='sm'
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          <RefreshCw data-icon='inline-start' aria-hidden='true' />
          {t('Refresh')}
        </Button>
      </CardHeader>
      <CardContent className='space-y-4'>
        {query.isPending && (
          <p className='text-muted-foreground text-sm' role='status'>
            {t('Loading')}
          </p>
        )}
        {snapshot?.state === 'unconfigured' && (
          <p className='text-muted-foreground text-sm'>
            {t('Host audit collection is not connected.')}
          </p>
        )}
        {(query.isError || snapshot?.state === 'unavailable') && (
          <p className='text-muted-foreground text-sm' role='status'>
            {t('The host audit snapshot is unavailable.')}
          </p>
        )}
        {ready && (
          <>
            <div className='text-muted-foreground flex flex-wrap items-center gap-2 text-xs'>
              <Badge variant='outline'>
                SSH ·{' '}
                {snapshot.ssh === 'ok'
                  ? t('Read successfully')
                  : t('Source unavailable')}
              </Badge>
              <Badge variant='outline'>
                Fail2ban ·{' '}
                {snapshot.fail2ban === 'ok'
                  ? t('Read successfully')
                  : t('Source unavailable')}
              </Badge>
              {snapshot.collected_at && (
                <span>
                  {t('Collected at {{time}}', {
                    time: formatTimestampToDate(snapshot.collected_at),
                  })}
                </span>
              )}
              {stale && (
                <Badge variant='outline'>{t('Audit snapshot is stale')}</Badge>
              )}
            </div>
            {historyEnabled && <HostAuditLogins />}
            <label className='flex w-fit flex-wrap items-center gap-2 text-sm'>
              {t('Event type')}
              <select
                className='bg-background border-input focus-visible:ring-ring rounded-md border px-2 py-1.5 focus-visible:ring-2'
                value={filter}
                onChange={(event) => {
                  setFilter(event.target.value)
                  setPage(0)
                }}
              >
                <option value='all'>{t('All events')}</option>
                {Object.entries(eventLabels)
                  .filter(
                    ([kind]) =>
                      !historyEnabled || kind === 'ban' || kind === 'unban'
                  )
                  .map(([kind, label]) => (
                    <option key={kind} value={kind}>
                      {t(label)}
                    </option>
                  ))}
              </select>
            </label>
            {visible.length === 0 ? (
              <p className='text-muted-foreground text-sm'>
                {t('No matching host security events.')}
              </p>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow className='[&_[data-slot=table-head]]:text-foreground!'>
                    <TableHead>{t('Time')}</TableHead>
                    <TableHead>{t('Event type')}</TableHead>
                    <TableHead>{t('Source IP')}</TableHead>
                    <TableHead>{t('User or jail')}</TableHead>
                    <TableHead>{t('Client port')}</TableHead>
                    <TableHead>{t('SSH server port')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visible.map(({ event, index }) => (
                    <TableRow key={`${event.timestamp}-${event.ip}-${index}`}>
                      <TableCell>
                        {formatTimestampToDate(event.timestamp)}
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant={
                            event.kind === 'ban' || event.kind === 'ssh_failure'
                              ? 'destructive'
                              : 'outline'
                          }
                        >
                          {t(eventLabels[event.kind])}
                        </Badge>
                      </TableCell>
                      <TableCell className='font-mono'>{event.ip}</TableCell>
                      <TableCell>
                        {event.username || event.jail || '—'}
                      </TableCell>
                      <TableCell>{event.remote_port ?? '—'}</TableCell>
                      <TableCell>{event.local_port ?? '—'}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
            {lastPage > 0 && (
              <div className='flex flex-wrap items-center justify-end gap-2'>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={currentPage === 0}
                  onClick={() => setPage(currentPage - 1)}
                >
                  {t('Previous')}
                </Button>
                <span className='text-muted-foreground text-xs tabular-nums'>
                  {currentPage + 1} / {lastPage + 1}
                </span>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={currentPage === lastPage}
                  onClick={() => setPage(currentPage + 1)}
                >
                  {t('Next')}
                </Button>
              </div>
            )}
            {permanentBlocks.length > 0 && (
              <section aria-labelledby='permanent-firewall-blocks'>
                <h3
                  id='permanent-firewall-blocks'
                  className='mb-2 text-sm font-medium'
                >
                  {t('Permanent firewall blocks')} ({permanentBlocks.length})
                </h3>
                <ul className='flex flex-wrap gap-2'>
                  {permanentBlocks.map((event) => (
                    <li key={event.ip}>
                      <Badge variant='outline' className='font-mono'>
                        {event.ip}
                      </Badge>
                    </li>
                  ))}
                </ul>
              </section>
            )}
          </>
        )}
      </CardContent>
    </Card>
  )
}
