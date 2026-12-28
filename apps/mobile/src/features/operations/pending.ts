import { currentIdentity } from '../../shared/api/session'
import type { Operation } from './operation'

// The original payload stays in this tab's memory, never browser storage.
let pending: { ownerId: string; operation: Operation } | null = null
const listeners = new Set<() => void>()
export function subscribePending(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}
function notify() {
  listeners.forEach((listener) => listener())
}

export function remember(operation: Operation) {
  if (pending && pending.operation.key !== operation.key) throw new Error('已有未确认操作，请先核对。')
  const identity = currentIdentity()
  if (!identity) throw new Error('登录状态已变化')
  pending = { ownerId: identity.id, operation }
  notify()
}
export function forget(operation: Operation) {
  if (pending?.operation.key === operation.key) {
    pending = null
    notify()
  }
}
export function outstanding() {
  return pending
}
