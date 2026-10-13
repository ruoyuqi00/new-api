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
  const modelFilter = page.getByRole('combobox', { name: 'Model', exact: true })
  await modelFilter.selectOption('claude-opus-5-5')
  await expect.poll(() => filteredModel).toBe('claude-opus-5-5')
  await modelFilter.selectOption('')
  // The first scheduled round can complete entirely between two idle polls.
  taskPresent = true
  hasResult = true
  const row = page.getByRole('button', {
    name: /standard.*gpt-6-astra.*Passed/,
  })
  await expect(row).toBeVisible({ timeout: 12_000 })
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
  await row.click()
  await expect(page.getByText(result.answer, { exact: true })).toBeVisible()
  await page.screenshot({
    path: testInfo.outputPath('results.png'),
    fullPage: true,
  })

  // A scheduled run can win the race after the last idle status was fetched.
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
    const target = dialog.getByRole('button', { name: model, exact: true })
    await target.scrollIntoViewIfNeeded()
    await target.click()
    await expect(target).toHaveAttribute('aria-pressed', 'true')
  }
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
