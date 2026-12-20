import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'

import { createTicket, uploadTicketAttachments } from '../api'
import { ticketCategories } from '../lib'
import type {
  TicketCategory,
  TicketPriority,
  TicketUsageReference,
} from '../types'
import { TicketAttachmentPicker } from './ticket-attachments'
import { TicketUsagePicker } from './ticket-usage'

export function TicketCreateDialog() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [category, setCategory] = useState<TicketCategory>('general')
  const [priority, setPriority] = useState<TicketPriority>('normal')
  const [subject, setSubject] = useState('')
  const [body, setBody] = useState('')
  const [files, setFiles] = useState<File[]>([])
  const [relatedUsage, setRelatedUsage] = useState<TicketUsageReference[]>([])
  const [committed, setCommitted] = useState<{
    ticketId: number
    messageId: number
  } | null>(null)

  const reset = () => {
    setOpen(false)
    setSubject('')
    setBody('')
    setCategory('general')
    setPriority('normal')
    setFiles([])
    setRelatedUsage([])
    setCommitted(null)
  }

  const createMutation = useMutation({
    mutationFn: async () => {
      let saved = committed
      if (!saved) {
        const result = await createTicket({
          subject,
          category,
          priority,
          body,
          usage_request_ids: relatedUsage.length
            ? relatedUsage.map((record) => record.request_id)
            : undefined,
        })
        if (!result.success || !result.data) {
          throw new Error(result.message || t('Ticket could not be created'))
        }
        saved = {
          ticketId: result.data.ticket.id,
          messageId: result.data.message_id,
        }
        void queryClient.invalidateQueries({ queryKey: ['tickets'] })
      }
      const failed = await uploadTicketAttachments(
        saved.ticketId,
        saved.messageId,
        files
      )
      return { saved, failed }
    },
    onSuccess: ({ saved, failed }) => {
      void queryClient.invalidateQueries({ queryKey: ['tickets'] })
      if (failed.length) {
        setCommitted(saved)
        setFiles(failed)
        toast.warning(t('Message saved; some attachments failed to upload'))
        return
      }
      toast.success(t('Ticket created'))
      reset()
    },
    onError: (error) => toast.error(error.message),
  })

  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!committed && (!subject.trim() || !body.trim())) {
      toast.error(t('Subject and description are required'))
      return
    }
    createMutation.mutate()
  }
  let submitLabel = committed ? t('Retry attachments') : t('Submit')
  if (createMutation.isPending) submitLabel = t('Submitting...')

  return (
    <>
      <Button onClick={() => setOpen(true)}>
        <Plus data-icon='inline-start' />
        {t('New Ticket')}
      </Button>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (createMutation.isPending) return
          if (!next && committed) reset()
          else setOpen(next)
        }}
      >
        <DialogContent className='yucore-app-shell max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-2xl'>
          <form onSubmit={submit}>
            <DialogHeader>
              <DialogTitle>{t('New Ticket')}</DialogTitle>
              <DialogDescription>
                {t(
                  'Describe an issue or request a manual refund review. Refunds are handled offline by an administrator.'
                )}
              </DialogDescription>
            </DialogHeader>
            {committed ? (
              <div className='grid gap-3 py-5'>
                <p className='text-sm'>
                  {t('Message saved; some attachments failed to upload')}
                </p>
                <TicketAttachmentPicker
                  id='ticket-retry-files'
                  files={files}
                  onChange={setFiles}
                  retryOnly
                  disabled={createMutation.isPending}
                />
              </div>
            ) : (
              <fieldset
                disabled={createMutation.isPending}
                className='grid gap-4 py-5'
              >
                <div className='grid gap-2'>
                  <Label htmlFor='ticket-category'>{t('Category')}</Label>
                  <select
                    id='ticket-category'
                    value={category}
                    onChange={(event) =>
                      setCategory(event.target.value as TicketCategory)
                    }
                    className='border-input bg-background h-8 w-full rounded-lg border px-2.5 text-sm'
                  >
                    {ticketCategories.map((item) => (
                      <option key={item.value} value={item.value}>
                        {t(item.label)}
                      </option>
                    ))}
                  </select>
                </div>
                <div className='grid gap-2'>
                  <Label htmlFor='ticket-subject'>{t('Subject')}</Label>
                  <Input
                    id='ticket-subject'
                    value={subject}
                    maxLength={255}
                    onChange={(event) => setSubject(event.target.value)}
                    placeholder={t('Summarize the issue in one sentence')}
                  />
                </div>
                <div className='grid gap-2'>
                  <Label htmlFor='ticket-priority'>{t('Priority')}</Label>
                  <select
                    id='ticket-priority'
                    className='border-input bg-background h-8 w-full rounded-lg border px-2.5 text-sm'
                    value={priority}
                    onChange={(event) =>
                      setPriority(event.target.value as TicketPriority)
                    }
                  >
                    <option value='normal'>{t('Normal Priority')}</option>
                    <option value='high'>{t('High Priority')}</option>
                    <option value='urgent'>{t('Urgent')}</option>
                  </select>
                </div>
                <div className='grid gap-2'>
                  <Label htmlFor='ticket-body'>{t('Description')}</Label>
                  <Textarea
                    id='ticket-body'
                    value={body}
                    maxLength={32768}
                    onChange={(event) => setBody(event.target.value)}
                    placeholder={t('Describe the problem in detail')}
                    className='min-h-28'
                  />
                </div>
                <TicketUsagePicker
                  selected={relatedUsage}
                  onChange={setRelatedUsage}
                />
                <div className='grid gap-2'>
                  <Label htmlFor='ticket-files'>{t('Attachments')}</Label>
                  <TicketAttachmentPicker
                    id='ticket-files'
                    files={files}
                    onChange={setFiles}
                    disabled={createMutation.isPending}
                  />
                </div>
              </fieldset>
            )}
            <DialogFooter>
              <Button
                type='button'
                variant='outline'
                disabled={createMutation.isPending}
                onClick={() => (committed ? reset() : setOpen(false))}
              >
                {committed ? t('Done') : t('Cancel')}
              </Button>
              <Button type='submit' disabled={createMutation.isPending}>
                {submitLabel}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
