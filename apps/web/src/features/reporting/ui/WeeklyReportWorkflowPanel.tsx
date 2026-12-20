import { ReportRemovals } from './ReportRemovals'
import { createIdempotencyKey } from '../../../shared/utils/idempotencyKey'
import { ExpandableDrawer } from '../../../shared/components/ExpandableDrawer'
import { useEffect, useState } from 'react'
import { inspectionResultLabel, reportStatusLabel } from '../model/labels'
import { Alert, Button, Form, Input, InputNumber, Modal, Popconfirm, Select, Space, Table, Tag, Tooltip, Typography } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { ApiError } from '../../../shared/api/httpClient'
import type { EffectivePermission } from '../../../entities/permission/model/permission'
import type { ReportAdjustmentSummary, ReportCountRow, ReportReview, ReportTransitionAction, ReportVersion, ReportingPeriod, ReportingRecord, ReportingSummaryRow } from '../../../entities/reporting/model/reporting'
import { useCorrectionPreview, useAddReportAdjustment, useAddReportCorrection, useGenerateReportDraft, useReportTransition, useReportVersionRecords, useReportWorkflow } from '../model/queries'
import { displayReportInspectionTypeName, reportRecordColumns, reportRecordTableWidth, reportRecordTypeCodeForName, reportRecordUsesPersonFilters } from './ReportRecordTable'
import { ReportRecordSnapshotCard } from './ReportRecordSnapshotCard'
import { ReportVersionRecordFilters, type ReportVersionRecordFiltersValue } from './ReportVersionRecordFilters'
import { ReportVersionIndicators } from './ReportVersionIndicators'
import { ReportOutputPanel } from './ReportOutputPanel'
import { groupVersionRows } from '../model/groupReportRows'
import { permissionCoversReportTypes } from '../model/reportPermissions'

const correctionFields = [
  { value: 'studentNumber', label: '学号', numeric: false, types: ['ATTENDANCE_RATE', 'UNATTENDED_CLASSROOM', 'EVENING_SELF_STUDY', 'MORNING_ATTENDANCE', 'LATE_RETURN'] },
  { value: 'studentName', label: '姓名', numeric: false, types: ['ATTENDANCE_RATE', 'UNATTENDED_CLASSROOM', 'EVENING_SELF_STUDY', 'MORNING_ATTENDANCE', 'LATE_RETURN'] },
  { value: 'className', label: '班级', numeric: false, types: ['ATTENDANCE_RATE', 'UNATTENDED_CLASSROOM', 'EVENING_SELF_STUDY', 'MORNING_ATTENDANCE', 'LATE_RETURN'] },
  { value: 'grade', label: '年级', numeric: false, types: ['ATTENDANCE_RATE', 'UNATTENDED_CLASSROOM', 'EVENING_SELF_STUDY', 'MORNING_ATTENDANCE', 'LATE_RETURN'] },
  { value: 'currentDormitoryName', label: '宿舍', numeric: false, types: ['LATE_RETURN', 'DORMITORY_HYGIENE'] },
  { value: 'currentCourseName', label: '课程', numeric: false, types: ['ATTENDANCE_RATE', 'UNATTENDED_CLASSROOM'] },
  { value: 'currentClassroomName', label: '教室', numeric: false, types: ['ATTENDANCE_RATE', 'UNATTENDED_CLASSROOM', 'EVENING_SELF_STUDY', 'CLASSROOM_HYGIENE'] },
  { value: 'currentAreaName', label: '检查区域', numeric: false, types: ['CLASSROOM_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE'] },
  { value: 'details.date', label: '检查日期', numeric: false, types: ['ATTENDANCE_RATE', 'UNATTENDED_CLASSROOM', 'EVENING_SELF_STUDY', 'MORNING_ATTENDANCE', 'LATE_RETURN', 'DORMITORY_HYGIENE', 'CLASSROOM_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE'] },
  { value: 'details.time', label: '发生时间', numeric: false, types: ['ATTENDANCE_RATE', 'EVENING_SELF_STUDY', 'LATE_RETURN', 'DORMITORY_HYGIENE', 'CLASSROOM_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE'] },
  { value: 'details.period', label: '节次', numeric: false, types: ['ATTENDANCE_RATE', 'EVENING_SELF_STUDY'] },
  { value: 'details.round', label: '检查轮次', numeric: false, types: ['DORMITORY_HYGIENE', 'CLASSROOM_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE'] },
  { value: 'details.absenceHours', label: '缺课学时', numeric: true, types: ['ATTENDANCE_RATE'] },
  { value: 'details.penaltyHours', label: '违纪计入次数', numeric: true, types: ['ATTENDANCE_RATE'] },
  { value: 'details.penaltyCount', label: '违纪计入次数', numeric: true, types: ['EVENING_SELF_STUDY', 'UNATTENDED_CLASSROOM'] },
  { value: 'details.absenceCount', label: '缺勤次数', numeric: true, types: ['MORNING_ATTENDANCE'] },
  { value: 'details.result', label: '检查结果', numeric: false, types: ['DORMITORY_HYGIENE', 'CLASSROOM_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE'] },
  { value: 'details.description', label: '情况说明', numeric: false, types: ['DORMITORY_HYGIENE', 'CLASSROOM_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE'] },
  { value: 'details.remark', label: '备注', numeric: false, types: ['ATTENDANCE_RATE', 'UNATTENDED_CLASSROOM', 'EVENING_SELF_STUDY', 'MORNING_ATTENDANCE', 'LATE_RETURN', 'DORMITORY_HYGIENE', 'CLASSROOM_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE'] },
] as const

function correctionFieldsFor(record: ReportingRecord) {
  return correctionFields.filter(field => (field.types as readonly string[]).includes(record.typeCode))
}

function recordFieldValue(record: ReportingRecord, field: string): string {
  const value = field.startsWith('details.')
    ? record.details[field.slice('details.'.length) as keyof ReportingRecord['details']]
    : record[field as keyof ReportingRecord]
  return value === undefined || value === null ? '' : String(value)
}

function correctionChangesFor(record: ReportingRecord, values: Record<string, string>) {
  const changes: { field: string; afterValue: string | number }[] = []
  const invalidFields: string[] = []
  for (const field of correctionFieldsFor(record)) {
    const value = values[field.value] ?? ''
    const originalValue = recordFieldValue(record, field.value)
    if (value === originalValue) continue
    if (field.numeric) {
      const number = Number(value)
      const mustBeInteger = field.value === 'details.penaltyCount' || field.value === 'details.absenceCount'
        || (record.typeCode === 'ATTENDANCE_RATE' && field.value === 'details.penaltyHours')
      if (!value.trim() || !Number.isFinite(number) || number <= 0 || (mustBeInteger && !Number.isInteger(number))) {
        invalidFields.push(field.label)
        continue
      }
      if (number === Number(originalValue)) continue
      changes.push({ field: field.value, afterValue: number })
      continue
    }
    const text = value.trim()
    if (!text && field.value !== 'details.remark') {
      invalidFields.push(field.label)
      continue
    }
    if (text === originalValue) continue
    changes.push({ field: field.value, afterValue: text })
  }
  return { changes, invalidFields }
}

function recordPeople(record: ReportingRecord) {
  return [record.studentName, ...(record.responsibleStudents ?? []).map(item => item.label),
    ...(record.responsibleClasses ?? []).map(item => item.label), ...(record.responsibleDormitories ?? []).map(item => item.label)]
    .filter(Boolean).join('、') || '—'
}

function errorMessage(error: unknown) {
  if (error instanceof ApiError) {
    if (error.code === 'INVALID_RESPONSE') return error.message
    if (error.code === 'REPORT_FINALIZATION_BLOCKED') return error.message
    if (error.code === 'INVALID_REPORT_CORRECTION') return '修正字段或值无效，请检查后重试。'
    if (error.code === 'REPORT_VERSION_CONFLICT') return '通报已被其他操作更新，请刷新后重试。'
    if (error.code === 'REPORT_SOURCE_CHANGED') return '源记录已变化，请重新生成版本后再提交。'
    if (error.code === 'INVALID_REPORT_ADJUSTMENT') return '该记录已调整或不属于当前可操作范围，请刷新后重试。'
    if (error.code === 'INVALID_REPORT_TRANSITION') return '当前通报状态不允许此操作，请刷新状态。'
    if (error.code === 'FORBIDDEN_SCOPE') return '当前账号不能操作通报中的全部数据范围。'
  }
  return '操作未完成，请刷新后重试。'
}

export function WeeklyReportWorkflowPanel({
  period, summaryRows, permissions, onAccessDenied, stage = 'draft', onStageChange, onPendingChange,
}: {
  period: ReportingPeriod
  summaryRows: ReportingSummaryRow[]
  permissions: EffectivePermission[]
  onAccessDenied: () => void
  stage?: 'source' | 'draft' | 'final'
  onPendingChange?: (pending: boolean) => void
  onStageChange?: (stage: number) => void
}) {
  const [workflowDrawerWidth, setWorkflowDrawerWidth] = useState(1040)
  const query = { semesterId: period.semesterId, weekId: period.weekId }
  const workflowQuery = useReportWorkflow(query.semesterId, query.weekId, true)
  const generate = useGenerateReportDraft(query)
  const transition = useReportTransition(query)
  const addCorrection = useAddReportCorrection(query)
  const addAdjustment = useAddReportAdjustment(query)
  const [returnOpen, setReturnOpen] = useState(false)
  const [returnComment, setReturnComment] = useState('')
  const [correctionRecord, setCorrectionRecord] = useState<ReportingRecord | null>(null)
  const [editingBase, setEditingBase] = useState<{ reportId: string; rowVersion: number } | null>(null)
  const [correctionValues, setCorrectionValues] = useState<Record<string, string>>({})
  const [correctionReason, setCorrectionReason] = useState('')
  const [batch, setBatch] = useState<{ reportId: string; rowVersion: number; requestId: string; items: { record: ReportingRecord; values: Record<string, string>; reason: string }[] } | null>(null)
  const [uncertainRequest, setUncertainRequest] = useState<string | null>(null)
  const [reviewOpen, setReviewOpen] = useState(false)
  useEffect(() => {
    if (!batch) return
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = '' }
    const guardLink = (event: MouseEvent) => {
      const link = event.target instanceof Element && event.target.closest('a[href]')
      if (!(link instanceof HTMLAnchorElement) || link.target === '_blank' || link.href === window.location.href || event.ctrlKey || event.metaKey) return
      if (!window.confirm('离开后将丢弃待保存修改，确定离开？')) { event.preventDefault(); event.stopPropagation() }
    }
    onPendingChange?.(true)
    document.addEventListener('click', guardLink, true)
    window.addEventListener('beforeunload', warn)
    return () => { window.removeEventListener('beforeunload', warn); document.removeEventListener('click', guardLink, true); onPendingChange?.(false) }
  }, [batch, onPendingChange])
  const [adjustmentRecord, setAdjustmentRecord] = useState<ReportingRecord | null>(null)
  const [adjustmentOperation, setAdjustmentOperation] = useState<'INCLUDE' | 'EXCLUDE'>('EXCLUDE')
  const [adjustmentReason, setAdjustmentReason] = useState('')
  const [selectedReportCell, setSelectedReportCell] = useState<ReportCountRow | null>(null)
  const [recordPreview, setRecordPreview] = useState<{ key: string; record: ReportingRecord } | null>(null)
  const [recordPage, setRecordPage] = useState(1)
  const [recordPageSize, setRecordPageSize] = useState(20)
  const [recordFilters, setRecordFilters] = useState<ReportVersionRecordFiltersValue>({})
  useEffect(() => {
    const updateWorkflowDrawerWidth = () => setWorkflowDrawerWidth(Math.min(1040, window.innerWidth))
    updateWorkflowDrawerWidth()
    window.addEventListener('resize', updateWorkflowDrawerWidth)
    return () => window.removeEventListener('resize', updateWorkflowDrawerWidth)
  }, [])
  const workflow = workflowQuery.isError ? undefined : workflowQuery.data
  const report = workflow?.report ?? null
  const currentVersion = workflow?.versions.find(item => item.versionNo === report?.versionNo)
  const adjustmentHistory = currentVersion?.content.adjustments ?? []
  const latestAdjustmentByRecord = new Map<string, ReportAdjustmentSummary>()
  for (const adjustment of adjustmentHistory) latestAdjustmentByRecord.set(adjustment.recordId, adjustment)
  const excludedRecords = [...latestAdjustmentByRecord.values()].filter(item => item.operation === 'EXCLUDE')
  const reportRows = currentVersion?.content.rows.map(row => ({
    departmentId: row.departmentId,
    departmentName: row.departmentName,
    collegeLevel: row.collegeLevel,
    inspectionTypeId: row.inspectionTypeId,
    inspectionTypeName: row.inspectionType,
    isRequired: false,
    submissionCount: 0,
    draftBatchCount: 0,
    pendingReviewBatchCount: 0,
    returnedBatchCount: 0,
    confirmedBatchCount: 0,
    confirmedRecordCount: row.recordCount,
    pendingReviewOrReturnedRecordCount: 0,
    zeroRecordPendingReviewBatchCount: 0,
    zeroRecordReturnedBatchCount: 0,
    zeroRecordConfirmedBatchCount: row.confirmedZeroReceiptCount,
  })) ?? []
  const displayRows = groupVersionRows(currentVersion?.content.rows ?? [])
  const canGenerate = permissionCoversReportTypes(permissions, 'REPORT_GENERATE', period, summaryRows)
  const canSubmit = permissionCoversReportTypes(permissions, 'REPORT_GENERATE', period, reportRows)
  const canReview = permissionCoversReportTypes(permissions, 'REPORT_REVIEW', period, reportRows)
  const canReturn = permissionCoversReportTypes(permissions, 'REPORT_RETURN', period, reportRows)
  const canCorrect = permissionCoversReportTypes(permissions, 'REPORT_CORRECT', period, reportRows)
  const recordCellKey = selectedReportCell
    ? [period.weekId, currentVersion?.versionNo ?? 0, selectedReportCell.inspectionTypeId].join(':')
    : ''
  const versionRecordsQuery = useReportVersionRecords({
    semesterId: period.semesterId, weekId: period.weekId, versionNo: currentVersion?.versionNo ?? 0,
    ...(selectedReportCell ? {
      inspectionTypeId: selectedReportCell.inspectionTypeId,
    } : {}),
    ...recordFilters,
    page: recordPage, pageSize: recordPageSize,
  }, stage !== 'source' && Boolean(currentVersion && selectedReportCell), onAccessDenied)
  const detailRecordTypeCode = versionRecordsQuery.data?.items[0]?.typeCode
    ?? reportRecordTypeCodeForName(selectedReportCell?.inspectionType)
  const filterOptions = versionRecordsQuery.data?.filterOptions
  const visibleRecordPreview = recordPreview?.key === recordCellKey ? recordPreview.record : null
  const canEditCurrentVersion = ['DRAFT', 'RETURNED', 'FINALIZED'].includes(report?.status ?? '')

  const createDraft = () => generate.mutate({
    semesterId: period.semesterId,
    weekId: period.weekId,
    expectedRowVersion: report?.rowVersion ?? 0,
  }, { onSuccess: () => onStageChange?.(1) })
  const runTransition = (action: ReportTransitionAction, comment = '') => {
    if (!report) return
    transition.mutate({ reportId: report.id, action, body: { rowVersion: report.rowVersion, ...(comment ? { comment } : {}) } }, {
      onSuccess: () => onStageChange?.(action === 'return' ? 1 : action === 'submit' || action === 'approve' ? 2 : 2),
    })
  }

  const hasAction = (code: string) => permissions.some(p=>p.action===code&&p.effect==='ALLOW')&&!permissions.some(p=>p.action===code&&p.effect==='DENY')
  const batchMode = report?.status === 'DRAFT' || report?.status === 'RETURNED'
  const staleBatch = batch && (batch.reportId !== report?.id || batch.rowVersion !== report?.rowVersion)
  const pendingLimitReached = (batch?.items.length ?? 0) >= 200
  const openCorrection = (record: ReportingRecord) => {
    if (!report) return
    setEditingBase({ reportId: report.id, rowVersion: report.rowVersion })
    const staged = batch?.items.find(item => item.record.id === record.id)
    setCorrectionRecord(staged?.record ?? record)
    setCorrectionValues(staged?.values ?? Object.fromEntries(correctionFieldsFor(record).map(field => [field.value, recordFieldValue(record, field.value)])))
    setCorrectionReason(staged?.reason ?? '')
  }

  const saveCorrection = () => {
    if (!report || !correctionRecord || editingBase?.reportId !== report.id || editingBase.rowVersion !== report.rowVersion) return
    const { changes, invalidFields } = correctionChangesFor(correctionRecord, correctionValues)
    if (batchMode && !staleBatch && invalidFields.length === 0 && correctionReason.trim().length >= 5) {
      const items = (batch?.items ?? []).filter(item => item.record.id !== correctionRecord.id)
      if (changes.length) items.push({ record: correctionRecord, values: correctionValues, reason: correctionReason.trim() })
      setBatch(items.length ? { items, reportId: report.id, rowVersion: report.rowVersion, requestId: createIdempotencyKey() } : null)
      setCorrectionRecord(null)
      return
    }
    if (batchMode || changes.length === 0 || invalidFields.length > 0 || correctionReason.trim().length < 5) return
    addCorrection.mutate({ reportId: report.id, body: {
      rowVersion: report.rowVersion, recordId: correctionRecord.id, changes, reason: correctionReason.trim(),
    } }, { onSuccess: () => {
      setCorrectionRecord(null)
      setCorrectionReason('')
      setCorrectionValues({})
      // A correction creates a new immutable snapshot; old filters may no longer match the corrected values.
      setRecordFilters({})
      setRecordPage(1)
      onStageChange?.(1)
    } })
  }

  const batchBody = batch && { requestId: batch.requestId, rowVersion: batch.rowVersion,
    records: batch.items.map(({ record, values, reason }) => ({ recordId: record.id, changes: correctionChangesFor(record, values).changes, reason })),
  }
  const preview = useCorrectionPreview(batch?.reportId ?? '', batchBody, reviewOpen && !staleBatch)
  const previewForbidden = preview.error instanceof ApiError && preview.error.status === 403
  // If the server committed before the response was lost, the visible version may already have advanced.
  const retryOriginal = Boolean(batch && batch.reportId === report?.id && batch.requestId === uncertainRequest)
  const canCommit = canCorrect && (retryOriginal || (batchMode && !staleBatch && (preview.isSuccess || previewForbidden)))
  const submitBatch = () => {
    if (!batch || !batchBody || !canCommit || addCorrection.isPending) return
    addCorrection.mutate({ reportId: batch.reportId, body: report?.publishedVersionId ? {...batchBody,poolAction:"stage"} : batchBody }, {
      onSuccess: () => {
        setReviewOpen(false)
        setBatch(null)
        setUncertainRequest(null)
        setRecordFilters({})
        setRecordPage(1)
      },
      onError: error => {
        setUncertainRequest(error instanceof ApiError && error.status > 0 && error.status < 500 ? null : batch.requestId)
        if (error instanceof ApiError && error.status === 409) void workflowQuery.refetch()
      },
    })
  }

  const previewRecord = (record: ReportingRecord): ReportingRecord => {
    const staged = !staleBatch && batch?.items.find(item => item.record.id === record.id)
    if (!staged) return record
    const changes = correctionChangesFor(staged.record, staged.values).changes
    const fields = Object.fromEntries(changes.filter(change => !change.field.startsWith('details.')).map(change => [change.field, change.afterValue]))
    const details = Object.fromEntries(changes.filter(change => change.field.startsWith('details.')).map(change => [change.field.slice(8), change.afterValue]))
    return { ...record, ...fields, details: { ...record.details, ...details } }
  }

  const openAdjustment = (record: ReportingRecord, operation: 'INCLUDE' | 'EXCLUDE') => {
    setAdjustmentRecord(record)
    setAdjustmentOperation(operation)
    setAdjustmentReason('')
  }

  const saveAdjustment = () => {
    if (!report || !adjustmentRecord || adjustmentReason.trim().length < 5) return
    addAdjustment.mutate({ reportId: report.id, body: {
      rowVersion: report.rowVersion,
      recordId: adjustmentRecord.id,
      operation: adjustmentOperation,
      reason: adjustmentReason.trim(),
    } }, { onSuccess: () => {
      setAdjustmentRecord(null)
      setAdjustmentReason('')
      setSelectedReportCell(null)
    } })
  }

  const reportRowColumns: ColumnsType<ReportCountRow> = [
    { title: '检查类型', dataIndex: 'inspectionType', width: 115, render: (_value, row) => displayReportInspectionTypeName(row.inspectionType, row.inspectionTypeCode) },
    { title: '本版记录数', dataIndex: 'recordCount', align: 'right' },
    { title: '已确认零记录回执', dataIndex: 'confirmedZeroReceiptCount', align: 'right' },
    { title: '记录', key: 'detail', align: 'right', width: 72, fixed: 'right', render: (_value, row) =>
      <Button type="link" size="small" aria-label="查看明细" onClick={() => {
        setRecordPreview(null)
        setSelectedReportCell(row)
        setRecordFilters({})
        setRecordPage(1)
      }}>明细</Button> },
  ]
  const detailColumns: ColumnsType<ReportingRecord> = [
    ...reportRecordColumns(detailRecordTypeCode),
    { title: '提交归属', key: 'sourceUnit', width: 130, render: (_value, record) => record.sourceDepartmentName || '历史归属不可用' },
    { title: '记录明细', key: 'view', width: 96, fixed: 'right', render: (_value, record) =>
      <Button type="link" size="small" onClick={() => setRecordPreview({ key: recordCellKey, record: batch?.items.find(item => item.record.id === record.id)?.record ?? record })}>查看</Button> },
    { title: '本版处理', key: 'actions', width: 150, fixed: 'right', render: (_value, record) => stage === 'draft' && canEditCurrentVersion && canCorrect
      ? <Space size={4}>
        <Button type="link" disabled={Boolean(staleBatch) || (pendingLimitReached && !batch?.items.some(item => item.record.id === record.id))} onClick={() => openCorrection(record)}>{batch?.items.some(item => item.record.id === record.id) ? '编辑待保存修改' : '修正'}</Button>
        <Button type="link" danger disabled={Boolean(batch)} onClick={() => openAdjustment(record, 'EXCLUDE')}>排除</Button>
      </Space>
      : <Typography.Text type="secondary">只读</Typography.Text> },
  ]
  const reviews: ReportReview[] = workflow?.reviews ?? []
  const latestReturn = report?.status === 'RETURNED' ? [...reviews].reverse().find(item => item.action === 'RETURNED' && item.comment) : undefined
  const historyVersions = [...(workflow?.versions ?? [])].sort((left, right) => right.versionNo - left.versionNo)
  const hasHistory = historyVersions.length > 0 || reviews.length > 0 || (workflow?.corrections.length ?? 0) > 0
  const versionHistoryColumns: ColumnsType<ReportVersion> = [
    { title: '版本', key: 'version', width: 140, render: (_value, item) => <Space size={6}>
      <Typography.Text strong>V{item.versionNo}</Typography.Text>
      {item.versionNo === report?.versionNo && <Tag color="blue">当前版本</Tag>}
    </Space> },
    { title: '生成时间', dataIndex: 'createdAt', width: 180, render: (value: string) => new Date(value).toLocaleString('zh-CN') },
    { title: '确认记录', key: 'records', align: 'right', width: 120, render: (_value, item) => `${item.content.confirmedRecordCount} 条` },
    { title: '数据范围', key: 'scope', width: 140, render: (_value, item) => item.content.scopeLimited ? '授权可见范围' : '全周可见数据' },
  ]

  const finalized = report !== null && report.status === 'FINALIZED'
  const correctionValidation = correctionRecord ? correctionChangesFor(correctionRecord, correctionValues) : { changes: [], invalidFields: [] }
  const currentVersionFinalized = Boolean(currentVersion && (
    (finalized && report.versionNo === currentVersion.versionNo)
    || reviews.some(item => item.versionNo === currentVersion.versionNo && item.action === 'FINALIZED')
  ))
  const outputControls = () => currentVersion && <ReportOutputPanel key={currentVersion.id} version={currentVersion} semesterId={period.semesterId} weekId={period.weekId} finalized={currentVersionFinalized} canOutput={permissionCoversReportTypes(permissions, 'REPORT_FILE_OUTPUT', period, currentVersion.content.rows)} />

  return <section className="weekly-report-workflow-panel" aria-label={stage === 'source' ? '来源核对操作' : undefined} aria-labelledby={stage === 'source' ? undefined : 'weekly-report-workflow-title'}>
    {stage !== 'source' && <div className="weekly-report-workflow-heading">
      <Space size="middle" wrap>
        <Typography.Title id="weekly-report-workflow-title" level={4}>本版数据</Typography.Title>
        {currentVersion && <Typography.Text type="secondary">已确认记录 {currentVersion.content.confirmedRecordCount} 条</Typography.Text>}
      </Space>
      {report && <Tag color={report.status === 'RETURNED' ? 'red' : 'blue'}>{reportStatusLabel(report.status)} · V{report.versionNo}</Tag>}
    </div>}
    {workflowQuery.isError && <Alert
      type={workflowQuery.error instanceof ApiError && workflowQuery.error.status === 403 ? 'warning' : 'error'}
      showIcon
      title={workflowQuery.error instanceof ApiError && workflowQuery.error.status === 403 ? '当前账号无权查看完整通报版本' : '通报版本状态加载失败'}
      description={workflowQuery.error instanceof ApiError
        ? workflowQuery.error.status === 403
          ? '你仍可查看已授权的来源汇总；草稿和定稿阶段需要覆盖整版数据的权限。'
          : workflowQuery.error.message
        : '网络或服务异常，请检查后重试。'}
      action={<Button onClick={() => void workflowQuery.refetch()}>重试</Button>}
    />}
    {generate.isError && <Alert type="error" showIcon title={errorMessage(generate.error)} />}
    {workflowQuery.isPending && <Typography.Text type="secondary">正在加载通报版本…</Typography.Text>}
    {stage === 'source' && workflow && !report && <Space orientation="vertical" style={{ width: '100%' }}>
      <Typography.Text type="secondary">草稿将纳入已确认的来源数据。</Typography.Text>
      {!canGenerate && <Alert type="warning" showIcon title="当前账号无权生成草稿" />}
    </Space>}
    {stage === 'source' && report && <Typography.Text type="secondary">该周已有 {reportStatusLabel(report.status)} 数据集 V{report.versionNo}。</Typography.Text>}
    {stage !== 'source' && report && workflow && <Space orientation="vertical" style={{ width: '100%' }}>
      {report.status!=='FINALIZED'&&currentVersion&&(report.publishedVersionId||hasAction('REPORT_PUBLICATION')||hasAction('REPORT_REMOVAL_HANDLE'))&&<ReportRemovals key={report.id+'-'+report.rowVersion} report={report} version={currentVersion} correct={canCorrect} publish={hasAction('REPORT_PUBLICATION')} handle={hasAction('REPORT_REMOVAL_HANDLE')}/>}
      {currentVersion?.content.scopeLimited && <Tooltip title="该版本只覆盖生成账号当时有权查看的范围，不代表完整学院数据。"><Tag color="orange">授权范围版本 ⓘ</Tag></Tooltip>}
      {transition.isError && <Alert type="error" showIcon title={errorMessage(transition.error)} />}
      {addAdjustment.isError && <Alert type="error" showIcon title={errorMessage(addAdjustment.error)} />}
      {latestReturn && <Alert type="warning" showIcon title={`退回原因：${latestReturn.comment}`} />}
      {currentVersion && <ReportVersionIndicators version={currentVersion} mode="overview" />}
      {currentVersion && <section aria-label="按检查类型分类">
        <Table<ReportCountRow> rowKey="inspectionTypeId" size="small" pagination={false} columns={reportRowColumns} dataSource={displayRows} scroll={{ x: 760 }} />
      </section>}
      {stage === 'draft' && <>
        {excludedRecords.length > 0 && <>
          <Typography.Text strong>已从本版排除</Typography.Text>
          <Table<ReportAdjustmentSummary> rowKey="id" size="small" pagination={false} dataSource={excludedRecords} scroll={{ x: 640 }} columns={[
            { title: '对象', key: 'person', render: (_value, item) => `${item.record.studentName || '未命名'} · ${item.record.className || '未标注班级'}` },
            { title: '排除原因', dataIndex: 'reason' },
            { title: '操作', key: 'actions', align: 'right', width: 140, render: (_value, item) => canEditCurrentVersion && canCorrect
              ? <Button type="link" disabled={Boolean(batch)} onClick={() => openAdjustment(item.record, 'INCLUDE')}>恢复纳入</Button>
              : <Typography.Text type="secondary">只读</Typography.Text> },
          ]} />
        </>}
        {addCorrection.isError && <Alert type="error" showIcon title={errorMessage(addCorrection.error)} />}
      </>}
      {hasHistory && <section className="weekly-report-history" role="group" aria-label="版本记录">
        <div className="weekly-report-history-heading">
          <div className="weekly-report-history-message">
            <Typography.Text strong>版本记录 · {historyVersions.length} 个版本</Typography.Text>
            <Typography.Text type="secondary">版本记录只读；完整内容和审核记录请在通报归档中查看。</Typography.Text>
          </div>
          <a href="/reports/archive">打开通报归档</a>
        </div>
        {historyVersions.length > 0 ? <Table<ReportVersion>
          aria-label="只读版本记录"
          className="weekly-report-history-table"
          rowKey="id"
          size="small"
          pagination={false}
          dataSource={historyVersions}
          columns={versionHistoryColumns}
          scroll={{ x: 580 }}
        /> : <Typography.Text type="secondary">本周已有审核或修正记录。</Typography.Text>}
      </section>}
    </Space>}
    <ExpandableDrawer rootClassName="weekly-report-record-drawer" classNames={{ wrapper: 'weekly-report-record-drawer-wrapper' }}
      title={selectedReportCell ? `${displayReportInspectionTypeName(selectedReportCell.inspectionType, selectedReportCell.inspectionTypeCode)} · V${currentVersion?.versionNo ?? ''}` : '本版记录明细'} open={Boolean(selectedReportCell)}
      size={workflowDrawerWidth} onClose={() => { setSelectedReportCell(null); setRecordPreview(null) }} destroyOnHidden>
      {selectedReportCell && <Space orientation="vertical" size="middle" style={{ display: 'flex' }}>
        {versionRecordsQuery.isError && <Alert type="error" showIcon title="记录明细加载失败" action={<Button onClick={() => void versionRecordsQuery.refetch()}>重试</Button>} />}
        {batch && <Button onClick={() => setReviewOpen(true)}>查看待保存修改（{batch.items.length}）</Button>}
        {stage === 'draft' && <Typography.Text type="secondary">明细来自当前版本保存的记录；待保存修改可跨页核对，确认成版后生效。</Typography.Text>}
        {!canCorrect && stage === 'draft' && <Typography.Text type="secondary">当前账号没有通报修正权限，记录仅供查看。</Typography.Text>}
        {reportRecordUsesPersonFilters(detailRecordTypeCode) && <ReportVersionRecordFilters key={`${currentVersion?.versionNo ?? 0}:${selectedReportCell.inspectionTypeId}`}
          filterOptions={filterOptions}
          onApply={filters => { setRecordFilters(filters); setRecordPage(1) }} />}
        <Table<ReportingRecord> className="report-record-table" rowKey="id" size="middle" columns={detailColumns} dataSource={(versionRecordsQuery.data?.items ?? []).map(previewRecord)}
          loading={versionRecordsQuery.isPending || versionRecordsQuery.isFetching}
          locale={{ emptyText: versionRecordsQuery.isError ? '记录明细加载失败' : Object.values(recordFilters).some(Boolean) ? '没有符合筛选条件的本版记录' : '该分类下没有本版记录' }}
          scroll={{ x: reportRecordTableWidth(detailColumns) }} pagination={{ current: recordPage, pageSize: recordPageSize,
            total: versionRecordsQuery.data?.total ?? 0, showSizeChanger: true, pageSizeOptions: [10, 20, 50, 100],
            showTotal: total => `共 ${total} 条本版记录`, onChange: (page, pageSize) => {
              if (pageSize !== recordPageSize) { setRecordPageSize(pageSize); setRecordPage(1) } else setRecordPage(page)
            } }} />
      </Space>}
    </ExpandableDrawer>
    <Modal className="report-record-detail-modal" title="记录明细" width={960} open={Boolean(visibleRecordPreview)} footer={null}
      onCancel={() => setRecordPreview(null)} destroyOnHidden>
      {visibleRecordPreview && <ReportRecordSnapshotCard record={visibleRecordPreview} versionNo={currentVersion?.versionNo ?? 1} title={`V${currentVersion?.versionNo ?? 1} · 记录快照`} />}
    </Modal>
    <div className="weekly-report-stage-actions" role="region" aria-label="当前阶段操作">
      <div className="weekly-report-stage-actions-inner">
        {stage === 'source' && workflow && !report && canGenerate && <Button type="primary" loading={generate.isPending} onClick={createDraft}>确认数据并生成草稿</Button>}
        {stage === 'source' && report && <Button type="primary" onClick={() => onStageChange?.(report.status === 'DRAFT' || report.status === 'RETURNED' ? 1 : 2)}>
          {report.status === 'DRAFT' || report.status === 'RETURNED' ? '继续编制草稿' : '查看定稿确认'}
        </Button>}
        {stage === 'draft' && report && <Space wrap>
          {batch && <Button onClick={() => setReviewOpen(true)}>查看待保存修改（{batch.items.length}）</Button>}
          {(report.status === 'DRAFT' || report.status === 'RETURNED') && canGenerate && <Popconfirm title="读取最新已确认来源并生成新版本？" description="本版手工修正和排除项不会自动沿用，旧版本仍保留。" okText="生成新版本" cancelText="取消" onConfirm={createDraft}>
            <Button disabled={Boolean(batch)} loading={generate.isPending}>读取最新数据</Button>
          </Popconfirm>}
          {(report.status === 'DRAFT' || report.status === 'RETURNED') && canSubmit && <Button type="primary" disabled={Boolean(batch)} loading={transition.isPending} onClick={() => runTransition('submit')}>草稿无误，进入定稿确认</Button>}
          {outputControls()}
        </Space>}
        {stage === 'final' && report && <Space wrap>
          {report.status === 'DRAFT' || report.status === 'RETURNED' ? <Button onClick={() => onStageChange?.(1)}>返回草稿修订</Button> : null}
          {report.status === 'PENDING_REVIEW' && canReview && <Button type="primary" loading={transition.isPending} onClick={() => runTransition('approve')}>审核通过</Button>}
          {(report.status === 'PENDING_REVIEW' || (report.status === 'FINALIZING' && report.publishedVersionId)) && canReturn && <Button danger loading={transition.isPending} onClick={() => { setReturnComment(''); setReturnOpen(true) }}>退回草稿</Button>}
          {report.status === 'FINALIZING' && permissionCoversReportTypes(permissions, 'REPORT_FINALIZE', period, reportRows) && <Button type="primary" loading={transition.isPending} onClick={() => runTransition('finalize')}>确认定稿数据</Button>}
          {finalized && outputControls()}
        </Space>}
      </div>
    </div>
    <ExpandableDrawer title="本次修订" size="min(760px, 100vw)" open={reviewOpen && Boolean(batch)}
      closable={!addCorrection.isPending} keyboard={!addCorrection.isPending} destroyOnHidden
      onClose={() => { if (!addCorrection.isPending) setReviewOpen(false) }}
      footer={<Space wrap>
        <Button disabled={addCorrection.isPending} onClick={() => setReviewOpen(false)}>继续编辑</Button>
        <Button type="primary" disabled={!canCommit} loading={addCorrection.isPending} onClick={submitBatch}>{report?.publishedVersionId?'加入共享同步池':'生成修订草稿'}</Button>
      </Space>}>
      {staleBatch && !retryOriginal && <Alert type="warning" title="草稿版本已变化，请对照以下修改，撤销旧项后按新版重新核对。" />}
      {addCorrection.isError && <Alert type="error" title={errorMessage(addCorrection.error)} />}
      {retryOriginal && <Alert type="warning" title="尚未确认上次提交结果，可用原请求重试。" />}
      {preview.isFetching && <Typography.Text role="status">正在核算修改后的周统计…</Typography.Text>}
      {preview.isError && !previewForbidden && <Alert type="error" title={errorMessage(preview.error)} action={<Button onClick={() => void preview.refetch()}>重试预览</Button>} />}
      {previewForbidden && <Typography.Text>当前权限范围无法预览全周统计。</Typography.Text>}
      {currentVersion && preview.isSuccess && (preview.data
        ? <details><summary>查看修改后的周统计</summary><ReportVersionIndicators version={{ ...currentVersion, content: { ...currentVersion.content, indicators: preview.data } }} mode="overview" /></details>
        : <Typography.Text>该历史版本未保存统计口径。</Typography.Text>)}
      {batch?.items.map(({ record, values, reason }) => <section key={record.id}>
        <Typography.Text strong>{[recordPeople(record), record.className, record.details.date, record.details.time].filter(Boolean).join(' · ')}</Typography.Text>
        <Table rowKey="field" size="small" pagination={false} tableLayout="fixed"
          dataSource={correctionChangesFor(record, values).changes} columns={[
            { title: '字段', dataIndex: 'field', render: field => correctionFields.find(item => item.value === field)?.label },
            { title: '修改前', render: (_, change) => recordFieldValue(record, change.field) || '空' },
            { title: '修改后', dataIndex: 'afterValue', render: value => value === '' ? '空' : value },
          ]} />
        <p>修正依据：{reason}</p>
        <Button disabled={addCorrection.isPending} onClick={() => {
          const items = batch.items.filter(item => item.record.id !== record.id)
          setBatch(items.length ? { ...batch, items, requestId: createIdempotencyKey() } : null)
          if (!items.length) setReviewOpen(false)
        }}>撤销此条</Button>
      </section>)}
    </ExpandableDrawer>
    <Modal className="report-correction-modal" width={960} title={correctionRecord ? `编辑 V${currentVersion?.versionNo ?? ''} 通报记录` : '编辑通报记录'} open={Boolean(correctionRecord)}
      okText={batchMode ? '加入待保存修改' : '保存修改并生成新版本'} cancelText="取消" confirmLoading={addCorrection.isPending}
      okButtonProps={{ disabled: !correctionRecord || editingBase?.reportId !== report?.id || editingBase?.rowVersion !== report?.rowVersion || correctionReason.trim().length < 5 || (!correctionValidation.changes.length && !batch?.items.some(item => item.record.id === correctionRecord.id)) || correctionValidation.invalidFields.length > 0 }}
      onCancel={() => setCorrectionRecord(null)} onOk={saveCorrection} destroyOnHidden>
      {correctionRecord && <div className="report-correction-form">
        {editingBase?.rowVersion !== report?.rowVersion && <Alert type="warning" title="草稿版本已变化，请关闭后重新核对该条记录。" />}
        <section className="report-correction-snapshot" aria-label="当前版本记录快照">
          <ReportRecordSnapshotCard record={correctionRecord} versionNo={currentVersion?.versionNo ?? 1} />
        </section>
        <Form layout="vertical" className="report-correction-fields-form" colon={false}>
          <section aria-labelledby="report-correction-fields-title">
            <Typography.Text id="report-correction-fields-title" strong>修正字段</Typography.Text>
            <div className="report-correction-field-grid">
              {correctionFieldsFor(correctionRecord).map(field => {
                const fieldLabel = correctionRecord.typeCode === 'ATTENDANCE_RATE' && field.value === 'details.absenceHours' ? '缺课节次数' : field.label
                const multiline = field.value === 'details.description' || field.value === 'details.remark'
                const value = correctionValues[field.value] ?? ''
                const integerValue = field.value === 'details.penaltyCount' || field.value === 'details.absenceCount'
                  || (correctionRecord.typeCode === 'ATTENDANCE_RATE' && field.value === 'details.penaltyHours')
                const numericValue = field.numeric && value !== '' ? Number(value) : null
                const updateValue = (nextValue: string) => setCorrectionValues(current => ({ ...current, [field.value]: nextValue }))
                return <Form.Item key={field.value} label={fieldLabel}
                  className={`report-correction-field${multiline ? ' report-correction-field--wide' : ''}`}>
                  {field.value === 'details.result' ? <Select aria-label={fieldLabel} value={value || undefined}
                    options={['EXCELLENT', 'QUALIFIED', 'UNQUALIFIED'].map(option => ({ value: option, label: inspectionResultLabel(option) }))}
                    onChange={updateValue} /> : multiline
                    ? <Input.TextArea aria-label={fieldLabel} rows={2} value={value}
                      onChange={event => updateValue(event.target.value)} /> : field.numeric
                      ? <InputNumber aria-label={fieldLabel} min={0} precision={integerValue ? 0 : undefined} step={integerValue ? 1 : 0.1}
                        style={{ width: '100%' }} value={Number.isFinite(numericValue) ? numericValue : null}
                        onChange={nextValue => updateValue(nextValue === null ? '' : String(nextValue))} /> : field.value === 'details.date'
                        ? <Input aria-label={fieldLabel} inputMode="numeric" placeholder="YYYY-MM-DD" value={value}
                          onChange={event => updateValue(event.target.value)} />
                        : field.value === 'details.time'
                          ? <Input aria-label={fieldLabel} inputMode="numeric" placeholder="HH:mm:ss" value={value}
                            onChange={event => updateValue(event.target.value)} />
                          : <Input aria-label={fieldLabel} value={value} onChange={event => updateValue(event.target.value)} />}
                </Form.Item>
              })}
            </div>
          </section>
          {correctionValidation.invalidFields.length > 0 && <Alert type="warning" showIcon title={`请修正无效字段：${correctionValidation.invalidFields.join('、')}`} />}
          <Form.Item label="处理说明（审计留痕）" className="report-correction-reason">
            <Input.TextArea aria-label="处理说明" rows={3} maxLength={500} showCount value={correctionReason} onChange={event => setCorrectionReason(event.target.value)} />
          </Form.Item>
          <Typography.Text type="secondary">处理说明至少填写 5 个字；每个修改值会保存在新版本和修正审计中。</Typography.Text>
          {addCorrection.isError && <Alert type="error" showIcon title="修正未保存" description={errorMessage(addCorrection.error)} />}
        </Form>
      </div>}
    </Modal>
    <Modal title={adjustmentOperation === 'EXCLUDE' ? '从本版排除记录' : '恢复纳入本版'} open={Boolean(adjustmentRecord)}
      okText={adjustmentOperation === 'EXCLUDE' ? (report?.publishedVersionId && report.status !== 'FINALIZED' ? '加入共享同步池' : '排除并生成新版本') : '恢复并生成新版本'} cancelText="取消" confirmLoading={addAdjustment.isPending}
      okButtonProps={{ disabled: adjustmentReason.trim().length < 5 }} onCancel={() => setAdjustmentRecord(null)} onOk={saveAdjustment} destroyOnHidden>
      {adjustmentRecord && <Space orientation="vertical" size="middle" style={{ display: 'flex' }}>
        <Typography.Text>{recordPeople(adjustmentRecord)} · {adjustmentRecord.className || '未标注班级'}</Typography.Text>
        <label>调整原因<Input.TextArea aria-label="调整原因" rows={3} maxLength={500} showCount value={adjustmentReason} onChange={event => setAdjustmentReason(event.target.value)} /></label>
        <Typography.Text type="secondary">只调整通报版本，部门已确认的来源记录不会被删除或改写。</Typography.Text>
      </Space>}
    </Modal>
    <Modal title="退回通报修改" open={returnOpen} okText="确认退回" cancelText="取消" confirmLoading={transition.isPending}
      okButtonProps={{ danger: true, disabled: !returnComment.trim() }} onCancel={() => setReturnOpen(false)}
      onOk={() => {
        if (!returnComment.trim()) return
        runTransition('return', returnComment.trim())
        setReturnOpen(false)
      }}>
      <Input.TextArea aria-label="退回原因" maxLength={1000} showCount rows={4} value={returnComment} onChange={event => setReturnComment(event.target.value)} />
    </Modal>
  </section>
}
