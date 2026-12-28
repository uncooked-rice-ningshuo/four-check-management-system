import {
  ApartmentOutlined,
  ArrowLeftOutlined,
  BellOutlined,
  CheckCircleOutlined,
  CheckOutlined,
  ClockCircleOutlined,
  CloseOutlined,
  ExclamationCircleOutlined,
  MailOutlined,
  ReloadOutlined,
  RightOutlined,
  SafetyCertificateOutlined,
  StopOutlined,
} from '@ant-design/icons'
import { Alert, Button, Checkbox, DatePicker, Pagination, Popconfirm, Select, Spin, Switch, Tooltip, Typography } from 'antd'
import dayjs, { type Dayjs } from 'dayjs'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import {
  formatFullTime,
  formatRelativeTime,
  presentNotification,
  type NotificationTone,
} from '../../features/notifications/notificationPresentation'
import { useInbox, useInboxItem, useMarkInboxRead, useMarkInboxUnread } from '../../features/notifications/useInbox'
import { ApiError } from '../../shared/api/httpClient'
import type { InboxItem, InboxSort } from '../../shared/api/inboxApi'
import './InboxPage.css'

const pageSize = 20

interface InboxFilters {
  category: '' | 'discipline' | 'permission' | 'organization'
  from: string
  to: string
  unread: boolean
}

const emptyFilters: InboxFilters = { category: '', from: '', to: '', unread: false }

const sortOptions: { value: InboxSort; label: string }[] = [
  { value: 'newest', label: '最新优先' },
  { value: 'unread-first', label: '未读优先' },
  { value: 'oldest', label: '最早优先' },
  { value: 'read-first', label: '已读优先' },
]

const categoryTabs: { value: InboxFilters['category']; label: string }[] = [
  { value: '', label: '全部' },
  { value: 'discipline', label: '处分事项' },
  { value: 'permission', label: '个人授权' },
  { value: 'organization', label: '组织变更' },
]

// 全部标为已读的提交边界在确认框打开时冻结；轮询期间新到的消息不属于用户确认时看到的未读集合。
interface ReadAllBoundary {
  through: string
  unread: number
}

function toneIcon(category: string, tone: NotificationTone, currentStatus?: string | null, restricted?: boolean) {
  if (category === 'discipline') {
    if (restricted) return <StopOutlined aria-hidden="true" />
    if (currentStatus === 'APPROVED') return <CheckCircleOutlined aria-hidden="true" />
    if (currentStatus === 'DEFERRED') return <ClockCircleOutlined aria-hidden="true" />
    if (currentStatus === 'VOID') return <StopOutlined aria-hidden="true" />
    return <ExclamationCircleOutlined aria-hidden="true" />
  }
  if (category === 'permission') return <SafetyCertificateOutlined aria-hidden="true" />
  if (category === 'organization') return <ApartmentOutlined aria-hidden="true" />
  if (tone === 'warning') return <ExclamationCircleOutlined aria-hidden="true" />
  return <BellOutlined aria-hidden="true" />
}

export function InboxPage({ recipientName }: { recipientName?: string } = {}) {
  const [searchParams, setSearchParams] = useSearchParams()
  // URL ?id= 作为唯一详情真相来源：列表点击、铃铛直达与浏览器后退均按最近一次明确选择同步。
  const activeDetailId = searchParams.get('id')?.trim() || null

  const [page, setPage] = useState(1)
  const [filters, setFilters] = useState<InboxFilters>(emptyFilters)
  const [sort, setSort] = useState<InboxSort>('newest')
  const [selected, setSelected] = useState<string[]>([])
  const [notice, setNotice] = useState('')
  const [confirmBoundary, setConfirmBoundary] = useState<ReadAllBoundary | null>(null)

  const detailRef = useRef<HTMLElement | null>(null)
  const detailOpenerRef = useRef<HTMLElement | null>(null)

  const inbox = useInbox({
    page,
    pageSize,
    unread: filters.unread,
    category: filters.category,
    from: filters.from,
    to: filters.to,
    sort,
  })
  const markRead = useMarkInboxRead()
  const markUnread = useMarkInboxUnread()
  const mutating = markRead.isPending || markUnread.isPending

  const items = useMemo(() => inbox.data?.items ?? [], [inbox.data?.items])
  const unreadTotal = inbox.data?.unread ?? 0
  const categoryUnread = inbox.data?.categoryUnread
  const maxPage = inbox.data ? Math.max(1, Math.ceil(inbox.data.total / pageSize)) : 1
  const currentPage = Math.min(page, maxPage)

  // 仅看未读时读掉末页最后一项会让当前页越界；校正到最后一个有效页并重新取数。
  useEffect(() => {
    if (inbox.data && !inbox.isError && page > maxPage) {
      setPage(maxPage)
    }
  }, [inbox.data, inbox.isError, page, maxPage])

  const isValidDetailId = Boolean(activeDetailId && /^[1-9]\d*$/.test(activeDetailId))
  const detailFromList = useMemo(
    () => (isValidDetailId ? items.find(item => item.id === activeDetailId) ?? null : null),
    [activeDetailId, isValidDetailId, items],
  )
  // 当前页不含目标消息时，按当前会话走服务端鉴权查询，绝不复用浏览器历史对象。
  const remoteDetail = useInboxItem(isValidDetailId ? activeDetailId : null, Boolean(isValidDetailId && !detailFromList))
  const detailItem = detailFromList ?? (isValidDetailId && remoteDetail.data?.id === activeDetailId ? remoteDetail.data : null)
  const detailLoading = Boolean(isValidDetailId && !detailItem && remoteDetail.isPending)
  const detailError = isValidDetailId && !detailItem && remoteDetail.isError ? remoteDetail.error : null
  const detailUnauthorized = Boolean(
    activeDetailId && (
      !isValidDetailId
      || (detailError instanceof ApiError && (detailError.status === 400 || detailError.status === 403 || detailError.status === 404))
    ),
  )
  const detailModel = useMemo(() => (detailItem ? presentNotification(detailItem) : null), [detailItem])

  const resetDetail = useCallback(() => {
    detailOpenerRef.current = null
    if (searchParams.has('id')) {
      const next = new URLSearchParams(searchParams)
      next.delete('id')
      setSearchParams(next, { replace: true })
    }
  }, [searchParams, setSearchParams])

  const closeDetail = useCallback(() => {
    const opener = detailOpenerRef.current
    resetDetail()
    if (opener?.isConnected) opener.focus()
  }, [resetDetail])

  // 手动确认模式：打开详情仅阅读，不自动触发已读写入；写入 URL 以支持铃铛切换与浏览器后退。
  const openDetail = useCallback((item: InboxItem, opener?: HTMLElement | null) => {
    detailOpenerRef.current = opener ?? null
    if (activeDetailId === item.id) {
      detailRef.current?.focus()
      return
    }
    const next = new URLSearchParams(searchParams)
    next.set('id', item.id)
    setSearchParams(next)
  }, [activeDetailId, searchParams, setSearchParams])

  useEffect(() => {
    if (activeDetailId) detailRef.current?.focus()
  }, [activeDetailId, detailItem?.id])

  useEffect(() => {
    if (!activeDetailId || confirmBoundary) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      closeDetail()
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [activeDetailId, confirmBoundary, closeDetail])

  function applyFilters(next: InboxFilters) {
    setFilters(next)
    setPage(1)
    setSelected([])
    setNotice('')
    resetDetail()
  }

  function changeSort(value: InboxSort) {
    setSort(value)
    setPage(1)
    setSelected([])
    setNotice('')
    resetDetail()
  }

  function onDateRangeChange(dates: [Dayjs | null, Dayjs | null] | null) {
    const from = dates?.[0] ? dates[0].format('YYYY-MM-DD') : ''
    const to = dates?.[1] ? dates[1].format('YYYY-MM-DD') : ''
    applyFilters({ ...filters, from, to })
  }

  const hasActiveFilter = Boolean(filters.category || filters.from || filters.to || filters.unread || sort !== 'newest')

  // 批量选择严格限定在当前可见页：轮询把末条挤到下一页后，展示计数、请求 ID 与实际变更记录保持一致。
  const selectedItems = useMemo(() => items.filter(item => selected.includes(item.id)), [items, selected])
  const visibleSelectedIds = useMemo(() => selectedItems.map(item => item.id), [selectedItems])
  const selectedUnreadCount = useMemo(() => selectedItems.filter(item => !item.read).length, [selectedItems])
  const selectedReadCount = useMemo(() => selectedItems.filter(item => item.read).length, [selectedItems])
  const allChecked = items.length > 0 && visibleSelectedIds.length === items.length
  const someChecked = visibleSelectedIds.length > 0 && !allChecked

  function toggleSelectAll(checked: boolean) {
    setSelected(checked ? items.map(item => item.id) : [])
  }

  function toggleSelectOne(id: string, checked: boolean) {
    setSelected(prev => {
      const visible = prev.filter(existing => items.some(item => item.id === existing))
      if (checked) return visible.includes(id) ? visible : [...visible, id]
      return visible.filter(item => item !== id)
    })
  }

  async function handleMarkOneRead(id: string) {
    setNotice('')
    try {
      await markRead.mutateAsync({ id })
      setNotice('已将 1 条消息标为已读')
    } catch {
      // 失败状态由 mutation.isError 在页面内展示
    }
  }

  async function handleMarkOneUnread(id: string) {
    setNotice('')
    try {
      await markUnread.mutateAsync({ id })
      setNotice('已将 1 条消息标为未读')
    } catch {
      // 同上
    }
  }

  async function handleMarkSelectedRead() {
    if (!visibleSelectedIds.length) return
    setNotice('')
    const ids = [...visibleSelectedIds]
    try {
      const result = await markRead.mutateAsync({ ids })
      const changed = result.changed ?? ids.length
      setSelected([])
      setNotice(changed === 0 ? '所选消息均已为已读状态' : `已将选中的 ${changed} 条消息标为已读`)
    } catch {
      // 保留选择便于重试
    }
  }

  async function handleMarkSelectedUnread() {
    if (!visibleSelectedIds.length) return
    setNotice('')
    const ids = [...visibleSelectedIds]
    try {
      const result = await markUnread.mutateAsync({ ids })
      const changed = result.changed ?? ids.length
      setSelected([])
      setNotice(changed === 0 ? '所选消息均已为未读状态' : `已将选中的 ${changed} 条消息标为未读`)
    } catch {
      // 保留选择便于重试
    }
  }

  function handleReadAllOpenChange(nextOpen: boolean) {
    if (nextOpen) {
      if (!inbox.data || !inbox.data.unread) return
      setConfirmBoundary({ through: inbox.data.through, unread: inbox.data.unread })
    } else {
      setConfirmBoundary(null)
    }
  }

  async function handleConfirmMarkAll() {
    const boundary = confirmBoundary
    setConfirmBoundary(null)
    if (!boundary) return
    setNotice('')
    try {
      const result = await markRead.mutateAsync({ id: boundary.through, all: true })
      const changed = result.changed ?? boundary.unread
      setNotice(
        changed === 0
          ? '所选边界内均已为已读状态'
          : `已将本人全部 ${changed} 条未读消息标为已读（不限当前筛选）`,
      )
    } catch {
      // 失败提示由页面统一展示
    }
  }

  const dateRangeValue: [Dayjs | null, Dayjs | null] | null = filters.from || filters.to
    ? [filters.from ? dayjs(filters.from) : null, filters.to ? dayjs(filters.to) : null]
    : null

  const mutationError = markRead.isError || markUnread.isError

  function categoryBadgeCount(category: InboxFilters['category']): number {
    if (category === '') return unreadTotal
    return categoryUnread?.[category] ?? 0
  }

  return (
    <section className="admin-page inbox-page">
      <header className="inbox-header">
        <div className="inbox-header__title-group">
          <div className="inbox-header__title-row">
            <Typography.Title level={2} className="inbox-header__title">消息中心</Typography.Title>
            <span className="inbox-heading-count" aria-live="polite">
              {inbox.isError ? '未读数读取失败' : !inbox.data ? '未读数加载中…' : <>未读 <strong>{inbox.data.unread}</strong> 条</>}
            </span>
          </div>
          <p className="inbox-header__subtitle">
            {recipientName ? `${recipientName}，这里汇总您的处分核对、个人授权与组织角色通知。` : '集中查看与处理处分核对、个人授权与组织角色通知。'}
          </p>
        </div>
        <div className="inbox-header__actions">
          <label className="inbox-unread-toggle">
            <Switch
              size="small"
              checked={filters.unread}
              onChange={checked => applyFilters({ ...filters, unread: checked })}
              aria-label="仅看未读"
            />
            <span>仅看未读</span>
          </label>
          <Popconfirm
            open={confirmBoundary !== null}
            onOpenChange={handleReadAllOpenChange}
            title="将本人全部消息标为已读？"
            description={`此操作覆盖本人全部 ${confirmBoundary?.unread ?? unreadTotal} 条未读消息，包含其他类别，不受当前筛选影响。`}
            okText="确认标为已读"
            cancelText="取消"
            onConfirm={() => void handleConfirmMarkAll()}
            disabled={!unreadTotal || mutating}
          >
            <Button
              icon={<CheckOutlined aria-hidden="true" />}
              disabled={!unreadTotal || mutating}
            >
              全部标为已读
            </Button>
          </Popconfirm>
        </div>
      </header>

      <div className="inbox-toolbar">
        <div className="inbox-category-tabs" role="tablist" aria-label="消息类别筛选">
          {categoryTabs.map(tab => {
            const active = filters.category === tab.value
            const count = inbox.data && !inbox.isError ? categoryBadgeCount(tab.value) : 0
            return (
              <button
                key={tab.value || 'all'}
                type="button"
                role="tab"
                aria-selected={active}
                className={`inbox-category-tab${active ? ' inbox-category-tab--active' : ''}`}
                onClick={() => applyFilters({ ...filters, category: tab.value })}
              >
                <span>{tab.label}</span>
                {count > 0 && <span className="inbox-category-tab__badge">{count}</span>}
              </button>
            )
          })}
        </div>

        <div className="inbox-toolbar__controls">
          <DatePicker.RangePicker
            className="inbox-date-range"
            value={dateRangeValue}
            placeholder={['开始日期', '结束日期']}
            onChange={onDateRangeChange}
            allowClear
          />
          <Select<InboxSort>
            className="inbox-sort-select"
            aria-label="消息排序"
            value={sort}
            options={sortOptions}
            onChange={changeSort}
          />
          <Tooltip title="刷新列表">
            <Button
              aria-label="刷新列表"
              icon={<ReloadOutlined aria-hidden="true" />}
              loading={inbox.isFetching}
              onClick={() => void inbox.refetch()}
            />
          </Tooltip>
          {hasActiveFilter && (
            <Button
              type="link"
              size="small"
              className="inbox-reset-btn"
              onClick={() => {
                setSort('newest')
                applyFilters(emptyFilters)
              }}
            >
              重置筛选
            </Button>
          )}
        </div>
      </div>

      {notice && <p className="inbox-status" role="status">{notice}</p>}
      {mutationError && <Alert role="alert" type="error" showIcon title="更新失败，请重试" className="inbox-alert" />}
      {inbox.isError && (
        <Alert
          role="alert"
          type="error"
          showIcon
          title="读取消息失败"
          className="inbox-alert"
          action={<Button onClick={() => void inbox.refetch()}>重试</Button>}
        />
      )}

      <div className={`inbox-workspace${activeDetailId ? ' inbox-workspace--open' : ''}`}>
        <div className="inbox-list-pane">
          <div className={`inbox-list-bar${visibleSelectedIds.length > 0 ? ' inbox-list-bar--batch' : ''}`}>
            <div className="inbox-list-bar__left">
              <Checkbox
                checked={allChecked}
                indeterminate={someChecked}
                disabled={items.length === 0}
                onChange={event => toggleSelectAll(event.target.checked)}
                aria-label="全选当前页消息"
              />
              {visibleSelectedIds.length > 0 ? (
                <span className="inbox-batch-summary">
                  已选择 <strong>{visibleSelectedIds.length}</strong> 条消息
                </span>
              ) : (
                <span className="inbox-list-count">
                  {inbox.data && !inbox.isError ? `共 ${inbox.data.total} 条` : '消息列表'}
                </span>
              )}
            </div>
            <div className="inbox-list-bar__right">
              {visibleSelectedIds.length > 0 ? (
                <>
                  <Button
                    type="primary"
                    size="small"
                    disabled={mutating || selectedUnreadCount === 0}
                    onClick={() => void handleMarkSelectedRead()}
                  >
                    标为已读
                  </Button>
                  <Button
                    size="small"
                    disabled={mutating || selectedReadCount === 0}
                    onClick={() => void handleMarkSelectedUnread()}
                  >
                    标为未读
                  </Button>
                  <Button type="text" size="small" onClick={() => setSelected([])}>
                    取消选择
                  </Button>
                </>
              ) : (
                <span className="inbox-list-hint">阅读后请按需手动确认已读</span>
              )}
            </div>
          </div>

          <div className="inbox-list-body">
            {inbox.isPending ? (
              <div className="inbox-empty-state" aria-busy="true">
                <Spin />
                <p>正在读取消息…</p>
              </div>
            ) : inbox.isError ? (
              <div className="inbox-empty-state">
                <p>读取消息失败，请点击上方重试</p>
              </div>
            ) : items.length === 0 ? (
              <div className="inbox-empty-state">
                <BellOutlined className="inbox-empty-state__icon" aria-hidden="true" />
                <p>
                  {filters.unread
                    ? '当前仅看未读，关闭「仅看未读」可查看已读记录。'
                    : filters.category || filters.from || filters.to
                      ? '暂无符合条件的消息'
                      : '收到的通知会显示在这里。'}
                </p>
                {(filters.unread || filters.category || filters.from || filters.to) && (
                  <Button size="small" onClick={() => applyFilters(emptyFilters)}>
                    查看全部消息
                  </Button>
                )}
              </div>
            ) : (
              <ul className="inbox-list" aria-label="消息列表">
                {items.map(item => {
                  const view = presentNotification(item)
                  const effectiveStatus = item.discipline?.caseStatus || item.eventStatus
                  const isActive = activeDetailId === item.id
                  const isSelected = visibleSelectedIds.includes(item.id)
                  return (
                    <li
                      key={item.id}
                      className={[
                        'inbox-card',
                        `inbox-card--tone-${view.tone}`,
                        item.read ? 'inbox-card--read' : 'inbox-card--unread',
                        isActive ? 'inbox-card--active' : '',
                        isSelected ? 'inbox-card--selected' : '',
                      ].filter(Boolean).join(' ')}
                    >
                      <div className="inbox-card__select">
                        <Checkbox
                          checked={isSelected}
                          aria-label={`选择消息：${view.title}`}
                          onChange={event => toggleSelectOne(item.id, event.target.checked)}
                        />
                      </div>

                      <div
                        className="inbox-card__main"
                        onClick={event => {
                          const target = event.target as HTMLElement
                          if (target.closest('button, a, input, label')) return
                          const trigger = event.currentTarget.querySelector<HTMLElement>('.inbox-card__open')
                          openDetail(item, trigger)
                        }}
                      >
                        <div className="inbox-card__top">
                          <div className="inbox-card__badges">
                            <span className={`inbox-tone-icon inbox-tone-icon--${view.tone}`}>
                              {toneIcon(item.category, view.tone, effectiveStatus, item.restricted)}
                            </span>
                            <span className={`inbox-badge inbox-badge--${view.tone}`}>{view.badgeLabel}</span>
                            {!item.read && <span className="inbox-unread-dot" aria-label="未读" title="未读" />}
                          </div>
                          <time
                            className="inbox-card__time"
                            dateTime={item.createdAt}
                            title={`${formatFullTime(item.createdAt)}（北京时间）`}
                          >
                            {formatRelativeTime(item.createdAt)}
                          </time>
                        </div>

                        <button
                          type="button"
                          className="inbox-card__open"
                          onClick={event => {
                            event.stopPropagation()
                            openDetail(item, event.currentTarget)
                          }}
                        >
                          {view.title}
                        </button>

                        {view.summary && <p className="inbox-card__summary">{view.summary}</p>}

                        <div className="inbox-card__footer">
                          <div className="inbox-card__highlights">
                            {view.highlights.map((chip, idx) => (
                              <span
                                key={idx}
                                className={`inbox-chip${chip.tone ? ` inbox-chip--${chip.tone}` : ''}`}
                              >
                                {chip.label}
                              </span>
                            ))}
                          </div>
                          <div className="inbox-card__quick-actions">
                            {item.read ? (
                              <button
                                type="button"
                                className="inbox-quick-btn"
                                disabled={mutating}
                                onClick={event => {
                                  event.stopPropagation()
                                  void handleMarkOneUnread(item.id)
                                }}
                              >
                                <MailOutlined aria-hidden="true" />
                                <span>标为未读</span>
                              </button>
                            ) : (
                              <button
                                type="button"
                                className="inbox-quick-btn inbox-quick-btn--primary"
                                disabled={mutating}
                                onClick={event => {
                                  event.stopPropagation()
                                  void handleMarkOneRead(item.id)
                                }}
                              >
                                <CheckOutlined aria-hidden="true" />
                                <span>标为已读</span>
                              </button>
                            )}
                          </div>
                        </div>
                      </div>
                    </li>
                  )
                })}
              </ul>
            )}
          </div>

          {inbox.data && inbox.data.total > pageSize && (
            <div className="inbox-list-pagination">
              <Pagination
                size="small"
                current={currentPage}
                pageSize={pageSize}
                total={inbox.data.total}
                showSizeChanger={false}
                onChange={next => {
                  setPage(next)
                  setSelected([])
                  setNotice('')
                  resetDetail()
                }}
              />
            </div>
          )}
        </div>

        <div className="inbox-detail-pane">
          {detailItem && detailModel ? (
            <aside
              ref={detailRef}
              className={`inbox-detail inbox-detail--tone-${detailModel.tone}`}
              role="region"
              aria-label="消息详情"
              tabIndex={-1}
            >
              <div className="inbox-detail__head">
                <div className="inbox-detail__head-left">
                  <Button
                    type="text"
                    size="small"
                    className="inbox-detail__back-mobile"
                    icon={<ArrowLeftOutlined aria-hidden="true" />}
                    onClick={closeDetail}
                  >
                    返回列表
                  </Button>
                  <span className={`inbox-tone-icon inbox-tone-icon--${detailModel.tone}`}>
                    {toneIcon(detailItem.category, detailModel.tone, detailItem.discipline?.caseStatus || detailItem.eventStatus, detailItem.restricted)}
                  </span>
                  <span className={`inbox-badge inbox-badge--${detailModel.tone}`}>{detailModel.badgeLabel}</span>
                  <span className={`inbox-detail__read-state${detailItem.read ? '' : ' inbox-detail__read-state--unread'}`}>
                    {detailItem.read ? '已读' : '未读'}
                  </span>
                </div>
                <Tooltip title="关闭详情 (Esc)">
                  <Button
                    type="text"
                    size="small"
                    className="inbox-detail__close"
                    aria-label="关闭详情"
                    icon={<CloseOutlined aria-hidden="true" />}
                    onClick={closeDetail}
                  />
                </Tooltip>
              </div>

              <article key={detailItem.id} className="inbox-detail__article">
                <h3 className="inbox-detail__title">{detailModel.title}</h3>
                <div className="inbox-detail__meta">
                  <span>{detailModel.categoryLabel}</span>
                  <span aria-hidden="true">·</span>
                  <time dateTime={detailItem.createdAt}>
                    {formatFullTime(detailItem.createdAt)}（北京时间）
                  </time>
                  <span aria-hidden="true">·</span>
                  <span>{formatRelativeTime(detailItem.createdAt)}</span>
                </div>

                <p className="inbox-detail__lead">{detailModel.lead}</p>

                {detailModel.fields.length > 0 && (
                  <dl className="inbox-detail__fields">
                    {detailModel.fields.map((field, index) => (
                      <div
                        key={index}
                        className={`inbox-detail__field${field.wide ? ' inbox-detail__field--wide' : ''}`}
                      >
                        <dt>{field.label}</dt>
                        <dd>
                          {field.before !== undefined && field.after !== undefined ? (
                            <span className="inbox-diff">
                              <span className="inbox-diff__before">{field.before}</span>
                              <span className="inbox-diff__arrow" aria-hidden="true">→</span>
                              <span className="inbox-diff__after">{field.after}</span>
                            </span>
                          ) : (
                            field.value
                          )}
                        </dd>
                      </div>
                    ))}
                  </dl>
                )}

                {detailModel.callout && (
                  <div className="inbox-detail__callout" role="note">
                    <ExclamationCircleOutlined aria-hidden="true" />
                    <span>{detailModel.callout}</span>
                  </div>
                )}
              </article>

              <footer className="inbox-detail__foot">
                <div className="inbox-detail__foot-left">
                  {detailItem.read ? (
                    <Button
                      icon={<MailOutlined aria-hidden="true" />}
                      loading={markUnread.isPending}
                      disabled={mutating}
                      onClick={() => void handleMarkOneUnread(detailItem.id)}
                    >
                      标为未读
                    </Button>
                  ) : (
                    <Button
                      type={detailModel.actions.length > 0 ? 'default' : 'primary'}
                      icon={<CheckOutlined aria-hidden="true" />}
                      loading={markRead.isPending}
                      disabled={mutating}
                      onClick={() => void handleMarkOneRead(detailItem.id)}
                    >
                      标为已读
                    </Button>
                  )}
                </div>

                {detailModel.actions.length > 0 && (
                  <div className="inbox-detail__foot-right">
                    {detailModel.actions.map((action, index) => (
                      <Link
                        key={`${action.to}-${index}`}
                        to={action.to}
                        state={action.state}
                        className={`inbox-action-link${action.primary ? ' inbox-action-link--primary' : ''}`}
                      >
                        <span>{action.label}</span>
                        <RightOutlined aria-hidden="true" />
                      </Link>
                    ))}
                  </div>
                )}
              </footer>
            </aside>
          ) : activeDetailId ? (
            <aside
              ref={detailRef}
              className="inbox-detail inbox-detail--tone-muted"
              role="region"
              aria-label="消息详情"
              tabIndex={-1}
            >
              <div className="inbox-detail__head">
                <div className="inbox-detail__head-left">
                  <Button
                    type="text"
                    size="small"
                    className="inbox-detail__back-mobile"
                    icon={<ArrowLeftOutlined aria-hidden="true" />}
                    onClick={closeDetail}
                  >
                    返回列表
                  </Button>
                  <span className="inbox-badge inbox-badge--muted">消息详情</span>
                </div>
                <Tooltip title="关闭详情 (Esc)">
                  <Button
                    type="text"
                    size="small"
                    className="inbox-detail__close"
                    aria-label="关闭详情"
                    icon={<CloseOutlined aria-hidden="true" />}
                    onClick={closeDetail}
                  />
                </Tooltip>
              </div>
              <div className="inbox-detail__state" aria-busy={detailLoading || undefined}>
                {detailLoading ? (
                  <>
                    <Spin />
                    <p>正在加载消息详情…</p>
                  </>
                ) : detailUnauthorized ? (
                  <>
                    <StopOutlined className="inbox-detail__state-icon" aria-hidden="true" />
                    <p>该消息不存在或当前账号无权查看</p>
                    <Button size="small" onClick={closeDetail}>返回消息列表</Button>
                  </>
                ) : (
                  <Alert
                    role="alert"
                    type="error"
                    showIcon
                    title="读取消息详情失败"
                    action={<Button size="small" onClick={() => void remoteDetail.refetch()}>重试</Button>}
                  />
                )}
              </div>
            </aside>
          ) : (
            <div className="inbox-detail-placeholder">
              <div className="inbox-detail-placeholder__icon">
                <BellOutlined aria-hidden="true" />
              </div>
              <h4>选择左侧消息查看完整内容</h4>
              <p>阅读详情不会自动消除未读状态，核对完成后可随时手动标为已读或标回未读。</p>
            </div>
          )}
        </div>
      </div>
    </section>
  )
}
