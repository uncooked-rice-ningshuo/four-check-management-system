import { BatchDocumentDrawer } from './BatchDocumentDrawer'
import { ArchiveDocumentDrawer } from './ArchiveDocumentDrawer'
import { useLocation } from 'react-router-dom'
import { ExpandableDrawer } from '../../shared/components/ExpandableDrawer'
import { useState } from 'react'
import { Alert, Button, Descriptions, Table, Typography, Tag, Space, Empty, Modal, Radio } from 'antd'
import { ProTable } from '@ant-design/pro-components'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useAttendancePermissions } from '../../features/attendance/hooks/useAttendancePermissions'
import { hasNavigableInspectionAction } from '../../features/attendance/hooks/hasNavigableInspectionAction'
import { issueDisciplineNumbers, exportArchivedDecisions, searchArchivedDecisions, type ArchivedDecision, type DisciplineArchiveFilter } from '../../shared/api/disciplineArchiveApi'

const decisionSources: Record<string, string> = {
  TEACHER: '人工确认', AUTHORIZED_USER: '人工确认', SUPER_ADMIN: '超管确认',
  TIMEOUT: '到期自动确认', RULE: '规则直接确定',
}

export function DisciplineArchivePage() {
  const { state } = useLocation()
  const linkedCase = typeof state?.caseId === 'string' ? state.caseId : undefined
  const [filter, setFilter] = useState<DisciplineArchiveFilter>({ page: 1, pageSize: 20 })
  const [selected, select] = useState<string | undefined>(linkedCase)
  const permissions = useAttendancePermissions()
  const [batchOpen,setBatchOpen] = useState(false)
  const cache = useQueryClient()
  const [chosen, setChosen] = useState<string[]>([])
  const [issueOpen, setIssueOpen] = useState(false)
  const [issueAll, setIssueAll] = useState(true)
  const canIssue = hasNavigableInspectionAction(permissions.data?.permissions, 'DISCIPLINE_NUMBER_ISSUE')
  const issue = useMutation({ mutationFn: issueDisciplineNumbers, onSuccess: async () => {
    setIssueOpen(false)
    setChosen([])
    await cache.invalidateQueries({queryKey: ['discipline-archive']})
    await cache.invalidateQueries({queryKey: ['discipline-archive-detail']})
  } })
  const canGenerate=hasNavigableInspectionAction(permissions.data?.permissions,'DISCIPLINE_DOCUMENT_EXPORT')
  const [documentId,setDocumentId]=useState<string>()
  const canExport = hasNavigableInspectionAction(permissions.data?.permissions, 'DISCIPLINE_ARCHIVE_EXPORT')
  const download = useMutation({mutationFn: () => exportArchivedDecisions(filter), onSuccess: blob => {
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = '处分归档.xlsx'
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(url),60000)
  }})
  const detail = useQuery({queryKey:['discipline-archive-detail',selected], enabled:!!selected,
    queryFn:() => searchArchivedDecisions({caseId:selected,page:1,pageSize:1})})
  const item = detail.data?.items[0]
  const query = useQuery({
    queryKey: ['discipline-archive', filter],
    queryFn: () => searchArchivedDecisions(filter),
  })
  return <section className="attendance-page" aria-labelledby="discipline-archive-title">
    <div className="attendance-page-heading"><Typography.Title id="discipline-archive-title" level={2}>处分归档</Typography.Title></div>
    {batchOpen && <BatchDocumentDrawer filter={filter} chosen={chosen} onClose={()=>setBatchOpen(false)} />}
    {documentId && <ArchiveDocumentDrawer key={documentId} id={documentId} onClose={()=>setDocumentId(undefined)}/>}
    <Modal title="生成发文字号" open={issueOpen} onCancel={() => setIssueOpen(false)}
      okText="生成字号" okButtonProps={{ disabled: !issueAll && !chosen.length }} confirmLoading={issue.isPending}
      onOk={() => issue.mutate(issueAll ? {all:true} : {caseIds:chosen})}>
      <Radio.Group value={issueAll} onChange={event => setIssueAll(event.target.value)}>
        <Radio value={true}>全部待编号</Radio><Radio value={false}>已勾选（{chosen.length} 条）</Radio>
      </Radio.Group>
    </Modal>
    {issue.isError && <Alert type="error" title="发号失败，请核对确认学期和所选记录后重试" />}
    {issue.isSuccess && <Alert type="success" title={`已生成 ${issue.data.issued} 个字号`} />}
    {download.isError && <Alert type="error" title="导出失败，请重试" />}
    {query.isError
      ? <Alert type="error" title="处分归档读取失败" action={<Button onClick={() => void query.refetch()}>重试</Button>} />
      : <ProTable<ArchivedDecision, DisciplineArchiveFilter>
          className="attendance-records-table" cardBordered scroll={{ x: 'max-content' }}
          headerTitle={<Space size={10}>归档记录{query.data && <Tag color="blue">共 {query.data.total} 条</Tag>}</Space>}
          locale={{emptyText:<Empty description="当前范围暂无处分归档记录" />}}
          rowSelection={canIssue || canGenerate ? { preserveSelectedRowKeys:true, selectedRowKeys:chosen, onChange:keys=>setChosen(keys.map(String)),
            getCheckboxProps:row=>({ disabled:row.status !== 'APPROVED' || (!canGenerate && !!row.issueNumber) }) } : undefined}
          rowKey="id"  dataSource={query.data?.items} loading={query.isFetching}
          search={{ labelWidth: 'auto', defaultCollapsed: false }} options={false}
          onSubmit={values => setFilter({ ...values, page: 1, pageSize: filter.pageSize })}
          onReset={() => setFilter({ page: 1, pageSize: filter.pageSize })}
          pagination={{ current: filter.page, pageSize: filter.pageSize, total: query.data?.total,
            onChange: (page, pageSize) => setFilter({ ...filter, page: pageSize === filter.pageSize ? page : 1, pageSize }) }}
          toolBarRender={() => [canIssue && <Button key="issue" onClick={()=>{setIssueAll(true);setIssueOpen(true)}}>批量生成发文字号</Button>, canGenerate && <Button key="batch" onClick={()=>setBatchOpen(true)}>批量生成 Word</Button>, canExport && <Button key="export" loading={download.isPending} onClick={() => download.mutate()}>导出归档清单</Button>]}
          columns={[
            { title: '姓名或学号', dataIndex: 'student', hideInTable: true },
            { title: '姓名', dataIndex: 'studentName', search: false, render: (_, row) => row.studentName || '—' },
            { title: '学号', dataIndex: 'studentNumber', search: false },
            { title: '学期', dataIndex: 'semester', search: false },
            { title: '累计项', search:false, render: (_,row) => row.groupName ?? row.group },
            { title: '发文字号', search: false, render: (_,row) => row.issueNumber || (row.status === 'APPROVED' ? '待编号' : '—') },
            { title: '处分档位', dataIndex: 'tier', search: false },
            { title: '累计值', dataIndex: 'amount', search: false, render: (_, row) => row.actualAmount != null && row.actualAmount !== row.amount
              ? <Typography.Text title={`本档位最多累计 ${row.amount}，学期实际累计 ${row.actualAmount}`}>{row.amount}</Typography.Text>
              : row.amount },
            { title: '状态', dataIndex: 'status', valueType: 'select', valueEnum: { APPROVED: '已确定', VOID: '已作废' } },
            { title: '确定方式', search: false, render: (_, row) => decisionSources[row.decisionSource ?? ''] ?? '—' },
            { title: '确定时间', search: false, render: (_, row) => row.decidedAt
              ? new Date(row.decidedAt).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai' }) : '—' },
            { title:'操作',valueType:'option',render:(_,row) => <Space><Button type="link" onClick={() => select(row.id)}>详情</Button>{canIssue && !row.issueNumber && row.status === "APPROVED" && <Button type="link" loading={issue.isPending} onClick={()=>issue.mutate({caseIds:[row.id]})}>生成发文字号</Button>}{canGenerate && row.status==="APPROVED" && <Button type="link" onClick={()=>setDocumentId(row.id)}>生成文书</Button>}</Space> },
          ]}
        />}
    <ExpandableDrawer open={!!selected} title="处分归档详情" onClose={() => select(undefined)} loading={detail.isLoading}>
      {detail.isError ? <Alert type="error" title="读取详情失败" action={<Button onClick={() => void detail.refetch()}>重试</Button>} />
        : item ? <><Descriptions column={1} items={[
          {key:'studentName',label:'姓名',children:item.studentName || '—'},
          {key:'student',label:'学号',children:item.studentNumber},{key:'tier',label:'处分档位',children:item.tier},
          {key:'amount',label:'累计值',children:item.actualAmount != null && item.actualAmount !== item.amount
            ? `${item.amount}（按本档位上限显示，学期实际累计 ${item.actualAmount}）` : item.amount},
          ...(item.status === 'VOID' ? [{ key: 'voidReason', label: '作废原因', children: item.voidReason || '未记录' },
            { key: 'voidedAt', label: '作废时间', children: item.voidedAt ? new Date(item.voidedAt).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai' }) : '未记录' }] : []),
          {key:'basis',label:'依据条款',children:item.clauseReference || '无'},{key:'authorityNumber',label:'文书依据',children:item.authorityNumber || '无'},{key:'reason',label:'延迟原因',children:item.reason || '无'},
        ]} /><Table rowKey="record" size="small" dataSource={item.sources} pagination={{pageSize:8}} columns={[
          {title:'来源周次',dataIndex:'week'},{title:'定稿版本',dataIndex:'version'},{title:'累计贡献',dataIndex:'amount'},
        ]} /></> : null}
    </ExpandableDrawer>
  </section>
}
