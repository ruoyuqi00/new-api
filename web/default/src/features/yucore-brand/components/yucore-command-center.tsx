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
import {
  Activity,
  ArrowRight,
  Clapperboard,
  ImagePlus,
  KeyRound,
  Layers3,
  Pause,
  Play,
  Route,
} from 'lucide-react'
import { type CSSProperties, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useVisualEffects } from '@/hooks/use-visual-effects'

import './yucore-intro-demo.css'

const scenes = [
  {
    id: 'api',
    title: 'API',
    caption: 'One request, routed to the right model',
    icon: Route,
  },
  {
    id: 'image',
    title: 'Image',
    caption: 'From a reference to a finished image',
    icon: ImagePlus,
  },
  {
    id: 'video',
    title: 'Video',
    caption: 'From one frame to a moving scene',
    icon: Clapperboard,
  },
] as const

const routeSteps = [
  { label: 'API key', icon: KeyRound },
  { label: 'Model', icon: Layers3 },
  { label: 'Usage', icon: Activity },
] as const

const landscape = '/yucore/jade-horizon-mist.webp'

export function YucoreCommandCenter(props: { active: boolean }) {
  const { t } = useTranslation()
  const effects = useVisualEffects()
  const demoRef = useRef<HTMLDivElement>(null)
  const [sceneIndex, setSceneIndex] = useState(0)
  const [inView, setInView] = useState(false)
  const [visibleTab, setVisibleTab] = useState(true)
  const [paused, setPaused] = useState(false)
  const [choosingScene, setChoosingScene] = useState(false)
  const scene = scenes[sceneIndex]
  const motionEnabled = effects.quality !== 'reduced'
  const isPlaying =
    props.active && motionEnabled && inView && visibleTab && !paused
  const autoAdvance = isPlaying && !choosingScene

  useEffect(() => {
    const updateVisibility = () => setVisibleTab(!document.hidden)
    updateVisibility()
    document.addEventListener('visibilitychange', updateVisibility)
    return () =>
      document.removeEventListener('visibilitychange', updateVisibility)
  }, [])

  useEffect(() => {
    const demo = demoRef.current
    if (!demo) return
    const observer = new IntersectionObserver(
      ([entry]) => setInView(entry.isIntersecting),
      { threshold: 0.25 }
    )
    observer.observe(demo)
    return () => observer.disconnect()
  }, [])

  useEffect(() => {
    if (!autoAdvance) return
    const timer = window.setTimeout(
      () => setSceneIndex((index) => (index + 1) % scenes.length),
      7600
    )
    return () => window.clearTimeout(timer)
  }, [autoAdvance, sceneIndex])

  return (
    <div
      ref={demoRef}
      className='yucore-intro-demo min-w-0 overflow-hidden rounded-2xl'
      data-playing={isPlaying}
    >
      <div
        className='yucore-demo-toolbar'
        role='group'
        aria-label={t('Capability demo')}
      >
        <div
          className='yucore-ink-tabs grid min-w-0 flex-1 grid-cols-3'
          data-layout='row'
          data-active-index={sceneIndex}
          onFocus={() => setChoosingScene(true)}
          onBlur={(event) => {
            if (!event.currentTarget.contains(event.relatedTarget)) {
              setChoosingScene(false)
            }
          }}
        >
          <span className='yucore-ink-tab-wash' aria-hidden='true' />
          {scenes.map((item, index) => (
            <button
              key={item.id}
              type='button'
              aria-pressed={index === sceneIndex}
              className='yucore-showcase-tab flex min-h-11 min-w-0 items-center justify-center gap-1.5 px-1.5 text-xs font-medium sm:text-sm'
              onClick={() => setSceneIndex(index)}
            >
              <item.icon className='size-4 shrink-0' aria-hidden='true' />
              {t(item.title)}
            </button>
          ))}
        </div>
        <button
          type='button'
          className='yucore-demo-play'
          aria-label={
            paused || !motionEnabled ? t('Play demo') : t('Pause demo')
          }
          disabled={!motionEnabled}
          onClick={() => setPaused((value) => !value)}
        >
          {paused || !motionEnabled ? (
            <Play size={16} aria-hidden='true' />
          ) : (
            <Pause size={16} aria-hidden='true' />
          )}
        </button>
      </div>
      <div className='yucore-demo-stage' data-scene={scene.id} key={scene.id}>
        {scene.id === 'api' ? (
          <div className='yucore-demo-route' aria-hidden='true'>
            <div className='yucore-demo-route-track'>
              <i />
            </div>
            {routeSteps.map((step, index) => (
              <div
                className='yucore-demo-station'
                data-step={index}
                key={step.label}
              >
                <span>
                  <step.icon aria-hidden='true' />
                </span>
                <span>{t(step.label)}</span>
              </div>
            ))}
          </div>
        ) : (
          <div
            className='yucore-demo-media'
            data-media={scene.id}
            aria-hidden='true'
          >
            <div className='yucore-demo-frame'>
              <img
                src={landscape}
                alt=''
                width={1672}
                height={941}
                draggable={false}
              />
            </div>
            {scene.id === 'image' ? (
              <div className='yucore-demo-reference'>
                <img
                  src={landscape}
                  alt=''
                  width={1672}
                  height={941}
                  draggable={false}
                />
                <ArrowRight size={16} />
              </div>
            ) : (
              <div
                className='yucore-demo-timeline'
                style={
                  { '--demo-landscape': `url("${landscape}")` } as CSSProperties
                }
              >
                {[0, 1, 2, 3, 4].map((frame) => (
                  <span key={frame} data-frame={frame} />
                ))}
                <i />
              </div>
            )}
          </div>
        )}
      </div>
      <p
        className='yucore-demo-caption'
        aria-live={autoAdvance ? 'off' : 'polite'}
      >
        {t(scene.caption)}
      </p>
    </div>
  )
}
