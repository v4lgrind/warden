/** Error from the Warden API: a stable code (translated by the UI) and, for forms, the field. */
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    public field?: string,
  ) {
    super(code)
    this.name = 'ApiError'
  }
}

/** Emits "unauthenticated" whenever the API answers 401 (session expired or revoked). */
export const apiEvents = new EventTarget()

export async function api<T = unknown>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: { 'X-Warden': '1', 'Content-Type': 'application/json', Accept: 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'network')
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => undefined)
  if (!res.ok) {
    if (res.status === 401) apiEvents.dispatchEvent(new Event('unauthenticated'))
    const err = (data as { error?: { code?: string; field?: string } } | undefined)?.error
    throw new ApiError(res.status, err?.code ?? 'internal', err?.field)
  }
  return data as T
}
