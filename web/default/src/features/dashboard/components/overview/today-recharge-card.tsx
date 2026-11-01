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
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { getTodayRechargeSummary } from '@/features/dashboard/api'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { KEEP_CURRENT_PAGE_ON_QUERY_ERROR } from '@/lib/query-error-policy'
import { useAuthStore } from '@/stores/auth-store'

export function TodayRechargeCard() {
  const { t } = useTranslation()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const query = useQuery({
    queryKey: ['dashboard', 'today-recharge', userId],
    queryFn: ({ signal }) => getTodayRechargeSummary(signal),
    staleTime: 15_000,
    refetchInterval: 60_000,
    retry: false,
    meta: KEEP_CURRENT_PAGE_ON_QUERY_ERROR,
  })
  const summary = query.data
  const categories = summary
    ? [
        { label: t('Online recharge'), ...summary.online },
        { label: t('Redemption codes'), ...summary.redemption },
        { label: t('Admin credits'), ...summary.admin },
      ]
    : []

  return (
    <Card aria-labelledby='today-recharge-title'>
      <CardHeader>
        <CardTitle id='today-recharge-title'>
          {t("Today's recharge total")}
        </CardTitle>
        <CardDescription>
          {summary?.date ? `${summary.date} · ` : ''}
          {t('All users · Beijing time (UTC+8)')}
        </CardDescription>
        <CardAction>
          <Button
            variant='outline'
            size='sm'
            disabled={query.isFetching}
            onClick={() => void query.refetch()}
            aria-label={t('Refresh recharge totals')}
          >
            {t('Refresh')}
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className='flex flex-col gap-4'>
        {query.isError && (
          <Alert variant='destructive'>
            <AlertDescription>
              {t('Unable to load recharge totals. Please refresh.')}
            </AlertDescription>
          </Alert>
        )}
        {query.isPending && <Skeleton className='h-24 w-full' />}
        {summary && (
          <>
            <div className='flex flex-wrap items-baseline gap-3'>
              <p className='text-3xl font-semibold tracking-tight tabular-nums sm:text-4xl'>
                {formatQuotaWithCurrency(summary.total_quota, {
                  digitsLarge: 2,
                  digitsSmall: 6,
                  abbreviate: false,
                })}
              </p>
              <span className='text-muted-foreground text-sm'>
                {t('Account balance credited')}
              </span>
              {summary.unclassified_count > 0 && (
                <Badge variant='secondary'>{t('Partial total')}</Badge>
              )}
            </div>
            <dl className='grid grid-cols-1 gap-3 sm:grid-cols-3'>
              {categories.map((category) => (
                <div
                  key={category.label}
                  className='bg-muted/40 rounded-lg p-3'
                >
                  <dt className='text-muted-foreground text-xs'>
                    {category.label}
                  </dt>
                  <dd className='mt-1 flex flex-wrap items-baseline gap-2'>
                    <span className='font-medium tabular-nums'>
                      {formatQuotaWithCurrency(category.quota, {
                        digitsLarge: 2,
                        digitsSmall: 6,
                        abbreviate: false,
                      })}
                    </span>
                    <span className='text-muted-foreground text-xs'>
                      {t('{{count}} credits', { count: category.count })}
                    </span>
                  </dd>
                </div>
              ))}
            </dl>
            {summary.unclassified_count > 0 && (
              <Alert>
                <AlertDescription>
                  {t(
                    'Some older credits cannot be counted exactly ({{count}}).',
                    {
                      count: summary.unclassified_count,
                    }
                  )}
                </AlertDescription>
              </Alert>
            )}
          </>
        )}
      </CardContent>
      <CardFooter className='flex-wrap justify-between gap-2 text-xs'>
        <span className='text-muted-foreground'>
          {t(
            'Successful credits only. Pending payments and refunds are excluded.'
          )}
        </span>
        {summary && (
          <span className='text-muted-foreground tabular-nums'>
            {t('Updated at {{time}}', {
              time: new Intl.DateTimeFormat('zh-CN', {
                timeZone: 'Asia/Shanghai',
                hour: '2-digit',
                minute: '2-digit',
                second: '2-digit',
                hour12: false,
              }).format(summary.as_of * 1000),
            })}
          </span>
        )}
      </CardFooter>
    </Card>
  )
}
