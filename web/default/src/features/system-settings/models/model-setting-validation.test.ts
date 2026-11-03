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
  normalizeJsonString,
  validateClaudeDefaultMaxTokens,
  validateGeminiSafetySettings,
} from './utils'

describe('Claude default token limit validation', () => {
  for (const value of [
    '{}',
    '{"default":8192}',
    '{"default":4096,"claude-zero":0}',
    '{"default":0}',
    '{"default":9007199254740991}',
  ]) {
    test(`accepts nonnegative safe integer limits: ${value}`, () => {
      assert.equal(validateClaudeDefaultMaxTokens(value).valid, true)
    })
  }

  test('normalizes integral JSON numbers without dropping an explicit zero', () => {
    const value = '{"default":0.0,"claude-test":1e3}'
    assert.equal(validateClaudeDefaultMaxTokens(value).valid, true)
    assert.equal(normalizeJsonString(value), '{"default":0,"claude-test":1000}')
  })

  for (const value of [
    '',
    ' \n ',
    'null',
    '[]',
    '[8192]',
    '8192',
    '"default"',
    '{"default":null}',
    '{"default":"8192"}',
    '{"default":-1}',
    '{"claude-test":1.5}',
    '{"default":9007199254740992}',
    '{"default":1e309}',
    '{"default":false}',
    '{"default":{}}',
    '{"default":',
    '{} {}',
  ]) {
    test(`rejects invalid token limit configuration: ${value}`, () => {
      const result = validateClaudeDefaultMaxTokens(value)
      assert.equal(result.valid, false)
      assert.ok(result.message, 'invalid input must have a field error')
    })
  }
})

describe('Gemini safety threshold validation', () => {
  for (const threshold of [
    '',
    'OFF',
    'BLOCK_NONE',
    'BLOCK_ONLY_HIGH',
    'BLOCK_MEDIUM_AND_ABOVE',
    'BLOCK_LOW_AND_ABOVE',
    'HARM_BLOCK_THRESHOLD_UNSPECIFIED',
  ]) {
    test(`accepts supported threshold: ${threshold || 'empty fallback'}`, () => {
      const value = JSON.stringify({
        default: threshold,
        custom_category: threshold,
      })
      assert.equal(validateGeminiSafetySettings(value).valid, true)
    })
  }

  test('accepts an empty map and per-category empty fallbacks', () => {
    assert.equal(validateGeminiSafetySettings('{}').valid, true)
    assert.equal(
      validateGeminiSafetySettings(
        '{"default":"BLOCK_ONLY_HIGH","HARM_CATEGORY_HATE_SPEECH":""}'
      ).valid,
      true
    )
  })

  for (const value of [
    '',
    ' \n ',
    'null',
    '[]',
    '["OFF"]',
    '"OFF"',
    '{"default":null}',
    '{"default":0}',
    '{"default":false}',
    '{"default":{}}',
    '{"default":"INVALID"}',
    '{"default":"off"}',
    '{"default":" OFF "}',
    '{"default":',
    '{} {}',
  ]) {
    test(`rejects invalid safety configuration: ${value}`, () => {
      const result = validateGeminiSafetySettings(value)
      assert.equal(result.valid, false)
      assert.ok(result.message, 'invalid input must have a field error')
    })
  }
})
