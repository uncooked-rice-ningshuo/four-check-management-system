import { apiRequest } from './httpClient'

export type ReviewItem = {
  canProcess?: boolean; id: string; studentNumber: string; className: string; tier: string; amount: number
  /** 学期真实累计值；amount 为列表展示值，档位被跳过时取该档位最高次数 */
  actualAmount?: number | null
  studentName?: string | null; gradeName?: string | null; majorName?: string | null
  groupName?: string | null; unit?: string | null
  status: 'PENDING' | 'DEFERRED'; version: number; reason: string | null; dueAt: string
}
export type ReviewFilter = { caseId?: string; student?: string; status?: string; page: number; pageSize: number }
const post = (body: unknown) => ({ method: 'POST', body: JSON.stringify(body) })
export const searchReviews = (filter: ReviewFilter) =>
  apiRequest<{ items: ReviewItem[]; total: number }>('/discipline/cases/search', post(filter))
export const submitReview = (item: ReviewItem, decision: 'APPROVED' | 'DEFERRED', reason: string) =>
  apiRequest<void>('/discipline/cases/' + encodeURIComponent(item.id) + '/review', post({ decision, reason, version: item.version }))
