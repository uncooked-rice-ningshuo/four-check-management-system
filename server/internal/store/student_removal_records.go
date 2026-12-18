package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/reporting"
	"four-check-management-system/server/internal/studentremoval"
	"github.com/jackc/pgx/v5"
)

// StudentRecords selects by the identity frozen in the submitted revision,
// never by a name, current class, or current dormitory membership.
func (p *Postgres) StudentRecords(ctx context.Context, studentID string, page, size int, finalizedFilter ...bool) (studentremoval.RecordPage, error) {
	finalized := len(finalizedFilter) > 0 && finalizedFilter[0]
	out := studentremoval.RecordPage{Items: []studentremoval.Record{}, Page: page, PageSize: size}
	tx, err := p.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM weekly_report_publications)`).Scan(&out.Published); err != nil {
		return out, err
	}
	// Include configured terms even if the student has no published records.
	calendar, err := tx.Query(ctx, `SELECT s.id::text, y.name||' · '||s.name,
 CURRENT_DATE BETWEEN s.start_date AND s.end_date,
 ARRAY(SELECT week_no FROM semester_weeks WHERE semester_id=s.id AND enabled ORDER BY week_no)
 FROM semesters s JOIN academic_years y ON y.id=s.academic_year_id
 WHERE s.enabled AND y.enabled ORDER BY s.start_date DESC,s.id`)
	if err != nil {
		return out, err
	}
	out.Calendar, err = pgx.CollectRows(calendar, pgx.RowToStructByPos[studentremoval.CalendarTerm])
	if err != nil {
		return out, err
	}
	// Existing applications keep their original public snapshot when the item has
	// disappeared from the current publication, so their progress remains visible.
	source := `WITH current_items AS (
 SELECT wr.id AS report_id, p.report_version_id AS version_id, vr.inspection_record_id, vr.included_data_json, true AS current_item
 FROM weekly_report_publications p JOIN weekly_reports wr ON wr.id=p.report_id
 JOIN weekly_report_version_records vr ON vr.report_version_id=p.report_version_id
 JOIN department_submission_revisions rev ON rev.submission_id=vr.source_submission_id AND rev.revision_no=vr.source_revision_no
 WHERE NOT EXISTS (SELECT 1 FROM weekly_report_reviews f WHERE f.report_id=wr.id AND f.action='FINALIZED') AND EXISTS (SELECT 1 FROM jsonb_array_elements(rev.records_snapshot) snap
 WHERE snap->'record'->>'id'=vr.inspection_record_id::text AND
 ((snap->'record'->>'student_id'=$1 AND jsonb_array_length(COALESCE(snap->'responsibleStudents','[]'::jsonb))=0)
 OR EXISTS (SELECT 1 FROM jsonb_array_elements(COALESCE(snap->'responsibleStudents','[]'::jsonb)) person WHERE person->>'id'=$1 AND
 (vr.included_data_json->>'typeCode' NOT IN ('ATTENDANCE_RATE','MORNING_ATTENDANCE','EVENING_SELF_STUDY','LATE_RETURN') OR EXISTS (SELECT 1 FROM jsonb_array_elements(vr.included_data_json->'responsibleStudents') current_person WHERE current_person->>'id'=person->>'id')))))
 ), historical_items AS (
 SELECT a.report_id, sub.publication_version_id AS version_id, a.inspection_record_id, vr.included_data_json, false AS current_item
 FROM student_removal_applications a JOIN student_removal_submissions sub ON sub.application_id=a.id AND sub.version=a.submission_version
 JOIN weekly_report_version_records vr ON vr.report_version_id=sub.publication_version_id AND vr.inspection_record_id=a.inspection_record_id
 WHERE a.student_id=$1::uuid AND NOT EXISTS (SELECT 1 FROM weekly_report_reviews f WHERE f.report_id=a.report_id AND f.action='FINALIZED') AND NOT EXISTS (SELECT 1 FROM current_items c WHERE c.report_id=a.report_id AND c.inspection_record_id=a.inspection_record_id)
 ), items AS (SELECT * FROM current_items UNION ALL SELECT * FROM historical_items)
 `
	if finalized {
		// Match the ledger's latest finalized version per report, even if a newer correction is a draft.
		source = `WITH finals AS (
 SELECT DISTINCT ON (wr.id) wr.id AS report_id, v.id AS version_id
 FROM weekly_reports wr JOIN weekly_report_versions v ON v.report_id=wr.id
 JOIN weekly_report_reviews f ON f.report_version_id=v.id AND f.action='FINALIZED'
 ORDER BY wr.id,v.version_no DESC
), items AS (
 SELECT f.report_id,f.version_id,vr.inspection_record_id,vr.included_data_json,false AS current_item
 FROM finals f JOIN weekly_report_version_records vr ON vr.report_version_id=f.version_id
 JOIN department_submission_revisions rev ON rev.submission_id=vr.source_submission_id AND rev.revision_no=vr.source_revision_no
 WHERE (vr.included_data_json->>'typeCode' NOT IN ('CLASSROOM_HYGIENE','DORMITORY_HYGIENE','PUBLIC_DORMITORY_HYGIENE') OR vr.included_data_json->'details'->>'result'='UNQUALIFIED')
 AND EXISTS (SELECT 1 FROM jsonb_array_elements(rev.records_snapshot) snap
 WHERE snap->'record'->>'id'=vr.inspection_record_id::text AND
 ((snap->'record'->>'student_id'=$1 AND jsonb_array_length(COALESCE(snap->'responsibleStudents','[]'::jsonb))=0)
 OR EXISTS (SELECT 1 FROM jsonb_array_elements(COALESCE(snap->'responsibleStudents','[]'::jsonb)) person WHERE person->>'id'=$1
 AND (vr.included_data_json->>'typeCode' NOT IN ('ATTENDANCE_RATE','MORNING_ATTENDANCE','EVENING_SELF_STUDY','LATE_RETURN') OR NOT (vr.included_data_json ? 'responsibleStudents') OR EXISTS (SELECT 1 FROM jsonb_array_elements(vr.included_data_json->'responsibleStudents') current_person WHERE current_person->>'id'=person->>'id')))))
)`
	}
	if err = tx.QueryRow(ctx, source+`SELECT count(*) FROM items`, studentID).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, source+`SELECT i.inspection_record_id::text,i.version_id::text,wr.semester_id::text,ay.name||' · '||sem.name,(CURRENT_DATE BETWEEN sem.start_date AND sem.end_date AND sem.enabled),wr.week_id::text,w.week_no,
 i.included_data_json::text, COALESCE((SELECT name FROM inspection_types WHERE code=i.included_data_json->>'typeCode'),i.included_data_json->>'typeCode'), wr.status, i.current_item, EXISTS(SELECT 1 FROM weekly_report_reviews r WHERE r.report_id=wr.id AND r.action='FINALIZED'),
 COALESCE(a.id::text,''),COALESCE(a.row_version,0),COALESCE(a.status,''),COALESCE(sub.description,''),COALESCE(a.student_message,''),COALESCE(a.approved_periods,'[]'::jsonb),
 COALESCE(previous.included_data_json->'details'->>'period',''),
 EXISTS(SELECT 1 FROM student_removal_attachments e WHERE e.application_id=a.id AND e.submission_version=a.submission_version AND e.expired_at IS NOT NULL),COALESCE(sub.periods,'[]'::jsonb)::text,sub.submitted_at,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('id',att.id::text) ORDER BY att.created_at,att.id) FROM student_removal_attachments att WHERE att.application_id=a.id AND att.submission_version=a.submission_version AND att.expired_at IS NULL),'[]'::jsonb)::text
 FROM items i JOIN weekly_reports wr ON wr.id=i.report_id JOIN semesters sem ON sem.id=wr.semester_id JOIN semester_weeks w ON w.id=wr.week_id JOIN academic_years ay ON ay.id=sem.academic_year_id
 LEFT JOIN student_removal_applications a ON a.report_id=i.report_id AND a.inspection_record_id=i.inspection_record_id AND a.student_id=$1::uuid
 LEFT JOIN student_removal_submissions sub ON sub.application_id=a.id AND sub.version=a.submission_version
 LEFT JOIN weekly_report_version_records previous ON previous.report_version_id=sub.publication_version_id AND previous.inspection_record_id=i.inspection_record_id
 ORDER BY w.start_date DESC,i.inspection_record_id LIMIT $2 OFFSET $3`, studentID, size, (page-1)*size)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var rec studentremoval.Record
		var snapshot, periods, attachments []byte
		var week int
		var status, typeName, appID, appStatus, description, studentMessage string
		var version int
		var current, everFinalized bool
		var approved []int
		var original string
		var expired bool
		var submitted *time.Time
		if err = rows.Scan(&rec.ID, &rec.PublicationVersionID, &rec.SemesterID, &rec.SemesterName, &rec.CurrentSemester, &rec.WeekID, &week, &snapshot, &typeName, &status, &current, &everFinalized, &appID, &version, &appStatus, &description, &studentMessage, &approved, &original, &expired, &periods, &submitted, &attachments); err != nil {
			rows.Close()
			return out, err
		}
		var frozen reporting.Record
		if err = json.Unmarshal(snapshot, &frozen); err != nil {
			rows.Close()
			return out, err
		}
		rec.WeekName = fmt.Sprintf("第%d周", week)
		rec.InspectionTypeCode = frozen.TypeCode
		rec.ClassName = frozen.ClassName
		rec.CourseName = frozen.CurrentCourseName
		rec.Classroom = frozen.CurrentClassroomName
		rec.Dormitory = frozen.CurrentDormitoryName
		rec.OriginalHours = frozen.Details.AbsenceHours
		rec.Periods = []int{}
		switch frozen.TypeCode {
		case inspection.InspectionTypeAttendance:
			rec.InspectionTypeName = "旷课"
			if parsed, e := studentremoval.ParsePeriods(frozen.Details.Period); e == nil {
				rec.Periods = parsed
			}
		case inspection.InspectionTypeMorning:
			rec.InspectionTypeName = "早自习"
		case inspection.InspectionTypeEveningSelfStudy:
			rec.InspectionTypeName = "晚自习"
			rec.OriginalHours = new(float64)
			*rec.OriginalHours = 2
			rec.Periods = []int{9, 10}
		case inspection.InspectionTypeLateReturn:
			rec.InspectionTypeName = "晚归"
		default:
			rec.InspectionTypeName = typeName
		}
		if finalized {
			value := float64(1)
			unit := "次"
			present := true
			switch frozen.TypeCode {
			case inspection.InspectionTypeAttendance:
				unit = "学时"
				present = frozen.Details.PenaltyHours != nil
				if frozen.Details.PenaltyHours != nil {
					value = *frozen.Details.PenaltyHours
				}
			case inspection.InspectionTypeEveningSelfStudy, "UNATTENDED_CLASSROOM":
				present = frozen.Details.PenaltyCount != nil
				if frozen.Details.PenaltyCount != nil {
					value = float64(*frozen.Details.PenaltyCount)
				}
			case inspection.InspectionTypeMorning:
				present = frozen.Details.AbsenceCount != nil
				if frozen.Details.AbsenceCount != nil {
					value = float64(*frozen.Details.AbsenceCount)
				}
			}
			if present {
				rec.EffectiveAmount, rec.AmountUnit = &value, unit
			}
		}
		if frozen.Details.Date == "" {
			rows.Close()
			return out, fmt.Errorf("published record date missing")
		}
		rec.OccurredAt = frozen.Details.Date + "T00:00:00+08:00"
		supported := frozen.TypeCode == inspection.InspectionTypeMorning || frozen.TypeCode == inspection.InspectionTypeEveningSelfStudy || frozen.TypeCode == inspection.InspectionTypeLateReturn || (frozen.TypeCode == inspection.InspectionTypeAttendance && len(rec.Periods) > 0)
		rec.CanApply = !finalized && current && status != "FINALIZED" && !everFinalized && supported
		if appID != "" && !finalized {
			originalPeriods, _ := studentremoval.ParsePeriods(original)
			app := &studentremoval.Application{OriginalPeriods: originalPeriods, ApprovedPeriods: approved, ExpiredProof: expired, ID: appID, Version: version, Status: appStatus, Description: description, StudentMessage: studentMessage, Periods: []int{}, Attachments: []studentremoval.Attachment{}}
			if submitted == nil {
				rows.Close()
				return out, fmt.Errorf("submission time missing")
			}
			app.SubmittedAt = submitted.Format(time.RFC3339)
			if err = json.Unmarshal(periods, &app.Periods); err != nil {
				rows.Close()
				return out, err
			}
			if err = json.Unmarshal(attachments, &app.Attachments); err != nil {
				rows.Close()
				return out, err
			}
			rec.Application = app
		}
		out.Items = append(out.Items, rec)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}
