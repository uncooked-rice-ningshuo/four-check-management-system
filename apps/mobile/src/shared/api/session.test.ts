import { afterEach, expect, it, vi } from 'vitest'
const json = (body: object, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
function environment() {
  const values = new Map<string, string>()
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => values.get(k) ?? null,
    setItem: (k: string, v: string) => values.set(k, v),
    removeItem: (k: string) => values.delete(k),
  })
  vi.stubGlobal('BroadcastChannel', undefined)
  vi.stubGlobal('navigator', {
    locks: { request: async (_name: string, fn: () => Promise<unknown>) => fn() },
  })
  return values
}
afterEach(() => {
  vi.unstubAllGlobals()
  vi.resetModules()
})
it('reads the authenticated identity and signs out safely if logout outcome is unknown', async () => {
  const values = environment()
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(json({ accessToken: 'test' }))
    .mockResolvedValueOnce(json({ id: 'one', name: '测试', mustChangePassword: true, sessionTag: 'tag-one' }))
    .mockRejectedValueOnce(new Error('offline'))
  vi.stubGlobal('fetch', fetch)
  const session = await import('./session')
  await session.login('account', 'password')
  expect(session.currentIdentity()).toEqual({ id: 'one', name: '测试', mustChangePassword: true })
  await expect(session.logout()).rejects.toThrow('offline')
  expect(session.currentIdentity()).toBeNull()
  expect(JSON.parse(values.get('four-check-mobile-session-marker') ?? '{}').state).toBe('signed-out')
})
it('rejects incomplete identity responses without establishing a session', async () => {
  environment()
  vi.stubGlobal(
    'fetch',
    vi
      .fn()
      .mockResolvedValueOnce(json({ accessToken: 'test' }))
      .mockResolvedValueOnce(json({ id: 'one' })),
  )
  const session = await import('./session')
  await expect(session.login('account', 'password')).rejects.toMatchObject({ code: 'INVALID_AUTH_RESPONSE' })
  expect(session.currentIdentity()).toBeNull()
})
it('rejects a late login response after another tab changes the marker', async () => {
  const values = environment()
  vi.stubGlobal(
    'fetch',
    vi.fn().mockImplementationOnce(async () => {
      values.set(
        'four-check-mobile-session-marker',
        JSON.stringify({ state: 'ready', epoch: 'other', tag: 'other-tag' }),
      )
      return json({ accessToken: 'old' })
    }),
  )
  const session = await import('./session')
  await expect(session.login('old', 'password')).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
  expect(session.currentIdentity()).toBeNull()
  expect(JSON.parse(values.get('four-check-mobile-session-marker') ?? '{}').tag).toBe('other-tag')
})
it('does not refresh when the marker is signed out', async () => {
  const values = environment()
  values.set('four-check-mobile-session-marker', JSON.stringify({ state: 'signed-out', epoch: 'x', tag: '' }))
  const fetch = vi.fn()
  vi.stubGlobal('fetch', fetch)
  const session = await import('./session')
  await expect(session.refresh()).rejects.toMatchObject({ status: 401 })
  expect(fetch).not.toHaveBeenCalled()
})
