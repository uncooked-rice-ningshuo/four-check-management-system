import { apiRequest } from './httpClient'

export type InboxSort = 'newest' | 'oldest' | 'unread-first' | 'read-first'

export interface InboxQuery {
  page: number
  pageSize: number
  unread: boolean
  category: string
  from: string
  to: string
  sort: InboxSort
}

export interface InboxDisciplineMeta {
  studentName?: string
  studentNumber?: string
  className?: string
  tier?: string
  groupName?: string
  dueAt?: string | null
  caseStatus?: string
  delayReason?: string
  voidReason?: string
  canProcess?: boolean
  canViewReview?: boolean
  canViewArchive?: boolean
}

export interface InboxItem {
  id: string
  category: string
  caseId?: string | null
  eventStatus?: string | null
  relatedDeferredIds?: string[] | null
  discipline?: InboxDisciplineMeta | null
  restricted?: boolean
  action?: string
  body: string
  createdAt: string
  read: boolean
}

export interface InboxCategoryUnread {
  discipline?: number
  permission?: number
  organization?: number
}

export interface InboxPage {
  items: InboxItem[]
  total: number
  unread: number
  categoryUnread?: InboxCategoryUnread
  through: string
  page: number
  pageSize: number
  sort: InboxSort
}

export interface InboxMarkReadResult {
  ok: boolean
  changed: number
}

export const defaultInboxQuery: InboxQuery = {
  page: 1,
  pageSize: 20,
  unread: false,
  category: '',
  from: '',
  to: '',
  sort: 'newest',
}

export function inboxQueryKey(query: InboxQuery) {
  return ['inbox', query] as const
}

export function inboxDetailQueryKey(id: string) {
  return ['inbox', 'detail', id] as const
}

export function getInbox(query: InboxQuery) {
  const params = new URLSearchParams({
    page: String(query.page),
    pageSize: String(query.pageSize),
    unread: String(query.unread),
    category: query.category,
    from: query.from,
    to: query.to,
    sort: query.sort,
  })
  return apiRequest<InboxPage>(`/notifications?${params.toString()}`)
}

export function getInboxItem(id: string) {
  return apiRequest<InboxItem>(`/notifications/${encodeURIComponent(id)}`)
}

// all 使用 { id: through, all: true } 兼容既有冻结边界协议；批量使用 ids。
export function markInboxRead(input: { id?: string; ids?: string[]; all?: boolean }) {
  return apiRequest<InboxMarkReadResult>('/notifications/read', {
    method: 'POST',
    body: JSON.stringify(input),
  })
}

export function markInboxUnread(input: { id?: string; ids?: string[] }) {
  return apiRequest<InboxMarkReadResult>('/notifications/unread', {
    method: 'POST',
    body: JSON.stringify(input),
  })
}
