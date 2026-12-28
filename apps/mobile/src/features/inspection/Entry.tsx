import { InspectionDate } from './InspectionDate'
import { currentTerm, groupQuery, weekDates } from './optionsApi'
import { PeriodRange } from './PeriodRange'
import { ConfirmSheet } from '../../shared/Sheet'
import { Picker } from '../../shared/Picker'
import { PageHeader } from '../../shared/PageHeader'
import { Icon } from '../../shared/Icon'
import { useEffect, useState, type FormEvent } from 'react'
import { ApiError } from '@four-check/http-client'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { request } from '../../shared/api/session'
import { setEntryDirty } from './navigationGuard'
import { Choice } from './options'
import { Snippets } from './Snippets'
import { inspectionDetails } from './details'
import { Recovery } from './Recovery'
import { remember, forget } from '../operations/pending'
import { bindOperation, newOperation, type Operation, type Receipt } from '../operations/operation'
const results = [
  { id: 'QUALIFIED', label: '合格' },
  { id: 'EXCELLENT', label: '优秀' },
  { id: 'UNQUALIFIED', label: '不合格' },
]
export type InspectionType = {
  id: string
  code: string
  name: string
  canEnter: boolean
  canView: boolean
  canSubmit: boolean
  canReadBatches: boolean
}
export type RecordItem = {
  id: string
  semesterId: string
  weekId: string
  departmentId: string
  inspectionTypeId: string
  attributionMode: string
  typeCode: string
  details: Record<string, unknown>
  studentName: string
  className: string
  status: string
  rowVersion: number
  canEdit: boolean
  currentDormitoryAreaId?: string
  currentDormitoryBuildingId?: string
  currentDormitoryName?: string
  currentCourseName?: string
  currentClassroomName?: string
  responsibleStudents?: {
    id: string
    label: string
  }[]
  responsibleClasses?: {
    id: string
    label: string
  }[]
  responsibleDormitories?: {
    id: string
    label: string
  }[]
}
const ADMIN = '00000000-0000-0000-0000-000000000000'
const text = (v: unknown) => (typeof v === 'string' ? v : '')
const first = (v: unknown) => (Array.isArray(v) && typeof v[0] === 'string' ? v[0] : '')
export function Entry({
  type,
  isSuperAdmin,
  currentWeek,
  record: latest,
  reload,
  readFailed,
  onBack,
  onView,
}: {
  type: InspectionType
  isSuperAdmin: boolean
  reload?: () => Promise<void>
  readFailed?: boolean
  currentWeek?: { id: string; semesterId: string } | null
  record?: RecordItem
  onBack: () => void
  onView?: (id: string) => void
}) {
  // Always submit the version that initialized these fields, never the
  // version of a background refetch paired with the previous form values.
  const [record] = useState(latest)
  const [conflict, setConflict] = useState(false)
  const stale = !!record && (readFailed || conflict || record.rowVersion !== latest?.rowVersion)
  const initial = record?.details ?? {}
  // Snapshot the default once. A profile refresh must never reassign a draft.
  const [chosenSemester, setSemester] = useState(record?.semesterId ?? currentWeek?.semesterId),
    [chosenWeek, setWeek] = useState(record?.weekId ?? currentWeek?.id ?? ''),
    [departmentId, setDepartment] = useState(
      record?.departmentId ||
        (record?.attributionMode === 'ADMINISTRATOR' || (!record && isSuperAdmin) ? ADMIN : ''),
    )
  const [classId, setClass] = useState(text(initial.classId) || first(initial.responsibleClassIds)),
    [studentId, setStudent] = useState(
      text(initial.studentId) || first(initial.responsibleStudentIds),
    ),
    [studentClassName, setStudentClassName] = useState(record?.className ?? '')
  const [area, setArea] = useState(record?.currentDormitoryAreaId ?? ''),
    [building, setBuilding] = useState(record?.currentDormitoryBuildingId ?? ''),
    [dorm, setDorm] = useState(text(initial.dormitoryId) || first(initial.responsibleDormitoryIds))
  const [course, setCourse] = useState(text(initial.courseId)),
    [classroom, setClassroom] = useState(text(initial.classroomId)),
    [date, setDate] = useState(text(initial.date)),
    [result, setResult] = useState(text(initial.result)),
    [description, setDescription] = useState(text(initial.description)),
    [remark, setRemark] = useState(text(initial.remark)),
    [reason, setReason] = useState('')
  const match = /^(?:第)?(10|[1-9])(?:[-—－](10|[1-9]))?(?:节)?$/.exec(
    text(initial.period).replace(/\s/g, ''),
  )
  const parts = match ? [match[1], match[2] || match[1]] : []
  const [start, setStart] = useState(parts[0] ?? ''),
    [end, setEnd] = useState(parts[1] ?? '')
  const [saved, setSaved] = useState(false),
    [savedId, setSavedId] = useState('')
  const [pending, setPending] = useState<Operation | null>(null),
    [busy, setBusy] = useState(false),
    [message, setMessage] = useState(''),
    [dirty, setDirty] = useState(false)
  const [confirmReload, setConfirmReload] = useState(false)
  function markDirty() {
    setEntryDirty(true)
    setDirty(true)
  }
  useEffect(() => () => setEntryDirty(false), [])
  useEffect(() => {
    const warn = (event: BeforeUnloadEvent) => {
      if (dirty || pending) {
        event.preventDefault()
        event.returnValue = ''
      }
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty, pending])
  const client = useQueryClient()
  const context = { typeCode: type.code, purpose: 'entry', recordId: record?.id }
  const semesters = useQuery(groupQuery({ ...context, kind: 'semesters' }, true))
  if (chosenSemester === undefined && semesters.data)
    setSemester(currentTerm(semesters.data)?.id ?? '')
  const semesterId = semesters.data?.some((item) => item.id === chosenSemester)
    ? (chosenSemester ?? '')
    : ''
  const weeks = useQuery(groupQuery({ ...context, kind: 'weeks', semesterId }, !!semesterId))
  const weekId = semesterId && weeks.data?.some((item) => item.id === chosenWeek) ? chosenWeek : ''
  const week = weekDates(weeks.data?.find((item) => item.id === weekId)?.label)
  const schedule = useQuery({
    queryKey: ['morning-schedule', weekId],
    queryFn: async () => {
      const value = await request<{
        plannedDates: string[]
      }>(`/morning-schedule/${weekId}`)
      if (
        !value ||
        !Array.isArray(value.plannedDates) ||
        !value.plannedDates.every((d) => typeof d === 'string')
      )
        throw new Error('计划数据不完整')
      return value
    },
    enabled: type.code === 'MORNING_ATTENDANCE' && !!weekId,
  })
  const courseType = ['ATTENDANCE_RATE', 'UNATTENDED_CLASSROOM'].includes(type.code),
    hygiene = type.code.includes('HYGIENE'),
    dormType = ['LATE_RETURN', 'DORMITORY_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE'].includes(type.code),
    classHygiene = type.code === 'CLASSROOM_HYGIENE'
  const ready = !!semesterId && !!weekId && !!departmentId
  const scope = {
    semesterId,
    weekId,
    departmentId,
    inspectionTypeId: type.id,
    recordId: record?.id,
  }
  const morning = type.code === 'MORNING_ATTENDANCE'
  const planned = morning ? schedule.data?.plannedDates : undefined
  const oldMulti =
    record &&
    ((Array.isArray(initial.responsibleStudentIds) && initial.responsibleStudentIds.length > 1) ||
      (Array.isArray(initial.responsibleClassIds) && initial.responsibleClassIds.length > 1) ||
      (Array.isArray(initial.responsibleDormitoryIds) &&
        initial.responsibleDormitoryIds.length > 1))
  function clearDetails() {
    setClass('')
    setStudent('')
    setStudentClassName('')
    setArea('')
    setBuilding('')
    setDorm('')
    setCourse('')
    setClassroom('')
    setDate('')
    setResult('')
    setDescription('')
    setRemark('')
    setStart('')
    setEnd('')
    setReason('')
  }
  function done(receipt: Receipt) {
    if (pending) forget(pending)
    setPending(null)
    if (receipt.outcome === 'APPLIED') {
      setEntryDirty(false)
      setDirty(false)
      void client.invalidateQueries()
      setMessage('保存成功。')
      if (record) onBack()
      else {
        setSavedId(receipt.resourceId ?? '')
        setSaved(true)
      }
    } else setMessage('本次操作未执行，可以修改后重新保存。')
  }
  async function save(e: FormEvent) {
    e.preventDefault()
    if (pending || busy || oldMulti || stale) return
    if (
      !ready ||
      !classId ||
      !studentId ||
      (dormType && !dorm) ||
      (classHygiene && !classroom) ||
      (courseType && (!course || !classroom)) ||
      (hygiene && !result)
    ) {
      setMessage('请补全检查范围、对象和检查信息。')
      return
    }
    if (!week || !date || date < week.start || date > week.end) {
      setMessage('请选择录入周次内的检查日期。')
      return
    }
    if (record && !reason.trim()) {
      setMessage('请填写修改原因，不能只输入空格。')
      return
    }
    if (
      type.code === 'MORNING_ATTENDANCE' &&
      (!schedule.data ||
        !Array.isArray(schedule.data.plannedDates) ||
        !schedule.data.plannedDates.includes(date))
    ) {
      setMessage('请选择早签计划中的日期，或重试加载计划。')
      return
    }
    if (hygiene && result === 'UNQUALIFIED' && !description.trim()) {
      setMessage('不合格时请填写情况说明。')
      return
    }
    if (courseType && (!start || !end || Number(end) < Number(start))) {
      setMessage('请选择有效的开始和结束节次。')
      return
    }
    const details = inspectionDetails(type.code, {
      classId,
      studentId,
      dormitoryId: dorm,
      classroomId: classroom,
      courseId: course,
      date,
      result,
      description,
      remark,
      start,
      end,
    })
    const body = {
      record: {
        semesterId,
        weekId,
        inspectionTypeId: type.id,
        departmentId: departmentId === ADMIN ? '' : departmentId,
        ...(departmentId === ADMIN && isSuperAdmin ? { attributionMode: 'ADMINISTRATOR' } : {}),
        details,
      },
      ...(record ? { version: record.rowVersion, reason } : {}),
    }
    const operation = newOperation(
      record ? 'UPDATE' : 'CREATE',
      record ? `/inspections/${record.id}` : '/inspections',
      record ? 'PATCH' : 'POST',
      body,
      record?.id,
    )
    remember(operation)
    setBusy(true)
    setMessage('')
    try {
      const receipt = await bindOperation(operation).execute()
      forget(operation)
      done(receipt)
    } catch (error) {
      if (
        error instanceof ApiError &&
        error.status < 500 &&
        ![401, 408, 429].includes(error.status)
      ) {
        forget(operation)
        if (error.code === 'VERSION_CONFLICT') setConflict(true)
        setMessage(error.message)
      } else setPending(operation)
    } finally {
      setBusy(false)
    }
  }
  if (saved)
    return (
      <>
        <PageHeader title="草稿已保存" backLabel="返回检查类型" onBack={onBack} />
        <section className="panel success">
          <Icon name="check" />
          <p>已保存，尚未送审。请在待提交中核对后送审。</p>
          <p>
            {studentClassName || '已选班级'} · {date}{' '}
            {start && end ? `· 第 ${start}–${end} 节` : ''}
          </p>
          <div className="actions">
            <button
              className="primary"
              onClick={() => {
                clearDetails()
                setSaved(false)
                setMessage('')
              }}
            >
              继续录入
            </button>
            {savedId && type.canView && onView && (
              <button onClick={() => onView(savedId)}>查看已保存记录</button>
            )}
          </div>
        </section>
      </>
    )
  return (
    <>
      <PageHeader
        title={(record ? '编辑' : '新增') + type.name}
        backLabel="返回"
        onBack={onBack}
        disabled={!!pending || busy}
      />
      {stale && !pending && !busy && (
        <section role="alert" className="panel">
          {confirmReload && (
            <ConfirmSheet
              title="重新加载记录？"
              message="当前未保存的修改将被放弃。"
              action="确认重新加载"
              cancel={() => setConfirmReload(false)}
              confirm={() => {
                setConfirmReload(false)
                void reload?.()
              }}
            />
          )}
          <p>
            {readFailed
              ? '暂时无法核实记录，请重新加载。'
              : '记录已在其他页面修改。当前输入已保留，请重新加载后核对。'}
          </p>
          <button
            type="button"
            onClick={() => {
              if (dirty) setConfirmReload(true)
              else void reload?.()
            }}
          >
            重新加载记录
          </button>
        </section>
      )}
      {oldMulti && (
        <p role="alert" className="error">
          历史记录包含多个责任对象，请到管理网页办理。
        </p>
      )}
      {pending && <Recovery operation={pending} onDone={done} />}
      <form className="entry" onSubmit={save} onChange={markDirty}>
        <fieldset disabled={!!pending || busy}>
          <section className="panel">
            <h2>
              <Icon name="calendar" />
              检查范围
            </h2>
            <Picker
              label="录入学期"
              value={semesterId}
              items={semesters.data ?? []}
              disabled={semesters.isPending || semesters.isError}
              placeholder={
                semesters.isPending ? '正在加载…' : semesters.isError ? '加载失败' : '请选择'
              }
              change={(item) => {
                if (!item || item.id === semesterId) return
                markDirty()
                setSemester(item.id)
                setWeek('')
                setDepartment(!record && isSuperAdmin ? ADMIN : '')
                clearDetails()
              }}
            />
            {semesters.isError && (
              <button type="button" onClick={() => void semesters.refetch()}>
                重试加载学期
              </button>
            )}
            <Picker
              label="录入周次"
              value={weekId}
              items={weeks.data ?? []}
              disabled={!semesterId || weeks.isPending || weeks.isError}
              placeholder={
                !semesterId
                  ? '请先选择上级范围'
                  : weeks.isPending
                    ? '正在加载…'
                    : weeks.isError
                      ? '加载失败'
                      : '请选择'
              }
              change={(item) => {
                if (!item || item.id === weekId) return
                markDirty()
                setWeek(item.id)
                setDepartment(!record && isSuperAdmin ? ADMIN : '')
                clearDetails()
              }}
            />
            {!record && semesterId && !weekId && weeks.isSuccess && <p>请手动选择录入周次。</p>}
            {weeks.isError && (
              <button type="button" onClick={() => void weeks.refetch()}>
                重试加载周次
              </button>
            )}
            {!record && isSuperAdmin ? (
              <p className="admin-scope">
                录入归属<span>管理员通道</span>
              </p>
            ) : (
              <Choice
                onPick={markDirty}
                autoSingle
                label="录入归属"
                value={departmentId}
                onChange={(v) => {
                  setDepartment(v)
                  clearDetails()
                }}
                context
                enabled={!!weekId}
                params={{ ...context, kind: 'departments', semesterId, weekId }}
              />
            )}
          </section>
          <section className="panel">
            <h2>
              <Icon name="person" />
              检查对象
            </h2>
            {dormType && (
              <>
                <Choice
                  onPick={markDirty}
                  label="宿舍区"
                  value={area}
                  onChange={(v) => {
                    setArea(v)
                    setBuilding('')
                    setDorm('')
                    setStudent('')
                    setClass('')
                    setStudentClassName('')
                  }}
                  context={false}
                  enabled={ready}
                  params={{ ...scope, kind: 'dormitory-areas' }}
                />
                <Choice
                  onPick={markDirty}
                  label="宿舍楼"
                  value={building}
                  onChange={(v) => {
                    setBuilding(v)
                    setDorm('')
                    setStudent('')
                    setClass('')
                    setStudentClassName('')
                  }}
                  context={false}
                  enabled={ready && !!area}
                  params={{ ...scope, kind: 'dormitory-buildings', dormitoryAreaId: area }}
                />
                <Choice
                  onPick={markDirty}
                  fallback={
                    record && dorm
                      ? {
                          id: dorm,
                          label:
                            record.currentDormitoryName ||
                            record.responsibleDormitories?.[0]?.label ||
                            '原寝室',
                        }
                      : undefined
                  }
                  label={type.code === 'PUBLIC_DORMITORY_HYGIENE' ? '责任寝室' : '寝室'}
                  value={dorm}
                  onChange={(v) => {
                    setDorm(v)
                    setStudent('')
                    setClass('')
                    setStudentClassName('')
                  }}
                  context={false}
                  enabled={ready && !!building}
                  params={{
                    ...scope,
                    kind:
                      type.code === 'PUBLIC_DORMITORY_HYGIENE'
                        ? 'responsible-dormitories'
                        : 'dormitory-objects',
                    dormitoryAreaId: area,
                    dormitoryBuildingId: building,
                  }}
                />
              </>
            )}
            {!dormType && (
              <Choice
                onPick={markDirty}
                fallback={
                  record && classId
                    ? {
                        id: classId,
                        label:
                          record.className || record.responsibleClasses?.[0]?.label || '原班级',
                      }
                    : undefined
                }
                label={hygiene ? '责任学生班级' : '学生班级'}
                value={classId}
                onChange={(v) => {
                  setClass(v)
                  setStudent('')
                  if (classHygiene) setClassroom('')
                }}
                context={false}
                enabled={ready}
                params={{ ...scope, kind: 'classes' }}
              />
            )}
            {classHygiene && (
              <Choice
                onPick={markDirty}
                fallback={
                  record && classroom
                    ? { id: classroom, label: record.currentClassroomName || '原教室' }
                    : undefined
                }
                label="教室"
                value={classroom}
                onChange={setClassroom}
                context={false}
                enabled={ready && !!classId}
                params={{ ...scope, kind: 'classroom-objects', classId }}
              />
            )}
            <Choice
              onPick={markDirty}
              fallback={
                record && studentId
                  ? {
                      id: studentId,
                      label:
                        record.studentName || record.responsibleStudents?.[0]?.label || '原学生',
                    }
                  : undefined
              }
              label={hygiene ? '责任学生' : '学生'}
              value={studentId}
              onChange={(next) => {
                if (next !== studentId) markDirty()
                setStudent(next)
              }}
              onOption={(o) => {
                if (dormType) {
                  setClass(o?.classId ?? '')
                  setStudentClassName(o?.className ?? '')
                }
              }}
              context={false}
              enabled={ready && (dormType ? !!dorm : !!classId)}
              params={{
                ...scope,
                kind: 'students',
                ...(dormType ? { dormitoryId: dorm } : { classId }),
              }}
            />
            {dormType && <p>学生班级：{studentClassName || '选择学生后显示'}</p>}
          </section>
          <section className="panel">
            <h2>
              <Icon name="records" />
              检查信息
            </h2>
            {courseType && (
              <>
                <Choice
                  onPick={markDirty}
                  fallback={
                    record && course
                      ? { id: course, label: record.currentCourseName || '原课程' }
                      : undefined
                  }
                  label="课程"
                  value={course}
                  onChange={setCourse}
                  context={false}
                  enabled={ready}
                  params={{ ...scope, kind: 'courses' }}
                />
                <Choice
                  onPick={markDirty}
                  fallback={
                    record && classroom
                      ? { id: classroom, label: record.currentClassroomName || '原教室' }
                      : undefined
                  }
                  label="教室"
                  value={classroom}
                  onChange={setClassroom}
                  context={false}
                  enabled={ready}
                  params={{ ...scope, kind: 'classrooms' }}
                />
                <PeriodRange
                  start={start}
                  end={end}
                  change={(first, last) => {
                    markDirty()
                    setStart(first)
                    setEnd(last)
                  }}
                />
                {type.code === 'ATTENDANCE_RATE' && (
                  <p>
                    旷课学时：
                    {start && end && Number(end) >= Number(start)
                      ? Number(end) - Number(start) + 1
                      : '请选择节次'}
                  </p>
                )}
              </>
            )}
            {type.code === 'EVENING_SELF_STUDY' && (
              <>
                <Choice
                  onPick={markDirty}
                  label="教室（选填）"
                  value={classroom}
                  onChange={setClassroom}
                  context={false}
                  required={false}
                  enabled={ready}
                  params={{ ...scope, kind: 'classrooms' }}
                />
                <p>固定第 9–10 节，缺勤两学时。</p>
              </>
            )}
            {type.code === 'MORNING_ATTENDANCE' && weekId && (
              <p>
                {schedule.isPending
                  ? '正在加载早签计划…'
                  : schedule.isError
                    ? '早签计划加载失败，请重试。'
                    : `本周计划日期：${schedule.data.plannedDates.join('、') || '无'}`}{' '}
                {schedule.isError && (
                  <button type="button" onClick={() => void schedule.refetch()}>
                    重试
                  </button>
                )}
              </p>
            )}
            <InspectionDate
              key={weekId}
              week={week}
              value={date}
              planned={planned}
              disabledReason={
                !weekId
                  ? '请先选择录入周次'
                  : !week
                    ? '周次日期不可用'
                    : morning && !planned?.length
                      ? '暂无可选计划日期'
                      : ''
              }
              change={(next) => {
                markDirty()
                setDate(next)
              }}
            />
            {hygiene && (
              <>
                <Picker
                  label="检查结果"
                  items={results}
                  value={result}
                  change={(item) => {
                    if (item) {
                      markDirty()
                      setResult(item.id)
                    }
                  }}
                />
                <label>
                  情况说明
                  <textarea
                    value={description}
                    onChange={(e) => setDescription(e.target.value)}
                    required={result === 'UNQUALIFIED'}
                    maxLength={500}
                  />
                </label>
                <Snippets
                  scope={scope}
                  enabled={ready}
                  onChoose={(text) => {
                    markDirty()
                    setDescription((previous) =>
                      (previous ? `${previous}；${text}` : text).slice(0, 500),
                    )
                  }}
                />
              </>
            )}
            <label>
              备注
              <textarea
                value={remark}
                onChange={(e) => setRemark(e.target.value)}
                maxLength={500}
              />
            </label>
            {record && (
              <label>
                修改原因
                <textarea
                  required
                  value={reason}
                  onChange={(e) => setReason(e.target.value)}
                  maxLength={255}
                />
              </label>
            )}
          </section>
          {message && <p role="status">{message}</p>}
          <div className="save-bar">
            <button
              className="primary task-action"
              disabled={
                busy ||
                !!pending ||
                !!oldMulti ||
                stale ||
                !ready ||
                !week ||
                !date ||
                !classId ||
                !studentId ||
                (type.code === 'MORNING_ATTENDANCE' && !schedule.data)
              }
            >
              {busy ? '保存中…' : '保存记录'}
            </button>
          </div>
        </fieldset>
      </form>
    </>
  )
}
