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
import { ArrowDown, ArrowUp, Pencil, Trash2 } from 'lucide-react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import type { Option } from '@/components/multi-select'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

import type { PromptRoutingRule } from './lib/schema'

type Props = {
  rule: PromptRoutingRule
  channels: Option[]
  canMoveUp: boolean
  canMoveDown: boolean
  disabled: boolean
  onToggle: (enabled: boolean) => void
  onEdit: () => void
  onDelete: () => void
  onMove: (offset: number) => void
}

export function PromptRoutingRuleCard(props: Props) {
  const { t } = useTranslation()
  const id = useId()
  return (
    <Card size='sm'>
      <CardHeader>
        <CardTitle className='flex min-w-0 flex-wrap items-center gap-2'>
          <span className='min-w-0 break-all'>{props.rule.name}</span>
          <Badge variant='secondary'>
            {t('Priority')}: {props.rule.priority}
          </Badge>
          <Badge variant='outline'>
            {props.rule.match_type === 'regex'
              ? t('Regular expression')
              : t('Keyword')}
          </Badge>
          {props.rule.case_sensitive && (
            <Badge variant='outline'>{t('Case sensitive')}</Badge>
          )}
          <Badge variant='outline'>
            {props.rule.limit_enabled
              ? t('Cap: {{count}} preferred requests per customer', {
                  count: props.rule.max_requests,
                })
              : t('No request cap')}
          </Badge>
        </CardTitle>
      </CardHeader>
      <CardContent className='grid min-w-0 gap-3'>
        <p className='bg-muted rounded-md px-3 py-2 font-mono text-xs break-all whitespace-pre-wrap'>
          {props.rule.pattern}
        </p>
        <dl className='grid min-w-0 gap-2 text-sm'>
          <div className='grid gap-1 sm:grid-cols-[9rem_1fr]'>
            <dt className='text-muted-foreground'>{t('Applicable groups')}</dt>
            <dd className='min-w-0 break-words'>
              {props.rule.groups.join(', ')}
            </dd>
          </div>
          <div className='grid gap-1 sm:grid-cols-[9rem_1fr]'>
            <dt className='text-muted-foreground'>{t('Applicable models')}</dt>
            <dd className='min-w-0 break-words'>
              {props.rule.models.join(', ')}
            </dd>
          </div>
          <div className='grid gap-1 sm:grid-cols-[9rem_1fr]'>
            <dt className='text-muted-foreground'>{t('Target channels')}</dt>
            <dd className='min-w-0 break-words'>
              {props.rule.channel_ids
                .map(
                  (channelId) =>
                    props.channels.find(
                      (channel) => channel.value === String(channelId)
                    )?.label ?? `#${channelId}`
                )
                .join(' → ')}
            </dd>
          </div>
        </dl>
      </CardContent>
      <CardFooter className='flex-wrap justify-between gap-3'>
        <div className='flex items-center gap-2'>
          <Switch
            id={id}
            checked={props.rule.enabled}
            onCheckedChange={props.onToggle}
            disabled={props.disabled}
          />
          <Label htmlFor={id}>
            {props.rule.enabled ? t('Enabled') : t('Disabled')}
          </Label>
        </div>
        <div className='flex flex-wrap items-center gap-1'>
          <Button
            type='button'
            size='icon-sm'
            variant='ghost'
            aria-label={t('Move rule up')}
            disabled={props.disabled || !props.canMoveUp}
            onClick={() => props.onMove(-1)}
          >
            <ArrowUp aria-hidden='true' />
          </Button>
          <Button
            type='button'
            size='icon-sm'
            variant='ghost'
            aria-label={t('Move rule down')}
            disabled={props.disabled || !props.canMoveDown}
            onClick={() => props.onMove(1)}
          >
            <ArrowDown aria-hidden='true' />
          </Button>
          <Button
            type='button'
            size='sm'
            variant='ghost'
            disabled={props.disabled}
            onClick={props.onEdit}
          >
            <Pencil aria-hidden='true' />
            {t('Edit')}
          </Button>
          <Button
            type='button'
            size='sm'
            variant='ghost'
            disabled={props.disabled}
            onClick={props.onDelete}
          >
            <Trash2 aria-hidden='true' />
            {t('Delete')}
          </Button>
        </div>
      </CardFooter>
    </Card>
  )
}
