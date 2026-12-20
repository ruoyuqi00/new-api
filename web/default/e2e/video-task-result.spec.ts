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

const taskID = 'task_video_history_test'
const contentURL = `/v1/videos/${taskID}/content`
const clip = Buffer.from('GkXfo59ChoEBQveBAULygQRC84EIQoKEd2VibUKHgQJChYECGFOAZwEAAAAAAAKqEU2bdLtNu4tTq4QVSalmU6yB5U27jFOrhBZUrmtTrIIBHE27jFOrhBJUw2dTrIIBXE27jFOrhBxTu2tTrIIClOwBAAAAAAAAnAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAABVJqWayKtexgw9CQE2AjUxhdmY1OC4yOS4xMDBXQY1MYXZmNTguMjkuMTAwRImIQHkAAAAAAAAWVK5ru64BAAAAAAAAMteBAXPFgQGcgQAitZyDdW5khoVWX1ZQOIOBASPjg4QF9eEA4AEAAAAAAAAGsIEguoEgElTDZ0C/c3MBAAAAAAAALmPAAQAAAAAAAABnyAEAAAAAAAAaRaOHRU5DT0RFUkSHjUxhdmY1OC4yOS4xMDBzcwEAAAAAAAA5Y8ABAAAAAAAABGPFgQFnyAEAAAAAAAAhRaOHRU5DT0RFUkSHlExhdmM1OC41NC4xMDAgbGlidnB4c3MBAAAAAAAAOmPAAQAAAAAAAARjxYEBZ8gBAAAAAAAAIkWjiERVUkFUSU9ORIeUMDA6MDA6MDAuNDAwMDAwMDAwAAAfQ7Z17ueBAKOkgQAAgDACAJ0BKiAAIAAARwiFhYiFhIgCAgAHkPPJwP7/q1CAo5WBAGQAsQEAARAQABgAGFgv9AAIcACjlYEAyACxAQABEBAAGAAYWC/0AAhwAKOVgQEsALEBAAEQEAAYABhYL/QACHAAHFO7a5G7j7OBALeK94EB8YICIfCBAw==', 'base64')

for (const role of [1, 10]) {
  test(`completed video shows the real charge and downloads with dashboard auth (role ${role})`, async ({ page }) => {
    const user = { id: 42, username: 'video-owner', role, group: 'default' }
    let mediaRequests = 0
    await page.addInitScript(() => {
      localStorage.setItem('i18nextLng', 'en')
      localStorage.setItem('setup_status_checked', 'true')
    })
    await page.route('**/api/**', async (route) => {
      const path = new URL(route.request().url()).pathname
      let data: unknown = []
      if (path === '/api/user/auth/refresh') {
        data = {
          access_token: 'test-dashboard-token', token_type: 'Bearer',
          access_expires_at: 4102444800, user,
          session: { sid: 'video-test', current: true, expires_at: 4102444800, login_method: 'password', ip: '127.0.0.1', user_agent: 'Playwright', created_at: 1796915836, last_active_at: 1796915959 },
        }
      } else if (path === '/api/status') {
        data = { system_name: 'YuAPI', quota_per_unit: 500000, quota_display_type: 'USD', usd_exchange_rate: 1 }
      } else if (path === '/api/user/self') data = user
      else if (path === '/api/notice') data = ''
      else if (path === '/api/task' || path === '/api/task/' || path === '/api/task/self') {
        data = {
          total: 1,
          items: [{
            id: 1, task_id: taskID, action: 'generate', platform: '55',
            user_id: user.id, username: user.username, status: 'SUCCESS', progress: '100%',
            submit_time: 1796915836, finish_time: 1796915959, quota: 594000,
            result_url: contentURL,
            video: {
              model: 'gemini-omni-1.2-flash', parameters: { duration: 13, resolution: '1080p' },
              billing: { state: 'settled', final_quota: 594000, reserved_quota: 594000 },
            },
          }],
        }
      }
      await route.fulfill({ json: { success: true, data } })
    })
    await page.route(`**${contentURL}`, async (route) => {
      mediaRequests++
      if (route.request().headers().authorization !== 'Bearer test-dashboard-token') {
        await route.fulfill({ status: 401 })
        return
      }
      await route.fulfill({ contentType: 'video/webm', body: clip })
    })

    await page.goto('/usage-logs/task')
    await expect(page.getByText(/1\.188/).first()).toBeVisible()
    expect(mediaRequests).toBe(0)
    await page.getByRole('button', { name: 'View result' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByText('Final charge')).toBeVisible()
    await expect(dialog.getByText('100%')).toBeVisible()
    await expect(dialog.getByText('1080p')).toBeVisible()
    const player = dialog.locator('video')
    await expect.poll(() => player.evaluate((node: HTMLVideoElement) => node.readyState)).toBeGreaterThanOrEqual(2)
    const downloadEvent = page.waitForEvent('download')
    await dialog.getByRole('link', { name: 'Download' }).click()
    const download = await downloadEvent
    expect(download.suggestedFilename()).toBe(`${taskID}.webm`)
    expect(await download.failure()).toBeNull()
    expect(mediaRequests).toBe(1)
  })
}



