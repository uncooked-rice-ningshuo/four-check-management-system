import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  defaultInboxQuery,
  getInbox,
  inboxQueryKey,
  markInboxRead,
  markInboxUnread,
  type InboxCategoryUnread,
  type InboxItem,
  type InboxPage,
  type InboxQuery,
} from '../../shared/api/inboxApi'

export function useInbox(query: InboxQuery = defaultInboxQuery) {
  return useQuery({ queryKey: inboxQueryKey(query), queryFn: () => getInbox(query), refetchInterval: 60000 })
}

// 顶栏铃铛复用同一套 ['inbox'] 缓存，unread 下推到服务端筛选：
// 未读页签显示的是本人全部未读消息，而不是最近几条里再过滤。
export function useInboxBell(unread = false) {
  return useInbox({ ...defaultInboxQuery, pageSize: 8, unread })
}

type ReadInput = { id?: string; ids?: string[]; all?: boolean }
type UnreadInput = { id?: string; ids?: string[] }

function isAffected(item: InboxItem, input: ReadInput): boolean {
  if (input.all) return Number(item.id) <= Number(input.id ?? 0)
  if (input.ids?.length) return input.ids.includes(item.id)
  if (input.id) return item.id === input.id
  return false
}

function adjustCategoryUnread(
  current: InboxCategoryUnread | undefined,
  affectedItems: InboxItem[],
  delta: 1 | -1,
  clearAll = false,
): InboxCategoryUnread | undefined {
  if (!current) return current
  if (clearAll) {
    return { discipline: 0, permission: 0, organization: 0 }
  }
  const next: Record<string, number> = {
    discipline: current.discipline ?? 0,
    permission: current.permission ?? 0,
    organization: current.organization ?? 0,
  }
  for (const item of affectedItems) {
    if (item.category in next) {
      next[item.category] = Math.max(0, next[item.category] + delta)
    }
  }
  return next
}

// 每次已读写入后，同一事务性地修正所有 inbox 缓存桶：未读数用服务端返回的 changed
// 统一扣减，当前页条目立即翻转；随后失效让服务端排序/筛选/分页成为最终事实来源。
export function useMarkInboxRead() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: markInboxRead,
    onSuccess: (result, input) => {
      const changed = Math.max(0, result?.changed ?? 0)
      client.getQueryCache().findAll({ queryKey: ['inbox'] }).forEach(query => {
        const filter = (query.queryKey[1] ?? {}) as InboxQuery
        client.setQueryData<InboxPage>(query.queryKey, old => {
          if (!old) return old
          const newlyReadItems = old.items.filter(item => !item.read && isAffected(item, input))
          const newlyRead = new Set(newlyReadItems.map(item => item.id))
          const items = old.items.map(item => (newlyRead.has(item.id) ? { ...item, read: true } : item))
          const visible = filter.unread ? items.filter(item => !newlyRead.has(item.id)) : items
          return {
            ...old,
            unread: Math.max(0, old.unread - changed),
            categoryUnread: adjustCategoryUnread(old.categoryUnread, newlyReadItems, -1, Boolean(input.all && changed >= old.unread)),
            items: visible,
            total: filter.unread ? Math.max(0, old.total - newlyRead.size) : old.total,
          }
        })
      })
      void client.invalidateQueries({ queryKey: ['inbox'] })
    },
  })
}

export function useMarkInboxUnread() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: markInboxUnread,
    onSuccess: (result, input: UnreadInput) => {
      const changed = Math.max(0, result?.changed ?? 0)
      client.getQueryCache().findAll({ queryKey: ['inbox'] }).forEach(query => {
        client.setQueryData<InboxPage>(query.queryKey, old => {
          if (!old) return old
          const newlyUnreadItems = old.items.filter(item => item.read && isAffected(item, input))
          const newlyUnread = new Set(newlyUnreadItems.map(item => item.id))
          const items = old.items.map(item => (newlyUnread.has(item.id) ? { ...item, read: false } : item))
          return {
            ...old,
            unread: old.unread + changed,
            categoryUnread: adjustCategoryUnread(old.categoryUnread, newlyUnreadItems, 1),
            items,
          }
        })
      })
      void client.invalidateQueries({ queryKey: ['inbox'] })
    },
  })
}
