import type { ReactNode } from 'react'
import { act, renderHook } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { useInspectionListScope } from './useInspectionListScope'

const currentWeek = vi.fn()
vi.mock('./useAttendancePermissions', () => ({ useCurrentAcademicWeek: () => currentWeek() }))

const semesters = [{ id: 'semester-current', label: '当前学期' }, { id: 'semester-old', label: '历史学期' }]
const weeks = [{ id: 'week-current', label: '当前周' }, { id: 'week-old', label: '历史周' }]

beforeEach(() => currentWeek.mockReturnValue({ data: { week: { id: 'week-current', semesterId: 'semester-current' } } }))

it('defaults to the authorized current teaching week and keeps an explicit choice when returning', () => {
  const wrapper = ({ children }: { children: ReactNode }) => <MemoryRouter>{children}</MemoryRouter>
  const { result } = renderHook(() => useInspectionListScope(semesters), { wrapper })
  expect(result.current.resolve(weeks).filters).toMatchObject({ semesterId: 'semester-current', weekId: 'week-current' })
  act(() => result.current.update({ semesterId: 'semester-old', weekId: 'week-old', page: 1, pageSize: 20 }))
  expect(result.current.resolve(weeks).filters).toMatchObject({ semesterId: 'semester-old', weekId: 'week-old' })
  currentWeek.mockReturnValue({ data: { week: { id: 'week-current', semesterId: 'semester-current' } } })
  expect(result.current.resolve(weeks).filters.weekId).toBe('week-old')
})

it('does not substitute a first semester or week when the calendar has no current week', () => {
  currentWeek.mockReturnValue({ data: { week: null } })
  const wrapper = ({ children }: { children: ReactNode }) => <MemoryRouter>{children}</MemoryRouter>
  const { result } = renderHook(() => useInspectionListScope(semesters), { wrapper })
  expect(result.current.resolve(weeks).ready).toBe(false)
  expect(result.current.resolve(weeks).filters.semesterId).toBeUndefined()
  expect(result.current.resolve(weeks).filters.weekId).toBeUndefined()
})

it('rejects a stale URL choice instead of widening the list query', () => {
  const wrapper = ({ children }: { children: ReactNode }) => <MemoryRouter initialEntries={['/?semesterId=semester-old&weekId=missing-week']}>{children}</MemoryRouter>
  const { result } = renderHook(() => useInspectionListScope(semesters), { wrapper })
  expect(result.current.resolve(weeks).invalidSelection).toBe(true)
})

it('preserves grade and student keyword filters in the authorized list scope', () => {
  const wrapper = ({ children }: { children: ReactNode }) => <MemoryRouter>{children}</MemoryRouter>
  const { result } = renderHook(() => useInspectionListScope(semesters), { wrapper })
  act(() => result.current.update({ semesterId: 'semester-current', weekId: 'week-current', grade: '2026', keyword: 'S001', page: 1, pageSize: 20 }))
  expect(result.current.resolve(weeks).filters).toMatchObject({ grade: '2026', keyword: 'S001' })
})


it('uses a representable operation default once and honors clearing it', () => {
  const wrapper = ({ children }: { children: ReactNode }) => <MemoryRouter>{children}</MemoryRouter>
  const { result } = renderHook(() => useInspectionListScope(semesters), { wrapper })
  expect(result.current.resolve(weeks, { grade: '2026' }).filters.grade).toBe('2026')
  act(() => result.current.update({ semesterId: 'semester-current', weekId: 'week-current' }))
  expect(result.current.resolve(weeks, { grade: '2026' }).filters.grade).toBeUndefined()
})

it('falls back to the latest available week without flagging invalidSelection when the implicit current week is absent', () => {
  const wrapper = ({ children }: { children: ReactNode }) => <MemoryRouter>{children}</MemoryRouter>
  const { result } = renderHook(() => useInspectionListScope(semesters), { wrapper })
  const availableWeeks = [
    { id: 'week-2', label: '第2周（2026-09-14—2026-09-20）' },
    { id: 'week-13', label: '第13周（2026-11-30—2026-12-06）' },
    { id: 'week-9', label: '第9周（2026-11-02—2026-11-08）' },
  ]
  const resolved = result.current.resolve(availableWeeks)
  expect(resolved.invalidSelection).toBe(false)
  expect(resolved.ready).toBe(true)
  expect(resolved.weekId).toBe('week-13')
})

it('does not raise invalidSelection when implicit current week has no available options, and reset clears stale URL errors', () => {
  const wrapper = ({ children }: { children: ReactNode }) => <MemoryRouter initialEntries={['/?semesterId=semester-current&weekId=missing-week']}>{children}</MemoryRouter>
  const { result } = renderHook(() => useInspectionListScope(semesters), { wrapper })
  const availableWeeks = [{ id: 'week-13', label: '第13周（2026-11-30—2026-12-06）' }]
  expect(result.current.resolve(availableWeeks).invalidSelection).toBe(true)
  act(() => result.current.update({ page: 1, pageSize: 20 }))
  expect(result.current.resolve(availableWeeks).invalidSelection).toBe(false)
  expect(result.current.resolve(availableWeeks).weekId).toBe('week-13')
  expect(result.current.resolve([]).invalidSelection).toBe(false)
  expect(result.current.resolve([]).weekId).toBeUndefined()
})
