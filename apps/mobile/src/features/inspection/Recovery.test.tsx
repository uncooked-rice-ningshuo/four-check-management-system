// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import { Recovery } from './Recovery'
import type { Operation } from '../operations/operation'

const { request } = vi.hoisted(() => ({ request: vi.fn() }))
vi.mock('../../shared/api/session', () => ({ request, sessionGuard: () => () => undefined }))
const operation: Operation = {
  key: 'key',
  kind: 'CREATE',
  path: '/inspections',
  method: 'POST',
  payload: '{"record":{}}',
}
afterEach(() => {
  request.mockReset()
  document.body.innerHTML = ''
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  for (const method of ['showModal', 'close'])
    Reflect.deleteProperty(HTMLDialogElement.prototype, method)
})
it('keeps unknown result visible after a missing receipt and ends only after confirmed resolution', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  request
    .mockRejectedValueOnce(Object.assign(new Error(), { status: 404 }))
    .mockResolvedValueOnce({ outcome: 'NOT_APPLIED', operationKey: 'key' })
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container),
    done = vi.fn()
  await act(async () => root.render(<Recovery operation={operation} onDone={done} />))
  const buttons = container.querySelectorAll('button')
  await act(async () => {
    buttons[0].click()
  })
  expect(container.textContent).toContain('结果仍未确认')
  expect(done).not.toHaveBeenCalled()
  // jsdom does not implement the native dialog lifecycle.
  Object.assign(HTMLDialogElement.prototype, {
    showModal(this: HTMLDialogElement) {
      this.open = true
    },
    close(this: HTMLDialogElement) {
      this.open = false
    },
  })
  await act(async () => {
    buttons[2].click()
  })
  expect(done).not.toHaveBeenCalled()
  const confirm = container.querySelector<HTMLButtonElement>('dialog .primary')
  expect(confirm?.textContent).toBe('确认结束')
  await act(async () => {
    confirm?.click()
  })
  expect(done).toHaveBeenCalledWith({ outcome: 'NOT_APPLIED', operationKey: 'key' })
  await act(async () => root.unmount())
})
