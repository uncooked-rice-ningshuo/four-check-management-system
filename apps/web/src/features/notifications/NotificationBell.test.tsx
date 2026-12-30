import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { InboxItem } from '../../shared/api/inboxApi'
import { useInboxBell, useMarkInboxRead } from './useInbox'
import { NotificationBell } from './NotificationBell'

vi.mock('./useInbox', () => ({ useInboxBell: vi.fn(), useMarkInboxRead: vi.fn() }))

const readItem: InboxItem = {
  id: '1',
  category: 'permission',
  action: 'INSPECTION_VIEW',
  body: '个人授权已修改。规则状态：启用。',
  createdAt: '2026-11-22T01:00:00Z',
  read: true,
}

const unreadItem: InboxItem = {
  id: '2',
  category: 'discipline',
  caseId: 'case-1',
  eventStatus: 'PENDING',
  discipline: {
    studentName: '张三',
    studentNumber: '20230001',
    className: '计科2301',
    tier: '警告',
    dueAt: '2026-11-25T10:00:00Z',
  },
  body: '学生 张三，20230001，计科2301 待核对档位：警告。',
  createdAt: '2026-11-22T02:00:00Z',
  read: false,
}

const page = (items: InboxItem[], unread: number) => ({
  items,
  unread,
  through: '2',
  total: items.length,
  page: 1,
  pageSize: 8,
  sort: 'newest' as const,
})

const allPage = page([unreadItem, readItem], 3)
const unreadPage = page([unreadItem], 3)

function LocationEcho() {
  const location = useLocation()
  return (
    <>
      <div data-testid="location-echo">{location.pathname}{location.search}</div>
      <div data-testid="location-state">{JSON.stringify(location.state ?? null)}</div>
    </>
  )
}

function renderBell() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/']}>
        <NotificationBell />
        <Routes>
          <Route path="*" element={<LocationEcho />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('NotificationBell', () => {
  const mutateAsync = vi.fn()

  beforeEach(() => {
    mutateAsync.mockReset()
    mutateAsync.mockResolvedValue({ ok: true, changed: 1 })
    vi.mocked(useInboxBell).mockImplementation((unread = false) => ({
      data: unread ? unreadPage : allPage,
      isError: false,
      isPending: false,
      refetch: vi.fn(),
    }) as never)
    vi.mocked(useMarkInboxRead).mockReturnValue({
      mutateAsync,
      isPending: false,
    } as never)
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('exposes unread count and opens on click rather than accidental hover', async () => {
    const { container } = renderBell()
    const trigger = screen.getByRole('button', { name: '消息中心，未读 3' })
    expect(trigger).toHaveAttribute('aria-expanded', 'false')

    // 悬停不应误触弹出
    fireEvent.mouseEnter(container.querySelector('.bell-root')!)
    await new Promise(resolve => setTimeout(resolve, 160))
    expect(screen.queryByRole('dialog', { name: '近期消息' })).not.toBeInTheDocument()

    // 点击打开
    fireEvent.click(trigger)
    const panel = await screen.findByRole('dialog', { name: '近期消息' })
    expect(panel).toHaveTextContent('处分待核对 · 张三 · 计科2301')
    expect(within(panel).getByRole('link', { name: /进入消息中心/ })).toBeVisible()
    expect(mutateAsync).not.toHaveBeenCalled()

    // 再次点击关闭
    fireEvent.click(trigger)
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '近期消息' })).not.toBeInTheDocument())
  })

  it('closes on Escape and restores focus to trigger', async () => {
    renderBell()
    const trigger = screen.getByRole('button', { name: '消息中心，未读 3' })
    fireEvent.click(trigger)
    await screen.findByRole('dialog', { name: '近期消息' })
    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '近期消息' })).not.toBeInTheDocument())
    expect(trigger).toHaveFocus()
  })

  it('navigates to /notifications?id=... without writing message payload into browser history state', async () => {
    renderBell()
    fireEvent.click(screen.getByRole('button', { name: '消息中心，未读 3' }))
    const panel = await screen.findByRole('dialog', { name: '近期消息' })

    fireEvent.click(within(panel).getByText('处分待核对 · 张三 · 计科2301'))
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '近期消息' })).not.toBeInTheDocument())
    expect(screen.getByTestId('location-echo')).toHaveTextContent('/notifications?id=2')
    expect(screen.getByTestId('location-state')).toHaveTextContent('null')
    expect(mutateAsync).not.toHaveBeenCalled()
  })

  it('shows failure feedback and retries single-item mark-read inside bell panel', async () => {
    mutateAsync
      .mockRejectedValueOnce(new Error('network'))
      .mockResolvedValueOnce({ ok: true, changed: 1 })
    renderBell()
    fireEvent.click(screen.getByRole('button', { name: '消息中心，未读 3' }))
    const panel = await screen.findByRole('dialog', { name: '近期消息' })

    fireEvent.click(within(panel).getByRole('button', { name: '将「处分待核对 · 张三 · 计科2301」标为已读' }))
    const alert = await within(panel).findByRole('alert')
    expect(alert).toHaveTextContent('标为已读失败')

    fireEvent.click(within(alert).getByRole('button', { name: /重\s*试/ }))
    await waitFor(() => expect(mutateAsync).toHaveBeenCalledTimes(2))
    expect(mutateAsync).toHaveBeenLastCalledWith({ id: '2' })
    await waitFor(() => expect(within(panel).queryByRole('alert')).not.toBeInTheDocument())
  })

  it('preserves frozen boundary when read-all fails and is retried after newer notifications arrive', async () => {
    let currentAll = allPage
    vi.mocked(useInboxBell).mockImplementation((unread = false) => ({
      data: unread ? unreadPage : currentAll,
      isError: false,
      isPending: false,
      refetch: vi.fn(),
    }) as never)
    mutateAsync
      .mockRejectedValueOnce(new Error('network'))
      .mockResolvedValueOnce({ ok: true, changed: 3 })

    const { rerender } = renderBell()
    fireEvent.click(screen.getByRole('button', { name: '消息中心，未读 3' }))
    const panel = await screen.findByRole('dialog', { name: '近期消息' })

    fireEvent.click(within(panel).getByRole('button', { name: '全部标为已读' }))
    fireEvent.click(await screen.findByRole('button', { name: /确\s*认/ }))

    const alert = await within(panel).findByRole('alert')
    expect(alert).toHaveTextContent('全部标为已读失败')
    expect(mutateAsync).toHaveBeenCalledWith({ id: '2', all: true })

    // 确认失败后轮询到达新消息 id=99，重试必须继续使用冻结边界 id=2，绝不误标新消息。
    currentAll = {
      ...allPage,
      through: '99',
      unread: 4,
      items: [{ ...unreadItem, id: '99' }, ...allPage.items],
    }
    rerender(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter initialEntries={['/']}>
          <NotificationBell />
          <Routes>
            <Route path="*" element={<LocationEcho />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )

    fireEvent.click(within(panel).getByRole('button', { name: /重\s*试/ }))
    await waitFor(() => expect(mutateAsync).toHaveBeenCalledTimes(2))
    expect(mutateAsync).toHaveBeenLastCalledWith({ id: '2', all: true })
    expect(mutateAsync).not.toHaveBeenCalledWith({ id: '99', all: true })
  })

  it('allows manually marking a single unread item read from the bell panel', async () => {
    renderBell()
    fireEvent.click(screen.getByRole('button', { name: '消息中心，未读 3' }))
    const panel = await screen.findByRole('dialog', { name: '近期消息' })

    fireEvent.click(within(panel).getByRole('button', { name: '将「处分待核对 · 张三 · 计科2301」标为已读' }))
    await waitFor(() => expect(mutateAsync).toHaveBeenCalledWith({ id: '2' }))
    // 点击快捷已读按钮不跳转页面
    expect(screen.getByTestId('location-echo')).toHaveTextContent('/')
  })

  it('switches tabs using server unread filter and supports keyboard arrows', async () => {
    renderBell()
    fireEvent.click(screen.getByRole('button', { name: '消息中心，未读 3' }))
    const panel = await screen.findByRole('dialog', { name: '近期消息' })

    const all = within(panel).getByRole('tab', { name: /全部/ })
    const unread = within(panel).getByRole('tab', { name: /未读/ })
    expect(all).toHaveAttribute('aria-selected', 'true')
    expect(within(panel).getByText(/规则状态：启用/)).toBeInTheDocument()

    all.focus()
    fireEvent.keyDown(all, { key: 'ArrowRight' })
    expect(unread).toHaveAttribute('aria-selected', 'true')
    expect(unread).toHaveFocus()
    expect(useInboxBell).toHaveBeenCalledWith(true, true)
    expect(within(panel).queryByText(/规则状态：启用/)).not.toBeInTheDocument()

    fireEvent.keyDown(unread, { key: 'ArrowLeft' })
    expect(all).toHaveAttribute('aria-selected', 'true')
  })

  it('disables unread bucket polling while bell panel is closed or on the all tab', async () => {
    vi.mocked(useInboxBell).mockClear()
    renderBell()
    expect(useInboxBell).toHaveBeenCalledWith(false)
    expect(useInboxBell).toHaveBeenCalledWith(true, false)
    expect(useInboxBell).not.toHaveBeenCalledWith(true, true)

    fireEvent.click(screen.getByRole('button', { name: '消息中心，未读 3' }))
    const panel = await screen.findByRole('dialog', { name: '近期消息' })
    expect(useInboxBell).not.toHaveBeenCalledWith(true, true)

    fireEvent.click(within(panel).getByRole('tab', { name: /未读/ }))
    expect(useInboxBell).toHaveBeenCalledWith(true, true)
  })

  it('shows correct empty state for each tab', async () => {
    vi.mocked(useInboxBell).mockImplementation(() => ({
      data: page([], 0),
      isError: false,
      isPending: false,
      refetch: vi.fn(),
    }) as never)
    renderBell()
    fireEvent.click(screen.getByRole('button', { name: '消息中心，未读 0' }))
    const panel = await screen.findByRole('dialog', { name: '近期消息' })
    expect(within(panel).getByText('暂无消息')).toBeInTheDocument()
    fireEvent.click(within(panel).getByRole('tab', { name: /未读/ }))
    expect(within(panel).getByText('暂无未读消息')).toBeInTheDocument()
  })
})
