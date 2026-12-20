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
import { useQuery } from '@tanstack/react-query'
import { createContext, useContext } from 'react'
import { useTranslation } from 'react-i18next'

type VideoHistory = {
  results: ('success' | 'failure')[]
  averageSeconds: number | null
}

type VideoHistorySnapshot = {
  generatedAt: number
  models: Record<string, VideoHistory>
}

const VideoHistoryContext = createContext<{
  snapshot?: VideoHistorySnapshot
  pending: boolean
  checkedAt: number
}>({ pending: false, checkedAt: 0 })

export function VideoHistoryProvider(props: {
  enabled: boolean
  children: React.ReactNode
}) {
  const history = useVideoHistory(props.enabled)
  return (
    <VideoHistoryContext.Provider
      value={{
        snapshot: history.data,
        pending: history.isPending,
        checkedAt: Math.max(history.dataUpdatedAt, history.errorUpdatedAt),
      }}
    >
      {props.children}
    </VideoHistoryContext.Provider>
  )
}

export function VideoPerformanceCell(props: { modelName: string }) {
  const { t } = useTranslation()
  const { snapshot, pending, checkedAt } = useContext(VideoHistoryContext)
  let status
  const sample = snapshot?.models[props.modelName]
  if (pending) {
    status = t('Loading recent video performance')
  } else if (
    !snapshot ||
    Math.max(Date.now(), checkedAt) / 1000 - snapshot.generatedAt > 900
  ) {
    status = t('Recent video performance is temporarily unavailable')
  } else if (!sample?.results.length) {
    status = t('No published video samples')
  } else {
    return <VideoRecentPerformance sample={sample} />
  }
  return <span className='text-muted-foreground text-xs'>{status}</span>
}

function useVideoHistory(enabled: boolean) {
  return useQuery({
    queryKey: ['pricing-video-history'],
    queryFn: async ({ signal }) => {
      const response = await fetch('/pricing-video-history.json', { signal })
      if (
        !response.ok ||
        !response.headers.get('content-type')?.includes('application/json')
      ) {
        throw new Error('Video history request failed')
      }
      const snapshot = (await response.json()) as VideoHistorySnapshot
      if (!Number.isFinite(snapshot.generatedAt) || !snapshot.models) {
        throw new Error('Invalid video history snapshot')
      }
      return snapshot
    },
    enabled,
    refetchInterval: 60_000,
    staleTime: 60_000,
    retry: false,
    meta: { skipErrorHandler: true },
  })
}

function VideoRecentPerformance(props: { sample: VideoHistory }) {
  const { t, i18n } = useTranslation()
  const { sample } = props
  const success = sample.results.filter((result) => result === 'success').length
  const outcome = t('Succeeded {{success}}/{{total}}', {
    success,
    total: sample.results.length,
  })
  const durationFormat = new Intl.NumberFormat(i18n.resolvedLanguage, {
    style: 'unit',
    unit: 'second',
    unitDisplay: 'short',
  })
  const minutesFormat = new Intl.NumberFormat(i18n.resolvedLanguage, {
    style: 'unit',
    unit: 'minute',
    unitDisplay: 'short',
  })
  const average = sample.averageSeconds
  let duration = '—'
  if (average !== null) {
    duration = durationFormat.format(average % 60)
    if (average >= 60) {
      duration = `${minutesFormat.format(Math.floor(average / 60))} ${duration}`
    }
  }
  const outcomeCounts = { success: 0, failure: 0 }

  return (
    <div className='min-w-40 space-y-1 text-xs whitespace-normal'>
      <div className='flex flex-wrap items-center gap-x-2 gap-y-1'>
        <span className='flex gap-0.5' role='img' aria-label={outcome}>
          {sample.results.map((result) => (
            <span
              key={`${result}-${++outcomeCounts[result]}`}
              className={
                result === 'success'
                  ? 'h-2.5 w-1 rounded-xs bg-emerald-500'
                  : 'h-2.5 w-1 rounded-xs bg-red-500'
              }
            />
          ))}
        </span>
        <span className='tabular-nums'>{outcome}</span>
      </div>
      <div className='text-muted-foreground'>
        {t('Latest {{total}} video tasks', { total: sample.results.length })}
        {average !== null && <> · {t('Average {{duration}}', { duration })}</>}
      </div>
    </div>
  )
}
