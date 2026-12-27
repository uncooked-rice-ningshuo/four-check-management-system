import { Fragment, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Icon, TypeIcon } from '../../shared/Icon'
import type { InspectionType, RecordItem } from './Entry'
import { groupQuery, weekDates } from './optionsApi'
import './readout.css'

const resultNames: Record<string, string> = {
  EXCELLENT: '优秀',
  QUALIFIED: '合格',
  UNQUALIFIED: '不合格',
}
const states: Record<string, string> = {
  DRAFT: '草稿',
  PENDING_REVIEW: '待审核',
  RETURNED: '已退回',
  CONFIRMED: '已确认',
  LOCKED: '已锁定',
}
export function Status({ value }: { value: string }) {
  return (
    <span className="state" data-status={value}>
      {states[value] ?? value}
    </span>
  )
}
function period(value: unknown) {
  return typeof value === 'string'
    ? value.replace(/^(\d+)-(\d+)$/, (_, a, b) =>
        a === b ? '第 ' + a + ' 节' : '第 ' + a + '–' + b + ' 节',
      )
    : ''
}
function result(value: unknown) {
  return typeof value === 'string' ? (resultNames[value] ?? value) : ''
}
type Rows = [string, unknown][]
function Facts({ rows }: { rows: Rows }) {
  return (
    <dl className="inspection-facts">
      {rows.map(([label, value]) =>
        typeof value === 'number' || (typeof value === 'string' && value.trim()) ? (
          <Fragment key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </Fragment>
        ) : null,
      )}
    </dl>
  )
}
export function Overview({
  type,
  badge,
  rows,
}: {
  type: InspectionType
  badge: ReactNode
  rows: Rows
}) {
  return (
    <section className="panel inspection-source">
      <div className="source-title">
        <TypeIcon code={type.code} />
        <h2>{type.name}</h2>
        {badge}
      </div>
      <Facts rows={rows} />
    </section>
  )
}
export function RecordReadout({ item, type }: { item: RecordItem; type: InspectionType }) {
  const context = { typeCode: item.typeCode, purpose: 'view' }
  const terms = useQuery(groupQuery({ ...context, kind: 'semesters' }, type.canView))
  const weeks = useQuery(
    groupQuery({ ...context, kind: 'weeks', semesterId: item.semesterId }, type.canView),
  )
  const term = terms.data?.find((o) => o.id === item.semesterId)?.label
  const week = weeks.data?.find((o) => o.id === item.weekId)?.label
  const d = item.details
  return (
    <>
      <Overview
        type={type}
        badge={<Status value={item.status} />}
        rows={[
          ['学生', item.studentName],
          ['班级', item.className],
          ['学期', term?.split(' / ').at(-1)],
          ['周次', weekDates(week)?.name ?? week],
        ]}
      />
      <section className="panel readout">
        <h2>
          <Icon name="calendar" />
          检查信息
        </h2>
        <Facts
          rows={[
            ['检查日期', d.date],
            ['检查时间', d.period ? undefined : d.time],
            ['上课节次', period(d.period)],
            ['课程', item.currentCourseName],
            ['教室', item.currentClassroomName],
            ['宿舍', item.currentDormitoryName],
            ['检查轮次', d.round],
            ['旷课学时', d.absenceHours],
            ['检查结果', result(d.result)],
            ['情况说明', d.description],
            ['备注', d.remark || '无'],
          ]}
        />
      </section>
    </>
  )
}
type Snapshot = {
  studentName: string
  className: string
  date: string
  objectName: string
  courseName: string
  period: string
  status?: string
  result: string
}
export function Summary({ item, navigable }: { item: RecordItem | Snapshot; navigable?: boolean }) {
  const data = 'details' in item ? item.details : item
  const place =
    'details' in item
      ? [item.currentCourseName, item.currentClassroomName, item.currentDormitoryName]
      : [item.courseName, item.objectName]
  const time = [data.date, period(data.period), result(data.result)]
    .filter((x) => typeof x === 'string' && x)
    .join(' · ')
  return (
    <span className="record-summary">
      <span className="summary-name">
        <strong>{item.studentName || '检查记录'}</strong>
        {item.status && <Status value={item.status} />}
        {navigable && <Icon name="next" />}
      </span>
      {item.className && <span>{item.className}</span>}
      {time && (
        <span className="row-meta">
          <Icon name="calendar" />
          {time}
        </span>
      )}
      {place.some(Boolean) && (
        <span className="row-meta">
          <Icon name="pin" />
          {place.filter(Boolean).join(' · ')}
        </span>
      )}
    </span>
  )
}
