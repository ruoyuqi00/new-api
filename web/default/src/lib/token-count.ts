function quoteBash(value: string): string {
  return `'${value.replaceAll("'", "'\\''")}'`
}

export function buildTokenCountExample(
  baseURL: string,
  model: string,
  path: string
): string {
  const text = 'Hello'
  let body: object
  const headers = [
    '  -H "Authorization: Bearer $YUCORE_API_KEY"',
    '  -H "Content-Type: application/json"',
  ]
  if (path === '/v1/messages/count_tokens') {
    body = { model, messages: [{ role: 'user', content: text }] }
    headers.push('  -H "anthropic-version: 2023-06-01"')
  } else if (path.endsWith(':countTokens')) {
    body = { contents: [{ role: 'user', parts: [{ text }] }] }
  } else {
    body = { model, input: text }
  }

  const origin = baseURL.replace(/\/+$/, '').replace(/\/v1$/, '')
  return [
    `curl ${quoteBash(origin + path)}`,
    ...headers,
    `  --data-raw ${quoteBash(JSON.stringify(body))}`,
  ].join(' \\\n')
}
