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
import { Link } from '@tanstack/react-router'
import { BookOpen, CircleDollarSign, FileText, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Markdown } from '@/components/ui/markdown'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'

import {
  API_DOCS_LOCALES,
  type ApiDocsLocale,
  type ApiDocsLocaleConfig,
  readApiDocsLocale,
  resolveApiDocsLocale,
  writeApiDocsLocale,
} from './document-locale'

async function fetchApiDocs(path: string): Promise<string> {
  const response = await fetch(path)
  if (!response.ok) {
    throw new Error(`HTTP ${response.status}`)
  }
  return response.text()
}

export function ApiDocs() {
  const { t, i18n } = useTranslation()
  const [docsLocale, setDocsLocale] = useState<ApiDocsLocale>(() =>
    resolveApiDocsLocale(
      readApiDocsLocale(),
      i18n.resolvedLanguage ?? i18n.language,
      typeof navigator === 'undefined' ? [] : navigator.languages
    )
  )
  const docsConfig = API_DOCS_LOCALES[docsLocale]
  const docsQuery = useQuery({
    queryKey: ['public-api-docs', docsLocale],
    queryFn: () => fetchApiDocs(docsConfig.path),
    staleTime: Number.POSITIVE_INFINITY,
  })

  function handleDocsLocaleChange(values: unknown[]): void {
    const nextLocale = values[0]
    if (typeof nextLocale !== 'string' || !(nextLocale in API_DOCS_LOCALES)) {
      return
    }
    const locale = nextLocale as ApiDocsLocale
    setDocsLocale(locale)
    writeApiDocsLocale(locale)
  }

  return (
    <PublicLayout showMainContainer={false} showYuCoreBackground>
      <div className='yucore-paper-ui yucore-docs-shell mx-auto grid min-h-svh w-full max-w-[90rem] grid-cols-1 pt-20 lg:grid-cols-[15rem_minmax(0,1fr)]'>
        <aside className='yucore-docs-sidebar px-5 py-5 lg:sticky lg:top-20 lg:h-[calc(100svh-5rem)] lg:border-r lg:px-6 lg:py-8'>
          <div className='flex items-center gap-3'>
            <span className='bg-muted grid size-9 place-items-center rounded-lg border text-(--paper-red)'>
              <BookOpen className='size-4' aria-hidden='true' />
            </span>
            <div className='min-w-0'>
              <div className='text-sm font-semibold'>YuAPI</div>
              <div className='text-muted-foreground text-xs'>{t('Docs')}</div>
            </div>
          </div>

          <ToggleGroup
            value={[docsLocale]}
            onValueChange={handleDocsLocaleChange}
            variant='outline'
            size='sm'
            spacing={0}
            aria-label={t('Documentation language')}
            className='mt-5 grid w-full grid-cols-3'
          >
            {(
              Object.entries(API_DOCS_LOCALES) as Array<
                [ApiDocsLocale, ApiDocsLocaleConfig]
              >
            ).map(([locale, config]) => (
              <ToggleGroupItem
                key={locale}
                value={locale}
                className='min-w-0 px-2'
              >
                <span className='truncate'>{t(config.labelKey)}</span>
              </ToggleGroupItem>
            ))}
          </ToggleGroup>

          <div className='mt-3 flex gap-2 lg:grid'>
            <Button
              size='sm'
              variant='outline'
              className='justify-start'
              render={
                <a href={docsConfig.path} target='_blank' rel='noreferrer' />
              }
            >
              <FileText data-icon='inline-start' />
              Markdown
            </Button>
            <Button
              size='sm'
              variant='outline'
              className='justify-start'
              render={<Link to='/pricing' />}
            >
              <CircleDollarSign data-icon='inline-start' />
              {t('Pricing')}
            </Button>
          </div>
        </aside>

        <main className='yucore-docs-content min-w-0 border-t px-5 py-8 sm:px-8 lg:border-t-0 lg:px-12 lg:py-10'>
          {docsQuery.isLoading && (
            <div
              className='mx-auto grid max-w-4xl gap-4'
              aria-label={t('Loading...')}
            >
              <Skeleton className='h-9 w-2/5' />
              <Skeleton className='h-4 w-full' />
              <Skeleton className='h-4 w-5/6' />
              <Skeleton className='mt-5 h-64 w-full' />
            </div>
          )}

          {docsQuery.isError && (
            <div className='border-destructive/50 text-destructive mx-auto flex max-w-4xl flex-wrap items-center gap-3 border-l-2 py-2 pl-4 text-sm'>
              <span>
                {t('Failed to load')}: {docsConfig.path}
              </span>
              <Button
                type='button'
                size='sm'
                variant='outline'
                onClick={() => docsQuery.refetch()}
              >
                <RefreshCw data-icon='inline-start' />
                {t('Retry')}
              </Button>
            </div>
          )}

          {docsQuery.data && (
            <Markdown className='mx-auto max-w-4xl [&_h2]:border-b [&_h2]:pb-2'>
              {docsQuery.data}
            </Markdown>
          )}
        </main>
      </div>
    </PublicLayout>
  )
}
