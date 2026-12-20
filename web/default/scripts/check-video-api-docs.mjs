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
import { readFileSync } from 'node:fs'
import fs from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const tariffs = JSON.parse(
  readFileSync(
    new URL('../../../pkg/cangyuanvideo/cangyuan_prices.json', import.meta.url),
    'utf8'
  )
)
const apiCatalog = JSON.parse(
  readFileSync(
    new URL('../src/features/pricing/catalog/video-api.json', import.meta.url),
    'utf8'
  )
)
const activeModels = Object.entries(tariffs)
  .filter(([, tariff]) => !tariff.out_of_stock)
  .map(([model]) => (model === 'wan3.0-video' ? 'wan3.0-video-dynamic' : model))
  .sort()

const DOC_PATHS = [
  'public/developer-docs/yucore-api.md',
  'public/developer-docs/yucore-api.zh-TW.md',
  'public/developer-docs/yucore-api.en.md',
]

const REQUIRED_PATHS = [
  '/v1/models',
  '/v1/videos',
  '/v1/videos/{task_id}',
  '/v1/videos/{task_id}/content',
  '/v1/images/generations',
  '/v1/images/edits',
]

const REQUIRED_STATUSES = [
  'queued',
  'processing',
  'completed',
  'succeeded',
  'success',
  'failed',
  'canceled',
  'cancelled',
]

const CATALOG_START = '<!-- video-model-catalog:start -->'
const CATALOG_END = '<!-- video-model-catalog:end -->'

const GENERIC_PRIVATE_PATTERNS = [
  /上游/iu,
  /供(?:应|應)源/iu,
  /基(?:础|礎)成本/iu,
  /加(?:价|價)/iu,
  /利(?:润|潤)/iu,
  /渠道\s*ID/iu,
  /adapter/iu,
  /provider account/iu,
  /source cost/iu,
  /markup/iu,
  /capacity observation/iu,
  /internal routing/iu,
  /\bsk-[A-Za-z0-9_-]{12,}\b/u,
  /\b[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}\b/iu,
  /\b(?:\d{1,3}\.){3}\d{1,3}\b/u,
]

function fail(code, fileName, detail) {
  throw new Error(`${code}: ${fileName}${detail ? ` (${detail})` : ''}`)
}

function parseActiveCatalog(fileName, content) {
  const start = content.indexOf(CATALOG_START)
  const end = content.indexOf(CATALOG_END)
  if (
    start < 0 ||
    end <= start ||
    content.includes(CATALOG_START, start + CATALOG_START.length) ||
    content.includes(CATALOG_END, end + CATALOG_END.length)
  ) {
    fail('MODEL_SET_MISMATCH', fileName, 'catalog markers')
  }

  const section = content.slice(start + CATALOG_START.length, end)
  const rows = section.matchAll(
    /^\| \[`([^`]+)`\]\(https:\/\/yuaiapi\.com\/pricing\/([^)]*)\) \|/gm
  )
  const models = [...rows]
    .map(([, model, target]) => {
      if (model !== decodeURIComponent(target)) {
        fail('PRICING_LINK_MISMATCH', fileName, model)
      }
      return model
    })
    .sort()
  if (JSON.stringify(models) !== JSON.stringify(activeModels)) {
    fail('MODEL_SET_MISMATCH', fileName)
  }

  const detailSection = content.slice(end).split(/\n## /, 1)[0]
  const details = new Map()
  for (const [, model, block] of detailSection.matchAll(
    /<summary>([^<]+)<\/summary>([\s\S]*?)<\/details>/g
  )) {
    if (details.has(model) || !apiCatalog[model]) {
      fail('VIDEO_CAPABILITY_MISMATCH', fileName, model)
    }
    details.set(model, block)
  }
  if (JSON.stringify([...details.keys()].sort()) !== JSON.stringify(models)) {
    fail('VIDEO_CAPABILITY_MISMATCH', fileName, 'model details')
  }

  for (const model of models) {
    const parameters = apiCatalog[model].parameters
    const block = details.get(model)
    const seen = new Set()
    for (const [, field, type, required] of block.matchAll(
      /^\| `([^`]+)` \| `([^`]+)` \| ([^|]+) \|/gm
    )) {
      const parameter = parameters[field]
      if (
        !parameter ||
        seen.has(field) ||
        parameter.type !== type ||
        Boolean(parameter.required) !==
          ['Yes', '必填'].includes(required.trim())
      ) {
        fail('VIDEO_CAPABILITY_MISMATCH', fileName, `${model}.${field}`)
      }
      seen.add(field)
    }
    if (seen.size !== Object.keys(parameters).length) {
      fail('VIDEO_CAPABILITY_MISMATCH', fileName, model)
    }
    const example = block.match(/```json\s*([\s\S]*?)```/)
    if (!example) fail('INVALID_JSON', fileName, model)
    const request = JSON.parse(example[1])
    if (
      request?.model !== model ||
      Object.keys(request).some((field) => !parameters[field]) ||
      Object.entries(parameters).some(
        ([field, parameter]) =>
          parameter.required && !Object.hasOwn(request, field)
      )
    ) {
      fail('VIDEO_CAPABILITY_MISMATCH', fileName, `${model} example`)
    }
  }
  return models
}

function checkJsonExamples(fileName, content) {
  const fencePattern = /```json\s*([\s\S]*?)```/g
  let count = 0
  for (const match of content.matchAll(fencePattern)) {
    count++
    try {
      JSON.parse(match[1])
    } catch {
      fail('INVALID_JSON', fileName, `block ${count}`)
    }
  }
  if (count === 0) fail('INVALID_JSON', fileName, 'no JSON examples')
}

function checkGrokImagineContract(fileName, content) {
  const requiredModels = [
    'grok-imagine-image',
    'grok-imagine-image-quality',
    'grok-imagine-video',
    'grok-imagine-video-1.5',
  ]
  for (const model of requiredModels) {
    if (!content.includes(`\`${model}\``)) {
      fail('GROK_IMAGINE_CONTRACT_MISMATCH', fileName, model)
    }
  }
  if (content.includes('grok-imagine-edit')) {
    fail('GROK_IMAGINE_CONTRACT_MISMATCH', fileName, 'unsupported edit model')
  }
}

function checkPrivateContent(fileName, content, privatePatterns) {
  const patterns = [...GENERIC_PRIVATE_PATTERNS, ...privatePatterns]
  for (const [index, pattern] of patterns.entries()) {
    pattern.lastIndex = 0
    if (pattern.test(content)) {
      fail('PRIVATE_CONTENT', fileName, `rule ${index + 1}`)
    }
  }
}

export function checkDocument(fileName, content, privatePatterns = []) {
  checkPrivateContent(fileName, content, privatePatterns)
  checkJsonExamples(fileName, content)
  const videoCapabilities = parseActiveCatalog(fileName, content)
  checkGrokImagineContract(fileName, content)

  if (!content.includes('](/pricing)')) {
    fail('PRICING_LINK_MISMATCH', fileName)
  }

  const paths = REQUIRED_PATHS.filter((requiredPath) =>
    content.includes(requiredPath)
  )
  if (paths.length !== REQUIRED_PATHS.length) {
    fail('PATH_MISMATCH', fileName)
  }

  const statuses = REQUIRED_STATUSES.filter((status) =>
    content.includes(status)
  )
  if (statuses.length !== REQUIRED_STATUSES.length) {
    fail('STATUS_MISMATCH', fileName)
  }

  return { videoCapabilities, paths, statuses }
}

export function checkParity(contracts) {
  if (contracts.length !== DOC_PATHS.length) {
    throw new Error('DOCUMENT_PARITY_MISMATCH: expected three documents')
  }
  const expected = JSON.stringify(contracts[0])
  if (contracts.some((contract) => JSON.stringify(contract) !== expected)) {
    throw new Error('DOCUMENT_PARITY_MISMATCH')
  }
}

async function readPrivatePatterns() {
  const patternFile = process.env.YUAPI_PRIVATE_PATTERN_FILE
  if (!patternFile) return []

  const lines = (await fs.readFile(patternFile, 'utf8')).split(/\r?\n/)
  const patterns = []
  for (const [index, line] of lines.entries()) {
    const value = line.trim()
    if (!value || value.startsWith('#')) continue
    try {
      patterns.push(new RegExp(value, 'iu'))
    } catch {
      throw new Error(`PRIVATE_PATTERN_INVALID: rule ${index + 1}`)
    }
  }
  return patterns
}

export async function main() {
  const privatePatterns = await readPrivatePatterns()
  const contracts = []
  for (const fileName of DOC_PATHS) {
    const content = await fs.readFile(fileName, 'utf8')
    contracts.push(checkDocument(fileName, content, privatePatterns))
    console.log(`DOCS_OK ${path.basename(fileName)}`)
  }
  checkParity(contracts)
  console.log('DOCUMENT_PARITY_OK')
}

if (path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch((error) => {
    console.error(error instanceof Error ? error.message : 'DOCS_CHECK_FAILED')
    process.exitCode = 1
  })
}
