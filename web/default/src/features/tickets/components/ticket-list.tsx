import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { RefreshCw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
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
import { useDebounce } from '@/hooks/use-debounce'

import { listTickets, type TicketListStatusFilter } from '../api'
import {
  ticketCategories,
  ticketCategoryTranslationKey,
  ticketPriorityTranslationKey,
  ticketStatusTranslationKey,
} from '../lib'
import type { TicketCategory, TicketPriority, TicketSummary } from '../types'
import {
  usePendingTicketCount,
  useUnreadTicketCount,
} from '../use-pending-ticket-count'
import { TicketCreateDialog } from './ticket-create-dialog'

function formatTicketTime(timestamp: number) {
  return new Intl.DateTimeFormat(undefined, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).format(new Date(timestamp * 1000))
}

export function TicketList({ isAdmin = false }: { isAdmin?: boolean }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [status, setStatus] = useState<TicketListStatusFilter | ''>('')
  const [category, setCategory] = useState<TicketCategory | ''>('')
  const [priority, setPriority] = useState<TicketPriority | ''>('')
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const search = useDebounce(keyword.trim(), 300)
  const pendingCount = usePendingTicketCount({ enabled: isAdmin })
  const unreadCount = useUnreadTicketCount()
  const query = useQuery({
    queryKey: [
      'tickets',
      isAdmin,
      status,
      category,
      priority,
      search,
      page,
      pageSize,
    ],
    queryFn: async () => {
      const result = await listTickets(isAdmin, {
        page,
        page_size: pageSize,
        status: status || undefined,
        category: category || undefined,
        priority: priority || undefined,
        keyword: search || undefined,
      })
      if (!result.success || !result.data) {
        throw new Error(result.message || t('Failed to load'))
      }
      return result.data
    },
    refetchInterval: 30_000,
  })
  const items = query.data?.items ?? []
  const total = query.data?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / pageSize))
  useEffect(() => {
    if (query.data && page > pageCount) setPage(pageCount)
  }, [page, pageCount, query.data])

  const selectInbox = () => {
    setStatus(isAdmin ? 'awaiting_admin' : 'unread')
    setCategory('')
    setPriority('')
    setKeyword('')
    setPage(1)
  }

  const openTicket = (ticket: TicketSummary) => {
    if (isAdmin) {
      void navigate({
        to: '/admin-tickets/$ticketId',
        params: { ticketId: String(ticket.id) },
      })
      return
    }
    void navigate({
      to: '/tickets/$ticketId',
      params: { ticketId: String(ticket.id) },
    })
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {isAdmin ? t('Support Tickets') : t('My Tickets')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        {(isAdmin || (unreadCount.data ?? 0) > 0) && (
          <Button
            variant={
              status === (isAdmin ? 'awaiting_admin' : 'unread')
                ? 'default'
                : 'outline'
            }
            aria-pressed={status === (isAdmin ? 'awaiting_admin' : 'unread')}
            onClick={selectInbox}
          >
            {isAdmin ? t('Pending tickets') : t('Unread replies')}
            {(isAdmin ? pendingCount.data : unreadCount.data) !== undefined && (
              <Badge variant='destructive'>
                {isAdmin ? pendingCount.data : unreadCount.data}
              </Badge>
            )}
          </Button>
        )}
        {!isAdmin && <TicketCreateDialog />}
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='flex min-h-0 flex-col gap-4'>
          <div className='border-border bg-card flex flex-wrap items-center gap-2 rounded-lg border p-3'>
            <Input
              className='w-full sm:w-64'
              value={keyword}
              onChange={(event) => {
                setKeyword(event.target.value)
                setPage(1)
              }}
              placeholder={
                isAdmin
                  ? t('Search subject, ticket ID, user ID or username')
                  : t('Search tickets')
              }
            />
            <select
              className='border-input bg-background h-8 rounded-lg border px-2.5 text-sm'
              value={status}
              onChange={(event) => {
                setStatus(event.target.value as TicketListStatusFilter | '')
                setPage(1)
              }}
              aria-label={t('Status')}
            >
              <option value=''>{t('All Statuses')}</option>
              {isAdmin && (
                <option value='awaiting_admin'>{t('Pending tickets')}</option>
              )}
              {!isAdmin && (
                <option value='unread'>{t('Unread replies')}</option>
              )}
              <option value='open'>{t('Open')}</option>
              <option value='pending_user'>{t('Waiting for User')}</option>
              <option value='pending_admin'>{t('Waiting for Support')}</option>
              <option value='closed'>{t('Closed')}</option>
            </select>
            <select
              className='border-input bg-background h-8 rounded-lg border px-2.5 text-sm'
              value={category}
              onChange={(event) => {
                setCategory(event.target.value as TicketCategory | '')
                setPage(1)
              }}
              aria-label={t('Category')}
            >
              <option value=''>{t('All Categories')}</option>
              {ticketCategories.map((item) => (
                <option key={item.value} value={item.value}>
                  {t(item.label)}
                </option>
              ))}
            </select>
            <select
              className='border-input bg-background h-8 rounded-lg border px-2.5 text-sm'
              value={priority}
              onChange={(event) => {
                setPriority(event.target.value as TicketPriority | '')
                setPage(1)
              }}
              aria-label={t('Priority')}
            >
              <option value=''>{t('All Priorities')}</option>
              <option value='normal'>{t('Normal Priority')}</option>
              <option value='high'>{t('High Priority')}</option>
              <option value='urgent'>{t('Urgent')}</option>
            </select>
            <Button
              variant='outline'
              size='icon'
              onClick={() => {
                void query.refetch()
                if (isAdmin) void pendingCount.refetch()
                else void unreadCount.refetch()
              }}
              aria-label={t('Refresh')}
            >
              <RefreshCw />
            </Button>
          </div>

          <div className='border-border bg-card overflow-hidden rounded-lg border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('ID')}</TableHead>
                  {isAdmin && <TableHead>{t('User')}</TableHead>}
                  <TableHead>{t('Subject')}</TableHead>
                  <TableHead>{t('Category')}</TableHead>
                  <TableHead>{t('Status')}</TableHead>
                  <TableHead>{t('Priority')}</TableHead>
                  <TableHead>{t('Updated')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {items.map((ticket) => (
                  <TableRow
                    key={ticket.id}
                    className='cursor-pointer'
                    onClick={() => openTicket(ticket)}
                  >
                    <TableCell>{ticket.id}</TableCell>
                    {isAdmin && (
                      <TableCell>
                        <div className='font-medium'>
                          {ticket.username || `#${ticket.user_id}`}
                        </div>
                        {ticket.username && (
                          <div className='text-muted-foreground text-xs'>
                            #{ticket.user_id}
                          </div>
                        )}
                      </TableCell>
                    )}
                    <TableCell className='max-w-[28rem] truncate font-medium'>
                      {ticket.subject}
                      {!isAdmin && (ticket.unread_for_user ?? 0) > 0 && (
                        <Badge variant='destructive' className='ms-2'>
                          {t('Unread replies')} {ticket.unread_for_user}
                        </Badge>
                      )}
                    </TableCell>
                    <TableCell>
                      {t(ticketCategoryTranslationKey(ticket.category))}
                    </TableCell>
                    <TableCell>
                      <Badge
                        variant={
                          ticket.status === 'closed' ? 'outline' : 'secondary'
                        }
                      >
                        {t(ticketStatusTranslationKey(ticket.status))}
                      </Badge>
                    </TableCell>
                    <TableCell>
                      {t(ticketPriorityTranslationKey(ticket.priority))}
                    </TableCell>
                    <TableCell>{formatTicketTime(ticket.updated_at)}</TableCell>
                  </TableRow>
                ))}
                {query.isLoading && (
                  <TableRow>
                    <TableCell
                      colSpan={isAdmin ? 7 : 6}
                      className='text-muted-foreground h-32 text-center'
                    >
                      {t('Loading...')}
                    </TableCell>
                  </TableRow>
                )}
                {query.isError && (
                  <TableRow>
                    <TableCell
                      colSpan={isAdmin ? 7 : 6}
                      className='h-32 text-center'
                    >
                      <div className='text-destructive mb-2'>
                        {t('Failed to load')}
                      </div>
                      <Button
                        variant='outline'
                        size='sm'
                        onClick={() => void query.refetch()}
                      >
                        {t('Retry')}
                      </Button>
                    </TableCell>
                  </TableRow>
                )}
                {!query.isLoading && !query.isError && items.length === 0 && (
                  <TableRow>
                    <TableCell
                      colSpan={isAdmin ? 7 : 6}
                      className='text-muted-foreground h-32 text-center'
                    >
                      {t('No tickets found')}
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
          </div>
          <div className='flex flex-wrap items-center justify-between gap-3 text-sm'>
            <label className='text-muted-foreground flex items-center gap-2'>
              {t('Rows per page')}
              <select
                className='border-input bg-background rounded-md border px-2 py-1'
                value={pageSize}
                onChange={(event) => {
                  setPageSize(Number(event.target.value))
                  setPage(1)
                }}
              >
                {[10, 20, 50, 100].map((size) => (
                  <option key={size} value={size}>
                    {size}
                  </option>
                ))}
              </select>
            </label>
            <div className='flex items-center gap-2'>
              <span className='text-muted-foreground'>
                {t('Total')} {total} · {t('Page')} {page}/{pageCount}
              </span>
              <Button
                variant='outline'
                size='sm'
                disabled={page <= 1 || query.isFetching}
                onClick={() => setPage(page - 1)}
              >
                {t('Previous')}
              </Button>
              <Button
                variant='outline'
                size='sm'
                disabled={page >= pageCount || query.isFetching}
                onClick={() => setPage(page + 1)}
              >
                {t('Next')}
              </Button>
            </div>
          </div>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
