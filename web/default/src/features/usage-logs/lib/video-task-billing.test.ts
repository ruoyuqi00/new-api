import assert from 'node:assert/strict'
import { describe, it } from 'node:test'

import { getVideoTaskCharge } from './video-task-billing.ts'

describe('getVideoTaskCharge', () => {
  it('shows the settled amount instead of the original reservation', () => {
    assert.deepEqual(
      getVideoTaskCharge({
        state: 'settled',
        reserved_quota: 800,
        final_quota: 500,
        refunded_quota: 300,
      }),
      { quota: 500, label: 'Final charge' }
    )
  })

  it('preserves a settled zero charge and does not infer an unknown charge', () => {
    assert.deepEqual(
      getVideoTaskCharge({
        state: 'settled',
        reserved_quota: 800,
        final_quota: 0,
      }),
      { quota: 0, label: 'Final charge' }
    )
    assert.equal(
      getVideoTaskCharge({ state: 'unknown', reserved_quota: 800 }),
      undefined
    )
  })

  it('shows only a pending reservation before settlement', () => {
    assert.deepEqual(
      getVideoTaskCharge({ state: 'pending', reserved_quota: 800 }),
      { quota: 800, label: 'Reserved' }
    )
  })
})
