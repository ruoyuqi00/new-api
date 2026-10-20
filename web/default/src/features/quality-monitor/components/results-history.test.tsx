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
import { test } from 'node:test'

import { renderToStaticMarkup } from 'react-dom/server'

import i18n from '@/i18n/config'

import type { QualityMonitorResult } from '../types'
import { ResultsHistory } from './results-history'

const result: QualityMonitorResult = {
  id: 1,
  plan_id: 1,
  plan_name: 'Animation',
  group: 'alpha',
  model: 'claude-opus-5-5',
  question_id: 'draw',
  prompt: 'Draw a cycling pelican',
  expected_answer: '',
  answer: '<svg><text>private-source-marker</text></svg>',
  status: 'ungraded',
  duration_ms: 1000,
  created_at: 1792480040,
  answer_truncated: false,
  reasoning_effort: 'high',
  channel_id: 2649,
  error: 'private-error',
  actual_response_model: 'private-model',
  prompt_routing_rule_name: 'private-rule',
}
const props = {
  items: [result],
  total: 1,
  page: 1,
  pageSize: 20,
  isAdmin: false,
  isFetching: false,
  onPageChange: () => {},
}

test('shows artwork cards with an accessible enlarge action and metadata for users', async () => {
  await i18n.changeLanguage('en')
  const markup = renderToStaticMarkup(<ResultsHistory {...props} />)
  assert.match(markup, /Latest probe/)
  assert.match(markup, /Enlarge result/)
  assert.match(markup, /claude-opus-5-5/)
  assert.match(markup, /<time/)
  assert.doesNotMatch(
    markup,
    /private-source-marker|2649|private-error|private-model|private-rule|Review answer|View source/
  )
})

test('text answers remain visible in the gallery without requiring expansion', () => {
  const markup = renderToStaticMarkup(
    <ResultsHistory
      {...props}
      items={[
        {
          ...result,
          prompt: 'How many candies are needed?',
          answer: '（21个）',
          status: 'passed',
        },
      ]}
    />
  )
  assert.match(markup, /（21个）/)
  assert.match(markup, /Passed/)
})

test('does not show explanatory prose or artifact links in artwork cards', () => {
  const markup = renderToStaticMarkup(
    <ResultsHistory
      {...props}
      items={[
        {
          ...result,
          prompt: '生成一个循环动画',
          answer: 'extra-response-marker https://claude.ai/artifact/example',
        },
      ]}
    />
  )
  assert.match(markup, /No complete HTML or SVG was returned/)
  assert.doesNotMatch(markup, /extra-response-marker|claude\.ai|Actual answer/)
})

test('truncated artwork is represented by a preview placeholder instead of public source', () => {
  const markup = renderToStaticMarkup(
    <ResultsHistory
      {...props}
      items={[
        {
          ...result,
          answer: '<html><body>private-incomplete-source',
          answer_truncated: true,
        },
      ]}
    />
  )
  assert.match(markup, /Animation preview unavailable/)
  assert.doesNotMatch(markup, /private-incomplete-source/)
})

test('keeps failed calls visible as failed calls rather than successful artwork', () => {
  const markup = renderToStaticMarkup(
    <ResultsHistory
      {...props}
      items={[{ ...result, answer: '', status: 'error' }]}
    />
  )
  assert.match(markup, /Call failed/)
  assert.doesNotMatch(markup, /private-error|<iframe/)
})
