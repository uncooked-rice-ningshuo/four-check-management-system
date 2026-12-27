package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/workflow"
	"github.com/jackc/pgx/v5"
)

const submissionHeader = `SELECT ds.id,ds.semester_id,ds.week_id,COALESCE(ds.department_id::text,''),ds.inspection_type_id,
	 ds.submission_kind,ds.status,ds.revision_no,ds.row_version,ds.created_by,COALESCE(ds.submitted_by::text,''),
 COALESCE(ds.reviewed_by::text,''),ds.return_reason,ds.created_at,
	 COALESCE(ds.submitted_at,ds.created_at),ds.reviewed_at,rev.record_ids,
	`
const submissionColumns = submissionHeader + ` CASE WHEN ds.submission_kind='ZERO_RECORD' THEN '[]'::jsonb ELSE COALESCE((SELECT jsonb_agg(jsonb_build_object('id',ir.id,'rowVersion',ir.row_version,
	 'status',ir.status,'createdBy',ir.created_by,'createdByName',COALESCE(batch_creator.name,record_creator.name,'账号不可用')) ORDER BY ir.id)
	 FROM inspection_records ir LEFT JOIN accounts record_creator ON record_creator.id=ir.created_by
	 LEFT JOIN import_batches ib ON ib.id=ir.import_batch_id LEFT JOIN accounts batch_creator ON batch_creator.id=ib.created_by
	 WHERE ir.submission_id=ds.id AND ir.deleted_at IS NULL),'[]'::jsonb) END
	` + submissionFooter
const submissionFooter = ` ,sem.name,w.week_no,COALESCE(d.name, CASE WHEN ds.administrator_channel THEN '管理员' ELSE '历史校级' END),COALESCE(submission_creator.name,''),COALESCE(submission_actor.name,''),ds.zero_receipt_state`

const submissionTables = ` FROM department_submissions ds JOIN department_submission_revisions rev
 ON rev.submission_id=ds.id AND rev.revision_no=ds.revision_no
 JOIN semesters sem ON sem.id=ds.semester_id
 JOIN semester_weeks w ON w.id=ds.week_id
	 LEFT JOIN departments d ON d.id=ds.department_id
	 LEFT JOIN accounts submission_creator ON submission_creator.id=ds.created_by
	 LEFT JOIN accounts submission_actor ON submission_actor.id=ds.submitted_by`

const submissionSelect = submissionColumns + submissionTables

func submissionVisibilitySQL(access workflow.ViewAccess, args *[]any) string {
	a := inspection.MutationAccess{MobileOnly: access.MobileOnly, SubmissionView: access.IsMember, ActorID: access.ActorID, Unrestricted: access.Unrestricted, Permissions: access.Permissions}
	// The outer mobileBatch predicate already checks ownership of every
	// member and revision once. Keep per-row permission tests independent.
	view := inspectionBaseSQL(a, "read", args)
	mutate := inspectionBaseSQL(a, "submit", args)
	review := inspectionBaseSQL(a, "review", args)
	cell := zeroReceiptVisibilitySQL(a, args)
	prefix := ""
	if access.ConfirmedOnly {
		prefix = "ds.status='CONFIRMED' AND "
	}
	if access.MobileOnly {
		*args = append(*args, access.ActorID)
		prefix += mobileBatch(fmt.Sprintf("$%d", len(*args))) + " AND "
		if access.IsMember && !access.Unrestricted {
			*args = append(*args, access.MemberDepartmentIDs)
			prefix += fmt.Sprintf("ds.department_id::text=ANY($%d::text[]) AND ", len(*args))
		}
	}
	return prefix + `CASE WHEN ds.submission_kind='ZERO_RECORD' THEN cardinality(rev.record_ids)=0 AND ` + cell + `
	ELSE cardinality(rev.record_ids)=(SELECT count(*) FROM inspection_records existing
	 WHERE existing.submission_id=ds.id AND existing.deleted_at IS NULL)
	 AND NOT EXISTS(SELECT 1 FROM inspection_records ir JOIN semesters sem ON sem.id=ir.semester_id
	 WHERE ir.submission_id=ds.id AND ir.deleted_at IS NULL AND NOT COALESCE((` + view + ` OR ` + mutate + ` OR ` + review + `),FALSE)) END`
}

// zeroReceiptVisibilitySQL authorizes an empty receipt by its full reporting
// cell; row-based inspection access cannot protect a batch with no rows.
func zeroReceiptVisibilitySQL(access inspection.MutationAccess, args *[]any) string {
	if access.Unrestricted {
		return "TRUE"
	}
	view := wholeCellActionSQL(access, permission.ActionInspectionView, args)
	enter := wholeCellActionSQL(access, permission.ActionInspectionEnter, args)
	manage := wholeCellActionSQL(access, permission.ActionInspectionManage, args)
	review := wholeCellActionSQL(access, permission.ActionInspectionReview, args)
	*args = append(*args, access.ActorID)
	owner := fmt.Sprintf("ds.created_by=$%d::uuid", len(*args))
	return "(" + view + " OR ((" + owner + " AND " + enter + ") OR " + manage + ") OR " + review + ")"
}

// wholeCellActionSQL compiles current effective rules against the batch's
// entire academic cell. Scoped class/grade allows are intentionally excluded.
func wholeCellActionSQL(access inspection.MutationAccess, action string, args *[]any) string {
	seen := map[string]bool{}
	alternatives := []string{}
	for _, rule := range access.Permissions {
		if rule.Action != action || rule.Effect != permission.EffectAllow || seen[rule.SourceDepartmentID] {
			continue
		}
		seen[rule.SourceDepartmentID] = true
		scoped := access
		scoped.Permissions = nil
		for _, candidate := range access.Permissions {
			if candidate.SourceDepartmentID == rule.SourceDepartmentID || (candidate.SourceDepartmentID == "" && candidate.Effect == permission.EffectDeny) {
				scoped.Permissions = append(scoped.Permissions, candidate)
			}
		}
		alternatives = append(alternatives, wholeCellSourceSQL(scoped, action, args))
	}
	if len(alternatives) == 0 {
		return "FALSE"
	}
	return "(" + strings.Join(alternatives, " OR ") + ")"
}

func wholeCellSourceSQL(access inspection.MutationAccess, action string, args *[]any) string {
	var allows, denies []string
	for _, rule := range access.Permissions {
		if rule.Action != action {
			continue
		}
		if rule.Effect == permission.EffectAllow && (rule.Scope.ClassID != "" || rule.Scope.Grade != "" || len(rule.Ranges) != 0) {
			continue
		}
		var conditions []string
		if access.TargetDepartmentID != "" && rule.SourceDepartmentID != "" && rule.SourceDepartmentID != access.TargetDepartmentID {
			continue
		}
		if access.SubmissionView && rule.SourceDepartmentID != "" && !rule.ConfirmedOnly {
			*args = append(*args, rule.SourceDepartmentID)
			conditions = append(conditions, fmt.Sprintf("ds.department_id=$%d::uuid", len(*args)))
		}
		if rule.ConfirmedOnly && action == permission.ActionInspectionView {
			conditions = append(conditions, "ds.status='CONFIRMED'")
		}
		for _, dimension := range []struct {
			column string
			value  string
		}{{"sem.academic_year_id", rule.Scope.AcademicYearID}, {"ds.semester_id", rule.Scope.SemesterID},
			{"ds.week_id", rule.Scope.WeekID}, {"ds.inspection_type_id", rule.Scope.InspectionTypeID},
			{"ds.department_id", rule.Scope.DepartmentID}} {
			if dimension.value == "" {
				continue
			}
			*args = append(*args, dimension.value)
			conditions = append(conditions, fmt.Sprintf("%s=$%d::uuid", dimension.column, len(*args)))
		}
		condition := "TRUE"
		if len(conditions) > 0 {
			condition = "(" + strings.Join(conditions, " AND ") + ")"
		}
		if rule.Effect == permission.EffectAllow {
			allows = append(allows, condition)
		} else if rule.Effect == permission.EffectDeny {
			denies = append(denies, condition)
		}
	}
	allowSQL, denySQL := "FALSE", "FALSE"
	if len(allows) > 0 {
		allowSQL = "(" + strings.Join(allows, " OR ") + ")"
	}
	if len(denies) > 0 {
		denySQL = "(" + strings.Join(denies, " OR ") + ")"
	}
	return "(" + allowSQL + " AND NOT " + denySQL + ")"
}

func scanSubmission(row pgx.Row, detail bool) (workflow.Submission, error) {
	var value workflow.Submission
	var recordsJSON []byte
	fields := []any{&value.ID, &value.Scope.SemesterID, &value.Scope.WeekID, &value.Scope.DepartmentID,
		&value.Scope.InspectionTypeID, &value.Kind, &value.Status, &value.RevisionNo, &value.RowVersion,
		&value.CreatedBy, &value.SubmittedBy, &value.ReviewedBy, &value.ReturnReason,
		&value.CreatedAt, &value.SubmittedAt, &value.ReviewedAt, &value.RecordIDs, &recordsJSON,
		&value.SemesterName, &value.WeekNo, &value.DepartmentName, &value.CreatedByName, &value.SubmittedByName, &value.ZeroReceiptState}
	if detail {
		fields = append(fields, &value.Revisions)
	}
	err := row.Scan(fields...)
	if err != nil {
		return workflow.Submission{}, err
	}
	if err := json.Unmarshal(recordsJSON, &value.Records); err != nil {
		return workflow.Submission{}, err
	}
	return value, nil
}

// commitDepartmentBatch reads the complete response before commit, so a
// successful mutation never returns a partial batch envelope.
func commitDepartmentBatch(ctx context.Context, tx pgx.Tx, id string) (workflow.Submission, error) {
	value, err := scanSubmission(tx.QueryRow(ctx, submissionSelect+` WHERE ds.id=$1`, id), false)
	if err != nil {
		return workflow.Submission{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return workflow.Submission{}, err
	}
	return value, nil
}

// ListDepartmentBatches applies permission checks to every record in SQL.
func (p *Postgres) ListDepartmentBatches(ctx context.Context, access workflow.ViewAccess, query workflow.ListQuery) (workflow.Page, error) {
	args := []any{query.SemesterID, query.WeekID, query.DepartmentID, query.InspectionTypeID, string(query.Status)}
	visible := submissionVisibilitySQL(access, &args)
	filter := ` WHERE ($1::text='' OR ds.semester_id=NULLIF($1,'')::uuid)
 AND ($2::text='' OR ds.week_id=NULLIF($2,'')::uuid)
 AND ($3::text='' OR ds.department_id=NULLIF($3,'')::uuid)
 AND ($4::text='' OR ds.inspection_type_id=NULLIF($4,'')::uuid)
 AND ($5::text='' OR ds.status=$5) AND ` + visible
	if query.CollegeOnly {
		filter += " AND ds.department_id IS NULL"
	}
	from := ` FROM department_submissions ds JOIN department_submission_revisions rev
	 ON rev.submission_id=ds.id AND rev.revision_no=ds.revision_no JOIN semesters sem ON sem.id=ds.semester_id`
	page := workflow.Page{Items: make([]workflow.Submission, 0), Page: query.Page, PageSize: query.PageSize}
	if err := p.Pool.QueryRow(ctx, `SELECT count(*)`+from+filter, args...).Scan(&page.Total); err != nil {
		return workflow.Page{}, err
	}
	args = append(args, query.PageSize, (query.Page-1)*query.PageSize)
	order := "ds.submitted_at DESC,ds.id DESC"
	if access.MobileOnly {
		order = "(ds.status='RETURNED') DESC," + order
	}
	rows, err := p.Pool.Query(ctx, submissionSelect+filter+fmt.Sprintf(" ORDER BY "+order+" LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return workflow.Page{}, err
	}
	defer rows.Close()
	for rows.Next() {
		value, err := scanSubmission(rows, false)
		if err != nil {
			return workflow.Page{}, err
		}
		page.Items = append(page.Items, value)
	}
	return page, rows.Err()
}

// ZeroReceiptStatus evaluates records and receipts for the full cell, independently of list pagination.
func (p *Postgres) ZeroReceiptStatus(ctx context.Context, scope workflow.Scope) (workflow.ZeroReceiptScopeStatus, error) {
	var result workflow.ZeroReceiptScopeStatus
	err := p.Pool.QueryRow(ctx, `SELECT
	EXISTS(SELECT 1 FROM inspection_records record WHERE record.semester_id=$1::uuid AND record.week_id=$2::uuid
	 AND record.department_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid AND record.inspection_type_id=$4::uuid
	 AND record.attribution_mode<>'ADMINISTRATOR' AND record.deleted_at IS NULL),
	EXISTS(SELECT 1 FROM department_submissions receipt WHERE receipt.semester_id=$1::uuid AND receipt.week_id=$2::uuid
	 AND receipt.department_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid AND receipt.inspection_type_id=$4::uuid
	 AND receipt.submission_kind='ZERO_RECORD' AND receipt.status='CONFIRMED' AND receipt.zero_receipt_state='ACTIVE'
	 AND NOT EXISTS(SELECT 1 FROM inspection_records draft WHERE draft.semester_id=receipt.semester_id AND draft.week_id=receipt.week_id
	   AND draft.department_id IS NOT DISTINCT FROM receipt.department_id AND draft.inspection_type_id=receipt.inspection_type_id
	   AND draft.attribution_mode<>'ADMINISTRATOR' AND draft.status='DRAFT' AND draft.deleted_at IS NULL AND draft.locked_by_report_id IS NULL)),
	EXISTS(SELECT 1 FROM department_submissions receipt WHERE receipt.semester_id=$1::uuid AND receipt.week_id=$2::uuid
	 AND receipt.department_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid AND receipt.inspection_type_id=$4::uuid
	 AND receipt.submission_kind='ZERO_RECORD' AND receipt.status IN ('PENDING_REVIEW','RETURNED') AND receipt.zero_receipt_state<>'INVALIDATED'),
	EXISTS(SELECT 1 FROM department_submissions receipt WHERE receipt.semester_id=$1::uuid AND receipt.week_id=$2::uuid
	 AND receipt.department_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid AND receipt.inspection_type_id=$4::uuid
	 AND receipt.submission_kind='ZERO_RECORD' AND receipt.zero_receipt_state='INVALIDATED')`,
		scope.SemesterID, scope.WeekID, scope.DepartmentID, scope.InspectionTypeID).Scan(
		&result.HasEffectiveRecords, &result.HasActiveReceipt, &result.HasPendingReceipt, &result.HasInvalidatedReceipt)
	return result, err
}

func (p *Postgres) AcademicYearIDForScope(ctx context.Context, scope workflow.Scope) (string, error) {
	var academicYearID string
	err := p.Pool.QueryRow(ctx, `SELECT year.id::text FROM semesters sem
	 JOIN academic_years year ON year.id=sem.academic_year_id
	 JOIN semester_weeks week ON week.semester_id=sem.id
	 JOIN departments department ON department.id=$3::uuid
	 JOIN inspection_types inspection_type ON inspection_type.id=$4::uuid
	 JOIN department_inspection_scopes scope ON scope.department_id=department.id AND scope.inspection_type_id=inspection_type.id
	 WHERE sem.id=$1::uuid AND week.id=$2::uuid AND sem.enabled AND week.enabled AND year.enabled
	 AND department.enabled AND inspection_type.enabled AND scope.enabled AND scope.can_review`,
		scope.SemesterID, scope.WeekID, scope.DepartmentID, scope.InspectionTypeID).Scan(&academicYearID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", workflow.ErrSubmissionScope
	}
	return academicYearID, err
}

func (p *Postgres) GetDepartmentBatch(ctx context.Context, access workflow.ViewAccess, id string) (workflow.Submission, error) {
	args := []any{id}
	visible := submissionVisibilitySQL(access, &args)
	// Only return display fields from immutable submission snapshots.
	detailSelect := submissionColumns + `,
      (SELECT jsonb_agg(jsonb_build_object('revision',h.revision_no,'rows',(
        SELECT COALESCE(jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
        'id',entry#>>'{record,id}','学生',NULLIF(entry#>>'{record,student_name_snapshot}',''),
        '学号',NULLIF(entry#>>'{record,student_no_snapshot}',''),'班级',NULLIF(entry#>>'{record,class_name_snapshot}',''),
        '日期',COALESCE(entry#>>'{record,inspection_date}',to_char((entry#>>'{record,occurred_at}')::timestamptz AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD')),
        '课程',COALESCE(entry->>'courseName',CASE WHEN entry#>>'{attendanceDetails,course_id}' IS NOT NULL THEN '提交时未保存课程名称' END),
        '检查对象',entry->>'objectName','检查区域',entry->>'areaName',
        '年级',NULLIF(entry#>>'{record,grade_snapshot}',''),'轮次',entry#>>'{record,inspection_round}',
        '缺勤次数',entry#>>'{morningDetails,absence_count}',
        '周倍数',COALESCE(entry#>>'{attendanceDetails,penalty_multiplier}',entry#>>'{eveningSelfStudyDetails,penalty_multiplier}'),
        '违纪计入次数',COALESCE(entry#>>'{attendanceDetails,penalty_count}',entry#>>'{eveningSelfStudyDetails,penalty_count}',entry#>>'{attendanceDetails,penalty_hours}'),
        '节次',COALESCE(entry#>>'{attendanceDetails,period_text}',entry#>>'{eveningSelfStudyDetails,period_text}'),
        '缺课节次数',CASE WHEN inspection_type.code='ATTENDANCE_RATE' THEN entry#>>'{attendanceDetails,absence_hours}' END,
        '结果',CASE hygiene->>'result' WHEN 'QUALIFIED' THEN '合格' WHEN 'UNQUALIFIED' THEN '不合格' WHEN 'EXCELLENT' THEN '优秀' END,
        '原因',COALESCE(entry->>'reasonLabel',hygiene->>'reason_code'),'情况',NULLIF(hygiene->>'description',''),'备注',NULLIF(entry#>>'{record,remark}',''),
        '责任班级',(SELECT string_agg(x->>'label','、') FROM jsonb_array_elements(entry->'responsibleClasses') x),
        '责任学生',(SELECT string_agg(x->>'label','、') FROM jsonb_array_elements(entry->'responsibleStudents') x),
        '责任寝室',(SELECT string_agg(x->>'label','、') FROM jsonb_array_elements(entry->'responsibleDormitories') x)
        )) ORDER BY ord),'[]'::jsonb)
        FROM jsonb_array_elements(h.records_snapshot) WITH ORDINALITY AS entries(entry,ord)
        CROSS JOIN LATERAL (SELECT COALESCE(NULLIF(entry->'dormitoryHygieneDetails','null'),NULLIF(entry->'classroomHygieneDetails','null'),entry->'publicDormitoryHygieneDetails') AS hygiene) details
      )) ORDER BY h.revision_no DESC) FROM department_submission_revisions h WHERE h.submission_id=ds.id AND h.record_ids <@ rev.record_ids)
     ` + submissionTables + ` JOIN inspection_types inspection_type ON inspection_type.id=ds.inspection_type_id`
	if access.MobileOnly {
		editable := inspectionBaseSQL(inspection.MutationAccess{MobileOnly: true, ActorID: access.ActorID, Unrestricted: access.Unrestricted, Permissions: access.Permissions}, "mutate", &args)
		detailSelect = submissionHeader + `
 (SELECT jsonb_agg(jsonb_build_object(
 'id',ir.id,'rowVersion',ir.row_version,'status',ir.status,
 'studentName',coalesce(nullif(ir.student_name_snapshot,''),(SELECT string_agg(rs.student_name_snapshot,'、' ORDER BY rs.student_id) FROM inspection_responsibility_students rs WHERE rs.record_id=ir.id)),
 'className',coalesce(nullif(ir.class_name_snapshot,''),(SELECT string_agg(rc.class_name_snapshot,'、' ORDER BY rc.class_id) FROM inspection_responsibility_classes rc WHERE rc.record_id=ir.id)),
 'date',coalesce(ir.inspection_date,(ir.occurred_at AT TIME ZONE 'Asia/Shanghai')::date),
 'period',coalesce(ad.period_text,esd.period_text),'result',coalesce(dh.result,ch.result,pdh.result),
 'courseName',(SELECT name FROM courses WHERE id=ad.course_id),
 'objectName',COALESCE(
    (SELECT string_agg(b.name || ' ' || d.room_no,'、' ORDER BY d.id)
     FROM inspection_responsibility_dormitories rd JOIN dormitories d ON d.id=rd.dormitory_id
     JOIN dormitory_buildings b ON b.id=d.dormitory_building_id WHERE rd.record_id=ir.id),
    (SELECT b.name || ' ' || d.room_no FROM dormitories d JOIN dormitory_buildings b ON b.id=d.dormitory_building_id WHERE d.id=COALESCE(ld.dormitory_id,dh.dormitory_id)),
    (SELECT b.name || ' ' || c.room_no FROM classrooms c JOIN teaching_buildings b ON b.id=c.teaching_building_id WHERE c.id=COALESCE(ch.classroom_id,ad.classroom_id,esd.classroom_id))),
 'canEdit',(EXISTS(SELECT 1 FROM mobile_write_gates g WHERE g.inspection_type_id=ir.inspection_type_id AND g.enabled) AND ` + inspectionEditableSQL + ` AND ` + editable + ` AND COALESCE(ir.inspection_round,'')='' AND (ir.occurred_at IS NULL OR (ir.occurred_at AT TIME ZONE 'Asia/Shanghai')::time='00:00:00')
 AND COALESCE(dh.reason_code,ch.reason_code,pdh.reason_code,'')='' AND ch.area_id IS NULL AND pdh.area_id IS NULL
 AND (dh.record_id IS NULL AND ch.record_id IS NULL AND pdh.record_id IS NULL OR
 ((SELECT count(*) FROM inspection_responsibility_students rs WHERE rs.record_id=ir.id)=1
 AND (SELECT count(*) FROM inspection_responsibility_classes rc WHERE rc.record_id=ir.id)=1
 AND (pdh.record_id IS NULL OR (SELECT count(*) FROM inspection_responsibility_dormitories rd WHERE rd.record_id=ir.id)=1)))
)) ORDER BY ir.id)
 FROM inspection_records ir
 LEFT JOIN attendance_details ad ON ad.record_id=ir.id
 LEFT JOIN evening_self_study_details esd ON esd.record_id=ir.id
 LEFT JOIN late_return_details ld ON ld.record_id=ir.id
 LEFT JOIN dorm_hygiene_details dh ON dh.record_id=ir.id
 LEFT JOIN classroom_hygiene_details ch ON ch.record_id=ir.id
 LEFT JOIN public_dormitory_hygiene_details pdh ON pdh.record_id=ir.id
 WHERE ir.submission_id=ds.id AND ir.deleted_at IS NULL)` + submissionFooter + `,
 (SELECT jsonb_agg(jsonb_build_object('revisionNo',h.revision_no,'submittedAt',h.submitted_at,'records',
 (SELECT jsonb_agg(jsonb_build_object(
 'id',entry#>>'{record,id}','studentName',coalesce(nullif(entry#>>'{record,student_name_snapshot}',''),entry#>>'{responsibleStudents,0,label}'),
 'className',coalesce(nullif(entry#>>'{record,class_name_snapshot}',''),entry#>>'{responsibleClasses,0,label}'),
 'date',coalesce(entry#>>'{record,inspection_date}',to_char((entry#>>'{record,occurred_at}')::timestamptz AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD')),
 'courseName',entry->>'courseName','objectName',coalesce(entry->>'objectName',entry#>>'{responsibleDormitories,0,label}'),
 'period',coalesce(entry#>>'{attendanceDetails,period_text}',entry#>>'{eveningSelfStudyDetails,period_text}'),
 'result',coalesce(entry#>>'{dormitoryHygieneDetails,result}',entry#>>'{classroomHygieneDetails,result}',entry#>>'{publicDormitoryHygieneDetails,result}'),
 'rowVersion',entry#>'{record,row_version}')) FROM jsonb_array_elements(h.records_snapshot) entry))
 ORDER BY h.revision_no DESC) FROM department_submission_revisions h WHERE h.submission_id=ds.id)` + submissionTables
	}
	result, err := scanSubmission(p.Pool.QueryRow(ctx, detailSelect+` WHERE ds.id=$1 AND `+visible, args...), true)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflow.Submission{}, workflow.ErrSubmissionMissing
	}
	return result, err
}
