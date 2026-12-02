import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, apiEvents } from './client'
import { mockApi } from '@/test/mockApi'

describe('client API', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('ajoute X-Warden et le type JSON, et renvoie le corps', async () => {
    const { calls } = mockApi({ 'POST /api/x': () => [200, { ok: true }] })
    await expect(api('POST', '/api/x', { a: 1 })).resolves.toEqual({ ok: true })
    expect(calls[0]!.headers['X-Warden']).toBe('1')
    expect(calls[0]!.headers['Content-Type']).toBe('application/json')
    expect(calls[0]!.body).toEqual({ a: 1 })
  })

  it('lève ApiError avec code et champ', async () => {
    mockApi({ 'POST /api/servers': () => [422, { error: { code: 'port_taken', field: 'port' } }] })
    const err = await api('POST', '/api/servers', {}).catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 422, code: 'port_taken', field: 'port' })
  })

  it('un 204 renvoie undefined', async () => {
    mockApi({ 'DELETE /api/x': () => [204] })
    await expect(api('DELETE', '/api/x', {})).resolves.toBeUndefined()
  })

  it('un 401 émet unauthenticated', async () => {
    mockApi({ 'GET /api/servers': () => [401, { error: { code: 'unauthenticated' } }] })
    const seen = vi.fn<() => void>()
    apiEvents.addEventListener('unauthenticated', seen)
    await api('GET', '/api/servers').catch(() => {})
    apiEvents.removeEventListener('unauthenticated', seen)
    expect(seen).toHaveBeenCalledOnce()
  })

  it('une panne réseau devient ApiError network', async () => {
    vi.stubGlobal('fetch', vi.fn<() => Promise<Response>>(async () => Promise.reject(new TypeError('Failed to fetch'))))
    await expect(api('GET', '/api/x')).rejects.toMatchObject({ code: 'network', status: 0 })
  })
})
