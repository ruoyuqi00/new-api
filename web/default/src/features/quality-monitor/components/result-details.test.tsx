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
import { ResultDetails, ResultStatus } from './result-details'

const result: QualityMonitorResult = {
  id: 1,
  plan_id: 2,
  plan_name: 'Arithmetic',
  group: 'standard',
  model: 'gpt-6-astra',
  question_id: 'q1',
  prompt: 'What is 6 times 7?',
  expected_answer: '42',
  answer: '<script>alert("x")</script>\n41',
  status: 'failed',
  duration_ms: 1250,
  created_at: 1700000000,
  answer_truncated: true,
  reasoning_effort: 'high',
  channel_id: 7,
  error: 'private upstream error',
  actual_response_model: 'reported-model',
  estimated_quota: 12,
}

test('renders wrong answer separately from invocation failure and manual review', async () => {
  await i18n.changeLanguage('en')
  assert.match(
    renderToStaticMarkup(<ResultStatus status='failed' />),
    /Answer did not match/
  )
  assert.match(
    renderToStaticMarkup(<ResultStatus status='error' />),
    /Call failed/
  )
  assert.match(
    renderToStaticMarkup(<ResultStatus status='ungraded' />),
    /Needs review/
  )
})

test('shows complete prompt, reference and escaped actual answer with truncation notice', () => {
  const markup = renderToStaticMarkup(
    <ResultDetails result={result} isAdmin={false} />
  )
  assert.match(markup, /What is 6 times 7\?/)
  assert.match(markup, /42/)
  assert.match(
    markup,
    /&lt;script&gt;alert\(&quot;x&quot;\)&lt;\/script&gt;\n41/
  )
  assert.match(markup, /Answer truncated/)
  assert.match(markup, /This does not indicate an API failure/)
  assert.doesNotMatch(markup, /<script>/)
  assert.doesNotMatch(
    markup,
    /private upstream error|reported-model|Estimated quota/
  )
})

test('exposes channel, reported model and internal error only to administrators without estimates', () => {
  const markup = renderToStaticMarkup(<ResultDetails result={result} isAdmin />)
  assert.match(markup, /private upstream error/)
  assert.match(markup, /reported-model/)
  assert.doesNotMatch(markup, /Estimated cost|193620/)
})

test('opens artwork as a preview without exposing its source to users', () => {
  const artwork = {
    ...result,
    answer:
      '<!DOCTYPE html><html><body><canvas id="private-art-source"></canvas></body></html>',
  }
  const markup = renderToStaticMarkup(
    <ResultDetails result={artwork} isAdmin={false} />
  )
  assert.match(markup, /Animation preview/)
  assert.doesNotMatch(markup, /private-art-source|View source|Copy answer/)
})

test('does not expose incomplete generated HTML as public answer text', () => {
  const markup = renderToStaticMarkup(
    <ResultDetails
      result={{
        ...result,
        answer: '<html><body>incomplete-source-marker',
        answer_truncated: true,
      }}
      isAdmin={false}
    />
  )
  assert.doesNotMatch(markup, /incomplete-source-marker|Copy answer/)
  assert.match(markup, /Animation preview unavailable/)
})

test('hides non-artwork replies and links for animation questions from both audiences', () => {
  for (const isAdmin of [false, true]) {
    const markup = renderToStaticMarkup(
      <ResultDetails
        result={{
          ...result,
          prompt: '帮我用代码生成一个鹈鹕骑车的循环动画',
          answer: 'extra-response-marker https://claude.ai/artifact/example',
        }}
        isAdmin={isAdmin}
      />
    )
    assert.match(markup, /No complete HTML or SVG was returned/)
    assert.doesNotMatch(
      markup,
      /extra-response-marker|claude\.ai|Actual answer|Copy answer|View source/
    )
  }
})

test('keeps administrator source collapsed and displays only actual output token usage', () => {
  const artwork = {
    ...result,
    answer: '<svg><text>hidden-source-marker</text></svg>',
    estimated_quota: 193620,
    input_tokens: 18,
    output_tokens: 2500,
    reasoning_tokens: 900,
    cached_tokens: 0,
    usage_source: 'anthropic',
  }
  const markup = renderToStaticMarkup(
    <ResultDetails result={artwork} isAdmin />
  )
  assert.match(markup, /View source/)
  assert.doesNotMatch(markup, /hidden-source-marker|193620/)
  assert.doesNotMatch(
    markup,
    /Estimated cost|193620|Input tokens|Reasoning tokens|Cached tokens/
  )
  assert.match(markup, /2,500/)
  assert.doesNotMatch(markup, /anthropic|Usage source/)
  const publicMarkup = renderToStaticMarkup(
    <ResultDetails result={artwork} isAdmin={false} />
  )
  assert.doesNotMatch(
    publicMarkup,
    /Input tokens|Output tokens|anthropic|Estimated cost/
  )
})

test('does not report missing historical token usage as zero', () => {
  const markup = renderToStaticMarkup(<ResultDetails result={result} isAdmin />)
  assert.match(markup, /Token usage unavailable for this result/)
})

test('never presents locally estimated output counts as actual upstream usage', () => {
  const markup = renderToStaticMarkup(
    <ResultDetails
      result={{ ...result, output_tokens: 98765, usage_source: 'estimated' }}
      isAdmin
    />
  )
  assert.doesNotMatch(markup, /98,765|98765/)
  assert.match(markup, /Token usage unavailable for this result/)
})

test('shows manual verdict alongside the original automatic verdict without exposing private review notes', () => {
  const reviewed = {
    ...result,
    review_status: 'passed' as const,
    review_note: 'Private reviewer note',
    reviewed_at: 1700000010,
  }
  const publicMarkup = renderToStaticMarkup(
    <ResultDetails result={reviewed} isAdmin={false} />
  )
  assert.match(publicMarkup, /Manually reviewed/)
  assert.match(publicMarkup, /Passed/)
  assert.match(publicMarkup, /Automatic verdict/)
  assert.match(publicMarkup, /Answer did not match/)
  assert.doesNotMatch(publicMarkup, /Private reviewer note/)
  const adminMarkup = renderToStaticMarkup(
    <ResultDetails result={reviewed} isAdmin />
  )
  assert.match(adminMarkup, /Private reviewer note/)
})
