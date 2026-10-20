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

import { getGalleryGroups } from './gallery-scopes'

test('groups complete history scopes and narrows model choices by selected plan', () => {
  const scopes = [
    { plan_id: 1, group: 'alpha', model: 'gpt-6-astra' },
    { plan_id: 2, group: 'alpha', model: 'claude-opus-5-5' },
    { plan_id: 3, group: 'beta', model: 'claude-opus-5-5' },
    { plan_id: 4, group: 'alpha', model: 'gpt-6-astra' },
  ]
  assert.deepEqual(getGalleryGroups(scopes), [
    { name: 'alpha', models: ['claude-opus-5-5', 'gpt-6-astra'] },
    { name: 'beta', models: ['claude-opus-5-5'] },
  ])
  assert.deepEqual(getGalleryGroups(scopes, 2), [
    { name: 'alpha', models: ['claude-opus-5-5'] },
  ])
  assert.deepEqual(getGalleryGroups(scopes, 99), [])
})
