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

for (const isAdmin of [false, true]) {
  test(`HTML monitor shows only the final artwork for ${isAdmin ? 'admins' : 'users'}`, async ({
    page,
    context,
  }, testInfo) => {
    const final =
      '<!DOCTYPE html><html><head><style>body{margin:0;background:#151c2d;color:#eef2ff;display:grid;place-items:center;height:100vh;font-family:system-ui}.wheel{font-size:72px;animation:spin 2s linear infinite}@keyframes spin{to{transform:rotate(360deg)}}</style></head><body><main><h1>Final animation</h1><div class="wheel">◉</div></main><script>document.body.dataset.animation="ready"</script></body></html>'
    const answer = `extra-intro-marker\n<html><body>draft-marker</body></html>\n${final}\n<svg><text>unused-svg-marker</text></svg>\nextra-outro-marker`
    const artworkResult = {
      ...result,
      prompt: 'Generate an HTML animation',
      expected_answer: '',
      answer,
      status: 'ungraded',
      channel_id: 2650,
      error: 'private-error-marker',
      output_tokens: 335,
      usage_source: 'anthropic',
    }
    const linkResult = {
      ...artworkResult,
      id: 2,
      answer: 'extra-link-marker https://claude.ai/artifact/example',
    }
    const user = {
      id: 1,
      username: 'monitor-preview',
      role: isAdmin ? 10 : 1,
      group: 'standard',
    }
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    await page.addInitScript(() => {
      localStorage.setItem('i18nextLng', 'en')
      localStorage.setItem('setup_status_checked', 'true')
      if (!document.cookie.includes('vite-ui-theme=')) {
        document.cookie = 'vite-ui-theme=light; path=/'
      }
    })
    await page.route('**/api/**', async (route) => {
      const pathname = new URL(route.request().url()).pathname
      let data: unknown = []
      if (pathname === '/api/user/auth/refresh') {
        data = {
          access_token: 'local-artwork-token',
          token_type: 'Bearer',
          access_expires_at: 4102444800,
          user,
          session: {
            sid: 'local-artwork-session',
            current: true,
            expires_at: 4102444800,
            login_method: 'password',
            ip: '127.0.0.1',
            user_agent: 'Playwright',
            created_at: 1791526432,
            last_active_at: 1791526432,
          },
        }
      } else if (pathname === '/api/status') {
        data = { system_name: 'YuAPI', announcements_enabled: false }
      } else if (pathname === '/api/user/self') data = user
      else if (pathname === '/api/notice') data = ''
      else if (pathname === '/api/quality-monitor/options') {
        data = {
          models: plan.models,
          groups: [{ name: 'standard', models: plan.models }],
          result_scopes: [
            { plan_id: 1, group: 'standard', model: 'gpt-6-astra' },
          ],
        }
      } else if (pathname === '/api/quality-monitor/plans') data = [plan]
      else if (pathname === '/api/quality-monitor/latest-run') data = null
      else if (pathname === '/api/quality-monitor/results') {
        data = { items: [artworkResult, linkResult], total: 2 }
      }
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ success: true, data }),
      })
    })
    await page.goto('/quality-monitor')
    await page
      .getByRole('region', { name: 'Monitored groups', exact: true })
      .getByRole('button', { name: 'standard', exact: true })
      .click()
    const cards = page.locator('article')
    await expect(cards).toHaveCount(2)
    const cardFrame = cards
      .first()
      .locator('iframe')
      .contentFrame()
      .frameLocator('iframe')
    await expect(
      cardFrame.getByRole('heading', { name: 'Final animation' })
    ).toBeVisible()
    await expect(cardFrame.locator('body')).toHaveAttribute(
      'data-animation',
      'ready'
    )
    await expect(cardFrame.locator('.wheel')).toHaveCSS(
      'animation-name',
      'spin'
    )
    await expect(cards.nth(1)).toContainText(
      'No complete HTML or SVG was returned'
    )
    await expect(page.locator('body')).not.toContainText(
      /extra-intro-marker|extra-outro-marker|extra-link-marker|claude\.ai|draft-marker|unused-svg-marker/
    )
    await cards
      .first()
      .getByRole('button', { name: 'Enlarge result', exact: true })
      .click()
    const dialog = page.getByRole('dialog')
    const preview = dialog.locator('iframe[title="Animation preview 1"]')
    await expect(preview).toHaveCount(1)
    await expect(
      preview
        .contentFrame()
        .frameLocator('iframe')
        .getByRole('heading', { name: 'Final animation' })
    ).toBeVisible()
    await expect(dialog).not.toContainText(
      /extra-intro-marker|extra-outro-marker|draft-marker|unused-svg-marker|Actual answer|Reference answer/
    )
    if (isAdmin) {
      await dialog
        .getByRole('button', { name: 'View source', exact: true })
        .click()
      await expect(dialog.locator('pre')).toHaveText(final)
      await dialog
        .getByRole('button', { name: 'Copy answer', exact: true })
        .click()
      await expect
        .poll(() => page.evaluate(() => navigator.clipboard.readText()))
        .toBe(final)
      await dialog
        .getByRole('button', { name: 'Hide source', exact: true })
        .click()
    } else {
      await expect(
        dialog.getByRole('button', { name: 'View source', exact: true })
      ).toHaveCount(0)
      await expect(
        dialog.getByRole('button', { name: 'Copy answer', exact: true })
      ).toHaveCount(0)
      await expect(dialog).not.toContainText(
        /2650|private-error-marker|Channel ID/
      )
    }
    for (const theme of ['light', 'dark']) {
      await dialog.getByRole('button', { name: 'Close', exact: true }).click()
      await context.addCookies([
        {
          name: 'vite-ui-theme',
          value: theme,
          url: new URL(page.url()).origin,
        },
      ])
      await page.reload()
      await page
        .getByRole('region', { name: 'Monitored groups', exact: true })
        .getByRole('button', { name: 'standard', exact: true })
        .click()
      await expect(cards).toHaveCount(2)
      await cards
        .first()
        .getByRole('button', { name: 'Enlarge result', exact: true })
        .click()
      await expect(page.locator('html')).toHaveClass(
        new RegExp(`\\b${theme}\\b`)
      )
      await expect(dialog).toBeVisible()
      expect(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= window.innerWidth
        )
      ).toBe(true)
      await page.screenshot({
        path: testInfo.outputPath(`final-artwork-${theme}.png`),
        fullPage: true,
      })
    }
    await dialog.getByRole('button', { name: 'Close', exact: true }).click()
    await cards
      .nth(1)
      .getByRole('button', { name: 'Enlarge result', exact: true })
      .click()
    await expect(page.getByRole('dialog')).toContainText(
      'No complete HTML or SVG was returned'
    )
    await expect(page.getByRole('dialog')).not.toContainText(
      /extra-link-marker|claude\.ai/
    )
    await expect(
      page
        .getByRole('dialog')
        .getByRole('button', { name: 'Copy answer', exact: true })
    ).toHaveCount(0)
  })
}

const plan = {
  id: 1,
  name: 'Numeric monitor',
  enabled: false,
  published: true,
  groups: ['standard'],
  models: ['gpt-6-astra'],
  interval_minutes: 60,
  reasoning_effort: 'high',
  max_output_tokens: 2048,
  timeout_seconds: 30,
  last_run_at: 0,
  next_run_at: 0,
  questions: [
    {
      id: 'q1',
      prompt: 'How many candies?',
      expected_answer: '21',
      match_type: 'numeric',
    },
  ],
}
const result = {
  id: 1,
  plan_id: 1,
  plan_name: plan.name,
  group: 'standard',
  model: 'gpt-6-astra',
  question_id: 'q1',
  prompt: 'How many candies?',
  expected_answer: '21',
  answer: 'The answer is 21.\n\nTake 9 circles and 12 stars.\nfinal_answer: 21',
  status: 'passed',
  duration_ms: 2000,
  created_at: 1791526432,
  answer_truncated: false,
  reasoning_effort: 'high',
}

test('probe completion updates results after switching away from plans', async ({
  page,
}, testInfo) => {
  let taskStatus = 'succeeded'
  let taskPresent = false
  let taskID = 'scheduled-task'
  let hasResult = false
  let rejectRun = false
  let savedModels: string[] = []
  const monitorModels = [
    'gpt-6-astra',
    'gpt-6.1-sol',
    'claude-opus-5-5',
    'claude-sonnet-5-5',
    'claude-haiku-5-5',
  ]
  let filteredModel = ''
  await page.addInitScript(() => {
    localStorage.setItem('i18nextLng', 'en')
    localStorage.setItem('setup_status_checked', 'true')
    document.cookie = 'vite-ui-theme=light; path=/'
  })
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    let data: unknown = {}
    if (path === '/api/user/auth/refresh') {
      data = {
        access_token: 'quality-local-access-token',
        token_type: 'Bearer',
        access_expires_at: 4_102_444_800,
        user: { id: 1, username: 'monitor', role: 10, group: 'standard' },
        session: {
          sid: 'quality-session',
          current: true,
          login_method: 'password',
          ip: '127.0.0.1',
          user_agent: 'Playwright',
          created_at: 1791526432,
          last_active_at: 1791526432,
          expires_at: 4_102_444_800,
        },
      }
    } else if (path === '/api/status') {
      data = { system_name: 'YuAPI', announcements_enabled: false }
    } else if (path === '/api/user/self') {
      data = {
        id: 1,
        username: 'monitor',
        role: 10,
        group: 'standard',
        quota: 500_000,
        used_quota: 0,
        request_count: 0,
      }
    } else if (path === '/api/notice') {
      data = ''
    } else if (path === '/api/quality-monitor/options') {
      data = {
        models: monitorModels,
        groups: [{ name: 'standard', models: monitorModels }],
        result_scopes: hasResult
          ? monitorModels.map((model) => ({
              plan_id: 1,
              group: 'standard',
              model,
            }))
          : [],
      }
    } else if (path === '/api/quality-monitor/plans') {
      data = [plan]
    } else if (
      path === '/api/quality-monitor/plans/1' &&
      route.request().method() === 'PUT'
    ) {
      const submitted = route.request().postDataJSON() as typeof plan
      savedModels = submitted.models
      data = { ...plan, ...submitted }
    } else if (path === '/api/quality-monitor/results') {
      filteredModel =
        new URL(route.request().url()).searchParams.get('model') ?? ''
      data = { items: hasResult ? [result] : [], total: hasResult ? 1 : 0 }
    } else if (path === '/api/quality-monitor/latest-run') {
      data = taskPresent
        ? {
            task_id: taskID,
            task_type: 'quality_monitor',
            status: taskStatus,
            state: { plan_id: 1 },
            progress_current: 0,
            progress_total: 1,
          }
        : null
    } else if (path.endsWith('/plans/1/run')) {
      hasResult = false
      taskPresent = true
      taskID = 'monitor-task'
      taskStatus = 'running'
      if (rejectRun) {
        await route.fulfill({
          status: 409,
          contentType: 'application/json',
          body: JSON.stringify({
            success: false,
            message: 'a quality monitor run is already active',
          }),
        })
        return
      }
      data = { task_id: 'monitor-task' }
    }
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, data }),
    })
  })
  await page.goto('/quality-monitor')
  await expect(
    page.getByText('No probe results yet', { exact: true })
  ).toBeVisible()
  // The first scheduled round can complete entirely between two idle polls.
  taskPresent = true
  hasResult = true
  await page
    .getByRole('region', { name: 'Monitored groups', exact: true })
    .getByRole('button', { name: 'standard', exact: true })
    .click({ timeout: 12_000 })
  const row = page.locator('article').first()
  await expect(row).toBeVisible({ timeout: 12_000 })
  const modelFilter = page.getByRole('combobox', { name: 'Model', exact: true })
  await modelFilter.selectOption('claude-opus-5-5')
  await expect.poll(() => filteredModel).toBe('claude-opus-5-5')
  await modelFilter.selectOption('')
  await page.getByRole('tab', { name: 'Monitoring plans' }).click()
  await page.getByRole('button', { name: 'Run now', exact: true }).click()
  await expect(
    page.getByRole('button', { name: 'Probe in progress', exact: true })
  ).toBeDisabled()
  await page.getByRole('tab', { name: 'Probe results' }).click()
  await expect(
    page.getByText('No probe results yet', { exact: true })
  ).toBeVisible()
  hasResult = true
  taskStatus = 'succeeded'
  await expect(row).toBeVisible({ timeout: 8000 })
  await row.getByRole('button', { name: 'Enlarge result', exact: true }).click()
  await expect(
    page.getByRole('dialog').getByText(result.answer, { exact: true })
  ).toBeVisible()
  await page.screenshot({
    path: testInfo.outputPath('results.png'),
    fullPage: true,
  })

  // A scheduled run can win the race after the last idle status was fetched.
  await page
    .getByRole('dialog')
    .getByRole('button', { name: 'Close', exact: true })
    .click()
  await page.getByRole('tab', { name: 'Monitoring plans' }).click()
  rejectRun = true
  await page.getByRole('button', { name: 'Run now', exact: true }).click()
  const notice = page
    .locator('[data-sonner-toast]')
    .filter({ hasText: 'A probe is already running.' })
  await expect(notice).toHaveAttribute('data-type', 'info')
  await expect(
    page.getByRole('button', { name: 'Probe in progress', exact: true })
  ).toBeDisabled()
  await page.getByRole('button', { name: 'Edit', exact: true }).click()
  const dialog = page.getByRole('dialog')
  const matching = dialog.getByRole('combobox', { name: 'Answer matching' })
  await matching.scrollIntoViewIfNeeded()
  await expect(matching).toBeVisible()
  await expect(matching).toHaveValue('numeric')
  await expect(
    dialog.getByText(
      'Compare the final number and keep the full explanation. Ambiguous or truncated answers need review.',
      { exact: true }
    )
  ).toBeVisible()
  await page.screenshot({
    path: testInfo.outputPath('numeric-form.png'),
    fullPage: true,
  })
  for (const model of monitorModels.slice(2)) {
    await dialog.locator('#monitor-plan-models').click()
    await dialog.locator('#monitor-plan-models').fill(model)
    await page.getByRole('option', { name: model, exact: true }).click()
    await expect(
      dialog.locator('[data-slot="combobox-chip"]').filter({ hasText: model })
    ).toBeVisible()
  }
  await dialog.getByLabel('Plan name', { exact: true }).click()
  await page.screenshot({
    path: testInfo.outputPath('claude-targets-light.png'),
    fullPage: true,
  })
  await page.evaluate(() => {
    document.documentElement.classList.remove('light')
    document.documentElement.classList.add('dark')
  })
  await page.screenshot({
    path: testInfo.outputPath('claude-targets-dark.png'),
    fullPage: true,
  })
  await dialog.getByRole('button', { name: 'Save plan', exact: true }).click()
  await expect(dialog).not.toBeVisible()
  expect(savedModels).toEqual([
    'gpt-6-astra',
    'claude-opus-5-5',
    'claude-sonnet-5-5',
    'claude-haiku-5-5',
  ])
})

test('manual review, animated SVG preview and a single selected plan work independently', async ({
  page,
}, testInfo) => {
  const plans = [plan, { ...plan, id: 2, name: 'Animation monitor' }]
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 240"><style>@import url('https://blocked.invalid/stylesheet');@keyframes pulse{50%{opacity:.3}}.pulse{animation:pulse 2s infinite}</style><rect width="400" height="240" rx="24" fill="#111827"/><circle class="pulse" cx="80" cy="120" r="24" fill="#9e8cff"><animate attributeName="cx" values="80;320;80" dur="4s" repeatCount="indefinite"/></circle><script>parent.hacked=true;fetch('https://blocked.invalid/script')</script><image href="https://blocked.invalid/image"/><foreignObject><iframe src="https://blocked.invalid/frame"></iframe></foreignObject><a href="https://blocked.invalid/link"><text x="20" y="30">Preview</text></a></svg>`
  let reviewed = {
    ...result,
    plan_id: 2,
    plan_name: plans[1].name,
    status: 'ungraded',
    prompt: 'Draw an animated SVG',
    expected_answer: '',
    answer: `Here is the animation:\n\`\`\`svg\n${svg}\n\`\`\``,
    review_status: '',
    review_note: '',
    reviewed_by: 0,
    reviewed_at: 0,
  }
  let active = false
  let selectedFilter = ''
  const runIDs: number[] = []
  const blockedRequests: string[] = []
  await page.route('https://blocked.invalid/**', async (route) => {
    blockedRequests.push(route.request().url())
    await route.abort()
  })
  await page.addInitScript(() => {
    localStorage.setItem('i18nextLng', 'en')
    localStorage.setItem('setup_status_checked', 'true')
    document.cookie = 'vite-ui-theme=light; path=/'
  })
  await page.route('**/api/**', async (route) => {
    const url = new URL(route.request().url())
    let data: unknown = {}
    if (url.pathname === '/api/user/auth/refresh') {
      data = {
        access_token: 'local-review-token',
        token_type: 'Bearer',
        access_expires_at: 4102444800,
        user: { id: 1, username: 'monitor', role: 10, group: 'standard' },
        session: {
          sid: 'local-review',
          current: true,
          expires_at: 4102444800,
          login_method: 'password',
          ip: '127.0.0.1',
          user_agent: 'Playwright',
          created_at: 1791526432,
          last_active_at: 1791526432,
        },
      }
    } else if (url.pathname === '/api/status') {
      data = { system_name: 'YuAPI', announcements_enabled: false }
    } else if (url.pathname === '/api/user/self') {
      data = { id: 1, username: 'monitor', role: 10, group: 'standard' }
    } else if (url.pathname === '/api/notice') data = ''
    else if (url.pathname === '/api/quality-monitor/options') {
      data = {
        models: plan.models,
        groups: [{ name: 'standard', models: plan.models }],
        result_scopes: [
          { plan_id: 2, group: 'standard', model: 'gpt-6-astra' },
        ],
      }
    } else if (url.pathname === '/api/quality-monitor/plans') data = plans
    else if (url.pathname === '/api/quality-monitor/results') {
      selectedFilter = url.searchParams.get('plan_id') ?? ''
      const items = selectedFilter === '1' ? [] : [reviewed]
      data = { items, total: items.length }
    } else if (url.pathname === '/api/quality-monitor/results/1/review') {
      const body = route.request().postDataJSON() as {
        status: string
        note: string
      }
      reviewed = {
        ...reviewed,
        review_status: body.status,
        review_note: body.status ? body.note : '',
        reviewed_by: 1,
        reviewed_at: 1792300000,
      }
      data = reviewed
    } else if (url.pathname === '/api/quality-monitor/latest-run') {
      data = active
        ? {
            task_id: 'only-plan-2',
            status: 'running',
            state: { plan_id: 2 },
            payload: { plan: plans[1] },
          }
        : null
    } else if (/\/plans\/\d+\/run$/.test(url.pathname)) {
      runIDs.push(Number(url.pathname.split('/').at(-2)))
      active = true
      data = { task_id: 'only-plan-2' }
    }
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, data }),
    })
  })
  await page.goto('/quality-monitor')
  await page
    .getByRole('region', { name: 'Monitored groups', exact: true })
    .getByRole('button', { name: 'standard', exact: true })
    .click()
  const cardPreview = page.locator('article iframe').first()
  await expect(cardPreview).toBeVisible()
  await expect(
    cardPreview.contentFrame().frameLocator('iframe').locator('svg')
  ).toBeVisible()
  await page.getByRole('button', { name: 'Review answer', exact: true }).click()
  await expect(page.locator('article iframe')).toHaveCount(0)
  const preview = page
    .getByRole('dialog')
    .locator('iframe[title="Animation preview 1"]')
  const frame = preview.contentFrame().frameLocator('iframe')
  await expect(frame.locator('svg')).toBeVisible()
  await expect(frame.locator('circle animate')).toHaveAttribute(
    'repeatCount',
    'indefinite'
  )
  await expect(frame.locator('script, foreignObject, a')).toHaveCount(0)
  await expect(preview).toHaveAttribute('sandbox', '')
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', {
      value: true,
      configurable: true,
    })
    document.dispatchEvent(new Event('visibilitychange'))
  })
  await expect(preview).toHaveCount(0)
  await page.evaluate(() => {
    Reflect.deleteProperty(document, 'hidden')
    document.dispatchEvent(new Event('visibilitychange'))
  })
  await expect(preview).toBeVisible()
  const position = await frame.locator('svg').evaluate((svg) => {
    const element = svg as SVGSVGElement
    const circle = element.querySelector('circle')
    if (!circle) throw new Error('Missing animated circle')
    element.pauseAnimations()
    element.setCurrentTime(0)
    const start = circle.cx.animVal.value
    element.setCurrentTime(1)
    return {
      start,
      next: circle.cx.animVal.value,
      animation: getComputedStyle(circle).animationName,
    }
  })
  expect(position.start).not.toBe(position.next)
  expect(position.animation).toBe('pulse')
  expect(blockedRequests).toEqual([])
  await page
    .getByRole('combobox', { name: 'Review verdict' })
    .selectOption('passed')
  await page
    .getByRole('textbox', { name: 'Review note (admin only)' })
    .fill('Animation checked by admin')
  await page.getByRole('button', { name: 'Save review', exact: true }).click()
  await expect(
    page.getByText('Manually reviewed', { exact: true }).first()
  ).toBeVisible()
  await expect(
    page.getByText('Automatic verdict:', { exact: true })
  ).toBeVisible()
  await expect(page.getByText('Needs review', { exact: true })).toBeVisible()
  await page.screenshot({
    path: testInfo.outputPath('review-light.png'),
    fullPage: true,
  })
  await page.evaluate(() => {
    document.documentElement.classList.remove('light')
    document.documentElement.classList.add('dark')
  })
  await page.screenshot({
    path: testInfo.outputPath('review-dark.png'),
    fullPage: true,
  })
  await page.reload()
  await page
    .getByRole('region', { name: 'Monitored groups', exact: true })
    .getByRole('button', { name: 'standard', exact: true })
    .click()
  await page.getByRole('button', { name: 'Review answer', exact: true }).click()
  await expect(
    page.getByRole('combobox', { name: 'Review verdict' })
  ).toHaveValue('passed')
  await expect(
    page.getByRole('textbox', { name: 'Review note (admin only)' })
  ).toHaveValue('Animation checked by admin')
  await page.getByRole('combobox', { name: 'Review verdict' }).selectOption('')
  await page.getByRole('button', { name: 'Save review', exact: true }).click()
  await expect(
    page.getByText('Manually reviewed', { exact: true })
  ).toHaveCount(0)
  await page
    .getByRole('dialog')
    .getByRole('button', { name: 'Close', exact: true })
    .click()
  await page.getByRole('tab', { name: 'Monitoring plans' }).click()
  const second = page
    .locator('[data-slot="card"]')
    .filter({ has: page.getByText('Animation monitor', { exact: true }) })
  await second.getByRole('button', { name: 'Run now', exact: true }).click()
  await expect(
    second.getByRole('button', { name: 'Probe in progress', exact: true })
  ).toBeDisabled()
  await expect(
    page.getByRole('button', { name: 'Probe in progress', exact: true })
  ).toHaveCount(1)
  await expect(
    page.getByRole('button', { name: 'Run now', exact: true })
  ).toBeDisabled()
  expect(runIDs).toEqual([2])
  await page.screenshot({
    path: testInfo.outputPath('selected-plan.png'),
    fullPage: true,
  })
  await second
    .getByRole('button', { name: 'View results', exact: true })
    .click()
  await expect(
    page.getByRole('combobox', { name: 'Monitoring plan', exact: true })
  ).toHaveValue('2')
  await page
    .getByRole('region', { name: 'Monitored groups', exact: true })
    .getByRole('button', { name: 'standard', exact: true })
    .click()
  await expect.poll(() => selectedFilter).toBe('2')
  await page
    .getByRole('combobox', { name: 'Monitoring plan', exact: true })
    .selectOption('1')
  await expect(
    page.getByText('No probe results yet', { exact: true })
  ).toBeVisible()
  expect(runIDs).toEqual([2])
  expect(blockedRequests).toEqual([])
})
