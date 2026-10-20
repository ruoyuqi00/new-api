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
import * as z from 'zod'

const encoder = new TextEncoder()

export function createPromptRoutingSchemas(t: (key: string) => string) {
  const scope = z
    .array(
      z
        .string()
        .min(1)
        .refine(
          (value) =>
            value === value.trim() && encoder.encode(value).length <= 256,
          t('Select explicit groups and models')
        )
    )
    .min(1, t('Select at least one item'))
    .max(128, t('Select up to 128 items'))
  const rule = z.object({
    name: z
      .string()
      .trim()
      .min(1, t('Rule name is required'))
      .refine(
        (value) => encoder.encode(value).length <= 128,
        t('Rule name must not exceed 128 bytes')
      ),
    enabled: z.boolean(),
    priority: z
      .number({
        error: t('Priority must be an integer between -1000000 and 1000000'),
      })
      .int(t('Priority must be an integer between -1000000 and 1000000'))
      .min(
        -1000000,
        t('Priority must be an integer between -1000000 and 1000000')
      )
      .max(
        1000000,
        t('Priority must be an integer between -1000000 and 1000000')
      ),
    groups: scope,
    models: scope,
    match_type: z.enum(['contains', 'regex']),
    pattern: z
      .string()
      .refine(
        (value) =>
          value.trim().length > 0 && encoder.encode(value).length <= 4096,
        t('Enter a pattern up to 4096 bytes')
      ),
    case_sensitive: z.boolean(),
    channel_ids: z
      .array(z.number().int().positive())
      .min(1, t('Select 1 to 32 target channels'))
      .max(32, t('Select 1 to 32 target channels'))
      .refine(
        (values) => new Set(values).size === values.length,
        t('Target channels must be unique')
      ),
  })
  const rules = z
    .array(rule)
    .max(100, t('Prompt routing supports up to 100 rules'))
    .superRefine((values, context) => {
      const names = new Set<string>()
      for (const [index, value] of values.entries()) {
        if (names.has(value.name)) {
          context.addIssue({
            code: 'custom',
            path: [index, 'name'],
            message: t('Rule names must be unique'),
          })
        }
        names.add(value.name)
      }
      if (encoder.encode(JSON.stringify(values)).length > 256 * 1024) {
        context.addIssue({
          code: 'custom',
          message: t('Routing rules must not exceed 256 KiB'),
        })
      }
    })
  const tester = z.object({
    text: z
      .string()
      .min(1, t('Enter user text to test'))
      .refine(
        (value) => encoder.encode(value).length <= 1024 * 1024,
        t('Test text must not exceed 1 MiB')
      ),
    group: z.string().min(1, t('Select a group')),
    model: z.string().min(1, t('Select a model')),
  })
  return { rule, rules, tester }
}

export type PromptRoutingRule = z.infer<
  ReturnType<typeof createPromptRoutingSchemas>['rule']
>
export type PromptRoutingTestValues = z.infer<
  ReturnType<typeof createPromptRoutingSchemas>['tester']
>

export const EMPTY_PROMPT_ROUTING_RULE: PromptRoutingRule = {
  name: '',
  enabled: true,
  priority: 0,
  groups: [],
  models: [],
  match_type: 'contains',
  pattern: '',
  case_sensitive: false,
  channel_ids: [],
}
