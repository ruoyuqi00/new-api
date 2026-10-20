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
import assert from 'node:assert/strict'
import { test } from 'node:test'

import { extractArtworkAnswers } from './artwork-answers'

test('previews the whole HTML animation once rather than its nested SVGs', () => {
  const html =
    '<!DOCTYPE html><html><head><style>svg{width:100%}</style></head><body><svg><circle/></svg><script>const text="</html>"</script></body></html>'
  const answer = `Animation:\n\`\`\`html\n${html}\n\`\`\`\nDone.`
  assert.deepEqual(extractArtworkAnswers(answer), [
    { kind: 'html', source: html, offset: answer.indexOf(html) },
  ])
})

test('accepts complete HTML documents without fences and fenced canvas fragments', () => {
  const html = '<html lang="zh-CN"><body><h1>Animation</h1></body></html>'
  const fragment =
    '<canvas id="art"></canvas><script>document.getElementById("art").getContext("2d")</script>'
  const answer = `${html}\n\`\`\`html\n${fragment}\n\`\`\``
  assert.deepEqual(extractArtworkAnswers(answer), [
    { kind: 'html', source: html, offset: 0 },
    { kind: 'html', source: fragment, offset: answer.indexOf(fragment) },
  ])
})

test('keeps independent SVG animation and omits incomplete HTML and script-only answers', () => {
  const svg =
    '<svg><rect><animate attributeName="x" values="0;10"/></rect></svg>'
  assert.deepEqual(extractArtworkAnswers(`Here: ${svg}`), [
    { kind: 'svg', source: svg, offset: 6 },
  ])
  assert.deepEqual(extractArtworkAnswers('<html><body>truncated'), [])
  assert.deepEqual(
    extractArtworkAnswers('```html\n<script>alert(1)</script>\n```'),
    []
  )
  assert.deepEqual(extractArtworkAnswers('Plain answer: 42'), [])
})
