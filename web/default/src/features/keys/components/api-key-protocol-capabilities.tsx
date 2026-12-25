import { useQuery } from '@tanstack/react-query'
import { ChevronDown, Copy, Gauge } from 'lucide-react'
import { useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { SideDrawerSection } from '@/components/drawer-layout'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import {
  buildProtocolExample,
  buildResponsesToolExample,
} from '@/lib/token-count'

import { getKeyProtocolCapabilities } from '../api'
import type { KeyProtocolCapability } from '../types'

function endpointValue(endpoint: KeyProtocolCapability): string {
  return JSON.stringify([
    endpoint.model,
    endpoint.path,
    endpoint.method,
    endpoint.transport,
    endpoint.tool,
  ])
}

export function ApiKeyProtocolCapabilities({
  keyId,
  baseURL,
  hasUnsavedAccessChanges,
}: {
  keyId: number
  baseURL: string
  hasUnsavedAccessChanges: boolean
}) {
  const { t } = useTranslation()
  const selectId = useId()
  const [open, setOpen] = useState(false)
  const [selected, setSelected] = useState('')
  const { copyToClipboard } = useCopyToClipboard()
  const endpoints = useQuery({
    queryKey: ['api-key-protocol-capabilities', keyId],
    queryFn: () => getKeyProtocolCapabilities(keyId),
    enabled: open && !hasUnsavedAccessChanges,
    staleTime: 0,
  })
  const options = endpoints.data ?? []
  const entry =
    options.find((option) => endpointValue(option) === selected) ?? options[0]
  let request = ''
  if (entry) {
    request = entry.tool
      ? buildResponsesToolExample(baseURL, entry.model, entry.tool, entry.path)
      : buildProtocolExample(
          baseURL,
          entry.model,
          entry.path,
          entry.method,
          entry.transport
        )
  }

  let content: ReactNode
  if (hasUnsavedAccessChanges) {
    content = (
      <p className='text-muted-foreground text-xs'>
        {t('Save your group and model permissions to refresh these paths.')}
      </p>
    )
  } else if (endpoints.isPending) {
    content = (
      <p className='text-muted-foreground text-xs' role='status'>
        {t('Loading')}
      </p>
    )
  } else if (endpoints.isError) {
    content = (
      <div className='flex items-center justify-between gap-2'>
        <p className='text-muted-foreground text-xs' role='status'>
          {t('Could not load API capabilities.')}
        </p>
        <Button
          type='button'
          size='sm'
          variant='outline'
          onClick={() => void endpoints.refetch()}
        >
          {t('Retry')}
        </Button>
      </div>
    )
  } else if (entry) {
    content = (
      <>
        <label htmlFor={selectId} className='sr-only'>
          {t('Model and API path')}
        </label>
        <NativeSelect
          id={selectId}
          className='w-full'
          value={endpointValue(entry)}
          onChange={(event) => setSelected(event.target.value)}
        >
          {options.map((option) => (
            <NativeSelectOption
              key={endpointValue(option)}
              value={endpointValue(option)}
            >
              {option.model} ·{' '}
              {option.transport ? 'WebSocket' : (option.method ?? 'POST')}{' '}
              {option.path}
              {option.tool && ` · ${option.tool}`}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <div className='bg-muted/30 overflow-hidden rounded-md border'>
          <div className='flex items-center justify-between gap-2 border-b px-3 py-1'>
            <span className='text-sm font-medium'>
              {entry.transport === 'websocket' ? 'wscat' : 'cURL'} · Bash
            </span>
            <Button
              type='button'
              variant='ghost'
              size='icon-sm'
              aria-label={t('Copy example')}
              onClick={() => void copyToClipboard(request)}
            >
              <Copy aria-hidden='true' />
            </Button>
          </div>
          <pre className='overflow-x-auto px-3 py-2 text-xs'>
            <code>{request}</code>
          </pre>
        </div>
        <p className='text-muted-foreground text-xs'>
          {t('Set YUCORE_API_KEY to this key before running the example.')}
        </p>
        {entry.tool === 'file_search' && (
          <p className='text-muted-foreground text-xs'>
            {t(
              'Replace vs_example with a shared vector store ID provided by your administrator.'
            )}
          </p>
        )}
      </>
    )
  } else {
    content = (
      <p className='text-muted-foreground text-xs'>
        {t('No API capabilities are available for this key.')}
      </p>
    )
  }

  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <SideDrawerSection>
        <CollapsibleTrigger
          render={
            <button
              type='button'
              className='group hover:bg-muted/40 flex w-full items-center gap-3 rounded-md py-1.5 text-left transition-colors'
            />
          }
        >
          <span className='yucore-key-icon grid size-8 shrink-0 place-items-center rounded-md'>
            <Gauge className='size-4' aria-hidden='true' />
          </span>
          <span className='min-w-0 flex-1 text-sm font-semibold'>
            {t('API capabilities and examples')}
          </span>
          <ChevronDown
            className='text-muted-foreground size-4 shrink-0 transition-transform group-aria-expanded:rotate-180'
            aria-hidden='true'
          />
        </CollapsibleTrigger>
        <CollapsibleContent>
          <div className='min-w-0 space-y-2 pt-2'>{content}</div>
        </CollapsibleContent>
      </SideDrawerSection>
    </Collapsible>
  )
}
