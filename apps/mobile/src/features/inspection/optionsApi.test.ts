import { afterEach, expect, it, vi } from 'vitest'
const { request } = vi.hoisted(() => ({ request: vi.fn() }))
vi.mock('../../shared/api/session', () => ({ request }))
afterEach(() => request.mockReset())
it('sends student search terms only in a POST body', async () => {
  request.mockResolvedValue({ items: [{ id: 'one', label: '学生甲' }], page: 1, total: 1 })
  const { options } = await import('./optionsApi')
  await expect(options(false, { kind: 'students', classId: 'class' }, '学生甲')).resolves.toHaveLength(1)
  expect(request).toHaveBeenCalledWith('/options/search', expect.objectContaining({ method: 'POST' }))
  expect(JSON.parse(request.mock.calls[0][1].body)).toMatchObject({
    keyword: '学生甲',
    kind: 'students',
    classId: 'class',
  })
})
it('uses the course endpoint page-size limit and fetches every page', async () => {
  request
    .mockResolvedValueOnce({
      items: Array.from({ length: 50 }, (_, i) => ({ id: String(i), label: String(i) })),
      page: 1,
      total: 51,
    })
    .mockResolvedValueOnce({ items: [{ id: '50', label: '50' }], page: 2, total: 51 })
  const { options } = await import('./optionsApi')
  await expect(options(false, { kind: 'courses' })).resolves.toHaveLength(51)
  expect(request.mock.calls[0][0]).toContain('pageSize=50')
  expect(request.mock.calls[1][0]).toContain('page=2')
})
it('fails closed when paging metadata is incomplete', async () => {
  request.mockResolvedValue({ items: [], page: 1 })
  const { options } = await import('./optionsApi')
  await expect(options(false, { kind: 'classes' })).rejects.toMatchObject({ code: 'INVALID_RESPONSE' })
})
