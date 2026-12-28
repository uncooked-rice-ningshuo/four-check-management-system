import { afterEach, describe, expect, it, vi } from 'vitest'

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.resetModules() })

describe('RUM privacy and behavior events', () => {
  it('sends bounded categories and explicit successful actions without URL or credentials', async () => {
    const fetchSpy = vi.fn().mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetchSpy)
    const { initializeRum, recordRoute, recordRequest } = await import('./rum')
    initializeRum('student', true, 1)
    recordRoute('/reports/private-student?name=secret')
    recordRequest('/api/v1/student/removal-applications?name=secret', 'POST', 200, 20, '12345678-1234-4123-8123-123456789abc')
    const events = fetchSpy.mock.calls.map(call => JSON.parse(String(call[1].body)))
    expect(events.some(event => event.kind === 'business' && event.action === 'student_submit')).toBe(true)
    expect(JSON.stringify(events)).not.toMatch(/private-student|secret|removal-applications/)
    expect(fetchSpy.mock.calls.every(call => call[1].credentials === 'omit' && call[1].referrerPolicy === 'no-referrer')).toBe(true)
  })

  it('classifies personal discipline routes and API requests consistently', async () => {
    const fetchSpy = vi.fn().mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetchSpy)
    const { initializeRum, recordRoute, recordRequest } = await import('./rum')
    initializeRum('student', true, 1)
    recordRoute('/my-disciplines')
    recordRequest('/api/v1/student/disciplines?page=1', 'GET', 200, 1, '')
    const events = fetchSpy.mock.calls.map(call => JSON.parse(String(call[1].body)))
    expect(events.map(event => event.category)).toEqual(['discipline', 'discipline'])
  })

  it('does not emit when disabled', async () => {
    const fetchSpy = vi.fn()
    vi.stubGlobal('fetch', fetchSpy)
    const { initializeRum, recordRoute } = await import('./rum')
    initializeRum('web', false, 1)
    recordRoute('/reports')
    expect(fetchSpy).not.toHaveBeenCalled()
  })
})

describe('business mappings', () => {
  it('classifies query routes and department reviews without logging identifiers', async () => {
    const fetchSpy = vi.fn().mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetchSpy)
    const { initializeRum, recordRequest } = await import('./rum')
    initializeRum('web', true, 1)
    recordRequest('/api/v1/public/reports?page=1', 'GET', 200, 2, '')
    recordRequest('/api/v1/department-submissions/private/confirm', 'POST', 200, 2, '')
    const events = fetchSpy.mock.calls.map(call => JSON.parse(String(call[1].body)))
    expect(events[0].category).toBe('reports')
    expect(events.some(event => event.action === 'review')).toBe(true)
    expect(JSON.stringify(events)).not.toContain('private')
  })
})

describe('diagnostic display', () => {
  it('retains the safe fallback and appends only a valid server identifier', async () => {
    const { ApiError, withDiagnostic } = await import('./index')
    const id = '12345678-1234-4123-8123-123456789abc'
    expect(withDiagnostic(new ApiError(503, 'FAIL', 'secret internal error', [], id), '保存失败')).toBe(`保存失败（错误编号：${id}）`)
    expect(withDiagnostic(new ApiError(503, 'FAIL', 'secret internal error', [], 'private'), '保存失败')).toBe('保存失败')
  })
})
