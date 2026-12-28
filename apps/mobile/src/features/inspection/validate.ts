import { ApiError } from '@four-check/http-client'
import type { RecordItem } from './Entry'
const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v)
export function record(value: unknown, detail = false): RecordItem {
  if (
    !object(value) ||
    typeof value.id !== 'string' ||
    typeof value.inspectionTypeId !== 'string' ||
    typeof value.typeCode !== 'string' ||
    typeof value.status !== 'string' ||
    typeof value.rowVersion !== 'number' ||
    !Number.isInteger(value.rowVersion) ||
    value.rowVersion < 1 ||
    typeof value.studentName !== 'string' ||
    typeof value.className !== 'string' ||
    typeof value.canEdit !== 'boolean' ||
    typeof value.semesterId !== 'string' ||
    typeof value.weekId !== 'string' ||
    !object(value.details) ||
    typeof value.details.date !== 'string' ||
    (detail && (typeof value.departmentId !== 'string' || typeof value.attributionMode !== 'string'))
  )
    throw new ApiError(502, 'INVALID_RESPONSE', '记录数据不完整，请重试。')
  return value as RecordItem
}
export function page(value: unknown, kind: 'records' | 'submit' | 'submissions', requestedPage: number) {
  if (
    !object(value) ||
    !Array.isArray(value.items) ||
    typeof value.total !== 'number' ||
    !Number.isInteger(value.total) ||
    value.total < 0 ||
    value.page !== requestedPage ||
    typeof value.pageSize !== 'number' ||
    value.pageSize < 1
  )
    throw new ApiError(502, 'INVALID_RESPONSE', '列表数据不完整，请重试。')
  if (kind === 'submissions') {
    for (const item of value.items)
      if (
        !object(item) ||
        typeof item.id !== 'string' ||
        typeof item.status !== 'string' ||
        typeof item.rowVersion !== 'number' ||
        typeof item.revisionNo !== 'number' ||
        typeof item.recordCount !== 'number' ||
        typeof item.semesterName !== 'string' ||
        typeof item.weekNo !== 'number' ||
        typeof item.departmentName !== 'string'
      )
        throw new ApiError(502, 'INVALID_RESPONSE', '批次数据不完整，请重试。')
  } else value.items.forEach((item) => record(item))
  return value
}
export function batchDetail(value: unknown) {
  if (
    !object(value) ||
    typeof value.id !== 'string' ||
    typeof value.status !== 'string' ||
    typeof value.rowVersion !== 'number' ||
    !Array.isArray(value.records) ||
    !Array.isArray(value.revisions)
  )
    throw new ApiError(502, 'INVALID_RESPONSE', '批次详情不完整，请重试。')
  for (const item of value.records)
    if (
      !object(item) ||
      typeof item.id !== 'string' ||
      typeof item.rowVersion !== 'number' ||
      typeof item.status !== 'string'
    )
      throw new ApiError(502, 'INVALID_RESPONSE', '批次记录不完整，请重试。')
  for (const revision of value.revisions)
    if (
      !object(revision) ||
      typeof revision.revisionNo !== 'number' ||
      typeof revision.submittedAt !== 'string' ||
      !Array.isArray(revision.records)
    )
      throw new ApiError(502, 'INVALID_RESPONSE', '提交历史不完整，请重试。')
  return value
}
