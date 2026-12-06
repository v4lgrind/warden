import { vi } from 'vitest'

export type Handler = (body: unknown) => [number, unknown?]

/** Stubs fetch: routes are "METHOD /path" → handler. Unknown routes answer 404. */
export function mockApi(routes: Record<string, Handler>) {
  const calls: { method: string; path: string; body: unknown; headers: Record<string, string> }[] = []
  const fetchMock = vi.fn<(input: string, init?: RequestInit) => Promise<Response>>(async (input, init = {}) => {
    const method = (init.method ?? 'GET').toUpperCase()
    const path = input
    const headers = (init.headers ?? {}) as Record<string, string>
    const isText = headers['Content-Type']?.startsWith('text/plain')
    const body = init.body instanceof FormData ? init.body : init.body ? (isText ? String(init.body) : JSON.parse(String(init.body))) : undefined
    calls.push({ method, path, body, headers })
    const handler = routes[`${method} ${path}`] ?? routes[`${method} ${path.split('?')[0]}`]
    const [status, json] = handler ? handler(body) : [404, { error: { code: 'not_found' } }]
    if (typeof json === 'string') {
      return new Response(json, { status, headers: { 'Content-Type': 'text/plain' } })
    }
    return new Response(json === undefined ? null : JSON.stringify(json), {
      status,
      headers: { 'Content-Type': 'application/json' },
    })
  })
  vi.stubGlobal('fetch', fetchMock)
  return { calls, fetchMock }
}
