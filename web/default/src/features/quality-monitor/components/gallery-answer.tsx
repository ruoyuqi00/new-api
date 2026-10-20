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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import {
  getArtworkPresentation,
  hasArtworkMarkup,
} from '../lib/artwork-answers'
import type { QualityMonitorResult } from '../types'
import { ArtworkFrame } from './answer-preview'

// Offscreen animation documents are unmounted, including their timers and
// canvas loops. Opening one enlarged result also suspends the grid previews.
export function GalleryAnswer(props: {
  result: QualityMonitorResult
  suspended: boolean
}) {
  const { t } = useTranslation()
  const presentation = useMemo(
    () => getArtworkPresentation(props.result.prompt, props.result.answer),
    [props.result.prompt, props.result.answer]
  )
  const artwork = presentation.artworks[0]
  let placeholder = t('Animation preview')
  if (!props.result.answer) {
    placeholder =
      props.result.status === 'error'
        ? t('Call failed')
        : t('No answer returned')
  } else if (hasArtworkMarkup(props.result.answer) && !artwork) {
    placeholder = t('Animation preview unavailable')
  } else if (presentation.isArtwork && !artwork) {
    placeholder = t('No complete HTML or SVG was returned')
  }
  return (
    <div
      className='bg-muted/35 relative aspect-[16/10] w-full overflow-hidden rounded-xl border'
      data-gallery-preview={props.result.id}
    >
      {artwork && (
        <>
          <div
            className='text-muted-foreground absolute inset-0 grid place-items-center p-6 text-center text-xs'
            aria-hidden='true'
          >
            {placeholder}
          </div>
          {!props.suspended && (
            <div className='absolute inset-0'>
              <ArtworkFrame artwork={artwork} index={0} compact />
            </div>
          )}
        </>
      )}
      {!artwork && (presentation.isArtwork || !props.result.answer) && (
        <div className='text-muted-foreground grid h-full place-items-center p-6 text-center text-sm'>
          {placeholder}
        </div>
      )}
      {!artwork && !presentation.isArtwork && props.result.answer && (
        <div className='from-primary/8 via-card/70 to-card flex h-full flex-col justify-center gap-3 bg-gradient-to-br p-6'>
          <p className='text-muted-foreground text-xs'>{t('Actual answer')}</p>
          <p className='line-clamp-6 text-base leading-relaxed [overflow-wrap:anywhere] whitespace-pre-wrap'>
            {props.result.answer}
          </p>
        </div>
      )}
    </div>
  )
}
