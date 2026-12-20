import { expect, test, type Page } from '@playwright/test'

async function prepareTickets(page: Page, role: number) {
  const user = { id: 1, username: 'support-test', role, group: 'default' }
  let pending = true
  let adminRequests = 0
  const ticket = {
    id: 11,
    user_id: 7,
    subject: 'Connection interrupted',
    category: 'general',
    priority: 'normal',
    message_count: 1,
    unread_for_admin: 1,
    created_at: 1791526432,
    updated_at: 1791526432,
    last_message_at: 1791526432,
  }

  await page.addInitScript(() => {
    localStorage.setItem('i18nextLng', 'en')
    localStorage.setItem('setup_status_checked', 'true')
  })
  await page.route('**/api/**', async (route) => {
    const url = new URL(route.request().url())
    let data: unknown = []
    const summary = { ...ticket, status: pending ? 'open' : 'pending_user' }
    if (url.pathname === '/api/user/auth/refresh') {
      data = {
        access_token: 'fixture',
        token_type: 'Bearer',
        access_expires_at: 4102444800,
        user,
        session: {
          sid: 'ticket-test',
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
      data = user
    } else if (url.pathname === '/api/notice') {
      data = ''
    } else if (url.pathname === '/api/admin/tickets') {
      adminRequests++
      const items =
        url.searchParams.get('status') === 'awaiting_admin' && !pending
          ? []
          : [summary]
      data = { items, total: items.length, page: 1, page_size: 50 }
    } else if (url.pathname === '/api/admin/tickets/11') {
      data = {
        ticket: summary,
        messages: [
          {
            id: 1,
            author_role: 'user',
            body: 'Please help.',
            created_at: 1791526432,
          },
        ],
      }
    } else if (url.pathname === '/api/admin/tickets/11/messages') {
      pending = false
      data = { id: 2 }
    } else if (url.pathname === '/api/tickets') {
      data = { items: [], total: 0, page: 1, page_size: 50 }
    }
    await route.fulfill({ json: { success: true, data } })
  })

  return { getAdminRequests: () => adminRequests }
}

test('admin pending count stays visible until support replies', async ({
  page,
  isMobile,
}) => {
  await prepareTickets(page, 10)
  await page.goto('/admin-tickets')
  const pending = page.getByRole('button', { name: 'Pending tickets 1' })
  await expect(pending).toBeVisible()
  if (!isMobile) {
    await expect(
      page.getByRole('link', { name: 'Support Tickets (Pending tickets 1)' })
    ).toBeVisible()
  }
  await pending.click()
  await expect(page.getByRole('combobox', { name: 'Status' })).toHaveValue(
    'awaiting_admin'
  )
  await page.getByText('Connection interrupted', { exact: true }).click()
  await expect(page.getByText('Please help.', { exact: true })).toBeVisible()
  if (!isMobile) {
    await expect(
      page.getByRole('link', { name: 'Support Tickets (Pending tickets 1)' })
    ).toBeVisible()
  }
  await page.getByPlaceholder('Write a reply').fill('We are checking.')
  await page.getByRole('button', { name: 'Send Reply' }).click()
  await page.getByRole('button', { name: 'Back', exact: true }).click()
  await expect(
    page.getByRole('button', { name: 'Pending tickets 0' })
  ).toBeVisible()
  if (!isMobile) {
    await expect(
      page.getByRole('link', { name: 'Support Tickets', exact: true })
    ).toBeVisible()
  }
})

test('regular users do not request the admin ticket count', async ({
  page,
}) => {
  const state = await prepareTickets(page, 1)
  await page.goto('/tickets')
  await expect(page.getByText('No tickets found')).toBeVisible()
  expect(state.getAdminRequests()).toBe(0)
})

test('retrying failed attachments does not create another ticket', async ({
  page,
}) => {
  await prepareTickets(page, 1)
  let creates = 0
  const uploaded: string[] = []
  await page.route('**/api/tickets', async (route) => {
    if (route.request().method() !== 'POST') {
      await route.fallback()
      return
    }
    creates++
    await route.fulfill({
      json: { success: true, data: { ticket: { id: 42 }, message_id: 5 } },
    })
  })
  await page.route('**/api/tickets/42/attachments', async (route) => {
    const body = route.request().postData() ?? ''
    const filename = body.includes('good.txt') ? 'good.txt' : 'retry.txt'
    uploaded.push(filename)
    const shouldFail =
      filename === 'retry.txt' &&
      uploaded.filter((name) => name === filename).length === 1
    await route.fulfill({
      status: shouldFail ? 500 : 200,
      json: { success: !shouldFail },
    })
  })
  await page.goto('/tickets')
  await page.getByRole('button', { name: 'New Ticket' }).click()
  await page.getByLabel('Subject', { exact: true }).fill('Attachment problem')
  await page.getByLabel('Description', { exact: true }).fill('Please review.')
  await page.locator('#ticket-files').setInputFiles([
    { name: 'good.txt', mimeType: 'text/plain', buffer: Buffer.from('good') },
    { name: 'retry.txt', mimeType: 'text/plain', buffer: Buffer.from('retry') },
  ])
  await page.getByRole('button', { name: 'Submit', exact: true }).click()
  const retry = page.getByRole('button', { name: 'Retry attachments' })
  await expect(retry).toBeVisible()
  await retry.click()
  await expect(page.getByRole('dialog')).not.toBeVisible()
  expect(creates).toBe(1)
  expect(uploaded).toEqual(['good.txt', 'retry.txt', 'retry.txt'])
})

test('ticket list reaches later pages and distinguishes failures from empty results', async ({
  page,
}) => {
  await prepareTickets(page, 10)
  await page.route('**/api/admin/tickets?**', async (route) => {
    const params = new URL(route.request().url()).searchParams
    if (params.get('status') === 'awaiting_admin') {
      await route.fallback()
      return
    }
    const number = Number(params.get('page'))
    if (number === 2) {
      await route.fulfill({ status: 503, json: { success: false } })
      return
    }
    await route.fulfill({
      json: {
        success: true,
        data: {
          items: [
            {
              id: 11,
              user_id: 7,
              username: 'customer',
              subject: 'First page ticket',
              category: 'general',
              status: 'open',
              priority: 'normal',
              updated_at: 1791526432,
            },
          ],
          total: 21,
          page: number,
          page_size: 20,
        },
      },
    })
  })
  await page.goto('/admin-tickets')
  await expect(page.getByText('First page ticket')).toBeVisible()
  await expect(page.getByText('customer', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Next', exact: true }).click()
  await expect(page.getByText('Failed to load', { exact: true })).toBeVisible()
  await expect(page.getByText('No tickets found')).not.toBeVisible()
  await page.getByRole('button', { name: 'Previous', exact: true }).click()
  await expect(page.getByText('First page ticket')).toBeVisible()
})

test('billing tickets can link existing usage by request ID', async ({
  page,
}) => {
  await prepareTickets(page, 1)
  const record = {
    request_id: 'billing-request-123',
    created_at: 1791526432,
    model_name: 'example-model',
    quota: 500000,
    prompt_tokens: 250,
    completion_tokens: 100,
  }
  let payload: unknown
  await page.route('**/api/tickets/usage-records*', async (route) => {
    await route.fulfill({ json: { success: true, data: [record] } })
  })
  await page.route('**/api/tickets', async (route) => {
    if (route.request().method() !== 'POST') {
      await route.fallback()
      return
    }
    payload = route.request().postDataJSON()
    await route.fulfill({
      json: { success: true, data: { ticket: { id: 42 }, message_id: 5 } },
    })
  })
  await page.route('**/api/tickets/42', async (route) => {
    await route.fulfill({
      json: {
        success: true,
        data: {
          ticket: {
            id: 42,
            subject: 'Incorrect charge',
            status: 'open',
            priority: 'normal',
            category: 'billing',
          },
          messages: [],
          related_usage: [record],
        },
      },
    })
  })
  await page.goto('/tickets')
  await page.getByRole('button', { name: 'New Ticket' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Category', { exact: true }).selectOption('billing')
  await dialog.getByLabel('Subject', { exact: true }).fill('Incorrect charge')
  await dialog.getByLabel('Description', { exact: true }).fill('Please review.')
  await dialog.getByRole('button', { name: 'Select usage records' }).click()
  await dialog.getByRole('button', { name: 'Select', exact: true }).click()
  await dialog.getByRole('button', { name: 'Submit', exact: true }).click()
  await expect(dialog).not.toBeVisible()
  expect(payload).toMatchObject({
    category: 'billing',
    usage_request_ids: ['billing-request-123'],
  })
  await page.goto('/tickets/42')
  await expect(page.getByText('example-model', { exact: true })).toBeVisible()
  await expect(page.getByText('Billing issue', { exact: true })).toBeVisible()
  await expect(
    page
      .getByRole('link', { name: 'Usage Logs', exact: true })
      .and(page.locator('a[href*="billing-request-123"]'))
  ).toHaveAttribute('href', /billing-request-123/)
})
