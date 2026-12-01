import { useState } from 'react'
import dayjs from 'dayjs'
import { Alert, Button, DatePicker, Form, Radio, Space } from 'antd'
import { useMutation } from '@tanstack/react-query'
import { ExpandableDrawer } from '../../shared/components/ExpandableDrawer'
import { searchArchivedDecisions, type DisciplineArchiveFilter } from '../../shared/api/disciplineArchiveApi'
import { downloadBatchDocuments, previewBatchDocuments, type BatchDocumentRequest, type DocumentVariant } from '../../shared/api/disciplineDocumentApi'

export function BatchDocumentDrawer({filter, chosen, onClose}: {filter: DisciplineArchiveFilter; chosen: string[]; onClose: () => void}) {
  const [scope, setScope] = useState(chosen.length ? 'selected' : 'filtered')
  const [variant, setVariant] = useState<DocumentVariant>('both')
  const [issueDate, setIssueDate] = useState(dayjs())
  const [decisionDate, setDecisionDate] = useState(dayjs())
  const preview = useMutation({mutationFn: async () => {
    const ids = new Set(scope === 'selected' ? chosen : [])
    if (scope === 'filtered') {
      let page = 1
      for (;;) {
        const result = await searchArchivedDecisions({...filter, page, pageSize:100})
        result.items.forEach(item => ids.add(item.id))
        if (page * 100 >= result.total || !result.items.length) break
        page++
      }
    }
    if (!ids.size) throw new Error('所选范围没有处分记录')
    const input: BatchDocumentRequest = {caseIds:[...ids], variant, decisionDate:decisionDate.format('YYYY-MM-DD'), issueDate:issueDate.format('YYYY-MM-DD')}
    return {input, ...await previewBatchDocuments(input)}
  }})
  const download = useMutation({mutationFn:downloadBatchDocuments, onSuccess:blob => {
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = '处分文书.zip'
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 60000)
  }})
  const eligible = preview.data?.items.filter(item => !item.missing.length).map(item => item.caseId) ?? []
  const errors = preview.data?.items.filter(item => item.missing.length) ?? []
  const reset = () => { preview.reset(); download.reset() }
  return <ExpandableDrawer title="批量生成 Word" open onClose={onClose}>
    <Form layout="vertical" disabled={preview.isPending || download.isPending}>
      <Form.Item label="生成范围"><Radio.Group value={scope} onChange={e=>{reset();setScope(e.target.value)}}>
        <Radio value="selected" disabled={!chosen.length}>已勾选（{chosen.length} 条）</Radio><Radio value="filtered">当前筛选结果（全部分页）</Radio>
      </Radio.Group></Form.Item>
      <Form.Item label="文书版本"><Radio.Group value={variant} onChange={e=>{reset();setVariant(e.target.value)}}>
        <Radio value="letterhead">红头版</Radio><Radio value="plain">正文版</Radio><Radio value="both">红头版＋正文版</Radio>
      </Radio.Group></Form.Item>
      <Form.Item label="决定日期"><DatePicker aria-label="决定日期" allowClear={false} value={decisionDate} onChange={value=>{if(value){reset();setDecisionDate(value)}}} /></Form.Item>
      <Form.Item label="发文日期"><DatePicker aria-label="发文日期" allowClear={false} value={issueDate} onChange={value=>{if(value){reset();setIssueDate(value)}}} /></Form.Item>
      <Space direction="vertical">
        <Button loading={preview.isPending} onClick={()=>preview.mutate()}>检查所选事项</Button>
        {preview.data && <span>共 {preview.data.items.length} 条，可生成 {eligible.length} 条</span>}
        {errors.map(item=><div key={item.caseId}>{item.caseId} · {item.missing.join('、')}</div>)}
        {(preview.error || download.error) && <Alert type="error" title={preview.error?.message || download.error?.message} />}
        {preview.data && <Button type="primary" disabled={!eligible.length} loading={download.isPending} onClick={()=>preview.data && download.mutate({...preview.data.input, caseIds:eligible})}>{errors.length ? '仅为可用事项生成' : '生成'} {eligible.length * (variant === 'both' ? 2 : 1)} 份 Word</Button>}
      </Space>
    </Form>
  </ExpandableDrawer>
}
