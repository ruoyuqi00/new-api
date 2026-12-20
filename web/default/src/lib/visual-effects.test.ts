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
import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  createVisualEffectsRuntime,
  type VisualEffectsHost,
} from './visual-effects'

function fixture(backend: VisualEffectsHost['graphicsBackend'] = 'hardware') {
  let time = 0
  let nextFrame = 0
  let visible = true
  let reduced = false
  let stored: string | null = null
  let visibility: (() => void) | undefined
  let motion: (() => void) | undefined
  let storageChanged: (() => void) | undefined
  const frames = new Map<number, FrameRequestCallback>()
  const host: VisualEffectsHost = {
    graphicsBackend: backend,
    now: () => time,
    readPreference: () => stored,
    writePreference: (value) => {
      stored = value
    },
    isVisible: () => visible,
    isReducedMotion: () => reduced,
    setDocumentQuality: () => {},
    requestAnimationFrame: (callback) => {
      frames.set(++nextFrame, callback)
      return nextFrame
    },
    cancelAnimationFrame: (id) => {
      frames.delete(id)
    },
    subscribeVisibility: (listener) => {
      visibility = listener
      return () => {
        visibility = undefined
      }
    },
    subscribeReducedMotion: (listener) => {
      motion = listener
      return () => {
        motion = undefined
      }
    },
    subscribeStorage: (listener) => {
      storageChanged = listener
      return () => {
        storageChanged = undefined
      }
    },
  }
  return {
    host,
    frames,
    get stored() {
      return stored
    },
    step(interval: number, count: number) {
      for (let index = 0; index < count; index++) {
        time += interval
        const callbacks = [...frames.values()]
        frames.clear()
        callbacks.forEach((callback) => callback(time))
      }
    },
    setVisible(value: boolean) {
      visible = value
      visibility?.()
    },
    setReduced(value: boolean) {
      reduced = value
      motion?.()
    },
    setStored(value: string) {
      stored = value
      storageChanged?.()
    },
  }
}

test('CSS motion can run without WebGL and slows down when software rendering struggles', () => {
  for (const backend of ['software', 'unavailable'] as const) {
    const setup = fixture(backend)
    const runtime = createVisualEffectsRuntime(setup.host)
    assert.equal(runtime.getSnapshot().quality, 'balanced')
    assert.equal(runtime.getSnapshot().dynamicGraphics, false)
    setup.step(100, 44)
    assert.equal(runtime.getSnapshot().quality, 'reduced')
    assert.equal(setup.frames.size, 0)
    runtime.setPreference('full')
    assert.equal(runtime.getSnapshot().quality, 'balanced')
    assert.equal(runtime.getSnapshot().dynamicGraphics, false)
    runtime.dispose()
  }
  const runtime = createVisualEffectsRuntime(fixture().host)
  assert.equal(runtime.getSnapshot().quality, 'full')
  assert.equal(runtime.getSnapshot().dynamicGraphics, true)
  runtime.dispose()
})

test('auto lowers quality only after sustained visible slow windows, and never oscillates back up', () => {
  const setup = fixture()
  const runtime = createVisualEffectsRuntime(setup.host)
  setup.step(16, 120)
  assert.equal(runtime.getSnapshot().quality, 'full')
  setup.step(200, 1)
  setup.step(16, 120)
  assert.equal(runtime.getSnapshot().quality, 'full')
  setup.step(100, 34)
  assert.equal(runtime.getSnapshot().quality, 'balanced')
  setup.step(100, 34)
  assert.equal(runtime.getSnapshot().quality, 'reduced')
  assert.equal(setup.frames.size, 0)
  runtime.dispose()
})

test('hidden tabs own no frame and their long idle gap is excluded after resuming', () => {
  const setup = fixture()
  const runtime = createVisualEffectsRuntime(setup.host)
  setup.step(16, 100)
  setup.setVisible(false)
  assert.equal(setup.frames.size, 0)
  setup.step(30000, 1)
  setup.setVisible(true)
  assert.equal(setup.frames.size, 1)
  setup.step(16, 120)
  assert.equal(runtime.getSnapshot().quality, 'full')
  runtime.dispose()
  assert.equal(setup.frames.size, 0)
})

test('manual smooth/full changes persist, update subscribers once, and avoid per-frame React updates', () => {
  const setup = fixture()
  const runtime = createVisualEffectsRuntime(setup.host)
  let changes = 0
  const unsubscribe = runtime.subscribe(() => changes++)
  const original = runtime.getSnapshot()
  setup.step(16, 200)
  assert.strictEqual(runtime.getSnapshot(), original)
  assert.equal(changes, 0)
  runtime.setPreference('smooth')
  assert.equal(runtime.getSnapshot().quality, 'reduced')
  assert.equal(setup.stored, 'smooth')
  assert.equal(setup.frames.size, 0)
  runtime.setPreference('full')
  setup.step(100, 100)
  assert.equal(runtime.getSnapshot().quality, 'full')
  assert.equal(changes, 2)
  const reloaded = createVisualEffectsRuntime(setup.host)
  assert.equal(reloaded.getSnapshot().preference, 'full')
  reloaded.dispose()
  unsubscribe()
  runtime.dispose()
})

test('system reduced motion and cross-tab preference changes update the same document-wide policy', () => {
  const setup = fixture()
  const runtime = createVisualEffectsRuntime(setup.host)
  setup.setReduced(true)
  assert.equal(runtime.getSnapshot().quality, 'reduced')
  assert.equal(runtime.getSnapshot().dynamicGraphics, false)
  setup.setReduced(false)
  assert.equal(runtime.getSnapshot().quality, 'full')
  setup.setStored('smooth')
  assert.equal(runtime.getSnapshot().preference, 'smooth')
  assert.equal(runtime.getSnapshot().quality, 'reduced')
  runtime.dispose()
})

test('blocked storage falls back to auto and still allows a session preference', () => {
  const setup = fixture('unknown')
  setup.host.readPreference = () => {
    throw new Error('storage blocked')
  }
  setup.host.writePreference = () => {
    throw new Error('storage blocked')
  }
  const runtime = createVisualEffectsRuntime(setup.host)
  assert.equal(runtime.getSnapshot().preference, 'auto')
  assert.equal(runtime.getSnapshot().quality, 'balanced')
  runtime.setPreference('smooth')
  assert.equal(runtime.getSnapshot().quality, 'reduced')
  runtime.dispose()
})
