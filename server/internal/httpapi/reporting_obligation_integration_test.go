package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/reporting"
	"four-check-management-system/server/internal/store"
	"four-check-management-system/server/internal/workflow"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestWeeklyObligationAndZeroReceiptHTTPPostgres(t *testing.T) {
	databaseURL := os.Getenv("REPORTING_OBLIGATION_API_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("REPORTING_OBLIGATION_API_TEST_DATABASE_URL must point to an empty disposable database")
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
	migrations, err := filepath.Glob("../../migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, migration := range migrations {
		contents, readErr := os.ReadFile(migration)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, execErr := pool.Exec(ctx, string(contents)); execErr != nil {
			t.Fatalf("migration %s: %v", filepath.Base(migration), execErr)
		}
	}
	seed, err := os.ReadFile("../store/testdata/phase_two_extension_seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(seed)); err != nil {
		t.Fatal(err)
	}

	const (
		semesterID   = "a0000000-0000-0000-0000-000000000003"
		weekID       = "a0000000-0000-0000-0000-000000000004"
		legacyWeekID = "a0000000-0000-0000-0000-000000000024"
		departmentID = "10000000-0000-0000-0000-000000000002"
		officeID     = "10000000-0000-0000-0000-000000000001"
		typeID       = "30000000-0000-0000-0000-000000000001"
		classID      = "a0000000-0000-0000-0000-000000000006"
		password     = "ReportingTestPassword123"
	)
	database := &store.Postgres{Pool: pool}
	permissionService := permission.NewService(database)
	authService := auth.NewService(database, database, []byte("reporting-obligation-http-test-jwt-secret-32-bytes"), 5*time.Minute, time.Hour)
	admin, err := authService.BootstrapAdmin(ctx, "reporting-obligation-admin", "隔离通报管理员", password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE accounts SET must_change_password=false WHERE id=$1", admin.ID); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO department_inspection_scopes(
		department_id,inspection_type_id,enabled,can_enter,can_view,can_review)
		VALUES($1,$2,true,true,true,true)
		ON CONFLICT(department_id,inspection_type_id) DO UPDATE
		SET enabled=true,can_enter=true,can_view=true,can_review=true`, departmentID, typeID)
	if err != nil {
		t.Fatal("configure synthetic department/type scope:", err)
	}

	newAccount := func(loginName, name, department string) string {
		t.Helper()
		id := uuid.NewString()
		_, insertErr := pool.Exec(ctx, `INSERT INTO accounts(
			id,login_name,name,password_hash,status,account_kind,system_role,is_super_admin,must_change_password,primary_department_id)
			SELECT $1,$2,$3,password_hash,'ACTIVE','SYSTEM','MEMBER',false,false,NULLIF($4,'')::uuid
			FROM accounts WHERE id=$5`, id, loginName, name, department, admin.ID)
		if insertErr != nil {
			t.Fatal("insert synthetic reporting actor:", insertErr)
		}
		return id
	}
	managerID := newAccount("obligation-manager", "应交范围管理员", officeID)
	submitterID := newAccount("zero-receipt-member", "零记录提交人", departmentID)
	reviewerID := newAccount("zero-receipt-reviewer", "零记录审核人", departmentID)
	reviewer2ID := newAccount("zero-receipt-reviewer-2", "零记录审核人二", departmentID)
	if _, err := pool.Exec(ctx, `UPDATE inspection_records SET
		student_id='a0000000-0000-0000-0000-000000000007',student_no_snapshot='S-FIXTURE',
		student_name_snapshot='Synthetic student',class_id=$1,class_name_snapshot='Fixture class',grade_snapshot='2026',created_by=$2
		WHERE id='a0000000-0000-0000-0000-000000000014'`, classID, submitterID); err != nil {
		t.Fatal("prepare a valid draft owned by the synthetic submitter:", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_org_roles(id,account_id,department_id,organization_role_id,start_at,template_version,default_permissions)
		VALUES($1,$2,$3,'20000000-0000-0000-0000-000000000002',now(),1,'{"version":1}'::jsonb),
		($4,$5,$6,'20000000-0000-0000-0000-000000000002',now(),1,'{"version":1}'::jsonb),
		($7,$8,$9,'20000000-0000-0000-0000-000000000002',now(),1,'{"version":1}'::jsonb),
		($10,$11,$12,'20000000-0000-0000-0000-000000000002',now(),1,'{"version":1}'::jsonb)`,
		uuid.NewString(), managerID, officeID, uuid.NewString(), reviewerID, departmentID, uuid.NewString(), reviewer2ID, departmentID,
		uuid.NewString(), submitterID, departmentID); err != nil {
		t.Fatal("assign synthetic office and department roles:", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_permission_rules(
		id,account_id,action,effect,source_type,source_department_id,inspection_type_id,operation_ranges,note,enabled,created_by)
		VALUES($1,$2,'INSPECTION_REVIEW','ALLOW','USER_RULE',$3,$4,'[]'::jsonb,'full review line',true,$5),
		($6,$7,'INSPECTION_REVIEW','ALLOW','USER_RULE',$3,$4,'[]'::jsonb,'full review line',true,$5)`,
		uuid.NewString(), reviewerID, departmentID, typeID, admin.ID, uuid.NewString(), reviewer2ID); err != nil {
		t.Fatal("grant complete department review permission:", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_permission_rules(
		id,account_id,action,effect,source_type,source_department_id,inspection_type_id,operation_ranges,note,enabled,created_by)
		VALUES($1,$2,'INSPECTION_ENTER','ALLOW','USER_RULE',$3,$4,'[]'::jsonb,'full entry line',true,$5)`,
		uuid.NewString(), submitterID, departmentID, typeID, admin.ID); err != nil {
		t.Fatal("grant synthetic submitter full entry permission:", err)
	}

	login := func(loginName string) string {
		t.Helper()
		tokens, loginErr := authService.Login(ctx, loginName, password)
		if loginErr != nil {
			t.Fatal(loginErr)
		}
		return tokens.AccessToken
	}
	managerToken := login("obligation-manager")
	adminToken := login("reporting-obligation-admin")
	submitterToken := login("zero-receipt-member")
	reviewerToken := login("zero-receipt-reviewer")
	reviewer2Token := login("zero-receipt-reviewer-2")
	reviewerAccess, err := permissionService.Effective(ctx, reviewerID)
	if err != nil || !permission.AllowsWholeScope(reviewerAccess.ForDepartment(departmentID).Permissions, permission.ActionInspectionReview, permission.Scope{
		SemesterID: semesterID, WeekID: weekID, InspectionTypeID: typeID, DepartmentID: departmentID,
	}) {
		t.Fatalf("synthetic reviewer did not receive complete review scope: %+v, err=%v", reviewerAccess, err)
	}
	contextOptions := inspection.NewContextOptionService(database, permissionService)
	reviewActor := inspection.ManualActor{ID: reviewerID, IsMember: true, PrimaryDepartmentID: departmentID, DepartmentIDs: []string{departmentID}}
	for _, optionQuery := range []inspection.ContextOptionQuery{
		{TypeCode: inspection.InspectionTypeAttendance, Purpose: "review", Kind: "semesters"},
		{TypeCode: inspection.InspectionTypeAttendance, Purpose: "review", Kind: "weeks", SemesterID: semesterID},
		{TypeCode: inspection.InspectionTypeAttendance, Purpose: "review", Kind: "departments"},
	} {
		optionPage, optionErr := contextOptions.ContextOptions(ctx, reviewActor, optionQuery)
		if optionErr != nil || optionPage.Total != 1 || len(optionPage.Items) != 1 || optionPage.InspectionTypeID != typeID {
			t.Fatalf("review-only context metadata for %s = %+v, err=%v", optionQuery.Kind, optionPage, optionErr)
		}
	}
	// Isolate the legacy in-flight receipt from the current week, where the
	// new one-time zero confirmation must remain unique.
	if _, err := pool.Exec(ctx, `INSERT INTO semester_weeks(id,semester_id,week_no,start_date,end_date)
		VALUES($1,$2,2,'2026-09-08','2026-09-14')`, legacyWeekID, semesterID); err != nil {
		t.Fatal("insert isolated legacy in-flight week:", err)
	}
	submitterAccess, err := permissionService.Effective(ctx, submitterID)
	if err != nil || !permission.AllowsWholeScope(submitterAccess.ForDepartment(departmentID).Permissions, permission.ActionInspectionEnter, permission.Scope{
		SemesterID: semesterID, WeekID: weekID, InspectionTypeID: typeID, DepartmentID: departmentID,
	}) {
		t.Fatalf("synthetic submitter did not receive complete entry scope: %+v, err=%v", submitterAccess, err)
	}
	router := NewRouter(authService, false, AdminServices{
		Permission: permissionService,
		Reporting:  reporting.NewService(database, permissionService),
		Workflow:   workflow.NewService(database, permissionService),
	})
	periodQuery := "?semesterId=" + semesterID + "&weekId=" + weekID
	optionsResponse := performJSON(router, http.MethodGet, "/api/v1/reports/obligation-options"+periodQuery, nil, managerToken)
	if optionsResponse.Code != http.StatusForbidden {
		t.Fatalf("retired obligation options = %d %s, want 403", optionsResponse.Code, optionsResponse.Body.String())
	}
	unauthorizedList := performJSON(router, http.MethodGet, "/api/v1/reports/obligations"+periodQuery, nil, submitterToken)
	if unauthorizedList.Code != http.StatusForbidden {
		t.Fatalf("ordinary member obligation list = %d %s, want 403", unauthorizedList.Code, unauthorizedList.Body.String())
	}
	initialList := performJSON(router, http.MethodGet, "/api/v1/reports/obligations"+periodQuery, nil, managerToken)
	if initialList.Code != http.StatusForbidden {
		t.Fatalf("retired obligation list = %d %s, want 403", initialList.Code, initialList.Body.String())
	}
	createInput := reporting.CreateReportObligationInput{
		SemesterID: semesterID, WeekID: weekID, DepartmentID: departmentID, InspectionTypeID: typeID,
	}
	createResponse := performJSON(router, http.MethodPost, "/api/v1/reports/obligations", createInput, managerToken)
	if createResponse.Code != http.StatusNotFound {
		t.Fatalf("retired obligation write route = %d %s, want 404", createResponse.Code, createResponse.Body.String())
	}
	legacySubmissionID := "a0000000-0000-0000-0000-000000000025"
	if _, err := pool.Exec(ctx, `INSERT INTO department_submissions(
		id,semester_id,week_id,department_id,inspection_type_id,status,revision_no,row_version,submission_kind,
		created_by,submitted_by,request_fingerprint,submitted_at)
		VALUES($1,$2,$3,$4,$5,'PENDING_REVIEW',1,1,'ZERO_RECORD',$6,$6,repeat('b',64),now())`,
		legacySubmissionID, semesterID, legacyWeekID, departmentID, typeID, submitterID); err != nil {
		t.Fatal("seed legacy pending zero receipt:", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO department_submission_revisions(
		id,submission_id,revision_no,submitted_by,record_ids,records_snapshot,submission_kind)
		VALUES('a0000000-0000-0000-0000-000000000026',$1,1,$2,'{}'::uuid[],'[]'::jsonb,'ZERO_RECORD')`, legacySubmissionID, submitterID); err != nil {
		t.Fatal("seed legacy zero receipt revision:", err)
	}
	legacyReturn := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+legacySubmissionID+"/return",
		workflow.DecisionInput{Version: 1, Reason: "保留旧在途零回执退回流程"}, reviewerToken)
	var legacyReturned workflow.Submission
	if legacyReturn.Code != http.StatusOK || json.Unmarshal(legacyReturn.Body.Bytes(), &legacyReturned) != nil ||
		legacyReturned.Kind != workflow.SubmissionKindZeroRecord || legacyReturned.Status != workflow.Returned || legacyReturned.RevisionNo != 1 {
		t.Fatalf("legacy pending zero receipt return = %d %s", legacyReturn.Code, legacyReturn.Body.String())
	}
	legacyResubmit := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+legacySubmissionID+"/resubmit", workflow.ResubmitInput{
		Version: legacyReturned.RowVersion, Kind: workflow.SubmissionKindZeroRecord, Records: []workflow.VersionedRecord{}, Explanation: "旧在途零回执原批次重提",
	}, submitterToken)
	var legacyResubmitted workflow.Submission
	if legacyResubmit.Code != http.StatusOK || json.Unmarshal(legacyResubmit.Body.Bytes(), &legacyResubmitted) != nil ||
		legacyResubmitted.ID != legacySubmissionID || legacyResubmitted.Kind != workflow.SubmissionKindZeroRecord ||
		legacyResubmitted.Status != workflow.PendingReview || legacyResubmitted.RevisionNo != 2 || len(legacyResubmitted.RecordIDs) != 0 {
		t.Fatalf("legacy returned zero receipt resubmit = %d %s", legacyResubmit.Code, legacyResubmit.Body.String())
	}
	legacyConfirm := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+legacySubmissionID+"/confirm",
		workflow.DecisionInput{Version: legacyResubmitted.RowVersion}, reviewerToken)
	var legacyConfirmed workflow.Submission
	if legacyConfirm.Code != http.StatusOK || json.Unmarshal(legacyConfirm.Body.Bytes(), &legacyConfirmed) != nil ||
		legacyConfirmed.ID != legacySubmissionID || legacyConfirmed.Kind != workflow.SubmissionKindZeroRecord || legacyConfirmed.Status != workflow.Confirmed ||
		legacyConfirmed.RevisionNo != 2 || len(legacyConfirmed.RecordIDs) != 0 || legacyConfirmed.ZeroReceiptState != "ACTIVE" {
		t.Fatalf("legacy resubmitted zero receipt confirm = %d %s", legacyConfirm.Code, legacyConfirm.Body.String())
	}

	zeroInput := workflow.SubmitInput{
		Scope: workflow.Scope{SemesterID: semesterID, WeekID: weekID, DepartmentID: departmentID, InspectionTypeID: typeID},
		Kind:  workflow.SubmissionKindZeroRecord, Records: []workflow.VersionedRecord{}, IdempotencyKey: "weekly-zero-receipt-1",
	}
	memberZero := performJSON(router, http.MethodPost, "/api/v1/department-submissions", zeroInput, submitterToken)
	if memberZero.Code != http.StatusForbidden {
		t.Fatalf("member created a new zero receipt = %d %s, want 403", memberZero.Code, memberZero.Body.String())
	}
	activeDraftZero := performJSON(router, http.MethodPost, "/api/v1/department-submissions", zeroInput, reviewerToken)
	if activeDraftZero.Code != http.StatusConflict {
		t.Fatalf("reviewer confirmed zero while an unsubmitted draft existed = %d %s, want 409", activeDraftZero.Code, activeDraftZero.Body.String())
	}
	if _, err := pool.Exec(ctx, `UPDATE inspection_records SET deleted_at=now() WHERE id='a0000000-0000-0000-0000-000000000014'`); err != nil {
		t.Fatal("temporarily remove the fixture draft for the empty-cell confirmation:", err)
	}
	zeroInput.IdempotencyKey = "weekly-zero-reviewer-one"
	secondZeroInput := zeroInput
	secondZeroInput.IdempotencyKey = "weekly-zero-reviewer-two"
	zeroResponses := make([]*httptest.ResponseRecorder, 2)
	zeroRequestGroup := sync.WaitGroup{}
	runReviewRace := func() {
		zeroRequestGroup.Add(2)
		go func() {
			defer zeroRequestGroup.Done()
			zeroResponses[0] = performJSON(router, http.MethodPost, "/api/v1/department-submissions", zeroInput, reviewerToken)
		}()
		go func() {
			defer zeroRequestGroup.Done()
			zeroResponses[1] = performJSON(router, http.MethodPost, "/api/v1/department-submissions", secondZeroInput, reviewer2Token)
		}()
		zeroRequestGroup.Wait()
	}
	zeroRequestGroup.Add(3)
	go func() {
		defer zeroRequestGroup.Done()
		zeroResponses[0] = performJSON(router, http.MethodPost, "/api/v1/department-submissions", zeroInput, reviewerToken)
	}()
	go func() {
		defer zeroRequestGroup.Done()
		zeroResponses[1] = performJSON(router, http.MethodPost, "/api/v1/department-submissions", secondZeroInput, reviewer2Token)
	}()
	var recordRestoreErr error
	go func() {
		defer zeroRequestGroup.Done()
		_, recordRestoreErr = pool.Exec(ctx, `UPDATE inspection_records SET deleted_at=NULL,status='DRAFT',submission_id=NULL,locked_by_report_id=NULL,row_version=row_version+1 WHERE id='a0000000-0000-0000-0000-000000000014'`)
	}()
	zeroRequestGroup.Wait()
	if recordRestoreErr != nil {
		t.Fatal("concurrent record restoration:", recordRestoreErr)
	}
	if zeroResponses[0].Code == http.StatusConflict && zeroResponses[1].Code == http.StatusConflict {
		if _, err := pool.Exec(ctx, `UPDATE inspection_records SET deleted_at=now() WHERE id='a0000000-0000-0000-0000-000000000014'`); err != nil {
			t.Fatal("remove restored draft after its concurrent confirmation was rejected:", err)
		}
		runReviewRace()
	}
	winner := -1
	for index, response := range zeroResponses {
		if response.Code == http.StatusCreated {
			if winner != -1 {
				t.Fatal("both reviewers created a zero receipt for the same scope")
			}
			winner = index
		} else if response.Code != http.StatusConflict {
			t.Fatalf("concurrent zero confirmation = %d %s", response.Code, response.Body.String())
		}
	}
	if winner < 0 {
		t.Fatal("neither reviewer created a zero receipt for the empty scope")
	}
	if winner == 1 {
		zeroInput = secondZeroInput
		reviewerToken = reviewer2Token
	}
	var zeroSubmission workflow.Submission
	if json.Unmarshal(zeroResponses[winner].Body.Bytes(), &zeroSubmission) != nil || zeroSubmission.Kind != workflow.SubmissionKindZeroRecord ||
		zeroSubmission.Status != workflow.Confirmed || zeroSubmission.RevisionNo != 1 || len(zeroSubmission.RecordIDs) != 0 || len(zeroSubmission.Records) != 0 {
		t.Fatalf("zero receipt confirmation = %d %s", zeroResponses[winner].Code, zeroResponses[winner].Body.String())
	}
	zeroReplay := performJSON(router, http.MethodPost, "/api/v1/department-submissions", zeroInput, reviewerToken)
	var replayedZero workflow.Submission
	if zeroReplay.Code != http.StatusCreated || json.Unmarshal(zeroReplay.Body.Bytes(), &replayedZero) != nil || replayedZero.ID != zeroSubmission.ID || replayedZero.Status != workflow.Confirmed {
		t.Fatalf("zero receipt idempotent replay = %d %s", zeroReplay.Code, zeroReplay.Body.String())
	}
	zeroInput.IdempotencyKey = "weekly-zero-receipt-2"
	duplicateZero := performJSON(router, http.MethodPost, "/api/v1/department-submissions", zeroInput, reviewerToken)
	if duplicateZero.Code != http.StatusConflict {
		t.Fatalf("second zero receipt = %d %s, want 409", duplicateZero.Code, duplicateZero.Body.String())
	}

	var zeroRevisionCount, preservedZeroRevisionCount int
	if err := pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE submission_kind='ZERO_RECORD' AND cardinality(record_ids)=0 AND records_snapshot='[]'::jsonb)
		FROM department_submission_revisions WHERE submission_id=$1`, zeroSubmission.ID).Scan(&zeroRevisionCount, &preservedZeroRevisionCount); err != nil ||
		zeroRevisionCount != 1 || preservedZeroRevisionCount != 1 {
		t.Fatalf("zero receipt revision snapshot = total %d preserved %d, %v", zeroRevisionCount, preservedZeroRevisionCount, err)
	}

	initialSummary := performJSON(router, http.MethodGet,
		"/api/v1/reports/summary?semesterId="+semesterID+"&weekId="+weekID, nil, adminToken)
	var summary reporting.Summary
	if initialSummary.Code != http.StatusOK || json.Unmarshal(initialSummary.Body.Bytes(), &summary) != nil {
		t.Fatalf("summary after zero receipt confirmation = %d %s", initialSummary.Code, initialSummary.Body.String())
	}
	assertSummary := func(wantSubmissions, wantConfirmedRecords, wantZeroConfirmed int) {
		t.Helper()
		for _, row := range summary.Rows {
			if row.DepartmentID == departmentID && row.InspectionTypeID == typeID {
				if row.SubmissionCount != wantSubmissions || row.ConfirmedRecordCount != wantConfirmedRecords ||
					row.ZeroRecordConfirmedBatchCount != wantZeroConfirmed {
					t.Fatalf("department summary after submissions = %+v", row)
				}
				return
			}
		}
		t.Fatalf("summary omitted configured department/type cell: %+v", summary.Rows)
	}
	statusPath := "/api/v1/department-submissions/zero-receipt-status?semesterId=" + semesterID + "&weekId=" + weekID + "&departmentId=" + departmentID + "&inspectionTypeId=" + typeID
	statusResponse := performJSON(router, http.MethodGet, statusPath, nil, reviewerToken)
	var receiptStatus workflow.ZeroReceiptScopeStatus
	if statusResponse.Code != http.StatusOK || json.Unmarshal(statusResponse.Body.Bytes(), &receiptStatus) != nil || !receiptStatus.HasActiveReceipt || receiptStatus.CanConfirm {
		t.Fatalf("confirmed zero receipt scope status = %d %s", statusResponse.Code, statusResponse.Body.String())
	}
	assertSummary(1, 0, 1)

	var recordVersion int
	const actualRecordID = "a0000000-0000-0000-0000-000000000014"
	if _, err := pool.Exec(ctx, `UPDATE inspection_records SET deleted_at=NULL,status='DRAFT',submission_id=NULL,locked_by_report_id=NULL,row_version=row_version+1 WHERE id=$1`, actualRecordID); err != nil {
		t.Fatal("restore the fixture draft after the confirmed zero receipt:", err)
	}
	if err := pool.QueryRow(ctx, "SELECT row_version FROM inspection_records WHERE id=$1", actualRecordID).Scan(&recordVersion); err != nil {
		t.Fatal("read synthetic record version:", err)
	}
	pausedSummary := performJSON(router, http.MethodGet, "/api/v1/reports/summary?semesterId="+semesterID+"&weekId="+weekID, nil, adminToken)
	if pausedSummary.Code != http.StatusOK || json.Unmarshal(pausedSummary.Body.Bytes(), &summary) != nil {
		t.Fatalf("summary with valid record draft = %d %s", pausedSummary.Code, pausedSummary.Body.String())
	}
	assertSummary(0, 0, 0)
	statusResponse = performJSON(router, http.MethodGet, statusPath, nil, reviewerToken)
	if statusResponse.Code != http.StatusOK || json.Unmarshal(statusResponse.Body.Bytes(), &receiptStatus) != nil || !receiptStatus.HasEffectiveRecords || receiptStatus.HasActiveReceipt || receiptStatus.CanConfirm {
		t.Fatalf("paused zero receipt scope status = %d %s", statusResponse.Code, statusResponse.Body.String())
	}
	legacyPendingZeroID := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO department_submissions(
	 id,semester_id,week_id,department_id,inspection_type_id,submission_kind,status,revision_no,row_version,created_by,submitted_by,request_fingerprint,submitted_at)
	 VALUES($1,$2,$3,$4,$5,'ZERO_RECORD','PENDING_REVIEW',1,1,$6,$6,repeat('c',64),now())`,
		legacyPendingZeroID, semesterID, weekID, departmentID, typeID, reviewerID); err != nil {
		t.Fatal("seed legacy in-flight zero receipt before actual submission:", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO department_submission_revisions(
	 id,submission_id,revision_no,submitted_by,record_ids,records_snapshot,submission_kind)
	 VALUES($1,$2,1,$3,'{}'::uuid[],'[]'::jsonb,'ZERO_RECORD')`, uuid.NewString(), legacyPendingZeroID, reviewerID); err != nil {
		t.Fatal("seed legacy in-flight zero receipt revision:", err)
	}
	legacyReturnedZeroID := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO department_submissions(
	 id,semester_id,week_id,department_id,inspection_type_id,submission_kind,status,revision_no,row_version,created_by,submitted_by,request_fingerprint,submitted_at)
	 VALUES($1,$2,$3,$4,$5,'ZERO_RECORD','PENDING_REVIEW',1,1,$6,$6,repeat('d',64),now())`,
		legacyReturnedZeroID, semesterID, weekID, departmentID, typeID, reviewerID); err != nil {
		t.Fatal("seed legacy zero receipt for returned-state regression:", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO department_submission_revisions(
	 id,submission_id,revision_no,submitted_by,record_ids,records_snapshot,submission_kind)
	 VALUES($1,$2,1,$3,'{}'::uuid[],'[]'::jsonb,'ZERO_RECORD')`, uuid.NewString(), legacyReturnedZeroID, reviewerID); err != nil {
		t.Fatal("seed returned-state zero receipt revision:", err)
	}
	legacyReturnedResponse := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+legacyReturnedZeroID+"/return",
		workflow.DecisionInput{Version: 1, Reason: "建立旧退回零回执状态"}, reviewerToken)
	var legacyReturnedReceipt workflow.Submission
	if legacyReturnedResponse.Code != http.StatusOK || json.Unmarshal(legacyReturnedResponse.Body.Bytes(), &legacyReturnedReceipt) != nil || legacyReturnedReceipt.Status != workflow.Returned {
		t.Fatalf("legacy zero receipt transition to returned = %d %s", legacyReturnedResponse.Code, legacyReturnedResponse.Body.String())
	}
	confirmLegacyWithDraft := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+legacyPendingZeroID+"/confirm",
		workflow.DecisionInput{Version: 1}, reviewerToken)
	if confirmLegacyWithDraft.Code != http.StatusConflict {
		t.Fatalf("legacy zero receipt confirmed despite an effective draft = %d %s", confirmLegacyWithDraft.Code, confirmLegacyWithDraft.Body.String())
	}
	actualInput := workflow.SubmitInput{
		Scope: zeroInput.Scope, Kind: workflow.SubmissionKindRecords,
		Records: []workflow.VersionedRecord{{ID: actualRecordID, Version: recordVersion}}, IdempotencyKey: "weekly-actual-record-after-zero",
	}
	actualSubmitResponse := performJSON(router, http.MethodPost, "/api/v1/department-submissions", actualInput, submitterToken)
	var actualSubmission workflow.Submission
	if actualSubmitResponse.Code != http.StatusCreated || json.Unmarshal(actualSubmitResponse.Body.Bytes(), &actualSubmission) != nil ||
		actualSubmission.Kind != workflow.SubmissionKindRecords || actualSubmission.Status != workflow.PendingReview || len(actualSubmission.RecordIDs) != 1 {
		t.Fatalf("actual batch after zero receipt = %d %s", actualSubmitResponse.Code, actualSubmitResponse.Body.String())
	}
	var invalidatedCount, invalidationEvents, invalidationAudits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM department_submissions WHERE id=$1 AND zero_receipt_state='INVALIDATED'
	 AND zero_receipt_invalidated_by_submission_id=$2 AND zero_receipt_invalidated_at IS NOT NULL`, zeroSubmission.ID, actualSubmission.ID).Scan(&invalidatedCount); err != nil || invalidatedCount != 1 {
		t.Fatalf("zero receipt invalidation after record submit = %d, %v", invalidatedCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM department_submissions WHERE id=$1 AND status='PENDING_REVIEW' AND zero_receipt_state='INVALIDATED'
	 AND zero_receipt_invalidated_by_submission_id=$2 AND zero_receipt_invalidated_at IS NOT NULL`, legacyPendingZeroID, actualSubmission.ID).Scan(&invalidatedCount); err != nil || invalidatedCount != 1 {
		t.Fatalf("legacy in-flight zero receipt invalidation after record submit = %d, %v", invalidatedCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM department_submissions WHERE id=$1 AND status='RETURNED' AND zero_receipt_state='INVALIDATED'
	 AND zero_receipt_invalidated_by_submission_id=$2 AND zero_receipt_invalidated_at IS NOT NULL`, legacyReturnedZeroID, actualSubmission.ID).Scan(&invalidatedCount); err != nil || invalidatedCount != 1 {
		t.Fatalf("legacy returned zero receipt invalidation after record submit = %d, %v", invalidatedCount, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM department_zero_receipt_events WHERE zero_receipt_submission_id=$1 AND triggered_by_submission_id=$2", zeroSubmission.ID, actualSubmission.ID).Scan(&invalidationEvents); err != nil || invalidationEvents != 1 {
		t.Fatalf("zero receipt invalidation event = %d, %v", invalidationEvents, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM department_zero_receipt_events WHERE zero_receipt_submission_id=$1 AND triggered_by_submission_id=$2", legacyPendingZeroID, actualSubmission.ID).Scan(&invalidationEvents); err != nil || invalidationEvents != 1 {
		t.Fatalf("legacy in-flight zero receipt invalidation event = %d, %v", invalidationEvents, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM department_zero_receipt_events WHERE zero_receipt_submission_id=$1 AND triggered_by_submission_id=$2", legacyReturnedZeroID, actualSubmission.ID).Scan(&invalidationEvents); err != nil || invalidationEvents != 1 {
		t.Fatalf("legacy returned zero receipt invalidation event = %d, %v", invalidationEvents, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_logs WHERE resource_type='zeroReceipt' AND resource_id=$1 AND action='ZERO_RECEIPT_INVALIDATED'", zeroSubmission.ID).Scan(&invalidationAudits); err != nil || invalidationAudits != 1 {
		t.Fatalf("zero receipt invalidation audit = %d, %v", invalidationAudits, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_logs WHERE resource_type='zeroReceipt' AND resource_id=$1 AND action='ZERO_RECEIPT_INVALIDATED'", legacyPendingZeroID).Scan(&invalidationAudits); err != nil || invalidationAudits != 1 {
		t.Fatalf("legacy in-flight zero receipt invalidation audit = %d, %v", invalidationAudits, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_logs WHERE resource_type='zeroReceipt' AND resource_id=$1 AND action='ZERO_RECEIPT_INVALIDATED'", legacyReturnedZeroID).Scan(&invalidationAudits); err != nil || invalidationAudits != 1 {
		t.Fatalf("legacy returned zero receipt invalidation audit = %d, %v", invalidationAudits, err)
	}
	for _, action := range []string{"return", "confirm"} {
		response := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+legacyPendingZeroID+"/"+action,
			workflow.DecisionInput{Version: 1, Reason: "记录补交后旧在途零回执不可审核"}, reviewerToken)
		if response.Code != http.StatusConflict {
			t.Fatalf("invalidated legacy zero receipt %s = %d %s, want 409", action, response.Code, response.Body.String())
		}
	}
	blockedResubmit := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+legacyPendingZeroID+"/resubmit", workflow.ResubmitInput{
		Version: 1, Kind: workflow.SubmissionKindZeroRecord, Records: []workflow.VersionedRecord{}, Explanation: "失效后不能重提",
	}, submitterToken)
	if blockedResubmit.Code != http.StatusConflict {
		t.Fatalf("invalidated legacy zero receipt resubmit = %d %s, want 409", blockedResubmit.Code, blockedResubmit.Body.String())
	}
	blockedReturnedResubmit := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+legacyReturnedZeroID+"/resubmit", workflow.ResubmitInput{
		Version: legacyReturnedReceipt.RowVersion, Kind: workflow.SubmissionKindZeroRecord, Records: []workflow.VersionedRecord{}, Explanation: "退回态失效回执不能重提",
	}, submitterToken)
	if blockedReturnedResubmit.Code != http.StatusConflict {
		t.Fatalf("invalidated returned legacy zero receipt resubmit = %d %s, want 409", blockedReturnedResubmit.Code, blockedReturnedResubmit.Body.String())
	}
	returnedResponse := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+actualSubmission.ID+"/return",
		workflow.DecisionInput{Version: actualSubmission.RowVersion, Reason: "兼容旧在途批次退回"}, reviewerToken)
	var returnedSubmission workflow.Submission
	if returnedResponse.Code != http.StatusOK || json.Unmarshal(returnedResponse.Body.Bytes(), &returnedSubmission) != nil || returnedSubmission.Status != workflow.Returned {
		t.Fatalf("legacy in-flight batch return = %d %s", returnedResponse.Code, returnedResponse.Body.String())
	}
	var returnedRecordVersion int
	if err := pool.QueryRow(ctx, "SELECT row_version FROM inspection_records WHERE id=$1", actualRecordID).Scan(&returnedRecordVersion); err != nil {
		t.Fatal("read returned record version:", err)
	}
	resubmitResponse := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+actualSubmission.ID+"/resubmit", workflow.ResubmitInput{
		Version: returnedSubmission.RowVersion,
		Records: []workflow.VersionedRecord{{ID: actualRecordID, Version: returnedRecordVersion}}, Explanation: "兼容旧在途批次按原批次重提",
	}, submitterToken)
	var resubmittedActual workflow.Submission
	if resubmitResponse.Code != http.StatusOK || json.Unmarshal(resubmitResponse.Body.Bytes(), &resubmittedActual) != nil ||
		resubmittedActual.ID != actualSubmission.ID || resubmittedActual.RevisionNo != 2 || resubmittedActual.Status != workflow.PendingReview {
		t.Fatalf("legacy in-flight batch resubmit = %d %s", resubmitResponse.Code, resubmitResponse.Body.String())
	}
	confirmActual := performJSON(router, http.MethodPost, "/api/v1/department-submissions/"+actualSubmission.ID+"/confirm",
		workflow.DecisionInput{Version: resubmittedActual.RowVersion}, reviewerToken)
	var confirmedActual workflow.Submission
	if confirmActual.Code != http.StatusOK || json.Unmarshal(confirmActual.Body.Bytes(), &confirmedActual) != nil || confirmedActual.Status != workflow.Confirmed {
		t.Fatalf("actual batch confirmation after zero receipt = %d %s", confirmActual.Code, confirmActual.Body.String())
	}
	var stillInvalidated int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM department_submissions WHERE id=$1 AND zero_receipt_state='INVALIDATED'", zeroSubmission.ID).Scan(&stillInvalidated); err != nil || stillInvalidated != 1 {
		t.Fatalf("actual record review restored invalidated zero receipt: %d %v", stillInvalidated, err)
	}
	updatedSummary := performJSON(router, http.MethodGet,
		"/api/v1/reports/summary?semesterId="+semesterID+"&weekId="+weekID, nil, adminToken)
	if updatedSummary.Code != http.StatusOK || json.Unmarshal(updatedSummary.Body.Bytes(), &summary) != nil {
		t.Fatalf("summary after actual batch = %d %s", updatedSummary.Code, updatedSummary.Body.String())
	}
	assertSummary(1, 1, 0)
	memberBatches := performJSON(router, http.MethodGet,
		"/api/v1/department-submissions?semesterId="+semesterID+"&weekId="+weekID+"&page=1&pageSize=20", nil, submitterToken)
	var batchPage workflow.Page
	if memberBatches.Code != http.StatusOK || json.Unmarshal(memberBatches.Body.Bytes(), &batchPage) != nil || batchPage.Total != 1 || len(batchPage.Items) != 1 {
		t.Fatalf("member batch history after actual append = %d %s", memberBatches.Code, memberBatches.Body.String())
	}
	if batchPage.Items[0].ID != actualSubmission.ID || batchPage.Items[0].Kind != workflow.SubmissionKindRecords || len(batchPage.Items[0].RecordIDs) != 1 {
		t.Fatalf("member history contains another actor's zero receipt: %+v", batchPage.Items)
	}
	reviewerBatches := performJSON(router, http.MethodGet,
		"/api/v1/department-submissions?semesterId="+semesterID+"&weekId="+weekID+"&departmentId="+departmentID+"&page=1&pageSize=20", nil, reviewerToken)
	if reviewerBatches.Code != http.StatusOK || json.Unmarshal(reviewerBatches.Body.Bytes(), &batchPage) != nil || batchPage.Total != 4 || len(batchPage.Items) != 4 {
		t.Fatalf("reviewer department history after actual append = %d %s", reviewerBatches.Code, reviewerBatches.Body.String())
	}
	historyIDs := map[string]bool{}
	for _, item := range batchPage.Items {
		historyIDs[item.ID] = true
		if (item.ID == legacyPendingZeroID || item.ID == legacyReturnedZeroID || item.ID == zeroSubmission.ID) && item.ZeroReceiptState != "INVALIDATED" {
			t.Fatalf("reviewer history omitted invalidated state for %s: %+v", item.ID, item)
		}
	}
	if !historyIDs[zeroSubmission.ID] || !historyIDs[legacyPendingZeroID] || !historyIDs[legacyReturnedZeroID] || !historyIDs[actualSubmission.ID] {
		t.Fatalf("reviewer history missing zero receipt lifecycle entry: %+v", batchPage.Items)
	}
	seenZero, seenRecords := false, false
	for _, item := range batchPage.Items {
		seenZero = seenZero || (item.ID == zeroSubmission.ID && item.Kind == workflow.SubmissionKindZeroRecord && len(item.RecordIDs) == 0)
		seenRecords = seenRecords || (item.ID == actualSubmission.ID && item.Kind == workflow.SubmissionKindRecords && len(item.RecordIDs) == 1)
	}
	if !seenZero || !seenRecords {
		t.Fatalf("appended actual batch replaced or obscured the zero receipt: %+v", batchPage.Items)
	}
	var zeroAuditCount, actualAuditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE resource_id=$1 AND action IN
		('DEPARTMENT_SUBMITTED','DEPARTMENT_CONFIRMED')`, zeroSubmission.ID).Scan(&zeroAuditCount); err != nil || zeroAuditCount != 2 {
		t.Fatalf("zero receipt direct confirmation audit count = %d, %v", zeroAuditCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE resource_id=$1 AND action IN ('DEPARTMENT_SUBMITTED','DEPARTMENT_CONFIRMED')`, actualSubmission.ID).Scan(&actualAuditCount); err != nil || actualAuditCount != 2 {
		t.Fatalf("actual batch submit/confirm audit count = %d, %v", actualAuditCount, err)
	}
	var reactivationTypeID string
	if err := pool.QueryRow(ctx, `SELECT scope.inspection_type_id::text FROM department_inspection_scopes scope
	 JOIN inspection_types type ON type.id=scope.inspection_type_id
	 WHERE scope.department_id=$1 AND scope.enabled AND scope.can_review AND scope.inspection_type_id<>$2 AND type.enabled AND type.participates_in_report
	 ORDER BY type.sort_order LIMIT 1`, departmentID, typeID).Scan(&reactivationTypeID); err != nil {
		t.Fatal("find another synthetic check type for reactivation:", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_permission_rules(id,account_id,action,effect,source_type,inspection_type_id,source_department_id,starts_at,note,enabled,created_by)
	 VALUES($1,$2,'INSPECTION_REVIEW','ALLOW','USER_RULE',$3,$4,now()-interval '1 minute','isolated reactivation test',true,$5),
	 ($6,$7,'INSPECTION_REVIEW','ALLOW','USER_RULE',$3,$4,now()-interval '1 minute','isolated reactivation test',true,$5)`, uuid.NewString(), reviewerID, reactivationTypeID, departmentID, admin.ID, uuid.NewString(), reviewer2ID); err != nil {
		t.Fatal("grant isolated full review scope:", err)
	}
	triggerSubmissionID, invalidatedReceiptID := uuid.NewString(), uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO department_submissions(
	 id,semester_id,week_id,department_id,inspection_type_id,submission_kind,status,revision_no,row_version,created_by,submitted_by,request_fingerprint,submitted_at)
	 VALUES($1,$2,$3,$4,$5,'RECORDS','PENDING_REVIEW',1,1,$6,$6,repeat('0',64),now())`, triggerSubmissionID, semesterID, weekID, departmentID, reactivationTypeID, reviewerID); err != nil {
		t.Fatal("seed isolated record submission:", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO department_submissions(
	 id,semester_id,week_id,department_id,inspection_type_id,submission_kind,status,revision_no,row_version,created_by,submitted_by,reviewed_by,request_fingerprint,submitted_at,reviewed_at,
	 zero_receipt_state,zero_receipt_invalidated_at,zero_receipt_invalidated_by_submission_id)
	 VALUES($1,$2,$3,$4,$5,'ZERO_RECORD','CONFIRMED',1,1,$6,$6,$6,repeat('1',64),now(),now(),'INVALIDATED',now(),$7)`, invalidatedReceiptID, semesterID, weekID, departmentID, reactivationTypeID, reviewerID, triggerSubmissionID); err != nil {
		t.Fatal("seed isolated invalidated zero receipt:", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO department_zero_receipt_events(id,zero_receipt_submission_id,event_type,reason,triggered_by_submission_id,actor_id)
	 VALUES($1,$2,'INVALIDATED','RECORDS_SUBMITTED',$3,$4)`, uuid.NewString(), invalidatedReceiptID, triggerSubmissionID, reviewerID); err != nil {
		t.Fatal("seed isolated zero receipt event:", err)
	}
	reactivationScope := zeroInput.Scope
	reactivationScope.InspectionTypeID = reactivationTypeID
	reactivationPath := "/api/v1/department-submissions/zero-receipt-status?semesterId=" + semesterID + "&weekId=" + weekID + "&departmentId=" + departmentID + "&inspectionTypeId=" + reactivationTypeID
	reactivationStatusResponse := performJSON(router, http.MethodGet, reactivationPath, nil, reviewerToken)
	if reactivationStatusResponse.Code != http.StatusOK || json.Unmarshal(reactivationStatusResponse.Body.Bytes(), &receiptStatus) != nil || receiptStatus.HasEffectiveRecords || !receiptStatus.HasInvalidatedReceipt || !receiptStatus.CanConfirm {
		t.Fatalf("status for cleared invalidated cell = %d %s", reactivationStatusResponse.Code, reactivationStatusResponse.Body.String())
	}
	newZeroResponse := performJSON(router, http.MethodPost, "/api/v1/department-submissions", workflow.SubmitInput{
		Scope: reactivationScope, Kind: workflow.SubmissionKindZeroRecord, Records: []workflow.VersionedRecord{}, IdempotencyKey: "weekly-zero-after-clear",
	}, reviewerToken)
	var newZero workflow.Submission
	if newZeroResponse.Code != http.StatusCreated || json.Unmarshal(newZeroResponse.Body.Bytes(), &newZero) != nil || newZero.ID == invalidatedReceiptID || newZero.Status != workflow.Confirmed {
		t.Fatalf("new zero receipt after cleared invalidated history = %d %s", newZeroResponse.Code, newZeroResponse.Body.String())
	}

	removeResponse := performJSON(router, http.MethodDelete, "/api/v1/reports/obligations/retired",
		map[string]int{"version": 1}, managerToken)
	if removeResponse.Code != http.StatusNotFound {
		t.Fatalf("retired obligation removal route = %d %s, want 404", removeResponse.Code, removeResponse.Body.String())
	}
	removedCellZero := performJSON(router, http.MethodPost, "/api/v1/department-submissions", workflow.SubmitInput{
		Scope: zeroInput.Scope, Kind: workflow.SubmissionKindZeroRecord, Records: []workflow.VersionedRecord{}, IdempotencyKey: "weekly-zero-after-removal",
	}, submitterToken)
	if removedCellZero.Code != http.StatusForbidden {
		t.Fatalf("member created a zero receipt = %d %s, want 403", removedCellZero.Code, removedCellZero.Body.String())
	}
}
