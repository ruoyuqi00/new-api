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
import { useTranslation } from 'react-i18next'

import type { TokenUsageAdjustment } from '../../types'

const usageRoots = [
  'usageMetadata',
  'response.usage',
  'usage',
  'message_start_usage',
]

function readCount(
  usage: TokenUsageAdjustment['upstream'],
  fields: string[]
): number | undefined {
  for (const root of usageRoots) {
    for (const field of fields) {
      const value = usage?.[root]?.[field]
      if (
        typeof value === 'number' &&
        Number.isSafeInteger(value) &&
        value >= 0
      ) {
        return value
      }
    }
  }
}

export function TokenUsageComparison(props: {
  adjustment: TokenUsageAdjustment
}) {
  const { t, i18n } = useTranslation()
  const adjustment = props.adjustment
  const formatter = new Intl.NumberFormat(i18n.resolvedLanguage, {
    maximumFractionDigits: 10,
  })
  const rows = [
    {
      label: t('Input Tokens'),
      fields: ['input_tokens', 'prompt_tokens', 'promptTokenCount'],
    },
    {
      label: t('Output Tokens'),
      fields: ['output_tokens', 'completion_tokens', 'candidatesTokenCount'],
    },
    {
      label: t('Thinking Tokens'),
      fields: [
        'thoughtsTokenCount',
        'output_tokens_details.reasoning_tokens',
        'completion_tokens_details.reasoning_tokens',
      ],
    },
    { label: t('Tool input tokens'), fields: ['toolUsePromptTokenCount'] },
    {
      label: t('Cache Read'),
      fields: [
        'cache_read_input_tokens',
        'input_tokens_details.cached_tokens',
        'prompt_tokens_details.cached_tokens',
        'prompt_cache_hit_tokens',
        'cachedContentTokenCount',
      ],
    },
    {
      label: t('Cache Creation'),
      fields: [
        'cache_creation_input_tokens',
        'input_tokens_details.cached_creation_tokens',
        'input_tokens_details.cache_write_tokens',
        'prompt_tokens_details.cached_creation_tokens',
        'prompt_tokens_details.cache_write_tokens',
      ],
    },
    {
      label: t('Cache Creation (5m)'),
      fields: [
        'cache_creation.ephemeral_5m_input_tokens',
        'claude_cache_creation_5_m_tokens',
      ],
    },
    {
      label: t('Cache Creation (1h)'),
      fields: [
        'cache_creation.ephemeral_1h_input_tokens',
        'claude_cache_creation_1_h_tokens',
      ],
    },
  ]
    .map(({ label, fields }) => ({
      label,
      upstream: readCount(adjustment.upstream, fields),
      adjusted: readCount(adjustment.adjusted, fields),
    }))
    .filter((row) => row.upstream != null || row.adjusted != null)
  const factors = [
    {
      label: t('Input/output token multiplier'),
      value: adjustment.input_output_multiplier,
    },
    { label: t('Cache token multiplier'), value: adjustment.multiplier },
  ].filter(({ value }) => typeof value === 'number' && Number.isFinite(value))

  return (
    <div className='min-w-0 space-y-2 text-xs'>
      {factors.length > 0 && (
        <dl className='flex flex-wrap gap-x-4 gap-y-1'>
          {factors.map(({ label, value }) => (
            <div key={label} className='flex items-baseline gap-1.5'>
              <dt className='text-muted-foreground'>{label}</dt>
              <dd className='font-medium tabular-nums'>
                ×{formatter.format(value ?? 1)}
              </dd>
            </div>
          ))}
        </dl>
      )}
      {rows.length > 0 && (
        <table className='w-full table-fixed text-left'>
          <thead className='text-muted-foreground border-b'>
            <tr>
              <th scope='col' className='w-2/5 py-1 font-medium'>
                {t('Tokens')}
              </th>
              <th scope='col' className='px-1 py-1 text-right font-medium'>
                {t('Upstream usage')}
              </th>
              <th scope='col' className='px-1 py-1 text-right font-medium'>
                {t('Adjusted usage')}
              </th>
            </tr>
          </thead>
          <tbody className='divide-y'>
            {rows.map((row) => (
              <tr key={row.label}>
                <th scope='row' className='py-1 font-normal'>
                  {row.label}
                </th>
                <td className='px-1 py-1 text-right tabular-nums'>
                  {row.upstream != null ? formatter.format(row.upstream) : '—'}
                </td>
                <td className='px-1 py-1 text-right font-medium tabular-nums'>
                  {row.adjusted != null ? formatter.format(row.adjusted) : '—'}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}
