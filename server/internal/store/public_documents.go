package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/documentpreview"
	"four-check-management-system/server/internal/reporting"
	"four-check-management-system/server/internal/reportoutput"
)

// Documents uses the same eligibility predicate for listing, rendering and individual pages.
// For historical decisions without a frozen student ID, verify the original source identity.
func (p *Postgres) Documents(ctx context.Context, reports bool, student, id string, page, size int) ([]documentpreview.Item, int, error) {
	query := `SELECT d.id::text, '关于给予学生'||COALESCE(d.evidence->'tier'->>'name','')||'处分的决定',
 to_char(n.issued_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD'), n.issue_number, s.name,0,true,
 COALESCE(d.evidence->'tier'->>'name','处分'),md5(concat_ws(':','raster-v3',d.id,n.issue_number,n.issued_at,d.decided_at,COALESCE(b.template_id,cb.template_id))),count(*) over()
 FROM discipline_cases d JOIN discipline_issue_numbers n ON n.case_id=d.id JOIN semesters s ON s.id=d.semester_id
 LEFT JOIN discipline_tier_template_bindings b ON (b.rule_id,b.group_key,b.tier_code)=(d.rule_version_id,d.group_key,d.tier_code)
 LEFT JOIN discipline_rule_current c ON c.singleton=true
 LEFT JOIN discipline_tier_template_bindings cb ON b.template_id IS NULL AND (cb.rule_id,cb.group_key,cb.tier_code)=(c.version_id,d.group_key,d.tier_code)
 WHERE d.status='APPROVED' AND ($1='' OR d.id::text=$1)
 AND ($2='' OR COALESCE(d.evidence->'student'->>'id'=$2,
 EXISTS(SELECT 1 FROM jsonb_array_elements(d.evidence->'sources') src
 JOIN weekly_reports wr ON wr.semester_id=d.semester_id
 JOIN semester_weeks w ON w.id=wr.week_id AND w.week_no::text=src->>'week'
 JOIN weekly_report_versions v ON v.report_id=wr.id AND v.version_no::text=src->>'version'
 JOIN weekly_report_version_records r ON r.report_version_id=v.id AND r.inspection_record_id::text=src->>'record'
 JOIN department_submission_revisions rev ON rev.submission_id=r.source_submission_id AND rev.revision_no=r.source_revision_no
 JOIN students st ON st.student_no=d.student_number AND st.id::text=$2
 WHERE EXISTS(SELECT 1 FROM jsonb_array_elements(rev.records_snapshot) e WHERE e->'record'->>'id'=src->>'record' AND e->'record'->>'student_id'=$2)
 OR EXISTS(SELECT 1 FROM jsonb_array_elements(r.included_data_json->'responsibleStudents') a WHERE a->>'id'=$2)
 OR EXISTS(SELECT 1 FROM jsonb_array_elements(rev.records_snapshot) e
 CROSS JOIN LATERAL jsonb_array_elements(e->'responsibleStudents') a
 WHERE e->'record'->>'id'=src->>'record' AND a->>'id'=$2 AND a->>'studentNumber'=d.student_number
 -- Use the original collective responsibility only where finalized amounts can do the same.
 AND (r.included_data_json->>'typeCode' NOT IN ('ATTENDANCE_RATE','MORNING_ATTENDANCE','EVENING_SELF_STUDY','LATE_RETURN')
      OR NOT (r.included_data_json ? 'responsibleStudents'))))))
 ORDER BY n.issued_at DESC,d.id`
	if reports {
		query = `SELECT r.id::text,'第'||w.week_no||'周日常检查通报',to_char(p.published_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD'),'',s.name,w.week_no,
 EXISTS(SELECT 1 FROM weekly_report_reviews x WHERE x.report_id=r.id AND x.action='FINALIZED' AND x.report_version_id=v.id),
 '通报',md5(concat_ws(':','raster-v2',v.id,settings.version,dates.version)),count(*) over()
 FROM weekly_report_publications p JOIN weekly_reports r ON r.id=p.report_id JOIN weekly_report_versions v ON v.id=p.report_version_id
 JOIN semesters s ON s.id=r.semester_id JOIN semester_weeks w ON w.id=r.week_id
 LEFT JOIN report_output_settings settings ON settings.id=true LEFT JOIN report_output_week_dates dates ON dates.week_id=w.id
 WHERE ($1='' OR r.id::text=$1) AND $2='' AND NOT v.scope_limited ORDER BY p.published_at DESC,r.id`
	}
	rows, err := p.Pool.Query(ctx, query+" LIMIT $3 OFFSET $4", id, student, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []documentpreview.Item{}
	total := 0
	for rows.Next() {
		var d documentpreview.Item
		if err = rows.Scan(&d.ID, &d.Title, &d.Date, &d.Number, &d.SemesterName, &d.WeekNo, &d.Finalized, &d.TypeName, &d.Version, &total); err != nil {
			return nil, 0, err
		}
		items = append(items, d)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(items) == 0 && page > 1 {
		err = p.Pool.QueryRow(ctx, "SELECT count(*) FROM ("+query+") AS matches", id, student).Scan(&total)
	}
	return items, total, err
}

// DocumentWord renders the selected public version without invoking an admin export.
func (p *Postgres) DocumentWord(ctx context.Context, reports bool, d documentpreview.Item) ([]byte, error) {
	if !reports {
		var decision string
		err := p.Pool.QueryRow(ctx, `SELECT to_char(decided_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD') FROM discipline_cases WHERE id=$1 AND status='APPROVED'`, d.ID).Scan(&decision)
		if err != nil {
			return nil, err
		}
		input := reportoutput.DocumentRequest{IssueDate: d.Date, DecisionDate: decision, Variant: "letterhead"}
		preview, _, err := p.ProcessDisciplineDocument(ctx, d.ID, input, audit.Metadata{}, false)
		if err != nil {
			return nil, err
		}
		if len(preview.Missing) > 0 {
			return nil, fmt.Errorf("incomplete document")
		}
		date, err := time.ParseInLocation("2006-01-02", d.Date, time.FixedZone("UTC+8", 28800))
		if err != nil {
			return nil, err
		}
		input.IssueNumber = d.Number
		if err = preview.Fill(input, date); err != nil {
			return nil, err
		}
		return reportoutput.RenderDisciplineOutput(preview.Document, preview.Fields, date, input.Variant)
	}
	var v reporting.ReportVersion
	var raw []byte
	var semester, week string
	err := p.Pool.QueryRow(ctx, `SELECT v.id,v.content_json,r.semester_id,r.week_id FROM weekly_report_publications p JOIN weekly_report_versions v ON v.id=p.report_version_id JOIN weekly_reports r ON r.id=p.report_id WHERE r.id=$1 AND NOT v.scope_limited`, d.ID).Scan(&v.ID, &raw, &semester, &week)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &v.Content); err != nil {
		return nil, err
	}
	settings, err := p.GetOutputSettings(ctx)
	if err != nil {
		return nil, err
	}
	dates, err := p.GetWeekDate(ctx, semester, week)
	if err != nil {
		return nil, err
	}
	records, err := p.LoadReportOutputRecords(ctx, v.ID)
	if err != nil {
		return nil, err
	}
	return reportoutput.PublicWord(v.Content, records, settings, dates.IssueDate)
}

// AuditPreview records a successful view separately from management exports.
func (p *Postgres) AuditPreview(ctx context.Context, account, id, version string, page int) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO audit_logs(id,student_actor_id,action,resource_type,resource_id,after_json)
 VALUES(gen_random_uuid(),NULLIF($1,'')::uuid,'DOCUMENT_PREVIEW_VIEWED','document_preview',$2,jsonb_build_object('version',$3::text,'page',$4::int))`, account, id, version, page)
	return err
}
