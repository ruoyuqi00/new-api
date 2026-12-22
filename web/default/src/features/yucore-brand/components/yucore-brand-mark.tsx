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
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

import { YUCORE_BRAND_NAME } from '../data/content'

interface YucoreBrandMarkProps {
  className?: string
  compact?: boolean
  emblemClassName?: string
}

export function YucoreBrandMark(props: YucoreBrandMarkProps) {
  const { t } = useTranslation()

  return (
    <span className={cn('inline-flex items-center gap-2.5', props.className)}>
      <span className={cn('relative size-9 shrink-0', props.emblemClassName)}>
        <img
          src='/static/yucore-brand/yucore-seal-192.png'
          className='size-full'
          width={36}
          height={36}
          alt=''
          draggable={false}
        />
      </span>
      {!props.compact && (
        <span className='flex min-w-0 flex-col leading-none'>
          <span className='text-foreground text-sm font-semibold tracking-tight'>
            {YUCORE_BRAND_NAME}
          </span>
          <span className='text-muted-foreground mt-1 text-[10px] font-medium tracking-[0.18em] uppercase'>
            {t('Model core')}
          </span>
        </span>
      )}
    </span>
  )
}
