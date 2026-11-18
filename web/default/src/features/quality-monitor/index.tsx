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
import { BrainIcon, RefreshIcon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import {
  getLatestQualityMonitorTask,
  getQualityMonitorOptions,
  getQualityMonitorPlans,
  getQualityMonitorResults,
} from './api'
import { GroupManager } from './components/group-manager'
import { PlanManager } from './components/plan-manager'
import { ResultsHistory } from './components/results-history'
import { getGalleryGroups } from './lib/gallery-scopes'
import type { QualityMonitorFilters } from './types'

export function QualityMonitor() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const isAdmin = useAuthStore(
    (state) => (state.auth.user?.role ?? 0) >= ROLE.ADMIN
  )
  const [tab, setTab] = useState('results')
  const activeTab = isAdmin ? tab : 'results'
  const [filters, setFilters] = useState<QualityMonitorFilters>({
    group: '',
    model: '',
    page: 1,
    page_size: 20,
  })
  const options = useQuery({
    queryKey: ['quality-monitor', 'options'],
    queryFn: getQualityMonitorOptions,
    staleTime: 30_000,
  })
  const galleryGroups = useMemo(
    () => getGalleryGroups(options.data?.result_scopes, filters.plan_id),
    [options.data?.result_scopes, filters.plan_id]
  )
  const selectedGroup = galleryGroups.find(
    (group) => group.name === filters.group
  )
  const selectedModel = selectedGroup?.models.includes(filters.model)
    ? filters.model
    : ''
  const effectiveFilters = {
    ...filters,
    group: selectedGroup?.name ?? '',
    model: selectedModel,
    page:
      selectedGroup?.name === filters.group && selectedModel === filters.model
        ? filters.page
        : 1,
  }
  const results = useQuery({
    queryKey: ['quality-monitor', 'results', effectiveFilters],
    queryFn: () => getQualityMonitorResults(effectiveFilters),
    staleTime: 15_000,
    enabled: activeTab === 'results' && selectedGroup !== undefined,
  })
  const plans = useQuery({
    queryKey: ['quality-monitor', 'plans'],
    queryFn: getQualityMonitorPlans,
    enabled: isAdmin,
  })
  const latestTask = useQuery({
    queryKey: ['quality-monitor', 'latest-task'],
    queryFn: getLatestQualityMonitorTask,
    enabled: isAdmin,
    refetchInterval: (query) => {
      const status = query.state.data?.status
      return status === 'pending' || status === 'running' ? 1500 : 10_000
    },
  })
  const task = latestTask.data
  const isRunning = task?.status === 'pending' || task?.status === 'running'
  const observedActiveTask = useRef<string | undefined>(undefined)
  const observedTerminalTask = useRef<string | undefined>(undefined)
  useEffect(() => {
    if (isRunning) {
      observedActiveTask.current = task?.task_id
    } else if (task !== undefined) {
      const terminalTask = task ? `${task.task_id}:${task.status}` : 'none'
      const changed =
        observedActiveTask.current !== undefined ||
        (observedTerminalTask.current !== undefined &&
          observedTerminalTask.current !== terminalTask)
      observedActiveTask.current = undefined
      observedTerminalTask.current = terminalTask
      if (!changed) return
      void queryClient.invalidateQueries({
        queryKey: ['quality-monitor', 'results'],
      })
      void queryClient.invalidateQueries({
        queryKey: ['quality-monitor', 'plans'],
      })
      void queryClient.invalidateQueries({
        queryKey: ['quality-monitor', 'options'],
      })
    }
  }, [isRunning, task, queryClient])
  const items = results.data?.items ?? []

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Quality monitor')}</SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <Button
          type='button'
          variant='outline'
          disabled={options.isFetching || results.isFetching}
          onClick={() => {
            void queryClient.invalidateQueries({
              queryKey: ['quality-monitor'],
            })
          }}
        >
          <HugeiconsIcon
            icon={RefreshIcon}
            data-icon='inline-start'
            aria-hidden='true'
          />
          {t('Refresh')}
        </Button>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='mx-auto flex w-full max-w-[1600px] min-w-0 flex-col gap-5 pb-4'>
          {options.isError && (
            <Alert variant='destructive'>
              <AlertDescription>
                {t('Unable to load monitor options')}{' '}
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  onClick={() => void options.refetch()}
                >
                  {t('Retry')}
                </Button>
              </AlertDescription>
            </Alert>
          )}
          <Tabs
            value={activeTab}
            onValueChange={(value) => setTab(String(value))}
            className='gap-4'
          >
            {isAdmin && (
              <TabsList>
                <TabsTrigger value='results'>{t('Probe results')}</TabsTrigger>
                {isAdmin && (
                  <TabsTrigger value='plans'>
                    {t('Monitoring plans')}
                  </TabsTrigger>
                )}
                <TabsTrigger value='groups'>
                  {t('Monitoring groups')}
                </TabsTrigger>
              </TabsList>
            )}
            <TabsContent value='results' className='flex flex-col gap-4'>
              <div className='flex flex-col flex-wrap gap-3 sm:flex-row'>
                {isAdmin && (
                  <Field className='sm:max-w-xs'>
                    <FieldLabel htmlFor='quality-plan-filter'>
                      {t('Monitoring plan')}
                    </FieldLabel>
                    <NativeSelect
                      className='w-full'
                      id='quality-plan-filter'
                      value={filters.plan_id ?? ''}
                      onChange={(event) => {
                        const planID =
                          Number(event.currentTarget.value) || undefined
                        setFilters((previous) => ({
                          ...previous,
                          plan_id: planID,
                          group: '',
                          model: '',
                          page: 1,
                        }))
                      }}
                    >
                      <NativeSelectOption value=''>
                        {t('All plans')}
                      </NativeSelectOption>
                      {plans.data?.map((plan) => (
                        <NativeSelectOption key={plan.id} value={plan.id}>
                          {plan.name}
                        </NativeSelectOption>
                      ))}
                    </NativeSelect>
                  </Field>
                )}
              </div>
              {galleryGroups.length > 0 && (
                <section
                  aria-label={t('Monitored groups')}
                  className='flex min-w-0 flex-col gap-3'
                >
                  <p className='text-muted-foreground text-xs font-medium'>
                    {t('Monitored groups')}
                  </p>
                  <div className='flex flex-wrap gap-2'>
                    {galleryGroups.map((group) => (
                      <Button
                        key={group.name}
                        type='button'
                        variant='outline'
                        aria-pressed={selectedGroup?.name === group.name}
                        className='aria-pressed:border-primary/40 aria-pressed:bg-primary/10 aria-pressed:text-primary h-auto min-h-12 max-w-full justify-start rounded-xl px-4 py-3'
                        onClick={() =>
                          setFilters((previous) => ({
                            ...previous,
                            group: group.name,
                            model: '',
                            page: 1,
                          }))
                        }
                      >
                        <HugeiconsIcon
                          icon={BrainIcon}
                          className='size-5 shrink-0'
                          aria-hidden='true'
                        />
                        <span className='truncate'>{group.name}</span>
                      </Button>
                    ))}
                  </div>
                </section>
              )}
              {selectedGroup && (
                <div className='mt-2 flex flex-wrap items-center gap-2'>
                  <h2 className='min-w-0 text-lg font-semibold [overflow-wrap:anywhere]'>
                    {selectedGroup.name}
                  </h2>
                  {selectedGroup.models.length === 1 && (
                    <span className='text-muted-foreground rounded-md border px-2 py-1 font-mono text-[11px] [overflow-wrap:anywhere]'>
                      {selectedGroup.models[0]}
                    </span>
                  )}
                </div>
              )}
              {!selectedGroup && galleryGroups.length > 0 && (
                <p role='status' className='text-muted-foreground text-sm'>
                  {t(
                    'Select a monitored group to view its models and results.'
                  )}
                </p>
              )}
              {selectedGroup && (
                <Field className='sm:max-w-xs'>
                  <FieldLabel htmlFor='quality-model-filter'>
                    {t('Model')}
                  </FieldLabel>
                  <NativeSelect
                    className='w-full'
                    id='quality-model-filter'
                    value={selectedModel}
                    onChange={(event) => {
                      const model = event.currentTarget.value
                      setFilters((previous) => ({
                        ...previous,
                        group: selectedGroup.name,
                        model,
                        page: 1,
                      }))
                    }}
                  >
                    <NativeSelectOption value=''>
                      {t('All models')}
                    </NativeSelectOption>
                    {selectedGroup.models.map((model) => (
                      <NativeSelectOption key={model} value={model}>
                        {model}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                </Field>
              )}
              {(options.isLoading || results.isLoading) && (
                <Skeleton className='h-64 rounded-xl' />
              )}
              {results.isError && (
                <Alert variant='destructive'>
                  <AlertDescription>
                    {t('Unable to load probe results')}{' '}
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      onClick={() => void results.refetch()}
                    >
                      {t('Retry')}
                    </Button>
                  </AlertDescription>
                </Alert>
              )}
              {!options.isLoading &&
                !options.isError &&
                !results.isLoading &&
                !results.isError &&
                (selectedGroup !== undefined || galleryGroups.length === 0) && (
                  <ResultsHistory
                    items={items}
                    total={results.data?.total ?? 0}
                    page={effectiveFilters.page}
                    pageSize={filters.page_size}
                    isAdmin={isAdmin}
                    isFetching={results.isFetching}
                    onPageChange={(page) =>
                      setFilters({ ...effectiveFilters, page })
                    }
                  />
                )}
            </TabsContent>
            {isAdmin && (
              <TabsContent value='groups'>
                {options.data && plans.data ? (
                  <GroupManager
                    options={options.data}
                    plans={plans.data}
                    isRunning={isRunning}
                    isTaskLoading={latestTask.isLoading}
                  />
                ) : (
                  <Skeleton className='h-64 rounded-xl' />
                )}
              </TabsContent>
            )}
            {isAdmin && (
              <TabsContent value='plans'>
                {options.data && (
                  <PlanManager
                    options={options.data}
                    task={task}
                    isTaskLoading={latestTask.isLoading}
                    onViewResults={(planId) => {
                      setFilters((previous) => ({
                        ...previous,
                        plan_id: planId,
                        group: '',
                        model: '',
                        page: 1,
                      }))
                      setTab('results')
                    }}
                  />
                )}
                {options.isLoading && <Skeleton className='h-64 rounded-xl' />}
              </TabsContent>
            )}
          </Tabs>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
