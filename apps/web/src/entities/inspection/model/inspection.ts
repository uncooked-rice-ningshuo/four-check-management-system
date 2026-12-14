import type { PageResponse } from '@four-check/contracts'
export type InspectionContext = {
  semesterId: string
  weekId: string
  inspectionTypeId: string
  departmentId: string
  attributionMode?: 'DEPARTMENT' | 'COLLEGE' | 'ADMINISTRATOR'
  classId?: string
  grade?: string
}

export type AttendanceRecord = {
  semesterId?: string
  weekId?: string
  inspectionTypeId?: string
  departmentId?: string
  attributionMode?: 'DEPARTMENT' | 'COLLEGE' | 'ADMINISTRATOR'
  createdBy?: string
  createdByName?: string
  submitterName?: string
  submittedByName?: string
  submittedAt?: string
  canEdit?: boolean
  canDelete?: boolean
  importBatchId?: string
  id: string
  studentNo: string
  studentName: string
  classId: string
  className: string
  grade: string
  courseId: string
  courseName: string
  classroomCode?: string
  occurredAt: string
  absenceHours: number
  penaltyMultiplier?: 1 | 2 | null
  penaltyHours?: number | null
  period: string
  remark: string
  source: 'EXCEL' | 'MANUAL'
  status: string
  rowVersion: number
}

export type Page<T> = PageResponse<T>

export type AttendanceFilters = InspectionContext & {
  keyword?: string
	status?: 'DRAFT' | 'PENDING_REVIEW' | 'RETURNED' | 'CONFIRMED' | 'LOCKED'
	source?: 'MANUAL' | 'EXCEL' | 'REPORT_CORRECTION' | 'MIGRATION'
  sort?: 'occurredAtDesc' | 'occurredAtAsc' | 'studentNoAsc' | 'studentNoDesc'
  page: number
  pageSize: number
}

export type CurrentAcademicWeek = { id: string; semesterId: string; weekNo: number; startDate: string; endDate: string; enabled: boolean; note: string }

export type AttendanceFilterOptions = {
	inspectionType: { id: string; code: 'ATTENDANCE_RATE'; name: string }
	responsibleDepartments: { id: string; code: string; name: string; enabled: boolean }[]
	departments: { id: string; code: string; name: string; enabled: boolean }[]
	semesters: { id: string; academicYearId: string; code: string; name: string; startDate: string; endDate: string; enabled: boolean }[]
	weeks: CurrentAcademicWeek[]
	classes: { id: string; name: string; grade: string }[]
	grades: string[]
	listFilterOptions?: {
		semesters: { id: string; label: string }[]
		weeks: { id: string; label: string }[]
		departments: { id: string; label: string }[]
		grades: { id: string; label: string }[]
		classes: { id: string; label: string; grade?: string }[]
	}
}

// ManualAttendanceInput uses business names; snapshots and state are server-owned.
export type ManualAttendanceInput = InspectionContext & {
  classId: string
  grade: string
  className: string
  studentNo: string
  studentName: string
  courseId: string
  classroom: string
  date: string
  time: string
  period: string
  absenceHours: number
  remark?: string
}
