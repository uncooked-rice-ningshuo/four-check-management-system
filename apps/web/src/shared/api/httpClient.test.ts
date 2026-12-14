import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiDownload, apiRequest, setAccessToken } from './httpClient'

afterEach(() => { vi.unstubAllGlobals(); setAccessToken(null) })

describe('API error contract', () => {
  it.each(['current', 'legacy'])('preserves %s field validation errors', async version => {
    const details = [{ path: 'details.studentId', code: 'REQUIRED', message: '请选择学生' }]
    const error = { code: 'VALIDATION_FAILED', message: '请核对检查明细', details }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify(version === 'legacy' ? { error } : error), { status: 422 })))
    await expect(apiRequest('/inspections')).rejects.toMatchObject({ status: 422, code: 'VALIDATION_FAILED', message: '请核对检查明细', details })
  })

  it.each([null, [], { code: 123, message: { raw: 'internal' } }, { error: 'invalid' }])('handles malformed error bodies safely: %j', async body => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify(body), { status: 500 })))
    await expect(apiRequest('/inspections')).rejects.toMatchObject({ status: 500, code: 'REQUEST_FAILED', message: '请求失败' })
  })

  it('ignores malformed field issues without discarding the actionable error', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ code: 'VALIDATION_FAILED', message: '请核对输入', details: [null, { path: 3, code: 'INVALID' }] }), { status: 422 })))
    await expect(apiRequest('/inspections')).rejects.toMatchObject({ code: 'VALIDATION_FAILED', message: '请核对输入', details: [] })
  })
})


describe('session boundary during response body', () => {
  it.each(['json', 'blob', 'download'] as const)('rejects a late %s body after logout', async kind => {
    let release: (value: unknown) => void = () => {}
    const body = new Promise<unknown>(resolve => { release = resolve })
    const readBody = vi.fn(() => body)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, status: 200, headers: new Headers(), json: readBody, blob: readBody }))
    setAccessToken('token')
    const result = kind === 'download' ? apiDownload('/file') : apiRequest('/file', {}, kind)
    const rejection = expect(result).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
    await vi.waitFor(() => expect(readBody).toHaveBeenCalled())
    setAccessToken(null)
    release(kind === 'json' ? {} : new Blob(['test']))
    await rejection
  })
})

it('preserves abort reason while reading an error body', async () => {
  let rejectBody: (reason: unknown) => void = () => {}
  const body = new Promise<unknown>((_, reject) => { rejectBody = reject })
  const readBody = vi.fn(() => body)
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 500, json: readBody }))
  const controller = new AbortController()
  const reason = new Error('cancelled')
  const result = apiRequest('/error', { signal: controller.signal })
  const rejection = expect(result).rejects.toBe(reason)
  await vi.waitFor(() => expect(readBody).toHaveBeenCalled())
  controller.abort(reason)
  rejectBody(reason)
  await rejection
})
