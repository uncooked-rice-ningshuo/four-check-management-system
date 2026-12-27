// @vitest-environment jsdom
import { act, StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import { InspectionDate } from './InspectionDate'
import { weekDates } from './optionsApi'

afterEach(() => {
  vi.unstubAllGlobals()
  for (const method of ['showModal', 'close'])
    Reflect.deleteProperty(HTMLDialogElement.prototype, method)
  document.body.innerHTML = ''
})

it('keeps a cross-year selection provisional and excludes unplanned morning dates', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.assign(HTMLDialogElement.prototype, {
    showModal(this: HTMLDialogElement) {
      this.open = true
    },
    close(this: HTMLDialogElement) {
      this.open = false
    },
  })
  const host = document.createElement('div')
  document.body.append(host)
  const root = createRoot(host)
  const change = vi.fn()
  const week = weekDates('第18周（2026-12-29—2027-01-04）')
  const button = (name: string) => {
    const el = host.querySelector<HTMLButtonElement>('button[aria-label="' + name + '"]')
    if (!el) throw new Error(name)
    return el
  }
  const click = async (name: string) => act(() => button(name).click())
  await act(() =>
    root.render(
      <StrictMode>
        <InspectionDate
          week={week}
          value="2026-12-31"
          planned={['2026-12-31', '2027-01-02', '2027-01-05']}
          disabledReason=""
          change={change}
        />
      </StrictMode>,
    ),
  )
  await click('选择检查日期')
  expect(button('2026-12-31').getAttribute('aria-pressed')).toBe('true')
  expect(button('上个月').disabled).toBe(true)
  await click('下个月')
  expect(button('2027-01-01').disabled).toBe(true)
  expect(button('2027-01-05').disabled).toBe(true)
  expect(button('下个月').disabled).toBe(true)
  await click('2027-01-02')
  await click('关闭日历')
  expect(change).not.toHaveBeenCalled()
  await click('选择检查日期')
  expect(button('2026-12-31').getAttribute('aria-pressed')).toBe('true')
  await click('下个月')
  await click('2027-01-02')
  await act(() => host.querySelector<HTMLButtonElement>('footer .primary')?.click())
  expect(change).toHaveBeenCalledExactlyOnceWith('2027-01-02')
  await act(() => root.unmount())
})
