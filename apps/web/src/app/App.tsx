import { recordRoute } from '@four-check/http-client'
import { useEffect } from 'react'
import { useLocation } from 'react-router-dom'
import { RemovalWorkbench } from '../pages/report/RemovalWorkbench'
import { DisciplineDocumentPage } from '../pages/discipline/DisciplineDocumentPage'
import { DisciplineArchivePage } from '../pages/discipline/DisciplineArchivePage'
import { InboxPage } from '../pages/notifications/InboxPage'
import type { ReactNode } from 'react'
import { Link, Navigate, Outlet, Route, Routes, useSearchParams } from 'react-router-dom'
import { AcademicCalendarPage } from '../pages/admin/AcademicCalendarPage'
import { AccountProfilePage } from '../pages/admin/AccountProfilePage'
import { AccountSecurityPage } from '../pages/admin/AccountSecurityPage'
import { DisciplineReviewPage } from "../pages/discipline/DisciplineReviewPage"
import { SemesterLedgerPage } from '../pages/discipline/SemesterLedgerPage'
import { DisciplineConfigPage } from '../pages/admin/DisciplineConfigPage'
import { OrganizationConfigPage } from '../pages/admin/OrganizationConfigPage'
import { RegistrationReviewPage } from '../pages/admin/RegistrationReviewPage'
import { StudentAccountsPage } from '../pages/admin/StudentAccountsPage'
import { UserManagementPage } from '../pages/admin/UserManagementPage'
import { MasterDataPage } from '../pages/admin/MasterDataPage'
import { DictionaryPage } from '../pages/admin/DictionaryPage'
import { ChangePasswordPage } from '../pages/auth/ChangePasswordPage'
import { LoginPage } from '../pages/auth/LoginPage'
import { RegisterPage } from '../pages/auth/RegisterPage'
import { RegisterResultPage } from '../pages/auth/RegisterResultPage'
import { HomePage } from '../pages/home/HomePage'
import { LateReturnPage } from '../pages/inspection/LateReturnPage'
import { EveningSelfStudyPage } from '../pages/inspection/EveningSelfStudyPage'
import { MorningAttendancePage } from '../pages/inspection/MorningAttendancePage'
import { ClassroomHygienePage } from '../pages/inspection/ClassroomHygienePage'
import { PublicDormitoryHygienePage } from '../pages/inspection/PublicDormitoryHygienePage'
import { DormitoryHygienePage } from '../pages/inspection/DormitoryHygienePage'
import { UnattendedClassroomPage } from '../pages/inspection/UnattendedClassroomPage'
import { InspectionTypeRoute } from './router/InspectionTypeRoute'
import { AttendancePage } from '../pages/inspection/AttendancePage'
import { WeeklyReportSummaryPage } from '../pages/report/WeeklyReportSummaryPage'
import { WeeklyReportArchiveDetailPage, WeeklyReportArchivePage } from '../pages/report/WeeklyReportArchivePage'
import { ReportOutputSettingsPage } from '../pages/report/ReportOutputSettingsPage'
import { AppLayout } from './layouts/AppLayout'
import { ProtectedRoute } from './router/ProtectedRoute'
import { SuperAdminOnly, SuperAdminRoute } from './router/SuperAdminRoute'
import { EffectivePermissionRoute } from './router/EffectivePermissionRoute'

import { useAuth } from './providers/authContext'
import { useAttendancePermissions } from '../features/attendance/hooks/useAttendancePermissions'
import { hasNavigableInspectionAction } from '../features/attendance/hooks/hasNavigableInspectionAction'

function WeeklyWorkspace() {
  const { user } = useAuth()
  const effective = useAttendancePermissions()
  const [params] = useSearchParams()
  const can = (action: string) => hasNavigableInspectionAction(effective.data?.permissions, action)
  if (user?.isSuperAdmin) return <WeeklyReportSummaryPage />
  const publish = can('REPORT_PUBLICATION')
  const handle = can('REPORT_REMOVAL_HANDLE')
  const compact = <RemovalWorkbench publish={publish} handle={handle} />
  if (!can('REPORT_VIEW')) return compact
  if (!publish && !handle) return <WeeklyReportSummaryPage />
  const reviewing = params.get('view') === 'removals'
  return <>
    <Link to={reviewing ? '/reports/workbench' : '?view=removals'}>
      {reviewing ? '返回周通报' : '公示与销记录办理'}
    </Link>
    {reviewing ? compact : <WeeklyReportSummaryPage />}
  </>
}

function AccountInbox() {
  const { user } = useAuth()
  return <InboxPage recipientName={user?.name} />
}

function RuleConfig({mode}: {mode:'view'|'edit'}) {
  const {user} = useAuth()
  const grants = useAttendancePermissions()
  const allowed = (action: string) => Boolean(user?.isSuperAdmin || hasNavigableInspectionAction(grants.data?.permissions, action))
  return <DisciplineConfigPage mode={mode} canEdit={allowed('DISCIPLINE_RULE_EDIT')} canPublish={allowed('DISCIPLINE_RULE_PUBLISH')} />
}

const protectedPage = (page: ReactNode) => <ProtectedRoute>{page}</ProtectedRoute>
const superAdminOnly = (page: ReactNode) => <SuperAdminOnly>{page}</SuperAdminOnly>
const adminOrSystemAdmin = (page: ReactNode) => <SuperAdminRoute>{page}</SuperAdminRoute>

export default function App() {
  const location = useLocation()
  useEffect(() => { recordRoute(location.pathname) }, [location.pathname])
  return <Routes>
    <Route path="/login" element={<LoginPage />} />
    <Route path="/register" element={<RegisterPage />} />
		<Route path="/register/result" element={<RegisterResultPage />} />
		<Route path="/change-password" element={protectedPage(<ChangePasswordPage />)} />
		<Route element={protectedPage(<AppLayout />)}>
			<Route index element={<HomePage />} />
			<Route path="discipline/config" element={<EffectivePermissionRoute action={['DISCIPLINE_RULE_VIEW','DISCIPLINE_RULE_EDIT','DISCIPLINE_RULE_PUBLISH']}><RuleConfig mode="view" /></EffectivePermissionRoute>} />
      <Route path="discipline/config/edit" element={<EffectivePermissionRoute action="DISCIPLINE_RULE_EDIT"><RuleConfig mode="edit" /></EffectivePermissionRoute>} />
      <Route path="notifications" element={<AccountInbox />} />
      <Route path="discipline/documents" element={<EffectivePermissionRoute action="DISCIPLINE_DOCUMENT_TEMPLATE_EDIT"><DisciplineDocumentPage /></EffectivePermissionRoute>} />
      <Route path="discipline/archive" element={<EffectivePermissionRoute action="DISCIPLINE_ARCHIVE_VIEW"><DisciplineArchivePage /></EffectivePermissionRoute>} />
      <Route path="discipline/ledger" element={<EffectivePermissionRoute action="DISCIPLINE_LEDGER_VIEW"><SemesterLedgerPage /></EffectivePermissionRoute>} />
      <Route path="discipline/review" element={<EffectivePermissionRoute action={['DISCIPLINE_CASE_CONFIRM', 'DISCIPLINE_CASE_VIEW']}><DisciplineReviewPage /></EffectivePermissionRoute>} />
			<Route path="admin" element={<Outlet />}>
				<Route index element={adminOrSystemAdmin(<Navigate to="/" replace />)} />
				<Route path="registrations" element={superAdminOnly(<RegistrationReviewPage />)} />
				<Route path="users" element={superAdminOnly(<UserManagementPage />)} />
        <Route path="student-accounts" element={<EffectivePermissionRoute action="STUDENT_ACCOUNT_VIEW"><StudentAccountsPage /></EffectivePermissionRoute>} />
				<Route path="organization" element={superAdminOnly(<OrganizationConfigPage />)} />
				<Route path="academic" element={<EffectivePermissionRoute action="MORNING_SCHEDULE_MANAGE"><AcademicCalendarPage /></EffectivePermissionRoute>} />
				<Route path="master-data" element={adminOrSystemAdmin(<MasterDataPage />)} />
					<Route path="discipline" element={<Navigate replace to="/discipline/config" />} />
					<Route path="discipline/edit" element={<Navigate replace to="/discipline/config/edit" />} />
				<Route path="dictionaries" element={adminOrSystemAdmin(<DictionaryPage />)} />
				<Route path="profile" element={adminOrSystemAdmin(<AccountProfilePage />)} />
				<Route path="security" element={adminOrSystemAdmin(<AccountSecurityPage />)} />
			</Route>
			<Route path="inspections/attendance" element={<InspectionTypeRoute typeCode="ATTENDANCE_RATE"><AttendancePage /></InspectionTypeRoute>} />
			<Route path="reports/workbench" element={<EffectivePermissionRoute action={['REPORT_VIEW','REPORT_REMOVAL_HANDLE','REPORT_PUBLICATION']}><WeeklyWorkspace /></EffectivePermissionRoute>} />
			<Route path="reports/weekly-summary" element={<Navigate to="/reports/workbench" replace />} />
			<Route path="reports/weekly-draft" element={<Navigate to="/reports/workbench" replace />} />
			<Route path="reports/archive" element={<EffectivePermissionRoute action="ARCHIVE_VIEW"><WeeklyReportArchivePage /></EffectivePermissionRoute>} />
			<Route path="reports/archive/:semesterId/:weekId" element={<EffectivePermissionRoute action="ARCHIVE_VIEW"><WeeklyReportArchiveDetailPage /></EffectivePermissionRoute>} />
					<Route path="reports/output-settings" element={<EffectivePermissionRoute action="REPORT_OUTPUT_SETTINGS_MANAGE"><ReportOutputSettingsPage /></EffectivePermissionRoute>} />
			<Route path="inspections/late-return" element={<InspectionTypeRoute typeCode="LATE_RETURN"><LateReturnPage /></InspectionTypeRoute>} />
			<Route path="inspections/evening-self-study" element={<InspectionTypeRoute typeCode="EVENING_SELF_STUDY"><EveningSelfStudyPage /></InspectionTypeRoute>} />
			<Route path="inspections/morning-attendance" element={<InspectionTypeRoute typeCode="MORNING_ATTENDANCE"><MorningAttendancePage /></InspectionTypeRoute>} />
			<Route path="inspections/public-dormitory-hygiene" element={<InspectionTypeRoute typeCode="PUBLIC_DORMITORY_HYGIENE"><PublicDormitoryHygienePage /></InspectionTypeRoute>} />
			<Route path="inspections/classroom-hygiene" element={<InspectionTypeRoute typeCode="CLASSROOM_HYGIENE"><ClassroomHygienePage /></InspectionTypeRoute>} />
			<Route path="inspections/dormitory-hygiene" element={<InspectionTypeRoute typeCode="DORMITORY_HYGIENE"><DormitoryHygienePage /></InspectionTypeRoute>} />
			<Route path="inspections/unattended-classroom" element={<InspectionTypeRoute typeCode="UNATTENDED_CLASSROOM"><UnattendedClassroomPage /></InspectionTypeRoute>} />
		</Route>
    <Route path="*" element={<Navigate to="/" replace />} />
  </Routes>
}
