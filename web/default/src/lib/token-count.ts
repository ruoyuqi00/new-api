function quoteBash(value: string): string {
  return `'${value.replaceAll("'", "'\\''")}'`
}

function buildExample(
  baseURL: string,
  path: string,
  body?: object,
  additionalHeaders: string[] = []
): string {
  const origin = baseURL.replace(/\/+$/, '').replace(/\/v1$/, '')
  const command = [
    `curl ${path.endsWith(':streamGenerateContent?alt=sse') ? '--no-buffer ' : ''}${quoteBash(origin + path)}`,
    '  -H "Authorization: Bearer $YUCORE_API_KEY"',
  ]
  if (body) {
    command.push(
      '  -H "Content-Type: application/json"',
      ...additionalHeaders,
      `  --data-raw ${quoteBash(JSON.stringify(body))}`
    )
  }
  return command.join(' \\\n')
}

export function buildProtocolExample(
  baseURL: string,
  model: string,
  path: string,
  method?: 'GET' | 'POST',
  transport?: 'websocket'
): string {
  const text = 'Hello'
  if (transport === 'websocket') {
    const origin = baseURL
      .replace(/\/+$/, '')
      .replace(/\/v1$/, '')
      .replace(/^http/, 'ws')
    return [
      `wscat --connect ${quoteBash(origin + path)}`,
      '  --header "Authorization: Bearer $YUCORE_API_KEY"',
      `  --execute ${quoteBash(JSON.stringify({ type: 'response.create', model, input: text }))}`,
      '  --wait -1',
    ].join(' \\\n')
  }
  if (method === 'GET') {
    return buildExample(baseURL, path)
  }
  switch (path) {
    case '/v1beta/interactions':
      return buildExample(baseURL, path, { model, input: text })
    case '/v1/files': {
      const origin = baseURL.replace(/\/+$/, '').replace(/\/v1$/, '')
      return [
        `curl ${quoteBash(origin + path)}`,
        '  -H "Authorization: Bearer $YUCORE_API_KEY"',
        '  -H "anthropic-version: 2023-06-01"',
        '  -F "file=@report.pdf"',
      ].join(' \\\n')
    }
    case '/v1/messages':
      return buildExample(
        baseURL,
        path,
        { model, max_tokens: 128, messages: [{ role: 'user', content: text }] },
        ['  -H "anthropic-version: 2023-06-01"']
      )
    case '/v1/chat/completions':
      return buildExample(baseURL, path, {
        model,
        messages: [{ role: 'user', content: text }],
      })
  }
  const content = { role: 'user', parts: [{ text }] }
  switch (path.split(':').at(-1)) {
    case 'generateContent':
      return buildExample(baseURL, path, { contents: [content] })
    case 'streamGenerateContent':
      return buildExample(baseURL, `${path}?alt=sse`, { contents: [content] })
    case 'embedContent':
      return buildExample(baseURL, path, { content: { parts: content.parts } })
    case 'batchEmbedContents':
      return buildExample(baseURL, path, {
        requests: [
          { model: `models/${model}`, content: { parts: content.parts } },
        ],
      })
    default:
      return buildTokenCountExample(baseURL, model, path)
  }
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
  tool: 'web_search' | 'web_search_preview' | 'file_search' | 'code_interpreter'
): string {
  if (tool === 'code_interpreter') {
    return buildExample(baseURL, '/v1/responses', {
      model,
      input: 'Use Python to calculate the median of 3, 7, 11, 15, and 24.',
      store: false,
      tools: [{ type: tool, container: { type: 'auto', memory_limit: '1g' } }],
    })
  }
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
