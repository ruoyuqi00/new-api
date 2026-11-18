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
import { expect, test, type Page } from '@playwright/test'

async function prepareMonitor(page: Page, running = false) {
  const plan = {
    id: 1,
    name: 'Reasoning checks',
    enabled: false,
    published: true,
    groups: ['retired', 'active'],
    models: ['gpt-6-astra'],
    interval_minutes: 60,
    reasoning_effort: 'high',
    max_output_tokens: 2048,
    timeout_seconds: 120,
    last_run_at: 0,
    next_run_at: 0,
    created_at: 0,
    updated_at: 0,
    questions: [
      {
        id: 'q1',
        prompt: 'What is 6 times 7?',
        expected_answer: '42',
        match_type: 'exact',
      },
    ],
  }
  const models = ['gpt-6-astra', 'gpt-6.2-astra', 'gpt-6.2-sol']
  const state = {
    plan,
    history: true,
    removals: [] as { group: string; clear_history: boolean }[],
  }
  const user = { id: 1, username: 'monitor-admin', role: 10, group: 'active' }
  await page.addInitScript(() => {
    localStorage.setItem('i18nextLng', 'en')
    localStorage.setItem('setup_status_checked', 'true')
  })
  await page.route('**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    let data: unknown = []
    if (path === '/api/user/auth/refresh') {
      data = {
        access_token: 'fixture',
        token_type: 'Bearer',
        access_expires_at: 4102444800,
        user,
        session: {
          sid: 'monitor-test',
          current: true,
          expires_at: 4102444800,
          login_method: 'password',
          ip: '127.0.0.1',
          user_agent: 'Playwright',
          created_at: 1791526432,
          last_active_at: 1791526432,
        },
      }
    } else if (path === '/api/status') {
      data = { system_name: 'YuAPI', announcements_enabled: false }
    } else if (path === '/api/user/self') data = user
    else if (path === '/api/notice') data = ''
    else if (path === '/api/quality-monitor/options') {
      data = {
        models,
        groups: [{ name: 'active', models }],
        result_scopes: state.history
          ? [{ plan_id: 1, group: 'retired', model: 'gpt-6-astra' }]
          : [],
      }
    } else if (path === '/api/quality-monitor/plans') data = [state.plan]
    else if (
      path === '/api/quality-monitor/plans/1' &&
      route.request().method() === 'PUT'
    ) {
      state.plan = { ...state.plan, ...route.request().postDataJSON() }
      data = state.plan
    } else if (path === '/api/quality-monitor/latest-run') {
      data = running
        ? {
            task_id: 'running',
            status: 'running',
            state: { plan_id: 1 },
            payload: { plan },
          }
        : null
    } else if (path === '/api/quality-monitor/results') {
      data = { items: [], total: 0 }
    } else if (
      path === '/api/quality-monitor/groups' &&
      route.request().method() === 'DELETE'
    ) {
      const input = route.request().postDataJSON() as {
        group: string
        clear_history: boolean
      }
      state.removals.push(input)
      state.plan = {
        ...state.plan,
        groups: state.plan.groups.filter((name) => name !== input.group),
      }
      if (input.clear_history) state.history = false
      data = { updated_plans: 1, deleted_results: input.clear_history ? 1 : 0 }
    }
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, data }),
    })
  })
  await page.goto('/quality-monitor')
  return state
}

for (const clear of [false, true]) {
  test(`admin removes an old monitor group with history ${clear ? 'deleted' : 'retained'}`, async ({
    page,
  }) => {
    const state = await prepareMonitor(page)
    await page
      .getByRole('tab', { name: 'Monitoring groups', exact: true })
      .click()
    const row = page
      .locator('div')
      .filter({ has: page.locator('span').filter({ hasText: /^retired$/ }) })
      .filter({
        has: page.getByRole('button', {
          name: 'Remove from monitoring',
          exact: true,
        }),
      })
      .last()
    await row
      .getByRole('button', { name: 'Remove from monitoring', exact: true })
      .click()
    const dialog = page.getByRole('alertdialog')
    await expect(dialog).toContainText('retired')
    await expect(dialog.getByRole('checkbox')).not.toBeChecked()
    if (clear) await dialog.getByRole('checkbox').check()
    await dialog
      .getByRole('button', { name: 'Remove from monitoring', exact: true })
      .click()
    await expect(dialog).toBeHidden()
    await expect
      .poll(() => state.removals)
      .toEqual([{ group: 'retired', clear_history: clear }])
    expect(state.plan.groups).toEqual(['active'])
    if (clear) {
      await expect(page.getByText('retired', { exact: true })).toHaveCount(0)
    } else {
      await expect(page.getByText('retired', { exact: true })).toBeVisible()
    }
  })
}

test('group cleanup stays unavailable during a paid probe', async ({
  page,
}) => {
  const state = await prepareMonitor(page, true)
  await page
    .getByRole('tab', { name: 'Monitoring groups', exact: true })
    .click()
  await expect(
    page.getByText(
      'Wait until the current probe finishes before removing groups or clearing history.'
    )
  ).toBeVisible()
  for (const button of await page
    .getByRole('button', { name: 'Remove from monitoring', exact: true })
    .all()) {
    await expect(button).toBeDisabled()
  }
  expect(state.removals).toEqual([])
})

test('an admin can select and save a newly discovered GPT model', async ({
  page,
}) => {
  const state = await prepareMonitor(page)
  await page.getByRole('tab', { name: 'Monitoring plans', exact: true }).click()
  await page.getByRole('button', { name: 'Edit', exact: true }).click()
  const dialog = page.getByRole('dialog')
  await dialog
    .getByRole('combobox', { name: 'Select models', exact: true })
    .fill('gpt-6.2-sol')
  await page.getByRole('option', { name: 'gpt-6.2-sol', exact: true }).click()
  await dialog.getByLabel('Plan name', { exact: true }).click()
  const saveButton = dialog.getByRole('button', {
    name: 'Save plan',
    exact: true,
  })
  await expect(saveButton).toBeVisible()
  await saveButton.click()
  await expect.poll(() => state.plan.models).toContain('gpt-6.2-sol')
})
