package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/workflow"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Save names at submission time so dictionary edits cannot rewrite a past review.
const submissionDisplaySnapshotSQL = `
     'courseName',(SELECT name FROM courses WHERE id=ad.course_id),
     'objectName',COALESCE((SELECT b.name || ' ' || d.room_no FROM dormitories d JOIN dormitory_buildings b ON b.id=d.dormitory_building_id WHERE d.id=COALESCE(ld.dormitory_id,dh.dormitory_id)),
     (SELECT b.name || ' ' || c.room_no FROM classrooms c JOIN teaching_buildings b ON b.id=c.teaching_building_id WHERE c.id=COALESCE(ch.classroom_id,ad.classroom_id,esd.classroom_id))),
     'areaName',COALESCE((SELECT name FROM classroom_hygiene_areas WHERE id=ch.area_id),(SELECT b.name || ' ' || a.floor_unit || ' ' || a.name FROM public_dormitory_hygiene_areas a JOIN dormitory_buildings b ON b.id=a.dormitory_building_id WHERE a.id=pdh.area_id)),
     'reasonLabel',(SELECT di.label FROM dictionary_items di JOIN dictionary_types dt ON dt.id=di.type_id
       WHERE di.value=COALESCE(dh.reason_code,ch.reason_code,pdh.reason_code) AND dt.code=CASE
       WHEN dh.record_id IS NOT NULL THEN 'DORMITORY_HYGIENE_REASON'
       WHEN ch.record_id IS NOT NULL THEN 'CLASSROOM_HYGIENE_REASON' ELSE 'PUBLIC_DORMITORY_HYGIENE_REASON' END),`

// SubmitDepartmentBatch creates one member batch and its first immutable
// revision. All source records, submission state and audit commit together.
func (p *Postgres) SubmitDepartmentBatch(ctx context.Context, command workflow.SubmitCommand) (workflow.Submission, error) {
	return runSubmitBatch(ctx, p.Pool.Begin, command, false)
}

func enabledSubmissionScope(ctx context.Context, tx pgx.Tx, scope workflow.Scope, kind workflow.SubmissionKind) (string, string, error) {
	var err error
	var typeCode, academicYearID string
	if scope.DepartmentID == "" {
		err = tx.QueryRow(ctx, `SELECT it.code,y.id FROM semester_weeks w
 JOIN semesters sem ON sem.id=w.semester_id
 JOIN academic_years y ON y.id=sem.academic_year_id
 JOIN inspection_types it ON it.id=$3
 WHERE sem.id=$1 AND w.id=$2 AND sem.enabled AND w.enabled AND y.enabled AND it.enabled
		FOR SHARE OF w,sem,y,it`, scope.SemesterID, scope.WeekID, scope.InspectionTypeID).Scan(&typeCode, &academicYearID)
	} else {
		actionColumn := "ds.can_enter"
		if kind == workflow.SubmissionKindZeroRecord {
			actionColumn = "ds.can_review"
		}
		err = tx.QueryRow(ctx, `SELECT it.code,y.id FROM semester_weeks w
 JOIN semesters sem ON sem.id=w.semester_id
 JOIN academic_years y ON y.id=sem.academic_year_id
 JOIN departments d ON d.id=$3
 JOIN inspection_types it ON it.id=$4
 JOIN department_inspection_scopes ds ON ds.department_id=d.id AND ds.inspection_type_id=it.id
 WHERE sem.id=$1 AND w.id=$2 AND sem.enabled AND w.enabled AND y.enabled AND d.enabled AND it.enabled
   AND ds.enabled AND `+actionColumn+` FOR SHARE OF w,sem,y,d,it,ds`, scope.SemesterID, scope.WeekID,
			scope.DepartmentID, scope.InspectionTypeID).Scan(&typeCode, &academicYearID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", workflow.ErrSubmissionScope
	}
	if err != nil {
		return "", "", err
	}
	if !activeSubmissionType(typeCode) {
		return "", "", workflow.ErrSubmissionScope
	}
	return typeCode, academicYearID, nil
}

// For mobile, begin opens a pgx savepoint. Releasing it never commits the outer receipt transaction.
func runSubmitBatch(ctx context.Context, begin func(context.Context) (pgx.Tx, error), command workflow.SubmitCommand, mobileOnly bool) (workflow.Submission, error) {
	tx, err := begin(ctx)
	if err != nil {
		return workflow.Submission{}, err
	}
	defer tx.Rollback(ctx)

	_, academicYearID, err := enabledSubmissionScope(ctx, tx, command.Scope, command.Kind)
	if err != nil {
		return workflow.Submission{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`,
		command.Scope.SemesterID+":"+command.Scope.WeekID+":"+command.Scope.DepartmentID+":"+command.Scope.InspectionTypeID); err != nil {
		return workflow.Submission{}, err
	}
	access := inspection.MutationAccess{ActorID: command.ActorID, Unrestricted: command.Unrestricted, Permissions: command.Permissions}
	if command.Kind == workflow.SubmissionKindZeroRecord {
		// Prevent a record insert/update from racing the authoritative empty-cell
		// read. The lock ends with this short transaction.
		if _, err := tx.Exec(ctx, `LOCK TABLE inspection_records IN SHARE MODE`); err != nil {
			return workflow.Submission{}, err
		}
		var replay workflow.Submission
		var fingerprint string
		err := tx.QueryRow(ctx, `SELECT id,semester_id,week_id,COALESCE(department_id::text,''),inspection_type_id,submission_kind,status,
 revision_no,row_version,created_by,submitted_by,created_at,submitted_at,request_fingerprint
 FROM department_submissions WHERE created_by=$1 AND idempotency_key=$2`, command.ActorID, command.IdempotencyKey).
			Scan(&replay.ID, &replay.Scope.SemesterID, &replay.Scope.WeekID, &replay.Scope.DepartmentID,
				&replay.Scope.InspectionTypeID, &replay.Kind, &replay.Status, &replay.RevisionNo, &replay.RowVersion,
				&replay.CreatedBy, &replay.SubmittedBy, &replay.CreatedAt, &replay.SubmittedAt, &fingerprint)
		if err == nil {
			if fingerprint != command.Fingerprint || replay.Kind != command.Kind || replay.Scope != command.Scope {
				return workflow.Submission{}, workflow.ErrIdempotencyReuse
			}
			return commitDepartmentBatch(ctx, tx, replay.ID)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return workflow.Submission{}, err
		}
		if err := requireZeroReceiptCell(ctx, tx, command.Scope, academicYearID, access, permission.ActionInspectionReview); err != nil {
			return workflow.Submission{}, err
		}
	}

	id := uuid.NewString()
	result := workflow.Submission{ID: id, Scope: command.Scope, Status: workflow.PendingReview,
		Kind: command.Kind, RevisionNo: 1, RowVersion: 1, CreatedBy: command.ActorID, SubmittedBy: command.ActorID}
	var webKey any = command.IdempotencyKey
	if mobileOnly {
		webKey = nil
	}
	err = tx.QueryRow(ctx, `INSERT INTO department_submissions(
		 id,semester_id,week_id,department_id,inspection_type_id,submission_kind,status,revision_no,row_version,
 created_by,submitted_by,idempotency_key,request_fingerprint,submitted_at,administrator_channel)
	 VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$11,1,1,$7,$7,$8,$9,now(),$10)
 ON CONFLICT (created_by,idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING
 RETURNING created_at,submitted_at`, id, command.Scope.SemesterID, command.Scope.WeekID,
		command.Scope.DepartmentID, command.Scope.InspectionTypeID, command.Kind, command.ActorID,
		webKey, command.Fingerprint, command.CanRouteOwn && command.Scope.DepartmentID == "", func() string {
			if command.DirectConfirm {
				return "CONFIRMED"
			}
			return "PENDING_REVIEW"
		}()).Scan(&result.CreatedAt, &result.SubmittedAt)
	if !mobileOnly && errors.Is(err, pgx.ErrNoRows) {
		var fingerprint string
		err = tx.QueryRow(ctx, `SELECT id,semester_id,week_id,COALESCE(department_id::text,''),inspection_type_id,submission_kind,status,
 revision_no,row_version,created_by,submitted_by,created_at,submitted_at,request_fingerprint
 FROM department_submissions WHERE created_by=$1 AND idempotency_key=$2`, command.ActorID, command.IdempotencyKey).
			Scan(&result.ID, &result.Scope.SemesterID, &result.Scope.WeekID, &result.Scope.DepartmentID,
				&result.Scope.InspectionTypeID, &result.Kind, &result.Status, &result.RevisionNo, &result.RowVersion,
				&result.CreatedBy, &result.SubmittedBy, &result.CreatedAt, &result.SubmittedAt, &fingerprint)
		if err != nil {
			return workflow.Submission{}, err
		}
		if fingerprint != command.Fingerprint {
			return workflow.Submission{}, workflow.ErrIdempotencyReuse
		}
		if result.Kind != command.Kind {
			return workflow.Submission{}, workflow.ErrIdempotencyReuse
		}
		if command.Kind == workflow.SubmissionKindZeroRecord {
			if err := requireZeroReceiptCell(ctx, tx, command.Scope, academicYearID, access, permission.ActionInspectionReview); err != nil {
				return workflow.Submission{}, err
			}
		}
		// A replay must still satisfy current per-record permissions. Otherwise a
		// revoked member could use an old key to read a batch's current state.
		for _, requested := range command.Records {
			args := []any{requested.ID, result.ID, command.CanRouteOwn, command.ActorID}
			access.MobileOnly = mobileOnly
			guard := inspectionAccessSQL(access, "submit", &args)
			if !command.CanRouteAdministrator && !command.Unrestricted {
				guard += " AND ir.attribution_mode<>'ADMINISTRATOR'"
			}
			var allowed bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM inspection_records ir
 JOIN semesters sem ON sem.id=ir.semester_id WHERE ir.id=$1 AND ir.submission_id=$2
 AND (ir.attribution_mode<>'ADMINISTRATOR' OR ($3::boolean AND ir.created_by=$4::uuid))
 AND ir.deleted_at IS NULL AND `+guard+`)`, args...).Scan(&allowed); err != nil {
				return workflow.Submission{}, err
			}
			if !allowed {
				return workflow.Submission{}, workflow.ErrRecordUnavailable
			}
		}
		return commitDepartmentBatch(ctx, tx, result.ID)
	}
	if err != nil {
		return workflow.Submission{}, err
	}
	if command.Kind == workflow.SubmissionKindZeroRecord {
		var anotherReceipt bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM department_submissions WHERE id<>$1 AND submission_kind='ZERO_RECORD'
		 AND ((status IN ('PENDING_REVIEW','RETURNED') AND zero_receipt_state<>'INVALIDATED') OR (status='CONFIRMED' AND zero_receipt_state='ACTIVE'))
	 AND semester_id=$2 AND week_id=$3 AND department_id IS NOT DISTINCT FROM NULLIF($4,'')::uuid AND inspection_type_id=$5)`,
			id, command.Scope.SemesterID, command.Scope.WeekID, command.Scope.DepartmentID, command.Scope.InspectionTypeID).Scan(&anotherReceipt); err != nil {
			return workflow.Submission{}, err
		}
		if anotherReceipt {
			return workflow.Submission{}, workflow.ErrInvalidTransition
		}
	}

	recordIDs := make([]string, 0, len(command.Records))
	snapshots := make([]json.RawMessage, 0, len(command.Records))
	for _, requested := range command.Records {
		args := []any{requested.ID, command.Scope.SemesterID, command.Scope.WeekID, command.Scope.DepartmentID, command.Scope.InspectionTypeID, command.CanRouteOwn, command.ActorID}
		access.MobileOnly = mobileOnly
		guard := inspectionAccessSQL(access, "submit", &args)
		if !command.CanRouteAdministrator && !command.Unrestricted {
			guard += " AND ir.attribution_mode<>'ADMINISTRATOR'"
		}
		owner := "ir.created_by=$7::uuid"
		if mobileOnly {
			owner = mobileOwner("ir", "$7")
		}
		var version int
		var snapshot json.RawMessage
		err = tx.QueryRow(ctx, `SELECT ir.row_version,
	jsonb_build_object('record',to_jsonb(ir),
`+submissionDisplaySnapshotSQL+`
     'attendanceDetails',to_jsonb(ad),'eveningSelfStudyDetails',to_jsonb(esd),
	 'morningDetails',to_jsonb(md),'lateReturnDetails',to_jsonb(ld),'dormitoryHygieneDetails',to_jsonb(dh),
	 'classroomHygieneDetails',to_jsonb(ch),'publicDormitoryHygieneDetails',to_jsonb(pdh),
	 'responsibleClasses',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',rc.class_id,'label',rc.class_name_snapshot,'grade',rc.grade_snapshot) ORDER BY rc.class_name_snapshot) FROM inspection_responsibility_classes rc WHERE rc.record_id=ir.id),'[]'::jsonb),
	 'responsibleStudents',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',rs.student_id,'label',rs.student_name_snapshot,'studentNumber',rs.student_no_snapshot,'classId',rs.class_id,'className',rc.class_name_snapshot,'grade',rc.grade_snapshot) ORDER BY rs.student_name_snapshot) FROM inspection_responsibility_students rs LEFT JOIN inspection_responsibility_classes rc ON rc.record_id=rs.record_id AND rc.class_id=rs.class_id WHERE rs.record_id=ir.id),'[]'::jsonb),
	 'responsibleDormitories',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',rd.dormitory_id,'label',concat(db.name,' ',d.room_no)) ORDER BY db.name,d.room_no) FROM inspection_responsibility_dormitories rd JOIN dormitories d ON d.id=rd.dormitory_id JOIN dormitory_buildings db ON db.id=d.dormitory_building_id WHERE rd.record_id=ir.id),'[]'::jsonb))
 FROM inspection_records ir
 JOIN semesters sem ON sem.id=ir.semester_id
 LEFT JOIN attendance_details ad ON ad.record_id=ir.id
 LEFT JOIN evening_self_study_details esd ON esd.record_id=ir.id
 LEFT JOIN morning_exercise_details md ON md.record_id=ir.id
 LEFT JOIN late_return_details ld ON ld.record_id=ir.id
 LEFT JOIN dorm_hygiene_details dh ON dh.record_id=ir.id
	 LEFT JOIN classroom_hygiene_details ch ON ch.record_id=ir.id
	 LEFT JOIN public_dormitory_hygiene_details pdh ON pdh.record_id=ir.id
 WHERE ir.id=$1 AND ir.semester_id=$2 AND ir.week_id=$3 AND ((ir.attribution_mode<>'ADMINISTRATOR' AND ir.department_id IS NOT DISTINCT FROM NULLIF($4,'')::uuid) OR ($6::boolean AND `+owner+`)) AND ir.inspection_type_id=$5
   AND ir.status='DRAFT' AND ir.submission_id IS NULL AND ir.locked_by_report_id IS NULL
   AND ir.deleted_at IS NULL AND `+guard+` FOR UPDATE OF ir`, args...).Scan(&version, &snapshot)
		if errors.Is(err, pgx.ErrNoRows) {
			return workflow.Submission{}, workflow.ErrRecordUnavailable
		}
		if err != nil {
			return workflow.Submission{}, err
		}
		if version != requested.Version {
			return workflow.Submission{}, workflow.ErrVersionConflict
		}
		recordIDs = append(recordIDs, requested.ID)
		snapshots = append(snapshots, snapshot)
	}

	for _, record := range command.Records {
		tag, err := tx.Exec(ctx, `UPDATE inspection_records SET status='PENDING_REVIEW',submission_id=$1, submission_routed=true, routed_department_id=NULLIF($4,'')::uuid,
 row_version=row_version+1,updated_at=now() WHERE id=$2 AND row_version=$3 AND status='DRAFT'
 AND submission_id IS NULL AND locked_by_report_id IS NULL AND deleted_at IS NULL`, id, record.ID, record.Version, command.Scope.DepartmentID)
		if err != nil {
			return workflow.Submission{}, err
		}
		if tag.RowsAffected() != 1 {
			return workflow.Submission{}, workflow.ErrVersionConflict
		}
	}
	encodedSnapshots, err := json.Marshal(snapshots)
	if err != nil {
		return workflow.Submission{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO department_submission_revisions(
	 id,submission_id,revision_no,submitted_by,submission_kind,record_ids,records_snapshot)
	VALUES($1,$2,1,$3,$4,$5,$6)`, uuid.NewString(), id, command.ActorID, command.Kind, recordIDs, encodedSnapshots)
	if err != nil {
		return workflow.Submission{}, err
	}
	if err = insertAuditTx(ctx, tx, command.Metadata, audit.Entry{Action: audit.ActionDepartmentSubmitted,
		ResourceType: "departmentSubmission", ResourceID: id, After: map[string]any{
			"scope": command.Scope, "submissionKind": command.Kind, "revisionNo": 1, "recordIds": recordIDs,
			"explanation": command.Explanation,
		}, CreatedAt: time.Now().UTC()}); err != nil {
		return workflow.Submission{}, err
	}
	if command.Kind == workflow.SubmissionKindRecords {
		rows, err := tx.Query(ctx, `UPDATE department_submissions SET zero_receipt_state='INVALIDATED',
	 zero_receipt_invalidated_at=now(),zero_receipt_invalidated_by_submission_id=$5
	 WHERE semester_id=$1 AND week_id=$2 AND department_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid
		 AND inspection_type_id=$4 AND submission_kind='ZERO_RECORD' AND status IN ('PENDING_REVIEW','RETURNED','CONFIRMED')
	 AND zero_receipt_state<>'INVALIDATED' RETURNING id::text`,
			command.Scope.SemesterID, command.Scope.WeekID, command.Scope.DepartmentID, command.Scope.InspectionTypeID, id)
		if err != nil {
			return workflow.Submission{}, err
		}
		invalidated := make([]string, 0)
		for rows.Next() {
			var receiptID string
			if err := rows.Scan(&receiptID); err != nil {
				rows.Close()
				return workflow.Submission{}, err
			}
			invalidated = append(invalidated, receiptID)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return workflow.Submission{}, err
		}
		rows.Close()
		for _, receiptID := range invalidated {
			if _, err := tx.Exec(ctx, `INSERT INTO department_zero_receipt_events(
	 id,zero_receipt_submission_id,event_type,reason,triggered_by_submission_id,actor_id)
	 VALUES($1,$2,'INVALIDATED','RECORDS_SUBMITTED',$3,$4)`, uuid.NewString(), receiptID, id, command.ActorID); err != nil {
				return workflow.Submission{}, err
			}
			if err := insertAuditTx(ctx, tx, command.Metadata, audit.Entry{Action: audit.ActionZeroReceiptInvalidated,
				ResourceType: "zeroReceipt", ResourceID: receiptID, After: map[string]any{"state": "INVALIDATED", "reason": "RECORDS_SUBMITTED", "triggerSubmissionId": id}, CreatedAt: time.Now().UTC()}); err != nil {
				return workflow.Submission{}, err
			}
		}
	}
	if command.DirectConfirm {
		if _, err := tx.Exec(ctx, `UPDATE department_submissions SET reviewed_by=$2, reviewed_at=now(),
	 zero_receipt_state=CASE WHEN submission_kind='ZERO_RECORD' THEN 'ACTIVE' ELSE zero_receipt_state END WHERE id=$1`, id, command.ActorID); err != nil {
			return workflow.Submission{}, err
		}
		if err := insertAuditTx(ctx, tx, command.Metadata, audit.Entry{Action: audit.ActionDepartmentConfirmed,
			ResourceType: "departmentSubmission", ResourceID: id, After: map[string]any{
				"scope": command.Scope, "submissionKind": command.Kind, "status": "CONFIRMED", "directZeroRecordConfirmation": true,
			}, CreatedAt: time.Now().UTC()}); err != nil {
			return workflow.Submission{}, err
		}
	}
	return commitDepartmentBatch(ctx, tx, result.ID)
}

func requireZeroReceiptCell(ctx context.Context, tx pgx.Tx, scope workflow.Scope, academicYearID string,
	access inspection.MutationAccess, action string) error {
	if err := requireWholeCellAction(scope, academicYearID, access, action); err != nil {
		return err
	}
	var recordCount int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM inspection_records
 WHERE semester_id=$1 AND week_id=$2 AND department_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid
   AND inspection_type_id=$4 AND attribution_mode<>'ADMINISTRATOR' AND deleted_at IS NULL`, scope.SemesterID, scope.WeekID,
		scope.DepartmentID, scope.InspectionTypeID).Scan(&recordCount)
	if err != nil {
		return err
	}
	if recordCount > 0 {
		return workflow.ErrInvalidTransition
	}
	return nil
}

func requireWholeCellAction(scope workflow.Scope, academicYearID string,
	access inspection.MutationAccess, action string) error {
	if !access.Unrestricted && !permission.AllowsWholeScope(access.Permissions, action, permission.Scope{
		AcademicYearID: academicYearID, SemesterID: scope.SemesterID, WeekID: scope.WeekID,
		InspectionTypeID: scope.InspectionTypeID, DepartmentID: scope.DepartmentID,
	}) {
		return workflow.ErrSubmissionScope
	}
	return nil
}

func activeSubmissionType(code string) bool {
	switch code {
	case inspection.InspectionTypeAttendance, inspection.InspectionTypeUnattended, inspection.InspectionTypeEveningSelfStudy,
		inspection.InspectionTypeMorning, inspection.InspectionTypeDormitoryHygiene,
		inspection.InspectionTypeClassroomHygiene, inspection.InspectionTypePublicDormitoryHygiene,
		inspection.InspectionTypeLateReturn:
		return true
	default:
		return false
	}
}

// DecideDepartmentBatch locks the submission and every reviewable record before
// changing their states. A partial authorization never changes any row.
func (p *Postgres) DecideDepartmentBatch(ctx context.Context, command workflow.DecisionCommand) (workflow.Submission, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return workflow.Submission{}, err
	}
	defer tx.Rollback(ctx)
	var lockKey string
	err = tx.QueryRow(ctx, `SELECT ds.semester_id::text || ':' || ds.week_id::text || ':' || COALESCE(ds.department_id::text,'') || ':' || ds.inspection_type_id::text
	 FROM department_submissions ds WHERE ds.id=$1`, command.SubmissionID).Scan(&lockKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflow.Submission{}, workflow.ErrSubmissionMissing
	}
	if err != nil {
		return workflow.Submission{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, lockKey); err != nil {
		return workflow.Submission{}, err
	}
	result := workflow.Submission{}
	var academicYearID string
	err = tx.QueryRow(ctx, `SELECT ds.id,ds.semester_id,ds.week_id,COALESCE(ds.department_id::text,''),ds.inspection_type_id,
	 ds.submission_kind,ds.status,ds.revision_no,ds.row_version,ds.created_by,ds.submitted_by,ds.created_at,ds.submitted_at,ds.zero_receipt_state,sem.academic_year_id
	 FROM department_submissions ds JOIN semesters sem ON sem.id=ds.semester_id
	 WHERE ds.id=$1 FOR UPDATE OF ds`, command.SubmissionID).
		Scan(&result.ID, &result.Scope.SemesterID, &result.Scope.WeekID, &result.Scope.DepartmentID,
			&result.Scope.InspectionTypeID, &result.Kind, &result.Status, &result.RevisionNo, &result.RowVersion,
			&result.CreatedBy, &result.SubmittedBy, &result.CreatedAt, &result.SubmittedAt, &result.ZeroReceiptState, &academicYearID)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflow.Submission{}, workflow.ErrSubmissionMissing
	}
	if err != nil {
		return workflow.Submission{}, err
	}
	if command.IsMember && !slices.Contains(command.MemberDepartmentIDs, result.Scope.DepartmentID) {
		return workflow.Submission{}, workflow.ErrSubmissionScope
	}
	var expected int
	var revisionKind workflow.SubmissionKind
	if err = tx.QueryRow(ctx, `SELECT submission_kind,cardinality(record_ids) FROM department_submission_revisions
	 WHERE submission_id=$1 AND revision_no=$2`, result.ID, result.RevisionNo).Scan(&revisionKind, &expected); err != nil {
		return workflow.Submission{}, err
	}
	if revisionKind != result.Kind {
		return workflow.Submission{}, workflow.ErrSubmissionScope
	}
	access := inspection.MutationAccess{TargetDepartmentID: result.Scope.DepartmentID, ActorID: command.ActorID, Unrestricted: command.Unrestricted, Permissions: command.Permissions}
	IDs := make([]string, 0, expected)
	if result.Kind == workflow.SubmissionKindZeroRecord {
		if expected != 0 {
			return workflow.Submission{}, workflow.ErrSubmissionScope
		}
		if command.Action == workflow.Confirm {
			if err := requireZeroReceiptCell(ctx, tx, result.Scope, academicYearID, access, permission.ActionInspectionReview); err != nil {
				return workflow.Submission{}, err
			}
		} else if err := requireWholeCellAction(result.Scope, academicYearID, access, permission.ActionInspectionReview); err != nil {
			return workflow.Submission{}, err
		}
		if result.ZeroReceiptState == "INVALIDATED" {
			return workflow.Submission{}, workflow.ErrInvalidTransition
		}
	} else if expected > 0 {
		args := []any{result.ID, string(result.Status)}
		guard := inspectionAccessSQL(access, "review", &args)
		rows, err := tx.Query(ctx, `SELECT ir.id FROM inspection_records ir
 JOIN semesters sem ON sem.id=ir.semester_id
 WHERE ir.submission_id=$1 AND ir.status=$2 AND ir.deleted_at IS NULL
 AND ir.locked_by_report_id IS NULL AND `+guard+` ORDER BY ir.id FOR UPDATE OF ir`, args...)
		if err != nil {
			return workflow.Submission{}, err
		}
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return workflow.Submission{}, err
			}
			IDs = append(IDs, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return workflow.Submission{}, err
		}
	}
	if (result.Kind == workflow.SubmissionKindRecords && expected == 0) || len(IDs) != expected {
		return workflow.Submission{}, workflow.ErrSubmissionScope
	}
	if result.RowVersion != command.Version {
		return workflow.Submission{}, workflow.ErrVersionConflict
	}
	next, err := workflow.Transition(result.Status, command.Action)
	if err != nil {
		return workflow.Submission{}, err
	}
	if result.Kind == workflow.SubmissionKindRecords {
		tag, err := tx.Exec(ctx, `UPDATE inspection_records SET status=$1,row_version=row_version+1,updated_at=now()
 WHERE id=ANY($2::uuid[]) AND submission_id=$3 AND status='PENDING_REVIEW' AND deleted_at IS NULL
 AND locked_by_report_id IS NULL`, string(next), IDs, result.ID)
		if err != nil {
			return workflow.Submission{}, err
		}
		if int(tag.RowsAffected()) != expected {
			return workflow.Submission{}, workflow.ErrVersionConflict
		}
	}
	err = tx.QueryRow(ctx, `UPDATE department_submissions SET status=$2,row_version=row_version+1,
	 zero_receipt_state=CASE WHEN submission_kind='ZERO_RECORD' AND $2::varchar='CONFIRMED' THEN 'ACTIVE' ELSE zero_receipt_state END,
 reviewed_by=$3,reviewed_at=now(),return_reason=$4,updated_at=now()
 WHERE id=$1 AND row_version=$5 AND status='PENDING_REVIEW'
 RETURNING row_version,reviewed_at`, result.ID, string(next), command.ActorID,
		command.Reason, command.Version).Scan(&result.RowVersion, &result.ReviewedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflow.Submission{}, workflow.ErrVersionConflict
	}
	if err != nil {
		return workflow.Submission{}, err
	}
	result.Status, result.ReviewedBy, result.ReturnReason = next, command.ActorID, command.Reason
	action := audit.ActionDepartmentReturned
	if command.Action == workflow.Confirm {
		action = audit.ActionDepartmentConfirmed
	}
	if err = insertAuditTx(ctx, tx, command.Metadata, audit.Entry{Action: action,
		ResourceType: "departmentSubmission", ResourceID: result.ID,
		Before: map[string]any{"status": workflow.PendingReview, "version": command.Version},
		After:  map[string]any{"status": next, "version": result.RowVersion, "submissionKind": result.Kind, "recordIds": IDs},
	}); err != nil {
		return workflow.Submission{}, err
	}
	return commitDepartmentBatch(ctx, tx, result.ID)
}

// ResubmitDepartmentBatch preserves the batch and its original record set.
// Every returned record must still be in scope and carry the supplied version.
func (p *Postgres) ResubmitDepartmentBatch(ctx context.Context, command workflow.ResubmitCommand) (workflow.Submission, error) {
	return runResubmitBatch(ctx, p.Pool.Begin, command, false)
}

// For mobile, begin opens a pgx savepoint. Releasing it never commits the outer receipt transaction.
func runResubmitBatch(ctx context.Context, begin func(context.Context) (pgx.Tx, error), command workflow.ResubmitCommand, mobileOnly bool) (workflow.Submission, error) {
	tx, err := begin(ctx)
	if err != nil {
		return workflow.Submission{}, err
	}
	defer tx.Rollback(ctx)
	var initial workflow.Scope
	err = tx.QueryRow(ctx, `SELECT semester_id,week_id,COALESCE(department_id::text,''),inspection_type_id FROM department_submissions WHERE id=$1`, command.SubmissionID).Scan(&initial.SemesterID, &initial.WeekID, &initial.DepartmentID, &initial.InspectionTypeID)
	lockKey := initial.SemesterID + ":" + initial.WeekID + ":" + initial.DepartmentID + ":" + initial.InspectionTypeID
	if errors.Is(err, pgx.ErrNoRows) {
		return workflow.Submission{}, workflow.ErrSubmissionMissing
	}
	if err != nil {
		return workflow.Submission{}, err
	}
	if mobileOnly {
		if _, _, err = enabledSubmissionScope(ctx, tx, initial, command.Kind); err != nil {
			return workflow.Submission{}, err
		}
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, lockKey); err != nil {
		return workflow.Submission{}, err
	}
	result := workflow.Submission{}
	var academicYearID string
	var zeroReceiptState string
	err = tx.QueryRow(ctx, `SELECT ds.id,ds.semester_id,ds.week_id,COALESCE(ds.department_id::text,''),ds.inspection_type_id,
	 ds.submission_kind,ds.status,ds.revision_no,ds.row_version,ds.created_by,ds.submitted_by,ds.created_at,ds.submitted_at,sem.academic_year_id,ds.zero_receipt_state
	 FROM department_submissions ds JOIN semesters sem ON sem.id=ds.semester_id
	 WHERE ds.id=$1 FOR UPDATE OF ds`, command.SubmissionID).
		Scan(&result.ID, &result.Scope.SemesterID, &result.Scope.WeekID, &result.Scope.DepartmentID,
			&result.Scope.InspectionTypeID, &result.Kind, &result.Status, &result.RevisionNo, &result.RowVersion,
			&result.CreatedBy, &result.SubmittedBy, &result.CreatedAt, &result.SubmittedAt, &academicYearID, &zeroReceiptState)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflow.Submission{}, workflow.ErrSubmissionMissing
	}
	if err != nil {
		return workflow.Submission{}, err
	}
	if command.MemberDepartmentID != nil && !slices.Contains(command.MemberDepartmentIDs, result.Scope.DepartmentID) {
		return workflow.Submission{}, workflow.ErrSubmissionScope
	}
	if result.Kind != command.Kind {
		return workflow.Submission{}, workflow.ErrInvalidSubmit
	}
	if result.Kind == workflow.SubmissionKindZeroRecord && zeroReceiptState == "INVALIDATED" {
		return workflow.Submission{}, workflow.ErrInvalidTransition
	}
	if mobileOnly {
		if initial != result.Scope {
			return workflow.Submission{}, workflow.ErrSubmissionScope
		}
		var allowed bool
		if err = tx.QueryRow(ctx, "SELECT "+mobileBatch("$2")+" FROM department_submissions ds WHERE ds.id=$1", command.SubmissionID, command.ActorID).Scan(&allowed); err != nil {
			return workflow.Submission{}, err
		}
		if !allowed {
			return workflow.Submission{}, workflow.ErrSubmissionMissing
		}
	}
	var priorRecordIDs []string
	var revisionKind workflow.SubmissionKind
	err = tx.QueryRow(ctx, `SELECT submission_kind,record_ids FROM department_submission_revisions
	 WHERE submission_id=$1 AND revision_no=$2`, result.ID, result.RevisionNo).Scan(&revisionKind, &priorRecordIDs)
	if err != nil {
		return workflow.Submission{}, err
	}
	if revisionKind != result.Kind {
		return workflow.Submission{}, workflow.ErrSubmissionScope
	}
	if mobileOnly {
		slices.Sort(priorRecordIDs)
	}
	if len(priorRecordIDs) != len(command.Records) {
		return workflow.Submission{}, workflow.ErrInvalidSubmit
	}
	for index, record := range command.Records {
		if priorRecordIDs[index] != record.ID {
			return workflow.Submission{}, workflow.ErrInvalidSubmit
		}
	}
	access := inspection.MutationAccess{MobileOnly: mobileOnly, TargetDepartmentID: result.Scope.DepartmentID, ActorID: command.ActorID, Unrestricted: command.Unrestricted, Permissions: command.Permissions}
	if mobileOnly && !command.Unrestricted {
		effective := permission.EffectiveResult{Permissions: command.Permissions}
		if command.MemberDepartmentID != nil {
			effective.SystemRole = permission.SystemRoleMember
		}
		access.Permissions = effective.ForDepartment(result.Scope.DepartmentID).Permissions
	}
	if result.Kind == workflow.SubmissionKindZeroRecord {
		// Keep the original resubmission path for batches already in flight.
		if err := requireWholeCellAction(result.Scope, academicYearID, access, permission.ActionInspectionEnter); err != nil {
			return workflow.Submission{}, err
		}
	}
	snapshots := make([]json.RawMessage, 0, len(command.Records))
	for _, requested := range command.Records {
		args := []any{requested.ID, result.ID, string(result.Status)}
		guard := inspectionAccessSQL(access, "submit", &args)
		var version int
		var snapshot json.RawMessage
		err = tx.QueryRow(ctx, `SELECT ir.row_version,
 jsonb_build_object('record',to_jsonb(ir),
`+submissionDisplaySnapshotSQL+`
     'attendanceDetails',to_jsonb(ad),'eveningSelfStudyDetails',to_jsonb(esd),
	 'morningDetails',to_jsonb(md),'lateReturnDetails',to_jsonb(ld),'dormitoryHygieneDetails',to_jsonb(dh),
	 'classroomHygieneDetails',to_jsonb(ch),'publicDormitoryHygieneDetails',to_jsonb(pdh),
	 'responsibleClasses',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',rc.class_id,'label',rc.class_name_snapshot,'grade',rc.grade_snapshot) ORDER BY rc.class_name_snapshot) FROM inspection_responsibility_classes rc WHERE rc.record_id=ir.id),'[]'::jsonb),
	 'responsibleStudents',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',rs.student_id,'label',rs.student_name_snapshot,'studentNumber',rs.student_no_snapshot,'classId',rs.class_id,'className',rc.class_name_snapshot,'grade',rc.grade_snapshot) ORDER BY rs.student_name_snapshot) FROM inspection_responsibility_students rs LEFT JOIN inspection_responsibility_classes rc ON rc.record_id=rs.record_id AND rc.class_id=rs.class_id WHERE rs.record_id=ir.id),'[]'::jsonb),
	 'responsibleDormitories',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',rd.dormitory_id,'label',concat(db.name,' ',d.room_no)) ORDER BY db.name,d.room_no) FROM inspection_responsibility_dormitories rd JOIN dormitories d ON d.id=rd.dormitory_id JOIN dormitory_buildings db ON db.id=d.dormitory_building_id WHERE rd.record_id=ir.id),'[]'::jsonb))
 FROM inspection_records ir
 JOIN semesters sem ON sem.id=ir.semester_id
 LEFT JOIN attendance_details ad ON ad.record_id=ir.id
 LEFT JOIN evening_self_study_details esd ON esd.record_id=ir.id
 LEFT JOIN morning_exercise_details md ON md.record_id=ir.id
 LEFT JOIN late_return_details ld ON ld.record_id=ir.id
 LEFT JOIN dorm_hygiene_details dh ON dh.record_id=ir.id
 LEFT JOIN classroom_hygiene_details ch ON ch.record_id=ir.id
 LEFT JOIN public_dormitory_hygiene_details pdh ON pdh.record_id=ir.id
 WHERE ir.id=$1 AND ir.submission_id=$2 AND ir.status=$3 AND ir.deleted_at IS NULL
 AND ir.locked_by_report_id IS NULL AND `+guard+` FOR UPDATE OF ir`, args...).Scan(&version, &snapshot)
		if errors.Is(err, pgx.ErrNoRows) {
			return workflow.Submission{}, workflow.ErrSubmissionScope
		}
		if err != nil {
			return workflow.Submission{}, err
		}
		if version != requested.Version {
			return workflow.Submission{}, workflow.ErrVersionConflict
		}
		snapshots = append(snapshots, snapshot)
	}
	if result.RowVersion != command.Version {
		return workflow.Submission{}, workflow.ErrVersionConflict
	}
	if _, err = workflow.Transition(result.Status, workflow.Submit); err != nil {
		return workflow.Submission{}, err
	}
	for _, record := range command.Records {
		tag, err := tx.Exec(ctx, `UPDATE inspection_records SET status='PENDING_REVIEW',row_version=row_version+1,updated_at=now()
 WHERE id=$1 AND submission_id=$2 AND row_version=$3 AND status='RETURNED' AND deleted_at IS NULL
 AND locked_by_report_id IS NULL`, record.ID, result.ID, record.Version)
		if err != nil {
			return workflow.Submission{}, err
		}
		if tag.RowsAffected() != 1 {
			return workflow.Submission{}, workflow.ErrVersionConflict
		}
	}
	err = tx.QueryRow(ctx, `UPDATE department_submissions SET status='PENDING_REVIEW',revision_no=revision_no+1,
 row_version=row_version+1,submitted_by=$2,submitted_at=now(),reviewed_by=NULL,reviewed_at=NULL,
 return_reason='',updated_at=now() WHERE id=$1 AND row_version=$3 AND status='RETURNED'
 RETURNING revision_no,row_version,submitted_at`, result.ID, command.ActorID, command.Version).
		Scan(&result.RevisionNo, &result.RowVersion, &result.SubmittedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflow.Submission{}, workflow.ErrVersionConflict
	}
	if err != nil {
		return workflow.Submission{}, err
	}
	encodedSnapshots, err := json.Marshal(snapshots)
	if err != nil {
		return workflow.Submission{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO department_submission_revisions(
	 id,submission_id,revision_no,submitted_by,submission_kind,record_ids,records_snapshot)
	 VALUES($1,$2,$3,$4,$5,$6,$7)`, uuid.NewString(), result.ID, result.RevisionNo,
		command.ActorID, result.Kind, priorRecordIDs, encodedSnapshots)
	if err != nil {
		return workflow.Submission{}, err
	}
	result.Status, result.SubmittedBy = workflow.PendingReview, command.ActorID
	if err = insertAuditTx(ctx, tx, command.Metadata, audit.Entry{Action: audit.ActionDepartmentResubmitted,
		ResourceType: "departmentSubmission", ResourceID: result.ID,
		Before: map[string]any{"status": workflow.Returned, "revisionNo": result.RevisionNo - 1, "submissionKind": result.Kind},
		After:  map[string]any{"status": workflow.PendingReview, "revisionNo": result.RevisionNo, "submissionKind": result.Kind, "recordIds": priorRecordIDs, "explanation": command.Explanation},
	}); err != nil {
		return workflow.Submission{}, err
	}
	return commitDepartmentBatch(ctx, tx, result.ID)
}
