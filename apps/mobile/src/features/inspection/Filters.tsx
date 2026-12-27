import { Picker } from '../../shared/Picker'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Sheet } from '../../shared/Sheet'
import { Icon, TypeIcon } from '../../shared/Icon'
import { classPath, groupQuery, weekDates, type Option } from './optionsApi'

export type Filters = {
  semester?: Option
  week?: Option
  department?: Option
  studentClass?: Option
}

function Group({
  title,
  items,
  current,
  choose,
  optional = false,
}: {
  title: string
  items: Option[]
  current?: Option
  choose: (next?: Option) => void
  optional?: boolean
}) {
  return (
    <section className="filter-group" aria-label={title}>
      <h3>{title}</h3>
      {optional && (
        <button type="button" aria-pressed={!current} onClick={() => choose()}>
          全部
        </button>
      )}
      {items.map((item) => (
        <button
          key={item.id}
          type="button"
          value={item.id}
          aria-pressed={item.id === current?.id}
          onClick={() => {
            if (current?.id !== item.id) choose(item)
          }}
        >
          {item.label}
        </button>
      ))}
      {!items.length && !optional && <p>当前范围没有可选项</p>}
    </section>
  )
}
function Draft({
  initial,
  mode,
  code,
  apply,
  close,
  selected,
}: FilterProps & { close: () => void }) {
  const [draft, set] = useState(initial)
  const [confirming, confirm] = useState(false)
  const context = { typeCode: code, purpose: mode === 'submit' ? 'submit' : 'view' }
  const semesterId = draft.semester?.id,
    weekId = draft.week?.id
  const semesters = useQuery(groupQuery({ ...context, kind: 'semesters' }, true))
  const weeks = useQuery(groupQuery({ ...context, kind: 'weeks', semesterId }, !!semesterId))
  const departments = useQuery(
    groupQuery({ ...context, kind: 'departments', semesterId, weekId }, !!weekId),
  )
  const allowClass = mode !== 'submissions' && !!weekId && (mode !== 'submit' || !!draft.department)
  const classes = useQuery(
    groupQuery(
      { ...context, kind: 'classes', semesterId, weekId, departmentId: draft.department?.id },
      allowClass,
    ),
  )
  const groups = [
    semesters,
    ...(allowClass ? [classes] : []),
    ...(semesterId ? [weeks] : []),
    ...(weekId ? [departments] : []),
  ]
  const failed = groups.find((q) => q.isError)
  const loading = groups.some((q) => q.isPending)
  const valid =
    (!draft.studentClass || classes.data?.some((x) => x.id === draft.studentClass?.id)) &&
    (!semesterId || semesters.data?.some((x) => x.id === semesterId)) &&
    (!weekId || weeks.data?.some((x) => x.id === weekId)) &&
    (!draft.department || departments.data?.some((x) => x.id === draft.department?.id))
  const ready =
    (mode === 'submissions' && !semesterId) ||
    (!!weekId && (mode !== 'submit' || !!draft.department))
  const changed =
    initial.studentClass?.id !== draft.studentClass?.id ||
    initial.semester?.id !== semesterId ||
    initial.week?.id !== weekId ||
    initial.department?.id !== draft.department?.id
  function accept() {
    if (!ready || !valid || loading || failed) return
    if (selected && changed && !confirming) {
      confirm(true)
      return
    }
    if (changed) apply(draft)
    close()
  }
  return (
    <Sheet
      title={confirming ? '更改提交范围' : '筛选记录'}
      close={close}
      closeLabel="关闭筛选"
      footer={
        confirming ? (
          <>
            <button type="button" onClick={() => confirm(false)}>
              取消
            </button>
            <button type="button" className="primary" onClick={accept}>
              清除并应用
            </button>
          </>
        ) : (
          <>
            <button type="button" onClick={() => set({})}>
              重置
            </button>
            <button
              type="button"
              className="primary"
              disabled={!ready || !valid || loading || !!failed}
              onClick={accept}
            >
              查看结果
            </button>
          </>
        )
      }
    >
      {confirming ? (
        <p>更改范围将清除已选的 {selected} 条记录，是否继续？</p>
      ) : (
        <>
          {semesters.data && (
            <Group
              title="学期"
              items={semesters.data}
              current={draft.semester}
              choose={(semester) => set({ semester })}
              optional={mode === 'submissions'}
            />
          )}
          {semesterId && weeks.data && (
            <Group
              title="周次"
              items={weeks.data}
              current={draft.week}
              choose={(week) => set({ semester: draft.semester, week })}
            />
          )}
          {weekId && departments.data && (
            <Group
              title={mode === 'submit' ? '提交去向' : '部门'}
              items={departments.data}
              current={draft.department}
              choose={(department) => set({ ...draft, department, studentClass: undefined })}
              optional={mode !== 'submit'}
            />
          )}
          {allowClass && classes.data && (
            <Picker
              label="班级（选填）"
              path={classPath}
              value={draft.studentClass?.id ?? ''}
              items={classes.data}
              placeholder="全部班级"
              optional
              change={(studentClass) => set({ ...draft, studentClass })}
            />
          )}
          {failed ? (
            <p role="alert">
              加载失败{' '}
              <button type="button" onClick={() => void failed.refetch()}>
                重试
              </button>
            </p>
          ) : loading ? (
            <p role="status">加载中…</p>
          ) : !valid ? (
            <p role="alert">原范围已变化，请重新选择。</p>
          ) : null}
        </>
      )}
    </Sheet>
  )
}
type FilterProps = {
  initial: Filters
  mode: 'records' | 'submit' | 'submissions'
  code: string
  selected: number
  apply: (value: Filters) => void
}
export function FilterSheet(props: FilterProps) {
  const [open, setOpen] = useState(false)
  const { semester, week, department, studentClass } = props.initial
  const term = semester?.label.replace(/^(.+?学年)\s*\/\s*\1/, '$1')
  const needsScope = props.mode !== 'submissions' && !week
  const range = weekDates(week?.label)

  return (
    <>
      <button
        type="button"
        className={needsScope ? 'scope-start' : 'filter-trigger'}
        aria-label="筛选"
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={(e) => {
          e.currentTarget.focus()
          setOpen(true)
        }}
      >
        {needsScope ? (
          <>
            <TypeIcon code={props.code} />
            <strong>{props.mode === 'submit' ? '选择送审范围' : '选择查询范围'}</strong>
            <span>
              {props.mode === 'submit'
                ? '按学期、周次和提交去向查找待提交记录'
                : '按学期和周次查看本人录入的记录'}
            </span>
            <span className="filter-action">
              <Icon name="filter" />
              选择范围
            </span>
          </>
        ) : (
          <>
            <span className="scope-summary">
              <strong>
                {term || (props.mode === 'submissions' ? '全部批次' : '选择学期和周次')}
              </strong>
              {week && (
                <span>
                  {range ? (
                    <>
                      <b>{range.name}</b> {range.start.slice(5).replace('-', '.')} –{' '}
                      {range.end.slice(5).replace('-', '.')}
                    </>
                  ) : (
                    week.label
                  )}
                </span>
              )}
              {(department || studentClass) && (
                <span>{[department?.label, studentClass?.label].filter(Boolean).join(' · ')}</span>
              )}
            </span>
            <span className="filter-action">
              <Icon name="filter" />
              筛选
            </span>
          </>
        )}
      </button>
      {open && <Draft {...props} close={() => setOpen(false)} />}
    </>
  )
}
