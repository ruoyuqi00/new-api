import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { isAxiosError } from 'axios'
import { ArrowLeft, Send } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { cn } from '@/lib/utils'

import {
  getTicket,
  replyTicket,
  updateTicket,
  uploadTicketAttachments,
} from '../api'
import {
  ticketCategoryTranslationKey,
  ticketStatusTranslationKey,
  ticketPriorityTranslationKey,
} from '../lib'
import type { TicketPriority, TicketStatus } from '../types'
import {
  TicketAttachmentPicker,
  TicketAttachmentView,
} from './ticket-attachments'
import { TicketRelatedUsage } from './ticket-usage'

export function TicketDetail({
  ticketId,
  isAdmin = false,
}: {
  ticketId: number
  isAdmin?: boolean
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [reply, setReply] = useState('')
  const [files, setFiles] = useState<File[]>([])
  const [savedMessageId, setSavedMessageId] = useState<number | null>(null)
  const query = useQuery({
    queryKey: ['ticket', ticketId, isAdmin],
    queryFn: async () => {
      const result = await getTicket(ticketId, isAdmin)
      if (!result.success || !result.data) {
        throw new Error(result.message || t('Failed to load'))
      }
      return result.data
    },
    retry: (count, error) =>
      !(isAxiosError(error) && error.response?.status === 404) && count < 2,
    refetchInterval: 30_000,
  })
  const detail = query.data
  const ticket = detail?.ticket
  useEffect(() => {
    if (query.dataUpdatedAt) {
      void queryClient.invalidateQueries({ queryKey: ['tickets'] })
    }
  }, [query.dataUpdatedAt, queryClient])

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['ticket', ticketId] })
    void queryClient.invalidateQueries({ queryKey: ['tickets'] })
  }

  const replyMutation = useMutation({
    mutationFn: async () => {
      let messageId = savedMessageId
      if (messageId === null) {
        const result = await replyTicket(ticketId, reply, isAdmin)
        if (!result.success || !result.data) {
          throw new Error(result.message || t('Reply could not be sent'))
        }
        messageId = result.data.id
        refresh()
      }
      const failed = await uploadTicketAttachments(
        ticketId,
        messageId,
        files,
        isAdmin
      )
      return { messageId, failed }
    },
    onSuccess: ({ messageId, failed }) => {
      setReply('')
      setFiles(failed)
      setSavedMessageId(failed.length ? messageId : null)
      if (failed.length) {
        toast.warning(t('Message saved; some attachments failed to upload'))
      } else {
        toast.success(t('Reply sent'))
      }
      refresh()
    },
    onError: (error) => toast.error(error.message),
  })

  const stateMutation = useMutation({
    mutationFn: async (payload: {
      status?: TicketStatus
      priority?: TicketPriority
    }) => {
      const result = await updateTicket(ticketId, payload)
      if (!result.success) {
        throw new Error(result.message || t('Request failed'))
      }
    },
    onSuccess: refresh,
    onError: (error) => toast.error(error.message),
  })

  const submitReply = (event: FormEvent) => {
    event.preventDefault()
    if (!savedMessageId && !reply.trim()) return
    replyMutation.mutate()
  }

  const back = () =>
    void navigate({ to: isAdmin ? '/admin-tickets' : '/tickets' })

  if (query.isLoading) {
    return (
      <SectionPageLayout>
        <SectionPageLayout.Content>
          <div className='text-muted-foreground p-6'>{t('Loading...')}</div>
        </SectionPageLayout.Content>
      </SectionPageLayout>
    )
  }

  if (!ticket || !detail) {
    const notFound =
      isAxiosError(query.error) && query.error.response?.status === 404
    return (
      <SectionPageLayout>
        <SectionPageLayout.Actions>
          <Button variant='outline' onClick={back}>
            {t('Back')}
          </Button>
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <div className='grid justify-items-start gap-3 p-6'>
            <p>{notFound ? t('Ticket not found') : t('Failed to load')}</p>
            {!notFound && (
              <Button variant='outline' onClick={() => void query.refetch()}>
                {t('Retry')}
              </Button>
            )}
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>
    )
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{ticket.subject}</SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <Button variant='outline' onClick={back}>
          <ArrowLeft data-icon='inline-start' />
          {t('Back')}
        </Button>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='mx-auto flex w-full max-w-5xl flex-col gap-4'>
          <div className='border-border bg-card flex flex-wrap items-center gap-2 rounded-lg border p-4'>
            <Badge variant='secondary'>
              {t(ticketCategoryTranslationKey(ticket.category))}
            </Badge>
            <Badge variant={ticket.status === 'closed' ? 'outline' : 'default'}>
              {t(ticketStatusTranslationKey(ticket.status))}
            </Badge>
            {isAdmin ? (
              <select
                aria-label={t('Priority')}
                value={ticket.priority}
                disabled={stateMutation.isPending || replyMutation.isPending}
                className='border-input bg-background rounded-md border px-2 py-1 text-sm'
                onChange={(event) =>
                  stateMutation.mutate({
                    priority: event.target.value as TicketPriority,
                  })
                }
              >
                <option value='normal'>{t('Normal Priority')}</option>
                <option value='high'>{t('High Priority')}</option>
                <option value='urgent'>{t('Urgent')}</option>
              </select>
            ) : (
              <Badge variant='outline'>
                {t(ticketPriorityTranslationKey(ticket.priority))}
              </Badge>
            )}
            <span className='text-muted-foreground ml-auto text-sm'>
              #{ticket.id}
              {isAdmin && ticket.user_id && (
                <>
                  {' '}
                  ·{' '}
                  <Link
                    to='/users'
                    search={{ filter: String(ticket.user_id) }}
                    className='text-primary hover:underline'
                  >
                    {ticket.username
                      ? `${ticket.username} (#${ticket.user_id})`
                      : `${t('User ID')} ${ticket.user_id}`}
                  </Link>
                </>
              )}
            </span>
          </div>
          {query.isError && (
            <div className='text-destructive flex items-center gap-3 text-sm'>
              {t('Failed to load')}
              <Button
                size='sm'
                variant='outline'
                onClick={() => void query.refetch()}
              >
                {t('Retry')}
              </Button>
            </div>
          )}

          <TicketRelatedUsage records={detail.related_usage ?? []} />
          <div className='border-border bg-card space-y-3 rounded-lg border p-4'>
            {detail.messages.map((message) => (
              <div
                key={message.id}
                className={cn(
                  'max-w-[88%] rounded-lg border px-4 py-3',
                  (message.author_role === 'admin') === isAdmin
                    ? 'border-primary/30 bg-primary/5 ml-auto'
                    : 'bg-muted mr-auto'
                )}
              >
                <div className='mb-1 flex items-center gap-2 text-xs font-medium'>
                  {message.author_role === 'admin' ? t('Support') : t('User')}
                  <span className='text-muted-foreground'>
                    {new Date(message.created_at * 1000).toLocaleString()}
                  </span>
                </div>
                <p className='text-sm break-words whitespace-pre-wrap'>
                  {message.body}
                </p>
                {message.attachments?.map((attachment) => (
                  <TicketAttachmentView
                    key={attachment.id}
                    ticketId={ticket.id}
                    attachment={attachment}
                    isAdmin={isAdmin}
                  />
                ))}
              </div>
            ))}
          </div>

          <form
            onSubmit={submitReply}
            className='border-border bg-card rounded-lg border p-4'
          >
            <div className='mb-3 flex items-center justify-between gap-2'>
              <h2 className='text-base font-semibold'>
                {t('Reply to Ticket')}
              </h2>
              {isAdmin && (
                <Button
                  type='button'
                  variant='outline'
                  disabled={stateMutation.isPending || replyMutation.isPending}
                  onClick={() =>
                    stateMutation.mutate({
                      status:
                        ticket.status === 'closed' ? 'pending_admin' : 'closed',
                    })
                  }
                >
                  {ticket.status === 'closed' ? t('Reopen') : t('Close Ticket')}
                </Button>
              )}
            </div>
            {savedMessageId !== null && (
              <div className='grid gap-3'>
                <p className='text-sm'>
                  {t('Message saved; some attachments failed to upload')}
                </p>
                <TicketAttachmentPicker
                  id='ticket-reply-retry-files'
                  files={files}
                  onChange={setFiles}
                  retryOnly
                  disabled={replyMutation.isPending}
                />
                <div className='flex justify-end gap-2'>
                  <Button
                    type='button'
                    variant='outline'
                    disabled={replyMutation.isPending}
                    onClick={() => {
                      setSavedMessageId(null)
                      setFiles([])
                    }}
                  >
                    {t('Done')}
                  </Button>
                  <Button type='submit' disabled={replyMutation.isPending}>
                    {t('Retry attachments')}
                  </Button>
                </div>
              </div>
            )}
            {savedMessageId === null && ticket.status === 'closed' && (
              <p className='text-muted-foreground text-sm'>
                {t('This ticket is closed. Contact support to reopen it.')}
              </p>
            )}
            {savedMessageId === null && ticket.status !== 'closed' && (
              <div className='grid gap-3'>
                <Textarea
                  value={reply}
                  onChange={(event) => setReply(event.target.value)}
                  placeholder={t('Write a reply')}
                  className='min-h-28'
                  maxLength={32768}
                  disabled={replyMutation.isPending}
                />
                <TicketAttachmentPicker
                  id='ticket-reply-files'
                  files={files}
                  onChange={setFiles}
                  disabled={replyMutation.isPending}
                />
                <div className='flex justify-end'>
                  <Button
                    type='submit'
                    disabled={
                      replyMutation.isPending ||
                      stateMutation.isPending ||
                      !reply.trim()
                    }
                  >
                    <Send data-icon='inline-start' />
                    {replyMutation.isPending
                      ? t('Sending...')
                      : t('Send Reply')}
                  </Button>
                </div>
              </div>
            )}
          </form>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
