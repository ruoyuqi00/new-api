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

import { apiKeySchema } from '../types'
import {
  getApiKeyFormDefaultValues,
  transformApiKeyToFormDefaults,
  transformFormDataToPayload,
} from './api-key-form'

test('new keys permit account balance queries and preserve an explicit opt-out', () => {
  const values = getApiKeyFormDefaultValues(false)
  assert.equal(transformFormDataToPayload(values).allow_user_quota_query, true)
  assert.equal(
    transformFormDataToPayload({ ...values, allow_user_quota_query: false })
      .allow_user_quota_query,
    false
  )
})

test('editing a legacy key keeps account balance queries off until the owner opts in', () => {
  const key = {
    id: 1,
    name: 'legacy',
    key: 'masked',
    status: 1,
    remain_quota: 100,
    used_quota: 30,
    unlimited_quota: true,
    expired_time: -1,
    created_time: 1,
    accessed_time: 1,
    model_limits_enabled: false,
  }
  for (const allow of [undefined, false, true]) {
    const parsed = apiKeySchema.parse({ ...key, allow_user_quota_query: allow })
    const values = transformApiKeyToFormDefaults(parsed)
    assert.equal(values.allow_user_quota_query, allow === true)
    assert.equal(
      transformFormDataToPayload(values).allow_user_quota_query,
      allow === true
    )
  }
})
