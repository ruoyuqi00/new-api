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
import { ArrowDown, ArrowRight, Pause, Play } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useVisualEffects } from '@/hooks/use-visual-effects'

import { useYucoreTranslation } from '../i18n/use-yucore-translation'
import {
  YucoreGatewayScene,
  YucoreStudioScene,
  YucoreUsageScene,
} from './yucore-home-scenes'

import './yucore-home-scenes.css'

export function YucoreHomeDetails(props: { isAuthenticated?: boolean }) {
  const { t } = useTranslation()
  const { t: tBrand } = useYucoreTranslation()
  const effects = useVisualEffects()
  const rootRef = useRef<HTMLDivElement>(null)
  const [paused, setPaused] = useState(false)
  const [visibleTab, setVisibleTab] = useState(false)
  const motionEnabled = effects.quality !== 'reduced'

  useEffect(() => {
    const updateVisibility = () => setVisibleTab(!document.hidden)
    updateVisibility()
    document.addEventListener('visibilitychange', updateVisibility)
    return () =>
      document.removeEventListener('visibilitychange', updateVisibility)
  }, [])

  useEffect(() => {
    const figures = rootRef.current?.querySelectorAll<HTMLElement>(
      '.yucore-scroll-scene'
    )
    if (!figures) return
    if (!('IntersectionObserver' in window)) {
      figures.forEach((figure) => {
        figure.dataset.inView = 'true'
      })
      return
    }
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.target instanceof HTMLElement) {
            entry.target.dataset.inView = String(entry.isIntersecting)
          }
        }
      },
      { threshold: 0.25 }
    )
    figures.forEach((figure) => observer.observe(figure))
    return () => observer.disconnect()
  }, [])

  return (
    <div
      className='yucore-scroll-showcase'
      ref={rootRef}
      data-playing={motionEnabled && visibleTab && !paused}
    >
      <div className='yucore-scroll-heading'>
        <h2>{t('YuCore in motion')}</h2>
        {motionEnabled && (
          <button
            type='button'
            className='yucore-scroll-pause'
            onClick={() => setPaused((value) => !value)}
          >
            {paused ? (
              <Play size={15} aria-hidden='true' />
            ) : (
              <Pause size={15} aria-hidden='true' />
            )}
            {paused ? t('Play demos') : t('Pause demos')}
          </button>
        )}
      </div>

      <section
        className='yucore-scroll-spread'
        aria-labelledby='yucore-scroll-gateway-title'
      >
        <div className='yucore-scroll-copy'>
          <h3 id='yucore-scroll-gateway-title'>
            {t('From request to response')}
          </h3>
          <p>
            {t(
              'Send one OpenAI-compatible request and stream the model response.'
            )}
          </p>
          <Link to='/docs' className='yucore-scroll-link'>
            {t('API documentation')}
            <ArrowRight size={15} aria-hidden='true' />
          </Link>
        </div>
        <YucoreGatewayScene />
      </section>

      <section
        className='yucore-scroll-spread yucore-scroll-spread-studio'
        aria-labelledby='yucore-scroll-studio-title'
      >
        <div className='yucore-scroll-copy'>
          <h3 id='yucore-scroll-studio-title'>{t('Bring an image to life')}</h3>
          <p>
            {t(
              'Start from a reference, develop the shot, and preview the motion in Studio.'
            )}
          </p>
          <Link to='/playground/studio' className='yucore-scroll-link'>
            {tBrand('Open Studio')}
            <ArrowRight size={15} aria-hidden='true' />
          </Link>
        </div>
        <YucoreStudioScene />
      </section>

      <section
        className='yucore-scroll-spread'
        aria-labelledby='yucore-scroll-usage-title'
      >
        <div className='yucore-scroll-copy'>
          <h3 id='yucore-scroll-usage-title'>{t('Track every request')}</h3>
          <p>
            {t(
              'See the status and token usage of each request in the usage logs.'
            )}
          </p>
          <Link to='/usage-logs' className='yucore-scroll-link'>
            {t('Usage Logs')}
            <ArrowRight size={15} aria-hidden='true' />
          </Link>
        </div>
        <YucoreUsageScene />
      </section>

      <nav
        className='yucore-scroll-footer'
        aria-label={t('Continue with YuCore')}
      >
        <Link
          className='yucore-scroll-link'
          to={props.isAuthenticated ? '/dashboard' : '/sign-up'}
        >
          {props.isAuthenticated
            ? tBrand('Enter console')
            : t('Create an account')}
          <ArrowRight size={15} aria-hidden='true' />
        </Link>
        <Link className='yucore-scroll-link' to='/pricing'>
          {tBrand('Model hub')}
          <ArrowRight size={15} aria-hidden='true' />
        </Link>
        <a
          className='yucore-scroll-to-top'
          href='#yucore-command-system'
          aria-label={t('Back to top')}
        >
          <ArrowDown size={17} aria-hidden='true' />
        </a>
      </nav>
    </div>
  )
}
