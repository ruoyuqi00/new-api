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
import { extractSvgAnswers } from './svg-answers'

export type ArtworkAnswer = {
  kind: 'html' | 'svg'
  source: string
  offset: number
}

export function hasArtworkMarkup(answer: string): boolean {
  return /(?:```(?:html|svg)\b|<!doctype\s+html\b|<(?:html|svg|canvas)\b)/i.test(
    answer
  )
}

// Keep this intent check aligned with qualityMonitorArtworkInstructions in the
// probe controller, including historical results that returned only a link.
export function getArtworkPresentation(
  prompt: string,
  answer: string
): {
  isArtwork: boolean
  artworks: ArtworkAnswer[]
} {
  const artifacts = extractArtworkAnswers(answer)
  let final = artifacts.at(-1)
  for (let i = artifacts.length - 1; i >= 0; i--) {
    if (artifacts[i].kind === 'html') {
      final = artifacts[i]
      break
    }
  }
  const intent = prompt.replaceAll(
    /(?:不要|无需|不用|不需要|别)(?:任何)?(?:解释|讲解)|\b(?:do not|don't)\s+explain\b|\b(?:no|without)\s+explanations?\b/gi,
    ''
  )
  const requested =
    !/(?:解释|区别|原理|讲解|\b(?:explain|difference)\b|what is|how does)/i.test(
      intent
    ) &&
    /(?:生成|制作|创建|绘制|画|写|实现|输出|返回|给我|\b(?:create|generate|draw|build|render|make|write|implement|provide|return|output)\b)/i.test(
      intent.replaceAll('动画', '')
    ) &&
    /(?:\b(?:html|svg|canvas|animation|animated)\b|动画)/i.test(prompt)
  return {
    isArtwork: Boolean(final) || hasArtworkMarkup(answer) || requested,
    artworks: final ? [final] : [],
  }
}

// Only complete HTML documents or explicitly labelled HTML fences are treated
// as pages. This never parses model output into the application's document.
export function extractArtworkAnswers(answer: string): ArtworkAnswer[] {
  const html: ArtworkAnswer[] = []
  const tags =
    /<!--[\s\S]*?-->|<(?:script|style)\b[^>]*>[\s\S]*?<\/(?:script|style)\s*>|<!doctype\s+html\b[^>]*>|<\/?html\b(?:[^"'<>]|"[^"]*"|'[^']*')*>/gi
  let start = -1
  let documentStarted = false
  for (const match of answer.matchAll(tags)) {
    if (/^<!doctype\s+html\b/i.test(match[0])) {
      start = match.index
      documentStarted = false
    } else if (/^<html\b/i.test(match[0])) {
      if (start === -1 || documentStarted) start = match.index
      documentStarted = true
    } else if (/^<\/html\b/i.test(match[0]) && start !== -1) {
      html.push({
        kind: 'html',
        source: answer.slice(start, match.index + match[0].length),
        offset: start,
      })
      start = -1
      documentStarted = false
    }
  }
  const fences =
    /^ {0,3}(`{3,}|~{3,})html[^\S\r\n]*\r?\n([\s\S]*?)^ {0,3}\1[^\S\r\n]*(?:\r?\n|$)/gim
  for (const match of answer.matchAll(fences)) {
    const source = match[2].trim()
    const offset = match.index + match[0].indexOf(source)
    if (
      html.some(
        (page) => offset <= page.offset && page.offset < offset + source.length
      )
    ) {
      continue
    }
    if (/<\/?html\b|<!doctype/i.test(source)) continue // Truncated documents are not previews.
    if (!/<(?:div|main|section|article|canvas|svg|body)\b/i.test(source)) {
      continue
    }
    html.push({ kind: 'html', source, offset })
  }
  const svg = extractSvgAnswers(answer)
    .filter(
      (fragment) =>
        !html.some(
          (page) =>
            fragment.offset >= page.offset &&
            fragment.offset < page.offset + page.source.length
        )
    )
    .map((fragment) => ({ ...fragment, kind: 'svg' as const }))
  return [...html, ...svg].sort((a, b) => a.offset - b.offset)
}
