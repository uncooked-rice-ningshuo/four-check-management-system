import { describe, expect, it } from 'vitest'
import type { InboxItem } from '../../shared/api/inboxApi'
import {
  formatFullTime,
  formatRelativeTime,
  formatShortTime,
  presentNotification,
} from './notificationPresentation'

describe('notificationPresentation', () => {
  it('safely handles malformed date strings without throwing RangeError', () => {
    expect(formatShortTime('not-a-date')).toBe('not-a-date')
    expect(formatFullTime('not-a-date')).toBe('not-a-date')
    expect(formatRelativeTime('not-a-date')).toBe('not-a-date')

    const item: InboxItem = {
      id: '101',
      category: 'discipline',
      caseId: 'case-1',
      eventStatus: 'PENDING',
      discipline: {
        studentName: '张三',
        studentNumber: '20230001',
        className: '计科2301',
        tier: '警告',
        dueAt: 'invalid-due-at',
        caseStatus: 'PENDING',
      },
      body: '待核对档位：警告。',
      createdAt: 'invalid-created-at',
      read: false,
    }

    const view = presentNotification(item)
    expect(view.title).toBe('处分待核对 · 张三 · 计科2301')
    expect(view.highlights).toContainEqual({ label: '截止 invalid-due-at', tone: 'warning' })
    expect(view.summary).toContain('截止 invalid-due-at')
  })

  it('formats valid Beijing timestamps consistently', () => {
    expect(formatShortTime('2026-11-22T02:05:00Z')).toBe('11-22 10:05')
  })
})
