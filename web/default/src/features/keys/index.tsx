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

import { SectionPageLayout } from '@/components/layout'

import { getGroupAvailability } from './api'
import { ApiEndpointNotice } from './components/api-endpoint-notice'
import { ApiKeysDialogs } from './components/api-keys-dialogs'
import { ApiKeysPrimaryButtons } from './components/api-keys-primary-buttons'
import { ApiKeysProvider } from './components/api-keys-provider'
import { ApiKeysTable } from './components/api-keys-table'
import { GroupAvailabilityMonitor } from './components/group-availability-monitor'

export function ApiKeys() {
  const { t } = useTranslation()
  const availabilityQuery = useQuery({
    queryKey: ['group-availability'],
    queryFn: getGroupAvailability,
    staleTime: 0,
    refetchOnMount: 'always',
  })
  const availabilityItems = availabilityQuery.data?.data ?? []
  const availabilityEnabled =
    availabilityQuery.data?.monitoring_enabled ?? availabilityItems.length > 0

  return (
    <ApiKeysProvider>
      <SectionPageLayout>
        <SectionPageLayout.Title>{t('API Keys')}</SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <ApiKeysPrimaryButtons />
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <div className='flex min-h-0 flex-col gap-3 overscroll-contain'>
            <GroupAvailabilityMonitor
              enabled={availabilityEnabled}
              items={availabilityItems}
              isLoading={availabilityQuery.isLoading}
              isFetching={availabilityQuery.isFetching}
              onRefresh={() => void availabilityQuery.refetch()}
            />
            <ApiEndpointNotice />
            <div className='min-w-0'>
              <ApiKeysTable />
            </div>
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <ApiKeysDialogs />
    </ApiKeysProvider>
  )
}
