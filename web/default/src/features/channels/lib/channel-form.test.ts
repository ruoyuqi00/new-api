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

import type { Channel } from '../types'
import {
  CHANNEL_FORM_DEFAULT_VALUES,
  channelFormSchema,
  transformFormDataToUpdatePayload,
  transformChannelToFormDefaults,
  transformFormDataToCreatePayload,
} from './channel-form'

describe('channel image dimension support', () => {
  test('persists and restores the selected image dimension capability', () => {
    const formData = {
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'image channel',
      key: 'test-key',
      models: 'gpt-image-2-1k',
      image_dimension_support: 'square' as const,
    }

    const payload = transformFormDataToCreatePayload(formData)
    const settings = JSON.parse(String(payload.channel.settings)) as Record<
      string,
      unknown
    >
    assert.equal(settings.image_dimension_support, 'square')

    const channel = {
      ...payload.channel,
      id: 42,
      status: 1,
      settings: payload.channel.settings,
      channel_info: { multi_key_mode: 'random' },
    } as unknown as Channel
    assert.equal(
      transformChannelToFormDefaults(channel).image_dimension_support,
      'square'
    )
  })

  test('normalizes the legacy ratio capability to the any-ratio option', () => {
    const channel = {
      id: 43,
      name: 'legacy image channel',
      type: 1,
      status: 1,
      settings: '{"image_dimension_support":"ratio"}',
      channel_info: { multi_key_mode: 'random' },
    } as unknown as Channel

    assert.equal(
      transformChannelToFormDefaults(channel).image_dimension_support,
      'any'
    )
  })
})

test('stores and clears shared vector stores with the native file search capability', () => {
  const formData = {
    ...CHANNEL_FORM_DEFAULT_VALUES,
    type: 1,
    name: 'native Responses',
    key: 'test-key',
    models: 'gpt-5.5',
    responses_hosted_tools: ['file_search', 'web_search'],
    responses_hosted_tool_models: {
      file_search: ['gpt-5.5'],
      web_search: ['gpt-5.5-mini'],
    },
    responses_file_search_store_ids: 'vs_first, vs_second, vs_first',
  }
  const payload = transformFormDataToCreatePayload(formData)
  const channel = {
    ...payload.channel,
    id: 46,
    status: 1,
    channel_info: { multi_key_mode: 'random' },
  } as unknown as Channel
  const restored = transformChannelToFormDefaults(channel)
  assert.deepEqual(restored.responses_hosted_tools, [
    'file_search',
    'web_search',
  ])
  assert.deepEqual(restored.responses_hosted_tool_models, {
    file_search: ['gpt-5.5'],
    web_search: ['gpt-5.5-mini'],
  })
  assert.equal(restored.responses_file_search_store_ids, 'vs_first, vs_second')

  const settings = transformFormDataToUpdatePayload(
    { ...restored, responses_hosted_tools: ['web_search'] },
    channel.id
  ).settings
  const saved = JSON.parse(String(settings)) as Record<string, unknown>
  assert.deepEqual(saved.responses_hosted_tools, ['web_search'])
  assert.deepEqual(saved.responses_hosted_tool_models, {
    web_search: ['gpt-5.5-mini'],
  })
  assert.equal(saved.responses_file_search_store_ids, undefined)
})

describe('channel client output limit control', () => {
  test('persists and restores the OpenAI output-limit override', () => {
    const formData = {
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'openai channel',
      type: 1,
      key: 'test-key',
      models: 'gpt-5.1',
      ignore_client_max_output_tokens: true,
    }

    const payload = transformFormDataToCreatePayload(formData)
    const settings = JSON.parse(String(payload.channel.settings)) as Record<
      string,
      unknown
    >
    assert.equal(settings.ignore_client_max_output_tokens, true)

    const channel = {
      ...payload.channel,
      id: 44,
      status: 1,
      settings: payload.channel.settings,
      channel_info: { multi_key_mode: 'random' },
    } as unknown as Channel
    assert.equal(
      transformChannelToFormDefaults(channel).ignore_client_max_output_tokens,
      true
    )
  })

  test('does not persist the OpenAI-only option for other channel types', () => {
    const formData = {
      ...CHANNEL_FORM_DEFAULT_VALUES,
      name: 'anthropic channel',
      type: 14,
      key: 'test-key',
      models: 'claude-sonnet-4-5',
      ignore_client_max_output_tokens: true,
    }

    const payload = transformFormDataToCreatePayload(formData)
    const settings = JSON.parse(String(payload.channel.settings)) as Record<
      string,
      unknown
    >
    assert.equal('ignore_client_max_output_tokens' in settings, false)
  })
})

test('persists the optional token counter for OpenAI channels and can turn it back off', () => {
  const enabled = {
    ...CHANNEL_FORM_DEFAULT_VALUES,
    type: 1,
    name: 'OpenAI count test',
    key: 'test-key',
    models: 'gpt-example',
    native_token_count_enabled: true,
  }
  const payload = transformFormDataToCreatePayload(enabled)
  const channel = {
    ...payload.channel,
    id: 48,
    status: 1,
    channel_info: { multi_key_mode: 'random' },
  } as unknown as Channel
  const restored = transformChannelToFormDefaults(channel)
  assert.equal(restored.native_token_count_enabled, true)
  const disabled = transformFormDataToUpdatePayload(
    { ...restored, native_token_count_enabled: false },
    channel.id
  )
  assert.equal(
    JSON.parse(String(disabled.settings)).native_token_count_enabled,
    false
  )
  const unsupported = transformFormDataToCreatePayload({ ...enabled, type: 57 })
  assert.equal(
    JSON.parse(String(unsupported.channel.settings)).native_token_count_enabled,
    undefined
  )
})

test('Gemini inherits native capabilities and saves channel-specific paid tools and shared stores', () => {
  const form = {
    ...CHANNEL_FORM_DEFAULT_VALUES,
    type: 24,
    name: 'Gemini',
    key: 'test-key',
    models: 'gemini-example-c',
  }
  const { channel } = transformFormDataToCreatePayload(form)
  const settings = JSON.parse(String(channel.settings))
  assert.equal(settings.native_token_count_enabled, undefined)
  assert.equal(settings.gemini_interactions_enabled, undefined)
  assert.equal(settings.gemini_google_search, false)
  assert.equal(settings.gemini_google_maps, false)
  const original = {
    ...channel,
    id: 49,
    status: 1,
    channel_info: { multi_key_mode: 'random' },
    settings: JSON.stringify({
      gemini_interactions_enabled: false,
      native_token_count_enabled: false,
      gemini_google_maps: true,
      gemini_file_search_stores: ['fileSearchStores/team'],
      future_flag: true,
    }),
  } as unknown as Channel
  const edit = transformChannelToFormDefaults(original)
  assert.equal(edit.gemini_google_maps, true)
  assert.equal(edit.gemini_file_search_stores, 'fileSearchStores/team')
  const updated = transformFormDataToUpdatePayload(
    {
      ...edit,
      gemini_google_maps: false,
      gemini_google_search: true,
      gemini_file_search_stores: 'fileSearchStores/team, fileSearchStores/team',
    },
    original.id
  )
  const saved = JSON.parse(String(updated.settings))
  assert.equal(saved.gemini_google_search, true)
  assert.equal(saved.gemini_google_maps, false)
  assert.deepEqual(saved.gemini_file_search_stores, ['fileSearchStores/team'])
  assert.equal(saved.gemini_interactions_enabled, false)
  assert.equal(saved.native_token_count_enabled, false)
  assert.equal(saved.future_flag, true)
  const other = transformFormDataToUpdatePayload(
    { ...edit, type: 1 },
    original.id
  )
  assert.equal(JSON.parse(String(other.settings)).gemini_google_maps, undefined)
  const invalid = channelFormSchema.safeParse({
    ...form,
    gemini_file_search_stores: 'fileSearchStores/team/other',
  })
  assert.equal(invalid.success, false)
  assert.ok(
    invalid.error?.issues.some(
      (issue) => issue.path[0] === 'gemini_file_search_stores'
    )
  )
})

describe('Claude cache multiplier channel form', () => {
  const setting = {
    proxy: 'socks5://proxy.test:1080',
    pass_through_body_enabled: true,
    future_flag: { preserve: true },
    claude_cache_token_multiplier: 1.2,
    claude_input_output_token_multiplier: 1.3,
    responses_websocket_enabled: true,
  }
  const channel = {
    id: 2695,
    status: 1,
    name: 'Claude fixture',
    type: 14,
    models: 'claude-opus',
    group: 'default',
    setting: JSON.stringify(setting),
    channel_info: { multi_key_mode: 'random' },
  } as unknown as Channel

  test('loads and saves multiplier alongside proxy, passthrough and unknown settings', () => {
    const defaults = transformChannelToFormDefaults(channel)
    assert.equal(defaults.claude_cache_token_multiplier, 1.2)
    assert.equal(defaults.claude_input_output_token_multiplier, 1.3)
    assert.equal(defaults.responses_websocket_enabled, true)
    const update = transformFormDataToUpdatePayload(
      { ...defaults, remark: 'unrelated edit' },
      channel.id
    )
    assert.deepEqual(JSON.parse(String(update.setting)), {
      force_format: false,
      thinking_to_content: false,
      system_prompt: '',
      system_prompt_override: false,
      ...setting,
    })
  })

  test('setting one disables adjustment and cloning preserves the channel configuration', () => {
    const defaults = transformChannelToFormDefaults(channel)
    const update = transformFormDataToUpdatePayload(
      { ...defaults, claude_cache_token_multiplier: 1 },
      channel.id
    )
    const settings = JSON.parse(String(update.setting))
    assert.equal(settings.claude_cache_token_multiplier, 1)
    assert.deepEqual(settings.future_flag, setting.future_flag)
    const clone = transformFormDataToCreatePayload({
      ...defaults,
      name: 'cloned Claude fixture',
      key: 'fixture-key',
    })
    assert.equal(
      JSON.parse(String(clone.channel.setting)).claude_cache_token_multiplier,
      1.2
    )
    assert.deepEqual(
      JSON.parse(String(clone.channel.setting)).future_flag,
      setting.future_flag
    )
  })

  test('new, missing and null settings default to one', () => {
    assert.equal(CHANNEL_FORM_DEFAULT_VALUES.claude_cache_token_multiplier, 1)
    for (const raw of [
      undefined,
      '{}',
      '{"claude_cache_token_multiplier":null}',
    ]) {
      assert.equal(
        transformChannelToFormDefaults({ ...channel, setting: raw })
          .claude_cache_token_multiplier,
        1
      )
    }
  })

  test('loads and validates the independent input/output multiplier', () => {
    assert.equal(
      CHANNEL_FORM_DEFAULT_VALUES.claude_input_output_token_multiplier,
      1
    )
    const defaults = transformChannelToFormDefaults(channel)
    assert.equal(defaults.claude_input_output_token_multiplier, 1.3)
    const form = { ...defaults, key: 'fixture-key' }
    for (const value of [0, -1, 100.1, Infinity, Number.NaN]) {
      const parsed = channelFormSchema.safeParse({
        ...form,
        claude_input_output_token_multiplier: value,
      })
      assert.equal(parsed.success, false)
    }
    assert.equal(
      channelFormSchema.safeParse({
        ...form,
        claude_input_output_token_multiplier: 1.5,
      }).success,
      true
    )
  })

  test('rejects zero, negative and values above one hundred before saving', () => {
    const form = {
      ...transformChannelToFormDefaults(channel),
      key: 'fixture-key',
    }
    for (const value of [0, -1, 100.1, Infinity, Number.NaN]) {
      const parsed = channelFormSchema.safeParse({
        ...form,
        claude_cache_token_multiplier: value,
      })
      assert.equal(parsed.success, false)
      if (!parsed.success) {
        assert.ok(
          parsed.error.issues.some(
            (issue) => issue.path[0] === 'claude_cache_token_multiplier'
          )
        )
      }
    }
    for (const value of [0.5, 1, 1.2, 100]) {
      assert.equal(
        channelFormSchema.safeParse({
          ...form,
          claude_cache_token_multiplier: value,
        }).success,
        true
      )
    }
  })
})

test('native defaults survive edits and paid Claude grants stay on Claude', () => {
  const values = {
    ...CHANNEL_FORM_DEFAULT_VALUES,
    type: 14,
    name: 'Claude',
    key: 'local-fixture',
    models: 'claude-test',
    claude_hosted_tools: ['web_search'],
  }
  const { channel } = transformFormDataToCreatePayload(values)
  const settings = JSON.parse(String(channel.settings))
  assert.equal(settings.native_token_count_enabled, undefined)
  assert.deepEqual(settings.claude_hosted_tools, ['web_search'])
  const edit = transformChannelToFormDefaults({
    ...channel,
    id: 1,
    channel_info: { multi_key_mode: 'random' },
  } as unknown as Channel)
  assert.deepEqual(edit.claude_hosted_tools, ['web_search'])
  const gpt = transformFormDataToUpdatePayload({ ...edit, type: 1 }, 1)
  assert.equal(JSON.parse(String(gpt.settings)).claude_hosted_tools, undefined)
  assert.equal(
    JSON.parse(String(gpt.setting)).responses_websocket_enabled,
    undefined
  )
})
