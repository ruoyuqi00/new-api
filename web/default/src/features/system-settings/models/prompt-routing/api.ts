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

export type PromptRoutingChannel = {
  id: number
  name: string
  models: string
  groups: string
  status: number
}

type RoutingResponse<T> = {
  success: boolean
  message?: string
  data: T
}

export type PromptRoutingTestResult = {
  matched: boolean
  rule_name?: string
  channel_ids?: number[]
}

export async function getPromptRoutingOptions(): Promise<
  PromptRoutingChannel[]
> {
  const response = await api.get<
    RoutingResponse<{ channels: PromptRoutingChannel[] | null }>
  >('/api/option/prompt_routing/options')
  if (!response.data.success) throw new Error(response.data.message)
  return response.data.data.channels ?? []
}

export async function testPromptRouting(request: {
  rules: string
  text: string
  group: string
  model: string
}): Promise<PromptRoutingTestResult> {
  const response = await api.post<RoutingResponse<PromptRoutingTestResult>>(
    '/api/option/prompt_routing/test',
    request
  )
  if (!response.data.success) throw new Error(response.data.message)
  return response.data.data
}
