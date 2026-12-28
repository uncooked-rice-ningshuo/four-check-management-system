package store

import (
	"encoding/json"
	"errors"
	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/mobile"
	"four-check-management-system/server/internal/organization"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/workflow"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestMobileBusiness(t *testing.T) {
	db, ctx, s := mobileFixture(t)
	pool := db.Pool
	_, err := pool.Exec(ctx, `UPDATE accounts SET is_super_admin=true,system_role='SUPER_ADMIN' WHERE login_name='extension-fixture';
 UPDATE students SET dormitory_id='a0000000-0000-0000-0000-000000000012';
 UPDATE semester_weeks SET attendance_penalty_multiplier=1;
 INSERT INTO department_inspection_scopes(department_id,inspection_type_id,enabled,can_enter,can_review) SELECT '10000000-0000-0000-0000-000000000002',id,true,true,true FROM inspection_types ON CONFLICT(department_id,inspection_type_id) DO UPDATE SET enabled=true,can_enter=true,can_review=true;`)
	if err != nil {
		t.Fatal(err)
	}
	perms := permission.NewService(db)
	records := inspection.NewRecordService(db, perms)
	svc := workflow.NewService(db, perms)
	actor := inspection.ManualActor{ID: s.ActorID, IsSuperAdmin: true, MobileOnly: true}
	reviewer := workflow.Actor{ID: s.ActorID, IsSuperAdmin: true}
	member := reviewer
	member.MobileOnly = true
	list, err := db.MobileTypes(ctx)
	if err != nil || len(list) != 8 {
		t.Fatal("type count", len(list), err)
	}
	types := map[string]string{}
	for _, v := range list {
		types[v.Code] = v.ID
	}
	makeInput := func(code string, extra map[string]any) inspection.InspectionInput {
		fields := map[string]any{"date": "2026-09-03", "remark": "Synthetic private text"}
		switch code {
		case inspection.InspectionTypeAttendance:
			// 到课率 keeps the period and hour columns; the clock time is no longer collected.
			fields["studentId"] = rf("07")
			fields["classId"] = rf("06")
			fields["courseId"] = rf("13")
			fields["classroomId"] = rf("09")
			fields["period"] = "1-2"
			fields["absenceHours"] = 2
		case inspection.InspectionTypeUnattended:
			// 无机课堂 requires its course section for the weekly student/section identity.
			fields["studentId"] = rf("07")
			fields["classId"] = rf("06")
			fields["courseId"] = rf("13")
			fields["classroomId"] = rf("09")
			fields["period"] = "1-2"
		case inspection.InspectionTypeEveningSelfStudy:
			fields["studentId"] = rf("07")
			fields["classId"] = rf("06")
			fields["classroomId"] = rf("09")
		case inspection.InspectionTypeMorning:
			fields["studentId"] = rf("07")
			fields["classId"] = rf("06")
		case inspection.InspectionTypeLateReturn:
			fields["studentId"] = rf("07")
			fields["classId"] = rf("06")
			fields["dormitoryId"] = rf("12")
		default:
			fields["result"] = "QUALIFIED"
			fields["responsibleClassIds"] = []string{rf("06")}
			fields["responsibleStudentIds"] = []string{rf("07")}
			if code == inspection.InspectionTypeDormitoryHygiene {
				fields["dormitoryId"] = rf("12")
			} else if code == inspection.InspectionTypeClassroomHygiene {
				fields["classroomId"] = rf("09")
			} else {
				fields["responsibleDormitoryIds"] = []string{rf("12")}
			}
		}
		for k, v := range extra {
			fields[k] = v
		}
		raw, _ := json.Marshal(fields)
		return inspection.InspectionInput{SemesterID: rf("03"), WeekID: rf("04"), InspectionTypeID: types[code], DepartmentID: "10000000-0000-0000-0000-000000000002", Details: raw}
	}

	for _, item := range list {
		t.Run(item.Code, func(t *testing.T) {
			input := makeInput(item.Code, nil)
			scope := workflow.Scope{SemesterID: input.SemesterID, WeekID: input.WeekID, DepartmentID: input.DepartmentID, InspectionTypeID: item.ID}
			input.DepartmentID = ""
			input.AttributionMode = inspection.AttributionModeAdministrator
			encode := func(v any) json.RawMessage {
				b, e := json.Marshal(v)
				if e != nil {
					t.Fatal(e)
				}
				return b
			}
			req := mobile.Request{OperationKey: uuid.NewString(), Operation: "CREATE", Payload: encode(map[string]any{"record": input})}
			if _, e := db.MobileWrite(ctx, s, req, audit.Metadata{}); !errors.Is(e, mobile.ErrClosed) {
				t.Fatal("closed", e)
			}
			if _, e := pool.Exec(ctx, "UPDATE mobile_write_gates SET enabled=true WHERE inspection_type_id=$1", item.ID); e != nil {
				t.Fatal(e)
			}
			q := inspection.ContextOptionQuery{TypeCode: item.Code, Purpose: "entry", Kind: "semesters"}
			if page, e := inspection.NewContextOptionService(db, perms).ContextOptions(ctx, actor, q); e != nil || page.Total < 1 {
				t.Fatal("options", e)
			}
			write := func(req mobile.Request) (string, int) {
				t.Helper()
				first, e := db.MobileWrite(ctx, s, req, audit.Metadata{})
				if e != nil || first.Outcome != "APPLIED" || first.ResourceID == "" || first.RowVersion < 1 {
					t.Fatal(req.Operation, e)
				}
				second, e := db.MobileWrite(ctx, s, req, audit.Metadata{})
				if e != nil || first != second {
					t.Fatal("retry", e)
				}
				if third, e := db.ResolveMobileOperation(ctx, s, req); e != nil || third != first {
					t.Fatal("resolve", e)
				}
				var id string
				var version int
				if e := pool.QueryRow(ctx, "SELECT resource_id,row_version FROM mobile_operations WHERE actor_id=$1 AND operation_key=$2", s.ActorID, req.OperationKey).Scan(&id, &version); e != nil {
					t.Fatal(e)
				}
				return id, version
			}
			if item.Code == inspection.InspectionTypeDormitoryHygiene || item.Code == inspection.InspectionTypePublicDormitoryHygiene {
				if _, e := pool.Exec(ctx, "UPDATE students SET dormitory_id=NULL WHERE id=$1", rf("07")); e != nil {
					t.Fatal(e)
				}
				if _, e := db.MobileWrite(ctx, s, req, audit.Metadata{}); e == nil {
					t.Fatal("accepted unrelated dormitory")
				}
				if _, e := pool.Exec(ctx, "UPDATE students SET dormitory_id=$1 WHERE id=$2", rf("12"), rf("07")); e != nil {
					t.Fatal(e)
				}
			}
			id, v := write(req)
			if rec, e := records.Detail(ctx, actor, id); e != nil {
				t.Fatal(e)
			} else if len(rec.ResponsibleStudents) > 0 {
				var name string
				if e = pool.QueryRow(ctx, "SELECT student_name_snapshot FROM inspection_responsibility_students WHERE record_id=$1", id).Scan(&name); e != nil || name != rec.ResponsibleStudents[0].Label {
					t.Fatal("unmasked student", e)
				}
			}
			foreign := actor
			foreign.ID = uuid.NewString()
			if _, e := records.Detail(ctx, foreign, id); !errors.Is(e, inspection.ErrRecordNotFound) {
				t.Fatal("owner", e)
			}
			edit := func(version int) int {
				t.Helper()
				_, next := write(mobile.Request{OperationKey: uuid.NewString(), Operation: "UPDATE", TargetID: id, Payload: encode(inspection.InspectionEdit{Version: version, Reason: "fixture", Record: input})})
				return next
			}
			v = edit(v)
			f := inspection.InspectionFilter{IDs: id, SemesterID: input.SemesterID, WeekID: input.WeekID, InspectionTypeID: item.ID, DepartmentID: scope.DepartmentID, SubmissionCandidatesOnly: true}
			if page, e := records.List(ctx, actor, f); e != nil || page.Total != 1 {
				t.Fatal("candidates", page.Total, e)
			}
			batch, version := write(mobile.Request{OperationKey: uuid.NewString(), Operation: "SUBMIT", Payload: encode(map[string]any{"scope": scope, "records": []workflow.VersionedRecord{{ID: id, Version: v}}})})
			if page, e := svc.List(ctx, member, workflow.ListQuery{InspectionTypeID: item.ID}); e != nil || page.Total != 1 {
				t.Fatal("batch list", page.Total, e)
			}
			if _, e := svc.Detail(ctx, member, batch); e != nil {
				t.Fatal("detail", e)
			}
			returned, e := svc.Decide(ctx, reviewer, batch, workflow.Return, workflow.DecisionInput{Version: version, Reason: "fixture"}, audit.Metadata{})
			if e != nil {
				t.Fatal("return", e)
			}
			rec, e := records.Detail(ctx, actor, id)
			if e != nil || rec.Status != "RETURNED" {
				t.Fatal("returned detail", e)
			}
			v = edit(rec.RowVersion)
			retry := mobile.Request{OperationKey: uuid.NewString(), Operation: "RESUBMIT", TargetID: batch, Payload: encode(map[string]any{"version": returned.RowVersion, "records": []workflow.VersionedRecord{{ID: id, Version: v}}})}
			toggle := func(enabled bool) {
				t.Helper()
				if _, e := pool.Exec(ctx, "UPDATE department_inspection_scopes SET can_enter=$1 WHERE department_id=$2 AND inspection_type_id=$3", enabled, scope.DepartmentID, item.ID); e != nil {
					t.Fatal(e)
				}
			}
			toggle(false)
			if _, e := db.MobileWrite(ctx, s, retry, audit.Metadata{}); !errors.Is(e, workflow.ErrSubmissionScope) {
				t.Fatal("closed destination", e)
			}
			toggle(true)
			resubmitted, _ := write(retry)
			if batch != resubmitted {
				t.Fatal("changed batch")
			}
			detail, e := svc.Detail(ctx, member, batch)
			if item.Code == inspection.InspectionTypePublicDormitoryHygiene && (len(detail.Records) != 1 || detail.Records[0].ObjectName == "") {
				t.Fatal("missing responsibility dormitory", e)
			}
			if e != nil || detail.RevisionNo != 2 || detail.Status != workflow.PendingReview {
				t.Fatal("revision", e)
			}
		})
	}
}

// A member can submit a draft via a secondary department without gaining
// general read permission or seeing references in a write receipt.
func TestMobileSecondaryDepartment(t *testing.T) { testMobileMemberRouting(t, false) }
func TestMobileCrossDepartment(t *testing.T)     { testMobileMemberRouting(t, true) }
func testMobileMemberRouting(t *testing.T, cross bool) {
	db, ctx, s := mobileFixture(t)
	const dept = "10000000-0000-0000-0000-000000000002"
	const typ = "30000000-0000-0000-0000-000000000001"
	primary := uuid.NewString()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := db.Pool.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec("INSERT INTO departments(id,code,name) VALUES($1,'FIXTURE_PRIMARY','虚构主部门')", primary)
	exec("UPDATE accounts SET primary_department_id=$1 WHERE id=$2", primary, s.ActorID)
	exec("UPDATE semester_weeks SET attendance_penalty_multiplier=1")
	exec("UPDATE mobile_write_gates SET enabled=true")
	exec(`INSERT INTO department_inspection_scopes(department_id,inspection_type_id,enabled,can_enter) VALUES($1,$2,true,true) ON CONFLICT(department_id,inspection_type_id) DO UPDATE SET enabled=true,can_enter=true`, dept, typ)
	encode := func(v any) json.RawMessage {
		t.Helper()
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	destination := dept
	if cross {
		destination = primary
		exec("INSERT INTO department_inspection_scopes(department_id,inspection_type_id,enabled,can_enter) VALUES($1,$2,true,true)", destination, typ)
	}
	for _, id := range []string{primary, dept} {
		defaults, e := db.GetDepartmentDefaults(ctx, id)
		if e != nil {
			t.Fatal(e)
		}
		defaults.Version = 1
		defaults.InspectionRoles = []organization.InspectionRoleDefaults{{InspectionTypeID: typ, RoleCode: "TEACHER", CanEnter: true}}
		exec(`INSERT INTO user_org_roles(id,account_id,department_id,organization_role_id,start_at,template_version,default_permissions)
  SELECT $1,$2,$3,id,now()-interval '1 day',1,$4 FROM organization_roles WHERE code='TEACHER'`, uuid.NewString(), s.ActorID, id, encode(defaults))
	}
	actor := inspection.ManualActor{ID: s.ActorID, MobileOnly: true, IsMember: true, PrimaryDepartmentID: primary, DepartmentIDs: []string{primary, dept}}
	perms := permission.NewService(db)
	records := inspection.NewRecordService(db, perms)
	for _, purpose := range []string{"entry", "submit"} {
		q := inspection.ContextOptionQuery{TypeCode: inspection.InspectionTypeAttendance, Purpose: purpose, Kind: "semesters"}
		if page, e := inspection.NewContextOptionService(db, perms).ContextOptions(ctx, actor, q); e != nil || page.Total < 1 {
			t.Fatal("secondary calendar", purpose, page.Total, e)
		}
	}
	input := inspection.InspectionInput{SemesterID: rf("03"), WeekID: rf("04"), InspectionTypeID: typ, DepartmentID: dept, Details: encode(map[string]any{"studentId": rf("07"), "classId": rf("06"), "courseId": rf("13"), "classroomId": rf("09"), "date": "2026-09-03", "period": "1-2", "absenceHours": 2})}
	req := mobile.Request{OperationKey: uuid.NewString(), Operation: "CREATE", Payload: encode(map[string]any{"record": input})}
	receipt, e := db.MobileWrite(ctx, s, req, audit.Metadata{})
	if e != nil || receipt.Outcome != "APPLIED" || receipt.ResourceID != "" {
		t.Fatal("minimal receipt", e)
	}
	f := inspection.InspectionFilter{SemesterID: input.SemesterID, WeekID: input.WeekID, InspectionTypeID: typ, DepartmentID: destination, SubmissionCandidatesOnly: true}
	page, e := records.List(ctx, actor, f)
	if e != nil || page.Total != 1 {
		t.Fatal("candidate", e, page.Total)
	}
	row := page.Items[0]
	if !row.CanEdit || row.DepartmentID != dept {
		t.Fatal("wrong edit capability for source department")
	}
	// A legacy import's technical creator differs from the actual importer.
	other := uuid.NewString()
	exec(`INSERT INTO accounts(id,login_name,name,password_hash,status,system_role,account_kind) VALUES($1,'service-fixture','测试服务','unused','ACTIVE','MEMBER','SYSTEM')`, other)
	var importID string
	if e = db.Pool.QueryRow(ctx, `WITH f AS (
                  INSERT INTO files(id,bucket,object_key,original_name,size_bytes,sha256,status,retention_type,created_by)
                  VALUES(gen_random_uuid(),'isolated','routing.xlsx','routing.xlsx',1,repeat('a',64),'AVAILABLE','IMPORT_SOURCE',$1) RETURNING id),
                  template AS (INSERT INTO import_templates(id,code,name,inspection_type_id,version_no,file_id,status,created_by)
                  SELECT gen_random_uuid(),'ROUTE','routing',$2,1,id,'DRAFT',$1 FROM f RETURNING id)
                  INSERT INTO import_batches(id,inspection_type_id,semester_id,week_id,attribution_mode,original_file_id,template_id,template_version,status,total_rows,valid_rows,imported_rows,created_by)
                  SELECT gen_random_uuid(),$2,$3,$4,'ADMINISTRATOR',f.id,template.id,1,'CONFIRMED',1,1,1,$1 FROM f,template RETURNING id`, s.ActorID, typ, f.SemesterID, f.WeekID).Scan(&importID); e != nil {
		t.Fatal(e)
	}
	exec("UPDATE inspection_records SET source='EXCEL',import_batch_id=$1,created_by=$2 WHERE id=$3", importID, other, row.ID)
	if p, e := records.List(ctx, actor, f); e != nil || p.Total != 1 {
		t.Fatal("Excel candidate", e)
	}
	if p, e := records.List(ctx, inspection.ManualActor{ID: other, IsSuperAdmin: true, MobileOnly: true}, f); e != nil || p.Total != 0 {
		t.Fatal("wrong importer", e)
	}

	if _, e = records.Detail(ctx, actor, row.ID); !errors.Is(e, inspection.ErrRecordNotFound) {
		t.Fatal("ordinary read", e)
	}
	scope := workflow.Scope{SemesterID: f.SemesterID, WeekID: f.WeekID, InspectionTypeID: typ, DepartmentID: destination}
	sub := mobile.Request{OperationKey: uuid.NewString(), Operation: "SUBMIT", Payload: encode(map[string]any{"scope": scope, "records": []workflow.VersionedRecord{{ID: row.ID, Version: row.RowVersion}}})}
	r, e := db.MobileWrite(ctx, s, sub, audit.Metadata{})
	if e != nil || r.Outcome != "APPLIED" || r.ResourceID == "" {
		t.Fatal("secondary submit", e)
	}
	service := workflow.NewService(db, perms)
	batchActor := workflow.Actor{ID: s.ActorID, MobileOnly: true}
	if _, e := service.Detail(ctx, batchActor, r.ResourceID); e != nil {
		t.Fatal("Excel batch", e)
	}
	restricted := workflow.ViewAccess{ActorID: s.ActorID, MobileOnly: true, IsMember: true, MemberDepartmentIDs: []string{uuid.NewString()}, Permissions: []permission.EffectivePermission{{Action: permission.ActionInspectionView, Effect: permission.EffectAllow}}}
	if list, err := db.ListDepartmentBatches(ctx, restricted, workflow.ListQuery{Page: 1, PageSize: 20}); err != nil || list.Total != 0 {
		t.Fatalf("out-of-scope batch list: %d %v", list.Total, err)
	}
	if _, err := db.GetDepartmentBatch(ctx, restricted, r.ResourceID); !errors.Is(err, workflow.ErrSubmissionMissing) {
		t.Fatalf("out-of-scope batch: %v", err)
	}
	returned, e := service.Decide(ctx, workflow.Actor{ID: other, IsSuperAdmin: true}, r.ResourceID, workflow.Return, workflow.DecisionInput{Version: r.RowVersion, Reason: "核对"}, audit.Metadata{})
	if e != nil {
		t.Fatal(e)
	}
	detail, e := service.Detail(ctx, batchActor, r.ResourceID)
	if e != nil || len(detail.Records) != 1 || !detail.Records[0].CanEdit {
		t.Fatal("returned Excel", e)
	}
	edit, e := records.MobileEditOptions(ctx, actor, row.ID)
	if e != nil || !edit.CanEdit || edit.DepartmentID != dept {
		t.Fatal("prepare edit", e)
	}
	change := mobile.Request{OperationKey: uuid.NewString(), Operation: "UPDATE", TargetID: row.ID, Payload: encode(inspection.InspectionEdit{Version: edit.RowVersion, Reason: "复核", Record: input})}
	if applied, e := db.MobileWrite(ctx, s, change, audit.Metadata{}); e != nil || applied.ResourceID != "" {
		t.Fatal("returned edit", e)
	}
	detail, e = service.Detail(ctx, batchActor, r.ResourceID)
	if e != nil {
		t.Fatal(e)
	}
	retry := mobile.Request{OperationKey: uuid.NewString(), Operation: "RESUBMIT", TargetID: r.ResourceID, Payload: encode(map[string]any{"version": returned.RowVersion, "records": []workflow.VersionedRecord{{ID: row.ID, Version: detail.Records[0].RowVersion}}})}
	if next, e := db.MobileWrite(ctx, s, retry, audit.Metadata{}); e != nil || next.RevisionNo != 2 {
		t.Fatal("Excel resubmit", e)
	}
}

func TestMobileLegacyReadOnly(t *testing.T) {
	for _, d := range []inspection.InspectionDetails{
		&inspection.AttendanceDetails{CourseAbsenceDetails: inspection.CourseAbsenceDetails{Time: "08:00:00"}},
		&inspection.DormitoryHygieneDetails{HygieneDetails: inspection.HygieneDetails{ResponsibleStudentIDs: []string{rf("07")}, ResponsibleClassIDs: []string{rf("06")}, ReasonCode: "legacy"}},
		&inspection.ClassroomHygieneDetails{HygieneDetails: inspection.HygieneDetails{ResponsibleStudentIDs: []string{rf("07")}, ResponsibleClassIDs: []string{rf("06")}}, AreaID: rf("10")},
		&inspection.PublicDormitoryHygieneDetails{HygieneDetails: inspection.HygieneDetails{ResponsibleStudentIDs: []string{rf("07")}, ResponsibleClassIDs: []string{rf("06")}, Round: "2"}, ResponsibleDormitoryIDs: []string{rf("12")}},
	} {
		if mobileEditableDetails(d) {
			t.Fatalf("editing would discard legacy data for %T", d)
		}
	}
}

// TestMobileBatchBounds exercises the actual batch transaction at its limit,
// including a stale last row after the preceding records have been locked.
func TestMobileBatchBounds(t *testing.T) {
	db, ctx, s := mobileFixture(t)
	_, e := db.Pool.Exec(ctx, `UPDATE accounts SET is_super_admin=true,system_role='SUPER_ADMIN' WHERE login_name='extension-fixture';
 UPDATE mobile_write_gates SET enabled=true;
 UPDATE department_inspection_scopes SET enabled=true,can_enter=true WHERE department_id='10000000-0000-0000-0000-000000000002';
 WITH extra AS (
 INSERT INTO inspection_records(id,inspection_type_id,semester_id,week_id,department_id,occurred_at,source,dedup_key,created_by)
 SELECT gen_random_uuid(),inspection_type_id,semester_id,week_id,department_id,occurred_at+n*interval '1 minute',source,lpad(n::text,64,'0'),created_by
 FROM inspection_records CROSS JOIN generate_series(1,100) n WHERE id='a0000000-0000-0000-0000-000000000014' RETURNING id)
 INSERT INTO attendance_details(record_id,course_id,absence_hours,period_text,classroom_id)
 SELECT extra.id,course_id,absence_hours,period_text,classroom_id FROM extra CROSS JOIN attendance_details WHERE record_id='a0000000-0000-0000-0000-000000000014'`)
	if e != nil {
		t.Fatal(e)
	}
	rows, e := db.Pool.Query(ctx, "SELECT id,row_version FROM inspection_records WHERE created_by=$1 ORDER BY id", s.ActorID)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	var selected []workflow.VersionedRecord
	for rows.Next() {
		var r workflow.VersionedRecord
		if e = rows.Scan(&r.ID, &r.Version); e != nil {
			t.Fatal(e)
		}
		selected = append(selected, r)
	}
	if rows.Err() != nil || len(selected) != 101 {
		t.Fatal("bad fixture", len(selected), rows.Err())
	}
	scope := workflow.Scope{SemesterID: rf("03"), WeekID: rf("04"), InspectionTypeID: "30000000-0000-0000-0000-000000000001", DepartmentID: "10000000-0000-0000-0000-000000000002"}
	submit := func(n int) (mobile.Receipt, error) {
		t.Helper()
		b, e := json.Marshal(map[string]any{"scope": scope, "records": selected[:n]})
		if e != nil {
			t.Fatal(e)
		}
		return db.MobileWrite(ctx, s, mobile.Request{OperationKey: uuid.NewString(), Operation: "SUBMIT", Payload: b}, audit.Metadata{})
	}
	for _, n := range []int{0, 101} {
		if _, e := submit(n); !errors.Is(e, mobile.ErrInvalid) {
			t.Fatal(n, e)
		}
	}
	selected[99].Version++
	if _, e = submit(100); !errors.Is(e, workflow.ErrVersionConflict) {
		t.Fatal("stale batch", e)
	}
	selected[99].Version--
	var n int
	if e = db.Pool.QueryRow(ctx, "SELECT count(*) FROM inspection_records WHERE submission_id IS NOT NULL").Scan(&n); e != nil || n != 0 {
		t.Fatal("partial commit", n, e)
	}
	receipt, e := submit(100)
	if e != nil || receipt.ResourceID == "" {
		t.Fatal("batch at limit", e)
	}
	if _, e = db.Pool.Exec(ctx, "UPDATE mobile_write_gates SET enabled=false"); e != nil {
		t.Fatal(e)
	}
	if _, e = submit(1); !errors.Is(e, mobile.ErrClosed) {
		t.Fatal("closed gate", e)
	}
	if r, e := db.QueryMobileOperation(ctx, s, receipt.Key); e != nil || r != receipt {
		t.Fatal("receipt after gate closed", e)
	}
	svc := workflow.NewService(db, permission.NewService(db))
	batch, e := svc.Detail(ctx, workflow.Actor{ID: s.ActorID, IsSuperAdmin: true, MobileOnly: true}, receipt.ResourceID)
	if e != nil || len(batch.Records) != 100 {
		t.Fatal("history after gate closed", e)
	}
}

// Configured choices remain independent of record counts and respect an explicit roster.
func TestMobileConfiguredOptions(t *testing.T) {
	db, ctx, s := mobileFixture(t)
	_, err := db.Pool.Exec(ctx, `INSERT INTO classes(id,grade_id,name)
 SELECT 'b0000000-0000-0000-0000-000000000026',grade_id,'未录入班级' FROM classes WHERE id='a0000000-0000-0000-0000-000000000006';
 INSERT INTO semester_weeks(id,semester_id,week_no,start_date,end_date,attendance_penalty_multiplier)
 VALUES('b0000000-0000-0000-0000-000000000027','a0000000-0000-0000-0000-000000000003',10,'2026-11-03','2026-11-09',1)`)
	if err != nil {
		t.Fatal(err)
	}
	service := inspection.NewContextOptionService(db, permission.NewService(db))
	actor := inspection.ManualActor{ID: s.ActorID, IsSuperAdmin: true, MobileOnly: true}
	// A department grant without a narrower role scope must not enumerate other departments.
	const onlyDept = "10000000-0000-0000-0000-000000000002"
	view := inspection.MutationAccess{ActorID: s.ActorID, MobileOnly: true, EntryDepartmentIDs: []string{onlyDept}, Permissions: []permission.EffectivePermission{{Action: permission.ActionInspectionView, Effect: permission.EffectAllow, SourceDepartmentID: onlyDept}}}
	opts, e := db.ListContextOptions(ctx, inspection.ContextOptionQuery{TypeCode: inspection.InspectionTypeAttendance, Purpose: "view", Kind: "departments", Page: 1, PageSize: 20}, view)
	if e != nil || len(opts.Items) != 1 || opts.Items[0].ID != onlyDept {
		t.Fatalf("single department options %d: %v", len(opts.Items), e)
	}
	semesterPage, e := service.ContextOptions(ctx, actor, inspection.ContextOptionQuery{TypeCode: inspection.InspectionTypeAttendance, Purpose: "view", Kind: "semesters"})
	if e != nil || len(semesterPage.Items) == 0 {
		t.Fatalf("semester options: %v", e)
	}
	for _, item := range semesterPage.Items {
		var active bool
		if e = db.Pool.QueryRow(ctx, "SELECT (now() AT TIME ZONE 'Asia/Shanghai')::date BETWEEN start_date AND end_date FROM semesters WHERE id=$1", item.ID).Scan(&active); e != nil || active != item.CurrentSemester {
			t.Fatalf("semester eligibility %v", e)
		}
	}
	const emptyWeek = "b0000000-0000-0000-0000-000000000027"
	for _, purpose := range []string{"entry", "view", "submit"} {
		q := inspection.ContextOptionQuery{TypeCode: inspection.InspectionTypeAttendance, Purpose: purpose, Kind: "weeks", SemesterID: rf("03")}
		page, e := service.ContextOptions(ctx, actor, q)
		if e != nil {
			t.Fatal(e)
		}
		seen := false
		for _, week := range page.Items {
			if week.ID == emptyWeek {
				seen = true
			}
		}
		if !seen {
			t.Fatalf("%s omitted empty week", purpose)
		}
		q.Kind = "classes"
		q.WeekID = emptyWeek
		page, e = service.ContextOptions(ctx, actor, q)
		if e != nil {
			t.Fatal(e)
		}
		seen = false
		for _, c := range page.Items {
			if c.ClassName == "未录入班级" && c.Grade != "" {
				seen = true
			}
		}
		if !seen {
			t.Fatalf("%s omitted empty class", purpose)
		}
	}
	if _, err = db.Pool.Exec(ctx, "INSERT INTO academic_year_rosters(academic_year_id,version) SELECT academic_year_id,1 FROM semesters WHERE id=$1", rf("03")); err != nil {
		t.Fatal(err)
	}
	page, err := service.ContextOptions(ctx, actor, inspection.ContextOptionQuery{TypeCode: inspection.InspectionTypeAttendance, Purpose: "view", Kind: "classes", SemesterID: rf("03"), WeekID: emptyWeek})
	if err != nil || page.Total != 0 {
		t.Fatalf("outside roster: %d, %v", page.Total, err)
	}
}

// Mobile class pickers keep newest grades first while honoring configured major/class
// roster order (falling back to natural Chinese class numbers), and student pickers
// sort by full student number ascending without altering web option order.
func TestMobileOptionOrdering(t *testing.T) {
	db, ctx, s := mobileFixture(t)
	_, err := db.Pool.Exec(ctx, `
		INSERT INTO faculties(id,name) VALUES
			('b0500000-0000-0000-0000-000000000001','计算机科学与工程学院');
		INSERT INTO grades(id,name) VALUES
			('b1000000-0000-0000-0000-000000000025','2025级'),
			('b1000000-0000-0000-0000-000000000026','2026级');
		INSERT INTO majors(id,faculty_id,name) VALUES
			('b2000000-0000-0000-0000-000000000001','b0500000-0000-0000-0000-000000000001','计算机科学与技术'),
			('b2000000-0000-0000-0000-000000000002','b0500000-0000-0000-0000-000000000001','信息安全'),
			('b2000000-0000-0000-0000-000000000003','b0500000-0000-0000-0000-000000000001','物联网工程');
		INSERT INTO classes(id,grade_id,faculty_id,major_id,name) VALUES
			('b3000000-0000-0000-0000-000000000001','b1000000-0000-0000-0000-000000000026','b0500000-0000-0000-0000-000000000001','b2000000-0000-0000-0000-000000000002','信息安全一班'),
			('b3000000-0000-0000-0000-000000000002','b1000000-0000-0000-0000-000000000026','b0500000-0000-0000-0000-000000000001','b2000000-0000-0000-0000-000000000002','信息安全二班'),
			('b3000000-0000-0000-0000-000000000003','b1000000-0000-0000-0000-000000000026','b0500000-0000-0000-0000-000000000001','b2000000-0000-0000-0000-000000000002','信息安全三班'),
			('b3000000-0000-0000-0000-000000000004','b1000000-0000-0000-0000-000000000026','b0500000-0000-0000-0000-000000000001','b2000000-0000-0000-0000-000000000002','信息安全四班'),
			('b3000000-0000-0000-0000-000000000010','b1000000-0000-0000-0000-000000000026','b0500000-0000-0000-0000-000000000001','b2000000-0000-0000-0000-000000000002','信息安全十班'),
			('b3000000-0000-0000-0000-000000000011','b1000000-0000-0000-0000-000000000026','b0500000-0000-0000-0000-000000000001','b2000000-0000-0000-0000-000000000002','信息安全十一班'),
			('b3000000-0000-0000-0000-000000000021','b1000000-0000-0000-0000-000000000026','b0500000-0000-0000-0000-000000000001','b2000000-0000-0000-0000-000000000001','计算机一班'),
			('b3000000-0000-0000-0000-000000000031','b1000000-0000-0000-0000-000000000026','b0500000-0000-0000-0000-000000000001','b2000000-0000-0000-0000-000000000003','物联网一班'),
			('b3000000-0000-0000-0000-000000000041','b1000000-0000-0000-0000-000000000025','b0500000-0000-0000-0000-000000000001','b2000000-0000-0000-0000-000000000001','计算机一班');
		INSERT INTO students(id,grade_id,class_id,student_no,name) VALUES
			('b4000000-0000-0000-0000-000000000001','b1000000-0000-0000-0000-000000000026','b3000000-0000-0000-0000-000000000001','2605050101','Z_赵一'),
			('b4000000-0000-0000-0000-000000000002','b1000000-0000-0000-0000-000000000026','b3000000-0000-0000-0000-000000000001','2605050102','Y_钱二'),
			('b4000000-0000-0000-0000-000000000003','b1000000-0000-0000-0000-000000000026','b3000000-0000-0000-0000-000000000001','2605050112','A_安十二'),
			('b4000000-0000-0000-0000-000000000004','b1000000-0000-0000-0000-000000000026','b3000000-0000-0000-0000-000000000001','24520000004','B_国际生');
	`)
	if err != nil {
		t.Fatal(err)
	}
	mobileAccess := inspection.MutationAccess{ActorID: s.ActorID, Unrestricted: true, MobileOnly: true}
	webAccess := inspection.MutationAccess{ActorID: s.ActorID, Unrestricted: true, MobileOnly: false}
	entryQuery := inspection.EntryOptionQuery{
		SemesterID:       rf("03"),
		WeekID:           rf("04"),
		InspectionTypeID: "30000000-0000-0000-0000-000000000001",
		DepartmentID:     "10000000-0000-0000-0000-000000000002",
		Kind:             "classes",
		Page:             1,
		PageSize:         50,
	}

	// 1. Fallback natural Chinese class order when no explicit roster exists.
	unconfigured, err := db.ListEntryOptions(ctx, entryQuery, mobileAccess)
	if err != nil {
		t.Fatal(err)
	}
	var secNames []string
	for _, item := range unconfigured.Items {
		if item.MajorName == "信息安全" {
			secNames = append(secNames, item.ClassName)
		}
	}
	wantFallback := []string{"信息安全一班", "信息安全二班", "信息安全三班", "信息安全四班", "信息安全十班", "信息安全十一班"}
	if strings.Join(secNames, ",") != strings.Join(wantFallback, ",") {
		t.Fatalf("fallback natural class order = %v, want %v", secNames, wantFallback)
	}

	// 2. Configured academic-year roster overrides natural/lexical order for majors and classes,
	//    while grades stay ordered newest first (2026级 before 2025级).
	for _, stmt := range []string{
		`INSERT INTO academic_year_rosters(academic_year_id,version)
		 SELECT academic_year_id,1 FROM semesters WHERE id=$1`,
		`INSERT INTO academic_year_roster_grades(academic_year_id,grade_id,sort_order)
		 SELECT s.academic_year_id,g.id,g.ord FROM semesters s CROSS JOIN (VALUES
			('b1000000-0000-0000-0000-000000000025'::uuid,0),
			('b1000000-0000-0000-0000-000000000026'::uuid,1)
		 ) g(id,ord) WHERE s.id=$1`,
		`INSERT INTO academic_year_roster_majors(academic_year_id,major_id,sort_order)
		 SELECT s.academic_year_id,m.id,m.ord FROM semesters s CROSS JOIN (VALUES
			('b2000000-0000-0000-0000-000000000001'::uuid,0),
			('b2000000-0000-0000-0000-000000000002'::uuid,1),
			('b2000000-0000-0000-0000-000000000003'::uuid,2)
		 ) m(id,ord) WHERE s.id=$1`,
		`INSERT INTO academic_year_roster_grade_majors(academic_year_id,grade_id,major_id,sort_order)
		 SELECT academic_year_id,gid,mid,ord FROM semesters s CROSS JOIN (VALUES
			('b1000000-0000-0000-0000-000000000026'::uuid,'b2000000-0000-0000-0000-000000000001'::uuid,0),
			('b1000000-0000-0000-0000-000000000026'::uuid,'b2000000-0000-0000-0000-000000000002'::uuid,1),
			('b1000000-0000-0000-0000-000000000026'::uuid,'b2000000-0000-0000-0000-000000000003'::uuid,2),
			('b1000000-0000-0000-0000-000000000025'::uuid,'b2000000-0000-0000-0000-000000000001'::uuid,0)
		 ) gm(gid,mid,ord) WHERE s.id=$1`,
		`INSERT INTO academic_year_roster_classes(academic_year_id,grade_id,major_id,class_id,sort_order)
		 SELECT academic_year_id,gid,mid,cid,ord FROM semesters s CROSS JOIN (VALUES
			('b1000000-0000-0000-0000-000000000026'::uuid,'b2000000-0000-0000-0000-000000000001'::uuid,'b3000000-0000-0000-0000-000000000021'::uuid,0),
			('b1000000-0000-0000-0000-000000000026'::uuid,'b2000000-0000-0000-0000-000000000002'::uuid,'b3000000-0000-0000-0000-000000000001'::uuid,0),
			('b1000000-0000-0000-0000-000000000026'::uuid,'b2000000-0000-0000-0000-000000000002'::uuid,'b3000000-0000-0000-0000-000000000002'::uuid,1),
			('b1000000-0000-0000-0000-000000000026'::uuid,'b2000000-0000-0000-0000-000000000002'::uuid,'b3000000-0000-0000-0000-000000000003'::uuid,2),
			('b1000000-0000-0000-0000-000000000026'::uuid,'b2000000-0000-0000-0000-000000000002'::uuid,'b3000000-0000-0000-0000-000000000004'::uuid,3),
			('b1000000-0000-0000-0000-000000000026'::uuid,'b2000000-0000-0000-0000-000000000003'::uuid,'b3000000-0000-0000-0000-000000000031'::uuid,0),
			('b1000000-0000-0000-0000-000000000025'::uuid,'b2000000-0000-0000-0000-000000000001'::uuid,'b3000000-0000-0000-0000-000000000041'::uuid,0)
		 ) rc(gid,mid,cid,ord) WHERE s.id=$1`,
	} {
		if _, err = db.Pool.Exec(ctx, stmt, rf("03")); err != nil {
			t.Fatal(err)
		}
	}

	wantClasses := []string{
		"2026级/计算机科学与技术/计算机一班",
		"2026级/信息安全/信息安全一班",
		"2026级/信息安全/信息安全二班",
		"2026级/信息安全/信息安全三班",
		"2026级/信息安全/信息安全四班",
		"2026级/物联网工程/物联网一班",
		"2025级/计算机科学与技术/计算机一班",
	}
	formatClasses := func(items []inspection.EntryOption) []string {
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, item.Grade+"/"+item.MajorName+"/"+item.ClassName)
		}
		return out
	}

	configuredEntry, err := db.ListEntryOptions(ctx, entryQuery, mobileAccess)
	if err != nil {
		t.Fatal(err)
	}
	if got := formatClasses(configuredEntry.Items); strings.Join(got, "|") != strings.Join(wantClasses, "|") {
		t.Fatalf("mobile entry classes = %v, want %v", got, wantClasses)
	}

	// Context options (filter dropdown) with and without semesterId must match the same order.
	for _, semID := range []string{rf("03"), ""} {
		ctxPage, err := db.ListContextOptions(ctx, inspection.ContextOptionQuery{
			TypeCode:   inspection.InspectionTypeAttendance,
			Purpose:    "view",
			Kind:       "classes",
			SemesterID: semID,
			Page:       1,
			PageSize:   50,
		}, mobileAccess)
		if err != nil {
			t.Fatal(err)
		}
		if got := formatClasses(ctxPage.Items); strings.Join(got, "|") != strings.Join(wantClasses, "|") {
			t.Fatalf("mobile context classes (sem=%q) = %v, want %v", semID, got, wantClasses)
		}
	}

	// 3. Mobile student options sort by full student_no ascending (10-digit before 11-digit),
	//    while web student options retain label sorting.
	studentQuery := entryQuery
	studentQuery.Kind = "students"
	studentQuery.ClassID = "b3000000-0000-0000-0000-000000000001"
	mobileStudents, err := db.ListEntryOptions(ctx, studentQuery, mobileAccess)
	if err != nil {
		t.Fatal(err)
	}
	gotMobileIDs := make([]string, 0, len(mobileStudents.Items))
	for _, item := range mobileStudents.Items {
		gotMobileIDs = append(gotMobileIDs, item.ID)
	}
	wantMobileIDs := []string{
		"b4000000-0000-0000-0000-000000000001", // 2605050101 赵一
		"b4000000-0000-0000-0000-000000000002", // 2605050102 钱二
		"b4000000-0000-0000-0000-000000000003", // 2605050112 安十二
		"b4000000-0000-0000-0000-000000000004", // 24520000004 国际生 (11-digit after 10-digit)
	}
	if strings.Join(gotMobileIDs, ",") != strings.Join(wantMobileIDs, ",") {
		t.Fatalf("mobile students order = %v, want %v", gotMobileIDs, wantMobileIDs)
	}

	webStudents, err := db.ListEntryOptions(ctx, studentQuery, webAccess)
	if err != nil {
		t.Fatal(err)
	}
	if len(webStudents.Items) != 4 || webStudents.Items[0].ID != "b4000000-0000-0000-0000-000000000003" {
		t.Fatalf("web student order unexpectedly changed: %+v", webStudents.Items)
	}
}
