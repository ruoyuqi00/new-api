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
import type { Option } from '@/components/multi-select'

import type { PromptRoutingChannel } from '../api'
import type { PromptRoutingRule } from './schema'

export function getPromptRoutingScopeOptions(
  channels: PromptRoutingChannel[],
  rules: PromptRoutingRule[]
): { groups: Option[]; models: Option[] } {
  const groups = new Set<string>()
  const models = new Set<string>()
  for (const channel of channels) {
    for (const group of channel.groups
      .split(',')
      .map((value) => value.trim())
      .filter(Boolean)) {
      groups.add(group)
    }
    for (const model of channel.models
      .split(',')
      .map((value) => value.trim())
      .filter(Boolean)) {
      models.add(model)
    }
  }
  for (const rule of rules) {
    for (const group of rule.groups) groups.add(group)
    for (const model of rule.models) models.add(model)
  }
  return {
    groups: [...groups].sort().map((value) => ({ value, label: value })),
    models: [...models].sort().map((value) => ({ value, label: value })),
  }
}
