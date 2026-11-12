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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { memo } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'

import { getToolPriceConfiguration } from '../api'
import { useUpdateOption } from '../hooks/use-update-option'
import { ToolPriceEditor } from './tool-price-editor'

type ToolPriceSettingsProps = { defaultValue: string }

export const ToolPriceSettings = memo(function ToolPriceSettings(
  props: ToolPriceSettingsProps
) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const updateOption = useUpdateOption()
  const configuration = useQuery({
    queryKey: ['tool-prices', props.defaultValue],
    queryFn: async ({ signal }) => {
      const response = await getToolPriceConfiguration(signal)
      if (!response.success) throw new Error(response.message)
      return response.data
    },
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  })

  if (configuration.isPending) return <p>{t('Loading...')}</p>
  if (configuration.isError) {
    return (
      <Alert variant='destructive'>
        <AlertDescription>
          {t('Unable to load tool prices')}
          <Button
            variant='outline'
            size='sm'
            onClick={() => void configuration.refetch()}
          >
            {t('Retry')}
          </Button>
        </AlertDescription>
      </Alert>
    )
  }

  return (
    <ToolPriceEditor
      key={JSON.stringify(configuration.data)}
      defaults={configuration.data.defaults}
      overrides={configuration.data.overrides}
      saving={updateOption.isPending}
      onSave={async (prices) => {
        await updateOption.mutateAsync({
          key: 'tool_price_setting.prices',
          value: JSON.stringify(prices),
        })
        await queryClient.invalidateQueries({ queryKey: ['tool-prices'] })
      }}
    />
  )
})
