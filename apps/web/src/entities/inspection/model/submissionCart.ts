import type { PageResponse } from '@four-check/contracts'
export type SubmissionCartRecord = {
  id: string
  semesterId: string
  weekId: string
  inspectionTypeId: string
  departmentId: string
  typeCode: string
  currentCourseName?: string
  currentClassroomName?: string
  currentDormitoryName?: string
  currentAreaName?: string
  currentReasonLabel?: string
  responsibleClasses?: { id: string; label: string }[]
  responsibleStudents?: { id: string; label: string }[]
  responsibleDormitories?: { id: string; label: string }[]
  studentNumber: string
  studentName: string
  className: string
  grade: string
  status: string
  source: string
  createdByName?: string
  importBatchId?: string
  importRowNo?: number
  rowVersion: number
  canEdit: boolean
  details: Record<string, unknown>
}

export type SubmissionCartBatch = {
  id: string
  semesterId: string
  weekId: string
  inspectionTypeId: string
  departmentId: string
  originalName: string
  createdByName?: string
  status: string
  createdAt: string
  confirmedAt: string
  importedRows: number
  selectableRecords: number
  submittedRecords: number
  unavailableRecords: number
}

export type SubmissionCartBatchRecord = { record: SubmissionCartRecord; selectable: boolean; unavailableReason?: string }
export type SubmissionCartPage<T> = PageResponse<T>
