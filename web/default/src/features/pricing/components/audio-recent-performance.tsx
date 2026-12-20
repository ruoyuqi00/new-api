import { useQuery } from '@tanstack/react-query'
import { createContext, useContext } from 'react'
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

type AudioHistorySnapshot = {
  generatedAt: number
  startsAt: number
  models: Record<string, [requests: number, successes: number][]>
}

const AudioHistoryContext = createContext<{
  pending: boolean
  snapshot?: AudioHistorySnapshot
}>({ pending: false })

export function AudioHistoryProvider(props: {
  enabled: boolean
  children: React.ReactNode
}) {
  const history = useQuery({
    queryKey: ['pricing-audio-history'],
    queryFn: async ({ signal }) => {
      const response = await fetch('/pricing-audio-history.json', { signal })
      if (
        !response.ok ||
        !response.headers.get('content-type')?.includes('application/json')
      ) {
        throw new Error('Audio history request failed')
      }
      const snapshot = (await response.json()) as AudioHistorySnapshot
      if (
        !Number.isFinite(snapshot.generatedAt) ||
        !Number.isFinite(snapshot.startsAt) ||
        !snapshot.models
      ) {
        throw new Error('Invalid audio history snapshot')
      }
      return snapshot
    },
    enabled: props.enabled,
    refetchInterval: 60_000,
    staleTime: 60_000,
    retry: false,
    meta: { skipErrorHandler: true },
  })
  return (
    <AudioHistoryContext.Provider
      value={{ pending: history.isPending, snapshot: history.data }}
    >
      {props.children}
    </AudioHistoryContext.Provider>
  )
}

export function AudioPerformanceCell(props: { modelName: string }) {
  const { t, i18n } = useTranslation()
  const { pending, snapshot } = useContext(AudioHistoryContext)
  const sample = snapshot?.models[props.modelName] ?? []
  const total = sample.reduce((sum, [requests]) => sum + requests, 0)
  let status: string | undefined
  if (pending) {
    status = t('Loading recent audio performance')
  } else if (!snapshot || Date.now() / 1000 - snapshot.generatedAt > 900) {
    status = t('Recent audio performance is temporarily unavailable')
  } else if (!total) {
    status = t('No published audio samples in the last 24 hours')
  }
  if (status || !snapshot) {
    return <span className='text-muted-foreground text-xs'>{status}</span>
  }

  const success = sample.reduce((sum, [, successes]) => sum + successes, 0)
  const formatHour = new Intl.DateTimeFormat(i18n.resolvedLanguage, {
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
  })
  const outcome = t('Succeeded {{success}}/{{total}}', { success, total })
  return (
    <div className='min-w-40 space-y-1 text-xs whitespace-normal'>
      <div className='flex flex-wrap items-center gap-x-2 gap-y-1'>
        <span
          className='flex gap-0.5'
          role='img'
          aria-label={`${t('Last 24 hours')} · ${outcome}`}
        >
          {sample.map(([requests, successes], index) => {
            const stamp = (snapshot.startsAt + index * 3600) * 1000
            const label = requests
              ? t('Succeeded {{success}}/{{total}}', {
                  success: successes,
                  total: requests,
                })
              : t('No samples')
            return (
              <span
                key={stamp}
                title={`${formatHour.format(stamp)} · ${label}`}
                className={cn('h-2.5 w-1 rounded-xs', {
                  'bg-muted-foreground/20': requests === 0,
                  'bg-emerald-500': requests > 0 && successes === requests,
                  'bg-amber-500': successes > 0 && successes < requests,
                  'bg-red-500': requests > 0 && successes === 0,
                })}
              />
            )
          })}
        </span>
        <span className='tabular-nums'>{outcome}</span>
      </div>
      <div className='text-muted-foreground'>{t('Last 24 hours')}</div>
    </div>
  )
}
