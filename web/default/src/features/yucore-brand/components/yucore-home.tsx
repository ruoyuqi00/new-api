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
import { ArrowRight } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useState } from 'react'

import { Button } from '@/components/ui/button'

import { useYucoreTranslation } from '../i18n/use-yucore-translation'
import { YucoreBackground } from './yucore-background'
import { YucoreCommandCenter } from './yucore-command-center'
import { YucoreEntranceLoader } from './yucore-entrance-loader'
import {
  scheduleYucoreHomeDetails,
  type YucoreHomeSchedulerHost,
} from './yucore-home-details-scheduler'

import './yucore-intro-demo.css'

interface YucoreHomeProps {
  isAuthenticated?: boolean
}

const LazyYucoreHomeDetailsPrimary = lazy(() =>
  import('./yucore-home-details').then((module) => ({
    default: module.YucoreHomeDetailsPrimary,
  }))
)

const LazyYucoreHomeDetailsSecondary = lazy(() =>
  import('./yucore-home-details').then((module) => ({
    default: module.YucoreHomeDetailsSecondary,
  }))
)

export function YucoreHome(props: YucoreHomeProps) {
  const { t } = useYucoreTranslation()
  const [revealHero, setRevealHero] = useState(false)
  const [detailStage, setDetailStage] = useState<0 | 1 | 2>(0)
  const showSecondaryDetails = useCallback(() => setDetailStage(2), [])

  useEffect(() => {
    if (!revealHero) return

    return scheduleYucoreHomeDetails(
      window as unknown as YucoreHomeSchedulerHost,
      () => setDetailStage(1)
    )
  }, [revealHero])

  return (
    <main
      className='yucore-app-shell yucore-home bg-background text-foreground relative min-h-svh overflow-hidden'
      data-yucore-home-phase={revealHero ? 'stable' : 'boot'}
    >
      <YucoreEntranceLoader onComplete={() => setRevealHero(true)} />
      <section
        id='yucore-command-system'
        className='yucore-home-intro relative z-10'
      >
        <div className='yucore-paper-copy'>
          <p className='yucore-paper-brand'>YuCore AI Core</p>
          <h1 className='yucore-paper-title'>
            <span>{t('Through mountains and rivers,')}</span>
            <span>{t('models connect.')}</span>
          </h1>
          <p className='yucore-paper-description'>
            {t('From API routing to image and video creation.')}
          </p>
          <div className='mt-6 flex flex-wrap gap-3 sm:mt-8'>
            <Button
              className='yucore-paper-primary min-h-11 px-5'
              render={
                <Link
                  to={props.isAuthenticated ? '/dashboard' : '/sign-in'}
                  search={
                    props.isAuthenticated
                      ? undefined
                      : { redirect: '/dashboard' }
                  }
                />
              }
            >
              {t('Enter console')}
              <ArrowRight data-icon='inline-end' />
            </Button>
            <Button
              variant='outline'
              className='yucore-paper-secondary min-h-11 px-5'
              render={<Link to='/pricing' />}
            >
              {t('Model hub')}
            </Button>
          </div>
        </div>
        <YucoreCommandCenter active={revealHero} />
      </section>

      <div
        id='yucore-home-details'
        className='yucore-paper-details scroll-mt-16'
      >
        <YucoreBackground tone='reading' />
        {detailStage >= 1 && (
          <Suspense fallback={null}>
            <LazyYucoreHomeDetailsPrimary onCommitted={showSecondaryDetails} />
          </Suspense>
        )}
        {detailStage >= 2 && (
          <Suspense fallback={null}>
            <LazyYucoreHomeDetailsSecondary
              isAuthenticated={props.isAuthenticated}
            />
          </Suspense>
        )}
      </div>
    </main>
  )
}
