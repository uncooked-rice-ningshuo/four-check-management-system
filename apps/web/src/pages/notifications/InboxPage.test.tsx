import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useNavigate } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../shared/api/httpClient'
import {
  getInbox,
  getInboxItem,
  markInboxRead,
  markInboxUnread,
  type InboxItem,
  type InboxQuery,
} from '../../shared/api/inboxApi'
import { InboxPage } from './InboxPage'

vi.mock('../../shared/api/inboxApi', async importOriginal => {
  const actual = await importOriginal<typeof import('../../shared/api/inboxApi')>()
  return { ...actual, getInbox: vi.fn(), getInboxItem: vi.fn(), markInboxRead: vi.fn(), markInboxUnread: vi.fn() }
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
    items: visible.slice((query.page - 1) * query.pageSize, query.page * query.pageSize).map(item => ({ ...item })),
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

function renderPage(initialEntry: string | { pathname: string; search?: string; state?: unknown } = '/notifications') {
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
    vi.mocked(getInboxItem).mockReset()
    vi.mocked(markInboxRead).mockReset()
    vi.mocked(markInboxUnread).mockReset()
    vi.mocked(getInboxItem).mockImplementation(async id => {
      const found = records.find(item => item.id === id)
      if (!found) throw new ApiError(404, 'NOT_FOUND', '消息不存在')
      return found
    })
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
    expect(await within(detail).findByText('学期违纪台账查看 · 个人授权已修改')).toBeVisible()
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

  it('never renders stale browser history state when current account cannot fetch the message', async () => {
    vi.mocked(getInbox).mockResolvedValue({
      items: [],
      total: 0,
      unread: 0,
      through: '0',
      page: 1,
      pageSize: 20,
      sort: 'newest',
    })
    vi.mocked(getInboxItem).mockRejectedValueOnce(new ApiError(404, 'NOT_FOUND', '消息不存在'))

    renderPage({
      pathname: '/notifications',
      search: '?id=999',
      state: {
        focusId: '999',
        focusItem: {
          id: '999',
          category: 'discipline',
          body: '上一个账号的私密处分正文',
          createdAt: '2026-11-22T03:00:00Z',
          read: false,
        },
      },
    })

    const detail = await screen.findByRole('region', { name: '消息详情' })
    expect(await within(detail).findByText('该消息不存在或当前账号无权查看')).toBeVisible()
    expect(detail).not.toHaveTextContent('上一个账号的私密处分正文')
    expect(getInboxItem).toHaveBeenCalledWith('999')
  })

  it('switches detail immediately from list item A to bell item B, supports off-page B and browser back', async () => {
    const offPageItem: InboxItem = {
      id: '88',
      category: 'organization',
      body: '跨页直达的组织通知',
      read: false,
      createdAt: '2026-11-20T01:00:00Z',
    }
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))
    vi.mocked(getInboxItem).mockImplementation(async id => {
      if (id === '88') return offPageItem
      const found = records.find(item => item.id === id)
      if (!found) throw new ApiError(404, 'NOT_FOUND', '消息不存在')
      return found
    })

    function NavigationHarness() {
      const navigate = useNavigate()
      return (
        <>
          <button type="button" onClick={() => navigate('/notifications?id=1')}>模拟铃铛点B</button>
          <button type="button" onClick={() => navigate('/notifications?id=88')}>模拟铃铛点跨页C</button>
          <button type="button" onClick={() => navigate(-1)}>模拟浏览器后退</button>
          <InboxPage recipientName="张老师" />
        </>
      )
    }

    const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity }, mutations: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={['/notifications']}>
          <NavigationHarness />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    fireEvent.click(await screen.findByRole('button', { name: '部门与角色变更' }))
    const detail = await screen.findByRole('region', { name: '消息详情' })
    expect(detail).toHaveTextContent('部门与角色变更')

    // 列表打开 A 后从铃铛点击 B：详情立即切换到 B，不停留在 A。
    fireEvent.click(screen.getByRole('button', { name: '模拟铃铛点B' }))
    await waitFor(() => expect(detail).toHaveTextContent('学期违纪台账查看 · 个人授权已修改'))
    expect(detail).not.toHaveTextContent('部门与角色已更新')

    // 铃铛点击不在当前页的 C：通过单条鉴权接口加载。
    fireEvent.click(screen.getByRole('button', { name: '模拟铃铛点跨页C' }))
    await waitFor(() => expect(detail).toHaveTextContent('跨页直达的组织通知'))
    expect(getInboxItem).toHaveBeenCalledWith('88')

    // 浏览器后退回到 B，再后退回到 A。
    fireEvent.click(screen.getByRole('button', { name: '模拟浏览器后退' }))
    await waitFor(() => expect(detail).toHaveTextContent('学期违纪台账查看 · 个人授权已修改'))
    fireEvent.click(screen.getByRole('button', { name: '模拟浏览器后退' }))
    await waitFor(() => expect(detail).toHaveTextContent('部门与角色变更'))
  })

  it('uses current caseStatus and permissions for transitioned discipline notifications', async () => {
    records = [
      {
        id: '31',
        category: 'discipline',
        caseId: 'case-void',
        eventStatus: 'PENDING',
        relatedDeferredIds: ['case-old'],
        discipline: {
          studentName: '李四',
          studentNumber: '20230002',
          className: '计科2302',
          tier: '警告',
          dueAt: '2026-12-30T10:00:00Z',
          caseStatus: 'VOID',
          voidReason: '处分规则更新',
          canProcess: true,
          canViewReview: true,
          canViewArchive: false,
        },
        body: '待核对档位：警告。处理截止：2026-12-30 18:00（北京时间）。',
        read: false,
        createdAt: '2026-11-22T03:00:00Z',
      },
      {
        id: '32',
        category: 'discipline',
        caseId: 'case-approved',
        eventStatus: 'PENDING',
        discipline: {
          studentName: '王五',
          studentNumber: '20230003',
          className: '计科2302',
          tier: '严重警告',
          dueAt: '2026-12-30T10:00:00Z',
          caseStatus: 'APPROVED',
          canProcess: false,
          canViewReview: true,
          canViewArchive: true,
        },
        body: '待核对档位：严重警告。处理截止：2026-12-30 18:00（北京时间）。',
        read: false,
        createdAt: '2026-11-22T02:00:00Z',
      },
      {
        id: '33',
        category: 'discipline',
        caseId: 'case-deferred',
        eventStatus: 'PENDING',
        discipline: {
          studentName: '赵六',
          studentNumber: '20230004',
          className: '计科2302',
          tier: '通报批评',
          dueAt: '2026-12-30T10:00:00Z',
          caseStatus: 'DEFERRED',
          delayReason: '等待核实材料',
          canProcess: true,
          canViewReview: true,
          canViewArchive: false,
        },
        body: '待核对档位：通报批评。处理截止：2026-12-30 18:00（北京时间）。',
        read: false,
        createdAt: '2026-11-22T01:00:00Z',
      },
    ]
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))

    renderPage()

    // 1) 待核对转已作废：显示“该事项已作废，无需处理”，移除倒计时，不提供前往核对处理或无权归档入口。
    fireEvent.click(await screen.findByRole('button', { name: '处分已作废 · 李四 · 计科2302' }))
    const detail = await screen.findByRole('region', { name: '消息详情' })
    expect(detail).toHaveTextContent('该事项已作废，无需处理')
    expect(detail).toHaveTextContent('处分规则更新')
    expect(detail).not.toHaveTextContent('处理截止（北京时间）')
    expect(within(detail).queryByRole('link', { name: /前往核对处理/ })).not.toBeInTheDocument()
    expect(within(detail).queryByRole('link', { name: /查看归档记录/ })).not.toBeInTheDocument()

    // 2) 待核对转已确认且有归档查看权：保留原事件说明，提供处分归档入口，无倒计时。
    fireEvent.click(screen.getByRole('button', { name: '处分已确认 · 王五 · 计科2302' }))
    await waitFor(() => expect(detail).toHaveTextContent('王五 · 20230003'))
    expect(detail).toHaveTextContent('已确认归档')
    expect(detail).not.toHaveTextContent('处理截止（北京时间）')
    expect(within(detail).getByRole('link', { name: /查看处分归档/ })).toBeVisible()

    // 3) 待核对转已延迟：显示延迟原因和延迟事项入口，无倒计时。
    fireEvent.click(screen.getByRole('button', { name: '处分已延迟 · 赵六 · 计科2302' }))
    await waitFor(() => expect(detail).toHaveTextContent('等待核实材料'))
    expect(within(detail).getByRole('link', { name: /查看延迟事项/ })).toBeVisible()
  })

  it('keeps batch unread count and submitted IDs aligned with current page when polling pushes an item off-page', async () => {
    const initial: InboxItem[] = [
      { id: '10', category: 'organization', body: '已读首条', read: true, createdAt: '2026-11-22T03:00:00Z' },
      { id: '9', category: 'organization', body: '已读末条', read: true, createdAt: '2026-11-22T01:00:00Z' },
    ]
    const polled: InboxItem[] = [
      { id: '11', category: 'organization', body: '轮询新到达', read: false, createdAt: '2026-11-22T04:00:00Z' },
      { id: '10', category: 'organization', body: '已读首条', read: true, createdAt: '2026-11-22T03:00:00Z' },
    ]
    let pollStep = 0
    vi.mocked(getInbox).mockImplementation(async filters => {
      const list = pollStep++ === 0 ? initial : polled
      return {
        items: list,
        total: 3,
        unread: list.filter(i => !i.read).length,
        through: list[0].id,
        page: filters.page,
        pageSize: filters.pageSize,
        sort: filters.sort,
      }
    })
    vi.mocked(markInboxUnread).mockResolvedValue({ ok: true, changed: 1 })

    const { client } = renderPage()
    await screen.findByText('已读末条')

    fireEvent.click(screen.getByRole('checkbox', { name: '全选当前页消息' }))
    expect(screen.getByText(/已选择/)).toHaveTextContent('已选择 2 条消息')

    // 轮询到达新消息，将 id=9 挤出当前页。
    await act(async () => { await client.refetchQueries({ queryKey: ['inbox'] }) })
    await screen.findByText('轮询新到达')
    expect(screen.getByText(/已选择/)).toHaveTextContent('已选择 1 条消息')

    const batchBar = document.querySelector('.inbox-list-bar--batch') as HTMLElement
    fireEvent.click(within(batchBar).getByRole('button', { name: '标为未读' }))
    await waitFor(() => expect(markInboxUnread).toHaveBeenCalledWith({ ids: ['10'] }, expect.anything()))
    expect(markInboxUnread).not.toHaveBeenCalledWith({ ids: ['10', '9'] }, expect.anything())
  })

  it('keeps detail mounted without flashing or extra detail request when marking read in unread-only mode', async () => {
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))
    vi.mocked(markInboxRead).mockImplementation(async ({ id }) => {
      records.forEach(item => { if (item.id === id) item.read = true })
      return { ok: true, changed: 1 }
    })

    renderPage()
    await screen.findByRole('button', { name: '部门与角色变更' })

    fireEvent.click(screen.getByRole('switch', { name: '仅看未读' }))
    await waitFor(() => expect(getInbox).toHaveBeenCalledWith(query({ unread: true })))

    fireEvent.click(await screen.findByRole('button', { name: '部门与角色变更' }))
    const detail = await screen.findByRole('region', { name: '消息详情' })
    expect(getInboxItem).not.toHaveBeenCalled()

    fireEvent.click(within(detail).getByRole('button', { name: '标为已读' }))
    await waitFor(() => expect(within(detail).getByRole('button', { name: '标为未读' })).toBeVisible())
    expect(screen.queryByText('正在加载消息详情…')).not.toBeInTheDocument()
    expect(getInboxItem).not.toHaveBeenCalled()

    // 关闭详情后缓存立即回收，避免 5 秒内重新打开同一条消息时复用旧状态/旧权限。
    fireEvent.click(within(detail).getByRole('button', { name: '关闭详情' }))
    await waitFor(() => expect(screen.queryByRole('region', { name: '消息详情' })).not.toBeInTheDocument())
  })

  it('uses result.changed for mark-all notice including 0-change idempotent response', async () => {
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))
    vi.mocked(markInboxRead).mockResolvedValueOnce({ ok: true, changed: 0 })

    renderPage()
    await screen.findByRole('button', { name: '部门与角色变更' })

    fireEvent.click(screen.getByRole('button', { name: '全部标为已读' }))
    await screen.findByText(/覆盖本人全部 3 条未读消息/)
    fireEvent.click(screen.getByRole('button', { name: '确认标为已读' }))
    expect(await screen.findByText('所选边界内均已为已读状态')).toBeVisible()
  })

  it('reports already-in-target-state notice when batch mark-read or mark-unread returns changed 0', async () => {
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))
    vi.mocked(markInboxRead).mockResolvedValue({ ok: true, changed: 0 })
    vi.mocked(markInboxUnread).mockResolvedValue({ ok: true, changed: 0 })

    renderPage()
    await screen.findByRole('button', { name: '部门与角色变更' })

    fireEvent.click(screen.getByRole('checkbox', { name: '全选当前页消息' }))
    const batchBar = document.querySelector('.inbox-list-bar--batch') as HTMLElement
    fireEvent.click(within(batchBar).getByRole('button', { name: '标为已读' }))
    expect(await screen.findByText('所选消息均已为已读状态')).toBeVisible()

    records = baseRecords.map(item => ({ ...item, read: true }))
    fireEvent.click(screen.getByRole('button', { name: '刷新列表' }))
    await waitFor(() => expect(screen.getAllByRole('button', { name: '标为未读' })).toHaveLength(3))

    fireEvent.click(screen.getByRole('checkbox', { name: '全选当前页消息' }))
    const batchBarUnread = document.querySelector('.inbox-list-bar--batch') as HTMLElement
    fireEvent.click(within(batchBarUnread).getByRole('button', { name: '标为未读' }))
    expect(await screen.findByText('所选消息均已为未读状态')).toBeVisible()
  })

  it('treats invalid URL ?id= and 400 detail responses as not-found without retryable service error', async () => {
    vi.mocked(getInbox).mockImplementation(filters => Promise.resolve(response(filters)))

    const { unmount } = renderPage('/notifications?id=abc')
    const detail = await screen.findByRole('region', { name: '消息详情' })
    expect(within(detail).getByText('该消息不存在或当前账号无权查看')).toBeVisible()
    expect(within(detail).queryByRole('button', { name: /重\s*试/ })).not.toBeInTheDocument()
    expect(getInboxItem).not.toHaveBeenCalled()
    unmount()

    vi.mocked(getInboxItem).mockRejectedValueOnce(new ApiError(400, 'INVALID_REQUEST', '消息编号无效'))
    renderPage('/notifications?id=99999999999999999999999')
    const overflowDetail = await screen.findByRole('region', { name: '消息详情' })
    expect(await within(overflowDetail).findByText('该消息不存在或当前账号无权查看')).toBeVisible()
    expect(within(overflowDetail).queryByRole('button', { name: /重\s*试/ })).not.toBeInTheDocument()
  })

  it('uses BigInt comparison for mark-all boundary beyond Number.MAX_SAFE_INTEGER', async () => {
    const bigThrough = '9007199254740992'
    const bigNewer = '9007199254740993'
    records = [
      { id: bigNewer, category: 'organization', body: '边界之后的新消息', read: false, createdAt: '2026-11-22T04:00:00Z' },
      { id: bigThrough, category: 'organization', body: '边界内的旧消息', read: false, createdAt: '2026-11-22T03:00:00Z' },
    ]
    let step = 0
    vi.mocked(getInbox).mockImplementation(async filters => {
      if (step++ === 0) {
        return {
          items: [records[1]],
          total: 1,
          unread: 1,
          through: bigThrough,
          page: filters.page,
          pageSize: filters.pageSize,
          sort: filters.sort,
        }
      }
      return {
        items: records,
        total: 2,
        unread: records.filter(item => !item.read).length,
        through: bigNewer,
        page: filters.page,
        pageSize: filters.pageSize,
        sort: filters.sort,
      }
    })
    vi.mocked(markInboxRead).mockImplementation(async () => {
      records[1] = { ...records[1], read: true }
      return { ok: true, changed: 1 }
    })

    const { client } = renderPage()
    await screen.findByText('边界内的旧消息')
    fireEvent.click(screen.getByRole('button', { name: '全部标为已读' }))
    await screen.findByText(/覆盖本人全部 1 条未读消息/)

    await act(async () => { await client.refetchQueries({ queryKey: ['inbox'] }) })
    await screen.findByText('边界之后的新消息')

    fireEvent.click(screen.getByRole('button', { name: '确认标为已读' }))
    await waitFor(() => expect(markInboxRead).toHaveBeenCalledWith({ id: bigThrough, all: true }, expect.anything()))
    // bigNewer (2^53 + 1) must stay unread while bigThrough (2^53) becomes read.
    await waitFor(() => expect(screen.getAllByRole('button', { name: '标为已读' })).toHaveLength(1))
    expect(screen.getAllByRole('button', { name: '标为未读' })).toHaveLength(1)
  })
})
