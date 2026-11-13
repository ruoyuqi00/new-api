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
import { describe, test } from 'node:test'

import {
  mergeChannelExtraSettings,
  normalizeClaudeCacheMultiplier,
  normalizeClaudeInputOutputMultiplier,
  parseChannelExtraSettings,
} from './channel-extra-settings'

describe('channel extra settings serialization', () => {
  test('preserves unrelated settings when changing or disabling the Claude cache multiplier', () => {
    const source = {
      proxy: 'socks5://proxy.test',
      pass_through_body_enabled: true,
      extra: { future: [1, false] },
      claude_cache_token_multiplier: 1.2,
      claude_input_output_token_multiplier: 1.3,
    }
    const updated = mergeChannelExtraSettings(JSON.stringify(source), {
      claude_cache_token_multiplier: 1.5,
      claude_input_output_token_multiplier: 1.3,
    })
    assert.deepEqual(updated, { ...source, claude_cache_token_multiplier: 1.5 })
    assert.deepEqual(
      mergeChannelExtraSettings(JSON.stringify(updated), {
        claude_cache_token_multiplier: 1,
        claude_input_output_token_multiplier: 1.3,
      }),
      { ...source, claude_cache_token_multiplier: 1 }
    )
    assert.deepEqual(parseChannelExtraSettings(JSON.stringify(source)), source)
  })
  test('defaults omitted and null multipliers to one without accepting invalid prices', () => {
    assert.equal(normalizeClaudeCacheMultiplier(undefined), 1)
    assert.equal(normalizeClaudeCacheMultiplier(null), 1)
    assert.equal(normalizeClaudeCacheMultiplier(0.25), 0.25)
    assert.equal(normalizeClaudeCacheMultiplier(100), 100)
    for (const value of [
      0,
      -1,
      100.1,
      Number.NaN,
      Infinity,
      '',
      '1.2',
      false,
    ]) {
      assert.throws(() => normalizeClaudeCacheMultiplier(value))
    }
  })
  test('validates the independent input/output multiplier', () => {
    assert.equal(normalizeClaudeInputOutputMultiplier(undefined), 1)
    assert.equal(normalizeClaudeInputOutputMultiplier(null), 1)
    assert.equal(normalizeClaudeInputOutputMultiplier(1.5), 1.5)
    for (const value of [0, -1, 100.1, Number.NaN, Infinity, '', '1.2', false]) {
      assert.throws(() => normalizeClaudeInputOutputMultiplier(value))
    }
  })
  test('rejects malformed setting objects instead of silently overwriting them', () => {
    for (const value of ['null', '[]', '1', '{broken']) {
      assert.throws(() =>
        mergeChannelExtraSettings(value, { claude_cache_token_multiplier: 1.2 })
      )
    }
    assert.deepEqual(parseChannelExtraSettings(undefined), {})
  })
})
