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
import { ArrowDown, Pause, Play } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useTheme } from '@/context/theme-provider'
import { useVisualEffects } from '@/hooks/use-visual-effects'

import { yucoreStudioPreviewImage } from '../data/content'
import { YucoreInkRoute } from './yucore-ink-route'

const scenes = [
  {
    id: 'api',
    title: 'API routing',
    caption: 'One request, routed to the right model',
  },
  {
    id: 'image',
    title: 'Image generation',
    caption: 'From a reference to a finished image',
  },
  {
    id: 'video',
    title: 'Video generation',
    caption: 'From one frame to a moving scene',
  },
] as const

const mediaScenes = {
  image: { src: '/static/yucore-brand/jade-horizon.webp', width: 1672, height: 941 },
  video: yucoreStudioPreviewImage,
}

export function YucoreCommandCenter(props: { active: boolean }) {
  const { t } = useTranslation()
  const { resolvedTheme } = useTheme()
  const landscape =
    resolvedTheme === 'dark'
      ? 'ink-river-landscape-dark'
      : 'ink-river-landscape'
  const effects = useVisualEffects()
  const stageRef = useRef<HTMLDivElement>(null)
  const [sceneIndex, setSceneIndex] = useState(0)
  const [inView, setInView] = useState(false)
  const [visibleTab, setVisibleTab] = useState(true)
  const [paused, setPaused] = useState(false)
  const [loadedMedia, setLoadedMedia] = useState({ image: false, video: false })
  const scene = scenes[sceneIndex]
  const media = scene.id === 'api' ? null : mediaScenes[scene.id]
  const motionEnabled = effects.quality !== 'reduced'
  const isPlaying =
    props.active && motionEnabled && inView && visibleTab && !paused

  useEffect(() => {
    const updateVisibility = () => setVisibleTab(!document.hidden)
    updateVisibility()
    document.addEventListener('visibilitychange', updateVisibility)
    return () =>
      document.removeEventListener('visibilitychange', updateVisibility)
  }, [])

  useEffect(() => {
    const stage = stageRef.current
    if (!stage) return
    const observer = new IntersectionObserver(
      ([entry]) => setInView(entry.isIntersecting),
      { threshold: 0.18 }
    )
    observer.observe(stage)
    return () => observer.disconnect()
  }, [])

  return (
    <>
      <div
        className='yucore-paper-stage'
        ref={stageRef}
        data-scene={scene.id}
        data-playing={isPlaying}
        aria-hidden='true'
      >
        <picture className='yucore-paper-landscape'>
          <source
            srcSet={`/static/yucore-brand/${landscape}-small.webp`}
            media='(max-width: 720px)'
          />
          <img
            src={`/static/yucore-brand/${landscape}.webp`}
            width={1280}
            height={780}
            alt=''
            decoding='async'
            fetchPriority='high'
          />
        </picture>
        {scene.id === 'api' ? (
          <YucoreInkRoute animated={motionEnabled} playing={isPlaying} />
        ) : (
          media && (
            <div
              key={scene.id}
              className='yucore-paper-media'
              data-medium={scene.id}
              data-ready={loadedMedia[scene.id]}
            >
              <img
                className='yucore-paper-media-picture'
                src={media.src}
                alt=''
                width={media.width}
                height={media.height}
                decoding='async'
                onLoad={() => {
                  setLoadedMedia((loaded) => ({ ...loaded, [scene.id]: true }))
                }}
              />
              {scene.id === 'image' ? (
                <>
                  <img
                    className='yucore-paper-media-ink'
                    src={media.src}
                    alt=''
                    width={media.width}
                    height={media.height}
                    decoding='async'
                  />
                  <i className='yucore-paper-media-sweep' />
                </>
              ) : (
                <div className='yucore-paper-media-timeline'>
                  <span />
                  <span />
                  <span />
                  <span />
                  <i />
                </div>
              )}
            </div>
          )
        )}
      </div>
      <div
        className='yucore-paper-controls'
        role='group'
        aria-label={t('Capability demo')}
      >
        <div className='yucore-paper-scenes'>
          {scenes.map((item, index) => (
            <button
              key={item.id}
              type='button'
              aria-pressed={index === sceneIndex}
              onClick={() => setSceneIndex(index)}
            >
              {t(item.title)}
            </button>
          ))}
        </div>
        <p className='sr-only' aria-live='polite'>
          {t(scene.caption)}
        </p>
        <a
          href='#yucore-home-details'
          className='yucore-paper-down'
          aria-label={t('Scroll to enter')}
        >
          <ArrowDown size={16} aria-hidden='true' />
        </a>
        {motionEnabled && (
          <button
            type='button'
            className='yucore-paper-play'
            aria-label={paused ? t('Play demo') : t('Pause demo')}
            onClick={() => setPaused((value) => !value)}
          >
            {paused ? (
              <Play size={15} aria-hidden='true' />
            ) : (
              <Pause size={15} aria-hidden='true' />
            )}
          </button>
        )}
      </div>
    </>
  )
}
