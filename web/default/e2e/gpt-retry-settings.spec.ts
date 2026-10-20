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

for (const theme of ['light', 'dark']) {
  test(`GPT retry settings preserve limits and save independently in ${theme} mode`, async ({
    page,
  }, testInfo) => {
    const options: Record<string, string> = { RetryTimes: '3' }
    const updates: Array<{ key: string; value: number }> = []
    const user = {
      id: 1,
      username: 'retry-preview',
      role: 100,
      group: 'default',
    }
    await page.addInitScript((selectedTheme) => {
      localStorage.setItem('i18nextLng', 'zh')
      localStorage.setItem('setup_status_checked', 'true')
      document.cookie = `vite-ui-theme=${selectedTheme}; path=/`
    }, theme)
    await page.route('**/api/**', async (route) => {
      const path = new URL(route.request().url()).pathname
      let data: unknown = {}
      if (path === '/api/user/auth/refresh') {
        data = {
          access_token: 'local-retry-settings-only',
          token_type: 'Bearer',
          access_expires_at: 4_102_444_800,
          user,
          session: {
            sid: 'retry-settings-test',
            current: true,
            login_method: 'password',
            ip: '127.0.0.1',
            user_agent: 'Playwright',
            created_at: 1_791_676_800,
            last_active_at: 1_791_676_800,
            expires_at: 4_102_444_800,
          },
        }
      } else if (path === '/api/user/self') {
        data = user
      } else if (path === '/api/status') {
        data = { system_name: 'YuAPI', announcements_enabled: false }
      } else if (path === '/api/notice') {
        data = ''
      } else if (path === '/api/option/') {
        if (route.request().method() === 'PUT') {
          const update = route.request().postDataJSON() as {
            key: string
            value: number
          }
          updates.push(update)
          options[update.key] = String(update.value)
        }
        data = Object.entries(options).map(([key, value]) => ({ key, value }))
      }
      await route.fulfill({ json: { success: true, data, message: '' } })
    })

    await page.goto('/system-settings/models/routing-reliability')
    const limit = page.getByRole('spinbutton', {
      name: 'GPT 重试次数',
      exact: true,
    })
    const retryWindow = page.getByRole('spinbutton', {
      name: 'GPT 重试窗口（秒）',
      exact: true,
    })
    await expect(limit).toHaveValue('5')
    await expect(retryWindow).toHaveValue('120')
    await limit.scrollIntoViewIfNeeded()
    await expect(limit).toBeInViewport()
    await expect(retryWindow).toBeVisible()
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth
      )
    ).toBe(true)
    await page.screenshot({
      path: testInfo.outputPath(`gpt-retry-${theme}.png`),
      fullPage: true,
      animations: 'disabled',
    })

    await limit.fill('0')
    await retryWindow.fill('90')
    await page.getByRole('button', { name: '保存更改', exact: true }).click()
    await expect.poll(() => updates.length).toBe(2)
    expect(updates).toEqual([
      { key: 'gpt_retry_setting.max_retries', value: 0 },
      { key: 'gpt_retry_setting.retry_window_seconds', value: 90 },
    ])
    await page.reload()
    await expect(limit).toHaveValue('0')
    await expect(retryWindow).toHaveValue('90')
    await retryWindow.fill('0')
    await page.getByRole('button', { name: '保存更改', exact: true }).click()
    await expect(retryWindow).toHaveAttribute('aria-invalid', 'true')
    expect(updates).toHaveLength(2)
  })
}
