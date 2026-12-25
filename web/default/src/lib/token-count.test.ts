import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  buildProtocolExample,
  buildResponsesToolExample,
  buildTokenCountExample,
} from './token-count'

test('protocol examples distinguish discovery, streaming, and native Messages', () => {
  const baseURL = 'https://api.example.test/v1/'
  const path = '/v1beta/models/gemini-example-c'
  const get = buildProtocolExample(baseURL, 'gemini-example-c', path, 'GET')
  assert.ok(get.startsWith(`curl 'https://api.example.test${path}'`))
  assert.ok(!get.includes('--data-raw'))

  const stream = buildProtocolExample(
    baseURL,
    'gemini-example-c',
    `${path}:streamGenerateContent`,
    'POST'
  )
  assert.ok(
    stream.startsWith(
      `curl --no-buffer 'https://api.example.test${path}:streamGenerateContent?alt=sse'`
    )
  )
  assert.ok(
    stream.includes('"contents":[{"role":"user","parts":[{"text":"Hello"}]}]')
  )

  const claude = buildProtocolExample(
    baseURL,
    'claude-example',
    '/v1/messages',
    'POST'
  )
  assert.ok(claude.includes('anthropic-version: 2023-06-01'))
  assert.ok(claude.includes('"model":"claude-example","max_tokens":128'))

  const ws = buildProtocolExample(
    baseURL,
    'gpt-5.4',
    '/v1/responses',
    'GET',
    'websocket'
  )
  assert.ok(
    ws.startsWith("wscat --connect 'wss://api.example.test/v1/responses'")
  )
  assert.ok(ws.includes('"type":"response.create","model":"gpt-5.4"'))
})

test('token counting examples use the API origin and native request body', () => {
  const baseURL = 'https://api.example.test/v1/'
  for (const [model, path, body] of [
    [
      'gpt-test',
      '/v1/responses/input_tokens',
      '{"model":"gpt-test","input":"Hello"}',
    ],
    [
      "claude-team's-model",
      '/v1/messages/count_tokens',
      `{"model":"claude-team'\\''s-model","messages":[{"role":"user","content":"Hello"}]}`,
    ],
    [
      'gemini-test-c',
      '/v1beta/models/gemini-test-c:countTokens',
      '{"contents":[{"role":"user","parts":[{"text":"Hello"}]}]}',
    ],
  ]) {
    const command = buildTokenCountExample(baseURL, model, path)
    assert.ok(command.startsWith(`curl 'https://api.example.test${path}'`))
    assert.ok(command.includes('Authorization: Bearer $YUCORE_API_KEY'))
    assert.ok(command.endsWith(`--data-raw '${body}'`))
    assert.equal(
      command.includes('anthropic-version: 2023-06-01'),
      path === '/v1/messages/count_tokens'
    )
  }
})

test('Responses examples use the selected tool and an explicit shared store placeholder', () => {
  for (const tool of [
    'web_search_preview',
    'file_search',
    'code_interpreter',
  ] as const) {
    const command = buildResponsesToolExample(
      'https://api.example.test/v1/',
      'gpt-test',
      tool
    )
    assert.ok(
      command.startsWith("curl 'https://api.example.test/v1/responses'")
    )
    assert.ok(command.includes('Authorization: Bearer $YUCORE_API_KEY'))
    const body = JSON.parse(command.split("--data-raw '")[1].slice(0, -1))
    assert.equal(body.model, 'gpt-test')
    if (tool === 'file_search') {
      assert.deepEqual(body.tools, [
        { type: tool, vector_store_ids: ['vs_example'] },
      ])
      assert.equal(body.store, false)
    } else if (tool === 'code_interpreter') {
      assert.deepEqual(body.tools, [
        { type: tool, container: { type: 'auto', memory_limit: '1g' } },
      ])
      assert.equal(body.store, false)
    } else {
      assert.deepEqual(body.tools, [{ type: tool }])
    }
  }
})

test('native file uploads and tool examples use the right provider schema', () => {
  const origin = 'https://api.example.test'
  const gpt = buildProtocolExample(origin, 'gpt-5.4', '/v1/files')
  assert.ok(gpt.includes('purpose=user_data'))
  assert.ok(!gpt.includes('anthropic-version'))
  assert.ok(
    buildProtocolExample(origin, 'claude-fixture', '/v1/files').includes(
      'anthropic-version'
    )
  )
  assert.ok(
    buildResponsesToolExample(
      origin,
      'claude-fixture',
      'web_search',
      '/v1/messages'
    ).includes('web_search_20250305')
  )
  assert.ok(
    buildResponsesToolExample(
      origin,
      'gemini-fixture',
      'google_maps',
      '/v1beta/models/gemini-fixture:generateContent'
    ).includes('googleMaps')
  )
})
