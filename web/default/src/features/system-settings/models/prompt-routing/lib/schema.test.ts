import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import { createPromptRoutingSchemas } from './schema'

const schemas = createPromptRoutingSchemas((key) => key)
const rule = {
  name: 'Writing',
  enabled: true,
  priority: 0,
  groups: ['default'],
  models: ['gpt-4.1'],
  match_type: 'contains' as const,
  pattern: 'write',
  case_sensitive: false,
  channel_ids: [2, 1],
}

describe('prompt routing draft validation', () => {
  test('preserves target order and delegates Go regex validation to the server', () => {
    const parsed = schemas.rules.parse([
      { ...rule, match_type: 'regex', pattern: '(?i)write' },
    ])
    assert.deepEqual(parsed[0]?.channel_ids, [2, 1])
    assert.equal(parsed[0]?.pattern, '(?i)write')
  })

  const invalidCases = [
    { name: 'empty groups', changes: { groups: [] } },
    { name: 'empty models', changes: { models: [] } },
    { name: 'empty targets', changes: { channel_ids: [] } },
    { name: 'duplicate target', changes: { channel_ids: [1, 1] } },
    { name: 'zero target', changes: { channel_ids: [0] } },
    {
      name: 'too many targets',
      changes: {
        channel_ids: Array.from({ length: 33 }, (_, index) => index + 1),
      },
    },
    { name: 'fractional priority', changes: { priority: 0.5 } },
    { name: 'priority out of range', changes: { priority: 1000001 } },
    { name: 'blank pattern', changes: { pattern: '  ' } },
    { name: 'pattern byte limit', changes: { pattern: '字'.repeat(1366) } },
    { name: 'name byte limit', changes: { name: '字'.repeat(43) } },
  ]
  for (const entry of invalidCases) {
    test(`rejects ${entry.name}`, () => {
      assert.equal(
        schemas.rules.safeParse([{ ...rule, ...entry.changes }]).success,
        false
      )
    })
  }

  test('rejects duplicate trimmed names and arrays above 100 rules', () => {
    assert.equal(
      schemas.rules.safeParse([rule, { ...rule, name: ' Writing ' }]).success,
      false
    )
    assert.equal(
      schemas.rules.safeParse(
        Array.from({ length: 101 }, (_, index) => ({
          ...rule,
          name: String(index),
        }))
      ).success,
      false
    )
  })
})
