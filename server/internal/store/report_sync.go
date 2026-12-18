package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/reporting"
	"four-check-management-system/server/internal/studentremoval"
	"github.com/jackc/pgx/v5"
)

// Callers lock the weekly report before reading either source. Include the
// application revision so withdrawal and reapproval invalidate an old preview.
func readSyncPool(ctx context.Context, tx pgx.Tx, reportID, base string) ([]reporting.SyncItem, string, error) {
	rows, err := tx.Query(ctx, `WITH pool AS (
 SELECT id,record_id,'manual' AS source,reason,changes,'[]'::jsonb AS periods,'' AS student,0 AS stamp,base_version_id
 FROM report_sync_items WHERE report_id=$1 AND synced_version_id IS NULL AND cancelled_at IS NULL
 UNION ALL
 SELECT id,inspection_record_id,'application','学生申请', '[]'::jsonb,approved_periods,student_id::text,row_version,$2::uuid
 FROM student_removal_applications WHERE report_id=$1 AND status='APPROVED')
 SELECT p.id::text,p.record_id::text,p.source,p.reason,p.changes,p.periods,p.student,p.stamp,p.base_version_id::text,
 COALESCE(r.included_data_json->>'studentName','') FROM pool p LEFT JOIN weekly_report_version_records r
 ON r.report_version_id=$2 AND r.inspection_record_id=p.record_id ORDER BY p.source DESC,p.id`, reportID, base)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	items := []reporting.SyncItem{}
	h := sha256.New()
	fmt.Fprint(h, base)
	for rows.Next() {
		var x reporting.SyncItem
		var version string
		if err := rows.Scan(&x.ID, &x.RecordID, &x.Source, &x.Reason, &x.Changes, &x.Periods, &x.StudentID, &x.Stamp, &version, &x.Name); err != nil {
			return nil, "", err
		}
		if version != base {
			return nil, "", reporting.ErrReportVersionConflict
		}
		fmt.Fprintf(h, "/%s/%d", x.ID, x.Stamp)
		items = append(items, x)
	}
	return items, hex.EncodeToString(h.Sum(nil)), rows.Err()
}

func mergePool(items []reporting.SyncItem, removals map[string][]reporting.SyncItem) []reporting.CorrectionRecordInput {
	var result []reporting.CorrectionRecordInput
	index := map[string]int{}
	for _, item := range items {
		i, seen := index[item.RecordID]
		if !seen {
			i = len(result)
			index[item.RecordID] = i
			result = append(result, reporting.CorrectionRecordInput{RecordID: item.RecordID, Reason: item.Reason})
		}
		if item.Source == "manual" {
			result[i].Changes = item.Changes
			result[i].Reason = item.Reason
		} else {
			removals[item.RecordID] = append(removals[item.RecordID], item)
		}
	}
	return result
}

func reduceSnapshot(data map[string]any, item reporting.SyncItem) (bool, error) {
	conflict := reporting.ErrReportVersionConflict
	if data["typeCode"] == inspection.InspectionTypeAttendance {
		d, ok := data["details"].(map[string]any)
		if !ok || len(item.Periods) == 0 {
			return false, conflict
		}
		period, _ := d["period"].(string)
		original, err := studentremoval.ParsePeriods(period)
		if err != nil {
			return false, conflict
		}
		remaining := []string{}
		for _, n := range original {
			if !slices.Contains(item.Periods, n) {
				remaining = append(remaining, strconv.Itoa(n))
			}
		}
		if len(remaining)+len(item.Periods) != len(original) {
			return false, conflict
		}
		if len(remaining) > 0 {
			if refs, ok := data["responsibleStudents"].([]any); ok && len(refs) > 1 {
				return false, conflict
			}
			d["period"] = strings.Join(remaining, "、")
			if len(remaining) > 1 && remaining[0] != "" {
				start, _ := strconv.Atoi(remaining[0])
				end, _ := strconv.Atoi(remaining[len(remaining)-1])
				if end-start+1 == len(remaining) {
					d["period"] = remaining[0] + "-" + remaining[len(remaining)-1]
				}
			}
			d["absenceHours"] = len(remaining)
			if multiplier, ok := d["penaltyMultiplier"].(float64); ok {
				d["penaltyHours"] = float64(len(remaining)) * multiplier
			} else if d["penaltyHours"] != nil {
				return false, conflict
			}
			return false, nil
		}
	}
	refs, _ := data["responsibleStudents"].([]any)
	if len(refs) == 0 {
		return true, nil
	}
	for i, raw := range refs {
		ref, ok := raw.(map[string]any)
		if !ok || ref["id"] != item.StudentID {
			continue
		}
		data["responsibleStudents"] = slices.Delete(refs, i, i+1)
		return len(refs) == 1, nil
	}
	return false, conflict
}

func commitPoolEdit(ctx context.Context, tx pgx.Tx, state reporting.ReportState, metadata audit.Metadata, input reporting.AddReportCorrectionInput) (reporting.ReportCorrectionResult, error) {
	result := reporting.ReportCorrectionResult{Report: state}
	err := insertAuditTx(ctx, tx, metadata, audit.Entry{Action: audit.ActionReportCorrectionAdded, ResourceType: "weeklyReport", ResourceID: state.ID, After: map[string]any{"poolAction": input.PoolAction, "itemId": input.ItemID, "count": len(input.Records)}, CreatedAt: time.Now().UTC()})
	if err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	return result, tx.Commit(ctx)
}

func checkNoPool(ctx context.Context, tx pgx.Tx, id string) error {
	var active bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM report_sync_items WHERE report_id=$1 AND synced_version_id IS NULL AND cancelled_at IS NULL) OR EXISTS(SELECT 1 FROM student_removal_applications WHERE report_id=$1 AND status='APPROVED')`, id).Scan(&active); err != nil {
		return err
	}
	if active {
		return reporting.ErrReportVersionConflict
	}
	return nil
}

// Source regeneration can replace manual edits. Never resurrect a student's
// settled responsibility when a different department submits additional data.
func carryRemovalDecisions(ctx context.Context, tx pgx.Tx, reportID string, version int, content *reporting.ReportVersionContent, records map[string]reporting.ReportRecordSnapshot, sources []reportSourceRecord) error {
	rows, err := tx.Query(ctx, `SELECT a.inspection_record_id::text,ds.inspection_type_id::text,COALESCE(ds.department_id::text,''),
 old.source_submission_id::text,old.source_revision_no,old.record_version,cur.included_data_json,v.content_json->'corrections'
 FROM student_removal_applications a
 JOIN student_removal_submissions s ON s.application_id=a.id AND s.version=a.submission_version
 JOIN weekly_report_version_records old ON old.report_version_id=s.publication_version_id AND old.inspection_record_id=a.inspection_record_id
 JOIN department_submissions ds ON ds.id=old.source_submission_id
 JOIN weekly_report_versions v ON v.report_id=a.report_id AND v.version_no=$2
 LEFT JOIN weekly_report_version_records cur ON cur.report_version_id=v.id AND cur.inspection_record_id=a.inspection_record_id
 WHERE a.report_id=$1 AND a.status IN ('APPLIED','PUBLISHED') ORDER BY a.id`, reportID, version)
	if err != nil {
		return err
	}
	defer rows.Close()
	affected := map[string]bool{}
	sourceByID := map[string]reportSourceRecord{}
	for _, source := range sources {
		sourceByID[source.ID] = source
	}
	for rows.Next() {
		var id, kind, department, submission string
		var revision, recordVersion int
		var raw, corrections []byte
		if err := rows.Scan(&id, &kind, &department, &submission, &revision, &recordVersion, &raw, &corrections); err != nil {
			return err
		}
		if len(affected) == 0 {
			var previous []reporting.ReportCorrectionSummary
			if err := json.Unmarshal(corrections, &previous); err != nil {
				return err
			}
			for _, summary := range previous {
				if summary.ApplicationID != "" {
					content.Corrections = append(content.Corrections, summary)
				}
			}
		}
		if affected[id] {
			continue
		}
		affected[id] = true
		snapshot, present := records[id]
		if !present {
			continue
		}
		source := sourceByID[id]
		if source.SubmissionID != submission || source.RevisionNo != revision || source.RowVersion != recordVersion {
			return reporting.ErrReportSourceChanged
		}
		if raw != nil {
			var record reporting.Record
			if err := json.Unmarshal(raw, &record); err != nil {
				return err
			}
			snapshot.Record = record
			records[id] = snapshot
			continue
		}
		found := false
		for i, row := range content.Rows {
			if row.DepartmentID == department && row.InspectionTypeID == kind && row.RecordCount > 0 {
				content.Rows[i].RecordCount--
				content.ConfirmedRecordCount--
				found = true
				break
			}
		}
		if !found {
			return reporting.ErrReportVersionConflict
		}
		delete(records, id)
	}
	return rows.Err()
}

func authorizePoolReplay(ctx context.Context, tx pgx.Tx, state reporting.ReportState, year string, rules []permission.EffectivePermission, action string) error {
	var raw []byte
	if err := tx.QueryRow(ctx, "SELECT content_json FROM weekly_report_versions WHERE report_id=$1 AND version_no=$2", state.ID, state.VersionNo).Scan(&raw); err != nil {
		return err
	}
	var content reporting.ReportVersionContent
	if err := json.Unmarshal(raw, &content); err != nil {
		return err
	}
	for _, row := range content.Rows {
		if !permission.AllowsWholeScope(rules, action, permission.Scope{AcademicYearID: year, SemesterID: state.SemesterID, WeekID: state.WeekID, InspectionTypeID: row.InspectionTypeID, DepartmentID: row.DepartmentID}) {
			return reporting.ErrForbidden
		}
	}
	return nil
}

func removalSummary(data map[string]any, excluded bool) string {
	if excluded {
		return "已核减整条记录"
	}
	if data["typeCode"] == inspection.InspectionTypeAttendance {
		d, _ := data["details"].(map[string]any)
		return fmt.Sprintf("第%v节，%v学时", d["period"], d["absenceHours"])
	}
	refs, _ := data["responsibleStudents"].([]any)
	return fmt.Sprintf("保留责任人数 %d", max(1, len(refs)))
}

// mergePeriodEdits treats both sources as reductions against the same
// baseline. An unrelated manual edit must never silently change the person
// whose application is being applied, or overwrite a calculated penalty.
func mergePeriodEdits(original string, data map[string]any, changes []reporting.ReportCorrectionChange, removal reporting.SyncItem) (bool, error) {
	conflict := reporting.ErrReportVersionConflict
	var hours, penalty *float64
	for _, change := range changes {
		switch change.Field {
		case "studentName", "studentNumber", "details.date", "currentCourseName", "details.time", "currentDormitoryName":
			return false, conflict
		case "details.absenceHours", "details.penaltyHours":
			var n float64
			if json.Unmarshal(change.AfterValue, &n) != nil || string(change.AfterValue) == "null" {
				return false, conflict
			}
			if change.Field == "details.absenceHours" {
				hours = &n
			} else {
				penalty = &n
			}
		}
	}
	if data["typeCode"] != inspection.InspectionTypeAttendance {
		return reduceSnapshot(data, removal)
	}
	details, ok := data["details"].(map[string]any)
	if !ok {
		return false, conflict
	}
	edited, _ := details["period"].(string)
	if edited != original {
		before, err := studentremoval.ParsePeriods(original)
		if err != nil {
			return false, conflict
		}
		after, err := studentremoval.ParsePeriods(edited)
		if err != nil {
			return false, conflict
		}
		for _, n := range after {
			if !slices.Contains(before, n) {
				return false, conflict
			}
		}
		for _, n := range before {
			if !slices.Contains(after, n) && !slices.Contains(removal.Periods, n) {
				removal.Periods = append(removal.Periods, n)
			}
		}
		details["period"] = original
	}
	omit, err := reduceSnapshot(data, removal)
	if err != nil {
		return false, err
	}
	var actual, weighted float64
	if !omit {
		n, ok := details["absenceHours"].(int)
		if !ok {
			return false, conflict
		}
		actual = float64(n)
		weighted, _ = details["penaltyHours"].(float64)
	}
	if hours != nil && *hours != actual || penalty != nil && *penalty != weighted {
		return false, conflict
	}
	return omit, nil
}
