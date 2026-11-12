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
export type ToolPriceRow = { id: string; key: string; price: string }
export type ToolPriceDisplayRow = ToolPriceRow & { inherited: boolean }

const TOOL_PRICE_KEY = /^[A-Za-z0-9_.-]+(?::[^\s:*]+\*?)?$/

function validateToolPrices(value: unknown): Record<string, number> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    throw new Error('Tool prices must be a JSON object.')
  }
  for (const [key, price] of Object.entries(value)) {
    if (key.split(':', 1)[0] === 'image_generation') {
      throw new Error(
        'Image generation uses model resolution pricing, not per-tool prices.'
      )
    }
    if (!TOOL_PRICE_KEY.test(key) || /\p{Cc}/u.test(key)) {
      throw new Error(
        'Use tool_name or tool_name:model-prefix* without spaces.'
      )
    }
    if (typeof price !== 'number' || !Number.isFinite(price) || price < 0) {
      throw new Error('Tool prices must be finite nonnegative numbers.')
    }
  }
  return value as Record<string, number>
}

export function parseToolPrices(text: string): Record<string, number> {
  let value: unknown
  try {
    value = JSON.parse(text)
  } catch {
    throw new Error('Invalid JSON')
  }
  const prices = validateToolPrices(value)
  // Price values are numbers, so every quoted token followed by a colon is a
  // property name. Decode escapes to reject duplicate spellings as well.
  const names = new Set<string>()
  for (const match of text.matchAll(/"(?:[^"\\]|\\.)*"\s*:/g)) {
    const key = JSON.parse(match[0].replace(/\s*:$/, '')) as string
    if (names.has(key)) {
      throw new Error('Duplicate tool identifiers are not allowed.')
    }
    names.add(key)
  }
  return prices
}

export function toolPriceRowsToObject(
  rows: ToolPriceRow[]
): Record<string, number> {
  const entries: [string, number][] = []
  const names = new Set<string>()
  for (const row of rows) {
    if (names.has(row.key)) {
      throw new Error('Duplicate tool identifiers are not allowed.')
    }
    names.add(row.key)
    if (row.price.trim() === '') {
      throw new Error('Tool prices must be finite nonnegative numbers.')
    }
    entries.push([row.key, Number(row.price)])
  }
  return validateToolPrices(Object.fromEntries(entries))
}

export function toolPricesToRows(
  prices: Record<string, number>
): ToolPriceRow[] {
  return Object.entries(prices).map(([key, price]) => ({
    id: `override:${key}`,
    key,
    price: String(price),
  }))
}

export function mergeToolPriceRows(
  defaults: Record<string, number>,
  rows: ToolPriceRow[]
): ToolPriceDisplayRow[] {
  const displayedOverrides = new Set<string>()
  return [
    ...Object.entries(defaults).map(([key, price]) => {
      const override = rows.find((row) => row.key === key)
      if (override) {
        displayedOverrides.add(override.id)
        return { ...override, inherited: false }
      }
      return {
        id: `default:${key}`,
        key,
        price: String(price),
        inherited: true,
      }
    }),
    ...rows
      .filter((row) => !displayedOverrides.has(row.id))
      .map((row) => ({ ...row, inherited: false })),
  ]
}
