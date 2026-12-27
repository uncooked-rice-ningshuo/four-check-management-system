import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { groupQuery, currentTerm } from './optionsApi'
import type { Filters } from './Filters'
// Freeze the first authorized calendar result, including an explicit empty choice.
export function useListFilters(
  code: string,
  mode: 'submit' | 'records' | 'submissions',
  canView: boolean,
  currentWeek?: { semesterId: string; id: string } | null,
) {
  const [weekAtOpen] = useState(currentWeek)
  const [filters, setFilters] = useState<Filters | null>(null)
  const active = filters === null && (mode !== 'submissions' || canView)
  const context = { typeCode: code, purpose: mode === 'submit' ? 'submit' : 'view' }
  const terms = useQuery(groupQuery({ ...context, kind: 'semesters' }, active))
  const semester = currentTerm(terms.data ?? [], weekAtOpen?.semesterId)
  const semesterId = semester?.id
  const needWeeks = active && !!semesterId && !!weekAtOpen
  const weeks = useQuery(groupQuery({ ...context, kind: 'weeks', semesterId }, needWeeks))
  const week = needWeeks ? weeks.data?.find((x) => x.id === weekAtOpen.id) : undefined
  const needDept = mode === 'submit' && !!week
  const departments = useQuery(
    groupQuery({ ...context, kind: 'departments', semesterId, weekId: week?.id }, needDept),
  )
  const queries = [
    ...(active ? [terms] : []),
    ...(needWeeks ? [weeks] : []),
    ...(needDept ? [departments] : []),
  ]
  const error = queries.find((q) => q.isError)
  if (!filters && !queries.some((q) => q.isPending || q.isError))
    setFilters(
      active
        ? {
            semester,
            week,
            department:
              needDept && departments.data?.length === 1 ? departments.data[0] : undefined,
          }
        : {},
    )
  return { filters: filters ?? {}, setFilters, initialized: !!filters, error }
}
