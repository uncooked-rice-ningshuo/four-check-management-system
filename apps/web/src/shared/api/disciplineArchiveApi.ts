import { apiRequest } from './httpClient'

export type DisciplineArchiveFilter = {
  caseId?: string
  student?: string
  status?: 'APPROVED' | 'VOID'
  page: number
  pageSize: number
}

export type ArchivedDecision = {
  id: string
  issueNumber?: string | null
  studentNumber: string
  studentName?: string | null
  semester: string
  groupName?: string
  group: string
  tier: string
  status: 'APPROVED' | 'VOID'
  amount: number
  /** 学期真实累计值；amount 为展示值，档位被跳过时取该档位最高次数 */
  actualAmount?: number | null
  decidedAt: string | null
  clauseReference?: string
  authorityNumber?: string
  sources?: {record:string;week:number;version:number;amount:number}[]
  voidReason?: string | null
  voidedAt?: string | null
  reason?: string
  decisionSource: string | null
}

export function searchArchivedDecisions(filter: DisciplineArchiveFilter) {
  return apiRequest<{ items: ArchivedDecision[]; total: number }>('/discipline/archive/search', {
    method: 'POST',
    body: JSON.stringify(filter),
  })
}

export function exportArchivedDecisions(filter: DisciplineArchiveFilter) {
  return apiRequest<Blob>('/discipline/archive/export', { method:'POST', body:JSON.stringify(filter) }, 'blob')
}

export function issueDisciplineNumbers(input: { all: true } | { caseIds: string[] }) {
  return apiRequest<{ issued: number }>('/discipline/archive/issue-numbers', { method: 'POST', body: JSON.stringify(input) })
}
