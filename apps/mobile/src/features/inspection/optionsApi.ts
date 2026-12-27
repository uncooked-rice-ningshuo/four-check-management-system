import { ApiError } from '@four-check/http-client'
import { request } from '../../shared/api/session'
export type Option = {
  id: string
  label: string
  currentSemester?: boolean
  grade?: string
  majorName?: string
  facultyName?: string
  classId?: string
  className?: string
  attendancePenaltyMultiplier?: number
}
export type Params = Record<string, string | number | undefined>
export function queryString(params: Params) {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== '') p.set(k, String(v))
  return p.toString()
}
export async function options(context: boolean, params: Params, keyword = ''): Promise<Option[]> {
  const result: Option[] = []
  for (let page = 1; page <= 10000; page++) {
    const query = { ...params, page, pageSize: params.kind === 'courses' ? 50 : 200 }
    const data: unknown = keyword
      ? await request('/options/search', {
          method: 'POST',
          body: JSON.stringify({ ...query, keyword }),
        })
      : await request(`/${context ? 'context-options' : 'entry-options'}?${queryString(query)}`)
    if (
      !data ||
      typeof data !== 'object' ||
      !('items' in data) ||
      !Array.isArray(data.items) ||
      !('total' in data) ||
      typeof data.total !== 'number' ||
      !('page' in data) ||
      data.page !== page ||
      !data.items.every(
        (x) =>
          x &&
          typeof x.id === 'string' &&
          typeof x.label === 'string' &&
          (x.currentSemester === undefined || typeof x.currentSemester === 'boolean'),
      )
    )
      throw new ApiError(502, 'INVALID_RESPONSE', '选项数据不完整，请重试。')
    result.push(...(data.items as Option[]))
    if (result.length === data.total) {
      if (params.kind === 'weeks')
        result.sort((a, b) => a.label.localeCompare(b.label, 'zh-CN', { numeric: true }))
      return result
    }
    if (!data.items.length || result.length > data.total)
      throw new ApiError(502, 'INVALID_RESPONSE', '选项数据不完整，请重试。')
  }
  throw new ApiError(502, 'INVALID_RESPONSE', '选项数据过多，请联系管理员。')
}

// Legacy responses without hierarchy metadata remain selectable.
export function classPath(item: Option) {
  const grade = item.grade?.replace(/级$/, '')
  return [
    grade ? grade + '级' : '其他年级',
    [item.facultyName, item.majorName].filter(Boolean).join(' · ') || '未分专业',
  ]
}

export function groupQuery(params: Params, enabled: boolean) {
  return { queryKey: ['options', true, params, ''], queryFn: () => options(true, params), enabled }
}

// The mobile API supplies the inclusive academic week in its display label.
export function weekDates(label?: string) {
  const parts = label?.match(/^(第\d+周)（(\d{4}-\d{2}-\d{2})—(\d{4}-\d{2}-\d{2})）$/)
  if (!parts || parts[2] > parts[3]) return
  return { name: parts[1], start: parts[2], end: parts[3] }
}

export function currentTerm(items: Option[], semesterId?: string) {
  if (semesterId) return items.find((x) => x.id === semesterId)
  const active = items.filter((x) => x.currentSemester)
  return active.length === 1 ? active[0] : undefined
}
