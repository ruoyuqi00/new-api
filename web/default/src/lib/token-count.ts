function quoteBash(value: string): string {
  return `'${value.replaceAll("'", "'\\''")}'`
}

function buildExample(
  baseURL: string,
  path: string,
  body: object,
  additionalHeaders: string[] = []
): string {
  const origin = baseURL.replace(/\/+$/, '').replace(/\/v1$/, '')
  return [
    `curl ${quoteBash(origin + path)}`,
    '  -H "Authorization: Bearer $YUCORE_API_KEY"',
    '  -H "Content-Type: application/json"',
    ...additionalHeaders,
    `  --data-raw ${quoteBash(JSON.stringify(body))}`,
  ].join(' \\\n')
}

export function buildTokenCountExample(
  baseURL: string,
  model: string,
  path: string
): string {
  const text = 'Hello'
  let body: object
  const headers: string[] = []
  if (path === '/v1/messages/count_tokens') {
    body = { model, messages: [{ role: 'user', content: text }] }
    headers.push('  -H "anthropic-version: 2023-06-01"')
  } else if (path.endsWith(':countTokens')) {
    body = { contents: [{ role: 'user', parts: [{ text }] }] }
  } else {
    body = { model, input: text }
  }

  return buildExample(baseURL, path, body, headers)
}

export function buildResponsesToolExample(
  baseURL: string,
  model: string,
  tool: 'web_search' | 'web_search_preview' | 'file_search'
): string {
  if (tool === 'file_search') {
    return buildExample(baseURL, '/v1/responses', {
      model,
      input: 'Find the getting started guide',
      store: false,
      tools: [{ type: tool, vector_store_ids: ['vs_example'] }],
    })
  }
  return buildExample(baseURL, '/v1/responses', {
    model,
    input: 'Search for public information and cite your sources',
    tools: [{ type: tool }],
  })
}
