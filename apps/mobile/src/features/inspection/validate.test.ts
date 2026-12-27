import { expect, it } from 'vitest'
import { batchDetail, page, record } from './validate'
const summary = {
  id: 'one',
  inspectionTypeId: 'type',
  typeCode: 'ATTENDANCE_RATE',
  status: 'DRAFT',
  rowVersion: 1,
  studentName: '学生',
  className: '班级',
  canEdit: true,
  semesterId: 'semester',
  weekId: 'week',
  details: { date: '2026-12-01' },
}
it('rejects missing summary and pagination fields instead of showing an empty state', () => {
  expect(() => page({ items: [summary], total: 1, page: 1, pageSize: 20 }, 'records', 1)).not.toThrow()
  expect(() => page({ items: [], page: 1, pageSize: 20 }, 'records', 1)).toThrow()
  expect(() => record({ ...summary, details: {} }, true)).toThrow()
})
it('requires a complete batch record list and revision history', () => {
  expect(() =>
    batchDetail({
      id: 'b',
      status: 'RETURNED',
      rowVersion: 2,
      records: [{ id: 'one', rowVersion: 1, status: 'RETURNED' }],
      revisions: [],
    }),
  ).not.toThrow()
  expect(() => batchDetail({ id: 'b', status: 'RETURNED', rowVersion: 2, records: [] })).toThrow()
  expect(() =>
    batchDetail({ id: 'b', status: 'RETURNED', rowVersion: 2, records: [{ id: 'one' }], revisions: [] }),
  ).toThrow()
})
