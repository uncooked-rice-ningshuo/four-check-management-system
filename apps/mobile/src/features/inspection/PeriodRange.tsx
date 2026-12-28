import { useLayoutEffect, useRef, useState } from 'react'
import { Icon } from '../../shared/Icon'
import { Sheet } from '../../shared/Sheet'

const periods = Array.from({ length: 10 }, (_, index) => index + 1)
function Wheel({
  label,
  value,
  set,
}: {
  label: string
  value: number
  set: (value: number) => void
}) {
  const ref = useRef<HTMLDivElement>(null)
  const last = useRef(0)
  function pick(next: number) {
    const selected = Math.min(10, Math.max(1, next))
    last.current = selected
    set(selected)
  }
  useLayoutEffect(() => {
    const list = ref.current
    if (!list) return
    if (last.current !== value || Math.abs(list.scrollTop - (value - 1) * 44) > 44) {
      list.scrollTop = (value - 1) * 44
      last.current = value
    }
  }, [value])
  function jump(next: number) {
    const list = ref.current
    if (!list) return
    pick(next)
    list.scrollTop = (last.current - 1) * 44
  }
  return (
    <div>
      <strong>{label}</strong>
      <div
        className="wheel"
        ref={ref}
        tabIndex={0}
        role="spinbutton"
        aria-label={label}
        aria-valuemin={1}
        aria-valuemax={10}
        aria-valuenow={value}
        aria-valuetext={'第' + value + '节'}
        onKeyDown={(e) => {
          const keys: Record<string, number> = {
            ArrowDown: value + 1,
            ArrowUp: value - 1,
            Home: 1,
            End: 10,
          }
          if (Object.hasOwn(keys, e.key)) {
            e.preventDefault()
            jump(keys[e.key])
          }
        }}
        onScroll={(e) => {
          const n = 1 + Math.round(e.currentTarget.scrollTop / 44)
          if (n !== last.current) pick(n)
        }}
      >
        {periods.map((n) => (
          <button
            type="button"
            key={n}
            tabIndex={-1}
            aria-pressed={n === value}
            onClick={() => jump(n)}
          >
            第 {n} 节
          </button>
        ))}
      </div>
    </div>
  )
}
export function PeriodRange({
  start,
  end,
  change,
}: {
  start: string
  end: string
  change: (start: string, end: string) => void
}) {
  const [open, setOpen] = useState(false)
  const [from, setFrom] = useState(1)
  const [to, setTo] = useState(2)
  return (
    <div className="choice">
      <span>上课节次</span>
      <button
        type="button"
        className="person"
        aria-haspopup="dialog"
        aria-label="选择节次范围"
        aria-expanded={open}
        aria-describedby="period-label"
        onClick={(e) => {
          e.currentTarget.focus()
          setFrom(Number(start) || 1)
          setTo(Number(end) || 2)
          setOpen(true)
        }}
      >
        <span id="period-label">
          {start && end ? '第 ' + start + ' 至 ' + end + ' 节' : '请选择'}
        </span>
        <Icon name="next" />
      </button>
      {open && (
        <Sheet
          title="选择节次范围"
          close={() => setOpen(false)}
          closeLabel="取消"
          footer={
            <>
              <button type="button" onClick={() => setOpen(false)}>
                取消
              </button>
              <button
                type="button"
                className="primary"
                onClick={() => {
                  if (start !== String(from) || end !== String(to)) change(String(from), String(to))
                  setOpen(false)
                }}
              >
                确定 · 共 {to - from + 1} 节
              </button>
            </>
          }
        >
          <div className="wheels">
            <Wheel
              label="开始节次"
              value={from}
              set={(n) => {
                setFrom(n)
                setTo((t) => Math.max(t, n))
              }}
            />
            <Wheel
              label="结束节次"
              value={to}
              set={(n) => {
                setTo(n)
                setFrom((f) => Math.min(f, n))
              }}
            />
          </div>
        </Sheet>
      )}
    </div>
  )
}
