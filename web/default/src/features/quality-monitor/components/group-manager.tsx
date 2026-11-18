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
import { Delete02Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'

import { removeQualityMonitorGroup } from '../api'
import type { QualityMonitorOptions, QualityMonitorPlan } from '../types'

export function GroupManager(props: {
  options: QualityMonitorOptions
  plans: QualityMonitorPlan[]
  isRunning: boolean
  isTaskLoading: boolean
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<string>()
  const [clearHistory, setClearHistory] = useState(false)
  const groups = useMemo(() => {
    const names = new Set(props.plans.flatMap((plan) => plan.groups))
    for (const scope of props.options.result_scopes ?? []) {
      names.add(scope.group)
    }
    return [...names].sort((a, b) => a.localeCompare(b))
  }, [props.plans, props.options.result_scopes])
  const remove = useMutation({
    mutationFn: removeQualityMonitorGroup,
    onSuccess: () => {
      setSelected(undefined)
      setClearHistory(false)
      toast.success(t('Group removed from monitoring'))
      void queryClient.invalidateQueries({ queryKey: ['quality-monitor'] })
    },
  })

  return (
    <div className='flex flex-col gap-4'>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Remove groups from all monitoring plans. Probe history is kept unless you choose to delete it.'
        )}
      </p>
      {props.isRunning && (
        <Alert>
          <AlertDescription>
            {t(
              'Wait until the current probe finishes before removing groups or clearing history.'
            )}
          </AlertDescription>
        </Alert>
      )}
      {groups.length === 0 && (
        <p className='text-muted-foreground py-8 text-center'>
          {t('No monitored groups or saved history')}
        </p>
      )}
      <div className='divide-y rounded-xl border'>
        {groups.map((group) => {
          const planCount = props.plans.filter((plan) =>
            plan.groups.includes(group)
          ).length
          const hasHistory = props.options.result_scopes?.some(
            (scope) => scope.group === group
          )
          return (
            <div key={group} className='flex flex-wrap items-center gap-3 p-4'>
              <span className='min-w-0 flex-1 font-medium [overflow-wrap:anywhere]'>
                {group}
              </span>
              <Badge variant='secondary'>
                {t('Monitoring plans')}: {planCount}
              </Badge>
              {hasHistory && (
                <Badge variant='outline'>{t('Saved probe history')}</Badge>
              )}
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={
                  props.isRunning || props.isTaskLoading || remove.isPending
                }
                onClick={() => {
                  setSelected(group)
                  setClearHistory(false)
                }}
              >
                <HugeiconsIcon
                  icon={Delete02Icon}
                  data-icon='inline-start'
                  aria-hidden='true'
                />
                {t('Remove from monitoring')}
              </Button>
            </div>
          )
        })}
      </div>
      <ConfirmDialog
        open={selected !== undefined}
        onOpenChange={(open) => {
          if (!open && !remove.isPending) setSelected(undefined)
        }}
        title={t('Remove monitored group?')}
        desc={t(
          'Remove {{group}} from every monitoring plan. Plans with no groups will be paused. This does not delete the business group.',
          { group: selected ?? '' }
        )}
        confirmText={t('Remove from monitoring')}
        destructive
        isLoading={remove.isPending}
        disabled={props.isRunning || props.isTaskLoading}
        handleConfirm={() => {
          if (selected) {
            remove.mutate({ group: selected, clear_history: clearHistory })
          }
        }}
      >
        <Field orientation='horizontal'>
          <Checkbox
            id='monitor-clear-group-history'
            checked={clearHistory}
            onCheckedChange={(checked) => setClearHistory(Boolean(checked))}
            disabled={remove.isPending}
          />
          <div className='flex flex-col gap-1'>
            <FieldLabel htmlFor='monitor-clear-group-history'>
              {t('Also delete this group’s probe history')}
            </FieldLabel>
            <FieldDescription>
              {t('Deleting saved probe history cannot be undone.')}
            </FieldDescription>
          </div>
        </Field>
      </ConfirmDialog>
    </div>
  )
}
