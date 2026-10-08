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
import { Gauge } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useVisualEffects } from '@/hooks/use-visual-effects'
import { setVisualEffectsPreference } from '@/lib/visual-effects'

export function VisualEffectsSwitch() {
  const { t } = useTranslation()
  const effects = useVisualEffects()
  let status = t('Full effects active')
  if (effects.quality === 'balanced') status = t('Balanced effects active')
  if (effects.quality === 'reduced') status = t('Smooth effects active')

  return (
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger
        render={
          <Button
            type='button'
            variant='ghost'
            size='icon'
            className='size-9'
            aria-label={t('Visual effects')}
            title={t('Visual effects')}
          />
        }
      >
        <Gauge aria-hidden='true' className='size-4' />
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align='end'
        className='w-64 max-w-[calc(100vw-2rem)]'
      >
        <DropdownMenuGroup>
          <DropdownMenuLabel>{t('Visual effects')}</DropdownMenuLabel>
        </DropdownMenuGroup>
        <DropdownMenuRadioGroup
          value={effects.preference}
          onValueChange={(value) => {
            if (value === 'auto' || value === 'full' || value === 'smooth') {
              setVisualEffectsPreference(value)
            }
          }}
        >
          <DropdownMenuRadioItem value='auto'>
            <div>
              <p>{t('Automatic effects')}</p>
              <p className='text-muted-foreground text-xs'>
                {t('Adjust effects when this device slows down')}
              </p>
            </div>
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem value='full'>
            <div>
              <p>{t('Full effects')}</p>
              <p className='text-muted-foreground text-xs'>
                {t('Keep the full brand animation')}
              </p>
            </div>
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem value='smooth'>
            <div>
              <p>{t('Smooth effects')}</p>
              <p className='text-muted-foreground text-xs'>
                {t('Static brand visuals with lighter surfaces')}
              </p>
            </div>
          </DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        <p className='text-muted-foreground px-2 py-1.5 text-xs' role='status'>
          {status}
        </p>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
