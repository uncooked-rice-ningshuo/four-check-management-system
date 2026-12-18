package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/reporting"
	"four-check-management-system/server/internal/studentremoval"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (p *Postgres) PublishReportVersion(ctx context.Context, actor, report string, in studentremoval.PublishInput, meta audit.Metadata) error {
	if _, err := uuid.Parse(report); err != nil {
		return studentremoval.ErrInvalidRequest
	}
	if _, err := uuid.Parse(in.VersionID); err != nil {
		return studentremoval.ErrInvalidRequest
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var rowVersion int
	var status string
	err = tx.QueryRow(ctx, `SELECT row_version,status FROM weekly_reports WHERE id=$1::uuid FOR UPDATE`, report).Scan(&rowVersion, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return studentremoval.ErrNotFound
	}
	if err != nil {
		return err
	}
	if rowVersion != in.RowVersion || status == reporting.ReportStatusFinalized {
		return studentremoval.ErrConflict
	}
	var exists bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM weekly_report_versions v JOIN weekly_reports wr ON wr.id=v.report_id AND wr.current_version=v.version_no WHERE v.id=$1::uuid AND v.report_id=$2::uuid)`, in.VersionID, report).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return studentremoval.ErrNotFound
	}
	var previous string
	err = tx.QueryRow(ctx, `SELECT report_version_id::text FROM weekly_report_publications WHERE report_id=$1::uuid`, report).Scan(&previous)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO weekly_report_publications(report_id,report_version_id,published_by) VALUES($1,$2,$3) ON CONFLICT(report_id) DO UPDATE SET report_version_id=EXCLUDED.report_version_id,published_by=EXCLUDED.published_by,published_at=now()`, report, in.VersionID, actor)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE weekly_reports SET row_version=row_version+1,updated_by=$2::uuid,updated_at=now() WHERE id=$1::uuid`, report, actor); err != nil {
		return err
	}
	if err = insertAuditTx(ctx, tx, meta, audit.Entry{Action: audit.Action("REPORT_PUBLICATION_CHANGED"), ResourceType: "weeklyReport", ResourceID: report, Before: map[string]any{"versionId": previous}, After: map[string]any{"versionId": in.VersionID}, CreatedAt: time.Now().UTC()}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) DecideRemovalApplication(ctx context.Context, actor, report, id, action string, in studentremoval.DecisionInput, meta audit.Metadata) error {
	if _, err := uuid.Parse(report); err != nil {
		return studentremoval.ErrInvalidRequest
	}
	if _, err := uuid.Parse(id); err != nil {
		return studentremoval.ErrInvalidRequest
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var reportStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM weekly_reports WHERE id=$1::uuid FOR UPDATE`, report).Scan(&reportStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return studentremoval.ErrNotFound
	}
	if err != nil {
		return err
	}
	if reportStatus == reporting.ReportStatusFinalized {
		return studentremoval.ErrConflict
	}
	var oldStatus, description, studentID string
	var version, submissionVersion int
	var requestRaw, oldRaw, currentRaw, draftRaw []byte
	err = tx.QueryRow(ctx, `SELECT a.status,a.row_version,a.submission_version,a.student_id::text,s.description,s.periods::text,old.included_data_json::text,current.included_data_json::text,draft.included_data_json::text
 FROM student_removal_applications a JOIN student_removal_submissions s ON s.application_id=a.id AND s.version=a.submission_version
 JOIN weekly_report_version_records old ON old.report_version_id=s.publication_version_id AND old.inspection_record_id=a.inspection_record_id
 JOIN weekly_report_publications pub ON pub.report_id=a.report_id
 LEFT JOIN weekly_report_version_records current ON current.report_version_id=pub.report_version_id AND current.inspection_record_id=a.inspection_record_id
 JOIN weekly_reports wr ON wr.id=a.report_id JOIN weekly_report_versions draft_version ON draft_version.report_id=wr.id AND draft_version.version_no=wr.current_version
 LEFT JOIN weekly_report_version_records draft ON draft.report_version_id=draft_version.id AND draft.inspection_record_id=a.inspection_record_id
 WHERE a.id=$1::uuid AND a.report_id=$2::uuid FOR UPDATE OF a`, id, report).Scan(&oldStatus, &version, &submissionVersion, &studentID, &description, &requestRaw, &oldRaw, &currentRaw, &draftRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return studentremoval.ErrNotFound
	}
	if err != nil {
		return err
	}
	if oldStatus != studentremoval.Pending || version != in.Version || submissionVersion != in.SubmissionVersion {
		return studentremoval.ErrConflict
	}
	var oldRecord reporting.Record
	if err = json.Unmarshal(oldRaw, &oldRecord); err != nil {
		return err
	}
	// A stale or removed public item cannot be approved; rejection remains
	// available so an obsolete application cannot block finalization.
	if action == "approve" {
		if len(currentRaw) == 0 || len(draftRaw) == 0 {
			return studentremoval.ErrConflict
		}
		var oldMap, currentMap any
		if err = json.Unmarshal(oldRaw, &oldMap); err != nil {
			return err
		}
		if err = json.Unmarshal(currentRaw, &currentMap); err != nil {
			return err
		}
		oldCanonical, err := json.Marshal(oldMap)
		if err != nil {
			return err
		}
		currentCanonical, err := json.Marshal(currentMap)
		if err != nil {
			return err
		}
		var draftMap any
		if err = json.Unmarshal(draftRaw, &draftMap); err != nil {
			return err
		}
		draftCanonical, err := json.Marshal(draftMap)
		if err != nil {
			return err
		}
		if string(oldCanonical) != string(currentCanonical) || string(currentCanonical) != string(draftCanonical) {
			return studentremoval.ErrConflict
		}
	}
	var requested []int
	if err = json.Unmarshal(requestRaw, &requested); err != nil {
		return err
	}
	var original []int
	if oldRecord.Details.Period != "" {
		original, _ = studentremoval.ParsePeriods(oldRecord.Details.Period)
	}
	approved := []int{}
	next := studentremoval.Rejected
	reviewAction := "REJECT"
	if action == "approve" {
		if err = studentremoval.ValidateSubmission(oldRecord.TypeCode, description, original, requested, 0); err != nil {
			return err
		}
		next = studentremoval.Approved
		reviewAction = "APPROVE"
		if oldRecord.TypeCode == inspection.InspectionTypeAttendance {
			if len(in.Periods) == 0 {
				return studentremoval.ErrInvalidRequest
			}
			allowed := map[int]bool{}
			for _, n := range requested {
				allowed[n] = true
			}
			seen := map[int]bool{}
			for _, n := range in.Periods {
				if !allowed[n] || seen[n] {
					return studentremoval.ErrInvalidRequest
				}
				seen[n] = true
			}
			approved = in.Periods
		} else if len(in.Periods) > 0 {
			return studentremoval.ErrInvalidRequest
		}
	}
	approvedJSON, _ := json.Marshal(approved)
	_, err = tx.Exec(ctx, `UPDATE student_removal_applications SET status=$2,row_version=row_version+1,approved_periods=$3::jsonb,student_message=$4,updated_at=now() WHERE id=$1::uuid`, id, next, approvedJSON, in.StudentMessage)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO student_removal_reviews(id,application_id,submission_version,actor_id,action,reason,student_message,approved_periods) VALUES($1,$2,$3,$4,$5,$6,$7,$8::jsonb)`, uuid.NewString(), id, submissionVersion, actor, reviewAction, in.Reason, in.StudentMessage, approvedJSON)
	if err != nil {
		return err
	}
	if err = insertAuditTx(ctx, tx, meta, audit.Entry{Action: audit.Action("STUDENT_REMOVAL_REVIEWED"), ResourceType: "studentRemoval", ResourceID: id, Before: map[string]any{"status": oldStatus, "submissionVersion": submissionVersion}, After: map[string]any{"status": next, "approvedPeriods": approved, "reason": in.Reason}, CreatedAt: time.Now().UTC()}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) ListRemovalApplications(ctx context.Context, report string, filter studentremoval.ReviewFilter) (studentremoval.ReviewPage, error) {
	out := studentremoval.ReviewPage{Items: []studentremoval.ReviewItem{}, Page: filter.Page, PageSize: filter.PageSize}
	if _, err := uuid.Parse(report); err != nil {
		return out, studentremoval.ErrInvalidRequest
	}
	tx, err := p.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	// Build filter options across all pages of the authorized weekly report.
	const source = ` FROM student_removal_applications a JOIN student_removal_submissions s ON s.application_id=a.id AND s.version=a.submission_version JOIN weekly_report_version_records vr ON vr.report_version_id=s.publication_version_id AND vr.inspection_record_id=a.inspection_record_id
 JOIN weekly_report_versions pub ON pub.id=s.publication_version_id
 LEFT JOIN LATERAL (SELECT c->>'majorName' AS major,c->>'grade' AS grade
 FROM jsonb_array_elements(pub.content_json#>'{indicators,inputs,classes}') c
 WHERE c->>'classId'=vr.included_data_json->>'classId' LIMIT 1) roster ON true `
	const grade = `COALESCE(NULLIF(vr.included_data_json->>'grade',''),roster.grade,'')`
	var choices []byte
	if err = tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(DISTINCT jsonb_build_object(
 'classId',vr.included_data_json->>'classId','className',vr.included_data_json->>'className',
 'grade',`+grade+`,'majorName',COALESCE(roster.major,''))),'[]'::jsonb)
 `+source+` WHERE a.report_id=$1 AND vr.included_data_json->>'classId'<>''`, report).Scan(&choices); err != nil {
		return out, err
	}
	if err = json.Unmarshal(choices, &out.Classes); err != nil {
		return out, err
	}
	// Use exactly the displayed applicant identity for both count and page.
	const filtered = source + ` JOIN department_submission_revisions rev ON rev.submission_id=vr.source_submission_id AND rev.revision_no=vr.source_revision_no
 JOIN LATERAL (SELECT item FROM jsonb_array_elements(rev.records_snapshot) item WHERE item->'record'->>'id'=a.inspection_record_id::text LIMIT 1) snap ON true
 CROSS JOIN LATERAL (SELECT
 CASE WHEN snap.item->'record'->>'student_id'=a.student_id::text THEN snap.item->'record'->>'student_name_snapshot' ELSE (SELECT x->>'label' FROM jsonb_array_elements(COALESCE(snap.item->'responsibleStudents','[]'::jsonb)) x WHERE x->>'id'=a.student_id::text LIMIT 1) END AS name,
 CASE WHEN snap.item->'record'->>'student_id'=a.student_id::text THEN snap.item->'record'->>'student_no_snapshot' ELSE (SELECT x->>'studentNumber' FROM jsonb_array_elements(COALESCE(snap.item->'responsibleStudents','[]'::jsonb)) x WHERE x->>'id'=a.student_id::text LIMIT 1) END AS number) person
 WHERE a.report_id=$1::uuid AND ($2='' OR a.status=$2) AND ($3='' OR vr.included_data_json->>'typeCode'=$3)
 AND ($4='' OR vr.included_data_json->>'classId'=$4) AND ($5='' OR a.id::text=$5)
 AND (COALESCE(cardinality($6::text[]),0)=0 OR vr.included_data_json->>'classId'=ANY($6))
 AND ($7='' OR ` + grade + `=$7) AND ($8='' OR roster.major=$8)
 AND ($9::text='' OR strpos(person.name,$9)>0 OR strpos(person.number,$9)>0)`
	args := []any{report, filter.Status, filter.TypeCode, filter.ClassID, filter.ApplicationID, filter.ClassIDs, filter.Grade, filter.MajorName, filter.Keyword}
	if err = tx.QueryRow(ctx, "SELECT count(*) "+filtered, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT a.id::text,a.row_version,a.submission_version,a.status,a.student_message,s.description,s.periods::text,vr.included_data_json::text,person.name,person.number,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id::text) ORDER BY created_at,id) FROM student_removal_attachments WHERE application_id=a.id AND submission_version=a.submission_version AND expired_at IS NULL),'[]'::jsonb)::text
 `+filtered+` ORDER BY a.updated_at DESC,a.id LIMIT $10 OFFSET $11`, append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var item studentremoval.ReviewItem
		var req, raw, attachments []byte
		if err = rows.Scan(&item.ID, &item.Version, &item.SubmissionVersion, &item.Status, &item.StudentMessage, &item.Description, &req, &raw, &item.StudentName, &item.StudentNumber, &attachments); err != nil {
			rows.Close()
			return out, err
		}
		var frozen reporting.Record
		if err = json.Unmarshal(raw, &frozen); err != nil {
			rows.Close()
			return out, err
		}
		item.ClassName = frozen.ClassName
		item.InspectionTypeCode = frozen.TypeCode
		switch frozen.TypeCode {
		case inspection.InspectionTypeAttendance:
			item.InspectionTypeName = "旷课"
		case inspection.InspectionTypeMorning:
			item.InspectionTypeName = "早自习"
		case inspection.InspectionTypeEveningSelfStudy:
			item.InspectionTypeName = "晚自习"
		case inspection.InspectionTypeLateReturn:
			item.InspectionTypeName = "晚归"
		default:
			item.InspectionTypeName = frozen.TypeCode
		}
		item.OccurredAt = frozen.Details.Date
		item.CourseName = frozen.CurrentCourseName
		item.Classroom = frozen.CurrentClassroomName
		item.Dormitory = frozen.CurrentDormitoryName
		item.Periods = []int{}
		if periods, e := studentremoval.ParsePeriods(frozen.Details.Period); e == nil {
			item.Periods = periods
		}
		if err = json.Unmarshal(req, &item.RequestedPeriods); err != nil {
			rows.Close()
			return out, err
		}
		if err = json.Unmarshal(attachments, &item.Attachments); err != nil {
			rows.Close()
			return out, err
		}
		out.Items = append(out.Items, item)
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

func (p *Postgres) FindStaffRemovalAttachment(ctx context.Context, actor, report, id string, meta audit.Metadata) (string, string, error) {
	if _, err := uuid.Parse(report); err != nil {
		return "", "", studentremoval.ErrInvalidRequest
	}
	if _, err := uuid.Parse(id); err != nil {
		return "", "", studentremoval.ErrInvalidRequest
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback(ctx)
	var key, mime string
	err = tx.QueryRow(ctx, `SELECT t.object_key,t.content_type FROM student_removal_attachments t JOIN student_removal_applications a ON a.id=t.application_id AND a.submission_version=t.submission_version WHERE t.id=$1::uuid AND a.report_id=$2::uuid AND t.expired_at IS NULL`, id, report).Scan(&key, &mime)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", studentremoval.ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	if err = insertAuditTx(ctx, tx, meta, audit.Entry{Action: audit.Action("STUDENT_REMOVAL_ATTACHMENT_READ"), ResourceType: "studentRemovalAttachment", ResourceID: id, CreatedAt: time.Now().UTC()}); err != nil {
		return "", "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return key, mime, nil
}

// ListRemovalWeeks returns navigation metadata only; report contents retain
// their separate report-view authorization.
func (p *Postgres) ListRemovalWeeks(ctx context.Context) ([]studentremoval.ReportLocator, error) {
	rows, err := p.Pool.Query(ctx, `SELECT wr.id::text,wr.semester_id::text,wr.week_id::text,sem.name,w.week_no,wr.status,wr.current_version,wr.row_version,wr.updated_at,COALESCE(pub.report_version_id::text,''),v.id::text FROM weekly_reports wr JOIN semesters sem ON sem.id=wr.semester_id JOIN semester_weeks w ON w.id=wr.week_id JOIN weekly_report_versions v ON v.report_id=wr.id AND v.version_no=wr.current_version LEFT JOIN weekly_report_publications pub ON pub.report_id=wr.id ORDER BY w.start_date DESC,wr.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []studentremoval.ReportLocator{}
	for rows.Next() {
		var r studentremoval.ReportLocator
		if err = rows.Scan(&r.ID, &r.SemesterID, &r.WeekID, &r.SemesterName, &r.WeekNo, &r.Status, &r.VersionNo, &r.RowVersion, &r.UpdatedAt, &r.PublishedVersionID, &r.VersionID); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
