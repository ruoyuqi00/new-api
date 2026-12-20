import { useTranslation } from 'react-i18next'

import { getVideoModelCapabilities } from '../lib/video-model'
import type { PricingModel } from '../types'

export function VideoModelSummary(props: { model: PricingModel }) {
  const { t } = useTranslation()
  const info = getVideoModelCapabilities(props.model)
  if (!info) return null

  const parts: string[] = []
  if (info.resolutions.length) parts.push(info.resolutions.join(' / '))
  if (info.duration) {
    const duration =
      info.duration.min === info.duration.max
        ? String(info.duration.max)
        : `${info.duration.min}–${info.duration.max}`
    parts.push(
      t(
        info.duration.approximate
          ? 'About {{duration}} seconds'
          : '{{duration}} seconds',
        { duration }
      )
    )
  }
  if (info.durationMode === 'source') parts.push(t('Source duration'))
  if (info.durationMode === 'storyboard') {
    parts.push(t('Duration set by storyboard'))
  }
  if (info.images) parts.push(t('Images ≤{{count}}', { count: info.images }))
  if (info.videos) parts.push(t('Videos ≤{{count}}', { count: info.videos }))
  if (info.audios) {
    parts.push(t('Audio clips ≤{{count}}', { count: info.audios }))
  }
  if (info.frames) {
    parts.push(
      t(info.frames === 'both' ? 'First and last frames' : 'First frame')
    )
  }
  return <span>{parts.join(' · ')}</span>
}
