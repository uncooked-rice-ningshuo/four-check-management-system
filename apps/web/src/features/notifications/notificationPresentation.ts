import { permissionActionName } from '../../entities/permission/model/actions'
import type { InboxItem } from '../../shared/api/inboxApi'

export type NotificationTone = 'warning' | 'success' | 'danger' | 'purple' | 'info' | 'muted'

export interface NotificationHighlight {
  label: string
  tone?: NotificationTone
}

export interface NotificationField {
  label: string
  value: string
  before?: string
  after?: string
  wide?: boolean
}

export interface NotificationAction {
  label: string
  to: string
  state?: Record<string, unknown>
  primary?: boolean
}

export interface NotificationViewModel {
  tone: NotificationTone
  badgeLabel: string
  categoryLabel: string
  title: string
  summary: string
  highlights: NotificationHighlight[]
  lead: string
  fields: NotificationField[]
  callout?: string
  actions: NotificationAction[]
}

const beijingDateFormatter = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
})

function timeParts(iso: string) {
  return new Intl.DateTimeFormat('zh-CN', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  }).formatToParts(new Date(iso))
}

function partValue(parts: Intl.DateTimeFormatPart[], type: string): string {
  return parts.find(item => item.type === type)?.value ?? ''
}

export function formatShortTime(iso: string): string {
  const parts = timeParts(iso)
  return `${partValue(parts, 'month')}-${partValue(parts, 'day')} ${partValue(parts, 'hour')}:${partValue(parts, 'minute')}`
}

export function formatFullTime(iso: string): string {
  return new Date(iso).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false })
}

export function formatRelativeTime(iso: string, nowMs = Date.now()): string {
  const timeMs = new Date(iso).getTime()
  if (Number.isNaN(timeMs)) return iso
  const diffMs = nowMs - timeMs
  if (diffMs >= 0 && diffMs < 60_000) return '刚刚'
  if (diffMs >= 0 && diffMs < 3_600_000) return `${Math.floor(diffMs / 60_000)} 分钟前`
  if (diffMs >= 0 && diffMs < 86_400_000) return `${Math.floor(diffMs / 3_600_000)} 小时前`
  const parts = timeParts(iso)
  const nowParts = timeParts(new Date(nowMs).toISOString())
  if (partValue(parts, 'year') === partValue(nowParts, 'year')) {
    return `${partValue(parts, 'month')}-${partValue(parts, 'day')} ${partValue(parts, 'hour')}:${partValue(parts, 'minute')}`
  }
  return beijingDateFormatter.format(new Date(iso)).replace(/\//g, '-')
}

function formatDeadlineHint(dueAt: string | null | undefined, nowMs = Date.now()): { text: string; urgent: boolean } | null {
  if (!dueAt) return null
  const dueMs = new Date(dueAt).getTime()
  if (Number.isNaN(dueMs)) return null
  const diffMs = dueMs - nowMs
  if (diffMs <= 0) return { text: '已过截止', urgent: true }
  const hours = Math.ceil(diffMs / 3_600_000)
  if (hours <= 24) return { text: `剩余 ${hours} 小时`, urgent: true }
  const days = Math.ceil(diffMs / 86_400_000)
  return { text: `剩余 ${days} 天`, urgent: days <= 2 }
}

const disciplineStatusLabel: Record<string, string> = {
  PENDING: '待核对处理',
  DEFERRED: '已延迟处理',
  APPROVED: '已确认归档',
  VOID: '已作废',
}

function presentDiscipline(item: InboxItem): NotificationViewModel {
  const meta = item.discipline
  const status = item.eventStatus || meta?.caseStatus || 'PENDING'
  const studentName = meta?.studentName?.trim() || ''
  const studentNumber = meta?.studentNumber?.trim() || ''
  const className = meta?.className?.trim() || ''
  const tier = meta?.tier?.trim() || ''
  const groupName = meta?.groupName?.trim() || ''

  const studentTag = [studentName, className].filter(Boolean).join(' · ') || studentNumber
  let tone: NotificationTone = 'warning'
  let badgeLabel = '处分事项'
  let titlePrefix = '处分事项更新'
  let primaryActionLabel = '查看对应事项'
  let targetRoute = '/discipline/archive'

  if (status === 'PENDING') {
    tone = 'warning'
    badgeLabel = '处分待核对'
    titlePrefix = '处分待核对'
    primaryActionLabel = '前往核对处理'
    targetRoute = '/discipline/review'
  } else if (status === 'DEFERRED') {
    tone = 'info'
    badgeLabel = '处分已延迟'
    titlePrefix = '处分已延迟'
    primaryActionLabel = '查看延迟事项'
    targetRoute = '/discipline/review'
  } else if (status === 'APPROVED') {
    tone = 'success'
    badgeLabel = '处分已确认'
    titlePrefix = '处分已确认'
    primaryActionLabel = '查看处分归档'
    targetRoute = '/discipline/archive'
  } else if (status === 'VOID') {
    tone = 'muted'
    badgeLabel = '处分已作废'
    titlePrefix = '处分已作废'
    primaryActionLabel = '查看归档记录'
    targetRoute = '/discipline/archive'
  }

  const title = studentTag ? `${titlePrefix} · ${studentTag}` : titlePrefix

  const highlights: NotificationHighlight[] = []
  if (tier) highlights.push({ label: `档位：${tier}`, tone })
  if (groupName) highlights.push({ label: groupName })
  if (status === 'PENDING' && meta?.dueAt) {
    const hint = formatDeadlineHint(meta.dueAt)
    highlights.push({
      label: hint ? `截止 ${formatShortTime(meta.dueAt)}（${hint.text}）` : `截止 ${formatShortTime(meta.dueAt)}`,
      tone: hint?.urgent ? 'danger' : 'warning',
    })
  }
  const hasDeferred = Boolean(item.relatedDeferredIds?.length)
  if (hasDeferred) {
    highlights.push({ label: `另有 ${item.relatedDeferredIds!.length} 条已延迟事项`, tone: 'warning' })
  }

  const fields: NotificationField[] = []
  if (studentName || studentNumber) {
    fields.push({ label: '学生', value: [studentName, studentNumber].filter(Boolean).join(' · ') })
  }
  if (className) fields.push({ label: '责任班级', value: className })
  if (groupName) fields.push({ label: '触发累计项', value: groupName })
  if (tier) fields.push({ label: status === 'PENDING' ? '拟定档位' : '处分档位', value: tier })
  fields.push({ label: '事项状态', value: disciplineStatusLabel[status] ?? status })
  if (status === 'PENDING' && meta?.dueAt) {
    const hint = formatDeadlineHint(meta.dueAt)
    fields.push({
      label: '处理截止（北京时间）',
      value: hint ? `${formatFullTime(meta.dueAt)}（${hint.text}）` : formatFullTime(meta.dueAt),
    })
  }
  if (status === 'DEFERRED' && meta?.delayReason) {
    fields.push({ label: '延迟原因', value: meta.delayReason, wide: true })
  }
  if (status === 'VOID' && meta?.voidReason) {
    fields.push({ label: '作废原因', value: meta.voidReason, wide: true })
  }

  const actions: NotificationAction[] = []
  if (item.caseId && item.eventStatus) {
    actions.push({
      label: primaryActionLabel,
      to: targetRoute,
      state: { caseId: item.caseId },
      primary: true,
    })
  }
  item.relatedDeferredIds?.forEach((id, index, ids) => {
    actions.push({
      label: `查看已延迟事项${ids.length > 1 ? index + 1 : ''}`,
      to: '/discipline/review',
      state: { caseId: id },
    })
  })

  const summaryParts: string[] = []
  if (meta) {
    if (status === 'PENDING') {
      summaryParts.push(tier ? `拟定档位：${tier}` : '待核对处分档位')
      if (meta.dueAt) summaryParts.push(`截止 ${formatShortTime(meta.dueAt)}`)
    } else if (status === 'DEFERRED') {
      summaryParts.push(meta.delayReason ? `延迟原因：${meta.delayReason}` : '处分事项已延迟处理')
    } else if (status === 'APPROVED') {
      summaryParts.push(tier ? `${tier}档位已确认并归档` : '处分事项已确认并归档')
    } else if (status === 'VOID') {
      summaryParts.push(meta.voidReason ? `作废原因：${meta.voidReason}` : '原处分事项已作废')
    }
  }
  const summary = summaryParts.length > 0 ? summaryParts.join(' · ') : item.body

  return {
    tone,
    badgeLabel,
    categoryLabel: '处分事项',
    title,
    summary,
    highlights,
    lead: item.body,
    fields,
    callout: hasDeferred ? `该学生同学期另有 ${item.relatedDeferredIds!.length} 条已延迟处分事项，核对时请一并确认。` : undefined,
    actions,
  }
}

function presentPermission(item: InboxItem): NotificationViewModel {
  const actionName = item.action ? permissionActionName(item.action) : ''
  const [opening = '个人授权已更新', ...restSentences] = item.body.split('。').filter(Boolean)
  const rawFields = restSentences.join('。').split('；').map(s => s.trim()).filter(Boolean)

  const isRevoked = opening.includes('撤销')
  const isAdded = opening.includes('新增')
  const tone: NotificationTone = isRevoked ? 'danger' : 'purple'
  const badgeLabel = isRevoked ? '撤销授权' : isAdded ? '新增授权' : '授权变更'
  const title = actionName ? `${actionName} · ${opening}` : opening

  const fields: NotificationField[] = rawFields.map(entry => {
    const split = entry.indexOf('：')
    if (split < 0) return { label: '说明', value: entry, wide: true }
    const label = entry.slice(0, split).trim()
    const value = entry.slice(split + 1).trim()
    const arrow = value.indexOf(' → ')
    if (arrow >= 0) {
      return {
        label,
        value,
        before: value.slice(0, arrow).trim(),
        after: value.slice(arrow + 3).trim(),
        wide: label.includes('范围') || value.length > 28,
      }
    }
    return {
      label,
      value,
      wide: label.includes('范围') || value.length > 28,
    }
  })

  const rawSummary = fields.length > 0
    ? fields.map(field => `${field.label}：${field.value}`).join('；')
    : item.body
  const summary = rawSummary.trim() === title.trim() ? '' : rawSummary

  const highlights: NotificationHighlight[] = fields.slice(0, 3).map(field => ({
    label: `${field.label.replace('（北京时间）', '')}：${field.value}`,
    tone: field.before !== undefined ? tone : undefined,
  }))

  const lead = actionName
    ? `您账号中「${actionName}」的${opening}。`
    : `您的${opening}。`

  return {
    tone,
    badgeLabel,
    categoryLabel: '个人授权',
    title,
    summary,
    highlights,
    lead,
    fields,
    actions: [],
  }
}

function presentOrganization(item: InboxItem): NotificationViewModel {
  const sentences = item.body.split('。').map(s => s.trim()).filter(Boolean)
  const opening = sentences[0] || '部门与角色已更新'
  const isSystemRole = opening.includes('系统角色')
  const title = isSystemRole ? '系统角色变更' : '部门与角色变更'

  const removedNotice = sentences.find(s => s.includes('移除了个人授权规则'))
  const detailSentences = sentences.slice(1).filter(s => s !== removedNotice)

  const fields: NotificationField[] = []
  detailSentences.forEach(sentence => {
    const clean = sentence.replace(/^当前/, '')
    const parts = clean.split('；').map(s => s.trim()).filter(Boolean)
    parts.forEach((part, idx) => {
      const split = part.indexOf('：')
      if (split >= 0) {
        fields.push({ label: part.slice(0, split).trim(), value: part.slice(split + 1).trim() })
      } else {
        fields.push({ label: idx === 0 && fields.length === 0 ? '当前归属' : '所属部门与角色', value: part, wide: parts.length === 1 })
      }
    })
  })

  if (isSystemRole) {
    fields.push({ label: '变更说明', value: opening, wide: true })
  }

  const summary = detailSentences.length > 0 ? detailSentences.join('。') : opening
  const highlights: NotificationHighlight[] = []
  if (opening.includes('即时生效')) {
    highlights.push({ label: '即时生效', tone: 'info' })
  }
  if (removedNotice) {
    highlights.push({ label: '已同步移除原个人授权', tone: 'warning' })
  }

  return {
    tone: 'info',
    badgeLabel: isSystemRole ? '系统角色' : '组织与角色',
    categoryLabel: '组织变更',
    title,
    summary,
    highlights,
    lead: `${opening}。`,
    fields,
    callout: removedNotice ? `${removedNotice}。` : undefined,
    actions: [],
  }
}

export function presentNotification(item: InboxItem): NotificationViewModel {
  if (item.category === 'discipline') return presentDiscipline(item)
  if (item.category === 'permission') return presentPermission(item)
  if (item.category === 'organization') return presentOrganization(item)
  return {
    tone: 'muted',
    badgeLabel: '系统通知',
    categoryLabel: '系统通知',
    title: '系统通知',
    summary: item.body,
    highlights: [],
    lead: item.body,
    fields: [],
    actions: [],
  }
}
