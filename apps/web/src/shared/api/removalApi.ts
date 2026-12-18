import { apiRequest } from './httpClient'
import { createIdempotencyKey } from '../utils/idempotencyKey'
import type { ReportIndicators, ReportRecordCorrection } from '../../entities/reporting/model/reporting'
import { badResponse } from './inspectionOptionsApi'

export type PoolItem = ReportRecordCorrection & {
  id: string
  source: 'manual' | 'application'
  periods?: number[]
  name: string
}
export type ReviewItem = {
  id: string
  studentName: string
  studentNumber: string
  className: string
  inspectionTypeName: string
  inspectionTypeCode: string
  occurredAt: string
  courseName?: string
  periods: number[]
  requestedPeriods: number[]
  attachments: { id: string }[]
  version: number
  submissionVersion: number
  description: string
  status: string
  studentMessage?: string
  classroom?: string
  dormitory?: string
}
type Pool = { poolToken: string; items: PoolItem[] }
export type ReviewSearch = {
  grade?: string
  majorName?: string
  classIds?: string[]
  status?: string
  type?: string
  keyword?: string
  applicationId?: string
}
type Page = {
  classes?: { classId: string; className: string; grade: string; majorName: string }[]
  items: ReviewItem[]
  total: number
  page: number
  pageSize: number
}
const post = (body: unknown) => ({ method: 'POST', body: JSON.stringify(body) })
export function removalApi(reportId: string, rowVersion: number) {
  const base = '/reports/' + encodeURIComponent(reportId)
  const corrections = base + '/corrections'
  const body = (poolAction: string, poolToken?: string, requestId = createIdempotencyKey()) => ({
    rowVersion,
    poolAction,
    poolToken,
    requestId,
    records: [],
  })
  return {
    async pool() {
      const data = await apiRequest<Pool>(corrections, post(body('list')))
      if (!data?.poolToken || (data.items !== undefined && !Array.isArray(data.items))) throw badResponse()
      return { ...data, items: data.items ?? [] }
    },
    preview: (token: string) =>
      apiRequest<{ indicators: ReportIndicators | null }>(corrections + '/preview', post(body('sync', token))),
    sync: (token: string, id: string) => apiRequest(corrections, post(body('sync', token, id))),
    discard: (token: string, itemId: string) => apiRequest(corrections, post({ ...body('discard', token), itemId })),
    publish: (versionId: string) => apiRequest(base + '/publication', post({ versionId, rowVersion })),
    async list(page: number, filters: ReviewSearch = {}) {
      const path = base + '/removal-applications'
      const data = Object.keys(filters).length
        ? await apiRequest<Page>(path + '/search', post({ ...filters, page, pageSize: 20 }))
        : await apiRequest<Page>(path + '?page=' + page + '&pageSize=20')
      if (data?.classes !== undefined && !Array.isArray(data.classes)) throw badResponse()
      if (!data || !Array.isArray(data.items) || !Number.isInteger(data.total)) throw badResponse()
      return data
    },
    decide: (
      item: ReviewItem,
      action: 'approve' | 'reject',
      reason: string,
      studentMessage: string,
      periods: number[],
    ) =>
      apiRequest(
        base + '/removal-applications/' + encodeURIComponent(item.id) + '/' + action,
        post({
          version: item.version,
          submissionVersion: item.submissionVersion,
          reason,
          ...(action === 'reject' ? { studentMessage } : { periods }),
        }),
      ),
    proof: (id: string) => apiRequest<Blob>(base + '/removal-attachments/' + encodeURIComponent(id), {}, 'blob'),
  }
}

type RemovalWeek = import('../../entities/reporting/model/reporting').ReportState & {
  semesterName: string
  weekNo: number
  versionId: string
}
export async function removalWeeks() {
  const data = await apiRequest<{ items: RemovalWeek[] }>('/reports/removal-weeks')
  if (!Array.isArray(data?.items) || data.items.some((w) => !w.id || !w.versionId || !Number.isInteger(w.rowVersion)))
    throw badResponse()
  return data.items
}
