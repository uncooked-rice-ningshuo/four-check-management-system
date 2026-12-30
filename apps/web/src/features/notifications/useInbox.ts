import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  defaultInboxQuery,
  getInbox,
  getInboxItem,
  inboxDetailQueryKey,
  inboxQueryKey,
  markInboxRead,
  markInboxUnread,
  type InboxCategoryUnread,
  type InboxItem,
  type InboxPage,
  type InboxQuery,
} from '../../shared/api/inboxApi'

export function useInbox(query: InboxQuery = defaultInboxQuery, options?: { enabled?: boolean }) {
  return useQuery({
    queryKey: inboxQueryKey(query),
    queryFn: () => getInbox(query),
    refetchInterval: 60000,
    enabled: options?.enabled ?? true,
  })
}

// 单条消息按当前登录会话走服务端鉴权查询，绝不复用浏览器历史对象。
// 仅在详情面板打开期间短时保活（避免「仅看未读」标为已读移出列表时闪烁或重复请求）；
// gcTime: 0 确保关闭详情或切换条目后立即清理缓存，再次打开时重新向服务端校验最新状态与权限。
export function useInboxItem(id: string | null, enabled = true) {
  return useQuery({
    queryKey: inboxDetailQueryKey(id ?? ''),
    queryFn: () => getInboxItem(id!),
    enabled: Boolean(id && enabled),
    staleTime: 5_000,
    gcTime: 0,
    retry: false,
  })
}

// 顶栏铃铛复用同一套 ['inbox'] 缓存，unread 下推到服务端筛选：
// 未读页签显示的是本人全部未读消息，而不是最近几条里再过滤。
export function useInboxBell(unread = false, enabled = true) {
  return useInbox({ ...defaultInboxQuery, pageSize: 8, unread }, { enabled })
}

type ReadInput = { id?: string; ids?: string[]; all?: boolean }
type UnreadInput = { id?: string; ids?: string[] }

function parseBigIntId(value: string | undefined): bigint | null {
  if (!value || !/^\d+$/.test(value)) return null
  try {
    return BigInt(value)
  } catch {
    return null
  }
}

function isAffected(item: InboxItem, input: ReadInput): boolean {
  if (input.all) {
    const itemId = parseBigIntId(item.id)
    const throughId = parseBigIntId(input.id)
    return itemId !== null && throughId !== null && itemId <= throughId
  }
  if (input.ids?.length) return input.ids.includes(item.id)
  if (input.id) return item.id === input.id
  return false
}

function adjustCategoryUnread(
  current: InboxCategoryUnread | undefined,
  affectedItems: InboxItem[],
  delta: 1 | -1,
  options?: {
    remainingUnread?: number
    unaffectedUnreadItems?: InboxItem[]
    canRecountFromPage?: boolean
  },
): InboxCategoryUnread | undefined {
  if (!current) return current
  if (options?.remainingUnread === 0) {
    return { discipline: 0, permission: 0, organization: 0 }
  }
  if (
    options?.canRecountFromPage
    && options.remainingUnread !== undefined
    && options.unaffectedUnreadItems
    && options.unaffectedUnreadItems.length === options.remainingUnread
  ) {
    const recounted: Record<string, number> = { discipline: 0, permission: 0, organization: 0 }
    for (const item of options.unaffectedUnreadItems) {
      if (item.category in recounted) {
        recounted[item.category] += 1
      }
    }
    return recounted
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
  if (options?.remainingUnread !== undefined) {
    for (const key of Object.keys(next)) {
      next[key] = Math.min(next[key], options.remainingUnread)
    }
  }
  return next
}

// 每次已读写入后，同一事务性地修正所有 inbox 缓存桶：未读数用服务端返回的 changed
// 统一扣减，当前页条目立即翻转；仅对当前正在打开观察中的 detail 缓存一次性同步写入
// read: true（先于列表移除），避免「仅看未读」模式下详情面板卸载闪烁或重复请求，
// 同时不污染未打开条目的详情缓存。
export function useMarkInboxRead() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: markInboxRead,
    onSuccess: (result, input) => {
      const changed = Math.max(0, result?.changed ?? 0)
      const queries = client.getQueryCache().findAll({ queryKey: ['inbox'] })
      const detailQueries = queries.filter(query => query.queryKey[1] === 'detail')
      const listQueries = queries.filter(query => query.queryKey[1] !== 'detail')
      const observedDetailIds = new Set(
        detailQueries
          .filter(query => query.getObserversCount() > 0 && typeof query.queryKey[2] === 'string' && query.queryKey[2] !== '')
          .map(query => query.queryKey[2] as string),
      )
      const seededDetails = new Map<string, InboxItem>()
      if (observedDetailIds.size > 0) {
        for (const query of listQueries) {
          const old = client.getQueryData<InboxPage>(query.queryKey)
          if (!old) continue
          for (const item of old.items) {
            if (observedDetailIds.has(item.id) && !item.read && isAffected(item, input) && !seededDetails.has(item.id)) {
              seededDetails.set(item.id, { ...item, read: true })
            }
          }
        }
      }
      // 先一次性更新 detail 缓存，再更新列表缓存，防止 React 在中间态卸载详情并发起多余请求。
      for (const query of detailQueries) {
        const detailId = typeof query.queryKey[2] === 'string' ? query.queryKey[2] : ''
        const seeded = detailId ? seededDetails.get(detailId) : undefined
        client.setQueryData<InboxItem>(query.queryKey, old => {
          if (old) {
            return !old.read && isAffected(old, input) ? { ...old, read: true } : old
          }
          return seeded
        })
      }
      for (const query of listQueries) {
        const filter = (query.queryKey[1] ?? {}) as InboxQuery
        client.setQueryData<InboxPage>(query.queryKey, old => {
          if (!old) return old
          const newlyReadItems = old.items.filter(item => !item.read && isAffected(item, input))
          const newlyRead = new Set(newlyReadItems.map(item => item.id))
          const items = old.items.map(item => (newlyRead.has(item.id) ? { ...item, read: true } : item))
          const visible = filter.unread ? items.filter(item => !newlyRead.has(item.id)) : items
          const remainingUnread = Math.max(0, old.unread - changed)
          const unaffectedUnreadItems = input.all
            ? old.items.filter(item => !item.read && !isAffected(item, input))
            : undefined
          return {
            ...old,
            unread: remainingUnread,
            categoryUnread: adjustCategoryUnread(
              old.categoryUnread,
              newlyReadItems,
              -1,
              input.all
                ? {
                  remainingUnread,
                  unaffectedUnreadItems,
                  canRecountFromPage: Boolean(!filter.category && !filter.from && !filter.to),
                }
                : { remainingUnread },
            ),
            items: visible,
            total: filter.unread ? Math.max(0, old.total - newlyRead.size) : old.total,
          }
        })
      }
      void client.invalidateQueries({
        predicate: query => query.queryKey[0] === 'inbox' && query.queryKey[1] !== 'detail',
      })
    },
  })
}

export function useMarkInboxUnread() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: markInboxUnread,
    onSuccess: (result, input: UnreadInput) => {
      const changed = Math.max(0, result?.changed ?? 0)
      const queries = client.getQueryCache().findAll({ queryKey: ['inbox'] })
      const detailQueries = queries.filter(query => query.queryKey[1] === 'detail')
      const listQueries = queries.filter(query => query.queryKey[1] !== 'detail')
      const observedDetailIds = new Set(
        detailQueries
          .filter(query => query.getObserversCount() > 0 && typeof query.queryKey[2] === 'string' && query.queryKey[2] !== '')
          .map(query => query.queryKey[2] as string),
      )
      const seededDetails = new Map<string, InboxItem>()
      if (observedDetailIds.size > 0) {
        for (const query of listQueries) {
          const old = client.getQueryData<InboxPage>(query.queryKey)
          if (!old) continue
          for (const item of old.items) {
            if (observedDetailIds.has(item.id) && item.read && isAffected(item, input) && !seededDetails.has(item.id)) {
              seededDetails.set(item.id, { ...item, read: false })
            }
          }
        }
      }
      for (const query of detailQueries) {
        const detailId = typeof query.queryKey[2] === 'string' ? query.queryKey[2] : ''
        const seeded = detailId ? seededDetails.get(detailId) : undefined
        client.setQueryData<InboxItem>(query.queryKey, old => {
          if (old) {
            return old.read && isAffected(old, input) ? { ...old, read: false } : old
          }
          return seeded
        })
      }
      for (const query of listQueries) {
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
      }
      void client.invalidateQueries({
        predicate: query => query.queryKey[0] === 'inbox' && query.queryKey[1] !== 'detail',
      })
    },
  })
}
