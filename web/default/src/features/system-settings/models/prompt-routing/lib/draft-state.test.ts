import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import { refreshPromptRoutingDraft } from './draft-state'
import type { PromptRoutingRule } from './schema'

const writing: PromptRoutingRule = {
  id: '',
  name: 'Writing',
  enabled: true,
  limit_enabled: false,
  max_requests: 0,
  priority: 0,
  groups: ['default'],
  models: ['gpt-4.1'],
  match_type: 'contains',
  pattern: 'write',
  case_sensitive: false,
  channel_ids: [2, 1],
}
const summary: PromptRoutingRule = {
  ...writing,
  name: 'Summary',
  pattern: 'summarize',
}
const rules = [writing, summary]
const baseline = JSON.stringify(rules)

describe('prompt routing concurrent draft editing', () => {
  test('preserves the editor target when remote rules are reordered and inserted', () => {
    const local = { rules, baseline, conflict: false }
    const remote = [{ ...writing, name: 'Inserted' }, summary, writing]
    const refreshed = refreshPromptRoutingDraft(local, remote, true)

    assert.equal(refreshed.conflict, true)
    assert.equal(refreshed.rules[0]?.name, 'Writing')
    assert.deepEqual(refreshed.rules, [writing, summary])
    assert.equal(refreshed.baseline, baseline)
  })

  test('keeps a detected conflict until explicit discard even after the editor closes', () => {
    const local = { rules, baseline, conflict: true }
    const refreshed = refreshPromptRoutingDraft(local, rules, false)

    assert.equal(refreshed.conflict, true)
    assert.deepEqual(refreshed.rules, [writing, summary])
  })

  test('refreshes clean rules when no editor is open', () => {
    const remote = [summary, writing]
    const refreshed = refreshPromptRoutingDraft(
      { rules, baseline, conflict: false },
      remote,
      false
    )

    assert.deepEqual(refreshed.rules, [summary, writing])
    assert.equal(refreshed.baseline, JSON.stringify([summary, writing]))
    assert.equal(refreshed.conflict, false)
  })

  test('does not flag equivalent saved rules while editing', () => {
    const refreshed = refreshPromptRoutingDraft(
      { rules, baseline, conflict: false },
      rules,
      true
    )

    assert.equal(refreshed.conflict, false)
    assert.deepEqual(refreshed.rules, [writing, summary])
  })

  test('protects applied local edits and acknowledges a matching completed save', () => {
    const changedRules = [{ ...writing, pattern: 'draft text' }, summary]
    const local = { rules: changedRules, baseline, conflict: false }
    const conflicted = refreshPromptRoutingDraft(
      local,
      [summary, writing],
      false
    )
    assert.equal(conflicted.conflict, true)
    assert.equal(conflicted.rules[0]?.pattern, 'draft text')

    const acknowledged = refreshPromptRoutingDraft(local, changedRules, false)
    assert.equal(acknowledged.conflict, false)
    assert.equal(acknowledged.baseline, JSON.stringify(changedRules))
  })
})
