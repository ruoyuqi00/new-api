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
import {
  Activity,
  ArrowRight,
  Layers3,
  Clapperboard,
  Coins,
  FileText,
  KeyRound,
  LayoutPanelTop,
  Wallet,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useTheme } from '@/context/theme-provider'
import { formatNumber, formatQuota } from '@/lib/format'
import { isSidebarModuleEnabled } from '@/lib/nav-modules'

interface OverviewWorkspaceProps {
  requestCount?: number
  remainingQuota?: number
  usedQuota?: number
  modelCount?: number
}

export function OverviewWorkspace(props: OverviewWorkspaceProps) {
  const { t } = useTranslation()
  const { resolvedTheme } = useTheme()
  const landscape =
    resolvedTheme === 'dark'
      ? '/static/yucore-brand/ink-river-landscape-dark.webp'
      : '/static/yucore-brand/ink-river-landscape.webp'
  const metrics = [
    {
      label: t('Requests'),
      value: props.requestCount,
      icon: Activity,
      format: formatNumber,
    },
    {
      label: t('Balance'),
      value: props.remainingQuota,
      icon: Wallet,
      format: formatQuota,
    },
    {
      label: t('Used Quota'),
      value: props.usedQuota,
      icon: Coins,
      format: formatQuota,
    },
    {
      label: t('Available Models'),
      value: props.modelCount,
      icon: Layers3,
      format: formatNumber,
    },
  ]
  const studioLinks = [
    {
      label: t('Image and video'),
      to: '/playground/studio',
      icon: Clapperboard,
      enabled: isSidebarModuleEnabled('creative', 'studio'),
    },
    {
      label: t('Canvas Workflow'),
      to: '/playground/canvas',
      icon: LayoutPanelTop,
      enabled: isSidebarModuleEnabled('creative', 'canvas'),
    },
  ] as const

  return (
    <div className='yucore-workspace grid min-w-0 items-stretch gap-4 @4xl/content:grid-cols-[minmax(0,2fr)_minmax(15rem,1fr)]'>
      <section
        className='yucore-workspace-overview'
        aria-labelledby='yucore-workspace-title'
      >
        <div className='yucore-workspace-scene'>
          <img
            className='yucore-workspace-landscape'
            src={landscape}
            decoding='async'
            alt=''
          />
          <div className='yucore-workspace-mist' aria-hidden='true' />
          <div className='yucore-workspace-content'>
            <h2 id='yucore-workspace-title'>{t('Console workspace')}</h2>
            <div className='mt-5 flex flex-wrap items-center gap-2.5'>
              <Button
                className='yucore-workspace-primary'
                render={<Link to='/keys' />}
              >
                <KeyRound data-icon='inline-start' aria-hidden='true' />
                {t('API Keys')}
              </Button>
              <Button
                className='yucore-workspace-secondary'
                variant='outline'
                render={<Link to='/usage-logs' />}
              >
                <FileText data-icon='inline-start' aria-hidden='true' />
                {t('Usage Logs')}
              </Button>
            </div>
          </div>
        </div>
        <dl className='yucore-workspace-metrics'>
          {metrics.map(({ label, value, icon: Icon, format }) => (
            <div key={label} className='yucore-workspace-metric'>
              <dt>
                <Icon aria-hidden='true' />
                {label}
              </dt>
              <dd>{value === undefined ? '—' : format(value)}</dd>
            </div>
          ))}
        </dl>
      </section>

      <section
        className='yucore-workspace-studio'
        aria-labelledby='yucore-workspace-studio-title'
      >
        <h2 id='yucore-workspace-studio-title'>{t('Creative Studio')}</h2>
        <div className='yucore-workspace-studio-routes'>
          {studioLinks
            .filter((item) => item.enabled)
            .map(({ label, to, icon: Icon }) => (
              <Link key={to} to={to} className='yucore-workspace-route'>
                <span className='yucore-workspace-route-icon'>
                  <Icon aria-hidden='true' />
                </span>
                <span className='min-w-0 flex-1 wrap-break-word'>{label}</span>
                <ArrowRight
                  className='yucore-workspace-route-arrow'
                  aria-hidden='true'
                />
              </Link>
            ))}
        </div>
        <Link to='/pricing' className='yucore-workspace-models'>
          {t('View media models')} <ArrowRight aria-hidden='true' />
        </Link>
      </section>
    </div>
  )
}
