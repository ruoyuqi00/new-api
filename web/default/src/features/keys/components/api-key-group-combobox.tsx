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
import {
  ChevronsUpDown,
  Image as ImageIcon,
  Network,
  Video,
} from 'lucide-react'
import { useState, type ComponentProps, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { cn } from '@/lib/utils'

import {
  filterApiKeyGroupOptions,
  getApiKeyGroupProtocolNode,
  getApiKeyGroupSections,
  getGroupFamilyLabel,
  type ApiKeyGroupFamily,
  type ApiKeyGroupProtocol,
  type ApiKeyGroupFamilyFilter,
} from '../lib/api-key-group-protocols'

export type ApiKeyGroupOption = {
  value: string
  label: string
  desc?: string
  ratio?: number | string
  protocols?: ApiKeyGroupProtocol[]
  endpointPaths?: string[]
  modelFamilies?: ApiKeyGroupFamily[]
}

const familyFilters: Array<{
  value: ApiKeyGroupFamilyFilter
  label: string
  icon?: ReactNode
}> = [
  { value: 'all', label: 'All', icon: <Network aria-hidden='true' /> },
  { value: 'gpt', label: 'GPT' },
  { value: 'claude', label: 'Claude' },
  { value: 'gemini', label: 'Gemini' },
  { value: 'image', label: 'Image', icon: <ImageIcon aria-hidden='true' /> },
  { value: 'video', label: 'Video', icon: <Video aria-hidden='true' /> },
  { value: 'other', label: 'Other' },
]

type ApiKeyGroupComboboxProps = Pick<
  ComponentProps<typeof Button>,
  'id' | 'aria-describedby' | 'aria-invalid'
> & {
  options: ApiKeyGroupOption[]
  value?: string
  onValueChange: (value: string) => void
  placeholder?: string
  disabled?: boolean
}

function formatGroupRatio(
  ratio: ApiKeyGroupOption['ratio'],
  ratioLabel: string
) {
  if (ratio === undefined || ratio === null || ratio === '') return null
  return `${ratio}x ${ratioLabel}`
}

function GroupRatioBadge(props: {
  ratio: ApiKeyGroupOption['ratio']
  className?: string
}) {
  const { t } = useTranslation()
  const label = formatGroupRatio(props.ratio, t('Ratio'))

  if (!label) return null

  return (
    <Badge
      variant='outline'
      className={cn(
        'yucore-key-ratio h-5 max-w-28 rounded-md px-2 font-mono text-[10px] font-semibold',
        props.className
      )}
    >
      <span className='truncate'>{label}</span>
    </Badge>
  )
}

function ProtocolNode(props: { option: ApiKeyGroupOption }) {
  return (
    <span className='yucore-key-icon grid size-8 shrink-0 place-items-center rounded-md font-mono text-[10px] font-semibold'>
      {getApiKeyGroupProtocolNode(props.option)}
    </span>
  )
}

function MultiProtocolBadge() {
  const { t } = useTranslation()

  return (
    <Badge
      variant='outline'
      className='yucore-key-ratio h-auto rounded-sm px-1.5 py-0.5 text-[10px] font-medium whitespace-normal'
    >
      {t('Multi-protocol')}
    </Badge>
  )
}

export function ApiKeyGroupCombobox(props: ApiKeyGroupComboboxProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [searchValue, setSearchValue] = useState('')
  const [familyFilter, setFamilyFilter] =
    useState<ApiKeyGroupFamilyFilter>('all')
  const selectedOption = props.options.find(
    (option) => option.value === props.value
  )
  const filteredOptions = filterApiKeyGroupOptions(
    props.options,
    familyFilter,
    searchValue
  )
  const sections =
    familyFilter === 'all'
      ? getApiKeyGroupSections(filteredOptions)
      : [{ family: familyFilter, options: filteredOptions }]

  const handleSelect = (selectedValue: string) => {
    props.onValueChange(selectedValue)
    setOpen(false)
    setSearchValue('')
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            type='button'
            variant='outline'
            id={props.id}
            aria-describedby={props['aria-describedby']}
            aria-invalid={props['aria-invalid']}
            aria-expanded={open}
            disabled={props.disabled}
            className='yucore-key-group-trigger h-auto min-h-10 w-full justify-between gap-2 px-3 py-2 text-start'
          />
        }
      >
        <span className='flex min-w-0 flex-1 items-center gap-2.5'>
          <span className='min-w-0 flex-1'>
            <span className='block truncate font-semibold'>
              {selectedOption?.label ||
                props.value ||
                props.placeholder ||
                t('Select a group')}
            </span>
            {selectedOption?.desc &&
              selectedOption.desc !== selectedOption.label && (
                <span className='text-muted-foreground block truncate text-xs'>
                  {selectedOption.desc}
                </span>
              )}
          </span>
          <span className='hidden sm:block'>
            <GroupRatioBadge ratio={selectedOption?.ratio} />
          </span>
        </span>
        <ChevronsUpDown className='size-4 shrink-0 opacity-50' />
      </PopoverTrigger>

      <PopoverContent
        className='yucore-paper-ui yucore-key-group-picker w-[min(29rem,calc(100vw-2rem))] overflow-hidden rounded-xl p-0'
        align='start'
        onWheel={(event) => event.stopPropagation()}
        onTouchMove={(event) => event.stopPropagation()}
        onPointerDown={(event) => event.stopPropagation()}
      >
        <Command
          className='rounded-none bg-transparent p-0'
          shouldFilter={false}
        >
          <div className='border-b p-2.5'>
            <CommandInput
              className='font-normal'
              placeholder={t('Search groups, descriptions, or API endpoints')}
              value={searchValue}
              onValueChange={setSearchValue}
            />
            <div
              className='mt-2 flex [scrollbar-width:none] gap-1 overflow-x-auto [&::-webkit-scrollbar]:hidden'
              role='group'
              aria-label={t('Model family')}
            >
              {familyFilters.map((filter) => {
                const active = familyFilter === filter.value
                return (
                  <button
                    key={filter.value}
                    type='button'
                    aria-pressed={active}
                    onClick={() => setFamilyFilter(filter.value)}
                    className='yucore-key-family inline-flex h-8 shrink-0 items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium [&_svg]:size-3'
                  >
                    {filter.icon}
                    {t(filter.label)}
                  </button>
                )
              })}
            </div>
          </div>

          <div className='text-muted-foreground flex flex-wrap items-center justify-between gap-1 px-3 py-2 text-xs'>
            <span className='text-foreground'>
              {t(getGroupFamilyLabel(familyFilter))}
            </span>
            <span>
              {t('{{count}} available groups', {
                count: filteredOptions.length,
              })}
            </span>
          </div>

          <CommandList className='max-h-[min(17rem,36dvh)] scroll-py-1 overflow-y-auto px-1.5 pb-2'>
            <CommandEmpty>{t('No group found.')}</CommandEmpty>
            {sections.map((section) => (
              <CommandGroup
                key={section.family}
                heading={t(getGroupFamilyLabel(section.family))}
                className='p-0'
              >
                {section.options.map((option) => {
                  const selected = props.value === option.value
                  const endpoints = option.endpointPaths?.slice(0, 2) ?? []
                  const remainingEndpointCount = Math.max(
                    0,
                    (option.endpointPaths?.length ?? 0) - endpoints.length
                  )

                  return (
                    <CommandItem
                      key={option.value}
                      value={option.value}
                      data-checked={selected}
                      onSelect={() => handleSelect(option.value)}
                      className='yucore-key-option min-h-12 items-start gap-2.5 rounded-md border px-2.5 py-2 transition-colors'
                    >
                      <ProtocolNode option={option} />
                      <span className='min-w-0 flex-1'>
                        <span className='flex min-w-0 items-center gap-1.5'>
                          <span className='truncate text-sm font-semibold'>
                            {option.label}
                          </span>
                          {(option.protocols?.length ?? 0) > 1 && (
                            <MultiProtocolBadge />
                          )}
                        </span>
                        {option.desc && (
                          <span className='text-muted-foreground mt-0.5 block truncate text-[11px]'>
                            {option.desc}
                          </span>
                        )}
                        {endpoints.length > 0 && (
                          <span className='mt-1.5 flex min-w-0 flex-wrap gap-1'>
                            {endpoints.map((endpoint) => (
                              <span
                                key={endpoint}
                                data-route-endpoint
                                className='yucore-key-ratio max-w-full rounded-sm border px-1.5 py-0.5 font-mono text-[10px] [overflow-wrap:anywhere]'
                              >
                                {endpoint}
                              </span>
                            ))}
                            {remainingEndpointCount > 0 && (
                              <span className='text-muted-foreground px-1 py-0.5 font-mono text-[9px]'>
                                +{remainingEndpointCount}
                              </span>
                            )}
                          </span>
                        )}
                      </span>
                      <GroupRatioBadge
                        ratio={option.ratio}
                        className='self-center'
                      />
                    </CommandItem>
                  )
                })}
              </CommandGroup>
            ))}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  )
}
