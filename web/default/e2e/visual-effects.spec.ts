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
import { expect, test } from '@playwright/test'

test.use({ launchOptions: { args: ['--enable-unsafe-swiftshader'] } })

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('newapi:default:cache-version', 'default-v2')
    localStorage.setItem('i18nextLng', 'en')
    localStorage.setItem('setup_status_checked', 'true')
  })
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/user/auth/refresh') {
      await route.fulfill({ status: 401, json: { success: false } })
      return
    }
    if (path === '/api/status') {
      await route.fulfill({
        json: { success: true, data: { system_name: 'YUAPI' } },
      })
      return
    }
    await route.fulfill({ json: { success: true, data: '' } })
  })
})

test.describe('unavailable graphics', () => {
  test('starts static, remembers smooth mode and preserves the sign-in draft', async ({
    page,
  }) => {
    await page.addInitScript(() => {
      const original = HTMLCanvasElement.prototype.getContext
      HTMLCanvasElement.prototype.getContext = function (
        this: HTMLCanvasElement,
        type: string,
        ...args: unknown[]
      ) {
        if (type === 'webgl' || type === 'webgl2') return null
        return Reflect.apply(original, this, [type, ...args])
      } as typeof original
    })
    await page.goto('/sign-in')
    await expect(page.locator('html')).toHaveAttribute(
      'data-yucore-effects',
      'reduced'
    )
    const username = page.getByRole('textbox', {
      name: 'Username or Email',
    })
    await username.fill('unfinished-sign-in')
    await page
      .getByRole('button', { name: 'Visual effects', exact: true })
      .click()
    await page.getByRole('menuitemradio', { name: /^Smooth/ }).click()
    await expect(username).toHaveValue('unfinished-sign-in')
    await expect
      .poll(() =>
        page.evaluate(() => localStorage.getItem('yucore:visual-effects:v1'))
      )
      .toBe('smooth')
    await page.reload()
    await page
      .getByRole('button', { name: 'Visual effects', exact: true })
      .click()
    await expect(
      page.getByRole('menuitemradio', { name: /^Smooth/ })
    ).toHaveAttribute('aria-checked', 'true')
    await page.keyboard.press('Escape')
    await page.goto('/')
    await expect(
      page.locator('[data-yucore-home-phase="stable"]')
    ).toBeVisible()
    await expect(
      page.locator(
        '.yucore-webgl-earth,.yucore-signal-field-webgl,.yucore-boot-canvas'
      )
    ).toHaveCount(0)
    const blurCount = await page.evaluate(
      () =>
        [...document.querySelectorAll('body *')].filter((element) => {
          const rect = element.getBoundingClientRect()
          return (
            rect.width > 0 &&
            rect.height > 0 &&
            getComputedStyle(element).backdropFilter !== 'none'
          )
        }).length
    )
    expect(blurCount).toBe(0)
  })
})

test.describe('changing a live graphics budget', () => {
  test('finishes the entrance across a privacy-limited profile change and never replays it', async ({
    page,
  }) => {
    const errors: string[] = []
    page.on('pageerror', (error) => errors.push(error.message))
    await page.addInitScript(() => {
      localStorage.setItem('yucore:visual-effects:v1', 'full')
      // Exercise real transferable canvases even when CI renders WebGL in software.
      const originalContext = HTMLCanvasElement.prototype.getContext
      HTMLCanvasElement.prototype.getContext = function (
        this: HTMLCanvasElement,
        type: string,
        options?: Record<string, unknown>
      ) {
        if (type === 'webgl' && options?.failIfMajorPerformanceCaveat) {
          options = { ...options, failIfMajorPerformanceCaveat: false }
        }
        return Reflect.apply(originalContext, this, [type, options])
      } as typeof originalContext
      const originalParameter = WebGLRenderingContext.prototype.getParameter
      WebGLRenderingContext.prototype.getParameter = function (
        parameter: number
      ) {
        if (parameter === 0x9246 || parameter === 0x1f01) return 'WebKit WebGL'
        return originalParameter.call(this, parameter)
      }
      const transfer = HTMLCanvasElement.prototype.transferControlToOffscreen
      HTMLCanvasElement.prototype.transferControlToOffscreen = function () {
        const offscreen = transfer.call(this)
        this.setAttribute('data-test-transferred', 'true')
        return offscreen
      }
    })
    await page.goto('/')
    await expect(page.locator('html')).toHaveAttribute(
      'data-yucore-effects',
      'full'
    )
    await expect(page.locator('.yucore-boot-canvas')).toHaveAttribute(
      'data-test-transferred',
      'true'
    )
    // Change preference as another browser tab would while the worker owns the canvas.
    await page.evaluate(() => {
      localStorage.setItem('yucore:visual-effects:v1', 'auto')
      window.dispatchEvent(
        new StorageEvent('storage', {
          key: 'yucore:visual-effects:v1',
          newValue: 'auto',
        })
      )
    })
    await expect(page.locator('html')).toHaveAttribute(
      'data-yucore-effects',
      'balanced'
    )
    await expect(page.locator('[data-yucore-home-phase="stable"]')).toBeVisible(
      { timeout: 15000 }
    )
    expect(errors).toEqual([])
    for (const preference of ['Smooth', 'Full']) {
      await page
        .getByRole('button', { name: 'Visual effects', exact: true })
        .click()
      await page
        .getByRole('menuitemradio', { name: new RegExp(preference) })
        .click()
      await expect(
        page.getByRole('menuitemradio', { name: new RegExp(preference) })
      ).toHaveAttribute('aria-checked', 'true')
      await page.keyboard.press('Escape')
      await expect(
        page.getByRole('menu', { name: 'Visual effects', exact: true })
      ).toBeHidden()
      await expect(page.locator('.yucore-entrance-loader')).toHaveCount(0)
    }
    expect(errors).toEqual([])
  })
})
