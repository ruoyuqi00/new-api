import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import {
  filterApiKeyGroupOptions,
  getApiKeyGroupSections,
} from './api-key-group-protocols.ts'

const options = [
  {
    value: 'claude',
    label: 'Claude MAX',
    protocols: ['openai', 'claude'] as const,
    modelFamilies: ['claude'] as const,
    endpointPaths: ['/v1/messages', '/v1/chat/completions'],
  },
  {
    value: 'gpt',
    label: 'GPT PRO',
    protocols: ['openai'] as const,
    modelFamilies: ['gpt'] as const,
  },
  {
    value: 'gemini',
    label: 'Gemini',
    protocols: ['openai', 'gemini'] as const,
    modelFamilies: ['gemini'] as const,
  },
  {
    value: 'mixed',
    label: 'Mixed group',
    protocols: ['openai'] as const,
    modelFamilies: ['gpt', 'claude'] as const,
  },
  {
    value: 'china',
    label: '国模按量',
    ratio: 0.3,
    protocols: ['openai', 'claude'] as const,
    modelFamilies: ['other'] as const,
  },
  { value: 'legacy', label: 'Legacy group' },
]

describe('API key group model family filtering', () => {
  test('groups the all view without duplicating mixed or unclassified options', () => {
    assert.deepEqual(
      getApiKeyGroupSections(options).map((section) => ({
        family: section.family,
        values: section.options.map((o) => o.value),
      })),
      [
        { family: 'gpt', values: ['gpt'] },
        { family: 'claude', values: ['claude'] },
        { family: 'gemini', values: ['gemini'] },
        { family: 'other', values: ['china', 'legacy'] },
        { family: 'mixed', values: ['mixed'] },
      ]
    )
  })
  test('keeps Claude and Gemini compatibility out of the GPT family', () => {
    assert.deepEqual(
      filterApiKeyGroupOptions(options, 'gpt', '').map((o) => o.value),
      ['gpt', 'mixed']
    )
    assert.deepEqual(
      filterApiKeyGroupOptions(options, 'claude', '').map((o) => o.value),
      ['claude', 'mixed']
    )
    assert.deepEqual(
      filterApiKeyGroupOptions(options, 'gemini', '').map((o) => o.value),
      ['gemini']
    )
  })

  test('searches endpoints and ratios within the selected family', () => {
    assert.deepEqual(
      filterApiKeyGroupOptions(options, 'claude', 'CHAT/COMPLETIONS').map(
        (o) => o.value
      ),
      ['claude']
    )
    assert.deepEqual(
      filterApiKeyGroupOptions(options, 'gpt', 'CHAT/COMPLETIONS'),
      []
    )
    assert.deepEqual(
      filterApiKeyGroupOptions(options, 'all', '0.3').map((o) => o.value),
      ['china']
    )
  })

  test('recognizes legacy named groups without assuming OpenAI compatibility means GPT', () => {
    const legacy = [
      {
        value: 'gpt-image-2',
        label: 'gpt-image-2',
        protocols: ['openai', 'image'] as const,
      },
      { value: '专享GPT', label: '专享GPT', protocols: ['openai'] as const },
      {
        value: '专享Claude',
        label: '专享Claude',
        protocols: ['openai', 'claude'] as const,
      },
      { value: 'unknown', label: 'Unknown', protocols: ['openai'] as const },
    ]
    assert.deepEqual(
      filterApiKeyGroupOptions(legacy, 'gpt', '').map((o) => o.value),
      ['专享GPT']
    )
    assert.deepEqual(
      filterApiKeyGroupOptions(legacy, 'image', '').map((o) => o.value),
      ['gpt-image-2']
    )
    assert.deepEqual(
      filterApiKeyGroupOptions(legacy, 'other', '').map((o) => o.value),
      ['unknown']
    )
  })
})
