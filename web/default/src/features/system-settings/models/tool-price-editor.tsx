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
import { Code2, Copy, Eye, Plus, Trash2 } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { StaticDataTable } from '@/components/data-table'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'

import {
  mergeToolPriceRows,
  parseToolPrices,
  toolPriceRowsToObject,
  toolPricesToRows,
  type ToolPriceDisplayRow,
} from '../../../../../shared/tool-prices'

type ToolPriceEditorProps = {
  defaults: Record<string, number>
  overrides: Record<string, number>
  saving: boolean
  onSave: (prices: Record<string, number>) => Promise<void>
}

export function ToolPriceEditor(props: ToolPriceEditorProps) {
  const { t } = useTranslation()
  const [mode, setMode] = useState<'visual' | 'json'>('visual')
  const [rows, setRows] = useState(() => toolPricesToRows(props.overrides))
  const [jsonText, setJsonText] = useState(() =>
    JSON.stringify(props.overrides, null, 2)
  )
  const nextRow = useRef(0)
  const draft = useMemo(() => {
    try {
      return {
        prices:
          mode === 'json'
            ? parseToolPrices(jsonText)
            : toolPriceRowsToObject(rows),
        error: '',
      }
    } catch (error) {
      return {
        prices: null,
        error: error instanceof Error ? error.message : 'Invalid JSON',
      }
    }
  }, [jsonText, mode, rows])
  const displayedRows = useMemo(
    () => mergeToolPriceRows(props.defaults, rows),
    [props.defaults, rows]
  )

  function updateRow(
    row: ToolPriceDisplayRow,
    field: 'key' | 'price',
    value: string
  ) {
    if (row.inherited) {
      const entry = {
        id: row.id,
        key: row.key,
        price: row.price,
        [field]: value,
      }
      setRows((current) => [...current, entry])
      return
    }
    setRows((current) =>
      current.map((entry) =>
        entry.id === row.id ? { ...entry, [field]: value } : entry
      )
    )
  }

  function toggleMode() {
    if (!draft.prices) return
    if (mode === 'visual') setJsonText(JSON.stringify(draft.prices, null, 2))
    else setRows(toolPricesToRows(draft.prices))
    setMode(mode === 'visual' ? 'json' : 'visual')
  }

  function restoreDefaults() {
    setRows([])
    setJsonText('{}')
  }

  return (
    <div className='space-y-4'>
      <Alert>
        <AlertDescription className='space-y-2 text-sm'>
          <p>
            {t(
              'Tool surcharges use actual upstream usage. Prices are in USD per 1,000 billable units and use the request group ratio.'
            )}
          </p>
          <p>
            {t(
              'Most tools use reported calls. x_search_posts uses posts, x_search_profiles uses profiles. code_execution uses reported requests, not container time.'
            )}
          </p>
          <p>
            {t(
              'Set a price to 0 to disable that surcharge. Token charges still apply. Unpriced local tools have no additional call fee.'
            )}
          </p>
          <p>
            {t(
              'Model overrides use tool_name:model-prefix*. The longest matching prefix takes priority, including a price of 0.'
            )}
          </p>
          <p>
            {t(
              'Inherited prices come from the server. Editing creates an override; deleting an override restores inheritance. JSON contains overrides only.'
            )}
          </p>
        </AlertDescription>
      </Alert>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap items-center gap-2'>
          {mode === 'visual' && (
            <Button
              variant='outline'
              size='sm'
              disabled={props.saving}
              onClick={() => {
                const entry = {
                  id: `new:${++nextRow.current}`,
                  key: '',
                  price: '0',
                }
                setRows((current) => [...current, entry])
              }}
            >
              <Plus aria-hidden='true' className='mr-2 h-4 w-4' />
              {t('Add override')}
            </Button>
          )}
          {mode === 'json' && (
            <Button
              variant='ghost'
              size='sm'
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(jsonText)
                  toast.success(t('Copied to clipboard'))
                } catch {
                  toast.error(t('Failed to copy'))
                }
              }}
            >
              <Copy aria-hidden='true' className='mr-2 h-4 w-4' />
              {t('Copy')}
            </Button>
          )}
          <Button
            variant='ghost'
            size='sm'
            disabled={props.saving}
            onClick={restoreDefaults}
          >
            {t('Restore defaults')}
          </Button>
        </div>
        <Button
          variant='outline'
          size='sm'
          disabled={!!draft.error || props.saving}
          onClick={toggleMode}
        >
          {mode === 'visual' ? (
            <Code2 aria-hidden='true' className='mr-2 h-4 w-4' />
          ) : (
            <Eye aria-hidden='true' className='mr-2 h-4 w-4' />
          )}
          {mode === 'visual' ? t('Switch to JSON') : t('Switch to Visual')}
        </Button>
      </div>
      {mode === 'visual' ? (
        <StaticDataTable
          tableClassName='min-w-[760px]'
          data={displayedRows}
          getRowKey={(row) => row.id}
          emptyContent={t('No tools configured')}
          columns={[
            {
              id: 'tool',
              header: t('Tool identifier'),
              cell: (row) => (
                <Input
                  aria-label={t('Tool identifier')}
                  value={row.key}
                  readOnly={row.inherited || row.id.startsWith('default:')}
                  disabled={props.saving}
                  placeholder='tool_search:claude-opus*'
                  onChange={(event) =>
                    updateRow(row, 'key', event.target.value)
                  }
                />
              ),
            },
            {
              id: 'price',
              header: t('Price (USD/1K billable units)'),
              className: 'w-[200px]',
              cell: (row) => (
                <Input
                  aria-label={t('Price (USD/1K billable units)')}
                  type='number'
                  min={0}
                  step='any'
                  value={row.price}
                  disabled={props.saving}
                  onChange={(event) =>
                    updateRow(row, 'price', event.target.value)
                  }
                />
              ),
            },
            {
              id: 'source',
              header: t('Source'),
              cell: (row) => (row.inherited ? t('Inherited') : t('Override')),
            },
            {
              id: 'actions',
              header: t('Actions'),
              className: 'text-right',
              cellClassName: 'text-right',
              cell: (row) => (
                <Button
                  variant='ghost'
                  size='icon'
                  disabled={row.inherited || props.saving}
                  aria-label={t('Delete override')}
                  onClick={() =>
                    setRows((current) =>
                      current.filter((entry) => entry.id !== row.id)
                    )
                  }
                >
                  <Trash2
                    aria-hidden='true'
                    className='text-destructive h-4 w-4'
                  />
                </Button>
              ),
            },
          ]}
        />
      ) : (
        <Textarea
          aria-label={t('Tool price overrides JSON')}
          value={jsonText}
          disabled={props.saving}
          onChange={(event) => setJsonText(event.target.value)}
          className='font-mono text-sm'
          rows={14}
          spellCheck={false}
        />
      )}
      {draft.error && (
        <p role='alert' className='text-destructive text-sm'>
          {t(draft.error)}
        </p>
      )}
      <div className='flex justify-end'>
        <Button
          disabled={props.saving || !!draft.error}
          onClick={async () => {
            if (!draft.prices) return
            try {
              await props.onSave(draft.prices)
            } catch {
              /* The mutation displays the server error. */
            }
          }}
        >
          {t('Save tool prices')}
        </Button>
      </div>
    </div>
  )
}
