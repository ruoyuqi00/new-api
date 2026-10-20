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
  test('normalizes legacy rules to unlimited without inventing a counter ID', () => {
    const normalized = schemas.rules.parse([rule])[0]
    assert.equal(normalized?.id, '')
    assert.equal(normalized?.limit_enabled, false)
    assert.equal(normalized?.max_requests, 0)
  })

  test('accepts an enabled cap with a stable ID and preserves it when disabled', () => {
    const limited = {
      ...rule,
      id: 'customer-rule_1',
      limit_enabled: true,
      max_requests: 1000000,
    }
    const normalized = schemas.rules.parse([limited])[0]
    assert.equal(normalized?.id, 'customer-rule_1')
    assert.equal(normalized?.max_requests, 1000000)
    assert.equal(
      schemas.rules.safeParse([
        { ...limited, id: 'x'.repeat(64), max_requests: 1 },
      ]).success,
      true
    )
    const disabled = schemas.rules.parse([
      { ...limited, limit_enabled: false, name: 'Renamed' },
    ])[0]
    assert.equal(disabled?.id, 'customer-rule_1')
    assert.equal(disabled?.max_requests, 1000000)
  })

  const invalidLimits = [
    { name: 'missing stable ID', changes: { id: '' } },
    { name: 'zero request cap', changes: { max_requests: 0 } },
    { name: 'fractional request cap', changes: { max_requests: 1.5 } },
    { name: 'request cap above maximum', changes: { max_requests: 1000001 } },
    { name: 'non-ASCII ID', changes: { id: '规则' } },
    { name: 'ID with spaces', changes: { id: 'rule 1' } },
    { name: 'ID above length limit', changes: { id: 'x'.repeat(65) } },
  ]
  for (const entry of invalidLimits) {
    test(`rejects limited rules with ${entry.name}`, () => {
      assert.equal(
        schemas.rules.safeParse([
          {
            ...rule,
            id: 'stable-rule',
            limit_enabled: true,
            max_requests: 1,
            ...entry.changes,
          },
        ]).success,
        false
      )
    })
  }

  test('rejects reused nonempty rule IDs even while their limits are off', () => {
    assert.equal(
      schemas.rules.safeParse([
        { ...rule, id: 'same-id', limit_enabled: false, max_requests: 0 },
        {
          ...rule,
          name: 'Other',
          id: 'same-id',
          limit_enabled: false,
          max_requests: 0,
        },
      ]).success,
      false
    )
  })

  test('rejects uppercase IDs instead of merging case variants into one counter', () => {
    const uppercase = {
      ...rule,
      id: 'RuleA',
      limit_enabled: true,
      max_requests: 5,
    }
    assert.equal(schemas.rule.safeParse(uppercase).success, false)
    assert.equal(
      schemas.rules.safeParse([
        uppercase,
        { ...uppercase, name: 'Other', id: 'rulea' },
      ]).success,
      false
    )
    assert.equal(
      schemas.rule.safeParse({ ...uppercase, limit_enabled: false }).success,
      false
    )
  })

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
