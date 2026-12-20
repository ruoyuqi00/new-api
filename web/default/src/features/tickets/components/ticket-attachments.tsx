import { Download, Image, Paperclip, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'

import { fetchTicketAttachment } from '../api'
import type { TicketAttachment } from '../types'

const mimeByExtension: Record<string, string> = {
  txt: 'text/plain',
  md: 'text/markdown',
  pdf: 'application/pdf',
  png: 'image/png',
  jpg: 'image/jpeg',
  jpeg: 'image/jpeg',
  webp: 'image/webp',
  gif: 'image/gif',
}

export function TicketAttachmentPicker(props: {
  id: string
  files: File[]
  onChange: (files: File[]) => void
  disabled?: boolean
  retryOnly?: boolean
}) {
  const { t } = useTranslation()
  return (
    <div className='grid gap-2'>
      {!props.retryOnly && (
        <label
          htmlFor={props.id}
          className='border-input hover:bg-muted flex cursor-pointer items-center gap-2 rounded-lg border border-dashed px-3 py-3 text-sm'
        >
          <Paperclip className='size-4' />
          {t('Up to 5 files, 50 MB each')}
          <Input
            id={props.id}
            type='file'
            multiple
            accept='.txt,.md,.pdf,.png,.jpg,.jpeg,.webp,.gif'
            disabled={props.disabled}
            className='sr-only'
            onChange={(event) => {
              const selected = [...(event.target.files ?? [])]
              event.target.value = ''
              const accepted = [...props.files]
              for (const file of selected) {
                const extension =
                  file.name.split('.').pop()?.toLowerCase() ?? ''
                const type = mimeByExtension[extension]
                if (!type || !file.size || file.size > 50 * 1024 * 1024) {
                  toast.error(
                    `${t('Invalid attachment type or size')}: ${file.name}`
                  )
                  continue
                }
                if (
                  accepted.some(
                    (item) =>
                      item.name === file.name &&
                      item.size === file.size &&
                      item.lastModified === file.lastModified
                  )
                ) {
                  continue
                }
                if (accepted.length >= 5) {
                  toast.error(t('Up to 5 files, 50 MB each'))
                  break
                }
                accepted.push(
                  new File([file], file.name, {
                    type,
                    lastModified: file.lastModified,
                  })
                )
              }
              props.onChange(accepted)
            }}
          />
        </label>
      )}
      {props.files.map((file) => (
        <div
          key={`${file.name}-${file.size}-${file.lastModified}`}
          className='bg-muted/40 flex items-center gap-2 rounded-md px-2 py-1 text-sm'
        >
          <Paperclip className='size-3 shrink-0' />
          <span className='min-w-0 flex-1 truncate'>{file.name}</span>
          <span className='text-muted-foreground text-xs'>
            {(file.size / 1024).toFixed(1)} KB
          </span>
          <Button
            type='button'
            variant='ghost'
            size='icon-sm'
            aria-label={`${t('Remove')} ${file.name}`}
            disabled={props.disabled}
            onClick={() =>
              props.onChange(props.files.filter((item) => item !== file))
            }
          >
            <X />
          </Button>
        </div>
      ))}
    </div>
  )
}

export function TicketAttachmentView(props: {
  ticketId: number
  attachment: TicketAttachment
  isAdmin: boolean
}) {
  const { t } = useTranslation()
  const [busy, setBusy] = useState(false)
  const [preview, setPreview] = useState<string | null>(null)
  useEffect(() => {
    return () => {
      if (preview) URL.revokeObjectURL(preview)
    }
  }, [preview])

  const open = async (showPreview: boolean) => {
    setBusy(true)
    try {
      const blob = await fetchTicketAttachment(
        props.ticketId,
        props.attachment.id,
        props.isAdmin
      )
      const url = URL.createObjectURL(blob)
      if (showPreview) {
        setPreview(url)
      } else {
        const link = document.createElement('a')
        link.href = url
        link.download = props.attachment.display_name
        document.body.appendChild(link)
        link.click()
        link.remove()
        window.setTimeout(() => URL.revokeObjectURL(url), 1000)
      }
    } catch {
      toast.error(t('Attachment could not be opened'))
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className='mt-2 flex flex-wrap items-center gap-2'>
      <span className='min-w-0 text-xs break-all'>
        {props.attachment.display_name}
      </span>
      {props.attachment.mime_type.startsWith('image/') && (
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={busy}
          onClick={() => void open(true)}
        >
          <Image data-icon='inline-start' />
          {t('Preview')}
        </Button>
      )}
      <Button
        type='button'
        variant='outline'
        size='sm'
        disabled={busy}
        onClick={() => void open(false)}
      >
        <Download data-icon='inline-start' />
        {t('Download')}
      </Button>
      <Dialog
        open={preview !== null}
        onOpenChange={(open) => {
          if (!open) setPreview(null)
        }}
      >
        <DialogContent className='max-h-[90dvh] overflow-auto sm:max-w-4xl'>
          <DialogTitle>{props.attachment.display_name}</DialogTitle>
          {preview && (
            <img
              src={preview}
              alt={props.attachment.display_name}
              className='max-h-[75dvh] w-full object-contain'
            />
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}
