import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  getInbox,
  markInboxRead,
  markInboxUnread,
  type InboxItem,
  type InboxQuery,
} from '../../shared/api/inboxApi'
import { InboxPage } from './InboxPage'

vi.mock('../../shared/api/inboxApi', async importOriginal => {
  const actual = await importOriginal<typeof import('../../shared/api/inboxApi')>()
  return { ...actual, getInbox: vi.fn(), markInboxRead: vi.fn(), markInboxUnread: vi.fn() }
})

const baseRecords: InboxItem[] = [
  {
    id: '3',
    category: 'discipline',
    caseId: 'case-1',
    eventStatus: 'PENDING',
    relatedDeferredIds: ['case-old'],
    discipline: {
      studentName: '张三',
      studentNumber: '20230001',
      className: '计科2301',
      tier: '警告',
      groupName: '旷课',
      dueAt: '2026-12-26T10:00:00Z',
      caseStatus: 'PENDING',
    },
    body: '学生 张三，20230001，计科2301 待核对档位：警告。处理截止：2026-12-26 18:00（北京时间）。该学生另有已延迟事项。',
    read: false,
    createdAt: '2026-11-22T03:00:00Z',
  },
  {
    id: '2',
    category: 'organization',
    body: '部门与角色已更新，即时生效。当前主部门：学习部；学习部（老师）',
    read: false,
    createdAt: '2026-11-22T02:00:00Z',
  },
  {
    id: '1',
    category: 'permission',
    action: 'DISCIPLINE_LEDGER_VIEW',
    body: '个人授权已修改。权限设置：允许；生效时间（北京时间）：2026-11-22 → 2026-11-23。',
    read: false,
    createdAt: '2026-11-22T01:00:00Z',
  },
]

let records: InboxItem[] = []

function response(query: InboxQuery) {
  const visible = records.filter(item => (!query.unread || !item.read) && (!query.category || item.category === query.category))
  return {
    items: visible.slice((query.page - 1) * query.pageSize, query.page * query.pageSize),
    total: visible.length,
    unread: records.filter(item => !item.read).length,
    categoryUnread: {
      discipline: records.filter(item => !item.read && item.category === 'discipline').length,
      permission: records.filter(item => !item.read && item.category === 'permission').length,
      organization: records.filter(item => !item.read && item.category === 'organization').length,
    },
    through: records[0]?.id ?? '0',
    page: query.page,
    pageSize: query.pageSize,
    sort: query.sort,
  }
}

function renderPage(initialEntry = '/notifications') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity }, mutations: { retry: false } } })
  const view = render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <InboxPage recipientName="张老师" />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { client, ...view }
}

const query = (patch: Partial<InboxQuery>) => expect.objectContaining({ page: 1, unread: false, category: '', from: '', to: '', sort: 'newest', ...patch })

describe('InboxPage', () => {
  beforeEach(() => {
    records = baseRecords.map(item => ({ ...item }))
    vi.mocked(getInbox).mockReset()
    vi.mocked(markInboxRead).mockReset()
    vi.mocked(markInboxUnread).mockReset()
    vi.mocked(markInboxRead).mockResolvedValue({ ok: true, changed: 1 })
    vi.mocked(markInboxUnread).mockResolvedValue({ ok: true, changed: 1 })
  })

  it('renders retryable load failure and recovers with differentiated full cards', async () => {
    vi.mocked(getInbox)
      .mockRejectedValueOnce(new Error('offline'))
      .mockImplementation(filters => Promise.resolve(response(filters)))

    renderPage()

    expect(await screen.findByText('读取消息失败')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: /重\s*试/ }))

    expect(await screen.findByRole('button', { name: '处分待核对 · 张三 · 计科2301' })).toBeVisible()
    expect(screen.getByRole('button', { name: '部门与角色变更' })).toBeVisible()
    expect(screen.getByRole('button', { name: '学期违纪台账查看 · 个人授权已修改' })).toBeVisible()
    // 完整展示授权变更字段，不再只截取第一段
    expect(screen.getByText(/权限设置：允许；生效时间（北京时间）：2026-11-22 → 2026-11-23/)).toBeVisible()
    expect(screen.getByText('共 3 条')).toBeVisible()
  })

  it('filters immediately with category tabs, unread toggle, and sort without a search submit button', async () => {
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))

    renderPage()
    await screen.findByRole('button', { name: '部门与角色变更' })
    expect(getInbox).toHaveBeenCalledWith(query({}))

    fireEvent.click(screen.getByRole('switch', { name: '仅看未读' }))
    await waitFor(() => expect(getInbox).toHaveBeenCalledWith(query({ unread: true })))

    fireEvent.click(screen.getByRole('tab', { name: /个人授权/ }))
    await waitFor(() => expect(getInbox).toHaveBeenCalledWith(query({ unread: true, category: 'permission' })))
    expect(screen.queryByRole('button', { name: '部门与角色变更' })).not.toBeInTheDocument()

    fireEvent.mouseDown(screen.getByRole('combobox', { name: '消息排序' }))
    fireEvent.click(await screen.findByText('未读优先', { selector: '.ant-select-item-option-content' }))
    await waitFor(() => expect(getInbox).toHaveBeenCalledWith(query({ unread: true, category: 'permission', sort: 'unread-first' })))
  })

  it('keeps manual confirmation: opening detail never auto-marks read and supports manual read/unread toggle', async () => {
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))
    vi.mocked(markInboxRead).mockImplementation(async ({ id }) => {
      records.forEach(item => { if (item.id === id) item.read = true })
      return { ok: true, changed: 1 }
    })
    vi.mocked(markInboxUnread).mockImplementation(async ({ id }) => {
      records.forEach(item => { if (item.id === id) item.read = false })
      return { ok: true, changed: 1 }
    })

    renderPage()
    await screen.findByRole('button', { name: '处分待核对 · 张三 · 计科2301' })

    expect(screen.queryByRole('region', { name: '消息详情' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '处分待核对 · 张三 · 计科2301' }))
    const detail = await screen.findByRole('region', { name: '消息详情' })
    expect(markInboxRead).not.toHaveBeenCalled()
    expect(detail).toHaveTextContent('张三 · 20230001')
    expect(detail).toHaveTextContent('计科2301')
    expect(within(detail).getByRole('link', { name: /前往核对处理/ })).toBeVisible()
    expect(within(detail).getByRole('link', { name: /查看已延迟事项/ })).toBeVisible()

    fireEvent.click(within(detail).getByRole('button', { name: '标为已读' }))
    await waitFor(() => expect(markInboxRead).toHaveBeenCalledWith({ id: '3' }, expect.anything()))
    await waitFor(() => expect(within(detail).getByRole('button', { name: '标为未读' })).toBeVisible())

    fireEvent.click(within(detail).getByRole('button', { name: '标为未读' }))
    await waitFor(() => expect(markInboxUnread).toHaveBeenCalledWith({ id: '3' }, expect.anything()))
    await waitFor(() => expect(within(detail).getByRole('button', { name: '标为已读' })).toBeVisible())
  })

  it('keeps unread items visible when marking read fails, then succeeds on retry', async () => {
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))
    vi.mocked(markInboxRead)
      .mockRejectedValueOnce(new Error('failed'))
      .mockImplementation(async ({ id }) => {
        records.forEach(item => { if (item.id === id) item.read = true })
        return { ok: true, changed: 1 }
      })

    renderPage()
    await screen.findByRole('button', { name: '部门与角色变更' })
    const buttons = screen.getAllByRole('button', { name: '标为已读' })
    expect(buttons).toHaveLength(3)

    fireEvent.click(buttons[0])
    expect(await screen.findByText('更新失败，请重试')).toBeVisible()
    expect(screen.getAllByRole('button', { name: '标为已读' })).toHaveLength(3)

    fireEvent.click(screen.getAllByRole('button', { name: '标为已读' })[0])
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('已将 1 条消息标为已读'))
    expect(screen.getAllByRole('button', { name: '标为已读' })).toHaveLength(2)
  })

  it('batch marks selected items read and unread directly without blocking confirm modals', async () => {
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))
    vi.mocked(markInboxRead).mockImplementation(async ({ ids }) => {
      records.forEach(item => { if (ids?.includes(item.id)) item.read = true })
      return { ok: true, changed: ids?.length ?? 0 }
    })
    vi.mocked(markInboxUnread).mockImplementation(async ({ ids }) => {
      records.forEach(item => { if (ids?.includes(item.id)) item.read = false })
      return { ok: true, changed: ids?.length ?? 0 }
    })

    renderPage()
    await screen.findByRole('button', { name: '部门与角色变更' })

    fireEvent.click(screen.getByRole('checkbox', { name: '全选当前页消息' }))
    expect(screen.getByText(/已选择/)).toHaveTextContent('已选择 3 条消息')

    const batchBar = document.querySelector('.inbox-list-bar--batch') as HTMLElement
    fireEvent.click(within(batchBar).getByRole('button', { name: '标为已读' }))
    await waitFor(() => expect(markInboxRead).toHaveBeenCalledWith({ ids: ['3', '2', '1'] }, expect.anything()))
    expect(await screen.findByText('已将选中的 3 条消息标为已读')).toBeVisible()

    fireEvent.click(screen.getByRole('checkbox', { name: '全选当前页消息' }))
    const batchBarAfter = document.querySelector('.inbox-list-bar--batch') as HTMLElement
    fireEvent.click(within(batchBarAfter).getByRole('button', { name: '标为未读' }))
    await waitFor(() => expect(markInboxUnread).toHaveBeenCalledWith({ ids: ['3', '2', '1'] }, expect.anything()))
    expect(await screen.findByText('已将选中的 3 条消息标为未读')).toBeVisible()
  })

  it('freezes the unread count and submit boundary while mark-all Popconfirm is open', async () => {
    let request = 0
    const arrived: InboxItem = { id: '4', category: 'permission', body: '新到的授权变更', read: false, createdAt: '2026-11-22T04:00:00Z' }
    vi.mocked(getInbox).mockImplementation(filters => {
      const base = response(filters)
      if (request++ === 0) return Promise.resolve(base)
      return Promise.resolve({
        ...base,
        items: [arrived, ...base.items],
        total: base.total + 1,
        unread: base.unread + 1,
        through: arrived.id,
      })
    })
    vi.mocked(markInboxRead).mockResolvedValue({ ok: true, changed: 3 })

    const { client } = renderPage()
    await screen.findByRole('button', { name: '部门与角色变更' })

    fireEvent.click(screen.getByRole('button', { name: '全部标为已读' }))
    expect(await screen.findByText(/覆盖本人全部 3 条未读消息/)).toBeInTheDocument()

    await act(async () => { await client.refetchQueries({ queryKey: ['inbox'] }) })
    expect(await screen.findByText('新到的授权变更')).toBeVisible()
    expect(document.querySelector('.inbox-heading-count')).toHaveTextContent('未读 4 条')
    expect(screen.getByText(/覆盖本人全部 3 条未读消息/)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '确认标为已读' }))
    await waitFor(() => expect(markInboxRead).toHaveBeenCalledWith({ id: '3', all: true }, expect.anything()))
    expect(markInboxRead).not.toHaveBeenCalledWith({ id: '4', all: true }, expect.anything())
  })

  it('opens focused notification from URL query parameter ?id= without auto-reading', async () => {
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))
    renderPage('/notifications?id=1')

    const detail = await screen.findByRole('region', { name: '消息详情' })
    expect(detail).toHaveTextContent('学期违纪台账查看 · 个人授权已修改')
    expect(detail).toHaveTextContent('2026-11-22')
    expect(detail).toHaveTextContent('2026-11-23')
    expect(markInboxRead).not.toHaveBeenCalled()
  })

  it('closes detail on Escape and restores focus to opener', async () => {
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))
    renderPage()
    const trigger = await screen.findByRole('button', { name: '部门与角色变更' })

    fireEvent.click(trigger)
    expect(await screen.findByRole('region', { name: '消息详情' })).toHaveTextContent('部门与角色已更新')

    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('region', { name: '消息详情' })).not.toBeInTheDocument())
    await waitFor(() => expect(document.activeElement).toBe(trigger))
  })

  it('returns to last valid page when reading the last unread item on page 2', async () => {
    const many: InboxItem[] = Array.from({ length: 21 }, (_, index) => ({
      id: String(21 - index),
      category: 'organization',
      body: `部门变更 ${21 - index}`,
      read: false,
      createdAt: '2026-11-22T02:00:00Z',
    }))
    const list = (filters: InboxQuery) => {
      const visible = many.filter(item => !filters.unread || !item.read)
      return {
        items: visible.slice((filters.page - 1) * filters.pageSize, filters.page * filters.pageSize),
        total: visible.length,
        unread: many.filter(item => !item.read).length,
        through: '21',
        page: filters.page,
        pageSize: filters.pageSize,
        sort: filters.sort,
      }
    }
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(list(filters)))
    vi.mocked(markInboxRead).mockImplementation(async ({ id }) => {
      const target = many.find(item => item.id === id)
      if (target) target.read = true
      return { ok: true, changed: 1 }
    })

    renderPage()
    await screen.findByText('部门变更 21')
    fireEvent.click(screen.getByRole('switch', { name: '仅看未读' }))
    await waitFor(() => expect(getInbox).toHaveBeenCalledWith(query({ unread: true })))

    fireEvent.click(await screen.findByTitle('2'))
    await waitFor(() => expect(getInbox).toHaveBeenCalledWith(query({ page: 2, unread: true })))
    await screen.findByText('部门变更 1')

    fireEvent.click(screen.getAllByRole('button', { name: '标为已读' })[0])
    await waitFor(() => expect(getInbox).toHaveBeenCalledWith(query({ page: 1, unread: true })))
  })

  it('shows loading placeholders and filtered empty states with one-click reset', async () => {
    vi.mocked(getInbox).mockImplementation(() => new Promise(() => {}))
    const { unmount } = renderPage()
    expect(screen.getByText('未读数加载中…')).toBeVisible()
    expect(screen.queryByText('未读 0 条')).not.toBeInTheDocument()
    unmount()

    vi.mocked(getInbox).mockImplementation(filters => {
      const payload = response(filters)
      return Promise.resolve({ ...payload, items: filters.unread ? [] : payload.items, total: filters.unread ? 0 : payload.total })
    })
    renderPage()
    await screen.findByRole('button', { name: '部门与角色变更' })

    fireEvent.click(screen.getByRole('switch', { name: '仅看未读' }))
    expect(await screen.findByText('当前仅看未读，关闭「仅看未读」可查看已读记录。')).toBeVisible()

    fireEvent.click(screen.getByRole('button', { name: '查看全部消息' }))
    await waitFor(() => expect(getInbox).toHaveBeenCalledWith(query({ unread: false })))
  })
})
