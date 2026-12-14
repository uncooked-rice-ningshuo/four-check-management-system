import { beforeEach, expect, it, vi } from 'vitest'
import { request } from './api'
import { readProfile } from './profile'
vi.mock('./api', () => ({ request: vi.fn() }))
beforeEach(() => vi.mocked(request).mockReset())
it('rejects missing account fields and unsupported status', async () => {
  vi.mocked(request).mockResolvedValueOnce({ name:'*明',studentNo:'****1234' })
  await expect(readProfile()).rejects.toMatchObject({code:'INVALID_RESPONSE'})
  vi.mocked(request).mockResolvedValueOnce({ name:'*明',studentNo:'****1234',status:'DISABLED' })
  await expect(readProfile()).rejects.toMatchObject({code:'INVALID_RESPONSE'})
  vi.mocked(request).mockResolvedValueOnce({ name:'*明',studentNo:'****1234',status:'ACTIVE' })
  await expect(readProfile()).resolves.toMatchObject({status:'ACTIVE'})
})
