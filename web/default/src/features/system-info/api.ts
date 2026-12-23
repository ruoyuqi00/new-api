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
  HostAuditHistory,
  HostAuditSnapshot,
  SystemInstanceListResponse,
} from './types'

export async function listSystemInstances() {
  const res = await api.get<SystemInstanceListResponse>(
    '/api/system-info/instances'
  )
  return res.data
}

export async function getHostAuditSnapshot() {
  const res = await api.get<{ success: true; data: HostAuditSnapshot }>(
    '/api/system-info/host-audit',
    {
      skipBusinessError: true,
      validateStatus: (status) => status === 200 || status === 404,
    }
  )
  if (res.status === 404) return null
  if (!res.data.success) throw new Error('Host audit snapshot request failed')
  return res.data.data
}

export async function getHostAuditHistory(params: {
  day: string
  kind: string
  ip: string
  page: number
}) {
  const res = await api.get<{ success: boolean; data: HostAuditHistory }>(
    '/api/system-info/host-audit/logins',
    {
      params,
      skipBusinessError: true,
      validateStatus: (status) => [200, 400, 404].includes(status),
    }
  )
  if (res.status === 404) return null
  if (!res.data.success) throw new Error('Host audit history request failed')
  return res.data.data
}

export async function cleanupHostAuditHistory(before: string) {
  const res = await api.post<{ success: boolean }>(
    '/api/system-info/host-audit/logins/cleanup',
    { before },
    { skipBusinessError: true }
  )
  if (!res.data.success) throw new Error('Host audit cleanup failed')
}
