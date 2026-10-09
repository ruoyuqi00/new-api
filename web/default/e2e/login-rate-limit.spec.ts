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

test('a rate-limited login explains the wait and can succeed on retry', async ({
  page,
}, testInfo) => {
  let limited = true
  const user = { id: 1, username: 'test-reader', role: 1, group: 'default' }
  await page.addInitScript(() => {
    localStorage.setItem('i18nextLng', 'en')
    localStorage.setItem('setup_status_checked', 'true')
    document.cookie = 'vite-ui-theme=light; path=/'
  })
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/user/auth/refresh') {
      await route.fulfill({
        status: 401,
        contentType: 'application/json',
        body: JSON.stringify({ success: false, code: 'AUTH_UNAUTHORIZED' }),
      })
      return
    }
    if (path === '/api/user/login' && limited) {
      await route.fulfill({
        status: 429,
        contentType: 'application/json',
        headers: { 'Retry-After': '37' },
        body: JSON.stringify({
          success: false,
          code: 'RATE_LIMITED',
          retry_after: 37,
        }),
      })
      return
    }
    let data: unknown = {}
    if (path === '/api/status') {
      data = {
        system_name: 'YuAPI',
        password_login: true,
        password_register: true,
        announcements_enabled: false,
      }
    } else if (path === '/api/user/login') {
      data = {
        user,
        access_token: 'local-reader-access',
        token_type: 'Bearer',
        access_expires_at: 4102444800,
        session: {
          sid: 'local-reader-session',
          current: true,
          login_method: 'password',
          ip: '127.0.0.1',
          user_agent: 'Playwright',
          created_at: 1791526432,
          last_active_at: 1791526432,
          expires_at: 4102444800,
        },
      }
    } else if (path === '/api/user/self') data = user
    else if (path === '/api/notice') data = ''
    else if (path === '/api/quality-monitor/options') {
      data = { models: [], groups: [] }
    } else if (path === '/api/quality-monitor/results') {
      data = { items: [], total: 0 }
    }
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, data }),
    })
  })
  await page.goto('/sign-in?redirect=%2Fquality-monitor')
  await page
    .getByRole('textbox', { name: 'Username or Email', exact: true })
    .fill('test-reader')
  await page
    .getByLabel('Password', { exact: true })
    .fill('LocalReader-Only!2026')
  const submit = page.getByRole('button', { name: 'Sign in', exact: true })
  await submit.click()
  await expect(
    page.getByText('Too many requests. Please try again in about 37 seconds.', {
      exact: true,
    })
  ).toBeVisible()
  await expect(
    page.getByText('Request failed with status code 429', { exact: true })
  ).toHaveCount(0)
  await expect(submit).toBeEnabled()
  await expect(
    page.getByRole('textbox', { name: 'Username or Email', exact: true })
  ).toHaveValue('test-reader')
  await page.screenshot({
    path: testInfo.outputPath('login-wait.png'),
    fullPage: true,
  })
  limited = false
  await submit.click()
  await expect(page).toHaveURL(/\/quality-monitor$/)
  await expect(
    page.getByText('No probe results yet', { exact: true })
  ).toBeVisible()
})
