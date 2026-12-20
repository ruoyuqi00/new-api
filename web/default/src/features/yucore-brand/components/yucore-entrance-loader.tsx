import { ArrowRight } from 'lucide-react'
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
  type CSSProperties,
  useCallback,
  useEffect,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

import './yucore-door.css'

interface YucoreEntranceLoaderProps {
  className?: string
  durationMs?: number
  onOpen?: () => void
  onComplete?: () => void
}

export const YUCORE_BOOT_LOADER_DURATION_MS = 760
const AUTO_OPEN_DELAY_MS = 2200

export function YucoreEntranceLoader(props: YucoreEntranceLoaderProps) {
  const { t } = useTranslation()
  const dialogRef = useRef<HTMLDialogElement>(null)
  const openRef = useRef(false)
  const callbacks = useRef(props)
  callbacks.current = props
  const [opening, setOpening] = useState(false)
  const [mounted, setMounted] = useState(true)
  const [duration, setDuration] = useState(YUCORE_BOOT_LOADER_DURATION_MS)

  const openDoor = useCallback(() => {
    if (openRef.current) return
    openRef.current = true
    const reduceMotion =
      window.matchMedia('(prefers-reduced-motion: reduce)').matches ||
      document.documentElement.dataset.yucoreEffects === 'reduced'
    setDuration(
      reduceMotion
        ? 100
        : (callbacks.current.durationMs ?? YUCORE_BOOT_LOADER_DURATION_MS)
    )
    setOpening(true)
    callbacks.current.onOpen?.()
  }, [])

  useEffect(() => {
    const dialog = dialogRef.current
    if (!dialog) return
    dialog.showModal()
    const autoOpen = window.setTimeout(openDoor, AUTO_OPEN_DELAY_MS)
    return () => {
      window.clearTimeout(autoOpen)
      if (dialog.open) dialog.close()
    }
  }, [openDoor])

  useEffect(() => {
    if (!opening) return
    const timer = window.setTimeout(() => {
      dialogRef.current?.close()
      setMounted(false)
      callbacks.current.onComplete?.()
    }, duration + 40)
    return () => window.clearTimeout(timer)
  }, [opening, duration])

  if (!mounted) return null

  return (
    <dialog
      ref={dialogRef}
      className={cn('yucore-door', props.className)}
      aria-label={t('Open the YuCore door')}
      data-opening={opening}
      style={{ '--door-duration': `${duration}ms` } as CSSProperties}
      onCancel={(event) => {
        event.preventDefault()
        openDoor()
      }}
    >
      <button
        type='button'
        className='yucore-door-trigger'
        aria-label={t('Open the YuCore door')}
        disabled={opening}
        onClick={openDoor}
      >
        <span className='yucore-door-light' aria-hidden='true'>
          <span className='yucore-door-light-core' />
        </span>
        <span className='yucore-door-backdrop' aria-hidden='true'>
          <img src='/yucore/jade-horizon.webp' alt='' />
        </span>
        <span
          className='yucore-door-leaf yucore-door-leaf-left'
          aria-hidden='true'
        >
          <span className='yucore-door-frame' />
          <span className='yucore-door-handle' />
        </span>
        <span
          className='yucore-door-leaf yucore-door-leaf-right'
          aria-hidden='true'
        >
          <span className='yucore-door-frame' />
          <span className='yucore-door-handle' />
        </span>
        <span className='yucore-door-seam' aria-hidden='true' />
        <span className='yucore-door-prompt'>
          <span className='yucore-door-wordmark'>YuCore</span>
          <span className='yucore-door-status'>
            <span className='yucore-door-status-dot' />
            {t('Core station ready')}
          </span>
          <span className='yucore-door-action'>
            {t('Open the YuCore door')}
            <ArrowRight size={16} aria-hidden='true' />
          </span>
        </span>
      </button>
    </dialog>
  )
}
