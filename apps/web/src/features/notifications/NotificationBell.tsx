import {
  ApartmentOutlined,
  CheckCircleOutlined,
  CheckOutlined,
  ClockCircleOutlined,
  ExclamationCircleOutlined,
  RightOutlined,
  SafetyCertificateOutlined,
  StopOutlined,
} from '@ant-design/icons'
import { Icon } from '@iconify/react'
import { Badge, Button, Popconfirm, Spin, Tooltip } from 'antd'
import { useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import type { InboxItem } from '../../shared/api/inboxApi'
import { notificationBellIcon } from './notificationBellIcon'
import {
  formatFullTime,
  formatRelativeTime,
  presentNotification,
} from './notificationPresentation'
import { useInboxBell, useMarkInboxRead } from './useInbox'
import './NotificationBell.css'

type BellTab = 'all' | 'unread'

interface ReadAllBoundary {
  through: string
  unread: number
}

function bellToneIcon(category: string, eventStatus?: string | null) {
  if (category === 'discipline') {
    if (eventStatus === 'APPROVED') return <CheckCircleOutlined aria-hidden="true" />
    if (eventStatus === 'DEFERRED') return <ClockCircleOutlined aria-hidden="true" />
    if (eventStatus === 'VOID') return <StopOutlined aria-hidden="true" />
    return <ExclamationCircleOutlined aria-hidden="true" />
  }
  if (category === 'permission') return <SafetyCertificateOutlined aria-hidden="true" />
  if (category === 'organization') return <ApartmentOutlined aria-hidden="true" />
  return <Icon icon={notificationBellIcon} aria-hidden="true" />
}

export function NotificationBell() {
  const [open, setOpen] = useState(false)
  const [tab, setTab] = useState<BellTab>('all')
  const [confirmBoundary, setConfirmBoundary] = useState<ReadAllBoundary | null>(null)
  const containerRef = useRef<HTMLDivElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const navigate = useNavigate()

  // 两个缓存桶常驻：全部用于角标与「全部」页签，未读桶直接用服务端 unread 过滤。
  // 打开或切换页签只读取，绝不自动触发已读写入。
  const allInbox = useInboxBell(false)
  const unreadInbox = useInboxBell(true)
  const markRead = useMarkInboxRead()
  const inbox = tab === 'unread' ? unreadInbox : allInbox
  const globalUnread = allInbox.data?.unread ?? unreadInbox.data?.unread

  const hide = () => {
    setConfirmBoundary(null)
    setOpen(false)
  }

  useEffect(() => {
    if (!open) return
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as HTMLElement | null
      if (!target) return
      // Popconfirm 渲染在 body portal 中，点击确认气泡内部时不关闭铃铛面板。
      if (target.closest('.ant-popover')) return
      if (!containerRef.current?.contains(target)) {
        setConfirmBoundary(null)
        setOpen(false)
      }
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      setConfirmBoundary(null)
      setOpen(false)
      triggerRef.current?.focus()
    }
    document.addEventListener('pointerdown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [open])

  const onTabKeyDown = (event: ReactKeyboardEvent<HTMLButtonElement>) => {
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
    event.preventDefault()
    const next: BellTab = tab === 'all' ? 'unread' : 'all'
    setTab(next)
    const tabs = event.currentTarget.parentElement?.querySelectorAll<HTMLButtonElement>('[role="tab"]')
    tabs?.[next === 'all' ? 0 : 1]?.focus()
  }

  function handleOpenItem(item: InboxItem) {
    hide()
    navigate(`/notifications?id=${encodeURIComponent(item.id)}`, {
      state: { focusId: item.id, focusItem: item },
    })
  }

  async function handleQuickRead(item: InboxItem) {
    try {
      await markRead.mutateAsync({ id: item.id })
    } catch {
      // 保持状态不变，由下次交互重试
    }
  }

  function handleReadAllOpenChange(nextOpen: boolean) {
    if (nextOpen) {
      const through = allInbox.data?.through ?? unreadInbox.data?.through
      const unread = globalUnread ?? 0
      if (!through || !unread) return
      setConfirmBoundary({ through, unread })
    } else {
      setConfirmBoundary(null)
    }
  }

  async function handleConfirmReadAll() {
    const boundary = confirmBoundary
    setConfirmBoundary(null)
    if (!boundary) return
    try {
      await markRead.mutateAsync({ id: boundary.through, all: true })
    } catch {
      // 同上
    }
  }

  const badgeCount = allInbox.isError ? '!' : globalUnread
  const label = allInbox.isError
    ? '消息中心，读取失败'
    : globalUnread === undefined ? '消息中心，未读加载中' : `消息中心，未读 ${globalUnread}`

  return (
    <div ref={containerRef} className="bell-root">
      <button
        ref={triggerRef}
        type="button"
        className="bell-trigger"
        aria-label={label}
        aria-expanded={open}
        aria-haspopup="dialog"
        aria-controls="bell-panel"
        onClick={() => {
          if (open) hide()
          else setOpen(true)
        }}
      >
        <Badge count={badgeCount} size="small" color={allInbox.isError ? '#b45309' : '#2563eb'} offset={[4, -1]}>
          <Icon icon={notificationBellIcon} width={16} height={16} aria-hidden="true" />
        </Badge>
      </button>

      {open && (
        <div id="bell-panel" className="bell-panel" role="dialog" aria-label="近期消息">
          <header className="bell-panel__head">
            <strong>消息通知</strong>
            <div className="bell-panel__tabs" role="tablist" aria-label="消息筛选">
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'all'}
                className="bell-panel__tab"
                onClick={() => setTab('all')}
                onKeyDown={onTabKeyDown}
              >
                全部
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'unread'}
                className="bell-panel__tab"
                onClick={() => setTab('unread')}
                onKeyDown={onTabKeyDown}
              >
                未读
                {globalUnread ? <span className="bell-panel__tab-count" aria-hidden="true">{globalUnread}</span> : null}
                <span className="bell-sr-only">{globalUnread ? `，${globalUnread} 条未读` : '，无未读'}</span>
              </button>
            </div>
          </header>

          {inbox.isError ? (
            <div className="bell-panel__state" role="alert">
              读取失败，<Button type="link" size="small" onClick={() => void inbox.refetch()}>重试</Button>
            </div>
          ) : inbox.isPending ? (
            <div className="bell-panel__state" aria-busy="true">
              <Spin size="small" /> 正在读取…
            </div>
          ) : inbox.data?.items.length ? (
            <ul
              className="bell-panel__list"
              role="tabpanel"
              aria-label={tab === 'all' ? '全部消息' : '未读消息'}
            >
              {inbox.data.items.map(item => {
                const view = presentNotification(item)
                return (
                  <li
                    key={item.id}
                    className={`bell-item bell-item--tone-${view.tone}${item.read ? ' bell-item--read' : ' bell-item--unread'}`}
                  >
                    <button
                      type="button"
                      className="bell-item__body-btn"
                      onClick={() => handleOpenItem(item)}
                    >
                      <span className={`bell-item__icon bell-item__icon--${view.tone}`} aria-hidden="true">
                        {bellToneIcon(item.category, item.eventStatus)}
                      </span>
                      <div className="bell-item__content">
                        <div className="bell-item__meta">
                          <span className={`bell-item__badge bell-item__badge--${view.tone}`}>{view.badgeLabel}</span>
                          <time
                            className="bell-item__time"
                            dateTime={item.createdAt}
                            title={`${formatFullTime(item.createdAt)} 北京时间`}
                          >
                            {formatRelativeTime(item.createdAt)}
                          </time>
                        </div>
                        <div className="bell-item__title">{view.title}</div>
                        {view.summary && <p className="bell-item__summary">{view.summary}</p>}
                      </div>
                    </button>

                    <div className="bell-item__side">
                      {!item.read && <span className="bell-item__dot" role="img" aria-label="未读" />}
                      {!item.read && (
                        <Tooltip title="标为已读">
                          <button
                            type="button"
                            className="bell-item__read-btn"
                            aria-label={`将「${view.title}」标为已读`}
                            disabled={markRead.isPending}
                            onClick={event => {
                              event.stopPropagation()
                              void handleQuickRead(item)
                            }}
                          >
                            <CheckOutlined aria-hidden="true" />
                          </button>
                        </Tooltip>
                      )}
                    </div>
                  </li>
                )
              })}
            </ul>
          ) : (
            <div className="bell-panel__state">
              {tab === 'unread' ? '暂无未读消息' : '暂无消息'}
            </div>
          )}

          <footer className="bell-panel__foot">
            <Popconfirm
              open={confirmBoundary !== null}
              onOpenChange={handleReadAllOpenChange}
              title="全部标为已读？"
              description={`将本人全部 ${confirmBoundary?.unread ?? globalUnread ?? 0} 条未读消息标为已读。`}
              okText="确认"
              cancelText="取消"
              onConfirm={() => void handleConfirmReadAll()}
              disabled={!globalUnread || markRead.isPending}
            >
              <Button
                type="text"
                size="small"
                icon={<CheckOutlined aria-hidden="true" />}
                disabled={!globalUnread || markRead.isPending}
              >
                全部标为已读
              </Button>
            </Popconfirm>
            <Link className="bell-panel__all-link" to="/notifications" onClick={hide}>
              <span>进入消息中心</span>
              <RightOutlined aria-hidden="true" />
            </Link>
          </footer>
        </div>
      )}
    </div>
  )
}
