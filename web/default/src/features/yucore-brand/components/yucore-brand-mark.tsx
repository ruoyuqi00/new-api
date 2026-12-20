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
import { Sparkles } from 'lucide-react'

import { cn } from '@/lib/utils'

import { YUCORE_BRAND_NAME } from '../data/content'

interface YucoreBrandMarkProps {
  className?: string
  compact?: boolean
}

export function YucoreBrandMark(props: YucoreBrandMarkProps) {
  return (
    <span className={cn('inline-flex items-center gap-2', props.className)}>
      <span className='yucore-ink-mark relative flex size-8 shrink-0 items-center justify-center rounded-full'>
        <Sparkles className='size-3.5' aria-hidden='true' />
      </span>
      {!props.compact && (
        <span className='flex min-w-0 flex-col leading-none'>
          <span className='text-foreground text-sm font-semibold tracking-tight'>
            {YUCORE_BRAND_NAME}
          </span>
          <span className='text-primary/55 mt-1 text-[10px] font-medium tracking-[0.24em] uppercase'>
            模型核心
          </span>
        </span>
      )}
    </span>
  )
}
