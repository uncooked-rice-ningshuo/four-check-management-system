import { ApiError } from '@four-check/http-client'
import { request, sessionGuard } from '../../shared/api/session'

export type OperationKind = 'CREATE' | 'UPDATE' | 'SUBMIT' | 'RESUBMIT'
export type Receipt = {
  operationKey: string
  outcome: 'APPLIED' | 'NOT_APPLIED'
  resourceId?: string
  rowVersion?: number
  revisionNo?: number
}
export type Operation = Readonly<{
  key: string
  kind: OperationKind
  targetId?: string
  path: string
  method: 'POST' | 'PATCH'
  payload: string
}>
function operationKey() {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6] & 15) | 64
  bytes[8] = (bytes[8] & 63) | 128
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}
/** Keep the original serialized payload in memory for retries and resolution. */
export function newOperation(
  kind: OperationKind,
  path: string,
  method: 'POST' | 'PATCH',
  payload: object,
  targetId?: string,
): Operation {
  return Object.freeze({
    key: operationKey(),
    kind,
    path,
    method,
    payload: JSON.stringify(payload),
    targetId,
  })
}
async function timedReceipt(operation: Operation, path: string, init: RequestInit = {}): Promise<Receipt> {
  const controller = new AbortController()
  const timeout = setTimeout(() => controller.abort(), 15_000)
  try {
    const value: unknown = await request(path, { ...init, signal: controller.signal })
    if (
      !value ||
      typeof value !== 'object' ||
      !('operationKey' in value) ||
      value.operationKey !== operation.key ||
      !('outcome' in value) ||
      (value.outcome !== 'APPLIED' && value.outcome !== 'NOT_APPLIED')
    )
      throw new ApiError(502, 'INVALID_RESPONSE', '操作回执不完整，请查询结果。')
    if (
      ('resourceId' in value && typeof value.resourceId !== 'string') ||
      ('rowVersion' in value && typeof value.rowVersion !== 'number') ||
      ('revisionNo' in value && typeof value.revisionNo !== 'number')
    )
      throw new ApiError(502, 'INVALID_RESPONSE', '操作回执不完整，请查询结果。')
    return value as Receipt
  } finally {
    clearTimeout(timeout)
  }
}
export async function execute(operation: Operation): Promise<Receipt> {
  const body = JSON.parse(operation.payload) as Record<string, unknown>
  return timedReceipt(operation, operation.path, {
    method: operation.method,
    body: JSON.stringify({ ...body, operationKey: operation.key }),
  })
}
export async function query(operation: Operation): Promise<Receipt | null> {
  try {
    return await timedReceipt(operation, `/operations/${encodeURIComponent(operation.key)}`)
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return null
    throw error
  }
}
export async function resolve(operation: Operation): Promise<Receipt> {
  return timedReceipt(operation, '/operations/resolve', {
    method: 'POST',
    body: JSON.stringify({
      operationKey: operation.key,
      operation: operation.kind,
      ...(operation.targetId ? { targetId: operation.targetId } : {}),
      payload: JSON.parse(operation.payload),
    }),
  })
}
/** An unknown result must stay tied to the same actor, key, target and payload. */
export function bindOperation(operation: Operation) {
  const guard = sessionGuard()
  return {
    execute: () => {
      guard()
      return execute(operation)
    },
    query: () => {
      guard()
      return query(operation)
    },
    resolve: () => {
      guard()
      return resolve(operation)
    },
  }
}
