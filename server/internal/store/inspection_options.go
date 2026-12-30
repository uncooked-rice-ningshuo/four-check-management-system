package store

import (
	"context"
	"fmt"

	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/permission"
	"github.com/jackc/pgx/v5"
)

// ListEntryOptions filters candidate classes in SQL before joining student or course data.
// The synthetic record scope reuses the authoritative permission predicate.
func (p *Postgres) ListEntryOptions(ctx context.Context, q inspection.EntryOptionQuery, a inspection.MutationAccess) (inspection.EntryOptionPage, error) {
	result := inspection.EntryOptionPage{Items: []inspection.EntryOption{}, Page: q.Page, PageSize: q.PageSize}
	tx, err := p.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	t := &inspectionTx{tx: tx}
	input := inspection.InspectionInput{SemesterID: q.SemesterID, WeekID: q.WeekID, InspectionTypeID: q.InspectionTypeID, DepartmentID: q.DepartmentID}
	scope, err := t.Context(ctx, input)
	if err != nil {
		return result, err
	}
	if scope.TypeCode != inspection.InspectionTypeAttendance && scope.TypeCode != inspection.InspectionTypeUnattended && scope.TypeCode != inspection.InspectionTypeEveningSelfStudy && scope.TypeCode != inspection.InspectionTypeLateReturn && scope.TypeCode != inspection.InspectionTypeMorning && scope.TypeCode != inspection.InspectionTypeDormitoryHygiene && scope.TypeCode != inspection.InspectionTypeClassroomHygiene && scope.TypeCode != inspection.InspectionTypePublicDormitoryHygiene {
		return result, inspection.ErrInspectionRequest
	}
	if scope.TypeCode == inspection.InspectionTypeMorning && q.Kind != "classes" && q.Kind != "students" {
		return result, inspection.ErrInspectionRequest
	}
	if (scope.TypeCode == inspection.InspectionTypeAttendance || scope.TypeCode == inspection.InspectionTypeUnattended) && q.Kind != "classes" && q.Kind != "students" && q.Kind != "courses" && q.Kind != "classrooms" {
		return result, inspection.ErrInspectionRequest
	}
	if scope.TypeCode == inspection.InspectionTypeEveningSelfStudy && q.Kind != "classes" && q.Kind != "students" && q.Kind != "classrooms" {
		return result, inspection.ErrInspectionRequest
	}
	if scope.TypeCode == inspection.InspectionTypeLateReturn && q.Kind != "classes" && q.Kind != "students" && q.Kind != "dormitories" && q.Kind != "dormitory-objects" && q.Kind != "dormitory-areas" && q.Kind != "dormitory-buildings" {
		return result, inspection.ErrInspectionRequest
	}
	if scope.TypeCode == inspection.InspectionTypeDormitoryHygiene && q.Kind != "classes" && q.Kind != "students" && q.Kind != "dormitory-objects" && q.Kind != "dormitory-areas" && q.Kind != "dormitory-buildings" && q.Kind != "situation-snippets" {
		return result, inspection.ErrInspectionRequest
	}
	if scope.TypeCode == inspection.InspectionTypeClassroomHygiene && q.Kind != "classes" && q.Kind != "students" && q.Kind != "classroom-objects" && q.Kind != "situation-snippets" {
		return result, inspection.ErrInspectionRequest
	}
	if scope.TypeCode == inspection.InspectionTypePublicDormitoryHygiene && q.Kind != "classes" && q.Kind != "students" && q.Kind != "responsible-dormitories" && q.Kind != "dormitory-areas" && q.Kind != "dormitory-buildings" && q.Kind != "situation-snippets" {
		return result, inspection.ErrInspectionRequest
	}
	owner := a.ActorID
	if q.RecordID != "" {
		original, e := t.Read(ctx, q.RecordID, a, "mutate", false)
		if e != nil {
			return result, e
		}
		if !original.CanEdit {
			return result, inspection.ErrRecordNotEditable
		}
		if original.InspectionTypeID != q.InspectionTypeID {
			return result, inspection.ErrInspectionRequest
		}
		if !a.MobileOnly {
			owner = original.CreatedBy
		}
		if original.Status == inspection.RecordStatusReturned && (q.SemesterID != original.SemesterID || q.WeekID != original.WeekID || q.DepartmentID != original.DepartmentID) {
			return result, inspection.ErrScopeMismatch
		}
	} else {
		// Management grants permit editing, never creating a new inspection.
		rules := make([]permission.EffectivePermission, 0, len(a.Permissions))
		for _, rule := range a.Permissions {
			if rule.Action == permission.ActionInspectionEnter {
				rules = append(rules, rule)
			}
		}
		a.Permissions = rules
	}
	args := []any{q.SemesterID, q.WeekID, q.InspectionTypeID, q.DepartmentID, owner}
	mobileOnly := a.MobileOnly
	a.MobileOnly = false // synthetic options, original record checked above
	guard := inspectionAccessSQL(a, "mutate", &args)
	base := ` FROM classes c JOIN grades g ON g.id=c.grade_id
	 LEFT JOIN faculties f ON f.id=c.faculty_id
	 LEFT JOIN majors m ON m.id=c.major_id
 JOIN semesters sem ON sem.id=$1::uuid
 CROSS JOIN LATERAL (SELECT c.id AS id,c.id AS class_id,g.name AS grade_snapshot,
 $1::uuid AS semester_id,$2::uuid AS week_id,$3::uuid AS inspection_type_id,NULLIF($4,'')::uuid AS department_id,
 CASE WHEN NULLIF($4,'') IS NULL THEN 'COLLEGE' ELSE 'DEPARTMENT' END AS attribution_mode,$5::uuid AS created_by) ir `
	where := ` WHERE c.enabled AND g.enabled AND academic_roster_allows_class(sem.academic_year_id,c.id,c.grade_id,c.major_id) AND ` + guard
	if q.ClassID != "" {
		args = append(args, q.ClassID)
		where += fmt.Sprintf(" AND c.id=$%d::uuid", len(args))
	}
	var columns string
	switch q.Kind {
	case "classes":
		columns = "c.id,c.name || '（' || CASE WHEN right(g.name, 1) = '级' THEN g.name ELSE g.name || '级' END || COALESCE(' · ' || f.name,'') || COALESCE(' · ' || m.name,'') || '）' AS label"
		if mobileOnly {
			base += " LEFT JOIN academic_year_roster_classes rc ON rc.academic_year_id=sem.academic_year_id AND rc.class_id=c.id AND rc.grade_id=c.grade_id AND rc.major_id=c.major_id"
			base += " LEFT JOIN academic_year_roster_grade_majors gm ON gm.academic_year_id=rc.academic_year_id AND gm.grade_id=rc.grade_id AND gm.major_id=rc.major_id"
			columns += ",g.name AS grade_name,c.name AS class_name,COALESCE(f.name,'') AS faculty_name,COALESCE(m.name,'') AS major_name,COALESCE(gm.sort_order,2147483647) AS major_order,COALESCE(rc.sort_order,2147483647) AS class_order"
		}
	case "students":
		base += " JOIN students s ON s.class_id=c.id "
		where += " AND s.enabled"
		// A selected dormitory narrows students to its current members and
		// returns the class so entry can derive the responsibility class.
		if q.DormitoryID != "" {
			args = append(args, q.DormitoryID)
			where += fmt.Sprintf(" AND s.dormitory_id=$%d::uuid", len(args))
		}
		columns = "s.id,s.name || '（' || s.student_no || '，' || c.name || '）' AS label,s.class_id AS class_id,c.name AS class_name"
		if mobileOnly {
			columns = "s.id,s.name || '（尾号' || right(s.student_no,4) || '，' || c.name || '）' AS label,s.class_id AS class_id,c.name AS class_name,length(s.student_no) AS student_no_len,s.student_no AS student_no"
			if q.Keyword != "" {
				args = append(args, q.Keyword)
				where += fmt.Sprintf(" AND (strpos(s.name,$%d)>0 OR right(s.student_no,4)=$%d)", len(args), len(args))
			}
		}
	case "courses":
		// A course is a label in the inspection record; its options do not depend
		// on a selected class, date, classroom, semester schedule, or period.
		base += " CROSS JOIN courses co "
		where += " AND co.enabled"
		if q.Keyword != "" {
			args = append(args, q.Keyword)
			where += fmt.Sprintf(" AND co.name ILIKE '%%' || $%d || '%%'", len(args))
		}
		columns = "co.id,co.name AS label"
	case "classrooms":
		base += " CROSS JOIN classrooms cr JOIN teaching_buildings b ON b.id=cr.teaching_building_id "
		where += " AND cr.enabled AND b.enabled"
		columns = "cr.id,b.name || ' ' || cr.room_no AS label"
	case "dormitories":
		// Late-return writes require the student's assigned dormitory; never offer
		// the whole housing catalog or rooms belonging to an unrelated student.
		base += " JOIN students s ON s.class_id=c.id JOIN dormitories d ON d.id=s.dormitory_id JOIN dormitory_buildings b ON b.id=d.dormitory_building_id JOIN dormitory_areas da ON da.id=b.dormitory_area_id "
		args = append(args, q.StudentID)
		where += fmt.Sprintf(" AND s.id=$%d::uuid AND s.enabled AND d.enabled AND b.enabled AND da.enabled", len(args))
		columns = "d.id,da.name || ' ' || b.name || ' ' || d.room_no AS label"
	case "dormitory-areas":
		base += " CROSS JOIN dormitory_areas da "
		where += " AND da.enabled"
		columns = "da.id,da.name AS label"
	case "dormitory-buildings":
		base += " CROSS JOIN dormitory_buildings b JOIN dormitory_areas da ON da.id=b.dormitory_area_id "
		where += " AND b.enabled AND da.enabled"
		args = append(args, q.DormitoryAreaID)
		where += fmt.Sprintf(" AND da.id=$%d::uuid", len(args))
		columns = "b.id,b.name AS label"
	case "dormitory-objects":
		// A hygiene record is scoped by every selected responsibility class.
		// The object itself need not currently house a particular student.
		base += " CROSS JOIN dormitories d JOIN dormitory_buildings b ON b.id=d.dormitory_building_id JOIN dormitory_areas da ON da.id=b.dormitory_area_id "
		where += " AND d.enabled AND b.enabled AND da.enabled"
		if q.DormitoryAreaID != "" {
			args = append(args, q.DormitoryAreaID)
			where += fmt.Sprintf(" AND b.dormitory_area_id=$%d::uuid", len(args))
		}
		if q.DormitoryBuildingID != "" {
			args = append(args, q.DormitoryBuildingID)
			where += fmt.Sprintf(" AND d.dormitory_building_id=$%d::uuid", len(args))
		}
		// The area and building are chosen separately, so the room list only
		// needs the room number inside the already narrowed building.
		columns = "d.id,d.room_no AS label"
	case "situation-snippets":
		args = append(args, scope.TypeCode+"_SITUATION_SNIPPET")
		base += fmt.Sprintf(" JOIN dictionary_types dt ON dt.code=$%d JOIN dictionary_items di ON di.type_id=dt.id ", len(args))
		where += " AND dt.enabled AND di.enabled"
		columns = "di.value AS id,di.label AS label,di.sort_order AS order_hint"
	case "classroom-objects":
		base += " CROSS JOIN classrooms cr JOIN teaching_buildings b ON b.id=cr.teaching_building_id "
		where += " AND cr.enabled AND b.enabled"
		columns = "cr.id,b.name || ' ' || cr.room_no AS label"
	case "responsible-dormitories":
		base += " JOIN dormitories d ON true JOIN dormitory_buildings b ON b.id=d.dormitory_building_id JOIN dormitory_areas da ON da.id=b.dormitory_area_id "
		where += " AND d.enabled AND b.enabled AND da.enabled"
		if q.DormitoryAreaID != "" {
			args = append(args, q.DormitoryAreaID)
			where += fmt.Sprintf(" AND b.dormitory_area_id=$%d::uuid", len(args))
		}
		if q.DormitoryBuildingID != "" {
			args = append(args, q.DormitoryBuildingID)
			where += fmt.Sprintf(" AND d.dormitory_building_id=$%d::uuid", len(args))
		}
		columns = "d.id,d.room_no AS label"
	default:
		return result, inspection.ErrInspectionRequest
	}
	selection := "SELECT DISTINCT " + columns + base + where
	if err = tx.QueryRow(ctx, "SELECT count(*) FROM ("+selection+") options", args...).Scan(&result.Total); err != nil {
		return result, err
	}
	listQuery := selection
	orderBy := "label,id"
	if q.Kind == "situation-snippets" {
		listQuery = "SELECT id,label,order_hint FROM (" + selection + ") options"
		orderBy = "order_hint,id"
	} else if mobileOnly && q.Kind == "classes" {
		listQuery = "SELECT id,label,grade_name,class_name,faculty_name,major_name FROM (" + selection + ") options"
		orderBy = mobileClassOrderBySQL("grade_name", "major_order", "faculty_name", "major_name", "class_order", "class_name", "id")
	} else if mobileOnly && q.Kind == "students" {
		listQuery = "SELECT id,label,class_id,class_name FROM (" + selection + ") options"
		orderBy = "student_no_len ASC,student_no ASC,id ASC"
	}
	args = append(args, q.PageSize, (q.Page-1)*q.PageSize)
	rows, err := tx.Query(ctx, listQuery+fmt.Sprintf(" ORDER BY %s LIMIT $%d OFFSET $%d", orderBy, len(args)-1, len(args)), args...)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var option inspection.EntryOption
		switch q.Kind {
		case "situation-snippets":
			var orderHint int
			err = rows.Scan(&option.ID, &option.Label, &orderHint)
		case "classes":
			if mobileOnly {
				err = rows.Scan(&option.ID, &option.Label, &option.Grade, &option.ClassName, &option.FacultyName, &option.MajorName)
			} else {
				err = rows.Scan(&option.ID, &option.Label)
			}
		case "students":
			err = rows.Scan(&option.ID, &option.Label, &option.ClassID, &option.ClassName)
		default:
			err = rows.Scan(&option.ID, &option.Label)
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

// mobileClassOrderBySQL sorts mobile class options newest-grade first, then by the
// configured academic-year roster major/class order, falling back to natural Chinese/Arabic
// class numbers when a historical academic year has no explicit roster order.
func mobileClassOrderBySQL(gradeCol, majorOrderExpr, facultyCol, majorCol, classOrderExpr, classCol, idCol string) string {
	gradeDigits := fmt.Sprintf("regexp_replace(%s, '[^0-9]', '', 'g')", gradeCol)
	gradeNum := fmt.Sprintf("CASE WHEN %[1]s ~ '^[0-9]{1,9}$' THEN (%[1]s)::int ELSE -1 END", gradeDigits)
	prefix := fmt.Sprintf("regexp_replace(%s, '([0-9]+|[〇零一二两三四五六七八九十]+)\\s*班?$', '')", classCol)
	rawTok := fmt.Sprintf("translate(COALESCE(substring(%s FROM '([0-9]+|[〇零一二两三四五六七八九十]+)\\s*班?$'), ''), '〇零一二两三四五六七八九', '001223456789')", classCol)
	naturalNum := fmt.Sprintf(`CASE
		WHEN %[1]s ~ '^[0-9]+$' AND length(%[1]s) <= 9 THEN (%[1]s)::int
		WHEN %[1]s = '十' THEN 10
		WHEN %[1]s ~ '^十[0-9]$' THEN 10 + right(%[1]s, 1)::int
		WHEN %[1]s ~ '^[0-9]十$' THEN left(%[1]s, 1)::int * 10
		WHEN %[1]s ~ '^[0-9]十[0-9]$' THEN left(%[1]s, 1)::int * 10 + right(%[1]s, 1)::int
		ELSE 2147483647
	END`, rawTok)
	return fmt.Sprintf(
		"%s DESC,%s DESC,%s ASC,%s ASC,%s ASC,%s ASC,%s ASC,%s ASC,%s ASC,%s ASC",
		gradeNum, gradeCol, majorOrderExpr, facultyCol, majorCol, classOrderExpr, prefix, naturalNum, classCol, idCol,
	)
}
