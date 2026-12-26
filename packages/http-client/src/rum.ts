// Telemetry accepts only categories and numbers, never URLs or user input.
type Category = 'home' | 'auth' | 'account' | 'records' | 'reports' | 'discipline' | 'admin' | 'other'
type Kind = 'route' | 'request' | 'error' | 'performance' | 'business'
type Action = 'none' | 'import_preview' | 'import_confirm' | 'review' | 'report_publish' | 'report_submit' | 'report_approve' | 'report_finalize' | 'student_submit' | 'document_preview' | 'document_download'
type Event = { kind: Kind; category: Category; action?: Action; errorType?: 'script' | 'rejection'; status?: number; durationMs?: number; diagnosticId?: string }
let app: 'web' | 'student' | undefined
let budget = 0
let lastRefill = 0
let currentCategory: Category = 'other'
const diagnosticPattern = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/

function category(rawPath: string): Category {
  const path = rawPath.split("?")[0]
  if (/^\/(?:api\/v1\/)?(?:student\/)?(?:auth|login|activate|change-password)(?:\/|$)/.test(path)) return 'auth'
  if (/^\/(?:api\/v1\/)?(?:student\/)?(?:records|inspections)(?:\/|$)/.test(path)) return 'records'
  if (/^\/(?:api\/v1\/)?(?:student\/)?(?:public\/)?reports(?:\/|$)/.test(path)) return 'reports'
  if (/^\/(?:api\/v1\/)?(?:student\/)?(?:public\/)?(?:discipline|my-disciplines)/.test(path)) return 'discipline'
  if (/^\/(?:api\/v1\/)?admin(?:\/|$)/.test(path)) return 'admin'
  if (/^\/(?:me|account)(?:\/|$)/.test(path)) return 'account'
  return path === '/' ? 'home' : 'other'
}

function transmit(event: Event) {
  if (!app) return
  const now = Date.now()
  budget = Math.min(100, budget + (now - lastRefill) / 1000)
  lastRefill = now
  if (budget < 1) return
  budget--
  const body = JSON.stringify({ app, kind: event.kind, category: event.category, action: event.action ?? 'none', errorType: event.errorType ?? 'none', status: event.status ?? 0,
    durationMs: Math.min(600000, Math.max(0, Math.round(event.durationMs ?? 0))),
    diagnosticId: event.diagnosticId && diagnosticPattern.test(event.diagnosticId) ? event.diagnosticId : '' })
  try {
    void fetch('/api/v1/observability/events', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body, credentials: 'omit', referrerPolicy: 'no-referrer', keepalive: true }).catch(() => {})
  } catch { /* Telemetry never affects business flows. */ }
}

/** Opts one application into a sampled, per-page bounded telemetry session. */
export function initializeRum(application: 'web' | 'student', enabled: boolean, sampleRate = 0.1) {
  if (!enabled || typeof window === 'undefined' || !Number.isFinite(sampleRate) || sampleRate < 0 || sampleRate > 1 || Math.random() >= sampleRate) return
  app = application
  budget = 100
  lastRefill = Date.now()
  window.addEventListener('error', () => transmit({ kind: 'error', category: currentCategory, errorType: 'script' }))
  window.addEventListener('unhandledrejection', () => transmit({ kind: 'error', category: currentCategory, errorType: 'rejection' }))
  const reportLoad = () => {
    const entry = performance.getEntriesByType('navigation')[0]
    if (entry) transmit({ kind: 'performance', category: currentCategory, durationMs: entry.duration })
  }
  if (document.readyState === 'complete') reportLoad()
  else window.addEventListener('load', () => { setTimeout(reportLoad, 0) }, { once: true })
}

/** Records only a coarse route category; paths are never transmitted. */
export function recordRoute(path: string) { currentCategory = category(path); transmit({ kind: 'route', category: currentCategory }) }

export function recordRequest(path: string, method: string, status: number, durationMs: number, diagnosticId: string) {
  const area = category(path)
  transmit({ kind: 'request', category: area, status, durationMs, diagnosticId })
  const action = businessAction(path.split('?')[0], method)
  if (status >= 200 && status < 300 && action !== 'none') {
    transmit({ kind: 'business', category: area, action, status, diagnosticId })
  }
}

function businessAction(path: string, method: string): Action {
  if (method === 'GET' && /^\/api\/v1\/(?:public|student)\/(?:reports|disciplines)\/[^/]+\/preview$/.test(path)) return 'document_preview'
  if (method !== 'POST') return 'none'
  if (/^\/api\/v1\/(?:imports\/(?:attendance|course-records|inspections)|admin\/(?:academic\/weeks|master-data\/[^/]+)\/imports)$/.test(path)) return 'import_preview'
  if (/^\/api\/v1\/(?:imports\/[^/]+|admin\/(?:academic\/weeks|master-data\/[^/]+)\/imports\/[^/]+)\/confirm$/.test(path)) return 'import_confirm'
  if (/^\/api\/v1\/(?:discipline\/cases\/[^/]+\/review|reports\/[^/]+\/removal-applications\/[^/]+\/(?:approve|reject)|department-submissions\/[^/]+\/(?:confirm|return))$/.test(path)) return 'review'
  if (/^\/api\/v1\/reports\/[^/]+\/publication$/.test(path)) return 'report_publish'
  if (/^\/api\/v1\/reports\/[^/]+\/submit$/.test(path)) return 'report_submit'
  if (/^\/api\/v1\/reports\/[^/]+\/approve$/.test(path)) return 'report_approve'
  if (/^\/api\/v1\/reports\/[^/]+\/finalize$/.test(path)) return 'report_finalize'
  if (/^\/api\/v1\/student\/removal-applications(?:\/[^/]+\/resubmit)?$/.test(path)) return 'student_submit'
  if (/^\/api\/v1\/discipline\/archive\/(?:documents|[^/]+\/document)\/preview$/.test(path)) return 'document_preview'
  if (/^\/api\/v1\/discipline\/archive\/(?:documents\/download|[^/]+\/document)$/.test(path)) return 'document_download'
  return 'none'
}
