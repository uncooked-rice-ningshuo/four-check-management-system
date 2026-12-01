package store

import (
	"context"
	"fmt"
	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/reporting"
)

// IssueDisciplineNumbers serializes manual issuance, including retries that overlap a batch.
func (p *Postgres) IssueDisciplineNumbers(ctx context.Context, all bool, ids []string, meta audit.Metadata) (int, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(74085)"); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `SELECT d.id::text,n.issue_number,cal.semester_id,cal.label,cal.matches
 FROM discipline_cases d LEFT JOIN discipline_issue_numbers n ON n.case_id=d.id
 LEFT JOIN discipline_rule_current cur ON true
 LEFT JOIN discipline_rule_groups g ON g.version_id=cur.version_id AND g.group_key=d.group_key
 LEFT JOIN LATERAL (SELECT min(s.id::text) AS semester_id,count(*) AS matches,min(concat(extract(year from y.start_date)::int,'-',(extract(year from y.start_date)::int+1),'-',CASE s.code WHEN 'FIRST' THEN '1' WHEN 'SECOND' THEN '2' END)) AS label
 FROM semesters s JOIN academic_years y ON y.id=s.academic_year_id WHERE (d.decided_at AT TIME ZONE 'Asia/Shanghai')::date BETWEEN s.start_date AND s.end_date AND s.code IN ('FIRST','SECOND')) cal ON true
 WHERE d.status='APPROVED' AND (($1 AND n.case_id IS NULL) OR d.id::text=ANY($2::text[]))
 ORDER BY cal.semester_id,g.sort_order NULLS LAST,d.group_key,d.decided_at,d.id FOR UPDATE OF d`, all, ids)
	if err != nil {
		return 0, err
	}
	type candidate struct{ id, semester, label string }
	var pending []candidate
	found := 0
	for rows.Next() {
		found++
		var id string
		var number, semester, label *string
		var matches int
		if err = rows.Scan(&id, &number, &semester, &label, &matches); err != nil {
			rows.Close()
			return 0, err
		}
		if number != nil {
			continue
		}
		if matches != 1 || semester == nil || label == nil {
			rows.Close()
			return 0, reporting.ErrInvalidReportRequest
		}
		pending = append(pending, candidate{id, *semester, *label})
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, err
	}
	if !all && found != len(ids) {
		return 0, reporting.ErrInvalidReportRequest
	}
	for _, c := range pending {
		var serial int
		err = tx.QueryRow(ctx, `INSERT INTO discipline_issue_counters(semester_id,last_number) VALUES($1,1) ON CONFLICT(semester_id) DO UPDATE SET last_number=discipline_issue_counters.last_number+1 RETURNING last_number`, c.semester).Scan(&serial)
		if err != nil {
			return 0, err
		}
		number := fmt.Sprintf("院学发〔%s〕%d号", c.label, serial)
		if _, err = tx.Exec(ctx, `INSERT INTO discipline_issue_numbers(case_id,semester_id,serial_number,issue_number) VALUES($1,$2,$3,$4)`, c.id, c.semester, serial, number); err != nil {
			return 0, err
		}
		if err = insertAuditTx(ctx, tx, meta, audit.Entry{Action: "DISCIPLINE_NUMBER_ISSUED", ResourceType: "discipline_case", ResourceID: c.id, After: map[string]string{"issueNumber": number}}); err != nil {
			return 0, err
		}
	}
	return len(pending), tx.Commit(ctx)
}
