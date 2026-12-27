import { useId, useState } from 'react'
import { Icon } from '../../shared/Icon'
import { Sheet } from '../../shared/Sheet'

const pad = (n: number) => String(n).padStart(2, '0')
type Week = { start: string; end: string }
type Props = {
  week?: Week
  value: string
  planned?: string[]
  disabledReason: string
  change: (day: string) => void
}

/** The calendar holds a single draft day until confirmed, including across month changes. */
export function InspectionDate({ week, value, planned, disabledReason, change }: Props) {
  const id = useId()
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState('')
  const [month, setMonth] = useState('')
  const now = new Date()
  const today = [now.getFullYear(), pad(now.getMonth() + 1), pad(now.getDate())].join('-')
  const [year, index] = month.split('-').map(Number)
  const allowed = (day: string) =>
    !!week && day >= week.start && day <= week.end && (!planned || planned.includes(day))
  function move(delta: number) {
    const target = new Date(year, index - 1 + delta, 1)
    setMonth(target.getFullYear() + '-' + pad(target.getMonth() + 1))
  }
  function close() {
    setOpen(false)
  }
  return (
    <>
      <div className="choice">
        <label htmlFor={id}>检查日期</label>
        <button
          id={id}
          type="button"
          className="person"
          aria-haspopup="dialog"
          aria-expanded={open}
          aria-label="选择检查日期"
          aria-describedby={id + '-date'}
          disabled={!!disabledReason || !week}
          onClick={(event) => {
            if (!week) return
            event.currentTarget.focus()
            const selected = allowed(value) ? value : ''
            setDraft(selected)
            setMonth(
              (selected || (allowed(today) ? today : planned?.find(allowed)) || week.start).slice(
                0,
                7,
              ),
            )
            setOpen(true)
          }}
        >
          <span id={id + '-date'}>{value || disabledReason || '请选择'}</span>
          <Icon name="next" />
        </button>
      </div>
      {open && week && (
        <Sheet
          title="选择检查日期"
          closeLabel="关闭日历"
          close={close}
          footer={
            <>
              <button type="button" onClick={close}>
                取消
              </button>
              <button
                type="button"
                className="primary"
                disabled={!allowed(draft) || !!disabledReason}
                onClick={() => {
                  if (value !== draft) change(draft)
                  close()
                }}
              >
                确定
              </button>
            </>
          }
        >
          <div className="calendar-month">
            <button
              type="button"
              aria-label="上个月"
              disabled={month <= week.start.slice(0, 7)}
              onClick={() => move(-1)}
            >
              <Icon name="next" />
            </button>
            <strong aria-live="polite">
              {year} 年 {index} 月
            </strong>
            <button
              type="button"
              aria-label="下个月"
              disabled={month >= week.end.slice(0, 7)}
              onClick={() => move(1)}
            >
              <Icon name="next" />
            </button>
          </div>
          <div className="calendar-days">
            {Array.from('一二三四五六日', (day) => (
              <span key={day}>{day}</span>
            ))}
            {Array.from({ length: new Date(year, index, 0).getDate() }, (_, i) => {
              const day = month + '-' + pad(i + 1)
              return (
                <button
                  key={day}
                  type="button"
                  aria-label={day}
                  aria-pressed={day === draft}
                  aria-current={day === today ? 'date' : undefined}
                  disabled={!allowed(day)}
                  style={
                    i === 0
                      ? { gridColumnStart: ((new Date(year, index - 1, 1).getDay() + 6) % 7) + 1 }
                      : undefined
                  }
                  onClick={() => setDraft(day)}
                >
                  {i + 1}
                </button>
              )
            })}
          </div>
        </Sheet>
      )}
    </>
  )
}
