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
import type { SystemTask } from '@/features/system-settings/types'

import type { QualityMonitorPlanInput } from './lib/plan-schema'

export type QualityMonitorTask = SystemTask<
  { plan?: QualityMonitorPlan },
  { plan_id?: number; group?: string; model?: string; completed?: boolean }
>

export type QualityMonitorQuestion =
  QualityMonitorPlanInput['questions'][number]

export type QualityMonitorPlan = QualityMonitorPlanInput & {
  id: number
  last_run_at: number
  next_run_at: number
  created_at: number
  updated_at: number
}

export type QualityMonitorOptions = {
  models: string[]
  groups: { name: string; models: string[] }[]
  result_scopes?: { plan_id: number; group: string; model: string }[]
}

export type QualityMonitorResult = {
  id: number
  plan_id: number
  plan_name: string
  group: string
  model: string
  question_id: string
  prompt: string
  expected_answer: string
  answer: string
  status: 'passed' | 'failed' | 'ungraded' | 'error' | 'skipped'
  review_status?: '' | 'passed' | 'failed'
  review_note?: string
  reviewed_by?: number
  reviewed_at?: number
  duration_ms: number
  created_at: number
  answer_truncated: boolean
  reasoning_effort: string
  channel_id?: number
  error?: string
  actual_response_model?: string
  estimated_quota?: number
  input_tokens?: number | null
  output_tokens?: number | null
  total_tokens?: number | null
  reasoning_tokens?: number | null
  cached_tokens?: number | null
  usage_source?: string
  prompt_routing_matched?: boolean
  prompt_routing_applied?: boolean
  prompt_routing_reason?: string
  prompt_routing_rule_id?: string
  prompt_routing_rule_name?: string
  prompt_routing_target_channel_id?: number
  prompt_routing_rule_pattern?: string
  prompt_routing_rule_match_type?: string
  prompt_routing_limit_bypassed?: boolean
}

export type QualityMonitorResults = {
  items: QualityMonitorResult[]
  total: number
}

export type QualityMonitorFilters = {
  group: string
  model: string
  plan_id?: number
  page: number
  page_size: number
}
