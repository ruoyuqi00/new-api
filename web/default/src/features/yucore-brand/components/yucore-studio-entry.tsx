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
import { Link } from '@tanstack/react-router'
import { ArrowRight, CircuitBoard } from 'lucide-react'
import { useState } from 'react'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { YUCORE_STUDIO_NAME, yucoreStudioModules } from '../data/content'
import { useYucoreTranslation } from '../i18n/use-yucore-translation'

interface YucoreStudioEntryProps {
  className?: string
  compact?: boolean
}

const accentClass = {
  cyan: 'border-cyan-300/20 bg-cyan-300/10 text-cyan-100',
  violet: 'border-violet-300/20 bg-violet-300/10 text-violet-100',
  emerald: 'border-emerald-300/20 bg-emerald-300/10 text-emerald-100',
  amber: 'border-amber-300/20 bg-amber-300/10 text-amber-100',
}

export function YucoreStudioEntry(props: YucoreStudioEntryProps) {
  const { t } = useYucoreTranslation()
  const [activeIndex, setActiveIndex] = useState(0)
  const activeModule = yucoreStudioModules[activeIndex]
  const ActiveIcon = activeModule.icon

  if (props.compact) {
    return (
      <section
        className={cn(
          'yucore-panel relative overflow-hidden rounded-2xl p-5',
          props.className
        )}
      >
        <div className='absolute inset-0 bg-[radial-gradient(circle_at_18%_8%,rgba(34,211,238,0.16),transparent_28%),radial-gradient(circle_at_88%_14%,rgba(167,139,250,0.14),transparent_30%)]' />
        <div className='relative flex h-full flex-col gap-5'>
          <div>
            <div className='mb-3 inline-flex items-center gap-2 rounded-full border border-cyan-300/20 bg-cyan-300/10 px-3 py-1 text-xs font-medium text-cyan-100'>
              <CircuitBoard className='size-3.5' aria-hidden='true' />
              {YUCORE_STUDIO_NAME}
            </div>
            <h2 className='max-w-sm text-2xl leading-tight font-semibold tracking-tight text-white'>
              {t('Creative studio, same account core.')}
            </h2>
            <p className='mt-3 max-w-sm text-sm leading-6 text-white/58'>
              {t(
                'Bridge image, video, canvas, prompt, and asset workflows without leaving the gateway foundation.'
              )}
            </p>
          </div>

          <div className='grid gap-2 sm:grid-cols-2'>
            {yucoreStudioModules.map((module) => {
              const Icon = module.icon

              return (
                <div
                  key={module.title}
                  className='flex min-w-0 items-center gap-3 rounded-xl border border-white/10 bg-black/25 p-3 backdrop-blur'
                >
                  <span
                    className={cn(
                      'flex size-9 shrink-0 items-center justify-center rounded-xl border',
                      accentClass[module.accent]
                    )}
                  >
                    <Icon className='size-4' aria-hidden='true' />
                  </span>
                  <span className='truncate text-sm font-semibold text-white'>
                    {t(module.title)}
                  </span>
                </div>
              )
            })}
          </div>

          <div className='mt-auto flex flex-wrap gap-2'>
            <Button
              className='h-9 rounded-xl bg-white text-black hover:bg-cyan-50'
              render={<Link to='/playground/studio' />}
            >
              {t('Open Studio')}
              <ArrowRight data-icon='inline-end' />
            </Button>
            <Button
              variant='outline'
              className='h-9 rounded-xl border-white/15 bg-white/[0.035] text-white hover:bg-white/10'
              render={<Link to='/pricing' />}
            >
              {t('Media models')}
            </Button>
          </div>
        </div>
      </section>
    )
  }

  return (
    <section
      className={cn(
        'yucore-showcase overflow-hidden rounded-2xl',
        props.className
      )}
    >
      <div className='grid gap-6 p-5 sm:p-8 lg:grid-cols-[0.9fr_1.1fr] lg:items-center'>
        <div>
          <div className='mb-4 flex items-center gap-2 text-sm font-medium'>
            <CircuitBoard className='size-4' aria-hidden='true' />
            {YUCORE_STUDIO_NAME}
          </div>
          <h2 className='max-w-xl text-2xl leading-tight font-semibold sm:text-3xl'>
            {t('Image, video, and infinite canvas become one studio surface.')}
          </h2>
          <p className='mt-3 max-w-xl text-sm leading-7 opacity-80'>
            {t(
              'Bring prompt references, generated media, storyboard notes, render states, and billing visibility into the same YuCore account foundation.'
            )}
          </p>
          <div className='mt-6 flex flex-wrap gap-3'>
            <Button
              className='yucore-showcase-primary'
              render={<Link to='/playground/studio' />}
            >
              {t('Open creative playground')}
              <ArrowRight data-icon='inline-end' />
            </Button>
            <Button variant='outline' render={<Link to='/pricing' />}>
              {t('View media models')}
            </Button>
          </div>
        </div>

        <div className='yucore-showcase-inset grid content-start rounded-xl'>
          <div
            className='yucore-ink-tabs grid grid-cols-2 grid-rows-2 border-b border-current/15'
            data-layout='grid'
            data-active-index={activeIndex}
            role='group'
            aria-label={YUCORE_STUDIO_NAME}
          >
            <span className='yucore-ink-tab-wash' aria-hidden='true' />
            {yucoreStudioModules.map((module, index) => (
              <button
                key={module.title}
                type='button'
                aria-pressed={index === activeIndex}
                className='yucore-showcase-tab flex min-h-12 items-center gap-2 px-3 py-3 text-left text-xs font-medium sm:text-sm'
                onClick={() => setActiveIndex(index)}
              >
                <module.icon className='size-4 shrink-0' aria-hidden='true' />
                {t(module.title)}
              </button>
            ))}
          </div>
          <div
            key={activeModule.title}
            className='yucore-showcase-reveal min-h-36 p-5 sm:p-6'
            aria-live='polite'
          >
            <div className='mb-3 flex items-center gap-3'>
              <ActiveIcon className='size-5' aria-hidden='true' />
              <h3 className='text-base font-semibold'>
                {t(activeModule.title)}
              </h3>
            </div>
            <p className='max-w-md text-sm leading-7 opacity-80'>
              {t(activeModule.description)}
            </p>
          </div>
        </div>
      </div>
    </section>
  )
}
