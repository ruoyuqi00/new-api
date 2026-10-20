import assert from 'node:assert/strict'
import { test } from 'node:test'

import { ensurePromptRoutingCounterId } from './rule-identity'
import { EMPTY_PROMPT_ROUTING_RULE } from './schema'

test('assigns an ID when a legacy rule gets a cap and retains it across renames and switches', () => {
  const limited = ensurePromptRoutingCounterId({
    ...EMPTY_PROMPT_ROUTING_RULE,
    name: 'Writing',
    limit_enabled: true,
    max_requests: 5,
  })
  assert.match(limited.id, /^[a-z0-9_-]{1,64}$/)
  const disabled = ensurePromptRoutingCounterId({
    ...limited,
    name: 'Renamed',
    enabled: false,
    limit_enabled: false,
  })
  assert.equal(disabled.id, limited.id)
  assert.equal(
    ensurePromptRoutingCounterId({
      ...disabled,
      enabled: true,
      limit_enabled: true,
    }).id,
    limited.id
  )
})

test('does not invent a counter ID for an unlimited legacy rule', () => {
  assert.equal(ensurePromptRoutingCounterId(EMPTY_PROMPT_ROUTING_RULE).id, '')
})
