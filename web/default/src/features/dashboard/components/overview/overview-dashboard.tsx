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
import {
  ArrowRight,
  BookOpen,
  Check,
  ChevronDown,
  ChevronUp,
  Circle,
  Copy,
  CreditCard,
  FileText,
  Gauge,
  KeyRound,
  ListChecks,
  RadioTower,
  ShieldCheck,
  Sparkles,
  TerminalSquare,
  Timer,
  WandSparkles,
  type LucideIcon,
} from 'lucide-react'
import { lazy, Suspense, useMemo, useState } from 'react'
import { toast } from 'sonner'

import {
  CardStaggerContainer,
  CardStaggerItem,
} from '@/components/page-transition'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { fetchTokenKey, getApiKeys } from '@/features/keys/api'
import type { ApiKey } from '@/features/keys/types'
import { useYucoreTranslation } from '@/features/yucore-brand/i18n/use-yucore-translation'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { getUserModels } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import {
  useApiInfo,
  useDashboardContentVisibility,
} from '../../hooks/use-status-data'
import {
  getOverviewPanelPlan,
  type OverviewPanelPlan,
} from './overview-panel-plan'
import { OverviewWorkspace } from './overview-workspace'
import { TodayRechargeCard } from './today-recharge-card'

import './overview-setup.css'

const LazyOverviewSecondaryPanels = lazy(() =>
  import('./overview-secondary-panels').then((module) => ({
    default: module.OverviewSecondaryPanels,
  }))
)

const SETUP_GUIDE_VISIBILITY_STORAGE_KEY =
  'dashboard_overview_setup_guide_expanded'

type DashboardActionPath =
  | '/keys'
  | '/wallet'
  | '/playground'
  | '/channels'
  | '/usage-logs'
  | '/pricing'
  | '/playground/studio'

interface StartStep {
  title: string
  description: string
  to: DashboardActionPath
  icon: LucideIcon
  completed: boolean
}

interface QuickAction {
  title: string
  description: string
  to: DashboardActionPath
  icon: LucideIcon
  adminOnly?: boolean
}

interface RequestExample {
  endpoint: string
  model: string
  keyName: string
  keyId?: number
  displayKey: string
  ready: boolean
}

interface HeroSignal {
  label: string
  value: string
  icon: LucideIcon
}

function OverviewSecondaryPanelsFallback(props: { plan: OverviewPanelPlan }) {
  const showContentPanels = props.plan.left.length > 0 || props.plan.uptime

  return (
    <div className='space-y-4' aria-hidden='true'>
      <Skeleton className='h-64 w-full rounded-lg' />
      {showContentPanels && <Skeleton className='h-72 w-full rounded-lg' />}
    </div>
  )
}

function getSavedSetupGuideExpanded(): boolean | null {
  if (typeof window === 'undefined') return null
  const saved = window.localStorage.getItem(SETUP_GUIDE_VISIBILITY_STORAGE_KEY)
  if (saved === 'expanded') return true
  if (saved === 'collapsed') return false
  return null
}

function saveSetupGuideExpanded(expanded: boolean): void {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(
    SETUP_GUIDE_VISIBILITY_STORAGE_KEY,
    expanded ? 'expanded' : 'collapsed'
  )
}

function getCurrentOrigin(): string {
  if (typeof window === 'undefined') return ''
  return window.location.origin
}

function normalizeEndpoint(sourceUrl?: string): string {
  const fallback = `${getCurrentOrigin()}/v1/chat/completions`
  const trimmed = sourceUrl?.trim()
  if (!trimmed) return fallback

  const withoutTrailingSlash = trimmed.replace(/\/+$/, '')
  if (withoutTrailingSlash.endsWith('/v1/chat/completions')) {
    return withoutTrailingSlash
  }
  if (withoutTrailingSlash.endsWith('/v1')) {
    return `${withoutTrailingSlash}/chat/completions`
  }
  return `${withoutTrailingSlash}/v1/chat/completions`
}

function getPreferredKey(keys: ApiKey[]): ApiKey | null {
  return keys.find((item) => item.status === 1) ?? keys[0] ?? null
}

function formatDisplayKey(key?: string): string {
  if (!key) return 'sk-...'
  if (key.length <= 14) return key
  return `${key.slice(0, 7)}...${key.slice(-4)}`
}

function buildCurlCommand(args: {
  endpoint: string
  apiKey: string
  model: string
}): string {
  return [
    `curl ${args.endpoint} \\`,
    '  -H "Content-Type: application/json" \\',
    `  -H "Authorization: Bearer ${args.apiKey}" \\`,
    `  -d '{"model":"${args.model}","messages":[{"role":"user","content":"Say hello in one sentence."}]}'`,
  ].join('\n')
}

function ReadinessMeter(props: { completed: number; total: number }) {
  const { t } = useYucoreTranslation()
  return (
    <div className='yucore-setup-meter'>
      <div className='mb-2 flex items-center justify-between gap-3 text-xs'>
        <span className='flex items-center gap-2 font-medium'>
          <Gauge className='yucore-setup-accent size-3.5' aria-hidden='true' />
          {t('Setup progress')}
        </span>
        <span className='yucore-setup-meta font-mono tabular-nums'>
          {props.completed}/{props.total}
        </span>
      </div>
      <progress
        className='yucore-setup-progress'
        value={props.completed}
        max={props.total}
        aria-label={t('Setup progress')}
      />
    </div>
  )
}

function StartStepItem(props: {
  step: StartStep
  index: number
  isLast: boolean
}) {
  const Icon = props.step.icon
  const StatusIcon = props.step.completed ? Check : Circle

  return (
    <li className='relative flex gap-3 pb-2.5 last:pb-0'>
      {!props.isLast && (
        <span
          className='yucore-setup-connector absolute top-9 bottom-0 left-4 w-px'
          aria-hidden='true'
        />
      )}
      <span
        className={cn(
          'yucore-setup-icon relative z-10 flex size-8 shrink-0 items-center justify-center rounded-lg border',
          props.step.completed && 'yucore-setup-complete'
        )}
      >
        <StatusIcon className='size-4' aria-hidden='true' />
      </span>

      <Link
        to={props.step.to}
        className='yucore-setup-action group flex min-w-0 flex-1 items-center justify-between gap-3 rounded-lg border px-3 py-2.5 text-start transition-colors'
      >
        <span className='flex min-w-0 items-start gap-2.5'>
          <span className='yucore-setup-accent mt-0.5 flex size-7 shrink-0 items-center justify-center'>
            <Icon className='size-3.5' aria-hidden='true' />
          </span>
          <span className='flex min-w-0 flex-col gap-0.5'>
            <span className='flex items-center gap-2 text-sm font-medium'>
              <span className='yucore-setup-meta font-mono text-xs tabular-nums'>
                {props.index + 1}.
              </span>
              <span className='truncate'>{props.step.title}</span>
            </span>
            <span className='yucore-setup-meta block text-xs'>
              {props.step.description}
            </span>
          </span>
        </span>
        <ArrowRight
          className='yucore-setup-accent size-4 shrink-0 transition-transform motion-safe:group-hover:translate-x-0.5'
          aria-hidden='true'
        />
      </Link>
    </li>
  )
}

function RequestPreview(props: {
  example: RequestExample
  signals: HeroSignal[]
}) {
  const { t } = useYucoreTranslation()
  const [isCopying, setIsCopying] = useState(false)
  const { copyToClipboard } = useCopyToClipboard({ notify: false })
  const previewCurl = buildCurlCommand({
    endpoint: props.example.endpoint,
    apiKey: props.example.displayKey,
    model: props.example.model,
  })
  const handleCopyRequest = async () => {
    if (!props.example.keyId || isCopying) return

    setIsCopying(true)
    try {
      const result = await fetchTokenKey(props.example.keyId)
      const key = result.success && result.data?.key ? result.data.key : ''
      if (!key) {
        toast.error(result.message || t('Failed to copy to clipboard'))
        return
      }

      const realCurl = buildCurlCommand({
        endpoint: props.example.endpoint,
        apiKey: `sk-${key}`,
        model: props.example.model,
      })
      const copied = await copyToClipboard(realCurl)
      if (copied) {
        toast.success(t('Copied to clipboard'))
      } else {
        toast.error(t('Failed to copy to clipboard'))
      }
    } catch {
      toast.error(t('Failed to copy to clipboard'))
    } finally {
      setIsCopying(false)
    }
  }

  return (
    <div className='yucore-setup-request relative min-w-0 overflow-hidden rounded-xl border p-3'>
      <div className='yucore-setup-rule flex flex-wrap items-center justify-between gap-3 border-b pb-3'>
        <div className='flex min-w-0 items-center gap-2'>
          <span className='yucore-setup-icon flex size-8 shrink-0 items-center justify-center rounded-lg border'>
            <TerminalSquare className='size-4' aria-hidden='true' />
          </span>
          <div className='min-w-0'>
            <div className='text-sm font-medium'>{t('First API request')}</div>
            <div className='yucore-setup-meta text-xs'>
              {props.example.ready
                ? props.example.keyName
                : t('Create an API key to unlock the real request')}
            </div>
          </div>
        </div>
        {props.example.ready ? (
          <Button
            variant='outline'
            size='sm'
            className='yucore-setup-action gap-1.5 px-2 text-xs'
            disabled={isCopying}
            onClick={handleCopyRequest}
            aria-label={t('Copy ready-to-run curl')}
          >
            <Copy data-icon='inline-start' />
            {isCopying ? t('Loading') : t('Copy')}
          </Button>
        ) : (
          <Button
            size='sm'
            variant='outline'
            className='yucore-setup-action'
            render={<Link to='/keys' />}
          >
            {t('Create API Key')}
          </Button>
        )}
      </div>

      <pre className='yucore-setup-code my-3 rounded-lg border p-3 text-xs leading-relaxed [overflow-wrap:anywhere] whitespace-pre-wrap'>
        <code>{previewCurl}</code>
      </pre>

      <div className='grid gap-2'>
        {props.signals.map((signal) => {
          const Icon = signal.icon

          return (
            <div
              key={signal.label}
              className='yucore-setup-rule grid min-w-0 grid-cols-[minmax(0,1fr)_minmax(0,1.35fr)] items-start gap-2 border-t py-2'
            >
              <span className='flex min-w-0 items-center gap-2'>
                <Icon
                  className='yucore-setup-accent size-3.5 shrink-0'
                  aria-hidden='true'
                />
                <span className='text-xs font-medium'>{signal.label}</span>
              </span>
              <span
                className='yucore-setup-meta min-w-0 text-end text-xs [overflow-wrap:anywhere]'
                title={signal.value}
              >
                {signal.value}
              </span>
            </div>
          )
        })}
      </div>
    </div>
  )
}

function QuickActionItem(props: { action: QuickAction }) {
  const Icon = props.action.icon

  return (
    <Button
      variant='outline'
      className='yucore-setup-action group h-auto min-w-0 justify-start gap-2 px-3 py-2.5 text-start whitespace-normal'
      render={<Link to={props.action.to} />}
    >
      <span className='yucore-setup-icon flex size-8 shrink-0 items-center justify-center rounded-lg border'>
        <Icon className='size-4' aria-hidden='true' />
      </span>
      <span className='flex min-w-0 flex-1 flex-col gap-0.5'>
        <span className='truncate text-sm font-medium'>
          {props.action.title}
        </span>
        <span className='yucore-setup-meta text-xs leading-relaxed'>
          {props.action.description}
        </span>
      </span>
    </Button>
  )
}

function CompactQuickAction(props: { action: QuickAction }) {
  const Icon = props.action.icon

  return (
    <Button
      variant='outline'
      size='sm'
      className='yucore-setup-action gap-1.5 px-2.5'
      render={<Link to={props.action.to} />}
    >
      <Icon data-icon='inline-start' />
      <span>{props.action.title}</span>
    </Button>
  )
}

export function OverviewDashboard() {
  const { t } = useYucoreTranslation()
  const user = useAuthStore((state) => state.auth.user)
  const { items: apiInfoItems } = useApiInfo()
  const {
    apiInfo: showApiInfoPanel,
    announcements: showAnnouncementsPanel,
    faq: showFAQPanel,
    uptimeKuma: showUptimePanel,
  } = useDashboardContentVisibility()
  const [manualSetupGuideExpanded, setManualSetupGuideExpanded] = useState<
    boolean | null
  >(() => getSavedSetupGuideExpanded())

  const requestCount = Number(user?.request_count ?? 0)
  const remainQuota = Number(user?.quota ?? 0)
  const usedQuota = Number(user?.used_quota ?? 0)
  const isAdmin = Boolean(user?.role && user.role >= ROLE.ADMIN)

  const apiKeysQuery = useQuery({
    queryKey: ['dashboard', 'overview', 'api-keys'],
    queryFn: async () => {
      const result = await getApiKeys({ p: 1, size: 10 })
      return result.success ? (result.data?.items ?? []) : []
    },
    staleTime: 60 * 1000,
    refetchOnMount: 'always',
  })

  const modelsQuery = useQuery({
    queryKey: ['dashboard', 'overview', 'user-models'],
    queryFn: async () => {
      const result = await getUserModels()
      return result.success ? (result.data ?? []) : []
    },
    staleTime: 5 * 60 * 1000,
  })

  const preferredKey = useMemo(
    () => getPreferredKey(apiKeysQuery.data ?? []),
    [apiKeysQuery.data]
  )

  const startSteps = useMemo<StartStep[]>(
    () => [
      {
        title: t('Create API Key'),
        description: t('Create a key for your app or service'),
        to: '/keys',
        icon: KeyRound,
        completed: Boolean(preferredKey),
      },
      {
        title: t('Add credits'),
        description: t('Keep enough balance before production traffic'),
        to: '/wallet',
        icon: CreditCard,
        completed: remainQuota > 0 || usedQuota > 0,
      },
      {
        title: t('Send a request'),
        description: t('Verify routing with Playground or your client'),
        to: '/playground',
        icon: TerminalSquare,
        completed: requestCount > 0,
      },
    ],
    [preferredKey, remainQuota, requestCount, t, usedQuota]
  )

  const quickActions = useMemo<QuickAction[]>(
    () => [
      {
        title: t('API Keys'),
        description: t('Create a key for your app or service'),
        to: '/keys',
        icon: KeyRound,
      },
      {
        title: t('Channels'),
        description: t('Configure upstream providers and routing.'),
        to: '/channels',
        icon: RadioTower,
        adminOnly: true,
      },
      {
        title: t('Usage Logs'),
        description: t('Inspect requests, errors, and billing details'),
        to: '/usage-logs',
        icon: FileText,
      },
      {
        title: t('YuCore Studio'),
        description: t(
          'Open image, video, canvas, prompt, and asset workflows'
        ),
        to: '/playground/studio',
        icon: WandSparkles,
      },
      {
        title: t('Pricing'),
        description: t('Review model rates before scaling traffic'),
        to: '/pricing',
        icon: BookOpen,
      },
    ],
    [t]
  )

  const visibleQuickActions = useMemo(
    () => quickActions.filter((action) => !action.adminOnly || isAdmin),
    [isAdmin, quickActions]
  )

  const heroSignals = useMemo<HeroSignal[]>(
    () => [
      {
        label: t('API endpoint'),
        value: normalizeEndpoint(apiInfoItems[0]?.url),
        icon: RadioTower,
      },
      {
        label: t('Auth configured'),
        value: preferredKey ? t('Secured') : t('Needs API key'),
        icon: ShieldCheck,
      },
      {
        label: t('Model selected'),
        value:
          modelsQuery.data?.[0] ?? (modelsQuery.isPending ? t('Loading') : '—'),
        icon: Timer,
      },
    ],
    [apiInfoItems, modelsQuery.data, modelsQuery.isPending, preferredKey, t]
  )

  const requestExample = useMemo<RequestExample>(() => {
    const endpoint = normalizeEndpoint(apiInfoItems[0]?.url)
    const model = modelsQuery.data?.[0] ?? 'gpt-4o-mini'
    const keyName = preferredKey?.name ?? t('No API key yet')
    const ready = Boolean(preferredKey?.id && model)

    return {
      endpoint,
      model,
      keyName,
      keyId: preferredKey?.id,
      displayKey: preferredKey
        ? formatDisplayKey(`sk-${preferredKey.key}`)
        : 'sk-...',
      ready,
    }
  }, [apiInfoItems, modelsQuery.data, preferredKey, t])

  const completedStepCount = startSteps.filter((step) => step.completed).length
  const setupComplete = completedStepCount === startSteps.length
  const setupStatusReady = apiKeysQuery.isFetched && Boolean(user)
  const setupGuideExpanded =
    manualSetupGuideExpanded ?? (setupStatusReady && !setupComplete)
  const panelPlan = useMemo(
    () =>
      getOverviewPanelPlan({
        isAdmin,
        apiInfo: showApiInfoPanel,
        announcements: showAnnouncementsPanel,
        faq: showFAQPanel,
        uptime: showUptimePanel,
      }),
    [
      isAdmin,
      showAnnouncementsPanel,
      showApiInfoPanel,
      showFAQPanel,
      showUptimePanel,
    ]
  )

  const handleSetupGuideToggle = () => {
    const nextExpanded = !setupGuideExpanded
    setManualSetupGuideExpanded(nextExpanded)
    saveSetupGuideExpanded(nextExpanded)
  }

  return (
    <div className='yucore-dashboard-overview flex flex-col gap-4'>
      <OverviewWorkspace
        requestCount={user ? requestCount : undefined}
        remainingQuota={user ? remainQuota : undefined}
        usedQuota={user ? usedQuota : undefined}
        modelCount={modelsQuery.data?.length}
      />

      {setupGuideExpanded ? (
        <CardStaggerContainer className='grid items-stretch gap-4 2xl:grid-cols-[minmax(0,1fr)_22rem]'>
          <CardStaggerItem className='yucore-paper-ui yucore-setup-panel @container h-full min-w-0 border'>
            <div className='relative h-full overflow-hidden p-4 sm:p-5'>
              <div className='relative grid gap-4 @min-[42rem]:grid-cols-[minmax(0,1fr)_minmax(0,0.95fr)]'>
                <div className='flex min-w-0 flex-col gap-5'>
                  <div className='flex flex-wrap items-start justify-between gap-3'>
                    <h3 className='flex items-center gap-2 text-sm font-semibold'>
                      <ListChecks
                        className='yucore-setup-accent size-4'
                        aria-hidden='true'
                      />
                      {t('Setup guide')}
                    </h3>
                    <div className='flex flex-wrap items-center gap-2'>
                      <Button
                        variant='outline'
                        size='sm'
                        className='yucore-setup-action'
                        onClick={handleSetupGuideToggle}
                      >
                        <ChevronUp data-icon='inline-start' />
                        {t('Hide setup guide')}
                      </Button>
                      <Button
                        size='sm'
                        className='yucore-paper-primary'
                        render={<Link to='/keys' />}
                      >
                        <KeyRound data-icon='inline-start' />
                        {t('Create API Key')}
                      </Button>
                    </div>
                  </div>

                  <div className='grid gap-3'>
                    <ReadinessMeter
                      completed={completedStepCount}
                      total={startSteps.length}
                    />
                    <ol>
                      {startSteps.map((step, index) => (
                        <StartStepItem
                          key={step.title}
                          step={step}
                          index={index}
                          isLast={index === startSteps.length - 1}
                        />
                      ))}
                    </ol>
                  </div>
                </div>

                <RequestPreview
                  example={requestExample}
                  signals={heroSignals}
                />
              </div>
            </div>
          </CardStaggerItem>

          <CardStaggerItem className='yucore-paper-ui yucore-setup-panel h-full min-w-0 border p-4 sm:p-5'>
            <div className='flex h-full flex-col gap-4'>
              <h3 className='flex items-center gap-2 text-sm font-semibold'>
                <Sparkles
                  className='yucore-setup-accent size-4'
                  aria-hidden='true'
                />
                {t('Recommended actions')}
              </h3>
              <div className='grid gap-2'>
                {visibleQuickActions.map((action) => (
                  <QuickActionItem key={action.title} action={action} />
                ))}
              </div>
            </div>
          </CardStaggerItem>
        </CardStaggerContainer>
      ) : (
        <CardStaggerContainer>
          <CardStaggerItem className='yucore-paper-ui yucore-setup-panel min-w-0 border'>
            <div className='relative overflow-hidden px-4 py-3 sm:px-5'>
              <div className='relative flex flex-wrap items-center justify-between gap-3'>
                <div className='flex min-w-0 items-center gap-3'>
                  <span
                    className={cn(
                      'yucore-setup-icon flex size-9 shrink-0 items-center justify-center rounded-lg border',
                      setupComplete && 'yucore-setup-complete'
                    )}
                  >
                    {setupComplete ? (
                      <Check className='size-4' aria-hidden='true' />
                    ) : (
                      <ListChecks className='size-4' aria-hidden='true' />
                    )}
                  </span>
                  <div className='min-w-0'>
                    <div className='flex items-center gap-2'>
                      <h3 className='text-sm font-semibold'>
                        {setupComplete
                          ? t('Setup guide complete')
                          : t('Setup guide')}
                      </h3>
                      <span className='yucore-setup-meta text-xs'>
                        {t('Setup progress: {{completed}}/{{total}}', {
                          completed: completedStepCount,
                          total: startSteps.length,
                        })}
                      </span>
                    </div>
                    <p className='yucore-setup-meta block text-xs'>
                      {setupComplete
                        ? t(
                            'Your setup guide is collapsed so usage stays in focus.'
                          )
                        : t('Setup guide is collapsed. Expand it anytime.')}
                    </p>
                  </div>
                </div>

                <div className='flex flex-wrap items-center gap-2'>
                  {visibleQuickActions.map((action) => (
                    <CompactQuickAction key={action.title} action={action} />
                  ))}
                  <Button
                    variant='outline'
                    size='sm'
                    className='yucore-setup-action'
                    onClick={handleSetupGuideToggle}
                  >
                    <ChevronDown data-icon='inline-start' />
                    {t('Show setup guide')}
                  </Button>
                </div>
              </div>
            </div>
          </CardStaggerItem>
        </CardStaggerContainer>
      )}

      {isAdmin && <TodayRechargeCard />}

      <Suspense fallback={<OverviewSecondaryPanelsFallback plan={panelPlan} />}>
        <LazyOverviewSecondaryPanels plan={panelPlan} />
      </Suspense>
    </div>
  )
}
