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

import {
  extractArtworkAnswers,
  getArtworkPresentation,
} from './artwork-answers'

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

test('presents only the final complete HTML and excludes explanation and draft artwork', () => {
  const draft = '<html><body>draft</body></html>'
  const final = '<html><body>final animation</body></html>'
  const answer = `Explanation\n${draft}\nFinal version:\n${final}\n<svg><circle/></svg>\nDone`
  assert.deepEqual(
    getArtworkPresentation('Generate an HTML animation', answer),
    {
      isArtwork: true,
      artworks: [
        { kind: 'html', source: final, offset: answer.indexOf(final) },
      ],
    }
  )
  const svg = '<svg><rect/></svg>'
  assert.deepEqual(
    getArtworkPresentation('Draw an SVG', `<svg><circle/></svg>${svg}`),
    {
      isArtwork: true,
      artworks: [{ kind: 'svg', source: svg, offset: 20 }],
    }
  )
})

test('does not treat prose or external artifact links as an animation result', () => {
  for (const prompt of [
    '帮我用代码生成一个鹈鹕骑车的循环动画',
    '请画一个 SVG 动画',
    'Create a self-contained HTML page',
    'Generate a looping animation of a cycling pelican',
    '生成 HTML 动画，不要解释',
    'Create an HTML animation, do not explain',
  ]) {
    assert.deepEqual(
      getArtworkPresentation(
        prompt,
        'I made it: https://claude.ai/artifact/example'
      ),
      { isArtwork: true, artworks: [] },
      prompt
    )
  }
  for (const prompt of [
    'What is 6 times 7?',
    'Explain the difference between HTML and SVG',
    '解释如何生成 HTML 的原理',
    '一个动画每秒24帧，5秒共有多少帧？',
  ]) {
    assert.deepEqual(
      getArtworkPresentation(prompt, 'Plain answer'),
      {
        isArtwork: false,
        artworks: [],
      },
      prompt
    )
  }
})

test('does not merge an unfinished HTML draft into the final complete document', () => {
  for (const final of [
    '<html><body>final work</body></html>',
    '<!DOCTYPE html><html><body>final work</body></html>',
  ]) {
    const answer = `\`\`\`html\n<html><body>unfinished draft\n\`\`\`\nFinal:\n\`\`\`html\n${final}\n\`\`\``
    assert.deepEqual(getArtworkPresentation('Generate HTML', answer).artworks, [
      { kind: 'html', source: final, offset: answer.indexOf(final) },
    ])
  }
})
