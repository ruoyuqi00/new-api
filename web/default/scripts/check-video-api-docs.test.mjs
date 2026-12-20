import { describe, expect, test } from 'bun:test'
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
import { readFileSync } from 'node:fs'

import { checkDocument, checkParity } from './check-video-api-docs.mjs'

const english = readFileSync(
  new URL('../public/developer-docs/yucore-api.en.md', import.meta.url),
  'utf8'
)

describe('video API documentation checker', () => {
  test('checks the inventory and parameter requirements of the published catalog', () => {
    const contract = checkDocument('yucore-api.en.md', english)
    expect(contract.videoCapabilities).toContain('MAGI-2-TE')
    expect(contract.videoCapabilities).toContain('happywan-TE')
    expect(contract.videoCapabilities).toContain('pixverse-v7-TE-s')
    expect(contract.videoCapabilities).not.toContain('MAGI-2-s')

    const changed = english.replace(
      /(<summary>happywan-TE<\/summary>[\s\S]*?\| `duration` \| `integer` \| )Yes/,
      '$1Optional'
    )
    expect(() => checkDocument('changed.md', changed)).toThrow(
      'VIDEO_CAPABILITY_MISMATCH'
    )
  })

  test('rejects a missing active video row', () => {
    const changed = english.replace(/^\| \[`pixverse-v7-TE-s`\].*\n/m, '')
    expect(() => checkDocument('missing.md', changed)).toThrow(
      'MODEL_SET_MISMATCH'
    )
  })

  test('rejects links to a different model', () => {
    const changed = english.replace(
      'https://yuaiapi.com/pricing/pixverse-v7-TE-s)',
      'https://yuaiapi.com/pricing/MAGI-2-TE)'
    )
    expect(() => checkDocument('link.md', changed)).toThrow(
      'PRICING_LINK_MISMATCH'
    )
  })

  test('requires the live pricing page link', () => {
    const changed = english.replaceAll('](/pricing)', '](https://example.com)')
    expect(() => checkDocument('no-pricing-link.md', changed)).toThrow(
      'PRICING_LINK_MISMATCH'
    )
  })

  test('rejects invalid JSON examples', () => {
    const changed = english.replace(/```json\s*\{/, '```json\n{invalid:')
    expect(() => checkDocument('invalid-json.md', changed)).toThrow(
      'INVALID_JSON'
    )
  })

  test('rejects internal dependency wording', () => {
    expect(() => checkDocument('private.md', `${english}\n上游账号`)).toThrow(
      'PRIVATE_CONTENT'
    )
  })

  test('requires normalized contracts to match', () => {
    const validContract = checkDocument('valid.md', english)
    const changedContract = {
      ...validContract,
      statuses: [...validContract.statuses, 'unexpected'],
    }
    expect(() =>
      checkParity([validContract, validContract, changedContract])
    ).toThrow('DOCUMENT_PARITY_MISMATCH')
  })
})
