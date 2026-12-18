package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/reporting"
	"four-check-management-system/server/internal/studentremoval"
	"github.com/google/uuid"
)

type removalRecoveryFixture struct {
	semesterID       string
	sourceRecordID   string
	publisherID      string
	reviewerID       string
	studentID        string
	studentAccountID string
}

// verifyApprovalSourceRecovery uses a separate week in the disposable sync
// database so the published and finalized report from the main case is untouched.
func verifyApprovalSourceRecovery(t *testing.T, ctx context.Context, database *Postgres, reports *reporting.Service, management *studentremoval.ManagementService, fixture removalRecoveryFixture) {
	t.Helper()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := database.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	weekID, target, unrelated, batch, revision := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO semester_weeks(id,semester_id,week_no,start_date,end_date) VALUES($1,$2,2,'2026-09-08','2026-09-14')`,
		weekID, fixture.semesterID)
	for _, source := range []struct{ id, key string }{{target, "3"}, {unrelated, "4"}} {
		exec(`INSERT INTO inspection_records(id,inspection_type_id,semester_id,week_id,department_id,student_id,class_id,
 student_no_snapshot,student_name_snapshot,class_name_snapshot,grade_snapshot,occurred_at,source,dedup_key,created_by,remark)
SELECT $1,inspection_type_id,semester_id,$2,department_id,student_id,class_id,
 student_no_snapshot,student_name_snapshot,class_name_snapshot,grade_snapshot,occurred_at+interval '1 week','MANUAL',repeat($3,64),created_by,'Synthetic recovery attendance'
FROM inspection_records WHERE id=$4`, source.id, weekID, source.key, fixture.sourceRecordID)
		exec(`INSERT INTO attendance_details(record_id,course_id,absence_hours,period_text,classroom_id)
SELECT $1,course_id,absence_hours,period_text,classroom_id FROM attendance_details WHERE record_id=$2`, source.id, fixture.sourceRecordID)
	}
	exec(`INSERT INTO department_submissions(
 id,semester_id,week_id,department_id,inspection_type_id,status,revision_no,row_version,created_by,submitted_by,reviewed_by,request_fingerprint,submitted_at,reviewed_at)
SELECT $1,semester_id,week_id,department_id,inspection_type_id,'CONFIRMED',1,2,created_by,created_by,created_by,repeat('1',64),now(),now()
FROM inspection_records WHERE id=$2`, batch, target)
	exec(`UPDATE inspection_records SET status='CONFIRMED',submission_id=$1,row_version=2 WHERE id IN ($2,$3)`, batch, target, unrelated)
	exec(`INSERT INTO department_submission_revisions(id,submission_id,revision_no,submitted_by,record_ids,records_snapshot)
SELECT $1,$2,1,r.created_by,array_agg(r.id ORDER BY r.id),jsonb_agg(jsonb_build_object('record',to_jsonb(r),'attendanceDetails',to_jsonb(d)) ORDER BY r.id)
FROM inspection_records r JOIN attendance_details d ON d.record_id=r.id WHERE r.id IN ($3,$4) GROUP BY r.created_by`, revision, batch, target, unrelated)

	generate := func(expectedRow int) (reporting.ReportDraft, error) {
		return reports.GenerateDraft(ctx, fixture.publisherID, reporting.GenerateDraftInput{
			SemesterID: fixture.semesterID, WeekID: weekID, ExpectedRowVersion: expectedRow,
		}, audit.Metadata{})
	}
	draft, err := generate(0)
	if err != nil {
		t.Fatal("generate draft for approval recovery:", err)
	}
	var published string
	if err := database.Pool.QueryRow(ctx, "SELECT id::text FROM weekly_report_versions WHERE report_id=$1 AND version_no=$2", draft.ID, draft.VersionNo).Scan(&published); err != nil {
		t.Fatal(err)
	}
	if err := management.Publish(ctx, fixture.publisherID, draft.ID, studentremoval.PublishInput{VersionID: published, RowVersion: draft.RowVersion}, audit.Metadata{
		ActorID: fixture.publisherID,
	}); err != nil {
		t.Fatal("publish draft for approval recovery:", err)
	}
	application, err := database.SubmitStudentRemoval(ctx, fixture.studentID, fixture.studentAccountID, "", uuid.NewString(), studentremoval.SubmitInput{
		RecordID: target, PublicationVersionID: published, Description: "Synthetic achievement evidence", Periods: []int{2},
	})
	if err != nil {
		t.Fatal("submit application for approval recovery:", err)
	}
	if err := management.Decide(ctx, fixture.reviewerID, draft.ID, application.ID, "approve", studentremoval.DecisionInput{
		Version: application.Version, SubmissionVersion: 1, Reason: "Synthetic verified attendance", Periods: []int{2},
	}, audit.Metadata{ActorID: fixture.reviewerID}); err != nil {
		t.Fatal("approve application for approval recovery:", err)
	}
	readState := func(wantReportVersion, wantRowVersion, wantAppVersion int, wantStatus, wantPeriods string) {
		t.Helper()
		var reportVersion, reportRow, versionCount, appVersion, submissionVersion int
		var publicVersion, status, periods string
		err := database.Pool.QueryRow(ctx, `SELECT r.current_version,r.row_version,p.report_version_id::text,
 (SELECT count(*) FROM weekly_report_versions WHERE report_id=r.id),
 a.row_version,a.submission_version,a.status,a.approved_periods::text
FROM weekly_reports r JOIN weekly_report_publications p ON p.report_id=r.id JOIN student_removal_applications a ON a.report_id=r.id
WHERE r.id=$1 AND a.id=$2`, draft.ID, application.ID).
			Scan(&reportVersion, &reportRow, &publicVersion, &versionCount, &appVersion, &submissionVersion, &status, &periods)
		if err != nil || reportVersion != wantReportVersion || reportRow != wantRowVersion ||
			versionCount != wantReportVersion || publicVersion != published || appVersion != wantAppVersion ||
			submissionVersion != 1 || status != wantStatus || periods != wantPeriods {
			t.Fatalf("recovery state report=%d/%d count=%d public=%s application=%d/%d %s %s: %v",
				reportVersion, reportRow, versionCount, publicVersion, appVersion, submissionVersion, status, periods, err)
		}
	}
	approvedVersion := application.Version + 1
	readState(1, draft.RowVersion+1, approvedVersion, studentremoval.Approved, "[2]")

	// Changing another source updates the report fingerprint but keeps the
	// approval tied to the original responsibility and submission version.
	exec("UPDATE inspection_records SET row_version=row_version+1 WHERE id=$1", unrelated)
	retained, err := generate(draft.RowVersion + 1)
	if err != nil {
		t.Fatal("regenerate with unchanged approved responsibility:", err)
	}
	readState(2, retained.RowVersion, approvedVersion, studentremoval.Approved, "[2]")

	exec("UPDATE inspection_records SET row_version=row_version+1 WHERE id=$1", target)
	exec(`CREATE FUNCTION reject_student_recovery_audit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.action='STUDENT_REMOVAL_APPROVAL_INVALIDATED' THEN RAISE EXCEPTION 'synthetic approval recovery audit failure'; END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER reject_student_recovery_audit BEFORE INSERT ON audit_logs
 FOR EACH ROW EXECUTE FUNCTION reject_student_recovery_audit()`)
	if _, err := generate(retained.RowVersion); err == nil || !strings.Contains(err.Error(), "synthetic approval recovery audit failure") {
		t.Fatalf("expected regeneration to reach the failing approval-reset audit: %v", err)
	}
	exec("DROP TRIGGER reject_student_recovery_audit ON audit_logs")
	readState(2, retained.RowVersion, approvedVersion, studentremoval.Approved, "[2]")

	recovered, err := generate(retained.RowVersion)
	if err != nil {
		t.Fatal("retry regeneration with a stale approval:", err)
	}
	readState(3, recovered.RowVersion, approvedVersion+1, studentremoval.Pending, "[]")
	var resetAudits int
	err = database.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs a
JOIN weekly_report_versions v ON (a.after_json->>'reportVersionId')=v.id::text
WHERE a.action='STUDENT_REMOVAL_APPROVAL_INVALIDATED' AND a.resource_id=$1 AND v.report_id=$2 AND v.version_no=$3`,
		application.ID, draft.ID, recovered.VersionNo).Scan(&resetAudits)
	if err != nil || resetAudits != 1 {
		t.Fatalf("successful retry did not record exactly one approval-reset audit: %d, %v", resetAudits, err)
	}
	var regeneratedVersion string
	if err := database.Pool.QueryRow(ctx, "SELECT id::text FROM weekly_report_versions WHERE report_id=$1 AND version_no=$2",
		draft.ID, recovered.VersionNo).Scan(&regeneratedVersion); err != nil {
		t.Fatal(err)
	}
	if err := management.Publish(ctx, fixture.publisherID, draft.ID, studentremoval.PublishInput{
		VersionID: regeneratedVersion, RowVersion: recovered.RowVersion,
	}, audit.Metadata{ActorID: fixture.publisherID}); err != nil {
		t.Fatal("publish recovered draft:", err)
	}
	if err := database.WithdrawStudentRemoval(ctx, fixture.studentID, fixture.studentAccountID, application.ID, approvedVersion+1); err != nil {
		t.Fatal("withdraw the returned application:", err)
	}
	reapplied, err := database.SubmitStudentRemoval(ctx, fixture.studentID, fixture.studentAccountID, application.ID, uuid.NewString(), studentremoval.SubmitInput{
		RecordID: target, Version: approvedVersion + 2, PublicationVersionID: regeneratedVersion,
		Description: "Synthetic evidence for all attendance periods", Periods: []int{1, 2},
	})
	if err != nil {
		t.Fatal("request removal of all periods under the original application:", err)
	}
	if err := management.Decide(ctx, fixture.reviewerID, draft.ID, application.ID, "approve", studentremoval.DecisionInput{
		Version: reapplied.Version, SubmissionVersion: 2, Reason: "Synthetic verified attendance for both periods", Periods: []int{1, 2},
	}, audit.Metadata{ActorID: fixture.reviewerID}); err != nil {
		t.Fatal("approve the whole attendance removal:", err)
	}
	manual, err := reports.AddReportAdjustment(ctx, fixture.publisherID, draft.ID, reporting.AddReportAdjustmentInput{
		RowVersion: recovered.RowVersion + 1, RecordID: target, Operation: "EXCLUDE", Reason: "Also exclude this report record manually",
	}, audit.Metadata{})
	if err != nil || manual.AdjustmentID == "" {
		t.Fatalf("stage overlapping manual exclusion and whole student removal: %+v, %v", manual, err)
	}
	list, err := reports.AddReportCorrection(ctx, fixture.reviewerID, draft.ID, reporting.AddReportCorrectionInput{
		RowVersion: recovered.RowVersion + 1, RequestID: uuid.NewString(), PoolAction: "list",
	}, audit.Metadata{})
	items := map[string]string{}
	for _, item := range list.Items {
		items[item.ID] = item.Source
	}
	if err != nil || len(list.Items) != 2 || items[application.ID] != "application" || items[manual.AdjustmentID] != "manual" {
		t.Fatalf("the shared pool must hold both the whole approval and overlapping manual exclusion: %+v, %v", list, err)
	}
	synced, err := reports.AddReportCorrection(ctx, fixture.reviewerID, draft.ID, reporting.AddReportCorrectionInput{
		RowVersion: recovered.RowVersion + 1, RequestID: uuid.NewString(), PoolAction: "sync", PoolToken: list.PoolToken,
	}, audit.Metadata{})
	if err != nil {
		t.Fatal("sync the whole student removal:", err)
	}
	if _, err := reports.AddReportAdjustment(ctx, fixture.reviewerID, draft.ID, reporting.AddReportAdjustmentInput{
		RowVersion: synced.Report.RowVersion, RecordID: target, Operation: "INCLUDE", Reason: "Attempt to include a student removal",
	}, audit.Metadata{}); !errors.Is(err, reporting.ErrInvalidReportAdjustment) {
		t.Fatalf("manual INCLUDE unexpectedly restored a student removal: %v", err)
	}
	var currentVersion int
	var recordPresent, adjustmentPresent bool
	err = database.Pool.QueryRow(ctx, `SELECT r.current_version,
 EXISTS(SELECT 1 FROM weekly_report_version_records WHERE report_version_id=v.id AND inspection_record_id=$2),
 EXISTS(SELECT 1 FROM weekly_report_version_adjustments WHERE report_id=r.id AND inspection_record_id=$2)
FROM weekly_reports r JOIN weekly_report_versions v ON v.report_id=r.id AND v.version_no=r.current_version
WHERE r.id=$1`, draft.ID, target).Scan(&currentVersion, &recordPresent, &adjustmentPresent)
	if err != nil || currentVersion != synced.Report.VersionNo || recordPresent || adjustmentPresent {
		t.Fatalf("whole student removal state version/record/adjustment = %d/%t/%t, %v", currentVersion, recordPresent, adjustmentPresent, err)
	}
}
