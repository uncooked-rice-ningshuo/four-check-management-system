import { ExpandableDrawer } from '../../../shared/components/ExpandableDrawer'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, Button, Empty, Input, Modal, Popconfirm, Segmented, Select, Space, Steps, Table, Tag, Typography, message } from 'antd'
import { useEffect, useRef, useState } from 'react'
import type { DepartmentSubmission, DepartmentSubmissionScope } from '../../../entities/inspection/model/departmentSubmission'
import type { SubmissionCartRecord } from '../../../entities/inspection/model/submissionCart'
import type { EffectivePermission } from '../../../entities/permission/model/permission'
import { departmentSubmissionApi } from '../../../shared/api/departmentSubmissionApi'
import { submissionCartApi } from '../../../shared/api/submissionCartApi'
import { ApiError } from '../../../shared/api/httpClient'
import { createIdempotencyKey } from '../../../shared/utils/idempotencyKey'
import { allOptions } from '../../../shared/api/inspectionOptionsApi'
import { submissionRecordColumns } from './submissionRecordColumns'
import './submission-drawer.css'
import { COLLEGE_DEPARTMENT_OPTION_ID } from '../../../entities/inspection/model/inspectionScope'
import type { PermissionScope } from '../../../entities/permission/model/permission'

type SelectableRecord = DepartmentSubmissionScope & { id: string; rowVersion: number; status: string; source?: string; studentNumber?: string; studentName?: string; className?: string; grade?: string; typeCode?: string; importBatchId?: string }
type Props = {
  inspectionTypeId: string
  typeCode?: string
  listScope?: Partial<Record<'semesterId' | 'weekId' | 'departmentId', string | number | undefined>>
  selected: SelectableRecord[]
  memberDepartmentId?: string
  memberDepartmentIds?: string[]
  canSubmit?: boolean
  canReview: boolean
  permissions?: EffectivePermission[]
  onChanged: () => void
  onOpenRecord?: (id: string, status: string) => void
}

const typeLabels: Record<string, string> = { ATTENDANCE_RATE: '旷课', UNATTENDED_CLASSROOM: '无机课堂', MORNING_ATTENDANCE: '早锻炼/早签', LATE_RETURN: '晚归', DORMITORY_HYGIENE: '宿舍卫生', CLASSROOM_HYGIENE: '教室卫生', PUBLIC_DORMITORY_HYGIENE: '公共宿舍卫生', EVENING_SELF_STUDY: '晚自习' }

const labels: Record<DepartmentSubmission['status'], string> = {
  PENDING_REVIEW: '待部门审核', RETURNED: '已退回', CONFIRMED: '部门已确认',
}

function submissionStatusLabel(status: DepartmentSubmission['status'], departmentId: string) {
  if (!departmentId && status === 'PENDING_REVIEW') return '待管理员审核'
  if (!departmentId && status === 'CONFIRMED') return '管理员已确认'
  return labels[status]
}

function explicitSubmissionScope(listScope: Props['listScope'], inspectionTypeId: string): DepartmentSubmissionScope | undefined {
  const semesterId = listScope?.semesterId
  const weekId = listScope?.weekId
  const departmentId = listScope?.departmentId
  if (typeof semesterId !== 'string' || !semesterId.trim() || typeof weekId !== 'string' || !weekId.trim() ||
    typeof departmentId !== 'string' || !departmentId.trim() || !inspectionTypeId.trim()) return undefined
  return { semesterId, weekId, departmentId: departmentId === COLLEGE_DEPARTMENT_OPTION_ID ? '' : departmentId, inspectionTypeId }
}

function scopeMatches(granted: PermissionScope, requested: PermissionScope) {
  return (Object.keys(requested) as (keyof PermissionScope)[]).every(key => !granted[key] || granted[key] === requested[key])
}

function scopesOverlap(left: PermissionScope, right: PermissionScope) {
  return (Object.keys(left) as (keyof PermissionScope)[]).every(key => !left[key] || !right[key] || left[key] === right[key])
}

function allowsWholeReviewScope(rules: EffectivePermission[] | undefined, scope: DepartmentSubmissionScope) {
  const requested = { semesterId: scope.semesterId, weekId: scope.weekId, inspectionTypeId: scope.inspectionTypeId, departmentId: scope.departmentId }
  return (rules ?? []).some(allow => allow.action === 'INSPECTION_REVIEW' && allow.effect === 'ALLOW' && allow.sourceDepartmentId === scope.departmentId &&
    !allow.ranges?.length && scopeMatches(allow.scope, requested) &&
    !(rules ?? []).some(deny => deny.action === 'INSPECTION_REVIEW' && deny.effect === 'DENY' &&
      (!deny.sourceDepartmentId || deny.sourceDepartmentId === allow.sourceDepartmentId) && scopesOverlap(deny.scope, requested)))
}

function hasWholeDepartmentReviewLine(rules: EffectivePermission[] | undefined) {
  return (rules ?? []).some(rule => rule.action === 'INSPECTION_REVIEW' && rule.effect === 'ALLOW' && Boolean(rule.sourceDepartmentId) && !rule.ranges?.length)
}

function batchSummary(batch: DepartmentSubmission) {
  const unit = batch.departmentName || (batch.scope.departmentId ? '部门名称不可用' : '管理员')
  return [unit, batch.semesterName, batch.weekNo && `第 ${batch.weekNo} 周`].filter(Boolean).join(' · ')
}

const snapshotFieldOrder = ['日期', '节次', '课程', '检查对象', '缺课节次数', '周倍数', '违纪计入次数']

function SnapshotRecord({ row, index }: { row: Record<string, string>; index: number }) {
  const { 学生: student, 学号: number, 年级: grade, 班级: className, 备注: note, ...fields } = row
  const identity = [number, grade, className].filter(Boolean).join(' · ')
  const orderedKeys = new Set([...snapshotFieldOrder, ...Object.keys(fields)])
  const keys = [...orderedKeys].filter(key => key !== 'id' && Object.hasOwn(fields, key))
  return <>
    <header>
      <strong>{student || `记录 ${index + 1}`}</strong>
      {identity && <span>{identity}</span>}
    </header>
    <dl>
      {keys.map(key => (
        <div key={key}><dt>{key}</dt><dd>{fields[key] || '—'}</dd></div>
      ))}
    </dl>
    {note && <p className="submission-record-note">备注 · {note}</p>}
  </>
}

/** Batch actions are shared by all inspection pages. The API enforces every scope and transition. */
export function DepartmentSubmissionActions({ inspectionTypeId, typeCode, listScope, memberDepartmentId, memberDepartmentIds, canSubmit = true, canReview, permissions, onChanged, onOpenRecord }: Props) {
  const routeDepartments = memberDepartmentIds ?? (memberDepartmentId === undefined ? undefined : [memberDepartmentId])
  const singleDepartment = routeDepartments?.length === 1 ? routeDepartments[0] : undefined
  const [open, setOpen] = useState(false)
  const [batchId, setBatchId] = useState<string>()
  const [receiptSelection, setReceiptSelection] = useState({ semesterId: '', weekId: '', departmentId: '' })
  const [zeroReceiptConfirmationScope, setZeroReceiptConfirmationScope] = useState<DepartmentSubmissionScope>()
  const [page, setPage] = useState(1)
  const [reasonFor, setReasonFor] = useState<DepartmentSubmission>()
  const [pendingSubmit, setPendingSubmit] = useState<{ scope: DepartmentSubmissionScope; records: { id: string; version: number }[]; key: string }>()
  const [decisionFor, setDecisionFor] = useState<{ item: DepartmentSubmission; kind: 'confirm' | 'resubmit' }>()
  const [reason, setReason] = useState('')
  const [cartOpen, setCartOpen] = useState(false)
  const [step, setStep] = useState(0)
  const [sourceTab, setSourceTab] = useState<'records' | 'excel'>('records')
  const [draftScope, setDraftScope] = useState({ semesterId: '', weekId: '', departmentId: '' })
  const [cart, setCart] = useState<Map<string, SubmissionCartRecord>>(() => new Map())
  const [candidatePage, setCandidatePage] = useState(1)
  const [importPage, setImportPage] = useState(1)
  const [activeImportBatch, setActiveImportBatch] = useState<string>()
  const [batchRecordPage, setBatchRecordPage] = useState(1)
  const [candidateKeyword, setCandidateKeyword] = useState('')
  const [candidateSearch, setCandidateSearch] = useState('')
  const [staleRecords, setStaleRecords] = useState<{ id: string; reason: string }[]>([])
  const [cartScopeSnapshot, setCartScopeSnapshot] = useState('')
  const [notice, noticeContext] = message.useMessage()
  const queryClient = useQueryClient()
  const retryKey = useRef<{ signature: string; key: string }>(undefined)
  const zeroReceiptRetryKey = useRef<{ signature: string; key: string } | undefined>(undefined)
  const detailButtons = useRef(new Map<string, HTMLButtonElement | HTMLAnchorElement>())
  const returnFocusBatchId = useRef<string>(undefined)
  const restoreDetailFocus = useRef(false)
  const [zeroReceiptPending, setZeroReceiptPending] = useState(false)
  useEffect(() => {
    if (!batchId && restoreDetailFocus.current) {
      restoreDetailFocus.current = false
      detailButtons.current.get(returnFocusBatchId.current ?? '')?.focus()
    }
  }, [batchId])
  const openBatches = () => {
    setReceiptSelection({
      semesterId: typeof listScope?.semesterId === 'string' ? listScope.semesterId : '',
      weekId: typeof listScope?.weekId === 'string' ? listScope.weekId : '',
      departmentId: typeof listScope?.departmentId === 'string' ? listScope.departmentId : '',
    })
    setPage(1)
    setOpen(true)
  }
  const cartScope = explicitSubmissionScope(draftScope, inspectionTypeId)
  const optionsQuery = (kind: string, semesterId?: string) => ({ typeCode, purpose: 'submit', kind, semesterId })
  const semesters = useQuery({ queryKey: ['submission-options', typeCode, 'semesters'], queryFn: () => allOptions('/inspections/context-options', optionsQuery('semesters'), true), enabled: cartOpen && !!typeCode })
  const weeks = useQuery({ queryKey: ['submission-options', typeCode, 'weeks', draftScope.semesterId], queryFn: () => allOptions('/inspections/context-options', optionsQuery('weeks', draftScope.semesterId), true), enabled: cartOpen && !!typeCode && !!draftScope.semesterId })
  const departments = useQuery({ queryKey: ['submission-options', typeCode, 'departments'], queryFn: () => allOptions('/inspections/context-options', optionsQuery('departments'), true), enabled: cartOpen && !!typeCode })
  const scopeOptionsReady = !!cartScope && !!semesters.data?.items.some(item => item.id === draftScope.semesterId) && !!weeks.data?.items.some(item => item.id === draftScope.weekId) && !!departments.data?.items.some(item => item.id === draftScope.departmentId) && !semesters.isError && !weeks.isError && !departments.isError
  const reviewOptionsQuery = (kind: string, semesterId?: string, weekId?: string) => ({ typeCode, purpose: 'review', kind, semesterId, weekId })
  const reviewSemesters = useQuery({ queryKey: ['submission-review-options', typeCode, 'semesters'], queryFn: () => allOptions('/inspections/context-options', reviewOptionsQuery('semesters'), true), enabled: open && canReview && !!typeCode })
  const reviewWeeks = useQuery({ queryKey: ['submission-review-options', typeCode, 'weeks', receiptSelection.semesterId], queryFn: () => allOptions('/inspections/context-options', reviewOptionsQuery('weeks', receiptSelection.semesterId), true), enabled: open && canReview && !!typeCode && !!receiptSelection.semesterId })
  const reviewDepartments = useQuery({ queryKey: ['submission-review-options', typeCode, 'departments', receiptSelection.semesterId, receiptSelection.weekId], queryFn: () => allOptions('/inspections/context-options', reviewOptionsQuery('departments', receiptSelection.semesterId, receiptSelection.weekId), true), enabled: open && canReview && !!typeCode && !!receiptSelection.semesterId && !!receiptSelection.weekId })
  const receiptScope = explicitSubmissionScope(receiptSelection, inspectionTypeId)
  const receiptStatus = useQuery({ queryKey: ['zero-receipt-scope-status', receiptScope],
    queryFn: () => receiptScope ? departmentSubmissionApi.zeroReceiptStatus(receiptScope) : Promise.reject(new Error('请先选择完整审核范围')),
    enabled: open && canReview && Boolean(receiptScope?.departmentId && allowsWholeReviewScope(permissions, receiptScope)) })
  const canConfirmNoRecords = Boolean(canReview && receiptScope?.departmentId && allowsWholeReviewScope(permissions, receiptScope) && receiptStatus.data?.canConfirm)
  const receiptButtonLabel = receiptStatus.data?.hasActiveReceipt ? '本周已确认无记录' : '确认本部门本周无记录'
  const canSelectReceiptScope = Boolean(canReview && hasWholeDepartmentReviewLine(permissions))
  const zeroReceiptTarget = zeroReceiptConfirmationScope ?? receiptScope
  const zeroReceiptTargetLabel = zeroReceiptTarget
    ? [reviewSemesters.data?.items.find(item => item.id === zeroReceiptTarget.semesterId)?.label,
      reviewWeeks.data?.items.find(item => item.id === zeroReceiptTarget.weekId)?.label,
      reviewDepartments.data?.items.find(item => item.id === zeroReceiptTarget.departmentId)?.label].filter(Boolean).join(' · ')
    : '需完整选择学期、周次和部门'
  const namedScope = [typeCode ? typeLabels[typeCode] ?? '检查类型' : '检查类型', semesters.data?.items.find(item => item.id === draftScope.semesterId)?.label, weeks.data?.items.find(item => item.id === draftScope.weekId)?.label, draftScope.departmentId === COLLEGE_DEPARTMENT_OPTION_ID ? '管理员' : departments.data?.items.find(item => item.id === draftScope.departmentId)?.label].map(value => value || '名称加载中或不可用').join(' · ')
  const cartScopeKey = cartScope ? `${cartScope.semesterId}:${cartScope.weekId}:${cartScope.departmentId}:${cartScope.inspectionTypeId}` : ''
  const contextChanged = cart.size > 0 && cartScopeSnapshot !== cartScopeKey
  const scopeQuery = cartScope ? {
    semesterId: cartScope.semesterId,
    weekId: cartScope.weekId,
    inspectionTypeId: cartScope.inspectionTypeId,
    departmentId: cartScope.departmentId || COLLEGE_DEPARTMENT_OPTION_ID,
  } : undefined
  const candidates = useQuery({
    queryKey: ['submission-cart', 'candidates', scopeQuery, candidatePage, candidateKeyword],
    queryFn: () => submissionCartApi.candidates({ ...scopeQuery, keyword: candidateKeyword, page: candidatePage, pageSize: 10 }),
    enabled: cartOpen && step > 0 && !!scopeQuery,
  })
  const importBatches = useQuery({
    queryKey: ['submission-cart', 'imports', scopeQuery, importPage],
    queryFn: () => submissionCartApi.batches({ ...scopeQuery, page: importPage, pageSize: 10 }),
    enabled: cartOpen && step > 0 && !!scopeQuery,
  })
  const batchRecords = useQuery({
    queryKey: ['submission-cart', 'import-records', activeImportBatch, batchRecordPage],
    queryFn: () => submissionCartApi.batchRecords(activeImportBatch ?? '', { page: batchRecordPage, pageSize: 10 }),
    enabled: cartOpen && !!activeImportBatch,
  })
  const queryScope = { semesterId: receiptSelection.semesterId || undefined, weekId: receiptSelection.weekId || undefined, departmentId: receiptSelection.departmentId || undefined }
  const list = useQuery({ queryKey: ['department-submissions', inspectionTypeId, queryScope, page],
    queryFn: () => departmentSubmissionApi.list({ inspectionTypeId, ...queryScope, page, pageSize: 10 }), enabled: open && !!inspectionTypeId })
  const action = useMutation({ mutationFn: async (input: { kind: 'submit'; scope: DepartmentSubmissionScope; records: { id: string; version: number }[]; key: string } | { kind: 'return' | 'confirm' | 'resubmit'; item: DepartmentSubmission; reason?: string; explanation?: string }) => {
    if (input.kind === 'submit') return departmentSubmissionApi.submit(input.scope, input.records, input.key)
    if (input.kind === 'resubmit') {
      const records = input.item.records.map(item => ({ id: item.id, version: item.rowVersion }))
      return input.item.kind === 'ZERO_RECORD'
        ? departmentSubmissionApi.resubmit(input.item.id, input.item.rowVersion, records, 'ZERO_RECORD', input.explanation)
        : departmentSubmissionApi.resubmit(input.item.id, input.item.rowVersion, records)
    }
    return departmentSubmissionApi.decide(input.item.id, input.kind, input.item.rowVersion, input.reason)
  }, onSuccess: async (result, variables) => {
    retryKey.current = undefined
    setPendingSubmit(undefined)
    setDecisionFor(undefined)
    setReasonFor(undefined)
    setReason('')
    setStaleRecords([])
    if (variables.kind === 'submit') {
      setCart(new Map())
      setCartOpen(false)
    }
    await Promise.all([queryClient.invalidateQueries({ queryKey: ['department-submissions'] }),
      queryClient.invalidateQueries({ queryKey: ['zero-receipt-scope-status'] }),
      queryClient.invalidateQueries({ queryKey: ['submission-cart'] }),
      queryClient.invalidateQueries({ queryKey: ['reports', 'summary'] }), queryClient.invalidateQueries({ queryKey: ['reports', 'records'] }),
      queryClient.invalidateQueries({ queryKey: ['dashboard'] }), queryClient.invalidateQueries({ queryKey: ['morning-attendances'] }),
      queryClient.invalidateQueries({ queryKey: ['course-inspections'] }), queryClient.invalidateQueries({ queryKey: ['late-returns'] }),
      queryClient.invalidateQueries({ queryKey: ['dormitory-hygienes'] }), queryClient.invalidateQueries({ queryKey: ['classroom-hygienes'] }), queryClient.invalidateQueries({ queryKey: ['public-dormitory-hygienes'] }), queryClient.invalidateQueries({ queryKey: ['evening-self-studies'] }), queryClient.invalidateQueries({ queryKey: ['attendance'] })])
    onChanged()
    void notice.success(variables.kind === 'submit' ? `已提交 ${variables.records.length} 条记录，等待审核` : `批次状态：${submissionStatusLabel(result.status, result.scope.departmentId)}`)
  }, onError: error => {
    void Promise.all([queryClient.invalidateQueries({ queryKey: ['department-submissions'] }),
      queryClient.invalidateQueries({ queryKey: ['submission-cart'] }),
      queryClient.invalidateQueries({ queryKey: ['reports', 'summary'] }), queryClient.invalidateQueries({ queryKey: ['reports', 'records'] }),
      queryClient.invalidateQueries({ queryKey: ['morning-attendances'] }), queryClient.invalidateQueries({ queryKey: ['course-inspections'] }),
      queryClient.invalidateQueries({ queryKey: ['late-returns'] }), queryClient.invalidateQueries({ queryKey: ['dormitory-hygienes'] }),
      queryClient.invalidateQueries({ queryKey: ['classroom-hygienes'] }), queryClient.invalidateQueries({ queryKey: ['public-dormitory-hygienes'] }),
      queryClient.invalidateQueries({ queryKey: ['evening-self-studies'] }), queryClient.invalidateQueries({ queryKey: ['attendance'] })])
    void notice.error(error instanceof ApiError ? error.message : '操作失败，请刷新记录或批次后重试')
  } })

  const openCart = () => {
    routeValidation.current++
    setDraftScope({ semesterId: typeof listScope?.semesterId === 'string' ? listScope.semesterId : '', weekId: typeof listScope?.weekId === 'string' ? listScope.weekId : '', departmentId: singleDepartment ?? (routeDepartments && routeDepartments.length > 1 ? '' : typeof listScope?.departmentId === 'string' ? listScope.departmentId : '') })
    setStep(0)
    setSourceTab('records')
    setStaleRecords([])
    setActiveImportBatch(undefined)
    setCandidateSearch('')
    setCandidateKeyword('')
    setCandidatePage(1)
    setImportPage(1)
    setCartOpen(true)
  }

  const toggleCartRecord = (record: SubmissionCartRecord, add: boolean) => {
    if (contextChanged) return
    setCart(current => {
      const next = new Map(current)
      if (add) next.set(record.id, record)
      else next.delete(record.id)
      return next
    })
  }

  const routeValidation = useRef(0)
  const changeDepartment = async (departmentId: string) => {
    const next = { ...draftScope, departmentId }
    setDraftScope(next)
    setCartScopeSnapshot(`${next.semesterId}:${next.weekId}:${departmentId === COLLEGE_DEPARTMENT_OPTION_ID ? '' : departmentId}:${inspectionTypeId}`)
    setStaleRecords([])
    const request = ++routeValidation.current
    const scope = explicitSubmissionScope(next, inspectionTypeId)
    if (!scope || !cart.size) return
    try {
      const eligible = await submissionCartApi.candidates({ ...scope, departmentId, ids: [...cart.keys()].join(','), page: 1, pageSize: 100 })
      if (request !== routeValidation.current) return
      const allowed = new Set(eligible.items.map(item => item.id))
      setStaleRecords([...cart.keys()].filter(id => !allowed.has(id)).map(id => ({ id, reason: '不在所选部门的操作范围内，请改选部门或调整所选记录' })))
    } catch {
      if (request === routeValidation.current) setStaleRecords([...cart.keys()].map(id => ({ id, reason: '范围校验失败，请重试；已选记录保持不变' })))
    }
  }

  const verifyCart = async () => {
    if (!cartScope || !cart.size || contextChanged) return
    setStaleRecords([])
    try {
      const eligible = await submissionCartApi.candidates({ ...cartScope, departmentId: cartScope.departmentId || COLLEGE_DEPARTMENT_OPTION_ID, ids: [...cart.keys()].join(','), page: 1, pageSize: 100 })
      const allowedIds = new Set(eligible.items.map(item => item.id))
      const invalid = [...cart.keys()].filter(id => !allowedIds.has(id)).map(id => ({ id, reason: '此记录不在所选部门的可提交范围内，请改选部门或调整所选记录' }))
      if (invalid.length) { setStaleRecords(invalid); return }
    } catch { void notice.error('提交范围校验失败，请重试；已选记录保持不变'); return }
    const checks = await Promise.all([...cart.values()].map(async record => {
      try {
        const current = await submissionCartApi.detail(record.id)
        if (current.rowVersion !== record.rowVersion) return { id: record.id, reason: '记录已被修改，请重新加载后选择' }
        if (current.status !== 'DRAFT') return { id: record.id, reason: '记录已进入原提交批次，仅可从原批次重提' }
        if (!current.canEdit) return { id: record.id, reason: '当前权限或通报锁定状态已变化' }
        return undefined
      } catch (error) {
        return { id: record.id, reason: error instanceof ApiError && error.status === 404 ? '记录已删除或不可见' : '当前无法读取记录，请重试' }
      }
    }))
    const stale = checks.filter((item): item is { id: string; reason: string } => !!item)
    if (stale.length) {
      setStaleRecords(stale)
      return
    }
    const records = [...cart.values()].map(item => ({ id: item.id, version: item.rowVersion }))
    const signature = `RECORDS:${cartScope.semesterId}:${cartScope.weekId}:${cartScope.departmentId}:${cartScope.inspectionTypeId}:${records.map(item => `${item.id}:${item.version}`).sort().join('|')}:`
    if (retryKey.current?.signature !== signature) retryKey.current = { signature, key: createIdempotencyKey() }
    setPendingSubmit({ scope: cartScope, records, key: retryKey.current.key })
  }

  const decide = (item: DepartmentSubmission, kind: 'confirm' | 'resubmit') => {
    if (kind === 'resubmit') setReason('')
    setDecisionFor({ item, kind })
  }
  const confirmSubmit = () => {
    if (!pendingSubmit) return
    action.mutate({ kind: 'submit', ...pendingSubmit })
  }
  const confirmNoRecords = async (scope: DepartmentSubmissionScope | undefined) => {
    if (!scope || !canReview || scope.departmentId === '' || zeroReceiptPending || !allowsWholeReviewScope(permissions, scope)) return
    const signature = `${scope.semesterId}:${scope.weekId}:${scope.departmentId}:${scope.inspectionTypeId}`
    if (zeroReceiptRetryKey.current?.signature !== signature) {
      zeroReceiptRetryKey.current = { signature, key: createIdempotencyKey() }
    }
    setZeroReceiptPending(true)
    try {
      await departmentSubmissionApi.submit(scope, [], zeroReceiptRetryKey.current.key, 'ZERO_RECORD')
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['department-submissions'] }),
        queryClient.invalidateQueries({ queryKey: ['zero-receipt-scope-status'] }),
        queryClient.invalidateQueries({ queryKey: ['reports', 'summary'] }),
        queryClient.invalidateQueries({ queryKey: ['dashboard'] }),
      ])
      onChanged()
      void notice.success('本周无记录已确认')
    } catch (error) {
      void notice.error(error instanceof ApiError ? error.message : '确认未完成，请刷新后重试')
    } finally {
      setZeroReceiptPending(false)
    }
  }

  const addWholeBatch = async (batchId: string) => {
    if (contextChanged) return
    try {
      const firstPage = await submissionCartApi.batchRecords(batchId, { page: 1, pageSize: 100 })
      const all = [...firstPage.items]
      for (let pageNumber = 2; (pageNumber - 1) * firstPage.pageSize < firstPage.total; pageNumber++) {
        const nextPage = await submissionCartApi.batchRecords(batchId, { page: pageNumber, pageSize: firstPage.pageSize })
        all.push(...nextPage.items)
      }
      setCart(current => {
        const next = new Map(current)
        for (const item of all) if (item.selectable) next.set(item.record.id, item.record)
        return next
      })
      setActiveImportBatch(batchId)
      void notice.success(`已添加 ${all.filter(item => item.selectable).length} 条可提交记录`)
    } catch (error) {
      void notice.error(error instanceof ApiError ? error.message : '导入批次记录加载失败，请重试')
    }
  }

  const removeCartRecord = (id: string) => setCart(current => {
    const next = new Map(current)
    next.delete(id)
    return next
  })

  const [revision, setRevision] = useState<number>()
  const detail = useQuery({ queryKey: ['department-submissions','detail',batchId], queryFn: () => departmentSubmissionApi.detail(batchId!), enabled: open && !!batchId })
  const item = detail.data
  const snapshot = item?.revisions?.find(r => r.revision === (revision ?? item.revisionNo))
  const reviewActions = (batch: DepartmentSubmission, inline = false) => batch.zeroReceiptState === 'INVALIDATED' ? null : (
    <Space size={inline ? 4 : 12}>
      <Button type={inline ? 'link' : 'default'} danger disabled={action.isPending} aria-label="退回"
        onClick={() => { setReasonFor(batch); setReason('') }}>退回</Button>
      <Button type={inline ? 'link' : 'primary'} disabled={action.isPending}
        onClick={() => decide(batch, 'confirm')}>确认审核</Button>
    </Space>
  )
  const currentDetail = batchId && item && !detail.isError && snapshot?.revision === item.revisionNo ? item : undefined
  const canResubmit = currentDetail?.status === 'RETURNED' && currentDetail.zeroReceiptState !== 'INVALIDATED' && canSubmit &&
    (routeDepartments === undefined || routeDepartments.includes(currentDetail.scope.departmentId))
  const footer = currentDetail && ((currentDetail.status === 'PENDING_REVIEW' && canReview) || canResubmit) ? (
    <div className="submission-review-footer">
      <span>{currentDetail.kind === 'ZERO_RECORD' ? '零记录回执' : `共 ${currentDetail.recordIds.length} 条记录`}</span>
      {canResubmit
        ? <Button type="primary" aria-label="重提" disabled={action.isPending} onClick={() => decide(currentDetail, 'resubmit')}>重提</Button>
        : reviewActions(currentDetail)}
    </div>
  ) : null
  const recordColumns = submissionRecordColumns(typeCode ?? '')
  const recordLabel = (record: SubmissionCartRecord) => [record.studentName, record.studentNumber, record.className, record.grade].filter(Boolean).join(' · ') || '检查记录'

  // The active drawer supplies Ant Design's overlay stacking context.
  const submissionConfirmation = (
    <Modal title="最终确认本次提交" open={!!pendingSubmit} width="min(1100px, 95vw)" confirmLoading={action.isPending} okText="确认提交"
      onCancel={() => setPendingSubmit(undefined)} onOk={confirmSubmit}>
      <Typography.Paragraph>提交至{namedScope}，进入对应部门审核流程；共 {pendingSubmit?.records.length ?? 0} 条。请确认本次无遗漏和多选。</Typography.Paragraph><Table<SubmissionCartRecord> size="small" rowKey="id" pagination={false} dataSource={[...cart.values()]} scroll={{ x: 'max-content', y: 280 }} columns={recordColumns} /><Typography.Paragraph type="secondary">点击“确认提交”后仍会由服务端重新验证每条记录的权限、状态和版本。</Typography.Paragraph>
    </Modal>
  )

  return <>
    {noticeContext}
    {canSubmit && <Button disabled={!inspectionTypeId || action.isPending} onClick={openCart}>提交记录</Button>}
    <Button disabled={!inspectionTypeId} onClick={openBatches}>检查提交批次</Button>
    <ExpandableDrawer title={`${typeLabels[typeCode ?? ''] ?? '检查'}提交批次`} open={open} onClose={() => {setOpen(false); setBatchId(undefined)}} width="min(980px, 100vw)" className="submission-batches-drawer" footer={footer} destroyOnHidden>
      {!batchId && canReview && <section className="submission-batch-controls" aria-labelledby="submission-batch-scope-title">
        <div className="submission-batch-scope">
          <Typography.Title id="submission-batch-scope-title" level={5}>筛选批次</Typography.Title>
          <div className="submission-batch-filter-grid">
          <label>学期<Select aria-label="批次学期筛选" allowClear placeholder="全部学期" value={receiptSelection.semesterId || undefined} loading={reviewSemesters.isLoading}
            options={reviewSemesters.data?.items.map(option => ({ value: option.id, label: option.label }))}
            onChange={semesterId => { setReceiptSelection(current => ({ ...current, semesterId: semesterId ?? '', weekId: '', departmentId: '' })); setPage(1) }} /></label>
          <label>周次<Select aria-label="批次周次筛选" allowClear placeholder="全部周次" value={receiptSelection.weekId || undefined} disabled={!receiptSelection.semesterId}
            loading={reviewWeeks.isLoading} options={reviewWeeks.data?.items.map(option => ({ value: option.id, label: option.label }))}
            onChange={weekId => { setReceiptSelection(current => ({ ...current, weekId: weekId ?? '', departmentId: '' })); setPage(1) }} /></label>
          <label>部门<Select aria-label="批次部门筛选" allowClear placeholder="全部部门" value={receiptSelection.departmentId || undefined}
            loading={reviewDepartments.isLoading} options={reviewDepartments.data?.items.map(option => ({ value: option.id, label: option.label }))}
            onChange={departmentId => { setReceiptSelection(current => ({ ...current, departmentId: departmentId ?? '' })); setPage(1) }} /></label>
          </div>
          <Typography.Text type="secondary">留空的条件不限制批次列表范围。</Typography.Text>
        </div>
        {canSelectReceiptScope && <div className="submission-batch-actions">
          <Popconfirm title={`确认范围：${zeroReceiptTargetLabel}。确认该检查类型没有任何有效记录？`} description="确认后将直接记录为部门已确认；服务端会检查该部门的全部有效记录，包括尚未提交的成员记录。" okText="确认无记录" cancelText="取消"
            onOpenChange={visible => setZeroReceiptConfirmationScope(visible ? (canConfirmNoRecords ? receiptScope : undefined) : undefined)}
            onConfirm={() => void confirmNoRecords(zeroReceiptConfirmationScope)}>
            <Button type="primary" aria-label={receiptButtonLabel}
              loading={!receiptStatus.data?.hasActiveReceipt && (zeroReceiptPending || receiptStatus.isLoading)}
              disabled={!canConfirmNoRecords || receiptStatus.isError || action.isPending}>
              {receiptButtonLabel}
            </Button>
          </Popconfirm>
          {receiptStatus.data?.hasEffectiveRecords && <Typography.Text type="secondary">存在有效记录，不能确认无记录</Typography.Text>}
          {receiptStatus.data?.hasPendingReceipt && <Typography.Text type="secondary">本周零回执正在审核</Typography.Text>}
          {receiptStatus.isError && <Space><Typography.Text type="danger">范围状态加载失败，不能确认</Typography.Text>
            <Button type="link" onClick={() => void receiptStatus.refetch()}>重试</Button></Space>}
          <Typography.Text type="secondary">需要选定学期、周次和完整部门范围，并经过二次确认。</Typography.Text>
        </div>}
        {(reviewSemesters.isError || (receiptSelection.semesterId && reviewWeeks.isError) || (receiptSelection.weekId && reviewDepartments.isError)) &&
          <Alert type="error" title="审核范围加载失败" action={<Button onClick={() => { void reviewSemesters.refetch(); void reviewWeeks.refetch(); void reviewDepartments.refetch() }}>重试</Button>} />}
      </section>}
      {batchId ? <section className="submission-detail">
        <div className="submission-detail-heading">
          <Button type="link" onClick={() => { restoreDetailFocus.current = true; setBatchId(undefined) }}>返回批次列表</Button>
          {item && !detail.isError && <>
            <h3>{batchSummary(item)}</h3>
            <Space wrap>
              <Tag color={item.kind === 'ZERO_RECORD' && item.zeroReceiptState === 'INVALIDATED' ? 'default' : { PENDING_REVIEW: 'orange', CONFIRMED: 'green', RETURNED: 'red' }[item.status]}>
                {item.kind === 'ZERO_RECORD' && item.zeroReceiptState === 'INVALIDATED' ? '零回执已失效' : submissionStatusLabel(item.status, item.scope.departmentId)}
              </Tag>
              <span>提交人 · {item.submittedByName || '账号不可用'}</span>
              <time dateTime={item.submittedAt}>{new Date(item.submittedAt).toLocaleString('zh-CN')}</time>
              {(item.revisions?.length ?? 0) > 1 && <Select aria-label="查看提交版本" value={snapshot?.revision} onChange={setRevision}
                options={item.revisions?.map(r => ({ value: r.revision, label: `第 ${r.revision} 次提交` }))} />}
            </Space>
          </>}
        </div>
        {detail.isError ? <Alert type="error" title="提交明细加载失败" action={<Button onClick={() => void detail.refetch()}>重试</Button>} /> : !item ? <p role="status">正在加载提交明细…</p> : <>
          {item.returnReason && <Alert type="warning" title={`退回原因：${item.returnReason}`} />}
          {item.kind === 'ZERO_RECORD' ? <p>{item.zeroReceiptState === 'INVALIDATED' ? '零回执已失效，只读保留原确认与版本记录。' : '本次检查确认零条记录'}</p> : snapshot?.rows.map((row, index) => (
            <article key={row.id}>
              <SnapshotRecord row={row} index={index} />
              {canResubmit && onOpenRecord &&
                <Button onClick={() => { setOpen(false); setBatchId(undefined); onOpenRecord(row.id, 'RETURNED') }}>更正记录</Button>}
            </article>
          ))}
        </>}
      </section> : <>
      <section className="submission-batch-data" aria-label="提交批次列表">
      <Typography.Title level={5}>提交批次</Typography.Title>
      {list.isError && <Alert type="error" title="批次加载失败" action={<Button onClick={() => void list.refetch()}>重试</Button>} />}
      {!list.isError && !list.isLoading && list.data?.items.length === 0 ? <div className="submission-batch-empty-panel">
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="当前范围暂无提交批次" />
        <Typography.Text type="secondary">完成记录提交后，相关批次会显示在这里。</Typography.Text>
      </div> : <div className="submission-batch-table-scroll" role="region" aria-label="提交批次数据表，可横向滚动" tabIndex={0}>
      <Table rowKey="id" size="middle" tableLayout="fixed" loading={list.isLoading} dataSource={list.isError ? [] : list.data?.items ?? []}
        locale={{ emptyText: list.isError ? '批次加载失败，请重试' : '当前范围暂无提交批次' }}
        pagination={{ current: page, pageSize: 10, total: list.data?.total ?? 0, onChange: setPage }}
        columns={[
          { title: '周次范围', key: 'scope', width: 184, render: (_, item) => <>{item.semesterName ?? '学期'}{item.weekNo ? ` · 第 ${item.weekNo} 周` : ''}<br />{item.departmentName || (item.scope.departmentId ? '部门名称不可用' : '管理员')}</> },
          { title: '记录数', key: 'count', width: 82, align: 'center', render: (_, item) => item.kind === 'ZERO_RECORD' ? <Tag color="blue">确认零条</Tag> : item.recordIds.length },
          { title: '提交时间', key: 'submittedAt', width: 126, render: (_, item) => new Date(item.submittedAt).toLocaleString('zh-CN') },
          { title: '提交人', dataIndex: 'submittedByName' },
          { title: '状态', key: 'status', width: 132, render: (_, item) => <Tag>{item.kind === 'ZERO_RECORD' && item.zeroReceiptState === 'INVALIDATED' ? '零回执已失效' : submissionStatusLabel(item.status, item.scope.departmentId)}</Tag> },
          { title: '操作', key: 'actions', width: 224, className: 'submission-row-actions', render: (_, batch) => (
            <Space size={4}>
              <Button type="link" ref={node => {
                if (node) detailButtons.current.set(batch.id, node)
                else detailButtons.current.delete(batch.id)
              }} onClick={() => {
                returnFocusBatchId.current = batch.id
                setRevision(undefined)
                setBatchId(batch.id)
              }}>查看明细</Button>
              {batch.status === 'PENDING_REVIEW' && canReview && batch.zeroReceiptState !== 'INVALIDATED' && reviewActions(batch, true)}
            </Space>
          ) },
        ]} />
      </div>}
      </section></>}
      <Modal title={decisionFor?.kind === 'confirm' ? '确认该批次？' : '重新提交该批次？'} open={!!decisionFor}
        confirmLoading={action.isPending} okText={decisionFor?.kind === 'confirm' ? '确认批次' : '重新提交'}
        onCancel={() => setDecisionFor(undefined)} onOk={() => { if (decisionFor) action.mutate({ ...decisionFor, explanation: decisionFor.kind === 'resubmit' && decisionFor.item.kind === 'ZERO_RECORD' ? reason.trim() : undefined }) }}>
        {decisionFor && <p>{batchSummary(decisionFor.item)} · {decisionFor.item.submittedByName}</p>}
        {decisionFor?.kind === 'confirm' ? `将确认${decisionFor.item.kind === 'ZERO_RECORD' ? '“已检查、确认零条”回执' : `这 ${decisionFor.item.recordIds.length} 条记录`}并纳入后续通报。` : decisionFor?.item.kind === 'ZERO_RECORD' ? <><Typography.Paragraph>将保留原回执并追加新修订，重新进入审核流程。说明可选。</Typography.Paragraph><Input.TextArea aria-label="零记录重提说明（可选）" value={reason} maxLength={500} onChange={event => setReason(event.target.value)} rows={3} /></> : '将按当前记录版本重新提交整个原批次。'}
      </Modal>
      <Modal title="退回提交批次" open={!!reasonFor} okText="确认退回" okButtonProps={{ disabled: !reason.trim() || action.isPending }}
        confirmLoading={action.isPending} onCancel={() => setReasonFor(undefined)} onOk={() => { if (reasonFor) action.mutate({ kind: 'return', item: reasonFor, reason: reason.trim() }) }}>
        {reasonFor && <p>{batchSummary(reasonFor)} · {reasonFor.submittedByName}</p>}
        <Typography.Paragraph>请说明需要更正的内容。退回会影响{reasonFor?.kind === 'ZERO_RECORD' ? '整个零记录回执' : `整个批次的 ${reasonFor?.recordIds.length ?? 0} 条记录`}。</Typography.Paragraph>
        <Input.TextArea aria-label="退回原因" value={reason} maxLength={500} onChange={event => setReason(event.target.value)} rows={3} />
      </Modal>
    </ExpandableDrawer>
    <ExpandableDrawer title="提交检查记录" open={cartOpen} width="min(1040px, 100vw)" destroyOnHidden className="submission-drawer" onClose={() => {
      if (cart.size) Modal.confirm({ title: '关闭并丢弃待提交清单？', content: `当前清单有 ${cart.size} 条记录，关闭后会清空本次选择。`, okText: '丢弃并关闭', cancelText: '继续核对', onOk: () => { routeValidation.current++; setCart(new Map()); setCartOpen(false); setStaleRecords([]) } })
      else { routeValidation.current++; setCartOpen(false) }
    }}>
      <div className="submission-steps"><Steps current={step} size="small" responsive={false} items={[{ title: '确定范围' }, { title: '添加记录' }, { title: '核对提交' }]} /></div>
      {step === 0 && <section className="submission-stage"><div className="submission-stage-heading"><Typography.Title level={5}>确定提交范围</Typography.Title><Typography.Paragraph type="secondary">一次提交对应一个学期、周次和归属。</Typography.Paragraph></div>
        {(semesters.isError || weeks.isError || departments.isError) && <Alert type="error" title="范围选项加载失败" action={<Button onClick={() => { void semesters.refetch(); void departments.refetch(); if (draftScope.semesterId) void weeks.refetch() }}>重试</Button>} />}
        <div className="submission-scope-grid"><label>学期<Select aria-label="提交学期" placeholder="请选择学期" value={semesters.data?.items.some(item => item.id === draftScope.semesterId) ? draftScope.semesterId : undefined} options={semesters.data?.items.map(item => ({ value: item.id, label: item.label }))} onChange={value => setDraftScope({ ...draftScope, semesterId: value, weekId: '' })} /></label><label>周次<Select aria-label="提交周次" placeholder="请选择周次" value={weeks.data?.items.some(item => item.id === draftScope.weekId) ? draftScope.weekId : undefined} disabled={!draftScope.semesterId} options={weeks.data?.items.map(item => ({ value: item.id, label: item.label }))} onChange={value => setDraftScope({ ...draftScope, weekId: value })} /></label><label>提交归属<Select disabled={Boolean(singleDepartment)} aria-label="提交归属" placeholder="请选择部门或管理员" value={departments.data?.items.some(item => item.id === draftScope.departmentId) ? draftScope.departmentId : undefined} options={departments.data?.items.filter(item => routeDepartments === undefined || routeDepartments.includes(item.id)).map(item => ({ value: item.id, label: item.label }))} onChange={value => void changeDepartment(value)} /></label></div>
        <div className="submission-footer"><span>范围确认后可添加记录</span><Button type="primary" disabled={!scopeOptionsReady} onClick={() => { setCartScopeSnapshot(cartScopeKey); setActiveImportBatch(undefined); setCandidateSearch(''); setCandidateKeyword(''); setCandidatePage(1); setImportPage(1); setStep(1) }}>下一步：添加记录</Button></div></section>}
      {step > 0 && <div className="submission-scope-summary">提交范围 <strong>{namedScope}</strong></div>}
      {step === 1 && <section className="submission-stage"><div className="submission-stage-heading"><Typography.Title level={5}>添加记录</Typography.Title><Typography.Paragraph type="secondary">可从已有记录逐条选择，也可以按 Excel 批次添加。</Typography.Paragraph></div><Segmented className="submission-tabs" aria-label="选择记录来源" value={sourceTab} options={[{ label: '逐条添加', value: 'records' }, { label: 'Excel 批次', value: 'excel' }]} onChange={value => { if (value === 'records' || value === 'excel') setSourceTab(value) }} />
      {contextChanged && <Alert type="warning" showIcon title="业务范围已变化。清空旧清单后才能在新范围选择记录。" action={<Button onClick={() => { setCart(new Map()); setCartScopeSnapshot(cartScopeKey); setStaleRecords([]) }}>清空并切换范围</Button>} />}
      <Typography.Paragraph type="secondary">{candidates.data ? `当前范围有 ${candidates.data.total} 条可提交记录` : '请选择需要提交的记录'}</Typography.Paragraph>
      {sourceTab === 'records' && <>{candidates.isError && <Alert type="error" title="候选记录加载失败" action={<Button onClick={() => void candidates.refetch()}>重试</Button>} />}
      <Input.Search aria-label="检索候选记录" placeholder="姓名、学号、班级或备注" allowClear value={candidateSearch} onChange={event => setCandidateSearch(event.target.value)} onSearch={value => { setCandidateKeyword(value.trim()); setCandidatePage(1) }} style={{ maxWidth: 360, marginBottom: 8 }} />
      <Table<SubmissionCartRecord> size="small" rowKey="id" loading={candidates.isLoading} dataSource={candidates.isError ? [] : candidates.data?.items ?? []}
        locale={{ emptyText: candidates.isError ? <span aria-hidden="true" /> : '当前范围暂无可提交记录' }}
        rowSelection={{ selectedRowKeys: candidates.data?.items.filter(item => cart.has(item.id)).map(item => item.id), getCheckboxProps: () => ({ disabled: contextChanged }), onSelect: (item, checked) => toggleCartRecord(item, checked), onSelectAll: (checked, rows) => { if (checked) rows.forEach(item => toggleCartRecord(item, true)); else candidates.data?.items.forEach(item => toggleCartRecord(item, false)) } }}
        pagination={{ current: candidatePage, pageSize: 10, total: candidates.data?.total ?? 0, onChange: setCandidatePage }} scroll={{ x: 'max-content' }}
        columns={recordColumns} />
      </>}
      {sourceTab === 'excel' && <>
      {importBatches.isError && <Alert type="error" title="业务范围导入批次加载失败" action={<Button onClick={() => void importBatches.refetch()}>重试</Button>} />}
      <Table size="small" rowKey="id" loading={importBatches.isLoading} dataSource={importBatches.isError ? [] : importBatches.data?.items ?? []} locale={{ emptyText: importBatches.isError ? <span aria-hidden="true" /> : '当前范围暂无已确认入库的 Excel 批次' }}
        pagination={{ current: importPage, pageSize: 10, total: importBatches.data?.total ?? 0, onChange: setImportPage }} scroll={{ x: 940 }} columns={[
          { title: '文件', dataIndex: 'originalName' }, { title: '导入人', dataIndex: 'createdByName', render: value => value || '账号不可用' }, { title: '确认时间', dataIndex: 'confirmedAt', render: value => value === '0001-01-01T00:00:00Z' ? '—' : new Date(value).toLocaleString('zh-CN') },
          { title: '入库数', dataIndex: 'importedRows' }, { title: '可提交', dataIndex: 'selectableRecords' }, { title: '已提交', dataIndex: 'submittedRecords' }, { title: '不可用', dataIndex: 'unavailableRecords' },
          { title: '操作', key: 'actions', render: (_, item) => <Space><Button type="link" onClick={() => { setActiveImportBatch(item.id); setBatchRecordPage(1) }}>查看记录</Button><Button type="link" disabled={contextChanged || !item.selectableRecords} onClick={() => void addWholeBatch(item.id)}>添加整批可提交记录</Button></Space> },
        ]} />
      {activeImportBatch && <><Typography.Title level={5}>批次内现存业务记录</Typography.Title>{batchRecords.isError && <Alert type="error" title="批次记录加载失败" action={<Button onClick={() => void batchRecords.refetch()}>重试</Button>} />}<Table<SubmissionCartRecord & { selectable: boolean; unavailableReason?: string }> size="small" rowKey="id" loading={batchRecords.isLoading} dataSource={batchRecords.isError ? [] : batchRecords.data?.items.map(item => ({ ...item.record, selectable: item.selectable, unavailableReason: item.unavailableReason })) ?? []} locale={{ emptyText: batchRecords.isError ? <span aria-hidden="true" /> : '该批次当前没有可显示的业务记录' }}
        rowSelection={{ selectedRowKeys: batchRecords.data?.items.filter(item => cart.has(item.record.id)).map(item => item.record.id), getCheckboxProps: item => ({ disabled: contextChanged || !item.selectable }), onSelect: (item, checked) => toggleCartRecord(item, checked), onSelectAll: (checked, rows) => { if (checked) rows.filter(item => item.selectable).forEach(item => toggleCartRecord(item, true)); else batchRecords.data?.items.forEach(item => toggleCartRecord(item.record, false)) } }}
        pagination={{ current: batchRecordPage, pageSize: 10, total: batchRecords.data?.total ?? 0, onChange: setBatchRecordPage }} scroll={{ x: 'max-content' }} columns={[{ title: 'Excel 行', key: 'row', width: 90, render: (_, item) => item.importRowNo ? `第 ${item.importRowNo} 行` : '—' }, ...submissionRecordColumns<SubmissionCartRecord & { selectable: boolean; unavailableReason?: string }>(typeCode ?? ''), { title: '可选状态', key: 'availability', width: 200, render: (_, item) => item.selectable ? <Tag color="green">可提交</Tag> : item.unavailableReason === 'ALREADY_SUBMITTED' ? '已进入原提交批次' : item.unavailableReason === 'REPORT_LOCKED' ? '已被通报锁定' : item.unavailableReason === 'NOT_DRAFT' ? '记录不在草稿状态' : item.unavailableReason === 'OUT_OF_ACTION_SCOPE' ? '当前无权提交' : '当前不可提交' }]} />
      </>}
      </>}
      <div className="submission-footer"><span>已加入 <strong>{cart.size}</strong> 条记录</span><Space><Button onClick={() => { if (cart.size) { Modal.confirm({ title: '更改范围并清空清单？', onOk: () => { setCart(new Map()); setStep(0) } }) } else setStep(0) }}>上一步</Button><Button type="primary" disabled={!cart.size} onClick={() => setStep(2)}>下一步：核对清单</Button></Space></div></section>}
      {step === 2 && <section className="submission-stage"><div className="submission-stage-heading"><Typography.Title level={5}>核对并提交</Typography.Title><Typography.Paragraph type="secondary">共 {cart.size} 条记录，提交后进入审核流程。</Typography.Paragraph></div>
      {staleRecords.length > 0 && <Alert type="warning" showIcon title="部分记录不可提交，请调整部门或记录" description={staleRecords.map(item => `${recordLabel(cart.get(item.id) ?? { studentName: '检查记录' } as SubmissionCartRecord)}：${item.reason}`).join('；')} />}
      <Typography.Title level={5}>统一待提交清单</Typography.Title>
      <Space style={{ marginBottom: 8 }}><Button onClick={() => { setCart(new Map()); setCartScopeSnapshot(cartScopeKey); setStaleRecords([]) }} disabled={!cart.size}>清空清单</Button><Typography.Text type="secondary">移除清单项不会修改业务记录。</Typography.Text></Space>
      <Table<SubmissionCartRecord> size="small" rowKey="id" dataSource={[...cart.values()]} pagination={{ pageSize: 8 }} scroll={{ x: 'max-content' }} columns={[...recordColumns, { title: '操作', key: 'remove', width: 90, fixed: 'right', render: (_, item) => <Button type="link" danger onClick={() => removeCartRecord(item.id)}>移除</Button> }]} />
      <div className="submission-footer"><span>请确认记录无遗漏</span><Space><Button onClick={() => setStep(1)}>上一步</Button><Button type="primary" disabled={!cart.size || !cartScope} loading={action.isPending} onClick={() => void verifyCart()}>提交审核</Button></Space></div></section>}
      {submissionConfirmation}
    </ExpandableDrawer>
  </>
}
