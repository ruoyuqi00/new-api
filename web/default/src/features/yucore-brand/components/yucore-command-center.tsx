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
import { ArrowRight, Clapperboard, ImagePlus, Route } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

import { useYucoreTranslation } from '../i18n/use-yucore-translation'

const commandModes = [
  {
    title: 'API Core',
    description: 'OpenAI-compatible route',
    icon: Route,
    example: ['POST /v1/responses', '{ "model": "gpt-5.5", "input": "Hello" }'],
    pipeline: ['key verified', 'pool selected', 'usage recorded'],
  },
  {
    title: 'Image Lab',
    description: 'Canvas and generation bridge',
    icon: ImagePlus,
    example: ['canvas.compose()', 'refs: 4 images', 'size: 1536 × 1024'],
    pipeline: ['references locked', 'prompt weighted', 'result archived'],
  },
  {
    title: 'Video Render',
    description: 'Motion queue and media billing',
    icon: Clapperboard,
    example: ['render.video()', 'duration: 8 sec', 'motion: camera drift'],
    pipeline: ['storyboard parsed', 'frames queued', 'cost reserved'],
  },
]

export function YucoreCommandCenter(props: { className?: string }) {
  const { t } = useYucoreTranslation()
  const { t: translate } = useTranslation()
  const [activeIndex, setActiveIndex] = useState(0)
  const mode = commandModes[activeIndex]
  const Icon = mode.icon

  return (
    <div
      className={cn(
        'yucore-showcase overflow-hidden rounded-2xl',
        props.className
      )}
    >
      <div
        className='yucore-ink-tabs grid grid-cols-3 border-b border-current/15'
        data-layout='row'
        data-active-index={activeIndex}
        role='group'
        aria-label={t('command system')}
      >
        <span className='yucore-ink-tab-wash' aria-hidden='true' />
        {commandModes.map((item, index) => (
          <button
            key={item.title}
            type='button'
            aria-pressed={index === activeIndex}
            className='yucore-showcase-tab flex min-h-12 items-center justify-center gap-2 px-2 py-3 text-xs font-medium sm:text-sm'
            onClick={() => setActiveIndex(index)}
          >
            <item.icon
              className='hidden size-4 shrink-0 sm:block'
              aria-hidden='true'
            />
            {t(item.title)}
          </button>
        ))}
      </div>
      <div
        key={mode.title}
        className='yucore-showcase-reveal p-4 sm:p-6'
        aria-live='polite'
      >
        <div className='mb-5 flex items-center gap-3'>
          <Icon className='size-5 shrink-0' aria-hidden='true' />
          <h3 className='font-semibold'>{t(mode.description)}</h3>
        </div>
        <div className='yucore-showcase-inset rounded-xl p-4 sm:p-5'>
          <p className='mb-3 text-xs font-medium opacity-65'>
            {translate('Example')}
          </p>
          <pre className='overflow-x-auto font-mono text-xs leading-6 sm:text-sm'>
            <code>{mode.example.join('\n')}</code>
          </pre>
        </div>
        <ol className='mt-5 flex flex-wrap items-center gap-x-3 gap-y-2 text-xs'>
          {mode.pipeline.map((step, index) => (
            <li key={step} className='flex items-center gap-3'>
              {index > 0 && (
                <ArrowRight className='size-3 opacity-50' aria-hidden='true' />
              )}
              {t(step)}
            </li>
          ))}
        </ol>
      </div>
    </div>
  )
}
