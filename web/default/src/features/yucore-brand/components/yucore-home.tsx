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
import { ArrowDown, ArrowRight } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useState } from 'react'

import { Button } from '@/components/ui/button'

import { useYucoreTranslation } from '../i18n/use-yucore-translation'
import { YucoreBackground } from './yucore-background'
import { YucoreBrandMark } from './yucore-brand-mark'
import { YucoreCommandCenter } from './yucore-command-center'
import { YucoreEntranceLoader } from './yucore-entrance-loader'
import {
  scheduleYucoreHomeDetails,
  type YucoreHomeSchedulerHost,
} from './yucore-home-details-scheduler'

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
      <YucoreEntranceLoader onOpen={() => setRevealHero(true)} />
      <YucoreBackground tone='hero' />
      <section
        id='yucore-command-system'
        className='yucore-home-intro relative z-10 mx-auto grid min-h-svh w-full max-w-7xl content-center gap-x-10 gap-y-8 px-5 pt-24 pb-20 min-[920px]:grid-cols-[0.75fr_1.25fr] min-[920px]:items-center sm:px-8'
      >
        <div className='min-w-0'>
          <YucoreBrandMark compact emblemClassName='size-16 sm:size-20' />
          <h1 className='yucore-home-title mt-5 font-semibold tracking-tight text-white'>
            YuCore AI Core
          </h1>
          <p className='yucore-home-section-title mt-3 text-2xl font-medium sm:text-3xl'>
            {t('command system')}
          </p>
          <div className='mt-6 flex flex-wrap gap-3 sm:mt-8'>
            <Button
              className='yucore-home-primary min-h-11 px-5'
              render={
                <Link to={props.isAuthenticated ? '/dashboard' : '/sign-in'} />
              }
            >
              {t(props.isAuthenticated ? 'Enter console' : 'Sign in')}
              <ArrowRight data-icon='inline-end' />
            </Button>
            <Button
              variant='outline'
              className='yucore-home-secondary min-h-11 px-5'
              render={<Link to='/pricing' />}
            >
              {t('Model hub')}
            </Button>
          </div>
        </div>
        <YucoreCommandCenter active={revealHero} />
        <a
          href='#yucore-home-details'
          className='yucore-home-scroll absolute bottom-5 left-1/2 grid size-10 -translate-x-1/2 place-items-center rounded-full'
          aria-label={t('Scroll to enter')}
        >
          <ArrowDown className='size-4' aria-hidden='true' />
        </a>
      </section>

      <div id='yucore-home-details' className='scroll-mt-20' />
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
    </main>
  )
}
