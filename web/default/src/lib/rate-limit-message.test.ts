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

import i18n from '@/i18n/config'

import { getRateLimitMessage } from './server-error-message'

test('rate limits explain the remaining wait and retain account-specific errors', async () => {
  await i18n.changeLanguage('en')
  const cases: [unknown, string | null][] = [
    [
      {
        response: {
          status: 429,
          data: { code: 'RATE_LIMITED', retry_after: 61 },
        },
      },
      'Too many requests. Please try again in about 2 minutes.',
    ],
    [
      { response: { status: 429, data: {}, headers: { 'retry-after': '12' } } },
      'Too many requests. Please try again in about 12 seconds.',
    ],
    [
      { response: { status: 429, data: {} } },
      'Too many requests. Please wait a moment and try again.',
    ],
    [
      {
        response: {
          status: 429,
          data: { code: 'AUTH_SESSION_ISSUANCE_LIMIT' },
        },
      },
      null,
    ],
    [{ response: { status: 403, data: { code: 'RATE_LIMITED' } } }, null],
  ]
  for (const [error, expected] of cases) {
    assert.equal(getRateLimitMessage(error), expected)
  }
  await i18n.changeLanguage('zh')
  assert.equal(
    getRateLimitMessage({
      response: {
        status: 429,
        data: { code: 'RATE_LIMITED', retry_after: 60 },
      },
    }),
    '请求过于频繁，请约 60 秒后重试。'
  )
})
