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
import type { PromptRoutingRule } from './schema'

export type PromptRoutingDraftState = {
  rules: PromptRoutingRule[]
  baseline: string
  conflict: boolean
}

export function refreshPromptRoutingDraft(
  state: PromptRoutingDraftState,
  savedRules: PromptRoutingRule[] | null,
  editorOpen: boolean
): PromptRoutingDraftState {
  const serializedSaved = savedRules ? JSON.stringify(savedRules) : ''
  const serializedDraft = JSON.stringify(state.rules)
  const dirty = state.baseline !== serializedDraft
  if (state.conflict || (editorOpen && serializedSaved !== state.baseline)) {
    return { ...state, conflict: true }
  }
  if (!dirty || serializedDraft === serializedSaved) {
    return {
      rules: savedRules ?? [],
      baseline: serializedSaved,
      conflict: false,
    }
  }
  return { ...state, conflict: true }
}
