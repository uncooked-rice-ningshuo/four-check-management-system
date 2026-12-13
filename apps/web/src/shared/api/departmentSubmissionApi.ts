import type { DepartmentSubmission, DepartmentSubmissionKind, DepartmentSubmissionPage, DepartmentSubmissionScope, VersionedInspectionRecord } from '../../entities/inspection/model/departmentSubmission'
import type { ZeroReceiptScopeStatus } from '../../entities/inspection/model/departmentSubmission'
import { apiRequest } from './httpClient'
import { badResponse, object, queryString, type InspectionQuery } from './inspectionOptionsApi'

function submission(value: unknown): DepartmentSubmission {
  if (!object(value) || !object(value.scope) || !Array.isArray(value.recordIds) || !value.recordIds.every(id => typeof id === 'string') || !Array.isArray(value.records)) throw badResponse()
  for (const key of ['semesterId', 'weekId', 'departmentId', 'inspectionTypeId']) if (typeof value.scope[key] !== 'string') throw badResponse()
  for (const key of ['id', 'status', 'createdBy', 'submittedBy', 'createdAt', 'submittedAt']) if (typeof value[key] !== 'string') throw badResponse()
  if (!['PENDING_REVIEW', 'RETURNED', 'CONFIRMED'].includes(value.status as string) || !Number.isInteger(value.revisionNo) || !Number.isInteger(value.rowVersion)) throw badResponse()
  const kind = value.kind ?? 'RECORDS'
  if (kind !== 'RECORDS' && kind !== 'ZERO_RECORD') throw badResponse()
  if (value.zeroReceiptState !== undefined && !['NONE', 'ACTIVE', 'INVALIDATED'].includes(String(value.zeroReceiptState))) throw badResponse()
  for (const key of ['reviewedBy', 'returnReason', 'reviewedAt']) if (value[key] !== undefined && typeof value[key] !== 'string') throw badResponse()
  for (const key of ['semesterName', 'departmentName']) if (value[key] !== undefined && typeof value[key] !== 'string') throw badResponse()
  for (const key of ['createdByName', 'submittedByName']) if (value[key] !== undefined && typeof value[key] !== 'string') throw badResponse()
  if (value.weekNo !== undefined && !Number.isInteger(value.weekNo)) throw badResponse()
  if (!value.records.every(record => object(record) && typeof record.id === 'string' && Number.isInteger(record.rowVersion) && typeof record.status === 'string' && typeof record.createdBy === 'string' && (record.createdByName === undefined || typeof record.createdByName === 'string'))) throw badResponse()
  return { ...value, kind } as DepartmentSubmission
}

export const departmentSubmissionApi = {
  async zeroReceiptStatus(scope: DepartmentSubmissionScope): Promise<ZeroReceiptScopeStatus> {
    const value = await apiRequest<unknown>(`/department-submissions/zero-receipt-status?${queryString(scope)}`)
    if (!object(value) || typeof value.hasEffectiveRecords !== 'boolean' || typeof value.hasActiveReceipt !== 'boolean' ||
      typeof value.hasPendingReceipt !== 'boolean' || typeof value.hasInvalidatedReceipt !== 'boolean' || typeof value.canConfirm !== 'boolean') throw badResponse()
    return value as ZeroReceiptScopeStatus
  },
  async list(query: InspectionQuery): Promise<DepartmentSubmissionPage> {
    const value = await apiRequest<unknown>(`/department-submissions?${queryString(query)}`)
    if (!object(value) || !Array.isArray(value.items) || !Number.isInteger(value.total) || !Number.isInteger(value.page) || !Number.isInteger(value.pageSize)) throw badResponse()
    return { items: value.items.map(submission), total: value.total as number, page: value.page as number, pageSize: value.pageSize as number }
  },
  async detail(id: string) {
    const value = await apiRequest<unknown>(`/department-submissions/${encodeURIComponent(id)}`)
    const batch = submission(value)
    if (!batch.revisions?.length || !batch.revisions.every(rev => Number.isInteger(rev.revision) && Array.isArray(rev.rows) && rev.rows.every(row => object(row) && typeof row.id === 'string' && Object.values(row).every(field => typeof field === 'string')))) throw badResponse()
    return batch
  },
  async submit(scope: DepartmentSubmissionScope, records: VersionedInspectionRecord[], idempotencyKey: string,
    kind: DepartmentSubmissionKind = 'RECORDS', explanation = '') {
    return submission(await apiRequest<unknown>('/department-submissions', { method: 'POST', body: JSON.stringify({ scope, kind, records, idempotencyKey, explanation }) }))
  },
  async decide(id: string, action: 'return' | 'confirm', version: number, reason = '') {
    return submission(await apiRequest<unknown>(`/department-submissions/${encodeURIComponent(id)}/${action}`, { method: 'POST', body: JSON.stringify({ version, reason }) }))
  },
  async resubmit(id: string, version: number, records: VersionedInspectionRecord[],
    kind: DepartmentSubmissionKind = 'RECORDS', explanation = '') {
    return submission(await apiRequest<unknown>(`/department-submissions/${encodeURIComponent(id)}/resubmit`, { method: 'POST', body: JSON.stringify({ version, kind, records, explanation }) }))
  },
}
