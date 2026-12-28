import { recordRequest } from './rum'
export { initializeRum, recordRoute } from './rum'
import type { ApiErrorBody, ApiErrorDetail } from '@four-check/contracts'

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}
function isDetail(value: unknown): value is ApiErrorDetail {
  return isObject(value) && typeof value.path === 'string' && typeof value.code === 'string' && typeof value.message === 'string'
}
function errorBody(value: unknown): ApiErrorBody {
  if (!isObject(value)) return {}
  // 兼容旧服务的嵌套错误，避免前后端滚动更新时丢失字段提示。
  const body = isObject(value.error) ? value.error : value
  return {
    code: typeof body.code === 'string' && body.code.trim() ? body.code : undefined,
    message: typeof body.message === 'string' && body.message.trim() ? body.message : undefined,
    details: Array.isArray(body.details) ? body.details.filter(isDetail) : [],
  }
}

// ApiError 保留机器可读错误码，同时避免页面直接依赖底层传输细节。
export class ApiError extends Error {
  constructor(public readonly status: number, public readonly code: string, message: string, public readonly details: ApiErrorDetail[] = [], public readonly diagnosticId?: string) {
    super(message)
  }
}

/** Preserve a local fallback while exposing only a verified diagnostic identifier. */
export function withDiagnostic(error: unknown, fallback: string): string {
  return error instanceof ApiError && error.status >= 500 && error.diagnosticId && /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(error.diagnosticId)
    ? `${fallback}（错误编号：${error.diagnosticId}）` : fallback
}

/** Sends a request without retaining credentials or session state. */
export async function send(url: string, init: RequestInit, token: string | null) {
  const headers = new Headers(init.headers)
  if (!(init.body instanceof FormData) && init.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  if (token) headers.set('Authorization', `Bearer ${token}`)
  const started = performance.now()
  let response: Response
  try {
    response = await fetch(url, { ...init, credentials: 'include', headers })
  } catch (error) {
    recordRequest(url, (init.method ?? 'GET').toUpperCase(), 0, performance.now() - started, '')
    throw error
  }
  recordRequest(url, (init.method ?? 'GET').toUpperCase(), response.status, performance.now() - started, response.headers?.get('X-Diagnostic-ID') ?? '')

  if (!response.ok) {
    const body = errorBody(await response.json().catch(() => ({})))
    init.signal?.throwIfAborted()
    const diagnostic = response.headers?.get('X-Diagnostic-ID') ?? ''
    const validDiagnostic = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(diagnostic)
    const message = (body.message ?? '请求失败') + (response.status >= 500 && validDiagnostic ? `（错误编号：${diagnostic}）` : '')
    throw new ApiError(response.status, body.code ?? 'REQUEST_FAILED', message, body.details, validDiagnostic ? diagnostic : undefined)
  }
  return response
}

/** Reads JSON or binary data while preserving an empty 204 response. */
export async function readResponse<T>(response: Response, responseType: 'json' | 'blob'): Promise<T> {
  if (response.status === 204) return undefined as T
  return (responseType === 'blob' ? response.blob() : response.json()) as Promise<T>
}

/** Returns downloaded bytes and response metadata. */
export async function readDownload(response: Response) {
  return { blob: await response.blob(), headers: response.headers }
}
