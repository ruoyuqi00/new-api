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
import type { QualityMonitorOptions } from '../types'

export function getGalleryGroups(
  scopes: QualityMonitorOptions['result_scopes'],
  planID?: number
) {
  const groups = new Map<string, Set<string>>()
  for (const scope of scopes ?? []) {
    if (planID && scope.plan_id !== planID) continue
    let models = groups.get(scope.group)
    if (!models) {
      models = new Set<string>()
      groups.set(scope.group, models)
    }
    models.add(scope.model)
  }
  return Array.from(groups, ([name, models]) => ({
    name,
    models: [...models].sort(),
  })).sort((a, b) => a.name.localeCompare(b.name))
}
