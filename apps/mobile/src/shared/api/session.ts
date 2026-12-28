import { ApiError, readResponse, send } from '@four-check/http-client'
import { withRefreshLock } from './refreshLock'
type Identity = {
  id: string
  name: string
  mustChangePassword: boolean
}
let token: string | null = null
let identity: Identity | null = null
let generation = 0
let refreshing: Promise<void> | null = null
const listeners = new Set<() => void>()
const channel =
  typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel('four-check-mobile-session')
const signalKey = 'four-check-mobile-session-event'
function clear(broadcast: boolean) {
  token = null
  identity = null
  generation++
  listeners.forEach((listener) => listener())
  if (broadcast) {
    if (channel) channel.postMessage('changed')
    else
      try {
        localStorage.setItem(signalKey, 'changed')
        localStorage.removeItem(signalKey)
      } catch {
        /* no shared storage */
      }
  }
}
channel?.addEventListener('message', () => clear(false))
if (!channel && typeof window !== 'undefined')
  window.addEventListener('storage', (e) => {
    if (e.key === signalKey && e.newValue) clear(false)
  })
function check(snapshot: number) {
  if (snapshot !== generation) throw new ApiError(401, 'SESSION_CHANGED', '登录状态已变化，请重新登录')
}
export function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}
export function currentIdentity() {
  return identity
}
export function sessionGuard() {
  const snapshot = generation
  return () => check(snapshot)
}
async function authSend(path: string, init: RequestInit, access: string | null) {
  const controller = new AbortController()
  const timeout = setTimeout(() => controller.abort(), 15000)
  try {
    return await send(path, { ...init, signal: controller.signal }, access)
  } finally {
    clearTimeout(timeout)
  }
}
async function authJson(path: string, init: RequestInit, access: string | null): Promise<unknown> {
  const controller = new AbortController()
  const timeout = setTimeout(() => controller.abort(), 15000)
  try {
    return await (await send(path, { ...init, signal: controller.signal }, access)).json()
  } finally {
    clearTimeout(timeout)
  }
}
type Marker = {
  state: 'ready' | 'busy' | 'signed-out'
  epoch: string
  tag: string
}
const markerKey = 'four-check-mobile-session-marker'
function marker(): Marker | null {
  try {
    const raw = localStorage.getItem(markerKey)
    if (!raw) return null
    const value: unknown = JSON.parse(raw)
    if (
      !value ||
      typeof value !== 'object' ||
      !('state' in value) ||
      !['ready', 'busy', 'signed-out'].includes(String(value.state)) ||
      !('epoch' in value) ||
      typeof value.epoch !== 'string' ||
      !('tag' in value) ||
      typeof value.tag !== 'string'
    )
      throw new Error('invalid')
    return value as Marker
  } catch {
    throw new ApiError(503, 'SESSION_STORAGE_UNAVAILABLE', '无法安全同步登录状态，请检查浏览器存储设置。')
  }
}
function saveMarker(value: Marker) {
  try {
    localStorage.setItem(markerKey, JSON.stringify(value))
  } catch {
    throw new ApiError(503, 'SESSION_STORAGE_UNAVAILABLE', '无法安全同步登录状态，请检查浏览器存储设置。')
  }
}
function newEpoch() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (x) => x.toString(16).padStart(2, '0')).join(
    '',
  )
}
function claim() {
  const previous = marker(),
    epoch = newEpoch()
  saveMarker({ state: 'busy', epoch, tag: previous?.tag ?? '' })
  return { previous, epoch }
}
function checkEpoch(epoch: string) {
  if (marker()?.epoch !== epoch) throw new ApiError(401, 'SESSION_CHANGED', '登录状态已变化，请重新登录')
}
function endUncertain(epoch: string) {
  if (marker()?.epoch === epoch) saveMarker({ state: 'signed-out', epoch, tag: '' })
}
async function credentials(result: unknown, snapshot: number, epoch: string, expectedTag?: string) {
  check(snapshot)
  checkEpoch(epoch)
  if (
    !result ||
    typeof result !== 'object' ||
    !('accessToken' in result) ||
    typeof result.accessToken !== 'string' ||
    !result.accessToken
  )
    throw new ApiError(502, 'INVALID_AUTH_RESPONSE', '登录响应异常，请重新登录')
  const candidate = result.accessToken
  const me: unknown = await authJson('/api/v1/mobile/auth/me', {}, candidate)
  check(snapshot)
  checkEpoch(epoch)
  if (
    !me ||
    typeof me !== 'object' ||
    !('id' in me) ||
    typeof me.id !== 'string' ||
    !('name' in me) ||
    typeof me.name !== 'string' ||
    !('mustChangePassword' in me) ||
    typeof me.mustChangePassword !== 'boolean' ||
    !('sessionTag' in me) ||
    typeof me.sessionTag !== 'string' ||
    !me.sessionTag
  )
    throw new ApiError(502, 'INVALID_AUTH_RESPONSE', '身份信息不完整，请重新登录')
  if ((expectedTag && expectedTag !== me.sessionTag) || (identity && identity.id !== me.id))
    throw new ApiError(401, 'SESSION_CHANGED', '登录身份已变化，请重新登录')
  saveMarker({ state: 'ready', epoch, tag: me.sessionTag })
  token = candidate
  identity = { id: me.id, name: me.name, mustChangePassword: me.mustChangePassword }
}
export async function login(loginName: string, password: string) {
  const snapshot = generation
  await withRefreshLock(async () => {
    check(snapshot)
    const { epoch } = claim()
    try {
      await credentials(
        await authJson(
          '/api/v1/mobile/auth/login',
          { method: 'POST', body: JSON.stringify({ loginName, password }) },
          null,
        ),
        snapshot,
        epoch,
      )
    } catch (error) {
      endUncertain(epoch)
      throw error
    }
    check(snapshot)
    generation++
    listeners.forEach((listener) => listener())
    if (channel) channel.postMessage('changed')
    else
      try {
        localStorage.setItem(signalKey, 'changed')
        localStorage.removeItem(signalKey)
      } catch {
        /* no shared storage */
      }
  })
}
export async function refresh() {
  if (refreshing) return refreshing
  const snapshot = generation
  refreshing = withRefreshLock(async () => {
    check(snapshot)
    const current = marker()
    if (!current || current.state !== 'ready' || !current.tag)
      throw new ApiError(401, 'UNAUTHENTICATED', '请重新登录')
    const { epoch } = claim()
    try {
      await credentials(
        await authJson('/api/v1/mobile/auth/refresh', { method: 'POST' }, null),
        snapshot,
        epoch,
        current.tag,
      )
    } catch (error) {
      endUncertain(epoch)
      throw error
    }
  })
    .catch((error) => {
      check(snapshot)
      clear(true)
      throw error
    })
    .finally(() => {
      refreshing = null
    })
  return refreshing
}
export async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const snapshot = generation
  const previous = token
  try {
    const value = await readResponse<T>(await send(`/api/v1/mobile${path}`, init, previous), 'json')
    check(snapshot)
    return value
  } catch (error) {
    check(snapshot)
    if (!(error instanceof ApiError) || error.status !== 401 || !previous) throw error
    if (token === previous) await refresh()
    check(snapshot)
    const value = await readResponse<T>(await send(`/api/v1/mobile${path}`, init, token), 'json')
    check(snapshot)
    return value
  }
}
export async function logout() {
  const snapshot = generation
  await withRefreshLock(async () => {
    check(snapshot)
    const { epoch } = claim()
    try {
      await authSend('/api/v1/mobile/auth/logout', { method: 'POST' }, token)
      check(snapshot)
      checkEpoch(epoch)
      saveMarker({ state: 'signed-out', epoch, tag: '' })
      clear(true)
    } catch (error) {
      endUncertain(epoch)
      clear(true)
      throw error
    }
  })
}
export async function changePassword(currentPassword: string, newPassword: string) {
  const snapshot = generation
  await withRefreshLock(async () => {
    check(snapshot)
    const { epoch, previous } = claim()
    try {
      await authSend(
        '/api/v1/mobile/auth/change-password',
        { method: 'POST', body: JSON.stringify({ currentPassword, newPassword }) },
        token,
      )
      check(snapshot)
      checkEpoch(epoch)
      saveMarker({ state: 'signed-out', epoch, tag: '' })
      clear(true)
    } catch (error) {
      if (error instanceof ApiError && error.status === 400 && previous?.state === 'ready') {
        check(snapshot)
        checkEpoch(epoch)
        saveMarker({ ...previous, epoch })
        throw error
      }
      endUncertain(epoch)
      clear(true)
      throw error
    }
  })
}
