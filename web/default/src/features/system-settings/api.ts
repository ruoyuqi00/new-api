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
import { api } from '@/lib/api'

import type {
  ConfirmPaymentComplianceResponse,
  FetchUpstreamRatiosRequest,
  GroupCatalogResponse,
  LogCleanupTask,
  SensitiveInputCleanupTask,
  SHKeeperConnectionTestResponse,
  SHKeeperSettingsRequest,
  SHKeeperSettingsResponse,
  TokenPaySettingsRequest,
  TokenPaySettingsResponse,
  TokenPayRecoveryClaimsResponse,
  SystemOptionsResponse,
  ToolPriceConfigurationResponse,
  SystemTaskListResponse,
  SystemTaskResponse,
  UpdateOptionRequest,
  UpdateOptionResponse,
  UpdateAffiliateRebateOptionsRequest,
  UpstreamChannelsResponse,
  UpstreamRatiosResponse,
} from './types'

export async function getSHKeeperSettings(signal?: AbortSignal) {
  const res = await api.get<SHKeeperSettingsResponse>(
    '/api/option/shkeeper/status',
    // Query cancellation must not leave retries sharing the aborted request.
    { signal, disableDuplicate: true }
  )
  return res.data
}

export async function getTokenPaySettings(signal?: AbortSignal) {
  const res = await api.get<TokenPaySettingsResponse>(
    '/api/option/tokenpay/status',
    { signal, disableDuplicate: true }
  )
  return res.data
}

export async function saveTokenPaySettings(request: TokenPaySettingsRequest) {
  const res = await api.post<TokenPaySettingsResponse>(
    '/api/option/tokenpay/save',
    request
  )
  return res.data
}

export async function getTokenPayRecoveryClaims(
  beforeID = 0,
  signal?: AbortSignal
) {
  const res = await api.get<TokenPayRecoveryClaimsResponse>(
    '/api/option/tokenpay/claims',
    {
      signal,
      disableDuplicate: true,
      params: beforeID > 0 ? { before: beforeID } : undefined,
    }
  )
  return res.data
}

export async function saveSHKeeperSettings(request: SHKeeperSettingsRequest) {
  const res = await api.post<SHKeeperSettingsResponse>(
    '/api/option/shkeeper/save',
    request
  )
  return res.data
}

export async function testSHKeeperConnection(request: SHKeeperSettingsRequest) {
  const res = await api.post<SHKeeperConnectionTestResponse>(
    '/api/option/shkeeper/test',
    request
  )
  return res.data
}

export async function getGroupCatalog() {
  const res = await api.get<GroupCatalogResponse>('/api/group/catalog')
  return res.data
}

export async function getSystemOptions() {
  const res = await api.get<SystemOptionsResponse>('/api/option/')
  return res.data
}

export async function getToolPriceConfiguration(signal?: AbortSignal) {
  const res = await api.get<ToolPriceConfigurationResponse>(
    '/api/option/tool-prices',
    // The settings panel owns loading, errors and retries; cancelled queries
    // must not produce a global failure toast after a successful save.
    { signal, disableDuplicate: true, skipErrorHandler: true }
  )
  return res.data
}

export async function updateSystemOption(request: UpdateOptionRequest) {
  const res = await api.put<UpdateOptionResponse>('/api/option/', request)
  return res.data
}

export async function updateAffiliateRebateOptions(
  request: UpdateAffiliateRebateOptionsRequest
) {
  const res = await api.put<UpdateOptionResponse>(
    '/api/option/affiliate_rebate',
    request
  )
  return res.data
}

export async function confirmPaymentCompliance() {
  const res = await api.post<ConfirmPaymentComplianceResponse>(
    '/api/option/payment_compliance',
    { confirmed: true }
  )
  return res.data
}

export async function startLogCleanupTask(targetTimestamp: number) {
  const res = await api.post<SystemTaskResponse<LogCleanupTask>>(
    '/api/system-task/log-cleanup',
    null,
    {
      params: { target_timestamp: targetTimestamp },
    }
  )
  return res.data
}

export async function getCurrentLogCleanupTask() {
  const res = await api.get<SystemTaskResponse<LogCleanupTask | null>>(
    '/api/system-task/current',
    {
      params: { type: 'log_cleanup' },
    }
  )
  return res.data
}

export async function getLatestLogCleanupTask() {
  const res = await api.get<SystemTaskResponse<LogCleanupTask | null>>(
    '/api/system-task/latest',
    {
      params: { type: 'log_cleanup' },
    }
  )
  return res.data
}

export async function resumeLogCleanupTask() {
  const res = await api.post<SystemTaskResponse<LogCleanupTask>>(
    '/api/system-task/log-cleanup/resume'
  )
  return res.data
}

export async function startSensitiveInputCleanupTask() {
  const res = await api.post<SystemTaskResponse<SensitiveInputCleanupTask>>(
    '/api/system-task/sensitive-input-cleanup'
  )
  return res.data
}

export async function getSystemTask(taskId: string) {
  const res = await api.get<SystemTaskResponse<LogCleanupTask>>(
    `/api/system-task/${taskId}`
  )
  return res.data
}

export async function listSystemTasks(limit = 20) {
  const res = await api.get<SystemTaskListResponse>('/api/system-task/list', {
    params: { limit },
  })
  return res.data
}

export async function resetModelRatios() {
  const res = await api.post<UpdateOptionResponse>(
    '/api/option/rest_model_ratio'
  )
  return res.data
}

export async function getUpstreamChannels() {
  const res = await api.get<UpstreamChannelsResponse>(
    '/api/ratio_sync/channels'
  )
  return res.data
}

export async function fetchUpstreamRatios(request: FetchUpstreamRatiosRequest) {
  const res = await api.post<UpstreamRatiosResponse>(
    '/api/ratio_sync/fetch',
    request
  )
  return res.data
}
