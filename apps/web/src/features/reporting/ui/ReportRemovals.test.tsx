import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { ConfigProvider } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import { StrictMode, type ComponentProps } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReportState, ReportVersion } from '../../../entities/reporting/model/reporting'
import { ApiError, apiRequest } from '../../../shared/api/httpClient'
import type { ReviewItem } from '../../../shared/api/removalApi'
import { ReportRemovals } from './ReportRemovals'

vi.mock('../../../shared/api/httpClient', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../../shared/api/httpClient')>()),
  apiRequest: vi.fn(),
}))

const api = vi.mocked(apiRequest)
const report: ReportState = {
  id: 'report-1',
  semesterId: 'semester-1',
  weekId: 'week-1',
  status: 'DRAFT',
  versionNo: 2,
  rowVersion: 17,
  updatedAt: '2026-12-15T00:00:00Z',
  publishedVersionId: 'version-1',
}
const version: ReportVersion = {
  id: 'version-2',
  versionNo: 2,
  createdAt: report.updatedAt,
  createdBy: 'staff-1',
  content: {
    period: {
      academicYearId: 'year-1',
      academicYearName: '测试学年',
      semesterId: report.semesterId,
      semesterName: '测试学期',
      weekId: report.weekId,
      weekNo: 1,
      startDate: '2026-12-14',
      endDate: '2026-12-20',
    },
    scopeLimited: false,
    statisticsRuleVersion: 'v1',
    confirmedRecordCount: 3,
    rows: [],
    incompleteCells: [],
    corrections: [],
    generatedAt: report.updatedAt,
  },
}
const application: ReviewItem = {
  id: 'application-1',
  studentName: '测试学生',
  studentNumber: '20260001',
  className: '测试班级',
  inspectionTypeName: '到课',
  inspectionTypeCode: 'ATTENDANCE_RATE',
  occurredAt: '2026-12-15',
  courseName: '软件工程',
  periods: [3, 4],
  requestedPeriods: [3, 4],
  attachments: [],
  version: 4,
  submissionVersion: 2,
  description: '第 4 节在场，请核验。',
  status: 'PENDING',
}
const applicationsPath = '/reports/report-1/removal-applications'
const correctionsPath = '/reports/report-1/corrections'

function queueResult(item: ReviewItem = application) {
  return { items: [item], total: 1, page: 1, pageSize: 20 }
}

function renderPanel(props: Partial<ComponentProps<typeof ReportRemovals>>) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <StrictMode>
      <ConfigProvider locale={zhCN} theme={{ token: { motion: false } }}>
        <QueryClientProvider client={client}>
          <ReportRemovals report={report} version={version} publish={false} handle={false} correct={false} {...props} />
        </QueryClientProvider>
      </ConfigProvider>
    </StrictMode>,
  )
}

function requestBodies(path: string) {
  return api.mock.calls.flatMap(([endpoint, init]) =>
    endpoint === path && typeof init?.body === 'string' ? [JSON.parse(init.body)] : [],
  )
}

async function confirm(title: string) {
  const prompt = await screen.findByText(title)
  const overlay = prompt.closest('.ant-popconfirm')
  if (!(overlay instanceof HTMLElement)) throw new Error('未找到当前操作的确认框')
  const confirmButton = await within(overlay).findByRole('button', { name: /^确\s*定$/ })
  fireEvent.click(confirmButton)
}

async function applicationDetail() {
  const title = await screen.findByText('申请详情', { selector: '.ant-modal-title' })
  const dialog = title.closest('[role="dialog"]')
  if (!(dialog instanceof HTMLElement)) throw new Error('未找到申请详情弹窗')
  return within(dialog)
}

async function openApplication() {
  fireEvent.click(screen.getByRole('button', { name: '学生申请' }))
  const review = await screen.findByRole('button', { name: /^核\s*验$/ })
  fireEvent.click(review)
  return applicationDetail()
}

describe('周通报销记录办理', () => {
  beforeEach(() => {
    api.mockReset()
  })

  it('按查询按钮才提交学生检索，关键字进入请求体且重置清空输入', async () => {
    api.mockResolvedValue(queueResult())
    renderPanel({ handle: true })
    fireEvent.click(screen.getByRole('button', { name: '学生申请' }))
    const field = await screen.findByPlaceholderText('姓名或学号')
    fireEvent.change(field, { target: { value: '  测试学生  ' } })
    const path = applicationsPath + '/search'
    expect(requestBodies(path)).toEqual([])
    fireEvent.click(await screen.findByRole('button', { name: /^查\s*询$/ }))
    await waitFor(() => expect(requestBodies(path)).toEqual([{ page: 1, pageSize: 20, keyword: '测试学生' }]))
    fireEvent.click(screen.getByRole('button', { name: /^重\s*置$/ }))
    await waitFor(() => expect(screen.getByPlaceholderText('姓名或学号')).toHaveValue(''))
  })

  it('单独的公示权只显示公示，确认前不写入，失败保留原公示状态', async () => {
    api.mockRejectedValue(new ApiError(503, 'SERVICE_UNAVAILABLE', '公示服务暂不可用'))
    renderPanel({ publish: true })
    expect(screen.queryByRole('button', { name: '学生申请' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '同步池' })).not.toBeInTheDocument()
    expect(api).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: '公示草稿' }))
    expect(await screen.findByText('确认整版公示 V2？')).toBeInTheDocument()
    expect(api).not.toHaveBeenCalled()
    await confirm('确认整版公示 V2？')
    expect(await screen.findByRole('alert')).toHaveTextContent('公示服务暂不可用')
    expect(screen.getByText('当前版本待替换公示')).toBeVisible()
    expect(requestBodies('/reports/report-1/publication')).toEqual([{ versionId: 'version-2', rowVersion: 17 }])
  })

  it('单独的办理权可刷新被拒绝的队列，并按所选节次提交当前申请及材料版本', async () => {
    let listAttempts = 0
    let decided = false
    api.mockImplementation(async (path) => {
      if (path === applicationsPath + '?page=1&pageSize=20') {
        if (++listAttempts === 1) throw new ApiError(403, 'FORBIDDEN', '没有办理权限')
        return queueResult(decided ? { ...application, status: 'APPROVED' } : application)
      }
      if (path === applicationsPath + '/application-1/approve') {
        decided = true
        return undefined
      }
      throw new Error('测试收到未预期的 API 请求 ' + path)
    })
    renderPanel({ handle: true })
    expect(screen.queryByRole('button', { name: '公示草稿' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '同步池' })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '学生申请' }))
    const error = await screen.findByRole('alert')
    expect(error).toHaveTextContent('没有办理权限')
    fireEvent.click(within(error).getByRole('button', { name: /^刷\s*新$/ }))
    fireEvent.click(await screen.findByRole('button', { name: /^核\s*验$/ }))
    const detail = await applicationDetail()
    await waitFor(() => expect(detail.getByText(application.description)).toBeVisible())
    const approve = detail.getByRole('button', { name: '通过并加入同步池' })
    expect(approve).toBeDisabled()
    fireEvent.click(detail.getByRole('checkbox', { name: '第3节' }))
    fireEvent.change(detail.getByRole('textbox', { name: '内部核验依据' }), { target: { value: '核验签到表' } })
    expect(approve).toBeEnabled()
    fireEvent.click(approve)
    await waitFor(() =>
      expect(requestBodies(applicationsPath + '/application-1/approve')).toEqual([
        {
          version: 4,
          submissionVersion: 2,
          reason: '核验签到表',
          periods: [4],
        },
      ]),
    )
    expect(await screen.findByText('待同步')).toBeVisible()
    await waitFor(() =>
      expect(screen.queryByText('申请详情', { selector: '.ant-modal-title' })).not.toBeInTheDocument(),
    )
  })

  it('驳回须有独立的学生可见说明，旧版本失败保留两段输入', async () => {
    api.mockImplementation(async (path) => {
      if (path === applicationsPath + '?page=1&pageSize=20') return queueResult()
      if (path === applicationsPath + '/application-1/reject') {
        throw new ApiError(409, 'REMOVAL_CONFLICT', '申请已变化，请刷新后核验')
      }
      throw new Error('测试收到未预期的 API 请求 ' + path)
    })
    renderPanel({ handle: true })
    const detail = await openApplication()
    const internal = detail.getByRole('textbox', { name: '内部核验依据' })
    fireEvent.change(internal, { target: { value: '内部材料核验依据' } })
    expect(detail.getAllByRole('textbox')).toHaveLength(1)
    fireEvent.click(detail.getByRole('radio', { name: '驳回' }))
    const reject = detail.getByRole('button', { name: '确认驳回' })
    const publicReply = detail.getByRole('textbox', { name: '驳回说明' })
    expect(publicReply).toHaveValue('')
    expect(detail.getAllByRole('textbox')).toHaveLength(1)
    expect(reject).toBeDisabled()
    fireEvent.change(publicReply, { target: { value: '本次材料未覆盖争议节次。' } })
    fireEvent.click(reject)
    expect(await screen.findByText('确认驳回并告知学生？')).toBeInTheDocument()
    expect(requestBodies(applicationsPath + '/application-1/reject')).toEqual([])
    await confirm('确认驳回并告知学生？')
    expect(await detail.findByRole('alert')).toHaveTextContent('申请已变化，请刷新后核验')
    expect(publicReply).toHaveValue('本次材料未覆盖争议节次。')
    fireEvent.click(detail.getByRole('radio', { name: '通过' }))
    expect(detail.getByRole('textbox', { name: '内部核验依据' })).toHaveValue('内部材料核验依据')
    expect(requestBodies(applicationsPath + '/application-1/reject')).toEqual([
      {
        version: 4,
        submissionVersion: 2,
        reason: '本次材料未覆盖争议节次。',
        studentMessage: '本次材料未覆盖争议节次。',
      },
    ])
  })

  it('共享池完整显示两类来源，预览失败禁止提交，响应丢失时用同一请求编号重试', async () => {
    let previewAttempts = 0
    let syncAttempts = 0
    api.mockImplementation(async (path, init) => {
      if (path === correctionsPath + '/preview') {
        if (++previewAttempts === 1) throw new ApiError(503, 'SERVICE_UNAVAILABLE', '统计预览暂不可用')
        return { indicators: { classes: [] } }
      }
      if (path === correctionsPath && typeof init?.body === 'string') {
        const { poolAction } = JSON.parse(init.body)
        if (poolAction === 'list')
          return {
            poolToken: 'pool-token',
            items: [
              {
                id: 'manual-1',
                source: 'manual',
                recordId: 'record-1',
                name: '测试记录',
                reason: '复核课程',
                changes: [{ field: 'details.remark', afterValue: '已确认' }],
              },
              {
                id: 'application-1',
                source: 'application',
                recordId: 'record-2',
                name: '测试申请',
                reason: '核验通过',
                periods: [4],
                changes: [],
              },
            ],
          }
        if (poolAction === 'sync') {
          if (++syncAttempts === 1) throw new ApiError(503, 'SERVICE_UNAVAILABLE', '同步响应暂未确认')
          return { report: { ...report, rowVersion: 18, versionNo: 3 } }
        }
      }
      throw new Error('测试收到未预期的 API 请求 ' + path)
    })
    renderPanel({ correct: true })
    fireEvent.click(screen.getByRole('button', { name: '同步池' }))
    expect(await screen.findByText('手动修正')).toBeVisible()
    expect(await screen.findByText('学生申请')).toBeVisible()
    const failure = await screen.findByRole('alert')
    expect(failure).toHaveTextContent('统计预览暂不可用')
    const sync = screen.getByRole('button', { name: '全部同步（2 项）' })
    expect(sync).toBeDisabled()
    fireEvent.click(within(failure).getByRole('button', { name: /^刷\s*新$/ }))
    await waitFor(() => expect(sync).toBeEnabled())
    expect(screen.queryByText('本版指标')).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: /周指标/ })).not.toBeInTheDocument()
    expect(requestBodies(correctionsPath + '/preview')).toEqual([
      expect.objectContaining({ rowVersion: 17, poolAction: 'sync', poolToken: 'pool-token', records: [] }),
      expect.objectContaining({ rowVersion: 17, poolAction: 'sync', poolToken: 'pool-token', records: [] }),
    ])
    fireEvent.click(sync)
    await confirm('全部同步并生成 V3？')
    expect(await screen.findByRole('alert')).toHaveTextContent('同步响应暂未确认')
    fireEvent.click(sync)
    await confirm('全部同步并生成 V3？')
    await waitFor(() => expect(syncAttempts).toBe(2))
    const commits = requestBodies(correctionsPath).filter((body) => body.poolAction === 'sync')
    expect(commits).toHaveLength(2)
    expect(commits[0]).toEqual({
      rowVersion: 17,
      poolAction: 'sync',
      poolToken: 'pool-token',
      records: [],
      requestId: expect.any(String),
    })
    expect(commits[1]).toEqual(commits[0])
  })
})
