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
export const CLAUDE_CACHE_MULTIPLIER_ERROR =
  'Claude cache token multiplier must be greater than 0 and at most 100.'
export const CLAUDE_INPUT_OUTPUT_MULTIPLIER_ERROR =
  'Claude input/output token multiplier must be greater than 0 and at most 100.'

export function normalizeClaudeCacheMultiplier(value: unknown): number {
  if (value === undefined || value === null) return 1
  if (
    typeof value !== 'number' ||
    !Number.isFinite(value) ||
    value <= 0 ||
    value > 100
  ) {
    throw new Error(CLAUDE_CACHE_MULTIPLIER_ERROR)
  }
  return value
}

export function normalizeClaudeInputOutputMultiplier(value: unknown): number {
  if (value === undefined || value === null) return 1
  if (
    typeof value !== 'number' ||
    !Number.isFinite(value) ||
    value <= 0 ||
    value > 100
  ) {
    throw new Error(CLAUDE_INPUT_OUTPUT_MULTIPLIER_ERROR)
  }
  return value
}

export function parseChannelExtraSettings(
  raw: string | null | undefined
): Record<string, unknown> {
  if (!raw?.trim()) return {}
  const parsed: unknown = JSON.parse(raw)
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error('Invalid JSON')
  }
  return parsed as Record<string, unknown>
}

export function mergeChannelExtraSettings(
  raw: string | null | undefined,
  fields: Record<string, unknown>
): Record<string, unknown> {
  return {
    ...parseChannelExtraSettings(raw),
    ...fields,
    claude_cache_token_multiplier: normalizeClaudeCacheMultiplier(
      fields.claude_cache_token_multiplier
    ),
    claude_input_output_token_multiplier: normalizeClaudeInputOutputMultiplier(
      fields.claude_input_output_token_multiplier
    ),
  }
}
