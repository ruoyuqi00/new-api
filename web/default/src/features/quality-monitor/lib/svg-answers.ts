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
// Extract complete outer SVGs from prose/code fences without parsing untrusted
// HTML in the main document. Nested SVG viewports remain part of their artwork.
export function extractSvgAnswers(
  answer: string
): { source: string; offset: number }[] {
  const fragments: { source: string; offset: number }[] = []
  const tags =
    /<!--[\s\S]*?-->|<!\[CDATA\[[\s\S]*?\]\]>|<(?:script|style)\b[^>]*>[\s\S]*?<\/(?:script|style)\s*>|<\/?svg\b(?:[^"'<>]|"[^"]*"|'[^']*')*>/gi
  let depth = 0
  let start = 0
  for (const match of answer.matchAll(tags)) {
    const tag = match[0]
    if (!/^<\/?svg\b/i.test(tag)) continue
    if (/^<\/svg/i.test(tag)) {
      if (depth === 0) continue
      depth--
    } else {
      if (depth === 0) start = match.index
      if (!/\/\s*>$/.test(tag)) depth++
    }
    if (depth === 0) {
      fragments.push({
        source: answer.slice(start, match.index + tag.length),
        offset: start,
      })
    }
  }
  return fragments
}
