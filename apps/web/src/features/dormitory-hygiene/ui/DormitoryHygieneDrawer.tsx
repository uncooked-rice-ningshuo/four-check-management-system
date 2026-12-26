import { ProFormDatePicker } from '@ant-design/pro-components'
import { Alert, Button, Col, Divider, Drawer, Form, Input, Row, Select, Space } from 'antd'
import { useRef, useState } from 'react'
import type { DormitoryHygieneRecord, HygieneResult, InspectionOption } from '../../../entities/inspection/model/dormitoryHygieneRecord'
import { COLLEGE_DEPARTMENT_OPTION_ID, departmentOptionId } from '../../../entities/inspection/model/inspectionScope'
import { InspectionAttributionNote } from '../../../shared/components/InspectionAttributionNote'
import { HygieneSituationSnippets } from '../../../shared/components/HygieneSituationSnippets'
import { ApiError, withDiagnostic } from '../../../shared/api/httpClient'
import { appendHygieneSituationSnippet } from '../../../shared/utils/hygieneSituation'
import { useDormitoryHygieneMutation, useInspectionContext, useInspectionEntryOptions, useResponsibleStudentOptions } from '../model/queries'

type Values = {
  semesterId: string
  weekId: string
  departmentId: string
  dormitoryId: string
  dormitoryAreaId?: string
  dormitoryBuildingId?: string
  date: string
  result: HygieneResult
  responsibleClassIds: string[]
  responsibleStudentIds: string[]
  description?: string
  remark?: string
  reason?: string
}
type Props = { editing?: DormitoryHygieneRecord; inspectionTypeId: string; initialSemesterId?: string; initialWeekId?: string; memberDepartmentId?: string; isSuperAdmin?: boolean; onClose: () => void }
const required = [{ required: true, message: '请填写或选择此项' }]
const choices = (items?: InspectionOption[], fallback: InspectionOption[] = []) =>
  [...fallback.filter(item => !(items ?? []).some(candidate => candidate.id === item.id)), ...(items ?? [])].map(item => ({ value: item.id, label: item.label }))

export function DormitoryHygieneDrawer({ editing: initialEditing, inspectionTypeId, initialSemesterId, initialWeekId, memberDepartmentId, isSuperAdmin = false, onClose }: Props) {
  const [editing] = useState(initialEditing)
  const memberEntry = memberDepartmentId !== undefined
  const [form] = Form.useForm<Values>()
  const semesterId = Form.useWatch('semesterId', form)
  const weekId = Form.useWatch('weekId', form)
  const departmentId = Form.useWatch('departmentId', form)
  const dormitoryId = Form.useWatch('dormitoryId', form)
  const dormitoryAreaId = Form.useWatch('dormitoryAreaId', form)
  const dormitoryBuildingId = Form.useWatch('dormitoryBuildingId', form)
  const result = Form.useWatch('result', form) ?? editing?.details.result ?? 'QUALIFIED'
  const mutation = useDormitoryHygieneMutation(), submitting = useRef(false)
  const [error, setError] = useState('')
  // The responsibility class is never typed: it follows the selected student.
  const [classChoice, setClassChoice] = useState<InspectionOption | undefined>(initialEditing?.responsibleClasses?.[0])
  const recordId = editing?.id
  const semesters = useInspectionContext({ purpose: 'entry', recordId, kind: 'semesters' })
  const weeks = useInspectionContext({ purpose: 'entry', recordId, kind: 'weeks', semesterId }, !!semesterId)
  const departments = useInspectionContext({ purpose: 'entry', recordId, kind: 'departments', semesterId, weekId }, !!semesterId && !!weekId)
  const scope = { semesterId, weekId, departmentId, inspectionTypeId, recordId }
  const ready = !!semesterId && !!weekId && (isSuperAdmin || !!departmentId)
  const students = useResponsibleStudentOptions({ ...scope, dormitoryId }, ready && !!dormitoryId)
  // Housing is chosen as area → building → room before the responsible student.
  const areas = useInspectionEntryOptions({ ...scope, kind: 'dormitory-areas' }, ready)
  const buildings = useInspectionEntryOptions({ ...scope, kind: 'dormitory-buildings', dormitoryAreaId }, ready && !!dormitoryAreaId)
  const dormitories = useInspectionEntryOptions({ ...scope, kind: 'dormitory-objects', dormitoryAreaId, dormitoryBuildingId }, ready && !!dormitoryBuildingId)
  const snippets = useInspectionEntryOptions({ ...scope, kind: 'situation-snippets' }, ready)
  const coreQueries = [semesters, weeks, departments, areas, buildings, students, dormitories]
  const failed = coreQueries.some(query => query.isError)
  const clear = (names: (keyof Values)[]) => form.setFields(names.map(name => ({ name, value: undefined, errors: [] })))
  const chooseStudent = (studentIds: string[]) => {
    const student = students.data?.find(item => item.id === studentIds[0])
    form.setFieldValue('responsibleClassIds', student?.classId ? [student.classId] : [])
    setClassChoice(student?.classId ? { id: student.classId, label: student.className ?? '' } : undefined)
  }
  const insertSnippet = (text: string) => {
    form.setFieldValue('description', appendHygieneSituationSnippet(form.getFieldValue('description'), text))
  }
  const submit = async (values: Values) => {
    if (submitting.current || failed) return
    submitting.current = true; setError('')
    const details = {
      dormitoryId: values.dormitoryId, date: values.date, result: values.result,
      responsibleClassIds: values.responsibleClassIds.slice(0, 1), responsibleStudentIds: values.responsibleStudentIds.slice(0, 1),
      description: values.description ?? '', remark: values.remark ?? '',
    }
    try {
      await mutation.mutateAsync({ id: editing?.id, version: editing?.rowVersion, reason: values.reason,
        record: { semesterId: values.semesterId, weekId: values.weekId, departmentId: isSuperAdmin && editing?.attributionMode === 'ADMINISTRATOR' ? '' : values.departmentId, inspectionTypeId, ...(!editing && isSuperAdmin ? { attributionMode: 'ADMINISTRATOR' as const } : {}), details } })
      onClose()
    } catch (failure) {
      setError(failure instanceof ApiError && failure.status < 500
        ? failure.code === 'VERSION_CONFLICT' ? '记录已变化，请关闭并重新打开后核对。' : failure.message
        : withDiagnostic(failure, '保存失败，请稍后重试。'))
    } finally { submitting.current = false }
  }
  const initialDepartmentId = editing ? departmentOptionId(editing.departmentId) : (isSuperAdmin ? '' : memberDepartmentId ?? COLLEGE_DEPARTMENT_OPTION_ID)
  return <Drawer open title={editing ? '编辑宿舍卫生记录' : '新增宿舍卫生记录'} size={760} className="inspection-entry-drawer"
    onClose={() => { if (!submitting.current) onClose() }} closable={!mutation.isPending} maskClosable={!mutation.isPending}
    footer={<Space><Button onClick={onClose} disabled={mutation.isPending}>取消</Button><Button type="primary" loading={mutation.isPending} disabled={failed} onClick={() => form.submit()}>{editing ? '保存修改' : '保存草稿'}</Button></Space>}>
    {error && <Alert type="error" showIcon title={error} />}
    {failed && <Alert type="error" showIcon title="录入选项加载失败，请重试。" action={<Button onClick={() => coreQueries.forEach(query => { if (query.isError) void query.refetch() })}>重试</Button>} />}
    <Form form={form} name="dormitory-hygiene-record" layout="vertical" onFinish={submit} disabled={mutation.isPending}
      initialValues={editing ? {
        semesterId: editing.semesterId, weekId: editing.weekId, departmentId: initialDepartmentId,
        dormitoryId: editing.details.dormitoryId, dormitoryAreaId: editing.currentDormitoryAreaId, dormitoryBuildingId: editing.currentDormitoryBuildingId,
        date: editing.details.date, result: editing.details.result,
        responsibleClassIds: editing.details.responsibleClassIds.slice(0, 1), responsibleStudentIds: editing.details.responsibleStudentIds?.slice(0, 1) ?? [],
        description: editing.details.description ?? '', remark: editing.details.remark ?? '',
      } : { semesterId: initialSemesterId, weekId: initialWeekId, departmentId: initialDepartmentId, result: 'QUALIFIED', responsibleClassIds: [], responsibleStudentIds: [] }}>
      <Divider titlePlacement="start" plain>录入范围</Divider>
      <Row gutter={16}>
        <Col xs={24} sm={12}><Form.Item name="semesterId" label="录入学期" rules={required}><Select loading={semesters.isFetching} options={choices(semesters.data?.items)} onChange={() => { clear(['weekId', 'dormitoryAreaId', 'dormitoryBuildingId', 'dormitoryId', 'responsibleStudentIds', 'responsibleClassIds']); setClassChoice(undefined) }} /></Form.Item></Col>
        <Col xs={24} sm={12}><Form.Item name="weekId" label="录入周次" rules={required}><Select disabled={!semesterId} loading={weeks.isFetching} options={choices(weeks.data?.items)} onChange={() => { clear(['dormitoryAreaId', 'dormitoryBuildingId', 'dormitoryId', 'responsibleStudentIds', 'responsibleClassIds']); setClassChoice(undefined) }} /></Form.Item></Col>
        {isSuperAdmin ? <Col span={24}><Form.Item name="departmentId" hidden><Input /></Form.Item><InspectionAttributionNote editing={!!editing} administratorOwned={editing?.attributionMode === 'ADMINISTRATOR'} /></Col> : <Col xs={24} sm={12}><Form.Item name="departmentId" label={memberEntry ? '录入归属部门' : '业务归属部门'} rules={required}><Select disabled={!weekId || memberEntry} loading={departments.isFetching} options={choices(departments.data?.items)} onChange={() => { clear(['dormitoryAreaId', 'dormitoryBuildingId', 'dormitoryId', 'responsibleStudentIds', 'responsibleClassIds']); setClassChoice(undefined) }} /></Form.Item></Col>}
      </Row>
      <Divider titlePlacement="start" plain>卫生检查</Divider>
      <Row gutter={16}>
        <Col xs={24} sm={12}><Form.Item name="dormitoryAreaId" label="宿舍区"><Select disabled={!ready} showSearch optionFilterProp="label" loading={areas.isFetching} options={choices(areas.data)} onChange={() => { clear(['dormitoryBuildingId', 'dormitoryId', 'responsibleStudentIds', 'responsibleClassIds']); setClassChoice(undefined) }} /></Form.Item></Col>
        <Col xs={24} sm={12}><Form.Item name="dormitoryBuildingId" label="宿舍栋"><Select disabled={!dormitoryAreaId} showSearch optionFilterProp="label" loading={buildings.isFetching} options={choices(buildings.data)} onChange={() => { clear(['dormitoryId', 'responsibleStudentIds', 'responsibleClassIds']); setClassChoice(undefined) }} /></Form.Item></Col>
        <Col xs={24} sm={12}><Form.Item name="dormitoryId" label="房间号" rules={required}><Select disabled={!dormitoryBuildingId} showSearch optionFilterProp="label" loading={dormitories.isFetching} options={choices(dormitories.data, editing ? [{ id: editing.details.dormitoryId, label: editing.currentDormitoryName }] : [])} onChange={() => { clear(['responsibleStudentIds', 'responsibleClassIds']); setClassChoice(undefined) }} /></Form.Item></Col>
        <Col xs={24} sm={12}><Form.Item name="responsibleStudentIds" label="责任学生" rules={required}><Select mode="multiple" maxCount={1} disabled={!dormitoryId} showSearch optionFilterProp="label" loading={students.isFetching} options={choices(students.data, editing && editing.details.dormitoryId === dormitoryId ? editing.responsibleStudents : [])} onChange={chooseStudent} /></Form.Item></Col>
        <Col xs={24} sm={12}><Form.Item name="responsibleClassIds" label="责任学生班级" rules={required} extra="按所选学生自动带出"><Select mode="multiple" maxCount={1} disabled options={classChoice ? [{ value: classChoice.id, label: classChoice.label }] : []} /></Form.Item></Col>
        <Col xs={24} sm={12}><ProFormDatePicker name="date" label="检查日期" rules={required} getValueFromEvent={(_date: unknown, dateString: string) => dateString || undefined} fieldProps={{ format: 'YYYY-MM-DD', style: { width: '100%' } }} /></Col>
        <Col xs={24} sm={12}><Form.Item name="result" label="检查结果" rules={required}><Select options={[{ value: 'EXCELLENT', label: '优秀' }, { value: 'QUALIFIED', label: '合格' }, { value: 'UNQUALIFIED', label: '不合格' }]} /></Form.Item></Col>
      </Row>
      <Divider titlePlacement="start" plain>现场说明</Divider>
      <Form.Item name="description" label="情况说明" rules={result === 'UNQUALIFIED' ? [{ required: true, whitespace: true, message: '不合格时请填写情况说明' }] : undefined}><Input.TextArea maxLength={1000} rows={3} /></Form.Item>
      <HygieneSituationSnippets items={snippets.data} loading={snippets.isFetching} failed={snippets.isError} onChoose={insertSnippet} />
      {editing && <Form.Item name="reason" label="修改原因" rules={[...required, { whitespace: true, message: '请填写修改原因' }]}><Input.TextArea maxLength={255} /></Form.Item>}
      <Form.Item name="remark" label="备注"><Input.TextArea maxLength={500} rows={2} /></Form.Item>
    </Form>
  </Drawer>
}
