import { Overview, RecordReadout, Status, Summary } from './Readout'
import { TaskHeader } from './TaskHeader'
import { ListState } from '../../shared/ListState'
import { ConfirmSheet } from '../../shared/Sheet'
import { useReturnFocus } from '../../shared/useReturnFocus'
import { PageHeader } from '../../shared/PageHeader'
import { Icon } from '../../shared/Icon'
import { useEffect, useState } from 'react'
import { setWorking } from './navigationGuard'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { request } from '../../shared/api/session'
import {
  batchDetail as validateBatchDetail,
  page as validatePage,
  record as validateRecord,
} from './validate'
import { useListFilters } from './useListFilters'
import { FilterSheet, type Filters } from './Filters'
import { queryString } from './optionsApi'
import { Recovery } from './Recovery'
import { remember, forget } from '../operations/pending'
import { bindOperation, newOperation, type Operation, type Receipt } from '../operations/operation'
import type { InspectionType, RecordItem } from './Entry'
type Scope = {
  semesterId: string
  weekId: string
  departmentId: string
  inspectionTypeId: string
}
type Page<T> = {
  items: T[]
  total: number
  page: number
  pageSize: number
}
type BatchRecord = {
  id: string
  rowVersion: number
  status: string
  studentName: string
  className: string
  date: string
  objectName: string
  courseName: string
  period: string
  result: string
  canEdit: boolean
}
type Batch = {
  id: string
  status: string
  returnReason?: string
  rowVersion: number
  revisionNo: number
  departmentName?: string
  semesterName?: string
  weekNo?: number
  recordCount?: number
  submittedAt?: string
  records: BatchRecord[]
  revisions?: {
    revisionNo: number
    submittedAt: string
    records: BatchRecord[]
  }[]
}
export function Lists({
  currentWeek,
  rememberEntry,
  editing,
  type,
  mode,
  onBack,
  onEdit,
}: {
  currentWeek?: { id: string; semesterId: string } | null
  rememberEntry: ReturnType<ReturnType<typeof useReturnFocus>>
  editing: boolean
  type: InspectionType
  mode: 'records' | 'submit' | 'submissions'
  onBack: () => void
  onEdit: (item: RecordItem) => void
}) {
  const [confirming, setConfirming] = useState<'submit' | 'resubmit' | null>(null)
  const {
    filters,
    setFilters,
    initialized,
    error: calendarError,
  } = useListFilters(type.code, mode, type.canView, currentWeek)
  const semesterId = filters.semester?.id ?? '',
    weekId = filters.week?.id ?? '',
    departmentId = filters.department?.id ?? ''
  const [page, setPage] = useState(1),
    [selected, setSelected] = useState<RecordItem[]>([]),
    [review, setReview] = useState(false),
    [verified, setVerified] = useState(false),
    [message, setMessage] = useState(''),
    [busy, setBusy] = useState(false),
    [pending, setPending] = useState<Operation | null>(null)
  const [search, setSearch] = useState(''),
    [keyword, setKeyword] = useState(''),
    [invalid, setInvalid] = useState<string[]>([])
  const [visibleRows, showRows] = useState(5)
  const [params, setParams] = useSearchParams()
  const batchId = params.get('batch') ?? '',
    detailId = params.get('detail') ?? ''
  const returnFocus = useReturnFocus(
    editing ? 'edit' : detailId ? 'detail' : batchId ? 'batch' : review ? 'review' : 'list',
  )
  const setBatchId = (id: string) => {
    showRows(5)
    const next = new URLSearchParams(params)
    if (id) next.set('batch', id)
    else next.delete('batch')
    setParams(next)
  }
  const setDetailId = (id: string) => {
    const next = new URLSearchParams(params)
    if (id) next.set('detail', id)
    else next.delete('detail')
    setParams(next)
  }
  useEffect(() => () => setWorking(false), [])
  function work(value: boolean) {
    setWorking(value)
    setBusy(value)
  }
  const semesterLabel = filters.semester?.label,
    weekLabel = filters.week?.label,
    departmentLabel = filters.department?.label
  const client = useQueryClient(),
    scope: Scope = { semesterId, weekId, departmentId, inspectionTypeId: type.id },
    ready = initialized && (mode !== 'submit' || (!!semesterId && !!weekId && !!departmentId))
  const query = useQuery({
    queryKey: ['mobile-list', mode, scope, page, keyword, filters.studentClass?.id],
    queryFn: async () => {
      const queryFilters = { ...scope, page, pageSize: 20, classId: filters.studentClass?.id }
      const value =
        mode === 'submit' && keyword
          ? await request<unknown>('/submission-candidates/search', {
              method: 'POST',
              body: JSON.stringify({ ...queryFilters, keyword }),
            })
          : await request<unknown>(
              `/${mode === 'records' ? 'inspections' : mode === 'submit' ? 'submission-candidates' : 'submissions'}?${queryString(queryFilters)}`,
            )
      return validatePage(value, mode, page) as Page<RecordItem | Batch>
    },
    enabled: ready,
  })
  const detail = useQuery({
    queryKey: ['mobile-record', detailId],
    queryFn: async () =>
      validateRecord(await request<unknown>(`/inspections/${encodeURIComponent(detailId)}`), true),
    enabled: !!detailId,
  })
  const batch = useQuery({
    queryKey: ['mobile-batch', batchId],
    queryFn: async () =>
      validateBatchDetail(
        await request<unknown>(`/submissions/${encodeURIComponent(batchId)}`),
      ) as Batch,
    enabled: !!batchId,
  })
  function change(next: Filters) {
    setFilters(next)
    setMessage('')
    setSelected([])
    setSearch('')
    setKeyword('')
    setInvalid([])
    setReview(false)
    setVerified(false)
    setPage(1)
  }
  function done(receipt: Receipt) {
    if (pending) forget(pending)
    setPending(null)
    if (receipt.outcome === 'APPLIED') {
      setMessage('操作已生效，请刷新列表核对最新状态。')
      if (receipt.resourceId && mode === 'submit') setBatchId(receipt.resourceId)
      setSelected([])
      setReview(false)
      setVerified(false)
      void client.invalidateQueries()
    } else setMessage('本次操作未执行，可以修改后重试。')
  }
  async function verify() {
    const refreshed = selected.map((old) => {
      const fresh = query.data?.items.find((item) => item.id === old.id) as RecordItem | undefined
      return fresh && fresh.rowVersion > old.rowVersion ? fresh : old
    })
    if (refreshed.some((r, i) => r.rowVersion !== selected[i].rowVersion)) {
      setSelected(refreshed)
      setVerified(false)
      setMessage('所选记录已更新，请重新核对后送审。')
      return
    }
    work(true)
    setMessage('')
    try {
      const response = await request<{
        items: {
          id: string
          version: number
          eligible: boolean
          summary?: RecordItem
        }[]
      }>('/submission-candidates/verify', {
        method: 'POST',
        body: JSON.stringify({
          scope,
          records: selected.map((r) => ({ id: r.id, version: r.rowVersion })),
        }),
      })
      if (
        !response ||
        !Array.isArray(response.items) ||
        response.items.length !== selected.length ||
        new Set(response.items.map((i) => i?.id)).size !== selected.length ||
        response.items.some(
          (i) =>
            !i ||
            typeof i.id !== 'string' ||
            typeof i.version !== 'number' ||
            typeof i.eligible !== 'boolean',
        )
      )
        throw new Error('invalid verify response')
      const invalidIds = response.items.filter((i) => !i.eligible && !i.summary).map((i) => i.id)
      setInvalid(invalidIds)
      const refreshedByVerify = selected.map((old) => {
        const item = response.items.find((i) => i.id === old.id)
        if (!item?.summary)
          return item && !item.eligible
            ? {
                ...old,
                studentName: '',
                className: '',
                currentDormitoryName: '',
                currentCourseName: '',
                currentClassroomName: '',
                details: { date: '' },
              }
            : old
        const summary = validateRecord(item.summary)
        if (summary.id !== old.id || summary.rowVersion !== item.version)
          throw new Error('invalid summary')
        return summary
      })
      if (refreshedByVerify.some((r, i) => r.rowVersion !== selected[i].rowVersion)) {
        setSelected(refreshedByVerify)
        setVerified(false)
        setMessage('所选记录已更新，请重新核对后送审。')
        return
      }
      if (invalidIds.length) setSelected(refreshedByVerify)
      if (
        response.items.length !== selected.length ||
        response.items.some(
          (i) => !i.eligible || !selected.some((r) => r.id === i.id && r.rowVersion === i.version),
        )
      ) {
        setVerified(false)
        setMessage('部分记录已变化或失去资格，请刷新后重新选择。')
      } else {
        setVerified(true)
        setReview(true)
      }
    } catch {
      setVerified(false)
      setMessage('核验失败，请重试；已选记录仍保留。')
    } finally {
      work(false)
    }
  }
  async function write(operation: Operation) {
    remember(operation)
    work(true)
    setMessage('')
    try {
      const receipt = await bindOperation(operation).execute()
      forget(operation)
      work(false)
      done(receipt)
    } catch (e) {
      if (
        e instanceof Error &&
        'status' in e &&
        typeof e.status === 'number' &&
        e.status < 500 &&
        ![401, 408, 429].includes(e.status)
      ) {
        forget(operation)
        setVerified(false)
        setMessage(e.message)
      } else setPending(operation)
    } finally {
      work(false)
    }
  }
  async function editBatchRecord(id: string) {
    work(true)
    setMessage('')
    try {
      const detail = validateRecord(
        await request<unknown>(`/inspections/${encodeURIComponent(id)}/edit-options`),
        true,
      )
      if (!detail.canEdit) {
        setMessage('记录状态已变化，请重新核对。')
        return
      }
      work(false)
      onEdit(detail)
    } catch {
      setMessage('无法读取记录，请重试或到管理网页办理。')
    } finally {
      work(false)
    }
  }
  async function resubmit() {
    work(true)
    setMessage('')
    try {
      const fresh = await batch.refetch()
      const b = fresh.data
      if (fresh.isError || !b || b.status !== 'RETURNED' || !b.records.length) {
        setMessage('批次状态已变化，请重新核对。')
        return
      }
      if (
        b.rowVersion !== batch.data?.rowVersion ||
        b.records.some(
          (r) =>
            !batch.data?.records.some((old) => old.id === r.id && old.rowVersion === r.rowVersion),
        ) ||
        b.records.length !== batch.data?.records.length
      ) {
        setMessage('批次或记录已变化，请核对更新后的内容再重提。')
        return
      }

      await write(
        newOperation(
          'RESUBMIT',
          `/submissions/${b.id}/resubmit`,
          'POST',
          {
            version: b.rowVersion,
            records: b.records.map((r) => ({ id: r.id, version: r.rowVersion })),
          },
          b.id,
        ),
      )
    } catch {
      setMessage('核验失败，请重试。')
    } finally {
      work(false)
    }
  }
  if (detailId)
    return (
      <>
        <PageHeader
          title="记录详情"
          backLabel={mode === 'submit' ? '返回待提交' : '返回我的记录'}
          onBack={() => setDetailId('')}
          disabled={busy || !!pending}
        />
        {detail.isPending ? (
          <p role="status">正在加载…</p>
        ) : detail.isError ? (
          <section className="panel">
            <p role="alert">无法读取详情，请重试或联系管理员核对查看权限。</p>
            <button onClick={() => void detail.refetch()}>重试</button>
          </section>
        ) : (
          <>
            <RecordReadout type={type} item={detail.data} />
            {detail.data.canEdit && (
              <div className="save-bar">
                <button
                  className="primary"
                  {...returnFocus('edit-detail')}
                  onClick={() => onEdit(detail.data)}
                >
                  <Icon name="edit" /> 编辑记录
                </button>
              </div>
            )}
          </>
        )}
      </>
    )
  if (batchId)
    return (
      <>
        <PageHeader
          title="提交详情"
          backLabel="返回批次列表"
          onBack={() => setBatchId('')}
          disabled={busy || !!pending}
        />
        {batch.isPending ? (
          <p role="status">正在加载…</p>
        ) : batch.isError ? (
          <p role="alert">
            加载失败，请重试。 <button onClick={() => void batch.refetch()}>重试</button>
          </p>
        ) : (
          <>
            {confirming === 'resubmit' && batch.data.status === 'RETURNED' && type.canSubmit && (
              <ConfirmSheet
                title="重提原批次？"
                message={`将按原去向重提全部 ${batch.data.records.length} 条记录。`}
                action="确认重提"
                cancel={() => setConfirming(null)}
                confirm={() => {
                  setConfirming(null)
                  void resubmit()
                }}
              />
            )}
            <Overview
              type={type}
              badge={<Status value={batch.data.status} />}
              rows={[
                ['提交去向', batch.data.departmentName || '管理员通道'],
                ['学期', batch.data.semesterName],
                ['周次', batch.data.weekNo ? '第 ' + batch.data.weekNo + ' 周' : ''],
                ['提交时间', batch.data.submittedAt?.replace('T', ' ').slice(0, 16)],
              ]}
            />
            {batch.data.returnReason && (
              <section className="panel correction">
                <h2>退回原因</h2>
                <div>{batch.data.returnReason}</div>
              </section>
            )}
            <section className="panel readout">
              <h2>
                <Icon name="records" />
                本批记录（{batch.data.records.length} 条）
              </h2>
              <ol className="batch-items">
                {batch.data.records.slice(0, visibleRows).map((r, i) => (
                  <li key={r.id}>
                    <span className="row-index">{String(i + 1).padStart(2, '0')}</span>
                    <div>
                      <Summary item={r} />
                      {r.canEdit && (
                        <button
                          disabled={busy || !!pending}
                          {...returnFocus('edit-' + r.id)}
                          onClick={() => void editBatchRecord(r.id)}
                        >
                          编辑
                        </button>
                      )}
                    </div>
                  </li>
                ))}
              </ol>
              {visibleRows < batch.data.records.length && (
                <button className="more-items" onClick={() => showRows((n) => n + 10)}>
                  展开更多（剩余 {batch.data.records.length - visibleRows} 条）
                </button>
              )}
            </section>
            {!!batch.data.revisions?.length && (
              <section className="panel readout">
                <h2>
                  <Icon name="history" />
                  提交时间线
                </h2>
                <ol className="submit-history">
                  {[...batch.data.revisions]
                    .sort((a, b) => b.revisionNo - a.revisionNo)
                    .map((r) => (
                      <li key={r.revisionNo}>
                        <strong>
                          {r.revisionNo === 1 ? '首次提交' : '第 ' + r.revisionNo + ' 次提交'}
                        </strong>
                        <span>{r.records.length} 条</span>
                        <time dateTime={r.submittedAt}>
                          {r.submittedAt.replace('T', ' ').slice(0, 16)}
                        </time>
                      </li>
                    ))}
                </ol>
              </section>
            )}
            {batch.data.status === 'RETURNED' && !type.canSubmit && (
              <p>当前不可重提，请到管理网页核对或联系管理员。</p>
            )}
            {batch.data.status === 'RETURNED' && type.canSubmit && (
              <div className="save-bar">
                <button
                  className="primary task-action"
                  disabled={busy || !!pending || !batch.data.records.length}
                  onClick={() => setConfirming('resubmit')}
                >
                  核对并重提原批次
                </button>
              </div>
            )}
          </>
        )}
        {pending && <Recovery operation={pending} onDone={done} />}{' '}
        {message && <p role="status">{message}</p>}
      </>
    )
  return (
    <>
      {review ? (
        <PageHeader
          title="核对送审"
          backLabel="返回选择"
          onBack={() => setReview(false)}
          disabled={!!pending || busy}
        />
      ) : (
        <TaskHeader
          type={type}
          mode={mode}
          selected={selected.length}
          disabled={!!pending || busy}
          onBack={onBack}
          rememberEntry={rememberEntry}
        />
      )}
      {pending && <Recovery operation={pending} onDone={done} />}
      <fieldset disabled={!!pending || busy}>
        {!review &&
          !initialized &&
          (calendarError ? (
            <p role="alert">
              加载范围失败 <button onClick={() => void calendarError.refetch()}>重试</button>
            </p>
          ) : (
            <p role="status">加载中…</p>
          ))}
        {initialized && !review && (mode !== 'submissions' || type.canView) && (
          <FilterSheet
            initial={filters}
            mode={mode}
            code={type.code}
            selected={selected.length}
            apply={change}
          />
        )}
        {message && <p role="status">{message}</p>}
        {mode === 'submit' && !review && ready && (
          <div className="search candidate-search">
            <input
              aria-label="搜索学生"
              placeholder="搜索学生"
              type="search"
              enterKeyHint="search"
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                  setKeyword(search.trim())
                  setPage(1)
                }
              }}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            <button
              type="button"
              onClick={() => {
                setKeyword(search.trim())
                setPage(1)
              }}
            >
              搜索
            </button>
          </div>
        )}
        {review ? (
          <>
            {confirming === 'submit' && verified && !pending && !busy && (
              <ConfirmSheet
                title="确认提交？"
                message={`将向${departmentLabel}提交 ${selected.length} 条${type.name}记录，送审后进入审核。`}
                action="确认提交"
                cancel={() => setConfirming(null)}
                confirm={() => {
                  setConfirming(null)
                  void write(
                    newOperation('SUBMIT', '/submissions', 'POST', {
                      scope,
                      records: selected.map((r) => ({ id: r.id, version: r.rowVersion })),
                    }),
                  )
                }}
              />
            )}
            <Overview
              type={type}
              badge={<span className="state">待送审</span>}
              rows={[
                ['提交去向', departmentLabel],
                ['学期', semesterLabel?.split(' / ').at(-1)],
                ['周次', weekLabel],
              ]}
            />
            <section className="panel readout">
              <h2>
                <Icon name="records" />
                确认送审 {selected.length} 条
              </h2>
              <p>请核对所选记录、周期和去向。送审后记录将进入审核。</p>
              <ul className="types">
                {selected.map((r) => (
                  <li key={r.id}>
                    <Summary item={r} />
                  </li>
                ))}
              </ul>
            </section>
            <div className="save-bar">
              <button
                className="primary"
                disabled={!verified || busy || !!pending}
                onClick={() => setConfirming('submit')}
              >
                确认送审
              </button>
            </div>
          </>
        ) : ready ? (
          <section className={query.data?.items.length ? 'results-panel' : 'panel results-panel'}>
            {query.isPending ? (
              <p role="status">正在加载…</p>
            ) : query.isError ? (
              <ListState error>
                加载失败，请重试。 <button onClick={() => void query.refetch()}>重试</button>
              </ListState>
            ) : (
              <>
                {(query.data.total > 0 || selected.length > 0) && (
                  <div className="list-count">
                    <span>
                      {mode === 'submissions' ? '提交批次' : '检查记录'} · {query.data.total}{' '}
                      {mode === 'submissions' ? '批' : '条'}
                    </span>
                    {mode === 'submit' && <span>已选 {selected.length} / 100</span>}
                  </div>
                )}
                {query.data.items.length === 0 ? (
                  <ListState>
                    <strong>
                      {mode === 'submissions'
                        ? '暂无提交批次'
                        : mode === 'submit'
                          ? '暂无可送审记录'
                          : '暂无检查记录'}
                    </strong>
                    <div>可以更换筛选条件再查看</div>
                  </ListState>
                ) : (
                  <ul className="inspection-list">
                    {query.data.items.map((item) =>
                      mode === 'submissions' ? (
                        <li key={item.id}>
                          <button
                            className="open-row"
                            {...returnFocus(item.id)}
                            onClick={() => setBatchId(item.id)}
                          >
                            <span className="accessible-prefix">查看批次</span>
                            <span className="summary-name">
                              <strong>{(item as Batch).departmentName || '管理员通道'}</strong>
                              <Status value={item.status} />
                              <Icon name="next" />
                            </span>
                            <span className="batch-period">
                              {(item as Batch).semesterName} · 第 {(item as Batch).weekNo} 周
                            </span>
                            <span className="batch-meta">
                              <Icon name="records" />
                              {(item as Batch).recordCount} 条记录
                              {(item as Batch).submittedAt && (
                                <span>
                                  {(item as Batch).submittedAt?.replace('T', ' ').slice(0, 16)} 提交
                                </span>
                              )}
                            </span>
                          </button>
                        </li>
                      ) : (
                        <li key={item.id}>
                          {mode === 'submit' ? (
                            <>
                              <label>
                                <input
                                  type="checkbox"
                                  disabled={invalid.includes(item.id)}
                                  checked={selected.some((r) => r.id === item.id)}
                                  onChange={(e) => {
                                    const r = item as RecordItem
                                    if (e.target.checked && selected.length >= 100) {
                                      setMessage('单次最多选择 100 条，请分批提交。')
                                      return
                                    }
                                    setInvalid((ids) => ids.filter((id) => id !== r.id))
                                    setSelected(
                                      e.target.checked
                                        ? [...selected, r]
                                        : selected.filter((x) => x.id !== r.id),
                                    )
                                    setVerified(false)
                                  }}
                                />
                                {invalid.includes(item.id) ? (
                                  <strong>记录已失效或无权查看</strong>
                                ) : (
                                  <Summary item={item as RecordItem} />
                                )}
                              </label>
                              <div className="row-actions">
                                {' '}
                                {(item as RecordItem).canEdit && !invalid.includes(item.id) && (
                                  <button
                                    disabled={busy || !!pending}
                                    {...returnFocus('edit-' + item.id)}
                                    onClick={() => onEdit(item as RecordItem)}
                                  >
                                    编辑草稿
                                  </button>
                                )}
                                {type.canView && !invalid.includes(item.id) && (
                                  <button
                                    {...returnFocus(item.id)}
                                    onClick={() => setDetailId(item.id)}
                                  >
                                    查看详情
                                  </button>
                                )}
                              </div>{' '}
                            </>
                          ) : (
                            <button
                              className="open-row"
                              {...returnFocus(item.id)}
                              onClick={() => setDetailId(item.id)}
                            >
                              <span className="accessible-prefix">查看记录</span>
                              <Summary item={item as RecordItem} navigable />
                            </button>
                          )}
                        </li>
                      ),
                    )}
                  </ul>
                )}
                {query.data.total > 20 && (
                  <div className="actions pagination">
                    <button disabled={page <= 1} onClick={() => setPage(page - 1)}>
                      上一页
                    </button>
                    <span>第 {page} 页</span>
                    <button
                      disabled={page * 20 >= query.data.total}
                      onClick={() => setPage(page + 1)}
                    >
                      下一页
                    </button>
                  </div>
                )}
              </>
            )}
            {mode === 'submit' && selected.length > 0 && (
              <details
                className="selected"
                key={invalid.length ? 'invalid' : 'valid'}
                open={invalid.length > 0}
              >
                <summary>
                  已选记录（{selected.length} 条）{invalid.length > 0 && ' · 请移除失效记录'}
                </summary>
                <ul className="types">
                  {selected.map((r) => (
                    <li key={r.id}>
                      <div>
                        {invalid.includes(r.id) ? (
                          <strong>记录已失效或无权查看</strong>
                        ) : (
                          <Summary item={r} />
                        )}
                      </div>
                      <button
                        onClick={() => {
                          setSelected(selected.filter((x) => x.id !== r.id))
                          setInvalid(invalid.filter((id) => id !== r.id))
                          setVerified(false)
                        }}
                      >
                        移除
                      </button>
                    </li>
                  ))}
                </ul>
              </details>
            )}
            {mode === 'submit' && query.data && (query.data.total > 0 || selected.length > 0) && (
              <div className="save-bar">
                <button
                  className="primary"
                  disabled={!selected.length || invalid.length > 0 || busy || !!pending}
                  {...returnFocus('verify')}
                  onClick={() => void verify()}
                >
                  核对所选记录
                </button>
              </div>
            )}
          </section>
        ) : null}
      </fieldset>
    </>
  )
}
