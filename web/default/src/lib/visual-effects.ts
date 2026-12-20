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
  readYucoreGraphicsBackend,
  type YucoreGraphicsBackend,
  type YucoreMotionProfile,
} from '@/features/yucore-brand/components/yucore-motion-performance'

export type VisualEffectsPreference = 'auto' | 'full' | 'smooth'
export type VisualEffectsSnapshot = Readonly<{
  preference: VisualEffectsPreference
  quality: YucoreMotionProfile
  dynamicGraphics: boolean
}>
export type VisualEffectsHost = {
  graphicsBackend: YucoreGraphicsBackend
  now: () => number
  readPreference: () => string | null
  writePreference: (preference: string) => void
  isVisible: () => boolean
  isReducedMotion: () => boolean
  setDocumentQuality: (quality: YucoreMotionProfile) => void
  requestAnimationFrame: (callback: FrameRequestCallback) => number
  cancelAnimationFrame: (id: number) => void
  subscribeVisibility: (listener: () => void) => () => void
  subscribeReducedMotion: (listener: () => void) => () => void
  subscribeStorage: (listener: () => void) => () => void
}

export function createVisualEffectsRuntime(host: VisualEffectsHost) {
  const listeners = new Set<() => void>()
  const graphicsAvailable =
    host.graphicsBackend === 'hardware' || host.graphicsBackend === 'unknown'
  const initialQuality =
    host.graphicsBackend === 'hardware' ? 'full' : 'balanced'
  let autoQuality: YucoreMotionProfile = initialQuality
  let preference: VisualEffectsPreference = 'auto'
  let snapshot: VisualEffectsSnapshot
  let frame = 0
  let disposed = false
  let lastTimestamp = 0
  let ignoreUntil = host.now() + 1000
  let windowDuration = 0
  let frameCount = 0
  let slowDuration = 0
  let slowWindows = 0

  const readPreference = () => {
    try {
      const stored = host.readPreference()
      return stored === 'full' || stored === 'smooth' ? stored : 'auto'
    } catch {
      return 'auto'
    }
  }
  const publish = () => {
    let quality: YucoreMotionProfile =
      preference === 'full' && graphicsAvailable ? 'full' : autoQuality
    if (host.isReducedMotion() || preference === 'smooth') {
      quality = 'reduced'
    }
    if (snapshot?.quality === quality && snapshot.preference === preference) {
      return
    }
    snapshot = Object.freeze({
      preference,
      quality,
      dynamicGraphics: graphicsAvailable && quality !== 'reduced',
    })
    host.setDocumentQuality(quality)
    listeners.forEach((listener) => listener())
  }
  const canMonitor = () =>
    !disposed &&
    host.isVisible() &&
    preference === 'auto' &&
    snapshot.quality !== 'reduced'
  const sample: FrameRequestCallback = (timestamp) => {
    frame = 0
    if (!canMonitor()) return
    if (lastTimestamp > 0 && timestamp >= ignoreUntil) {
      const delta = timestamp - lastTimestamp
      windowDuration += delta
      frameCount += 1
      if (delta > 40) slowDuration += delta
      if (windowDuration >= 1500 && frameCount >= 5) {
        const slow =
          windowDuration / frameCount > 40 ||
          slowDuration / windowDuration > 0.5
        slowWindows = slow ? slowWindows + 1 : 0
        windowDuration = 0
        frameCount = 0
        slowDuration = 0
        if (slowWindows >= 2) {
          autoQuality = autoQuality === 'full' ? 'balanced' : 'reduced'
          slowWindows = 0
          publish()
        }
      }
    }
    lastTimestamp = timestamp
    if (canMonitor()) frame = host.requestAnimationFrame(sample)
  }
  const syncMonitoring = () => {
    if (frame) host.cancelAnimationFrame(frame)
    frame = 0
    lastTimestamp = 0
    windowDuration = 0
    frameCount = 0
    slowDuration = 0
    slowWindows = 0
    ignoreUntil = host.now() + 1000
    if (canMonitor()) frame = host.requestAnimationFrame(sample)
  }
  preference = readPreference()
  publish()
  const cleanups = [
    host.subscribeVisibility(syncMonitoring),
    host.subscribeReducedMotion(() => {
      publish()
      syncMonitoring()
    }),
    host.subscribeStorage(() => {
      preference = readPreference()
      autoQuality = initialQuality
      publish()
      syncMonitoring()
    }),
  ]
  syncMonitoring()
  return {
    getSnapshot: () => snapshot,
    subscribe(listener: () => void) {
      listeners.add(listener)
      return () => {
        listeners.delete(listener)
      }
    },
    setPreference(value: VisualEffectsPreference) {
      preference = value
      autoQuality = initialQuality
      try {
        host.writePreference(value)
      } catch {
        /* Private browsing can reject persistence; the session choice still applies. */
      }
      publish()
      syncMonitoring()
    },
    dispose() {
      disposed = true
      if (frame) host.cancelAnimationFrame(frame)
      frame = 0
      cleanups.forEach((cleanup) => cleanup())
      listeners.clear()
    },
  }
}

export const VISUAL_EFFECTS_STORAGE_KEY = 'yucore:visual-effects:v1'
export const DEFAULT_VISUAL_EFFECTS: VisualEffectsSnapshot = Object.freeze({
  preference: 'auto',
  quality: 'full',
  dynamicGraphics: true,
})
let runtime: ReturnType<typeof createVisualEffectsRuntime> | undefined

export function initializeVisualEffects() {
  if (runtime || typeof window === 'undefined') return runtime
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)')
  runtime = createVisualEffectsRuntime({
    graphicsBackend: readYucoreGraphicsBackend(),
    now: () => window.performance.now(),
    readPreference: () =>
      window.localStorage.getItem(VISUAL_EFFECTS_STORAGE_KEY),
    writePreference: (preference) =>
      window.localStorage.setItem(VISUAL_EFFECTS_STORAGE_KEY, preference),
    isVisible: () => !document.hidden,
    isReducedMotion: () => reducedMotion.matches,
    setDocumentQuality: (quality) => {
      document.documentElement.dataset.yucoreEffects = quality
    },
    requestAnimationFrame: (callback) => window.requestAnimationFrame(callback),
    cancelAnimationFrame: (id) => window.cancelAnimationFrame(id),
    subscribeVisibility: (listener) => {
      const updateVisibility = () => {
        document.documentElement.toggleAttribute(
          'data-yucore-hidden',
          document.hidden
        )
        listener()
      }
      document.documentElement.toggleAttribute(
        'data-yucore-hidden',
        document.hidden
      )
      document.addEventListener('visibilitychange', updateVisibility)
      return () =>
        document.removeEventListener('visibilitychange', updateVisibility)
    },
    subscribeReducedMotion: (listener) => {
      reducedMotion.addEventListener('change', listener)
      return () => reducedMotion.removeEventListener('change', listener)
    },
    subscribeStorage: (listener) => {
      const changed = (event: StorageEvent) => {
        if (event.key === VISUAL_EFFECTS_STORAGE_KEY || event.key === null) {
          listener()
        }
      }
      window.addEventListener('storage', changed)
      return () => window.removeEventListener('storage', changed)
    },
  })
  return runtime
}

export function getVisualEffectsSnapshot() {
  return initializeVisualEffects()?.getSnapshot() ?? DEFAULT_VISUAL_EFFECTS
}
export function subscribeVisualEffects(listener: () => void) {
  return initializeVisualEffects()?.subscribe(listener) ?? (() => {})
}
export function setVisualEffectsPreference(value: VisualEffectsPreference) {
  initializeVisualEffects()?.setPreference(value)
}
