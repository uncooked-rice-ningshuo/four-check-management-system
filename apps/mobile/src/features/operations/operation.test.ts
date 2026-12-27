import { afterEach, expect, it, vi } from 'vitest'
import { ApiError } from '@four-check/http-client'

const request = vi.fn()
vi.mock('../../shared/api/session', () => ({ request, sessionGuard: () => () => undefined }))
afterEach(() => {
  request.mockReset()
  vi.unstubAllGlobals()
})
it('reuses the key and original payload for retry and explicit resolution', async () => {
  vi.stubGlobal('crypto', { randomUUID: () => 'operation-key' })
  const { newOperation, bindOperation } = await import('./operation')
  const payload = { record: { semesterId: 'one' } }
  const pending = bindOperation(newOperation('CREATE', '/inspections', 'POST', payload))
  payload.record.semesterId = 'changed'
  request.mockResolvedValue({ outcome: 'APPLIED', operationKey: 'operation-key' })
  await pending.execute()
  await pending.execute()
  await pending.resolve()
  expect(request.mock.calls[0][0]).toEqual(request.mock.calls[1][0])
  expect(request.mock.calls[0][1].body).toEqual(request.mock.calls[1][1].body)
  expect(JSON.parse(request.mock.calls[0][1].body)).toEqual({
    operationKey: 'operation-key',
    record: { semesterId: 'one' },
  })
  expect(JSON.parse(request.mock.calls[2][1].body)).toEqual({
    operationKey: 'operation-key',
    operation: 'CREATE',
    payload: { record: { semesterId: 'one' } },
  })
})
it('treats a missing receipt as unknown and propagates query failures', async () => {
  vi.stubGlobal('crypto', { randomUUID: () => 'operation-key' })
  const { newOperation, bindOperation } = await import('./operation')
  const pending = bindOperation(newOperation('CREATE', '/inspections', 'POST', { record: {} }))
  request
    .mockRejectedValueOnce(new ApiError(404, 'NOT_FOUND', '未找到'))
    .mockRejectedValueOnce(new Error('offline'))
  await expect(pending.query()).resolves.toBeNull()
  await expect(pending.query()).rejects.toThrow('offline')
})
it('uses secure random bytes when randomUUID is unavailable on HTTP', async () => {
  vi.stubGlobal('crypto', {
    getRandomValues: (bytes: Uint8Array) => {
      bytes.fill(1)
      return bytes
    },
  })
  const { newOperation } = await import('./operation')
  expect(newOperation('CREATE', '/inspections', 'POST', { record: {} }).key).toBe(
    '01010101-0101-4101-8101-010101010101',
  )
})
it('rejects an incomplete or mismatched receipt as an unknown outcome', async () => {
  vi.stubGlobal('crypto', { randomUUID: () => 'operation-key' })
  const { newOperation, bindOperation } = await import('./operation')
  const pending = bindOperation(newOperation('CREATE', '/inspections', 'POST', { record: {} }))
  request
    .mockResolvedValueOnce({ outcome: 'APPLIED' })
    .mockResolvedValueOnce({ operationKey: 'other', outcome: 'APPLIED' })
  await expect(pending.execute()).rejects.toMatchObject({ code: 'INVALID_RESPONSE' })
  await expect(pending.query()).rejects.toMatchObject({ code: 'INVALID_RESPONSE' })
})
