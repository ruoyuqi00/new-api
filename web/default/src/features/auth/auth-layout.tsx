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
import { Link } from '@tanstack/react-router'
import { useEffect } from 'react'

import { ThemeSwitch } from '@/components/theme-switch'
import { useTheme } from '@/context/theme-provider'
import { YUCORE_BRAND_NAME, YucoreBrandMark } from '@/features/yucore-brand'
import { useYucoreTranslation } from '@/features/yucore-brand/i18n/use-yucore-translation'

import './auth-layout.css'

type AuthLayoutProps = {
  children: React.ReactNode
}

export function AuthLayout(props: AuthLayoutProps) {
  const { t } = useYucoreTranslation()
  const { resolvedTheme } = useTheme()
  const landscape =
    resolvedTheme === 'dark'
      ? '/static/yucore-brand/ink-river-landscape-dark'
      : '/static/yucore-brand/ink-river-landscape'

  useEffect(() => {
    const previousTitle = document.title
    document.title = YUCORE_BRAND_NAME

    return () => {
      document.title = previousTitle
    }
  }, [])

  return (
    <div className='yucore-auth-page relative isolate flex min-h-svh flex-col'>
      <picture className='yucore-auth-landscape' aria-hidden='true'>
        <source media='(max-width: 640px)' srcSet={`${landscape}-small.webp`} />
        <img src={`${landscape}.webp`} alt='' decoding='async' />
      </picture>
      <header className='yucore-auth-header relative mx-auto flex w-full max-w-7xl items-center justify-between gap-4 px-5 py-4 sm:px-9'>
        <Link
          to='/'
          className='yucore-auth-brand inline-flex'
          aria-label={t('Back to Home')}
        >
          <YucoreBrandMark />
        </Link>
        <div className='flex items-center gap-2'>
          <ThemeSwitch />
        </div>
      </header>

      <main className='relative mx-auto grid w-full max-w-7xl flex-1 content-center gap-x-10 gap-y-6 px-5 pt-8 pb-16 min-[920px]:grid-cols-[minmax(0,1fr)_minmax(0,29rem)] min-[920px]:items-center sm:px-9'>
        <div className='mx-auto w-full max-w-[29rem] min-[920px]:max-w-none'>
          <p className='yucore-auth-title text-[clamp(1.9rem,4.8vw,4.65rem)] leading-none font-semibold'>
            YuCore AI Core
          </p>
          <div className='yucore-auth-intro mt-4 border-s-2 ps-3 min-[920px]:mt-6 min-[920px]:ps-4'>
            <p className='yucore-auth-accent text-base font-semibold min-[920px]:text-xl'>
              {t('access gateway')}
            </p>
            <p className='text-muted-foreground mt-1 hidden text-sm leading-relaxed min-[920px]:block'>
              {t(
                'API keys, quota, logs, model routes, and studio workflows start from one account.'
              )}
            </p>
          </div>
        </div>

        <div className='yucore-auth-form-card relative mx-auto w-full max-w-[29rem] p-5 sm:p-8'>
          {props.children}
        </div>
      </main>
    </div>
  )
}
