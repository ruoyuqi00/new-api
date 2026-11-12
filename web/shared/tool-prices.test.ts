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
  parseToolPrices,
  toolPriceRowsToObject,
  toolPricesToRows,
  mergeToolPriceRows,
} from './tool-prices'

describe('tool price administrator inputs', () => {
  test('preserves explicit zero, model overrides, and an empty reset', () => {
    assert.deepEqual(
      parseToolPrices('{"web_search":0,"tool_search:claude-opus*":2.5}'),
      {
        web_search: 0,
        'tool_search:claude-opus*': 2.5,
      }
    )
    assert.deepEqual(parseToolPrices('{}'), {})
  })

  test('rejects duplicate JSON properties including escaped spellings', () => {
    assert.throws(
      () => parseToolPrices('{"web_search":1,"web_search":0}'),
      /Duplicate tool identifiers/
    )
    assert.throws(
      () => parseToolPrices('{"web_search":1,"web_\\u0073earch":0}'),
      /Duplicate tool identifiers/
    )
  })

  test('rejects invalid price types and key patterns before save', () => {
    for (const json of [
      'null',
      '[]',
      '{"web_search":"1"}',
      '{"web_search":null}',
      '{"web_search":-1}',
      '{"web_search":1e309}',
    ]) {
      assert.throws(() => parseToolPrices(json))
    }
    for (const key of [
      '',
      ' web_search',
      'web_search:',
      'web_search:gpt*extra',
      'web_search:gpt:extra',
      'web_search:gpt\n',
    ]) {
      assert.throws(() => parseToolPrices(JSON.stringify({ [key]: 1 })))
    }
    assert.deepEqual(parseToolPrices('{"web_search:vendor/gpt@high*":0}'), {
      'web_search:vendor/gpt@high*': 0,
    })
  })

  test('visual rows cannot silently drop blanks, invalid prices, or duplicate keys', () => {
    assert.throws(() =>
      toolPriceRowsToObject([{ id: '1', key: '', price: '0' }])
    )
    assert.throws(() =>
      toolPriceRowsToObject([{ id: '1', key: 'web_search', price: '' }])
    )
    assert.throws(() =>
      toolPriceRowsToObject([{ id: '1', key: 'web_search', price: 'Infinity' }])
    )
    assert.throws(() =>
      toolPriceRowsToObject([
        { id: '1', key: 'web_search', price: '1' },
        { id: '2', key: 'web_search', price: '0' },
      ])
    )
  })

  test('display inherits backend defaults while only explicit overrides are saved', () => {
    const defaults = { web_search: 10, tool_search: 0 }
    const rows = toolPricesToRows({ web_search: 0 })
    const displayed = mergeToolPriceRows(defaults, rows)
    assert.equal(displayed.find((row) => row.key === 'web_search')?.price, '0')
    assert.equal(
      displayed.find((row) => row.key === 'web_search')?.inherited,
      false
    )
    assert.equal(
      displayed.find((row) => row.key === 'tool_search')?.inherited,
      true
    )
    assert.deepEqual(toolPriceRowsToObject(rows), { web_search: 0 })
    assert.equal(
      mergeToolPriceRows(defaults, []).find((row) => row.key === 'web_search')
        ?.price,
      '10'
    )
    assert.deepEqual(toolPriceRowsToObject([]), {})
  })
})

test('does not accept a per-tool image price that settlement would ignore', () => {
  assert.throws(
    () => parseToolPrices('{"image_generation":1}'),
    /model resolution pricing/
  )
  assert.throws(
    () => parseToolPrices('{"image_generation:gpt-image*":1}'),
    /model resolution pricing/
  )
})

test('editing an inherited value retains its row position and input identity', () => {
  const defaults = { web_search: 10, file_search: 2.5 }
  const before = mergeToolPriceRows(defaults, [])
  const edited = { id: before[0].id, key: before[0].key, price: '0' }
  const after = mergeToolPriceRows(defaults, [edited])
  assert.equal(after[0].id, before[0].id)
  assert.equal(after[0].key, 'web_search')
  assert.equal(after[0].price, '0')
  assert.equal(after[0].inherited, false)
  assert.equal(after[1].key, 'file_search')
  const duplicated = mergeToolPriceRows(defaults, [
    edited,
    { ...edited, id: 'second' },
  ])
  assert.equal(duplicated.filter((row) => row.key === 'web_search').length, 2)
})
