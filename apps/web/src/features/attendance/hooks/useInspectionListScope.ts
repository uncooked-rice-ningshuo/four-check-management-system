import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import type { InspectionQuery, InspectionOption } from '../../../shared/api/inspectionOptionsApi'
import { useCurrentAcademicWeek } from './useAttendancePermissions'

const filterKeys = ['departmentId', 'classId', 'grade', 'keyword', 'status', 'source', 'sort'] as const

function latestWeekOption(weeks?: InspectionOption[]): string | undefined {
  if (!weeks || weeks.length === 0) return undefined
  let best = weeks[0]
  let bestNo = Number(best.label.match(/第(\d+)周/)?.[1] ?? NaN)
  for (const item of weeks.slice(1)) {
    const no = Number(item.label.match(/第(\d+)周/)?.[1] ?? NaN)
    if (!Number.isNaN(no) && (Number.isNaN(bestNo) || no > bestNo)) {
      best = item
      bestNo = no
    }
  }
  return best.id
}

/** Keep an explicit list choice in the URL; use the work week only when no choice exists. */
export function useInspectionListScope(semesters?: InspectionOption[]) {
  const currentWeek = useCurrentAcademicWeek()
  const [search, setSearch] = useSearchParams()
  const [draftSemester, setDraftSemester] = useState<string | undefined>()
  const requestedSemester = search.get('semesterId')
  const defaultSemester = currentWeek.data?.week?.semesterId
  const candidateSemester = requestedSemester ?? defaultSemester
  const matchedSemester = semesters?.some(item => item.id === candidateSemester) ? candidateSemester : undefined
  const semesterId = matchedSemester ?? (!requestedSemester && defaultSemester ? semesters?.[0]?.id : undefined)
  const invalidSemester = !!semesters && !!requestedSemester && !matchedSemester
  const page = Number(search.get('page'))
  const pageSize = Number(search.get('pageSize'))
  const resolve = (weeks?: InspectionOption[], defaults?: { classId?: string; grade?: string }) => {
    const requestedWeek = search.get('weekId')
    const weekForSemester = currentWeek.data?.week && currentWeek.data.week.semesterId === semesterId ? currentWeek.data.week.id : undefined
    const candidateWeek = requestedWeek ?? weekForSemester
    const matchedWeek = weeks?.some(item => item.id === candidateWeek) ? candidateWeek : undefined
    const weekId = matchedWeek ?? (!requestedWeek && defaultSemester ? latestWeekOption(weeks) : undefined)
    const invalidWeek = !!weeks && !!requestedWeek && !matchedWeek
    const invalidSelection = invalidSemester || invalidWeek
    const filters: InspectionQuery = {
      semesterId, weekId,
      page: Number.isInteger(page) && page > 0 ? page : 1,
      pageSize: Number.isInteger(pageSize) && pageSize > 0 ? pageSize : 20,
    }
    for (const key of filterKeys) filters[key] = search.get(key) ?? undefined
    if (!search.has('filtersApplied') && !filterKeys.some(key => search.has(key))) Object.assign(filters, defaults)
    if (filters.sort === undefined) filters.sort = 'occurredAtDesc'
    return { weekId, filters, ready: !!semesterId && !!weekId, invalidSelection }
  }
  const update = (values: InspectionQuery) => {
    const next = new URLSearchParams()
    for (const [key, value] of Object.entries(values)) if (value !== undefined && value !== '') next.set(key, String(value))
    next.set('filtersApplied', '1')
    setSearch(next)
    setDraftSemester(undefined)
  }
  return {
    currentWeek, semesterId, resolve, update,
    optionSemesterId: draftSemester === undefined ? semesterId : draftSemester,
    setDraftSemester,
  }
}
