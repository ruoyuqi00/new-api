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
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import {
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Switch } from '@/components/ui/switch'

import { useUpdateOption } from '../../hooks/use-update-option'

export function PromptRoutingMasterSwitch(props: { enabled: boolean }) {
  const { t } = useTranslation()
  const id = useId()
  const updateOption = useUpdateOption()
  const enabled = updateOption.isPending
    ? updateOption.variables?.value === 'true'
    : props.enabled
  return (
    <FieldGroup>
      <Field orientation='horizontal'>
        <FieldContent>
          <FieldLabel htmlFor={id}>{t('Enable prompt routing')}</FieldLabel>
          <FieldDescription>
            {t(
              'Saves immediately. Turning off keeps rule drafts and usage counts.'
            )}
          </FieldDescription>
        </FieldContent>
        <Switch
          id={id}
          checked={enabled}
          disabled={updateOption.isPending}
          onCheckedChange={(checked) =>
            updateOption.mutate({
              key: 'prompt_routing_setting.enabled',
              value: String(checked),
            })
          }
        />
      </Field>
      {updateOption.isError && (
        <FieldError>
          {updateOption.error.message || t('Failed to save')}
        </FieldError>
      )}
    </FieldGroup>
  )
}
