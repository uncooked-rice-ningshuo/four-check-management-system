import { FileSyncOutlined, UserOutlined, EditOutlined, SyncOutlined } from '@ant-design/icons'
import { reportCorrectionFieldLabel } from '../model/labels'
import { ProTable, type ProFormInstance } from '@ant-design/pro-components'
import { useState, useRef, useEffect } from 'react'
import styles from './RemovalReview.module.css'
import {
  Radio,
  Tag,
  Alert,
  Button,
  Checkbox,
  Drawer,
  Image,
  Input,
  Modal,
  Popconfirm,
  Space,
  Empty,
  Skeleton,
  Typography,
} from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { removalApi, type ReviewItem, type ReviewSearch } from '../../../shared/api/removalApi'
import { createIdempotencyKey } from '../../../shared/utils/idempotencyKey'
import type { ReportState, ReportVersion } from '../../../entities/reporting/model/reporting'

type Props = {
  report: ReportState
  version: ReportVersion | Pick<ReportVersion, 'id' | 'versionNo'>
  publish: boolean
  handle: boolean
  correct: boolean
}
const labels: Record<string, string> = {
  PENDING: '待核验',
  APPROVED: '待同步',
  REJECTED: '已驳回',
  WITHDRAWN: '已撤回',
  APPLIED: '已成版',
  PUBLISHED: '已公示',
}
function Evidence({ report, id }: { report: ReportState; id: string }) {
  const [url, setUrl] = useState('')
  const q = useQuery({
    queryKey: ['reports', 'proof', report.id, id],
    queryFn: () => removalApi(report.id, report.rowVersion).proof(id),
    gcTime: 0,
    retry: false,
  })
  useEffect(() => {
    if (!q.data) return
    const src = URL.createObjectURL(q.data)
    const frame = requestAnimationFrame(() => setUrl(src))
    return () => {
      cancelAnimationFrame(frame)
      URL.revokeObjectURL(src)
    }
  }, [q.data])
  return url ? <Image src={url} width={94} alt="学生证明" /> : <span>{q.isError ? '无法读取证明' : '正在读取…'}</span>
}

export function ReportRemovals({ report, version, publish, handle, correct }: Props) {
  const client = useQueryClient()
  const api = removalApi(report.id, report.rowVersion)
  const [open, setOpen] = useState<'pool' | 'list'>()
  const [page, setPage] = useState(1)
  const [filters, setFilters] = useState<ReviewSearch>({})
  const [scope, setScope] = useState<ReviewSearch>({})
  const form = useRef<ProFormInstance<ReviewSearch> | undefined>(undefined)
  function resetSearch() {
    setPage(1)
    setScope({})
    setFilters({})
  }
  const [item, edit] = useState<ReviewItem>()
  const [reason, setReason] = useState('')
  const [rejecting, setRejecting] = useState(false)
  const [reply, setReply] = useState('')
  const [periods, setPeriods] = useState<number[]>([])
  const request = useRef({ token: '', id: '' })
  const list = useQuery({
    queryKey: ['reports', 'applications', report.id, page, filters],
    queryFn: () => api.list(page, filters),
    enabled: open === 'list' && handle,
    gcTime: 0,
    retry: false,
  })
  const classes =
    list.data?.classes ?? ('content' in version ? (version.content.indicators?.inputs?.classes ?? []) : [])
  const byGrade = classes.filter((c) => !scope.grade || c.grade === scope.grade)
  const byMajor = byGrade.filter((c) => !scope.majorName || c.majorName === scope.majorName)
  const options = (values: (string | undefined)[]) =>
    [...new Set(values.filter((v): v is string => !!v))]
      .sort((a, b) => a.localeCompare(b, 'zh-CN', { numeric: true }))
      .map((value) => ({ value, label: value }))
  const pool = useQuery({
    queryKey: ['reports', 'sync', report.id, report.rowVersion],
    queryFn: api.pool,
    enabled: open === 'pool' && correct,
    gcTime: 0,
    retry: false,
  })
  const token = pool.data?.poolToken
  const preview = useQuery({
    queryKey: ['reports', 'pool-preview', report.id, token],
    queryFn: () => api.preview(token ?? ''),
    enabled: open === 'pool' && !!pool.data?.items.length && !!token,
    gcTime: 0,
    retry: false,
  })
  const action = useMutation({
    mutationFn: (fn: () => Promise<unknown>) => fn(),
    onSuccess: async () => {
      edit(undefined)
      await client.invalidateQueries({ queryKey: ['reports'] })
    },
  })
  const error = action.error ?? (open === 'list' ? list.error : open === 'pool' ? (pool.error ?? preview.error) : null)
  const alert = error && (
    <Alert
      type="error"
      showIcon
      title={error.message || '操作失败，请刷新重试'}
      action={
        <Button
          onClick={() => {
            action.reset()
            void client.invalidateQueries({ queryKey: ['reports'] })
          }}
        >
          刷新
        </Button>
      }
    />
  )
  const busy = action.isPending
  const published = report.publishedVersionId === version.id
  return (
    <>
      <Space wrap>
        <Typography.Text type="secondary">
          {published ? '当前版本已公示' : report.publishedVersionId ? '当前版本待替换公示' : '尚未公示'}
        </Typography.Text>
        {handle && <Button onClick={() => setOpen('list')}>学生申请</Button>}
        {correct && report.publishedVersionId && <Button onClick={() => setOpen('pool')}>同步池</Button>}
        {publish && !published && (
          <Popconfirm
            title={'确认整版公示 V' + version.versionNo + '？'}
            description="学生将能查看本人记录并申请核减。"
            onConfirm={() => action.mutate(() => api.publish(version.id))}
          >
            <Button loading={busy}>公示草稿</Button>
          </Popconfirm>
        )}
      </Space>
      {!open && alert}
      <Drawer
        title={open === 'list' ? '学生申请' : '共享同步池'}
        open={!!open}
        footer={
          open === 'pool' &&
          !!pool.data?.items.length && (
            <div className={styles.poolFooter}>
              <span>{preview.isFetching ? '正在校验变更…' : '同步后生成新草稿'}</span>
              <Popconfirm
                title={'全部同步并生成 V' + (version.versionNo + 1) + '？'}
                description="生成新草稿后不会自动公示。"
                onConfirm={() => {
                  if (!token) return
                  if (request.current.token !== token) request.current = { token, id: createIdempotencyKey() }
                  action.mutate(() => api.sync(token, request.current.id))
                }}
              >
                <Button
                  type="primary"
                  icon={<SyncOutlined aria-hidden="true" />}
                  disabled={
                    !pool.data?.items.length ||
                    !preview.isSuccess ||
                    preview.isFetching ||
                    pool.isFetching ||
                    !!pool.error
                  }
                  loading={busy}
                >
                  全部同步（{pool.data?.items.length ?? 0} 项）
                </Button>
              </Popconfirm>
            </div>
          )
        }
        size={820}
        onClose={() => {
          if (!busy) {
            setOpen(undefined)
            resetSearch()
            action.reset()
          }
        }}
        destroyOnHidden
      >
        {!item && alert}
        {open === 'list' && (
          <ProTable<ReviewItem, ReviewSearch>
            cardBordered
            formRef={form}
            search={{
              labelWidth: 'auto',
              defaultCollapsed: false,
              span: { xs: 24, sm: 12, md: 12, lg: 12, xl: 12, xxl: 12 },
            }}
            form={{
              onValuesChange: (changed: ReviewSearch, values: ReviewSearch) => {
                if ('grade' in changed) {
                  form.current?.setFieldsValue({ majorName: undefined, classIds: [] })
                  setScope({ grade: values.grade })
                } else if ('majorName' in changed) {
                  form.current?.setFieldsValue({ classIds: [] })
                  setScope({ grade: values.grade, majorName: values.majorName })
                }
              },
            }}
            onSubmit={(values) => {
              setPage(1)
              setFilters({ ...values, keyword: values.keyword?.trim(), applicationId: values.applicationId?.trim() })
            }}
            onReset={resetSearch}
            options={{ reload: () => void list.refetch(), density: true, setting: true }}
            headerTitle="申请列表"
            scroll={{ x: 590 }}
            toolBarRender={() => []}
            rowKey="id"
            loading={list.isLoading}
            dataSource={list.data?.items}
            pagination={{
              current: page,
              pageSize: 20,
              total: list.data?.total,
              onChange: setPage,
              showSizeChanger: false,
            }}
            columns={[
              {
                title: '年级',
                dataIndex: 'grade',
                hideInTable: true,
                valueType: 'select',
                fieldProps: { options: options(classes.map((c) => c.grade)) },
              },
              {
                title: '专业',
                dataIndex: 'majorName',
                hideInTable: true,
                valueType: 'select',
                fieldProps: {
                  showSearch: true,
                  optionFilterProp: 'label',
                  options: options(byGrade.map((c) => c.majorName)),
                },
              },
              {
                title: '班级',
                dataIndex: 'classIds',
                hideInTable: true,
                valueType: 'select',
                fieldProps: {
                  mode: 'multiple',
                  maxTagCount: 'responsive',
                  showSearch: true,
                  optionFilterProp: 'label',
                  options: [
                    ...new Map(
                      byMajor
                        .filter((c) => c.classId)
                        .map((c) => [c.classId, { value: c.classId, label: c.className }]),
                    ).values(),
                  ].sort((a, b) => a.label.localeCompare(b.label, 'zh-CN', { numeric: true })),
                },
              },
              { title: '学生', dataIndex: 'keyword', hideInTable: true, fieldProps: { placeholder: '姓名或学号' } },
              {
                title: '检查类型',
                dataIndex: 'type',
                hideInTable: true,
                valueType: 'select',
                valueEnum: {
                  ATTENDANCE_RATE: '旷课',
                  MORNING_ATTENDANCE: '早自习',
                  EVENING_SELF_STUDY: '晚自习',
                  LATE_RETURN: '晚归',
                },
              },
              { title: '申请状态', dataIndex: 'status', hideInTable: true, valueType: 'select', valueEnum: labels },
              { title: '申请编号', dataIndex: 'applicationId', hideInTable: true },
              {
                title: '学生',
                key: 'student',
                search: false,
                render: (_, r) => (
                  <div>
                    {r.studentName}
                    <br />
                    <Typography.Text type="secondary">{r.className}</Typography.Text>
                  </div>
                ),
              },
              {
                title: '检查记录',
                key: 'record',
                search: false,
                render: (_, r) => (
                  <div>
                    {r.inspectionTypeName}
                    {r.courseName && (
                      <>
                        <br />
                        <Typography.Text type="secondary">{r.courseName}</Typography.Text>
                      </>
                    )}
                  </div>
                ),
              },
              {
                title: '日期',
                dataIndex: 'occurredAt',
                search: false,
                width: 120,
                render: (_, r) => r.occurredAt?.slice(0, 10),
              },
              {
                title: '进度',
                key: 'progress',
                search: false,
                width: 90,
                render: (_, r) => labels[r.status] ?? r.status,
              },
              {
                title: '操作',
                valueType: 'option',
                fixed: 'right',
                width: 76,
                render: (_, r) => (
                  <Button
                    type="link"
                    onClick={() => {
                      edit(r)
                      setPeriods(r.requestedPeriods ?? [])
                      setReason('')
                      setRejecting(false)
                      setReply('')
                      action.reset()
                    }}
                  >
                    {r.status === 'PENDING' ? '核验' : '查看'}
                  </Button>
                ),
              },
            ]}
          />
        )}
        {open === 'pool' && (
          <div>
            {pool.isLoading ? (
              <Skeleton active />
            ) : (
              !pool.error &&
              (pool.data?.items.length ? (
                <>
                  <header className={styles.poolHeading}>
                    <FileSyncOutlined aria-hidden="true" />
                    <div>
                      <strong>待同步变更</strong>
                      <div>
                        当前草稿 V{version.versionNo} · 同步后生成 V{version.versionNo + 1}
                      </div>
                    </div>
                  </header>
                  <ul className={styles.changes}>
                    {pool.data.items.map((r) => {
                      const manual = r.source === 'manual'
                      return (
                        <li key={r.id}>
                          <div className={styles.poolTitle}>
                            <strong>{r.name || '未关联姓名'}</strong>
                            <Tag icon={manual ? <EditOutlined /> : <UserOutlined />} color={manual ? 'purple' : 'blue'}>
                              {manual ? '手动修正' : '学生申请'}
                            </Tag>
                            {manual && token && (
                              <Popconfirm
                                title="移除此项手动修正？"
                                onConfirm={() => action.mutate(() => api.discard(token, r.id))}
                              >
                                <Button danger type="text" disabled={busy}>
                                  移除
                                </Button>
                              </Popconfirm>
                            )}
                          </div>
                          <div className={styles.changeText}>
                            {manual
                              ? r.changes.map((c) => (
                                  <div key={c.field}>
                                    {c.field === 'excludeRecord'
                                      ? '整条排除'
                                      : reportCorrectionFieldLabel(c.field) + ' → ' + String(c.afterValue)}
                                  </div>
                                ))
                              : r.periods?.length
                                ? '核减第 ' + r.periods.join('、') + ' 节'
                                : '整次核减'}
                          </div>
                          {r.reason && (manual || r.reason !== '学生申请') && (
                            <div className={styles.basis}>依据 · {r.reason}</div>
                          )}
                        </li>
                      )
                    })}
                  </ul>
                </>
              ) : (
                <Empty description="暂无待同步变更" />
              ))
            )}
          </div>
        )}
      </Drawer>
      <Modal
        open={!!item}
        title="申请详情"
        width={600}
        centered
        footer={null}
        onCancel={() => {
          if (!busy) edit(undefined)
        }}
        destroyOnHidden
      >
        {item && (
          <div className={styles.review}>
            <section className={styles.student}>
              <div className={styles.identity}>
                <strong>{item.studentName}</strong>
                <span>{item.studentNumber}</span>
                <Tag color={item.status === 'PENDING' ? 'blue' : undefined}>{labels[item.status]}</Tag>
              </div>
              <div>{item.className}</div>
              <div className={styles.context}>
                <b>{item.inspectionTypeName}</b>
                <span>{item.occurredAt}</span>
                {item.courseName && <span>{item.courseName}</span>}
                {!!item.periods?.length && <span>第{item.periods.join('、')}节</span>}
                <span>{item.classroom || item.dormitory}</span>
              </div>
            </section>
            <section>
              <h3>申请说明</h3>
              <p>{item.description}</p>
              {!!item.attachments?.length && (
                <Space wrap>
                  <Image.PreviewGroup>
                    {item.attachments.map((x) => (
                      <Evidence key={x.id} id={x.id} report={report} />
                    ))}
                  </Image.PreviewGroup>
                </Space>
              )}
              <div className={styles.request}>
                申请核减{' '}
                <b>{item.requestedPeriods?.length ? '第' + item.requestedPeriods.join('、') + '节' : '整次'}</b>
              </div>
            </section>
            {item.studentMessage && (
              <section>
                <h3>办理说明</h3>
                <p>{item.studentMessage}</p>
              </section>
            )}
            {item.status === 'PENDING' && (
              <section className={styles.decision}>
                <div className={styles.row}>
                  <b>核验结果</b>
                  <Radio.Group
                    aria-label="核验结果"
                    optionType="button"
                    buttonStyle="solid"
                    disabled={busy}
                    value={rejecting ? 'reject' : 'approve'}
                    onChange={(e) => setRejecting(e.target.value === 'reject')}
                    options={[
                      { label: '通过', value: 'approve' },
                      { label: '驳回', value: 'reject' },
                    ]}
                  />
                </div>
                {!rejecting && !!item.requestedPeriods?.length && (
                  <div className={styles.row}>
                    <b>核准节次</b>
                    <Checkbox.Group
                      disabled={busy}
                      options={item.requestedPeriods.map((p) => ({ label: '第' + p + '节', value: p }))}
                      value={periods}
                      onChange={setPeriods}
                    />
                  </div>
                )}
                <label htmlFor="review-note">
                  {rejecting ? '驳回说明' : '核验依据'}
                  <span>{rejecting ? '学生可见' : '仅内部可见'}</span>
                </label>
                <Input.TextArea
                  id="review-note"
                  disabled={busy}
                  key={rejecting ? 'public' : 'internal'}
                  aria-label={rejecting ? '驳回说明' : '内部核验依据'}
                  placeholder={rejecting ? '请说明驳回原因或需要补充的材料' : '请填写核验凭据或核实情况'}
                  value={rejecting ? reply : reason}
                  autoSize={{ minRows: 2, maxRows: 5 }}
                  onChange={(e) => (rejecting ? setReply : setReason)(e.target.value)}
                />
              </section>
            )}
            {alert}
            <footer className={styles.footer}>
              <Typography.Text type="secondary" copyable={{ text: item.id }}>
                申请编号 {item.id}
              </Typography.Text>
              {item.status === 'PENDING' &&
                (rejecting ? (
                  <Popconfirm
                    title="确认驳回并告知学生？"
                    onConfirm={() => action.mutate(() => api.decide(item, 'reject', reply, reply, []))}
                  >
                    <Button danger type="primary" loading={busy} disabled={!reply.trim()}>
                      确认驳回
                    </Button>
                  </Popconfirm>
                ) : (
                  <Button
                    type="primary"
                    loading={busy}
                    disabled={!reason.trim() || (!!item.requestedPeriods?.length && !periods.length)}
                    onClick={() => action.mutate(() => api.decide(item, 'approve', reason, '', periods))}
                  >
                    通过并加入同步池
                  </Button>
                ))}
            </footer>
          </div>
        )}
      </Modal>
    </>
  )
}
