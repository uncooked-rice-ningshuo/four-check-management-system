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
  constructor(public readonly status: number, public readonly code: string, message: string, public readonly details: ApiErrorDetail[] = []) {
    super(message)
  }
}

/** Sends a request without retaining credentials or session state. */
export async function send(url: string, init: RequestInit, token: string | null) {
  const headers = new Headers(init.headers)
  if (!(init.body instanceof FormData) && init.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  if (token) headers.set('Authorization', `Bearer ${token}`)
  const response = await fetch(url, {
    ...init,
    credentials: 'include',
    headers,
  })

  if (!response.ok) {
    const body = errorBody(await response.json().catch(() => ({})))
    init.signal?.throwIfAborted()
    throw new ApiError(response.status, body.code ?? 'REQUEST_FAILED', body.message ?? '请求失败', body.details)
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
