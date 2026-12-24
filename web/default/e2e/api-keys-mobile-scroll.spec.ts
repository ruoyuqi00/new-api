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

const apiKeys = Array.from({ length: 12 }, (_, index) => ({
  id: index + 1,
  name: `mobile-scroll-key-${String(index + 1).padStart(2, '0')}`,
  key: '************',
  status: 1,
  remain_quota: 5_000_000,
  used_quota: 0,
  unlimited_quota: false,
  expired_time: -1,
  created_time: 1_789_848_000,
  accessed_time: 0,
  group: 'default',
  cross_group_retry: false,
  model_limits_enabled: false,
  model_limits: '',
  allow_ips: '',
}))

test.beforeEach(async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 667 })
  await page.addInitScript(() => {
    localStorage.setItem('i18nextLng', 'en')
    localStorage.setItem('setup_status_checked', 'true')
  })

  await page.route('**/api/**', async (route) => {
    const requestPath = new URL(route.request().url()).pathname

    if (requestPath === '/api/user/auth/refresh') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success: true,
          data: {
            access_token: 'mobile-scroll-access-token',
            token_type: 'Bearer',
            access_expires_at: 4_102_444_800,
            user: {
              id: 1,
              username: 'mobile-scroll-user',
              role: 1,
              group: 'default',
            },
            session: {
              sid: 'mobile-scroll-session',
              current: true,
              login_method: 'password',
              ip: '127.0.0.1',
              user_agent: 'Playwright',
              created_at: 1_789_848_000,
              last_active_at: 1_789_848_000,
              expires_at: 4_102_444_800,
            },
          },
        }),
      })
      return
    }

    if (requestPath === '/api/status') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success: true,
          data: {
            system_name: 'YUAPI',
            announcements_enabled: false,
            display_in_currency: true,
            quota_display_type: 'USD',
            quota_per_unit: 500_000,
            usd_exchange_rate: 1,
          },
        }),
      })
      return
    }

    if (requestPath === '/api/notice') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ success: true, data: '' }),
      })
      return
    }

    if (requestPath === '/api/user/self/group-availability') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success: true,
          data: [
            {
              group: 'OpenAI',
              description: 'OpenAI compatible models',
              request_count: 300,
              success_count: 297,
              success_rate: 99,
              status: 'stable',
              observed_at: 1_789_848_000,
            },
            {
              group: 'Claude',
              description: 'Claude Messages models',
              request_count: 300,
              success_count: 294,
              success_rate: 98,
              status: 'stable',
              observed_at: 1_789_848_000,
            },
          ],
        }),
      })
      return
    }

    if (requestPath === '/api/token/') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success: true,
          data: {
            items: apiKeys,
            total: apiKeys.length,
            page: 1,
            page_size: 20,
          },
        }),
      })
      return
    }

    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, data: {} }),
    })
  })
})

test('scrolling from the availability monitor reaches the last API key on mobile', async ({
  page,
}, testInfo) => {
  test.skip(testInfo.project.name !== 'chromium-mobile')

  await page.goto('/keys')

  const firstKey = page.getByText('mobile-scroll-key-01', { exact: true })
  const lastKey = page.getByText('mobile-scroll-key-12', { exact: true })
  await expect(firstKey).toBeVisible()
  await expect(lastKey).not.toBeInViewport()

  await page.getByRole('heading', { name: 'Group availability' }).hover()
  await page.mouse.wheel(0, 4_000)

  await expect(lastKey).toBeInViewport()
  await expect(firstKey).not.toBeInViewport()
})

test('desktop scrolls from availability monitor to the last API key', async ({
  page,
}, testInfo) => {
  test.skip(testInfo.project.name !== 'chromium-desktop')
  await page.setViewportSize({ width: 1440, height: 960 })

  await page.goto('/keys')

  const monitorHeading = page.getByRole('heading', {
    name: 'Group availability',
  })
  const firstKey = page.getByText('mobile-scroll-key-01', { exact: true })
  const lastKey = page.getByText('mobile-scroll-key-12', { exact: true })
  await expect(monitorHeading).toBeInViewport()
  await expect(firstKey).toBeInViewport()
  await expect(lastKey).not.toBeInViewport()

  const availabilityList = page.getByRole('list', {
    name: 'Group availability',
  })
  await expect
    .poll(() =>
      availabilityList.evaluate(
        (element) => element.scrollWidth === element.clientWidth
      )
    )
    .toBe(true)

  await firstKey.hover()
  await page.mouse.wheel(0, 4_000)

  await expect(lastKey).toBeInViewport()
  await expect(monitorHeading).not.toBeInViewport()
})

test('a saved key shows copyable counting and search examples for its configured models', async ({
  context,
  page,
}, testInfo) => {
  if (testInfo.project.name === 'chromium-desktop') {
    await page.setViewportSize({ width: 1440, height: 960 })
  }
  await page.route('**/api/token/1', (route) =>
    route.fulfill({ json: { success: true, data: apiKeys[0] } })
  )
  await page.route('**/api/user/models', (route) =>
    route.fulfill({
      json: { success: true, data: ['gemini-example-c', 'gpt-test'] },
    })
  )
  let lookups = 0
  await page.route('**/api/token/1/protocol-capabilities', (route) => {
    lookups++
    return route.fulfill({
      json: {
        success: true,
        data: [
          {
            model: 'gemini-example-c',
            path: '/v1beta/models/gemini-example-c:countTokens',
          },
          { model: 'gpt-test', path: '/v1/responses/input_tokens' },
          { model: 'gpt-test', path: '/v1/responses', tool: 'web_search' },
        ],
      },
    })
  })

  await page.goto('/keys')
  await page.getByRole('button', { name: 'Edit', exact: true }).first().click()
  const dialog = page.getByRole('dialog', { name: 'Update API Key' })
  const trigger = dialog.getByRole('button', {
    name: 'API capabilities and examples',
  })
  await expect(trigger).toBeVisible()
  expect(lookups).toBe(0)
  await trigger.click()
  const picker = dialog.getByLabel('Model and API path')
  await expect(dialog.locator('pre')).toContainText(
    'gemini-example-c:countTokens'
  )
  await picker.selectOption({ label: 'gpt-test · /v1/responses/input_tokens' })
  await expect(dialog.locator('pre')).toContainText(
    '{"model":"gpt-test","input":"Hello"}'
  )
  await picker.selectOption({ label: 'gpt-test · /v1/responses · web_search' })
  await expect(dialog.locator('pre')).toContainText('"type":"web_search"')
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await dialog.getByRole('button', { name: 'Copy example' }).click()
  await expect
    .poll(async () =>
      (await page.evaluate(() => navigator.clipboard.readText())).replaceAll(
        '\r\n',
        '\n'
      )
    )
    .toBe(await dialog.locator('pre').innerText())
  expect(lookups).toBe(1)
})
