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
import { zodResolver } from '@hookform/resolvers/zod'
import { skipToken, useQuery } from '@tanstack/react-query'
import { ChevronDown, KeyRound, Settings2, WalletCards, X } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useForm, type SubmitErrorHandler } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { DateTimePicker } from '@/components/datetime-picker'
import {
  SideDrawerSection,
  SideDrawerSectionHeader,
  sideDrawerSwitchItemClassName,
} from '@/components/drawer-layout'
import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useStatus } from '@/hooks/use-status'
import { getUserModels, getUserGroups } from '@/lib/api'
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'
import { resolvePublicAddresses } from '@/lib/public-addresses'
import { cn } from '@/lib/utils'

import { createApiKey, updateApiKey, getApiKey } from '../api'
import { ERROR_MESSAGES, SUCCESS_MESSAGES } from '../constants'
import {
  getApiKeyFormSchema,
  type ApiKeyFormValues,
  getApiKeyFormDefaultValues,
  transformFormDataToPayload,
  transformApiKeyToFormDefaults,
} from '../lib'
import type {
  ApiKeyGroupFamily,
  ApiKeyGroupProtocol,
} from '../lib/api-key-group-protocols'
import type { ApiKey } from '../types'
import {
  ApiKeyGroupCombobox,
  type ApiKeyGroupOption,
} from './api-key-group-combobox'
import { ApiKeyProtocolCapabilities } from './api-key-protocol-capabilities'
import { useApiKeys } from './api-keys-provider'

import './api-key-editor.css'

type ApiKeyEditorDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  currentRow?: ApiKey
}

export function ApiKeyEditorDialog({
  open,
  onOpenChange,
  currentRow,
}: ApiKeyEditorDialogProps) {
  const { t } = useTranslation()
  const isUpdate = !!currentRow
  const { triggerRefresh } = useApiKeys()
  const { status } = useStatus()
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [loadedKeyId, setLoadedKeyId] = useState<number>()
  const keyId = currentRow?.id
  const defaultUseAutoGroup = status?.default_use_auto_group === true

  // Fetch models
  const { data: modelsData } = useQuery({
    queryKey: ['user-models'],
    queryFn: getUserModels,
    enabled: open,
    staleTime: 0,
  })

  // Fetch groups
  const groupsQuery = useQuery({
    queryKey: ['user-groups'],
    queryFn: getUserGroups,
    enabled: open,
    staleTime: 0,
  })

  const models = modelsData?.data || []
  const groupsData = groupsQuery.data
  const groups = useMemo<ApiKeyGroupOption[]>(
    () =>
      Object.entries(groupsData?.data ?? {}).map(([key, info]) => ({
        value: key,
        label: key,
        desc: info.desc || key,
        ratio: info.ratio,
        protocols: (info.protocols ?? []) as ApiKeyGroupProtocol[],
        endpointPaths: info.endpoint_paths ?? [],
        modelFamilies: (info.model_families ?? []) as ApiKeyGroupFamily[],
      })),
    [groupsData]
  )
  const backendHasAuto = groups.some((group) => group.value === 'auto')
  const keyQuery = useQuery({
    queryKey: ['api-key-details', keyId],
    queryFn:
      keyId === undefined
        ? skipToken
        : async () => {
            const result = await getApiKey(keyId)
            if (!result.success || !result.data) throw new Error(result.message)
            return result.data
          },
    enabled: open && keyId !== undefined,
    staleTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const schema = getApiKeyFormSchema(t)

  const form = useForm<ApiKeyFormValues>({
    resolver: zodResolver(schema),
    defaultValues: getApiKeyFormDefaultValues(defaultUseAutoGroup),
  })

  useEffect(() => {
    if (!open) {
      setLoadedKeyId(undefined)
      setAdvancedOpen(false)
      form.reset(getApiKeyFormDefaultValues(false))
      return
    }

    if (
      keyId !== undefined &&
      loadedKeyId !== keyId &&
      keyQuery.data &&
      !keyQuery.isFetching &&
      !keyQuery.isError
    ) {
      form.reset(transformApiKeyToFormDefaults(keyQuery.data))
      setLoadedKeyId(keyId)
    }
  }, [
    form,
    keyId,
    keyQuery.data,
    keyQuery.isError,
    keyQuery.isFetching,
    loadedKeyId,
    open,
  ])

  useEffect(() => {
    if (!open || isUpdate || form.getFieldState('group').isDirty) return
    const useAuto = defaultUseAutoGroup && backendHasAuto
    form.setValue('group', useAuto ? 'auto' : '')
    form.setValue('cross_group_retry', useAuto)
  }, [backendHasAuto, defaultUseAutoGroup, form, isUpdate, open])

  const isFormReady = !isUpdate || keyId === loadedKeyId

  const onSubmit = async (data: ApiKeyFormValues) => {
    if (isSubmitting) return
    setIsSubmitting(true)
    let createdCount = 0
    try {
      const basePayload = transformFormDataToPayload(data)

      if (isUpdate && currentRow) {
        const result = await updateApiKey({
          ...basePayload,
          id: currentRow.id,
        })
        if (result.success) {
          toast.success(t(SUCCESS_MESSAGES.API_KEY_UPDATED))
          onOpenChange(false)
          triggerRefresh()
        } else {
          toast.error(result.message || t(ERROR_MESSAGES.UPDATE_FAILED))
        }
      } else {
        // Create mode - handle batch creation
        const count = data.tokenCount || 1
        for (let i = 0; i < count; i++) {
          const result = await createApiKey({
            ...basePayload,
            name:
              i === 0 && data.name
                ? data.name
                : `${data.name || 'default'}-${Math.random().toString(36).slice(2, 8)}`,
          })
          if (result.success) {
            createdCount++
          } else {
            toast.error(result.message || t(ERROR_MESSAGES.CREATE_FAILED))
            break
          }
        }
      }
    } catch {
      toast.error(t(ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsSubmitting(false)
      if (createdCount > 0) {
        toast.success(
          t('Successfully created {{count}} API Key(s)', {
            count: createdCount,
          })
        )
        onOpenChange(false)
        triggerRefresh()
      }
    }
  }

  const onInvalid: SubmitErrorHandler<ApiKeyFormValues> = () => {
    toast.error(t('Please fix the highlighted fields before saving'))
  }

  const handleSetExpiry = (months: number, days: number, hours: number) => {
    if (months === 0 && days === 0 && hours === 0) {
      form.setValue('expired_time', undefined)
      return
    }

    const now = new Date()
    now.setMonth(now.getMonth() + months)
    now.setDate(now.getDate() + days)
    now.setHours(now.getHours() + hours)

    form.setValue('expired_time', now)
  }

  const { meta: currencyMeta } = getCurrencyDisplay()
  const currencyLabel = getCurrencyLabel()
  const tokensOnly = currencyMeta.kind === 'tokens'
  const quotaLabel = t('Quota ({{currency}})', { currency: currencyLabel })
  const quotaPlaceholder = tokensOnly
    ? t('Enter quota in tokens')
    : t('Enter quota in {{currency}}', { currency: currencyLabel })
  let submitLabel = t('Create API Key')
  if (isSubmitting) {
    submitLabel = t('Saving...')
  } else if (isUpdate) {
    submitLabel = t('Save changes')
  }
  const selectedGroup = form.watch('group')
  const unlimitedQuota = form.watch('unlimited_quota')
  const { dirtyFields } = form.formState

  return (
    <Dialog
      open={open}
      onOpenChange={(value) => {
        if (!isSubmitting) onOpenChange(value)
      }}
    >
      <DialogContent
        className='yucore-paper-ui yucore-key-dialog flex max-h-[calc(100dvh-1rem)] w-[calc(100%-1rem)] flex-col gap-0 overflow-hidden p-0 sm:max-h-[calc(100dvh-3rem)] sm:max-w-2xl'
        showCloseButton={false}
      >
        <DialogHeader className='flex shrink-0 flex-row items-start gap-3 border-b px-4 py-4 sm:px-6'>
          <span className='yucore-key-icon grid size-10 shrink-0 place-items-center rounded-lg'>
            <KeyRound className='size-5' aria-hidden='true' />
          </span>
          <div className='min-w-0 flex-1 space-y-1.5'>
            <DialogTitle className='text-lg leading-tight font-semibold'>
              {isUpdate ? t('Update API Key') : t('Create API Key')}
            </DialogTitle>
            <DialogDescription>
              {isUpdate
                ? t('Update the API key by providing necessary info.')
                : t(
                    'Configure API key access groups and routing capabilities.'
                  )}
            </DialogDescription>
          </div>
          <DialogClose
            render={
              <Button
                type='button'
                size='icon'
                variant='ghost'
                aria-label={t('Close')}
                disabled={isSubmitting}
              />
            }
          >
            <X aria-hidden='true' />
          </DialogClose>
        </DialogHeader>
        {!isFormReady && (
          <div
            className='flex items-center justify-between gap-3 px-4 py-6 sm:px-6'
            aria-live='polite'
          >
            {keyQuery.isError ? t('Failed to load API keys') : t('Loading')}
            {keyQuery.isError && (
              <Button variant='outline' onClick={() => void keyQuery.refetch()}>
                {t('Retry')}
              </Button>
            )}
          </div>
        )}
        {isFormReady && (
          <Form {...form}>
            <form
              id='api-key-form'
              onSubmit={form.handleSubmit(onSubmit, onInvalid)}
              className='min-h-0 min-w-0 space-y-4 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6'
            >
              <SideDrawerSection>
                <SideDrawerSectionHeader
                  title={t('Basic Information')}
                  description={t(
                    'Set the key name and accessible model groups'
                  )}
                  icon={<KeyRound className='size-4' />}
                />
                <div className='grid min-w-0 items-start gap-4 sm:grid-cols-2'>
                  <FormField
                    control={form.control}
                    name='name'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Name')}</FormLabel>
                        <FormControl>
                          <Input {...field} placeholder={t('Enter a name')} />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='group'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Group')}</FormLabel>
                        <FormControl>
                          <ApiKeyGroupCombobox
                            options={groups}
                            value={field.value}
                            onValueChange={field.onChange}
                            placeholder={t('Select a group')}
                            disabled={
                              groupsQuery.isPending || groupsQuery.isError
                            }
                          />
                        </FormControl>
                        {groupsQuery.isError && (
                          <Button
                            type='button'
                            size='sm'
                            variant='outline'
                            onClick={() => void groupsQuery.refetch()}
                          >
                            {t('Retry')}
                          </Button>
                        )}
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>

                {selectedGroup === 'auto' && (
                  <FormField
                    control={form.control}
                    name='cross_group_retry'
                    render={({ field }) => (
                      <FormItem className={sideDrawerSwitchItemClassName()}>
                        <div className='flex flex-col gap-0.5'>
                          <FormLabel className='text-sm'>
                            {t('Cross-group retry')}
                          </FormLabel>
                          <FormDescription className='line-clamp-2 text-xs sm:line-clamp-none'>
                            {t(
                              'When enabled, if channels in the current group fail, it will try channels in the next group in order.'
                            )}
                          </FormDescription>
                        </div>
                        <FormControl>
                          <Switch
                            checked={!!field.value}
                            onCheckedChange={field.onChange}
                          />
                        </FormControl>
                      </FormItem>
                    )}
                  />
                )}

                <FormField
                  control={form.control}
                  name='expired_time'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Expiration Time')}</FormLabel>
                      <div className='grid min-w-0 gap-2'>
                        <FormControl>
                          <DateTimePicker
                            value={field.value}
                            onChange={field.onChange}
                            placeholder={t('Never expires')}
                            className='min-w-0 [&_input[type=time]]:w-24'
                            popoverClassName='yucore-paper-ui yucore-key-calendar'
                          />
                        </FormControl>
                        <div className='grid grid-cols-2 gap-2 min-[375px]:grid-cols-4 sm:flex'>
                          <Button
                            type='button'
                            variant='outline'
                            size='sm'
                            className='px-2 text-xs sm:px-3 sm:text-sm'
                            aria-pressed={!field.value}
                            onClick={() => handleSetExpiry(0, 0, 0)}
                          >
                            {t('Never')}
                          </Button>
                          <Button
                            type='button'
                            variant='outline'
                            size='sm'
                            className='px-2 text-xs sm:px-3 sm:text-sm'
                            onClick={() => handleSetExpiry(1, 0, 0)}
                          >
                            {t('1 Month')}
                          </Button>
                          <Button
                            type='button'
                            variant='outline'
                            size='sm'
                            className='px-2 text-xs sm:px-3 sm:text-sm'
                            onClick={() => handleSetExpiry(0, 1, 0)}
                          >
                            {t('1 Day')}
                          </Button>
                          <Button
                            type='button'
                            variant='outline'
                            size='sm'
                            className='px-2 text-xs sm:px-3 sm:text-sm'
                            onClick={() => handleSetExpiry(0, 0, 1)}
                          >
                            {t('1 Hour')}
                          </Button>
                        </div>
                      </div>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                {!isUpdate && (
                  <FormField
                    control={form.control}
                    name='tokenCount'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Quantity')}</FormLabel>
                        <FormControl>
                          <Input
                            {...field}
                            className='max-w-32'
                            type='number'
                            min='1'
                            placeholder={t('Number of keys to create')}
                            onChange={(e) =>
                              field.onChange(
                                Number.parseInt(e.target.value, 10) || 1
                              )
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'Create multiple API keys at once (random suffix will be added to names)'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}
              </SideDrawerSection>

              <SideDrawerSection>
                <SideDrawerSectionHeader
                  title={t('Quota Settings')}
                  description={t('Set quota amount and limits')}
                  icon={<WalletCards className='size-4' />}
                />
                {!unlimitedQuota && (
                  <FormField
                    control={form.control}
                    name='remain_quota_dollars'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{quotaLabel}</FormLabel>
                        <FormControl>
                          <Input
                            {...field}
                            type='number'
                            step={tokensOnly ? 1 : 0.01}
                            placeholder={quotaPlaceholder}
                            onChange={(e) =>
                              field.onChange(
                                Number.parseFloat(e.target.value) || 0
                              )
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {tokensOnly
                            ? t('Enter the quota amount in tokens')
                            : t('Enter the quota amount in {{currency}}', {
                                currency: currencyLabel,
                              })}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}

                <FormField
                  control={form.control}
                  name='unlimited_quota'
                  render={({ field }) => (
                    <FormItem className={sideDrawerSwitchItemClassName()}>
                      <div className='flex flex-col gap-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Unlimited Quota')}
                        </FormLabel>
                        <FormDescription className='text-xs'>
                          {t('Enable unlimited quota for this API key')}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
              </SideDrawerSection>

              {keyId !== undefined && (
                <ApiKeyProtocolCapabilities
                  key={keyId}
                  keyId={keyId}
                  baseURL={resolvePublicAddresses(status).apiAddress}
                  hasUnsavedAccessChanges={
                    !!dirtyFields.group || !!dirtyFields.model_limits
                  }
                />
              )}

              <Collapsible open={advancedOpen} onOpenChange={setAdvancedOpen}>
                <SideDrawerSection>
                  <CollapsibleTrigger
                    render={
                      <button
                        type='button'
                        className='hover:bg-muted/40 flex w-full items-center gap-3 rounded-md py-1.5 text-left transition-colors'
                      />
                    }
                  >
                    <span className='yucore-key-icon grid size-8 shrink-0 place-items-center rounded-md'>
                      <Settings2 className='size-4' aria-hidden='true' />
                    </span>
                    <span className='min-w-0 flex-1'>
                      <span className='block text-sm font-semibold'>
                        {t('Advanced Settings')}
                      </span>
                      <span className='text-muted-foreground block text-xs'>
                        {t('Set API key access restrictions')}
                      </span>
                    </span>
                    <ChevronDown
                      className={cn(
                        'text-muted-foreground size-4 shrink-0 transition-transform',
                        advancedOpen && 'rotate-180'
                      )}
                    />
                  </CollapsibleTrigger>
                  <CollapsibleContent>
                    <div className='flex flex-col gap-4 pt-2'>
                      <FormField
                        control={form.control}
                        name='allow_user_quota_query'
                        render={({ field }) => (
                          <FormItem className={sideDrawerSwitchItemClassName()}>
                            <div className='flex flex-col gap-0.5'>
                              <FormLabel className='text-sm'>
                                {t('Allow querying account balance')}
                              </FormLabel>
                              <FormDescription className='text-xs'>
                                {t(
                                  'Anyone with this API key can query your account balance and total usage when enabled.'
                                )}
                              </FormDescription>
                            </div>
                            <FormControl>
                              <Switch
                                checked={field.value}
                                onCheckedChange={field.onChange}
                              />
                            </FormControl>
                          </FormItem>
                        )}
                      />

                      <FormField
                        control={form.control}
                        name='model_limits'
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t('Model Limits')}</FormLabel>
                            <FormControl>
                              <MultiSelect
                                options={models.map((m) => ({
                                  label: m,
                                  value: m,
                                }))}
                                selected={field.value}
                                onChange={field.onChange}
                                placeholder={t(
                                  'Select models (empty for allow all)'
                                )}
                              />
                            </FormControl>
                            <FormDescription>
                              {t(
                                'Limit which models can be used with this key'
                              )}
                            </FormDescription>
                            <FormMessage />
                          </FormItem>
                        )}
                      />

                      <FormField
                        control={form.control}
                        name='allow_ips'
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>
                              {t('IP Whitelist (supports CIDR)')}
                            </FormLabel>
                            <FormControl>
                              <Textarea
                                {...field}
                                className='min-h-20 resize-none'
                                placeholder={t(
                                  'One IP per line (empty for no restriction)'
                                )}
                                rows={3}
                              />
                            </FormControl>
                            <FormDescription>
                              {t(
                                'Do not over-trust this feature. IP may be spoofed. Please use with nginx, CDN and other gateways.'
                              )}
                            </FormDescription>
                            <FormMessage />
                          </FormItem>
                        )}
                      />
                    </div>
                  </CollapsibleContent>
                </SideDrawerSection>
              </Collapsible>
            </form>
          </Form>
        )}
        <div className='yucore-key-footer flex shrink-0 flex-wrap justify-end gap-2 border-t px-4 py-3 sm:px-6'>
          <DialogClose
            render={
              <Button
                type='button'
                variant='outline'
                className='min-h-10'
                disabled={isSubmitting}
              />
            }
          >
            {t('Cancel')}
          </DialogClose>
          <Button
            type='submit'
            form='api-key-form'
            disabled={!isFormReady || isSubmitting}
            className='yucore-paper-primary min-h-10'
          >
            {submitLabel}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
