import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'

function AudioResult(props: { taskId: string; index: number }) {
  const { t } = useTranslation()
  const [media, setMedia] = useState<{ src: string; extension: string }>()
  const [failed, setFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    if (!attempt) return
    const controller = new AbortController()
    let url: string | undefined
    const path = `/v1/music/${encodeURIComponent(props.taskId)}/content/${props.index}`
    void api
      .get<Blob>(path, {
        responseType: 'blob',
        signal: controller.signal,
        skipErrorHandler: true,
        disableDuplicate: true,
      })
      .then(({ data }) => {
        if (controller.signal.aborted) return
        const type = data.type.split(';', 1)[0]
        if (
          !data.size ||
          (!type.startsWith('audio/') && type !== 'application/octet-stream')
        ) {
          setFailed(true)
          return
        }
        const extension =
          (
            {
              'audio/mpeg': '.mp3',
              'audio/mp4': '.m4a',
              'audio/wav': '.wav',
              'audio/x-wav': '.wav',
              'audio/ogg': '.ogg',
              'audio/flac': '.flac',
            } as Record<string, string>
          )[type] ?? ''
        url = URL.createObjectURL(data)
        setMedia({ src: url, extension })
      })
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true)
      })
    return () => {
      controller.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [props.index, props.taskId, attempt])
  return (
    <div className='space-y-2 rounded-md border p-3'>
      <p className='text-sm font-medium'>
        {t('Audio result {{number}}', { number: props.index + 1 })}
      </p>
      {media ? (
        <>
          <audio
            controls
            src={media.src}
            className='w-full'
            aria-label={t('Audio result {{number}}', {
              number: props.index + 1,
            })}
          />
          <a
            download={`${props.taskId}-${props.index + 1}${media.extension}`}
            href={media.src}
            className='text-sm underline'
          >
            {t('Download')}
          </a>
        </>
      ) : (
        <Button
          size='sm'
          variant='outline'
          disabled={attempt > 0 && !failed}
          onClick={() => {
            setFailed(false)
            setAttempt((n) => n + 1)
          }}
        >
          {attempt > 0 && !failed ? t('Loading...') : t('Load audio')}
        </Button>
      )}
      {failed && (
        <p className='text-muted-foreground text-xs' role='status'>
          {t('Audio playback failed')}
        </p>
      )}
    </div>
  )
}

export function MusicTaskPreview(props: { taskId: string; count: number }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button size='sm' variant='outline' onClick={() => setOpen(true)}>
        {t('Audio Preview')}
      </Button>
      <Dialog
        open={open}
        onOpenChange={setOpen}
        title={t('Audio Preview')}
        bodyClassName='space-y-2'
      >
        {open &&
          Array.from({ length: props.count }, (_, index) => (
            <AudioResult key={index} taskId={props.taskId} index={index} />
          ))}
      </Dialog>
    </>
  )
}
