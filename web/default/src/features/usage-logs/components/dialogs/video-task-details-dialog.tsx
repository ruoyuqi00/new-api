import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button, buttonVariants } from '@/components/ui/button'
import { formatLogQuota } from '@/lib/format'
import { api } from '@/lib/http-client'

import { taskStatusMapper } from '../../lib/mappers'
import { getVideoTaskCharge } from '../../lib/video-task-billing'
import type {
  TaskLog,
  VideoTaskParameters,
  VideoTaskSummary,
} from '../../types'

function DetailRow(props: { label: string; value: ReactNode }) {
  if (props.value == null || props.value === '') return null
  return (
    <div className='flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1'>
      <dt className='text-muted-foreground'>{props.label}</dt>
      <dd className='min-w-0 text-right break-all tabular-nums'>
        {props.value}
      </dd>
    </div>
  )
}

function ParameterRows(props: { parameters: VideoTaskParameters }) {
  const { t, i18n } = useTranslation()
  const number = new Intl.NumberFormat(i18n.resolvedLanguage)
  const p = props.parameters
  const duration = p.duration === -1 ? t('Auto') : p.duration
  return (
    <>
      <DetailRow label={t('Video length (s)')} value={duration} />
      <DetailRow label={t('Resolution')} value={p.resolution || p.size} />
      <DetailRow label={t('Aspect ratio')} value={p.aspect_ratio} />
      <DetailRow label={t('Quality')} value={p.quality} />
      <DetailRow label={t('Seed')} value={p.seed} />
      {p.generate_audio != null && (
        <DetailRow
          label={t('Generate audio')}
          value={p.generate_audio ? t('Yes') : t('No')}
        />
      )}
      {p.reference_image_count != null && (
        <DetailRow
          label={t('Reference images')}
          value={number.format(p.reference_image_count)}
        />
      )}
      {p.reference_video_count != null && (
        <DetailRow
          label={t('Reference videos')}
          value={number.format(p.reference_video_count)}
        />
      )}
    </>
  )
}

function BillingRows(props: { billing: VideoTaskSummary['billing'] }) {
  const { t, i18n } = useTranslation()
  const b = props.billing
  const unit = b.rate?.unit
  const labels: Record<string, string> = {
    per_second: t('Per second'),
    per_successful_task: t('Per successful task'),
    per_1m_video_tokens: t('Per 1M video tokens'),
    recorded_usage: t('Based on actual usage'),
    unknown: t('Not available'),
  }
  const amount = (quota?: number) =>
    quota == null ? undefined : formatLogQuota(quota)
  const unitPrice = b.rate?.unit_price_quota
  return (
    <>
      <DetailRow
        label={t('Billing Mode')}
        value={unit ? labels[unit] : undefined}
      />
      {b.source && (
        <DetailRow
          label={t('Billing Source')}
          value={b.source === 'subscription' ? t('Subscription') : t('Wallet')}
        />
      )}
      {unitPrice != null && (
        <DetailRow
          label={t('Quoted unit price')}
          value={formatLogQuota(unitPrice)}
        />
      )}
      <DetailRow label={t('Quoted billable seconds')} value={b.rate?.seconds} />
      <DetailRow label={t('Model ratio')} value={b.model_ratio} />
      <DetailRow label={t('Group Ratio')} value={b.group_ratio} />
      {b.video_tokens != null && (
        <DetailRow
          label={t('Video tokens')}
          value={new Intl.NumberFormat(i18n.resolvedLanguage).format(
            b.video_tokens
          )}
        />
      )}
      <DetailRow label={t('Pre-consumed')} value={amount(b.reserved_quota)} />
      <DetailRow
        label={t('Additional charge')}
        value={amount(b.additional_quota)}
      />
      <DetailRow label={t('Refund')} value={amount(b.refunded_quota)} />
      {b.state === 'awaiting_settlement' && <p>{t('Settlement pending')}</p>}
      {b.state === 'pending' && b.reserved_quota == null && (
        <p>{t('Settlement pending')}</p>
      )}
      {b.state === 'unknown' && <p>{t('Billing details unavailable')}</p>}
    </>
  )
}

function VideoTaskPreview({ url, taskID }: { url: string; taskID: string }) {
  const { t } = useTranslation()
  const [attempt, setAttempt] = useState(0)
  const [media, setMedia] = useState<{ src: string; filename: string } | null>(
    null
  )
  const [requestFailed, setRequestFailed] = useState(false)
  const [playbackFailed, setPlaybackFailed] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    let objectUrl: string | undefined

    void api
      .get<Blob>(url, {
        responseType: 'blob',
        signal: controller.signal,
        disableDuplicate: true,
        skipErrorHandler: true,
      })
      .then(({ data }) => {
        if (controller.signal.aborted) return
        const type = data.type.split(';', 1)[0]
        if (
          !data.size ||
          (!type.startsWith('video/') && type !== 'application/octet-stream')
        ) {
          setRequestFailed(true)
          return
        }
        const extension = {
          'video/webm': '.webm',
          'video/quicktime': '.mov',
          'video/mp4': '.mp4',
          'video/x-matroska': '.mkv',
        }[type]
        objectUrl = URL.createObjectURL(data)
        setMedia({ src: objectUrl, filename: `${taskID}${extension ?? ''}` })
      })
      .catch(() => {
        if (!controller.signal.aborted) setRequestFailed(true)
      })

    return () => {
      controller.abort()
      if (objectUrl) URL.revokeObjectURL(objectUrl)
    }
  }, [attempt, taskID, url])

  if (requestFailed) {
    return (
      <div className='flex flex-wrap items-center gap-2'>
        <p role='status' className='text-muted-foreground text-sm'>
          {t('Video preview unavailable')}
        </p>
        <Button
          variant='outline'
          size='sm'
          onClick={() => {
            setRequestFailed(false)
            setAttempt((count) => count + 1)
          }}
        >
          {t('Retry')}
        </Button>
      </div>
    )
  }
  if (media) {
    return (
      <div className='space-y-2'>
        {playbackFailed ? (
          <p role='status' className='text-muted-foreground text-sm'>
            {t('Video preview unavailable')}
          </p>
        ) : (
          <video
            className='max-h-[50vh] w-full rounded-md'
            src={media.src}
            controls
            playsInline
            aria-label={t('Video result')}
            onError={() => setPlaybackFailed(true)}
          />
        )}
        <a
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
          href={media.src}
          download={media.filename}
        >
          {t('Download')}
        </a>
      </div>
    )
  }
  return (
    <p role='status' className='text-muted-foreground text-sm'>
      {t('Loading')}
    </p>
  )
}

export function VideoTaskDetailsDialog(props: {
  log: TaskLog
  video: VideoTaskSummary
  previewUrl?: string
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const expectedURL = `/v1/videos/${encodeURIComponent(props.log.task_id)}/content`
  const previewUrl = props.previewUrl === expectedURL ? expectedURL : undefined
  const status = taskStatusMapper.getLabel(props.log.status, props.log.status)
  const charge = getVideoTaskCharge(props.video.billing)
  return (
    <Dialog
      open={open}
      onOpenChange={setOpen}
      title={t('Video task details')}
      description={props.log.task_id}
      trigger={
        <Button variant='ghost' size='sm'>
          {previewUrl ? t('View result') : t('View details')}
        </Button>
      }
      contentClassName='sm:max-w-2xl'
      bodyClassName='space-y-4'
    >
      <dl className='text-sm'>
        <DetailRow label={t('Model')} value={props.video.model} />
        <DetailRow label={t('Status')} value={t(status)} />
        <DetailRow label={t('Progress')} value={props.log.progress} />
        {charge && (
          <DetailRow label={t(charge.label)} value={formatLogQuota(charge.quota)} />
        )}
      </dl>
      <section>
        <h3 className='mb-2 font-medium'>{t('Video result')}</h3>
        {open && previewUrl && (
          <VideoTaskPreview
            key={previewUrl}
            url={previewUrl}
            taskID={props.log.task_id}
          />
        )}
        {props.video.output && (
          <dl className='mt-2 space-y-1 text-sm'>
            <ParameterRows parameters={props.video.output} />
          </dl>
        )}
        {props.log.fail_reason && (
          <p className='text-destructive text-sm break-words'>
            {props.log.fail_reason === 'Video generation failed'
              ? t('Video generation failed')
              : props.log.fail_reason}
          </p>
        )}
        {!props.log.fail_reason && !props.video.output && !previewUrl && (
          <p className='text-muted-foreground text-sm'>{t('Not available')}</p>
        )}
      </section>
      <section>
        <h3 className='mb-2 font-medium'>{t('Request parameters')}</h3>
        {props.video.parameters ? (
          <dl className='space-y-1 text-sm'>
            <ParameterRows parameters={props.video.parameters} />
          </dl>
        ) : (
          <p className='text-muted-foreground text-sm'>{t('Not available')}</p>
        )}
      </section>
      <section>
        <h3 className='mb-2 font-medium'>{t('Billing Details')}</h3>
        <dl className='space-y-1 text-sm'>
          <BillingRows billing={props.video.billing} />
        </dl>
      </section>
    </Dialog>
  )
}
