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

import { extractSvgAnswers } from './svg-answers'

test('extracts complete SVGs from markdown while preserving nested viewports and later animation', () => {
  const first =
    '<svg viewBox="0 0 100 100"><svg><circle r="10"/></svg><rect><animate attributeName="x" values="0;1"/></rect></svg>'
  const second = '<svg data-label="a > b"/>'
  const answer = `Here is the animation:\n\`\`\`svg\n${first}\n\`\`\`\n${second}`
  assert.deepEqual(extractSvgAnswers(answer), [
    { source: first, offset: answer.indexOf(first) },
    { source: second, offset: answer.indexOf(second) },
  ])
})

test('ignores SVG-shaped strings inside comments, CDATA and CSS, and omits incomplete output', () => {
  const svg =
    '<svg><!-- <svg></svg> --><style>text:after{content:"<svg>"}</style><![CDATA[<svg>]]><circle/></svg>'
  assert.deepEqual(extractSvgAnswers(`${svg}\n<svg><circle/>`), [
    { source: svg, offset: 0 },
  ])
  assert.deepEqual(extractSvgAnswers('Plain answer without artwork'), [])
})
