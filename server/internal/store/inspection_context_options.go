package store

import (
	"context"
	"errors"
	"fmt"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/permission"
	"github.com/jackc/pgx/v5"
)

// ListContextOptions projects only scopes with an authorized class in SQL.
// Historical records supply their original grade scope even after configuration changes.
func (p *Postgres) ListContextOptions(ctx context.Context, q inspection.ContextOptionQuery, a inspection.MutationAccess) (inspection.ContextOptionPage, error) {
	result := inspection.ContextOptionPage{EntryOptionPage: inspection.EntryOptionPage{Items: []inspection.EntryOption{}, Page: q.Page, PageSize: q.PageSize}}
	tx, err := p.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `SELECT id FROM inspection_types WHERE code=$1 AND ($2='view' OR enabled)`, q.TypeCode, q.Purpose).Scan(&result.InspectionTypeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, inspection.ErrInspectionRequest
	}
	if err != nil {
		return result, err
	}
	// Match the existing entry-options edit semantics: authorize the original
	// record before exposing any destination; management never permits creation.
	owner := a.ActorID
	if q.RecordID != "" {
		original, e := (&inspectionTx{tx: tx}).Read(ctx, q.RecordID, a, "mutate", false)
		if e != nil {
			return result, e
		}
		if !original.CanEdit {
			return result, inspection.ErrRecordNotEditable
		}
		if original.InspectionTypeID != result.InspectionTypeID {
			return result, inspection.ErrInspectionRequest
		}
		if !a.MobileOnly {
			owner = original.CreatedBy
		}
		if original.Status == inspection.RecordStatusReturned {
			if (q.SemesterID != "" && q.SemesterID != original.SemesterID) || (q.WeekID != "" && q.WeekID != original.WeekID) || (q.DepartmentID != "" && q.DepartmentID != original.DepartmentID) {
				return result, inspection.ErrScopeMismatch
			}
			q.SemesterID, q.WeekID, q.DepartmentID = original.SemesterID, original.WeekID, original.DepartmentID
		}
	}
	// Review options bind the result to the granting department and never expose records.
	a.RouteOptions = q.Purpose == "submit" || q.Purpose == "review"
	if a.RouteOptions {
		a.TargetDepartmentID = q.DepartmentID
	}
	mode := "read"
	if q.Purpose == "submit" {
		mode = "submit"
	}
	if q.Purpose == "review" {
		mode = "review"
	}
	if q.Purpose == "entry" {
		mode = "mutate"
		rules := make([]permission.EffectivePermission, 0, len(a.Permissions))
		for _, r := range a.Permissions {
			if r.Action == permission.ActionInspectionEnter || (q.RecordID != "" && r.Action == permission.ActionInspectionManage) {
				rules = append(rules, r)
			}
		}
		a.Permissions = rules
	}
	if q.Purpose == "view" && q.Kind == "weeks" && !a.Unrestricted {
		result.DefaultFilters, err = suggestedInspectionFilters(ctx, tx, q.SemesterID, result.InspectionTypeID, a.Permissions)
		if err != nil {
			return result, err
		}
	}
	args := []any{result.InspectionTypeID, owner}
	// Review options come only from configured review scopes. They expose calendar
	// and department metadata needed by the batch drawer without reading records.
	reviewCandidates := `SELECT c.id AS id,c.id AS class_id,g.name AS grade_snapshot,w.semester_id,w.id AS week_id,ds.inspection_type_id,ds.department_id,'DEPARTMENT'::varchar AS attribution_mode,$2::uuid AS created_by,NULL::varchar AS status,NULL::uuid AS submission_id
 FROM semester_weeks w JOIN semesters s ON s.id=w.semester_id JOIN academic_years y ON y.id=s.academic_year_id
 CROSS JOIN classes c JOIN grades g ON g.id=c.grade_id
 CROSS JOIN department_inspection_scopes ds JOIN departments d ON d.id=ds.department_id
 WHERE w.enabled AND s.enabled AND y.enabled AND c.enabled AND g.enabled AND d.enabled AND ds.enabled AND ds.can_review AND ds.inspection_type_id=$1::uuid`
	// Candidate entry scopes require enabled calendars, mappings and classes.
	entryCandidates := `SELECT c.id AS id,c.id AS class_id,g.name AS grade_snapshot,w.semester_id,w.id AS week_id,ds.inspection_type_id,ds.department_id,'DEPARTMENT'::varchar AS attribution_mode,$2::uuid AS created_by,NULL::varchar AS status,NULL::uuid AS submission_id
 FROM semester_weeks w JOIN semesters s ON s.id=w.semester_id JOIN academic_years y ON y.id=s.academic_year_id
 CROSS JOIN classes c JOIN grades g ON g.id=c.grade_id
 CROSS JOIN department_inspection_scopes ds JOIN departments d ON d.id=ds.department_id
 WHERE w.enabled AND s.enabled AND y.enabled AND c.enabled AND g.enabled AND d.enabled AND ds.enabled AND ds.can_enter AND ds.inspection_type_id=$1::uuid`
	entryCandidates += ` UNION ALL SELECT c.id,c.id,g.name,w.semester_id,w.id,$1::uuid,NULL::uuid,'COLLEGE'::varchar,$2::uuid,NULL::varchar AS status,NULL::uuid AS submission_id
 FROM semester_weeks w JOIN semesters s ON s.id=w.semester_id JOIN academic_years y ON y.id=s.academic_year_id
 CROSS JOIN classes c JOIN grades g ON g.id=c.grade_id
 WHERE w.enabled AND s.enabled AND y.enabled AND c.enabled AND g.enabled`
	candidates := entryCandidates
	if q.Purpose == "review" {
		candidates = reviewCandidates
	}
	if q.Purpose == "view" && !a.MobileOnly {
		candidates += ` UNION ALL SELECT id,class_id,grade_snapshot,semester_id,week_id,inspection_type_id,department_id,attribution_mode,created_by,status,submission_id FROM inspection_records WHERE inspection_type_id=$1::uuid AND deleted_at IS NULL AND class_id IS NOT NULL`
		if q.TypeCode == inspection.InspectionTypeDormitoryHygiene || q.TypeCode == inspection.InspectionTypeClassroomHygiene || q.TypeCode == inspection.InspectionTypePublicDormitoryHygiene {
			candidates += ` UNION ALL SELECT ir.id,rc.class_id,rc.grade_snapshot,ir.semester_id,ir.week_id,ir.inspection_type_id,ir.department_id,ir.attribution_mode,ir.created_by,ir.status,ir.submission_id
 FROM inspection_records ir JOIN inspection_responsibility_classes rc ON rc.record_id=ir.id
 WHERE ir.inspection_type_id=$1::uuid AND ir.deleted_at IS NULL`
		}
	}
	// Option enumeration is a scope question, not a record question. A confirmed-only
	// read view must still offer weeks and semesters that currently have no confirmed
	// records, otherwise the week disappears from the picker instead of showing an
	// empty list. Record visibility itself stays enforced by the list/read queries.
	optionAccess := a
	optionAccess.MobileOnly = false
	if a.MobileOnly && q.Purpose == "view" {
		optionAccess.RouteOptions = true
	}
	optionAccess.ConfirmedOnly = false
	optionAccess.Permissions = make([]permission.EffectivePermission, len(a.Permissions))
	for i, rule := range a.Permissions {
		rule.ConfirmedOnly = false
		optionAccess.Permissions[i] = rule
	}
	guard := inspectionAccessSQL(optionAccess, mode, &args)
	base := ` FROM (` + candidates + `) ir JOIN semesters sem ON sem.id=ir.semester_id JOIN academic_years y ON y.id=sem.academic_year_id JOIN semester_weeks w ON w.id=ir.week_id LEFT JOIN departments d ON d.id=ir.department_id JOIN classes c ON c.id=ir.class_id WHERE ` + guard
	if (a.MobileOnly && a.EntryDepartmentIDs != nil) || (q.Purpose == "entry" && len(a.EntryDepartmentIDs) > 0) {
		args = append(args, a.EntryDepartmentIDs)
		base += fmt.Sprintf(" AND ir.department_id::text=ANY($%d::text[])", len(args))
	}
	for _, filter := range []struct{ column, value string }{{"ir.semester_id", q.SemesterID}, {"ir.week_id", q.WeekID}, {"ir.department_id", q.DepartmentID}} {
		if filter.value != "" {
			args = append(args, filter.value)
			base += fmt.Sprintf(" AND %s=$%d::uuid", filter.column, len(args))
		}
	}
	if q.CollegeOnly {
		base += " AND ir.department_id IS NULL"
	}
	if q.Grade != "" {
		args = append(args, q.Grade)
		base += fmt.Sprintf(" AND ir.grade_snapshot=$%d", len(args))
	}
	// Class filters enumerate configured roster members even in empty weeks.
	if a.MobileOnly && (q.Kind == "classes" || q.Kind == "grades") {
		base += " AND academic_roster_allows_class(sem.academic_year_id,c.id,c.grade_id,c.major_id)"
	}
	columns := ""
	switch q.Kind {
	case "semesters":
		columns = "sem.id,y.name || ' / ' || sem.name AS label"
	case "weeks":
		columns = "w.id,'第' || w.week_no || '周（' || w.start_date::text || '—' || w.end_date::text || '）' AS label"
	case "departments":
		columns = fmt.Sprintf("COALESCE(d.id,'%s'::uuid) AS id,COALESCE(d.name,'管理员') AS label", inspection.CollegeDepartmentOptionID)
	case "classes":
		columns = "c.id,c.name AS label"
	case "grades":
		columns = "ir.grade_snapshot AS id,ir.grade_snapshot AS label"
	default:
		return result, inspection.ErrInspectionRequest
	}
	gradeColumn := "''::text AS grade"
	penaltyColumn := "NULL::smallint AS attendance_penalty_multiplier"
	if q.Kind == "weeks" {
		penaltyColumn = "w.attendance_penalty_multiplier"
	}
	if q.Kind == "classes" {
		// Permission checks above retain historical grade snapshots; display metadata
		// uses the current class grade so each class still has one unique option ID.
		gradeColumn = "(SELECT name FROM grades WHERE id=c.grade_id) AS grade"
	}
	calendar := a.MobileOnly && q.Kind == "semesters"
	if calendar {
		columns += ", (now() AT TIME ZONE 'Asia/Shanghai')::date BETWEEN sem.start_date AND sem.end_date"
	}
	tree := a.MobileOnly && q.Kind == "classes"
	if tree {
		columns += ",c.grade_id,c.major_id,COALESCE((SELECT name FROM faculties WHERE id=c.faculty_id),'') AS faculty_name,COALESCE((SELECT name FROM majors WHERE id=c.major_id),'') AS major_name"
	}
	selection := "SELECT DISTINCT " + columns + "," + gradeColumn + "," + penaltyColumn + base
	if err = tx.QueryRow(ctx, "SELECT count(*) FROM ("+selection+") options", args...).Scan(&result.Total); err != nil {
		return result, err
	}
	query := selection
	orderBy := "label,id"
	if tree {
		var orderJoin string
		if q.SemesterID != "" {
			args = append(args, q.SemesterID)
			orderJoin = fmt.Sprintf(` LEFT JOIN LATERAL (
				SELECT gm.sort_order AS major_order, rc.sort_order AS class_order
				FROM semesters sem_ord
				JOIN academic_year_roster_classes rc ON rc.academic_year_id=sem_ord.academic_year_id AND rc.class_id=options.id AND rc.grade_id=options.grade_id AND rc.major_id=options.major_id
				JOIN academic_year_roster_grade_majors gm ON gm.academic_year_id=rc.academic_year_id AND gm.grade_id=rc.grade_id AND gm.major_id=rc.major_id
				WHERE sem_ord.id=$%d::uuid
				LIMIT 1
			) ord ON true`, len(args))
		} else {
			orderJoin = ` LEFT JOIN LATERAL (
				SELECT gm.sort_order AS major_order, rc.sort_order AS class_order
				FROM academic_year_roster_classes rc
				JOIN academic_year_roster_grade_majors gm ON gm.academic_year_id=rc.academic_year_id AND gm.grade_id=rc.grade_id AND gm.major_id=rc.major_id
				JOIN academic_years ay ON ay.id=rc.academic_year_id
				WHERE rc.class_id=options.id AND rc.grade_id=options.grade_id AND rc.major_id=options.major_id AND ay.enabled
				ORDER BY ay.start_date DESC, ay.name DESC
				LIMIT 1
			) ord ON true`
		}
		query = "SELECT options.id,options.label,options.faculty_name,options.major_name,options.grade,options.attendance_penalty_multiplier FROM (" + selection + ") options" + orderJoin
		orderBy = mobileClassOrderBySQL("options.grade", "COALESCE(ord.major_order,2147483647)", "options.faculty_name", "options.major_name", "COALESCE(ord.class_order,2147483647)", "options.label", "options.id")
	}
	args = append(args, q.PageSize, (q.Page-1)*q.PageSize)
	rows, err := tx.Query(ctx, query+fmt.Sprintf(" ORDER BY %s LIMIT $%d OFFSET $%d", orderBy, len(args)-1, len(args)), args...)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var option inspection.EntryOption
		if calendar {
			err = rows.Scan(&option.ID, &option.Label, &option.CurrentSemester, &option.Grade, &option.AttendancePenaltyMultiplier)
		} else if tree {
			err = rows.Scan(&option.ID, &option.Label, &option.FacultyName, &option.MajorName, &option.Grade, &option.AttendancePenaltyMultiplier)
			option.ClassName = option.Label
		} else {
			err = rows.Scan(&option.ID, &option.Label, &option.Grade, &option.AttendancePenaltyMultiplier)
		}
		if err != nil {
			rows.Close()
			return result, err
		}
		result.Items = append(result.Items, option)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}
