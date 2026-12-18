package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/reporting"
	"four-check-management-system/server/internal/studentremoval"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestReportSyncPoolPostgres(t *testing.T) {
	databaseURL := os.Getenv("REPORT_SYNC_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("requires an empty disposable REPORT_SYNC_TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	var existing bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.accounts') IS NOT NULL").Scan(&existing); err != nil || existing {
		t.Fatal("requires an empty disposable database", err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	load := func(path string) {
		t.Helper()
		sql, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("load %s: %v", path, err)
		}
	}
	migrations, err := filepath.Glob("../../migrations/*.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("find migrations: %v", err)
	}
	for _, migration := range migrations {
		load(migration)
	}
	load("testdata/phase_two_extension_seed.sql")

	const (
		actorID    = "a0000000-0000-0000-0000-000000000001"
		editorID   = "a0000000-0000-0000-0000-000000000029"
		semesterID = "a0000000-0000-0000-0000-000000000003"
		weekID     = "a0000000-0000-0000-0000-000000000004"
		classID    = "a0000000-0000-0000-0000-000000000006"
		studentID  = "a0000000-0000-0000-0000-000000000007"
		recordID   = "a0000000-0000-0000-0000-000000000014"
	)
	submissionID, secondRecord := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO inspection_records(id,inspection_type_id,semester_id,week_id,department_id,occurred_at,source,dedup_key,created_by,remark)
SELECT $1,inspection_type_id,semester_id,week_id,department_id,occurred_at+interval '1 day',source,repeat('d',64),created_by,'second attendance fixture'
FROM inspection_records WHERE id=$2`, secondRecord, recordID)
	exec(`INSERT INTO attendance_details(record_id,course_id,absence_hours,period_text,classroom_id)
SELECT $1,course_id,absence_hours,period_text,classroom_id FROM attendance_details WHERE record_id=$2`, secondRecord, recordID)
	exec(`INSERT INTO department_submissions(
 id,semester_id,week_id,department_id,inspection_type_id,status,revision_no,row_version,created_by,submitted_by,reviewed_by,request_fingerprint,submitted_at,reviewed_at)
SELECT $1,semester_id,week_id,department_id,inspection_type_id,'CONFIRMED',1,2,created_by,created_by,created_by,repeat('f',64),now(),now()
FROM inspection_records WHERE id=$2`, submissionID, recordID)
	exec(`UPDATE inspection_records SET status='CONFIRMED',submission_id=$1,student_id=$2,class_id=$3,
 student_no_snapshot='S-FIXTURE',student_name_snapshot='Synthetic student',class_name_snapshot='Fixture class',grade_snapshot='2026',row_version=2 WHERE id IN ($4,$5)`,
		submissionID, studentID, classID, recordID, secondRecord)
	exec(`INSERT INTO department_submission_revisions(id,submission_id,revision_no,submitted_by,record_ids,records_snapshot)
SELECT $1,$2,1,r.created_by,array_agg(r.id ORDER BY r.id),jsonb_agg(jsonb_build_object('record',to_jsonb(r),'attendanceDetails',to_jsonb(d)) ORDER BY r.id)
FROM inspection_records r JOIN attendance_details d ON d.record_id=r.id WHERE r.id IN ($3,$4) GROUP BY r.created_by`, uuid.NewString(), submissionID, recordID, secondRecord)
	exec(`INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role)
VALUES($1,'report-sync-editor','Synthetic editor','unused','ACTIVE','SYSTEM','ADMIN')`, editorID)
	outsiderID := uuid.NewString()
	exec(`INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role)
VALUES($1,'report-sync-outsider','Synthetic outsider','unused','ACTIVE','SYSTEM','MEMBER')`, outsiderID)
	exec("UPDATE accounts SET system_role='ADMIN' WHERE id=$1", actorID)
	studentAccountID, secondStudent := uuid.NewString(), uuid.NewString()
	exec("INSERT INTO student_accounts(id,student_id,password_hash) VALUES($1,$2,'unused')", studentAccountID, studentID)
	exec("INSERT INTO students(id,student_no,name,grade_id,class_id) SELECT $1,'S-SECOND',name,grade_id,class_id FROM students WHERE id=$2", secondStudent, studentID)
	lateID, lateBatch := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO inspection_records(id,inspection_type_id,semester_id,week_id,department_id,student_id,class_id,class_name_snapshot,grade_snapshot,inspection_date,occurrence_kind,source,dedup_key,created_by,remark)
SELECT $1,it.id,r.semester_id,r.week_id,r.department_id,r.student_id,r.class_id,r.class_name_snapshot,r.grade_snapshot,'2026-09-02','DATE',r.source,repeat('b',64),r.created_by,'Synthetic late-return fixture'
FROM inspection_records r CROSS JOIN inspection_types it WHERE r.id=$2 AND it.code='LATE_RETURN'`, lateID, recordID)
	exec(`INSERT INTO late_return_details(record_id,dormitory_id)
VALUES($1,'a0000000-0000-0000-0000-000000000012')`, lateID)
	exec(`INSERT INTO department_submissions(
 id,semester_id,week_id,department_id,inspection_type_id,status,revision_no,row_version,created_by,submitted_by,reviewed_by,request_fingerprint,submitted_at,reviewed_at)
SELECT $1,semester_id,week_id,department_id,inspection_type_id,'CONFIRMED',1,2,created_by,created_by,created_by,repeat('b',64),now(),now()
FROM inspection_records WHERE id=$2`, lateBatch, lateID)
	exec("UPDATE inspection_records SET status='CONFIRMED',submission_id=$1,row_version=2 WHERE id=$2", lateBatch, lateID)
	// Current source entry supports one student per late return. Exercise the
	// compatibility path for a frozen revision that has explicit student IDs.
	exec(`INSERT INTO department_submission_revisions(id,submission_id,revision_no,submitted_by,record_ids,records_snapshot)
SELECT $1,$2,1,r.created_by,ARRAY[r.id],jsonb_build_array(jsonb_build_object(
 'record',to_jsonb(r)-'student_id','lateReturnDetails',to_jsonb(d),'responsibleStudents',
 (SELECT jsonb_agg(jsonb_build_object('id',s.id,'label',s.name,'studentNumber',s.student_no) ORDER BY s.id) FROM students s WHERE s.id IN ($4,$5))))
FROM inspection_records r JOIN late_return_details d ON d.record_id=r.id WHERE r.id=$3`, uuid.NewString(), lateBatch, lateID, studentID, secondStudent)

	permissions := []permission.EffectivePermission{
		{Action: permission.ActionReportView, Effect: permission.EffectAllow},
		{Action: permission.ActionReportGenerate, Effect: permission.EffectAllow},
		{Action: permission.ActionReportCorrect, Effect: permission.EffectAllow},
		{Action: permission.ActionReportReview, Effect: permission.EffectAllow},
		{Action: permission.ActionReportFinalize, Effect: permission.EffectAllow},
	}
	database := &Postgres{Pool: pool}
	t.Run("student profile follows own directory entry", func(t *testing.T) {
		student, err := scanStudent(pool.QueryRow(ctx, studentPrincipalQuery+" WHERE a.id=$1", studentAccountID))
		if err != nil || student.StudentID != studentID || student.Grade == "" || student.Gender == "" || student.ClassName == "" {
			t.Fatalf("student profile lookup failed: %v", err)
		}
	})
	permissionService := permission.NewService(database)
	for account, action := range map[string]string{actorID: permission.ActionReportPublication, editorID: permission.ActionReportRemovalHandle} {
		_, err := permissionService.CreateRule(ctx, actorID, permission.Rule{AccountID: account, Action: action, Effect: permission.EffectAllow, Enabled: true})
		if err != nil {
			t.Fatalf("grant %s: %v", action, err)
		}
	}
	management := studentremoval.NewManagement(database, permissionService, nil)
	service := reporting.NewService(database, reportWorkflowPermissionStub{permissions: permissions, departmentCode: "OFFICE", role: "MINISTER"})
	draft, err := service.GenerateDraft(ctx, actorID, reporting.GenerateDraftInput{SemesterID: semesterID, WeekID: weekID}, audit.Metadata{})
	if err != nil {
		t.Fatal("generate draft:", err)
	}
	for _, account := range []string{actorID, editorID} {
		effective, err := permissionService.Effective(ctx, account)
		if err != nil || effective.HasAnyAllowed(permission.ActionReportView) {
			t.Fatalf("specialized role fixture unexpectedly has standard report viewing: %v", err)
		}
		weeks, err := management.Weeks(ctx, account)
		if err != nil || len(weeks) != 1 || weeks[0].ID != draft.ID || weeks[0].WeekID != weekID ||
			weeks[0].VersionNo != draft.VersionNo || weeks[0].RowVersion != draft.RowVersion || weeks[0].PublishedVersionID != "" {
			t.Fatalf("specialized role could not locate a draft by week: %+v, %v", weeks, err)
		}
	}
	if _, err := management.Weeks(ctx, outsiderID); !errors.Is(err, studentremoval.ErrForbidden) {
		t.Fatalf("unprivileged account could enumerate report weeks: %v", err)
	}
	versionID := func(version int) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, "SELECT id::text FROM weekly_report_versions WHERE report_id=$1 AND version_no=$2", draft.ID, version).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	oldVersion := versionID(draft.VersionNo)
	unpublishedRecords, err := database.StudentRecords(ctx, studentID, 1, 20)
	if err != nil || unpublishedRecords.Published || unpublishedRecords.Total != 0 {
		t.Fatalf("an internal draft appeared in student records: %+v, %v", unpublishedRecords, err)
	}
	publish := studentremoval.PublishInput{VersionID: oldVersion, RowVersion: draft.RowVersion}
	if err := management.Publish(ctx, editorID, draft.ID, publish, audit.Metadata{}); !errors.Is(err, studentremoval.ErrForbidden) {
		t.Fatalf("handling permission unexpectedly allowed publication: %v", err)
	}
	if _, err := management.List(ctx, actorID, draft.ID, studentremoval.ReviewFilter{Page: 1, PageSize: 20}); !errors.Is(err, studentremoval.ErrForbidden) {
		t.Fatalf("publication permission unexpectedly allowed application review: %v", err)
	}
	if err := management.Publish(ctx, actorID, draft.ID, publish, audit.Metadata{ActorID: actorID}); err != nil {
		t.Fatal("publish generated draft:", err)
	}
	var afterPublication int
	if err := pool.QueryRow(ctx, "SELECT row_version FROM weekly_reports WHERE id=$1", draft.ID).Scan(&afterPublication); err != nil || afterPublication != draft.RowVersion+1 {
		t.Fatalf("publication did not advance report row version: %d, %v", afterPublication, err)
	}
	draft.RowVersion = afterPublication
	if len(unpublishedRecords.Calendar) == 0 || len(unpublishedRecords.Calendar[0].Weeks) == 0 {
		t.Fatal("missing configured calendar before publication")
	}
	withoutIDs, err := database.StudentRecords(ctx, secondStudent, 1, 20)
	if err != nil || len(withoutIDs.Items) != 0 {
		t.Fatalf("a legacy responsibility without stable identifiers must not be inferred: %+v, %v", withoutIDs, err)
	}
	// Append a compatibility fixture that explicitly retains both frozen IDs.
	// The normal source-entry contract does not create multi-student late returns.
	explicitVersion := uuid.NewString()
	exec(`INSERT INTO weekly_report_versions(id,report_id,version_no,content_json,source_fingerprint,created_by)
SELECT $1,report_id,version_no+1,content_json,source_fingerprint,created_by FROM weekly_report_versions WHERE id=$2`, explicitVersion, oldVersion)
	exec(`INSERT INTO weekly_report_version_records(report_version_id,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json)
SELECT $1,r.inspection_record_id,r.source_submission_id,r.source_revision_no,r.record_version,
 CASE WHEN r.inspection_record_id=$3 THEN jsonb_set(r.included_data_json,'{responsibleStudents}',
  (SELECT jsonb_agg(jsonb_build_object('id',s.id,'label',s.name) ORDER BY s.id) FROM students s WHERE s.id IN ($4,$5)))
 ELSE r.included_data_json END
FROM weekly_report_version_records r WHERE r.report_version_id=$2`, explicitVersion, oldVersion, lateID, studentID, secondStudent)
	exec("UPDATE weekly_reports SET current_version=current_version+1,row_version=row_version+1 WHERE id=$1", draft.ID)
	draft.VersionNo++
	draft.RowVersion++
	publish = studentremoval.PublishInput{VersionID: explicitVersion, RowVersion: draft.RowVersion}
	if err := management.Publish(ctx, actorID, draft.ID, publish, audit.Metadata{ActorID: actorID}); err != nil {
		t.Fatal("publish the fixture with explicit responsibility IDs:", err)
	}
	draft.RowVersion++
	oldVersion = explicitVersion
	publishedRecords, err := database.StudentRecords(ctx, studentID, 1, 20)
	if err != nil || !publishedRecords.Published || len(publishedRecords.Items) != 3 {
		t.Fatalf("student cannot see their published attendance: %+v, %v", publishedRecords, err)
	}
	for _, item := range publishedRecords.Items {
		if (item.ID != recordID && item.ID != secondRecord && item.ID != lateID) || !item.CanApply {
			t.Fatalf("unexpected published record: %+v", item)
		}
	}
	unrelatedRecords, err := database.StudentRecords(ctx, secondStudent, 1, 20)
	if err != nil || !unrelatedRecords.Published || unrelatedRecords.Total != 1 || len(unrelatedRecords.Items) != 1 ||
		unrelatedRecords.Items[0].ID != lateID || !unrelatedRecords.Items[0].CanApply {
		t.Fatalf("a student with the same name and class saw another student's record: %+v, %v", unrelatedRecords, err)
	}

	correction := func(action string, version int) reporting.AddReportCorrectionInput {
		return reporting.AddReportCorrectionInput{PoolAction: action, RowVersion: version, RequestID: uuid.NewString()}
	}
	apply := func(actor string, input reporting.AddReportCorrectionInput) reporting.ReportCorrectionResult {
		t.Helper()
		result, err := service.AddReportCorrection(ctx, actor, draft.ID, input, audit.Metadata{})
		if err != nil {
			t.Fatalf("%s: %v", input.PoolAction, err)
		}
		return result
	}
	list := func(version int) reporting.ReportCorrectionResult {
		t.Helper()
		result := apply(editorID, correction("list", version))
		if result.PoolToken == "" {
			t.Fatal("list omitted pool token")
		}
		return result
	}
	stageExclusion := func(rowVersion, versionNo int) reporting.AddReportAdjustmentInput {
		t.Helper()
		input := reporting.AddReportAdjustmentInput{
			RowVersion: rowVersion, RecordID: lateID, Operation: "EXCLUDE", Reason: "Exclude the synthetic late return",
		}
		result, err := service.AddReportAdjustment(ctx, actorID, draft.ID, input, audit.Metadata{})
		if err != nil || result.AdjustmentID == "" || result.Report.RowVersion != rowVersion || result.Report.VersionNo != versionNo {
			t.Fatalf("stage a whole-record exclusion without advancing the draft: %+v, %v", result, err)
		}
		return input
	}
	exclusionInput := stageExclusion(draft.RowVersion, draft.VersionNo)
	if _, err := service.AddReportAdjustment(ctx, actorID, draft.ID, exclusionInput, audit.Metadata{}); !errors.Is(err, reporting.ErrReportVersionConflict) {
		t.Fatalf("duplicate exclusion should leave exactly one item in the pool: %v", err)
	}
	exclusionPool := list(draft.RowVersion)
	if len(exclusionPool.Items) != 1 || exclusionPool.Items[0].RecordID != lateID || exclusionPool.Items[0].Source != "manual" ||
		len(exclusionPool.Items[0].Changes) != 1 || exclusionPool.Items[0].Changes[0].Field != "excludeRecord" {
		t.Fatalf("manual exclusion was not visible to the other editor: %+v", exclusionPool.Items)
	}
	exclusionPreview := correction("sync", draft.RowVersion)
	exclusionPreview.PoolToken = exclusionPool.PoolToken
	exclusionPreview.PreviewOnly = true
	previewedExclusion := apply(editorID, exclusionPreview)
	if draft.Content.Indicators == nil || draft.Content.Indicators.Totals.LateReturn == nil || draft.Content.Indicators.Totals.LateReturn.RawRecordCount != 1 ||
		previewedExclusion.Indicators == nil || previewedExclusion.Indicators.Totals.LateReturn == nil || previewedExclusion.Indicators.Totals.LateReturn.RawRecordCount != 0 {
		t.Fatalf("exclusion preview did not reduce late returns from one to zero: %+v", previewedExclusion.Indicators)
	}
	var initialVersionCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM weekly_report_versions WHERE report_id=$1", draft.ID).Scan(&initialVersionCount); err != nil || initialVersionCount != draft.VersionNo {
		t.Fatalf("staging or preview created a report version: %d, %v", initialVersionCount, err)
	}
	discardExclusion := correction("discard", draft.RowVersion)
	discardExclusion.ItemID, discardExclusion.PoolToken = exclusionPool.Items[0].ID, exclusionPool.PoolToken
	apply(editorID, discardExclusion)
	if cleared := list(draft.RowVersion); len(cleared.Items) != 0 || cleared.PoolToken == exclusionPool.PoolToken {
		t.Fatalf("removing a pending exclusion left its old preview valid: %+v", cleared)
	}
	if _, err := service.AddReportCorrection(ctx, editorID, draft.ID, exclusionPreview, audit.Metadata{}); !errors.Is(err, reporting.ErrReportVersionConflict) {
		t.Fatalf("old exclusion preview could be replayed after the item was removed: %v", err)
	}
	stage := correction("stage", draft.RowVersion)
	stage.Records = []reporting.CorrectionRecordInput{{
		RecordID: recordID, Reason: "Correct synthetic note",
		Changes: []reporting.ReportCorrectionChange{{Field: "details.remark", AfterValue: []byte(`"synthetic correction"`)}},
	}}
	apply(actorID, stage)
	manualOnly := list(draft.RowVersion)
	if len(manualOnly.Items) != 1 || manualOnly.Items[0].Source != "manual" {
		t.Fatalf("collaborator sees %v, want one manual item", manualOnly.Items)
	}
	discard := correction("discard", draft.RowVersion)
	discard.ItemID, discard.PoolToken = manualOnly.Items[0].ID, manualOnly.PoolToken
	apply(editorID, discard)
	if cleared := list(draft.RowVersion); len(cleared.Items) != 0 || cleared.PoolToken == manualOnly.PoolToken {
		t.Fatalf("discard did not invalidate preview: %+v", cleared)
	}
	stage.RequestID = uuid.NewString()
	apply(actorID, stage)
	otherStage := correction("stage", draft.RowVersion)
	otherStage.Records = []reporting.CorrectionRecordInput{{
		RecordID: secondRecord, Reason: "Correct another note after student submission",
		Changes: []reporting.ReportCorrectionChange{{Field: "details.remark", AfterValue: []byte(`"changed after application"`)}},
	}}
	apply(actorID, otherStage)
	manualOnly = list(draft.RowVersion)

	input := studentremoval.SubmitInput{
		RecordID: recordID, PublicationVersionID: oldVersion, Description: "Synthetic attendance evidence", Periods: []int{2},
	}
	key := uuid.NewString()
	if _, err := database.SubmitStudentRemoval(ctx, secondStudent, studentAccountID, "", key, input); !errors.Is(err, studentremoval.ErrConflict) {
		t.Fatalf("another student could apply to the published record: %v", err)
	}
	application, err := database.SubmitStudentRemoval(ctx, studentID, studentAccountID, "", key, input)
	if err != nil || application.ID == "" || application.Status != studentremoval.Pending {
		t.Fatalf("valid student application: %+v, %v", application, err)
	}
	appID := application.ID
	if replay, err := database.SubmitStudentRemoval(ctx, studentID, studentAccountID, "", key, input); err != nil || replay.ID != appID || replay.Version != application.Version {
		t.Fatalf("replay of student application: %+v, %v", replay, err)
	}
	if err := database.WithdrawStudentRemoval(ctx, secondStudent, studentAccountID, appID, application.Version); !errors.Is(err, studentremoval.ErrNotFound) {
		t.Fatalf("another student withdrew a private application: %v", err)
	}
	if err := database.WithdrawStudentRemoval(ctx, studentID, studentAccountID, appID, application.Version); err != nil {
		t.Fatal("withdraw own application:", err)
	}
	input.Version = application.Version + 1
	input.Description = "Updated synthetic attendance evidence"
	resubmitted, err := database.SubmitStudentRemoval(ctx, studentID, studentAccountID, appID, uuid.NewString(), input)
	if err != nil || resubmitted.ID != appID || resubmitted.Status != studentremoval.Pending || resubmitted.Version <= application.Version {
		t.Fatalf("resubmit under the original number: %+v, %v", resubmitted, err)
	}
	review := func() studentremoval.ReviewItem {
		t.Helper()
		queue, err := management.List(ctx, editorID, draft.ID, studentremoval.ReviewFilter{
			Page: 1, PageSize: 20, Status: studentremoval.Pending, ApplicationID: appID, TypeCode: "ATTENDANCE_RATE", ClassID: classID,
		})
		if err != nil || queue.Total != 1 || len(queue.Items) != 1 || queue.Items[0].ID != appID ||
			queue.Items[0].Status != studentremoval.Pending || queue.Items[0].StudentNumber != "S-FIXTURE" {
			t.Fatalf("office could not read the latest student application: %+v, %v", queue, err)
		}
		return queue.Items[0]
	}
	item := review()
	for _, tc := range []struct {
		keyword string
		ids     []string
		total   int
	}{
		{"S-FIXTURE", []string{uuid.NewString(), classID}, 1}, {"S-FIXTURE", []string{uuid.NewString()}, 0}, {"not-a-student", nil, 0},
	} {
		page, e := management.List(ctx, editorID, draft.ID, studentremoval.ReviewFilter{Page: 1, PageSize: 20, Keyword: tc.keyword, ClassIDs: tc.ids, ApplicationID: item.ID})
		if e != nil || page.Total != tc.total || len(page.Items) != tc.total || len(page.Classes) == 0 {
			t.Fatalf("application search: %d, %v", page.Total, e)
		}
	}
	reject := studentremoval.DecisionInput{
		Version: item.Version, SubmissionVersion: item.SubmissionVersion,
		Reason: "Synthetic private review note", StudentMessage: "Synthetic public reason",
	}
	if err := management.Decide(ctx, editorID, draft.ID, appID, "reject", reject, audit.Metadata{ActorID: editorID}); err != nil {
		t.Fatal("reject after checking current submission:", err)
	}
	afterRejection, err := database.StudentRecords(ctx, studentID, 1, 20)
	if err != nil {
		t.Fatal("read rejected application:", err)
	}
	var rejected *studentremoval.Application
	for _, item := range afterRejection.Items {
		if item.ID == recordID {
			rejected = item.Application
		}
	}
	if rejected == nil || rejected.Status != studentremoval.Rejected || rejected.StudentMessage != reject.StudentMessage {
		t.Fatalf("student did not receive the separate public rejection text: %+v", rejected)
	}
	input.Version = rejected.Version
	resubmitKey := uuid.NewString()
	if _, err := database.SubmitStudentRemoval(ctx, studentID, studentAccountID, appID, resubmitKey, input); err != nil {
		t.Fatal("resubmit a rejected application:", err)
	}
	staleApproval := reject
	staleApproval.Periods = []int{2}
	if err := management.Decide(ctx, editorID, draft.ID, appID, "approve", staleApproval, audit.Metadata{ActorID: editorID}); !errors.Is(err, studentremoval.ErrConflict) {
		t.Fatalf("office approved with an obsolete submission version: %v", err)
	}
	item = review()
	approve := studentremoval.DecisionInput{Version: item.Version, SubmissionVersion: item.SubmissionVersion, Periods: []int{2}, Reason: "Synthetic approved attendance"}
	if err := management.Decide(ctx, editorID, draft.ID, appID, "approve", approve, audit.Metadata{ActorID: editorID}); err != nil {
		t.Fatal("approve current attendance application:", err)
	}
	if err := database.WithdrawStudentRemoval(ctx, studentID, studentAccountID, appID, item.Version+1); !errors.Is(err, studentremoval.ErrConflict) {
		t.Fatalf("withdraw after approval: %v", err)
	}
	lateApplication, err := database.SubmitStudentRemoval(ctx, studentID, studentAccountID, "", uuid.NewString(), studentremoval.SubmitInput{
		RecordID: lateID, PublicationVersionID: oldVersion, Description: "Synthetic whole late-return application",
	})
	if err != nil {
		t.Fatal("student with a frozen responsibility could not submit late return:", err)
	}
	approveLate := studentremoval.DecisionInput{Version: lateApplication.Version, SubmissionVersion: 1, Reason: "Approve whole late-return item"}
	if err := management.Decide(ctx, editorID, draft.ID, lateApplication.ID, "approve", approveLate, audit.Metadata{ActorID: editorID}); err != nil {
		t.Fatal("approve late-return application:", err)
	}
	secondApplicationInput := studentremoval.SubmitInput{
		RecordID: secondRecord, PublicationVersionID: oldVersion, Description: "Application against the old snapshot", Periods: []int{2},
	}
	secondApplication, err := database.SubmitStudentRemoval(ctx, studentID, studentAccountID, "", uuid.NewString(), secondApplicationInput)
	if err != nil {
		t.Fatal("submit another attendance application:", err)
	}
	stale := correction("sync", draft.RowVersion)
	stale.PoolToken = manualOnly.PoolToken
	if _, err := service.AddReportCorrection(ctx, editorID, draft.ID, stale, audit.Metadata{}); !errors.Is(err, reporting.ErrReportVersionConflict) {
		t.Fatalf("old preview after another editor adds approval: %v", err)
	}
	combined := list(draft.RowVersion)
	sources := map[string]bool{}
	for _, item := range combined.Items {
		sources[item.Source] = true
	}
	if len(combined.Items) != 4 || !sources["manual"] || !sources["application"] {
		t.Fatalf("shared pool did not contain both sources: %+v", combined.Items)
	}
	manualPreview := correction("", draft.RowVersion)
	manualPreview.Records = stage.Records
	manualPreview.PreviewOnly = true
	if result := apply(editorID, manualPreview); result.Indicators == nil {
		t.Fatal("pending approved applications blocked manual correction preview")
	}
	manualWrite := manualPreview
	manualWrite.PreviewOnly = false
	if _, err := service.AddReportCorrection(ctx, editorID, draft.ID, manualWrite, audit.Metadata{}); !errors.Is(err, reporting.ErrReportVersionConflict) {
		t.Fatalf("direct manual correction bypassed the approved applications in the pool: %v", err)
	}
	sync := correction("sync", draft.RowVersion)
	sync.PoolToken = combined.PoolToken
	correctionOnly := reporting.NewService(database, reportWorkflowPermissionStub{
		permissions: []permission.EffectivePermission{
			{Action: permission.ActionReportView, Effect: permission.EffectAllow},
			{Action: permission.ActionReportCorrect, Effect: permission.EffectAllow},
		},
		departmentCode: "OFFICE", role: "MINISTER",
	})
	if _, err := correctionOnly.AddReportCorrection(ctx, editorID, draft.ID, sync, audit.Metadata{}); !errors.Is(err, reporting.ErrForbidden) {
		t.Fatalf("a user with correction permission alone could synchronize: %v", err)
	}
	exec("UPDATE inspection_records SET row_version=row_version+1 WHERE id=$1", recordID)
	if _, err := service.AddReportCorrection(ctx, editorID, draft.ID, sync, audit.Metadata{}); !errors.Is(err, reporting.ErrReportSourceChanged) {
		t.Fatalf("sync did not reject a changed confirmed source: %v", err)
	}
	exec("UPDATE inspection_records SET row_version=row_version-1 WHERE id=$1", recordID)
	preview := sync
	preview.PreviewOnly = true
	if result := apply(editorID, preview); result.Indicators == nil {
		t.Fatal("sync preview omitted recomputed indicators")
	}
	assertDatabase := func(versionCount int, publication, status string) {
		t.Helper()
		var gotVersions int
		var gotPublication, gotStatus string
		err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM weekly_report_versions WHERE report_id=$1),
 report_version_id::text,(SELECT status FROM student_removal_applications WHERE id=$2)
FROM weekly_report_publications WHERE report_id=$1`, draft.ID, appID).Scan(&gotVersions, &gotPublication, &gotStatus)
		if err != nil || gotVersions != versionCount || gotPublication != publication || gotStatus != status {
			t.Fatalf("versions/publication/application = %d/%s/%s, want %d/%s/%s: %v", gotVersions, gotPublication, gotStatus, versionCount, publication, status, err)
		}
	}
	assertDatabase(draft.VersionNo, oldVersion, "APPROVED")
	if _, err := service.AddReportCorrection(ctx, editorID, draft.ID, sync, audit.Metadata{IP: "invalid-ip"}); err == nil {
		t.Fatal("sync succeeded with failed audit")
	}
	assertDatabase(draft.VersionNo, oldVersion, "APPROVED")
	if result := list(draft.RowVersion); len(result.Items) != 4 || result.PoolToken != combined.PoolToken {
		t.Fatalf("failed sync changed the pool: %+v", result)
	}
	synced := apply(editorID, sync)
	if synced.Report.VersionNo != draft.VersionNo+1 || synced.Report.RowVersion != draft.RowVersion+1 {
		t.Fatalf("whole pool should generate exactly one new version: %+v", synced.Report)
	}
	newVersion := versionID(synced.Report.VersionNo)
	assertDatabase(synced.Report.VersionNo, oldVersion, "APPLIED")
	replayed := apply(editorID, sync)
	if replayed.Report != synced.Report {
		t.Fatalf("replay advanced or changed the report: %+v vs %+v", replayed.Report, synced.Report)
	}
	if cleared := list(synced.Report.RowVersion); len(cleared.Items) != 0 {
		t.Fatalf("successful sync left items pending: %+v", cleared.Items)
	}
	var beforePeriod, afterPeriod, afterRemark string
	err = pool.QueryRow(ctx, `SELECT old.included_data_json->'details'->>'period',next.included_data_json->'details'->>'period',
 next.included_data_json->'details'->>'remark' FROM weekly_report_version_records old JOIN weekly_report_version_records next USING(inspection_record_id)
WHERE old.report_version_id=$1 AND next.report_version_id=$2 AND old.inspection_record_id=$3`, oldVersion, newVersion, recordID).
		Scan(&beforePeriod, &afterPeriod, &afterRemark)
	if err != nil || beforePeriod != "1-2" || afterPeriod != "1" || afterRemark != "synthetic correction" {
		t.Fatalf("old period/new period/new remark = %q/%q/%q: %v", beforePeriod, afterPeriod, afterRemark, err)
	}
	staleSnapshot := studentremoval.DecisionInput{
		Version: secondApplication.Version, SubmissionVersion: 1, Reason: "Source snapshot has changed", Periods: []int{2},
	}
	if err := management.Decide(ctx, editorID, draft.ID, secondApplication.ID, "approve", staleSnapshot, audit.Metadata{ActorID: editorID}); !errors.Is(err, studentremoval.ErrConflict) {
		t.Fatalf("reviewer could approve an old responsibility with a different current draft: %v", err)
	}
	replace := studentremoval.PublishInput{VersionID: newVersion, RowVersion: synced.Report.RowVersion}
	if err := management.Publish(ctx, actorID, draft.ID, replace, audit.Metadata{ActorID: actorID, IP: "invalid-ip"}); err == nil {
		t.Fatal("publication succeeded with failed audit")
	}
	assertDatabase(synced.Report.VersionNo, oldVersion, "APPLIED")
	if err := management.Publish(ctx, actorID, draft.ID, replace, audit.Metadata{ActorID: actorID}); err != nil {
		t.Fatal("retry publication of the corrected draft:", err)
	}
	assertDatabase(synced.Report.VersionNo, newVersion, "PUBLISHED")
	if err := management.Publish(ctx, actorID, draft.ID, replace, audit.Metadata{ActorID: actorID}); !errors.Is(err, studentremoval.ErrConflict) {
		t.Fatalf("replace with the previous report row version: %v", err)
	}
	backdated := studentremoval.PublishInput{VersionID: oldVersion, RowVersion: synced.Report.RowVersion + 1}
	if err := management.Publish(ctx, actorID, draft.ID, backdated, audit.Metadata{ActorID: actorID}); !errors.Is(err, studentremoval.ErrNotFound) {
		t.Fatalf("obsolete snapshot should be unavailable even with the current report row version: %v", err)
	}
	if replay, err := database.SubmitStudentRemoval(ctx, studentID, studentAccountID, appID, resubmitKey, input); err != nil || replay.ID != appID {
		t.Fatalf("student replay lost the application after a public version changed: %+v, %v", replay, err)
	}
	if err := management.Decide(ctx, editorID, draft.ID, secondApplication.ID, "approve", staleSnapshot, audit.Metadata{ActorID: editorID}); !errors.Is(err, studentremoval.ErrConflict) {
		t.Fatalf("reviewer approved an obsolete responsibility snapshot: %v", err)
	}
	staleSnapshot.Periods = nil
	staleSnapshot.StudentMessage = "The published attendance record was amended"
	if err := management.Decide(ctx, editorID, draft.ID, secondApplication.ID, "reject", staleSnapshot, audit.Metadata{ActorID: editorID}); err != nil {
		t.Fatal("reviewer could not reject a stale responsibility snapshot:", err)
	}
	updatedRecords, err := database.StudentRecords(ctx, studentID, 1, 20)
	if err != nil {
		t.Fatal("read replaced publication:", err)
	}
	var updatedRecord *studentremoval.Record
	var retainedApplication *studentremoval.Record
	for i := range updatedRecords.Items {
		if updatedRecords.Items[i].ID == recordID {
			updatedRecord = &updatedRecords.Items[i]
		}
		if updatedRecords.Items[i].ID == lateID {
			retainedApplication = &updatedRecords.Items[i]
		}
	}
	if updatedRecord == nil || updatedRecord.PublicationVersionID != newVersion || updatedRecord.Application == nil ||
		updatedRecord.Application.Status != studentremoval.Published {
		t.Fatalf("student did not see the updated published record and application: %+v", updatedRecord)
	}
	if retainedApplication == nil || retainedApplication.PublicationVersionID != oldVersion || retainedApplication.CanApply ||
		retainedApplication.Application == nil || retainedApplication.Application.ID != lateApplication.ID ||
		retainedApplication.Application.Status != studentremoval.Published {
		t.Fatalf("removed student did not keep application history: %+v", retainedApplication)
	}
	remainingRecords, err := database.StudentRecords(ctx, secondStudent, 1, 20)
	if err != nil || len(remainingRecords.Items) != 1 || remainingRecords.Items[0].ID != lateID ||
		remainingRecords.Items[0].PublicationVersionID != newVersion || !remainingRecords.Items[0].CanApply || remainingRecords.Items[0].Application != nil {
		t.Fatalf("publishing one student's removal changed the other student's responsibility: %+v, %v", remainingRecords, err)
	}
	// Rebuilding from department evidence after publication must not bring back
	// the period removed by an earlier student application.
	finalDraft, err := service.GenerateDraft(ctx, actorID, reporting.GenerateDraftInput{
		SemesterID: semesterID, WeekID: weekID, ExpectedRowVersion: synced.Report.RowVersion + 1,
	}, audit.Metadata{})
	if err != nil {
		t.Fatal("regenerate after publishing a student removal:", err)
	}
	finalVersion := versionID(finalDraft.VersionNo)
	var regeneratedPeriod string
	err = pool.QueryRow(ctx, `SELECT included_data_json->'details'->>'period' FROM weekly_report_version_records
WHERE report_version_id=$1 AND inspection_record_id=$2`, finalVersion, recordID).Scan(&regeneratedPeriod)
	if err != nil || regeneratedPeriod != "1" {
		t.Fatalf("regeneration reintroduced a removed period: %q, %v", regeneratedPeriod, err)
	}
	assertDatabase(finalDraft.VersionNo, newVersion, "PUBLISHED")
	stageExclusion(finalDraft.RowVersion, finalDraft.VersionNo)
	syncExclusion := correction("sync", finalDraft.RowVersion)
	syncExclusion.PoolToken = list(finalDraft.RowVersion).PoolToken
	excluded := apply(editorID, syncExclusion).Report
	if excluded.VersionNo != finalDraft.VersionNo+1 || excluded.RowVersion != finalDraft.RowVersion+1 {
		t.Fatalf("synchronizing a manual exclusion did not create exactly one new draft: %+v", excluded)
	}
	finalVersion = versionID(excluded.VersionNo)
	var stillInPublicSnapshot, stillInNewDraft, exclusionAudited, excludedAdjustment bool
	var lateSourceStatus string
	err = pool.QueryRow(ctx, `SELECT
 EXISTS(SELECT 1 FROM weekly_report_version_records WHERE report_version_id=$1 AND inspection_record_id=$3),
 EXISTS(SELECT 1 FROM weekly_report_version_records WHERE report_version_id=$2 AND inspection_record_id=$3),
 EXISTS(SELECT 1 FROM weekly_report_corrections WHERE report_version_id=$2 AND inspection_record_id=$3 AND after_json->>'field'='excludeRecord'),
 EXISTS(SELECT 1 FROM weekly_report_version_adjustments WHERE report_version_id=$2 AND inspection_record_id=$3 AND operation='EXCLUDE'),
 (SELECT status FROM inspection_records WHERE id=$3)`, newVersion, finalVersion, lateID).
		Scan(&stillInPublicSnapshot, &stillInNewDraft, &exclusionAudited, &excludedAdjustment, &lateSourceStatus)
	if err != nil || !stillInPublicSnapshot || stillInNewDraft || !exclusionAudited || !excludedAdjustment || lateSourceStatus != "CONFIRMED" {
		t.Fatalf("manual exclusion public/draft/audit/adjustment/source = %t/%t/%t/%t/%s, %v",
			stillInPublicSnapshot, stillInNewDraft, exclusionAudited, excludedAdjustment, lateSourceStatus, err)
	}
	excludedVersion := finalVersion
	included, err := service.AddReportAdjustment(ctx, actorID, draft.ID, reporting.AddReportAdjustmentInput{
		RowVersion: excluded.RowVersion, RecordID: lateID, Operation: "INCLUDE", Reason: "Restore the previous manual exclusion",
	}, audit.Metadata{})
	if err != nil || included.AdjustmentID == "" || included.Report.VersionNo != excluded.VersionNo+1 ||
		included.Report.RowVersion != excluded.RowVersion+1 {
		t.Fatalf("manual inclusion did not restore the excluded record in a new draft: %+v, %v", included, err)
	}
	finalVersion = versionID(included.Report.VersionNo)
	var remainingStudentID string
	var remainingResponsibilityCount int
	var restoredFromAdjustment, includedAdjustment bool
	err = pool.QueryRow(ctx, `SELECT r.included_data_json->'responsibleStudents'->0->>'id',
 jsonb_array_length(r.included_data_json->'responsibleStudents'),r.included_data_json=a.record_data_json,
 EXISTS(SELECT 1 FROM weekly_report_version_adjustments WHERE id=$4 AND report_version_id=$1 AND operation='INCLUDE')
FROM weekly_report_version_records r JOIN weekly_report_version_adjustments a ON a.inspection_record_id=r.inspection_record_id
 AND a.report_version_id=$2 AND a.operation='EXCLUDE'
WHERE r.report_version_id=$1 AND r.inspection_record_id=$3`, finalVersion, excludedVersion, lateID, included.AdjustmentID).
		Scan(&remainingStudentID, &remainingResponsibilityCount, &restoredFromAdjustment, &includedAdjustment)
	if err != nil || remainingStudentID != secondStudent || remainingResponsibilityCount != 1 || !restoredFromAdjustment || !includedAdjustment {
		t.Fatalf("restore must use the exclusion snapshot and preserve the student removal: %q/%d/%t/%t, %v",
			remainingStudentID, remainingResponsibilityCount, restoredFromAdjustment, includedAdjustment, err)
	}
	assertDatabase(included.Report.VersionNo, newVersion, "PUBLISHED")

	transition := func(action string, rowVersion int, metadata audit.Metadata) (reporting.ReportState, error) {
		return service.TransitionReport(ctx, actorID, draft.ID, action, reporting.ReportTransitionInput{RowVersion: rowVersion}, metadata)
	}
	pending, err := transition(reporting.ReportActionSubmit, included.Report.RowVersion, audit.Metadata{})
	if err != nil {
		t.Fatal("submit synced draft:", err)
	}
	finalizing, err := transition(reporting.ReportActionApprove, pending.RowVersion, audit.Metadata{})
	if err != nil {
		t.Fatal("approve synced draft:", err)
	}
	unresolvedID := uuid.NewString()
	exec(`INSERT INTO student_removal_applications(id,report_id,inspection_record_id,student_id,status,submission_version)
VALUES($1,$2,$3,$4,'PENDING',1)`, unresolvedID, draft.ID, recordID, secondStudent)
	_, err = transition(reporting.ReportActionFinalized, finalizing.RowVersion, audit.Metadata{})
	var blocked *reporting.FinalizationBlockedError
	if !errors.As(err, &blocked) || blocked.Pending != 1 || blocked.Approved != 0 || blocked.Manual != 0 {
		t.Fatalf("pending student item should block finalization: %+v, %v", blocked, err)
	}
	exec("UPDATE student_removal_applications SET status='APPROVED' WHERE id=$1", unresolvedID)
	manualID := uuid.NewString()
	exec(`INSERT INTO report_sync_items(id,report_id,record_id,actor_id,base_version_id,changes,reason)
VALUES($1,$2,$3,$4,$5,'[{"field":"details.remark","afterValue":"unsynced"}]','Synthetic manual correction')`, manualID, draft.ID, recordID, actorID, finalVersion)
	_, err = transition(reporting.ReportActionFinalized, finalizing.RowVersion, audit.Metadata{})
	if !errors.As(err, &blocked) || blocked.Pending != 0 || blocked.Approved != 1 || blocked.Manual != 1 {
		t.Fatalf("approved student item and pending manual item should both block finalization: %+v, %v", blocked, err)
	}
	exec("UPDATE student_removal_applications SET status='WITHDRAWN' WHERE id=$1", unresolvedID)
	exec("UPDATE report_sync_items SET cancelled_at=now() WHERE id=$1", manualID)
	if _, err := transition(reporting.ReportActionFinalized, finalizing.RowVersion, audit.Metadata{IP: "invalid-ip"}); err == nil {
		t.Fatal("finalization succeeded with failed audit")
	}
	assertDatabase(included.Report.VersionNo, newVersion, "PUBLISHED")
	start := make(chan struct{})
	type finalizationResult struct {
		state reporting.ReportState
		err   error
	}
	type submissionResult struct {
		application studentremoval.Application
		err         error
	}
	finalResult := make(chan finalizationResult, 1)
	studentResult := make(chan submissionResult, 1)
	go func() {
		<-start
		state, err := transition(reporting.ReportActionFinalized, finalizing.RowVersion, audit.Metadata{})
		finalResult <- finalizationResult{state, err}
	}()
	go func() {
		<-start
		input := studentremoval.SubmitInput{
			RecordID: secondRecord, Version: secondApplication.Version + 1,
			PublicationVersionID: newVersion, Description: "Concurrent synthetic resubmission", Periods: []int{2},
		}
		application, err := database.SubmitStudentRemoval(ctx, studentID, studentAccountID, secondApplication.ID, uuid.NewString(), input)
		studentResult <- submissionResult{application, err}
	}()
	close(start)
	finalOutcome, studentOutcome := <-finalResult, <-studentResult
	finalized, err := finalOutcome.state, finalOutcome.err
	if studentOutcome.err == nil {
		if !errors.As(finalOutcome.err, &blocked) || blocked.Pending != 1 {
			t.Fatalf("submission won but finalization did not report the blocker: %v", finalOutcome.err)
		}
		if err := database.WithdrawStudentRemoval(ctx, studentID, studentAccountID, studentOutcome.application.ID, studentOutcome.application.Version); err != nil {
			t.Fatal("withdraw the concurrent application:", err)
		}
		finalized, err = transition(reporting.ReportActionFinalized, finalizing.RowVersion, audit.Metadata{})
	} else if !errors.Is(studentOutcome.err, studentremoval.ErrConflict) {
		t.Fatalf("losing submission returned an unexpected error: %v", studentOutcome.err)
	}
	if err != nil || finalized.Status != reporting.ReportStatusFinalized || finalized.RowVersion != finalizing.RowVersion+1 {
		t.Fatalf("finalize synced report: %+v, %v", finalized, err)
	}
	var publishedVersion string
	if err := pool.QueryRow(ctx, "SELECT report_version_id::text FROM weekly_report_publications WHERE report_id=$1", draft.ID).Scan(&publishedVersion); err != nil || publishedVersion != finalVersion {
		t.Fatalf("already published report should switch to finalized version: %q, %v", publishedVersion, err)
	}
	publicAfterFinal, err := database.StudentRecords(ctx, studentID, 1, 20, false)
	if err != nil || publicAfterFinal.Total != 0 {
		t.Fatalf("finalized report remained in public verification: %+v, %v", publicAfterFinal, err)
	}
	ledger, err := database.StudentRecords(ctx, studentID, 1, 20, true)
	if err != nil || ledger.Total == 0 {
		t.Fatalf("missing finalized ledger: %+v, %v", ledger, err)
	}
	for _, item := range ledger.Items {
		if item.PublicationVersionID != finalVersion || item.CanApply || item.Application != nil {
			t.Fatalf("unexpected finalized record: %+v", item)
		}
		if item.ID == recordID && (len(item.Periods) != 1 || item.Periods[0] != 1) {
			t.Fatalf("ledger ignored approved reduction: %+v", item)
		}
	}
	outsiderLedger, err := database.StudentRecords(ctx, uuid.NewString(), 1, 20, true)
	if err != nil || outsiderLedger.Total != 0 {
		t.Fatalf("ledger exposed another student's records: %+v, %v", outsiderLedger, err)
	}
	t.Run("regeneration after source changes", func(t *testing.T) {
		verifyApprovalSourceRecovery(t, ctx, database, service, management, removalRecoveryFixture{
			semesterID: semesterID, sourceRecordID: recordID, publisherID: actorID, reviewerID: editorID,
			studentID: studentID, studentAccountID: studentAccountID,
		})
	})
	// Legacy finalized collective snapshots may lack the denormalized list.
	// Append new versions to model history without modifying immutable snapshots.
	appendCollectiveFinal := func(persons string) string {
		t.Helper()
		id := uuid.NewString()
		exec(`INSERT INTO weekly_report_versions(id,report_id,version_no,content_json,source_fingerprint,created_by)
 SELECT $1,report_id,(SELECT max(version_no)+1 FROM weekly_report_versions WHERE report_id=$2),content_json,source_fingerprint,created_by
 FROM weekly_report_versions WHERE id=$3`, id, draft.ID, finalVersion)
		exec(`INSERT INTO weekly_report_version_records(report_version_id,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json)
 SELECT $1,inspection_record_id,source_submission_id,source_revision_no,record_version,
 CASE WHEN $4='legacy' THEN included_data_json-'responsibleStudents' ELSE jsonb_set(included_data_json,'{responsibleStudents}','[]'::jsonb) END
 FROM weekly_report_version_records WHERE report_version_id=$2 AND inspection_record_id=$3`, id, explicitVersion, lateID, persons)
		exec(`INSERT INTO weekly_report_reviews(id,report_id,report_version_id,action,actor_id) VALUES($1,$2,$3,'FINALIZED',$4)`, uuid.NewString(), draft.ID, id, actorID)
		return id
	}
	legacyVersion := appendCollectiveFinal("legacy")
	legacy, err := database.StudentRecords(ctx, secondStudent, 1, 20, true)
	if err != nil || len(legacy.Items) != 1 || legacy.Items[0].PublicationVersionID != legacyVersion {
		t.Fatalf("legacy collective responsibility missing: %+v, %v", legacy, err)
	}
	appendCollectiveFinal("removed")
	removed, err := database.StudentRecords(ctx, secondStudent, 1, 20, true)
	if err != nil || removed.Total != 0 {
		t.Fatalf("removed collective responsibility reappeared: %+v, %v", removed, err)
	}

}
