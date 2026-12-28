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

function parseValidDate(iso: string): Date | null {
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? null : date
}

function timeParts(date: Date) {
  return beijingDateFormatter.formatToParts(date)
}

function partValue(parts: Intl.DateTimeFormatPart[], type: string): string {
  return parts.find(item => item.type === type)?.value ?? ''
}

export function formatShortTime(iso: string): string {
  const date = parseValidDate(iso)
  if (!date) return iso
  const parts = timeParts(date)
  return `${partValue(parts, 'month')}-${partValue(parts, 'day')} ${partValue(parts, 'hour')}:${partValue(parts, 'minute')}`
}

export function formatFullTime(iso: string): string {
  const date = parseValidDate(iso)
  if (!date) return iso
  return date.toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false })
}

export function formatRelativeTime(iso: string, nowMs = Date.now()): string {
  const date = parseValidDate(iso)
  if (!date) return iso
  const diffMs = nowMs - date.getTime()
  if (diffMs >= 0 && diffMs < 60_000) return '刚刚'
  if (diffMs >= 0 && diffMs < 3_600_000) return `${Math.floor(diffMs / 60_000)} 分钟前`
  if (diffMs >= 0 && diffMs < 86_400_000) return `${Math.floor(diffMs / 3_600_000)} 小时前`
  const parts = timeParts(date)
  const nowParts = timeParts(new Date(nowMs))
  if (partValue(parts, 'year') === partValue(nowParts, 'year')) {
    return `${partValue(parts, 'month')}-${partValue(parts, 'day')} ${partValue(parts, 'hour')}:${partValue(parts, 'minute')}`
  }
  return beijingDateFormatter.format(date).replace(/\//g, '-')
}

function formatDeadlineHint(dueAt: string | null | undefined, nowMs = Date.now()): { text: string; urgent: boolean } | null {
  if (!dueAt) return null
  const dueDate = parseValidDate(dueAt)
  if (!dueDate) return null
  const diffMs = dueDate.getTime() - nowMs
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

const disciplineEventLabel: Record<string, string> = {
  PENDING: '待核对通知',
  DEFERRED: '延迟处理通知',
  APPROVED: '处分确认通知',
  VOID: '处分作废通知',
}

function presentDiscipline(item: InboxItem): NotificationViewModel {
  if (item.restricted) {
    const event = item.eventStatus || ''
    let title = '处分事项通知'
    let badgeLabel = '处分事项'
    if (event === 'VOID') {
      title = '原处分事项已作废'
      badgeLabel = '处分已作废'
    } else if (event === 'DEFERRED') {
      title = '原处分事项已延迟'
      badgeLabel = '处分已延迟'
    } else if (event === 'APPROVED') {
      title = '原处分事项已确认'
      badgeLabel = '处分已确认'
    } else if (event === 'PENDING') {
      title = '原处分待核对事项'
      badgeLabel = '处分待核对'
    }
    return {
      tone: 'muted',
      badgeLabel,
      categoryLabel: '处分事项',
      title,
      summary: item.body,
      highlights: [{ label: '当前无权查看详情', tone: 'muted' }],
      lead: item.body,
      fields: [],
      callout: '您的职责范围或授权已变更，当前无权查看该处分事项详情。',
      actions: [],
    }
  }

  const meta = item.discipline
  const eventStatus = item.eventStatus || null
  const currentStatus = meta?.caseStatus || eventStatus || 'PENDING'
  const statusChanged = Boolean(eventStatus && meta?.caseStatus && eventStatus !== meta.caseStatus)
  const studentName = meta?.studentName?.trim() || ''
  const studentNumber = meta?.studentNumber?.trim() || ''
  const className = meta?.className?.trim() || ''
  const tier = meta?.tier?.trim() || ''
  const groupName = meta?.groupName?.trim() || ''

  const canProcess = meta?.canProcess ?? true
  const canViewReview = meta?.canViewReview ?? canProcess
  const canViewArchive = meta?.canViewArchive ?? true

  const studentTag = [studentName, className].filter(Boolean).join(' · ') || studentNumber
  let tone: NotificationTone = 'warning'
  let badgeLabel = '处分事项'
  let titlePrefix = '处分事项更新'

  if (currentStatus === 'PENDING') {
    tone = 'warning'
    badgeLabel = '处分待核对'
    titlePrefix = '处分待核对'
  } else if (currentStatus === 'DEFERRED') {
    tone = 'info'
    badgeLabel = '处分已延迟'
    titlePrefix = '处分已延迟'
  } else if (currentStatus === 'APPROVED') {
    tone = 'success'
    badgeLabel = '处分已确认'
    titlePrefix = '处分已确认'
  } else if (currentStatus === 'VOID') {
    tone = 'muted'
    badgeLabel = '处分已作废'
    titlePrefix = '处分已作废'
  }

  const title = studentTag ? `${titlePrefix} · ${studentTag}` : titlePrefix

  const highlights: NotificationHighlight[] = []
  if (tier) highlights.push({ label: `档位：${tier}`, tone })
  if (groupName) highlights.push({ label: groupName })
  if (currentStatus === 'PENDING' && meta?.dueAt) {
    const hint = formatDeadlineHint(meta.dueAt)
    highlights.push({
      label: hint ? `截止 ${formatShortTime(meta.dueAt)}（${hint.text}）` : `截止 ${formatShortTime(meta.dueAt)}`,
      tone: hint?.urgent ? 'danger' : 'warning',
    })
  } else if (currentStatus === 'VOID') {
    highlights.push({ label: '该事项已作废，无需处理', tone: 'muted' })
  } else if (statusChanged && currentStatus === 'APPROVED') {
    highlights.push({ label: '已确认归档，无需处理', tone: 'success' })
  } else if (statusChanged && currentStatus === 'DEFERRED') {
    highlights.push({ label: '当前已延迟处理', tone: 'info' })
  }
  const showRelatedDeferred = Boolean(
    item.relatedDeferredIds?.length
    && (currentStatus === 'PENDING' || currentStatus === 'DEFERRED')
    && canViewReview,
  )
  if (showRelatedDeferred) {
    highlights.push({ label: `另有 ${item.relatedDeferredIds!.length} 条已延迟事项`, tone: 'warning' })
  }

  const fields: NotificationField[] = []
  if (studentName || studentNumber) {
    fields.push({ label: '学生', value: [studentName, studentNumber].filter(Boolean).join(' · ') })
  }
  if (className) fields.push({ label: '责任班级', value: className })
  if (groupName) fields.push({ label: '触发累计项', value: groupName })
  if (tier) fields.push({ label: currentStatus === 'PENDING' ? '拟定档位' : '处分档位', value: tier })
  if (statusChanged && eventStatus) {
    fields.push({ label: '触发事件', value: disciplineEventLabel[eventStatus] ?? eventStatus })
  }
  fields.push({ label: statusChanged ? '当前状态' : '事项状态', value: disciplineStatusLabel[currentStatus] ?? currentStatus })
  if (currentStatus === 'PENDING' && meta?.dueAt) {
    const hint = formatDeadlineHint(meta.dueAt)
    fields.push({
      label: '处理截止（北京时间）',
      value: hint ? `${formatFullTime(meta.dueAt)}（${hint.text}）` : formatFullTime(meta.dueAt),
    })
  }
  if (currentStatus === 'DEFERRED' && meta?.delayReason) {
    fields.push({ label: '延迟原因', value: meta.delayReason, wide: true })
  }
  if (currentStatus === 'VOID' && meta?.voidReason) {
    fields.push({ label: '作废原因', value: meta.voidReason, wide: true })
  }

  const actions: NotificationAction[] = []
  if (item.caseId && (eventStatus || meta?.caseStatus)) {
    if (currentStatus === 'PENDING') {
      if (canProcess) {
        actions.push({
          label: '前往核对处理',
          to: '/discipline/review',
          state: { caseId: item.caseId },
          primary: true,
        })
      } else if (canViewReview) {
        actions.push({
          label: '查看待核对事项',
          to: '/discipline/review',
          state: { caseId: item.caseId },
          primary: false,
        })
      }
    } else if (currentStatus === 'DEFERRED') {
      if (canViewReview) {
        actions.push({
          label: '查看延迟事项',
          to: '/discipline/review',
          state: { caseId: item.caseId },
          primary: canProcess,
        })
      }
    } else if (currentStatus === 'APPROVED') {
      if (canViewArchive) {
        actions.push({
          label: '查看处分归档',
          to: '/discipline/archive',
          state: { caseId: item.caseId },
          primary: false,
        })
      }
    } else if (currentStatus === 'VOID') {
      if (meta ? meta.canViewArchive === true : true) {
        actions.push({
          label: '查看归档记录',
          to: '/discipline/archive',
          state: { caseId: item.caseId },
          primary: false,
        })
      }
    }
  }
  if (showRelatedDeferred) {
    item.relatedDeferredIds?.forEach((id, index, ids) => {
      actions.push({
        label: `查看已延迟事项${ids.length > 1 ? index + 1 : ''}`,
        to: '/discipline/review',
        state: { caseId: id },
      })
    })
  }

  const summaryParts: string[] = []
  if (meta) {
    if (currentStatus === 'PENDING') {
      summaryParts.push(tier ? `拟定档位：${tier}` : '待核对处分档位')
      if (meta.dueAt) summaryParts.push(`截止 ${formatShortTime(meta.dueAt)}`)
    } else if (currentStatus === 'DEFERRED') {
      summaryParts.push(meta.delayReason ? `延迟原因：${meta.delayReason}` : '该事项已延迟处理')
    } else if (currentStatus === 'APPROVED') {
      summaryParts.push(tier ? `${tier}档位已确认并归档` : '处分事项已确认并归档')
    } else if (currentStatus === 'VOID') {
      summaryParts.push('该事项已作废，无需处理')
      if (meta.voidReason) summaryParts.push(`作废原因：${meta.voidReason}`)
    }
  }
  const summary = summaryParts.length > 0 ? summaryParts.join(' · ') : item.body

  let callout: string | undefined
  if (currentStatus === 'VOID') {
    callout = meta?.voidReason
      ? `该事项已作废，无需处理（原因：${meta.voidReason}）。`
      : '该事项已作废，无需处理。'
  } else if (statusChanged && currentStatus === 'APPROVED') {
    callout = '该事项已确认归档，无需再次核对处理。'
  } else if (statusChanged && currentStatus === 'DEFERRED') {
    callout = meta?.delayReason
      ? `该事项当前已延迟处理（原因：${meta.delayReason}）。`
      : '该事项当前已延迟处理。'
  } else if (showRelatedDeferred) {
    callout = `该学生同学期另有 ${item.relatedDeferredIds!.length} 条已延迟处分事项，核对时请一并确认。`
  }

  return {
    tone,
    badgeLabel,
    categoryLabel: '处分事项',
    title,
    summary,
    highlights,
    lead: item.body,
    fields,
    callout,
    actions,
  }
}

function presentPermission(item: InboxItem): NotificationViewModel {
  const actionName = item.action ? permissionActionName(item.action) : ''
  const sentences = item.body.split('。').map(s => s.trim()).filter(Boolean)
  const [opening = '个人授权已更新', ...restSentences] = sentences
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
    if (!label || !value) return { label: '说明', value: entry, wide: true }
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

  const structuredFields = fields.filter(field => field.label !== '说明')
  const rawSummary = structuredFields.length > 0
    ? fields.map(field => (field.label === '说明' ? field.value : `${field.label}：${field.value}`)).join('；')
    : item.body
  const summary = rawSummary.trim() === title.trim() ? '' : rawSummary

  const highlights: NotificationHighlight[] = structuredFields.slice(0, 3).map(field => ({
    label: `${field.label.replace('（北京时间）', '')}：${field.value}`,
    tone: field.before !== undefined ? tone : undefined,
  }))

  const lead = structuredFields.length > 0
    ? (actionName ? `您账号中「${actionName}」的${opening}。` : `您的${opening}。`)
    : item.body

  return {
    tone,
    badgeLabel,
    categoryLabel: '个人授权',
    title,
    summary,
    highlights,
    lead,
    fields: structuredFields.length > 0 ? fields : [],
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
      if (split > 0 && split < part.length - 1) {
        fields.push({ label: part.slice(0, split).trim(), value: part.slice(split + 1).trim() })
      } else {
        fields.push({ label: idx === 0 && fields.length === 0 ? '当前归属' : '所属部门与角色', value: part, wide: parts.length === 1 })
      }
    })
  })

  if (isSystemRole) {
    fields.push({ label: '变更说明', value: opening, wide: true })
  }

  const summary = detailSentences.length > 0 ? detailSentences.join('。') : item.body
  const highlights: NotificationHighlight[] = []
  if (opening.includes('即时生效')) {
    highlights.push({ label: '即时生效', tone: 'info' })
  }
  if (removedNotice) {
    highlights.push({ label: '已同步移除原个人授权', tone: 'warning' })
  }

  const lead = fields.length > 0 ? `${opening}。` : item.body

  return {
    tone: 'info',
    badgeLabel: isSystemRole ? '系统角色' : '组织与角色',
    categoryLabel: '组织变更',
    title,
    summary,
    highlights,
    lead,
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
