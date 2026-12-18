package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/reporting"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type reportSourceRecord struct {
	ID             string
	RowVersion     int
	SubmissionID   string
	RevisionNo     int
	LockedReportID string
}

type reportVersionRecordSnapshot struct {
	ID     string
	Record reporting.Record
}

func loadReportVersionRecordSnapshots(ctx context.Context, tx pgx.Tx, versionID string) ([]reportVersionRecordSnapshot, error) {
	rows, err := tx.Query(ctx, `SELECT inspection_record_id::text,included_data_json::text
FROM weekly_report_version_records WHERE report_version_id=$1::uuid ORDER BY inspection_record_id`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]reportVersionRecordSnapshot, 0)
	for rows.Next() {
		var item reportVersionRecordSnapshot
		var recordJSON string
		if err := rows.Scan(&item.ID, &recordJSON); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(recordJSON), &item.Record); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// refreshReportIndicatorInputs re-reads the roster when the academic year moved
// on since the version was frozen. Corrections used to be pinned to the inputs of
// the version they amended, so enlarging the academic-year roster never surfaced
// the newly configured classes in a corrected attachment.
func refreshReportIndicatorInputs(ctx context.Context, tx pgx.Tx, content *reporting.ReportVersionContent) error {
	if content.Indicators == nil || content.Period.SemesterID == "" || content.Period.WeekID == "" {
		return nil
	}
	var current int
	err := tx.QueryRow(ctx, `SELECT year.version FROM academic_years year JOIN semesters sem ON sem.academic_year_id=year.id WHERE sem.id=$1::uuid`, content.Period.SemesterID).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if current == content.Indicators.Inputs.ReportGradeScopeVersion {
		return nil
	}
	inputs, err := reportIndicatorInputs(ctx, tx, content.Period.SemesterID, content.Period.WeekID, true)
	if err != nil {
		return err
	}
	content.Indicators.Inputs = inputs
	return nil
}

type reportZeroReceipt struct {
	ID               string
	RevisionNo       int
	DepartmentID     string
	InspectionTypeID string
}

// CreateReportDraft stores a count-and-details version and locks the exact
// confirmed records used by it in the same transaction.
func (p *Postgres) CreateReportDraft(ctx context.Context, command reporting.CreateReportDraftCommand) (reporting.ReportDraft, error) {
	if _, err := uuid.Parse(command.ReportID); err != nil {
		return reporting.ReportDraft{}, reporting.ErrInvalidReportRequest
	}
	if _, err := uuid.Parse(command.VersionID); err != nil {
		return reporting.ReportDraft{}, reporting.ErrInvalidReportRequest
	}
	if len(command.Cells) == 0 || command.ActorID == "" {
		return reporting.ReportDraft{}, reporting.ErrInvalidReportRequest
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return reporting.ReportDraft{}, err
	}
	defer tx.Rollback(ctx)

	var reportID, status string
	var currentVersion, rowVersion int
	var currentSourceFingerprint string
	err = tx.QueryRow(ctx, `SELECT wr.id::text,wr.status,wr.current_version,wr.row_version,COALESCE(version.source_fingerprint,'')
FROM weekly_reports wr LEFT JOIN weekly_report_versions version ON version.report_id=wr.id AND version.version_no=wr.current_version
	WHERE wr.semester_id=$1::uuid AND wr.week_id=$2::uuid FOR UPDATE OF wr`, command.Content.Period.SemesterID, command.Content.Period.WeekID).
		Scan(&reportID, &status, &currentVersion, &rowVersion, &currentSourceFingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		if command.ExpectedRowVersion != 0 {
			return reporting.ReportDraft{}, reporting.ErrReportVersionConflict
		}
		_, err = tx.Exec(ctx, `INSERT INTO weekly_reports(id,semester_id,week_id,status,current_version,row_version,created_by,updated_by)
 VALUES($1::uuid,$2::uuid,$3::uuid,'DRAFT',0,1,$4::uuid,$4::uuid)
 ON CONFLICT (semester_id,week_id) DO NOTHING`, command.ReportID, command.Content.Period.SemesterID,
			command.Content.Period.WeekID, command.ActorID)
		if err != nil {
			return reporting.ReportDraft{}, err
		}
		err = tx.QueryRow(ctx, `SELECT wr.id::text,wr.status,wr.current_version,wr.row_version,COALESCE(version.source_fingerprint,'')
FROM weekly_reports wr LEFT JOIN weekly_report_versions version ON version.report_id=wr.id AND version.version_no=wr.current_version
		WHERE wr.semester_id=$1::uuid AND wr.week_id=$2::uuid FOR UPDATE OF wr`, command.Content.Period.SemesterID, command.Content.Period.WeekID).
			Scan(&reportID, &status, &currentVersion, &rowVersion, &currentSourceFingerprint)
	}
	if err != nil {
		return reporting.ReportDraft{}, err
	}
	if (currentVersion == 0 && command.ExpectedRowVersion != 0) ||
		(currentVersion > 0 && command.ExpectedRowVersion != rowVersion) {
		return reporting.ReportDraft{}, reporting.ErrReportVersionConflict
	}
	if currentVersion > 0 {
		var manualPending bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM report_sync_items WHERE report_id=$1::uuid AND synced_version_id IS NULL AND cancelled_at IS NULL)`, reportID).Scan(&manualPending); err != nil {
			return reporting.ReportDraft{}, err
		}
		if manualPending {
			return reporting.ReportDraft{}, reporting.ErrReportVersionConflict
		}
	}
	if currentVersion > 0 && status != reporting.ReportStatusDraft && status != reporting.ReportStatusReturned &&
		status != reporting.ReportStatusFinalized {
		return reporting.ReportDraft{}, reporting.ErrInvalidReportTransition
	}
	if !command.AllowFinalizedRevision && status == reporting.ReportStatusFinalized {
		return reporting.ReportDraft{}, reporting.ErrForbidden
	}
	if status == reporting.ReportStatusFinalized {
		started, err := hasReportRevisionIntent(ctx, tx, reportID, currentVersion)
		if err != nil {
			return reporting.ReportDraft{}, err
		}
		if !started {
			return reporting.ReportDraft{}, reporting.ErrForbidden
		}
	}
	versionNo := currentVersion + 1
	rows := make([]reportSourceRecord, 0)
	recordSnapshots := make(map[string]reporting.ReportRecordSnapshot, len(command.Records))
	for _, snapshot := range command.Records {
		if snapshot.Record.ID == "" || snapshot.RowVersion < 1 {
			return reporting.ReportDraft{}, reporting.ErrInvalidReportRequest
		}
		if _, duplicate := recordSnapshots[snapshot.Record.ID]; duplicate {
			return reporting.ReportDraft{}, reporting.ErrInvalidReportRequest
		}
		recordSnapshots[snapshot.Record.ID] = snapshot
	}
	query, args := reportSourceQuery(command.Cells, command.Content.Period.SemesterID, command.Content.Period.WeekID)
	sourceRows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return reporting.ReportDraft{}, err
	}
	for sourceRows.Next() {
		var item reportSourceRecord
		if err := sourceRows.Scan(&item.ID, &item.RowVersion, &item.SubmissionID, &item.RevisionNo, &item.LockedReportID); err != nil {
			sourceRows.Close()
			return reporting.ReportDraft{}, err
		}
		rows = append(rows, item)
	}
	if err := sourceRows.Err(); err != nil {
		sourceRows.Close()
		return reporting.ReportDraft{}, err
	}
	sourceRows.Close()
	if len(rows) != len(recordSnapshots) || len(rows) != command.Content.ConfirmedRecordCount {
		return reporting.ReportDraft{}, reporting.ErrReportVersionConflict
	}

	zeroReceipts, err := queryReportZeroReceipts(ctx, tx, command.Cells, command.Content.Period.SemesterID, command.Content.Period.WeekID)
	if err != nil {
		return reporting.ReportDraft{}, err
	}
	zeroReceiptCounts := make(map[string]int, len(command.Content.Rows))
	fingerprintParts := make([]string, 0, len(rows)+len(zeroReceipts))
	for _, row := range rows {
		snapshot, exists := recordSnapshots[row.ID]
		if !exists || snapshot.RowVersion != row.RowVersion || snapshot.Record.RowVersion != row.RowVersion {
			return reporting.ReportDraft{}, reporting.ErrReportVersionConflict
		}
		if row.LockedReportID != "" && row.LockedReportID != reportID {
			return reporting.ReportDraft{}, reporting.ErrReportVersionConflict
		}
		fingerprintParts = append(fingerprintParts, reportRecordFingerprintPart(row))
	}
	for _, receipt := range zeroReceipts {
		key := receipt.DepartmentID + "\x00" + receipt.InspectionTypeID
		zeroReceiptCounts[key]++
		fingerprintParts = append(fingerprintParts, reportZeroReceiptFingerprintPart(receipt))
	}
	for _, row := range command.Content.Rows {
		if zeroReceiptCounts[row.DepartmentID+"\x00"+row.InspectionTypeID] != row.ZeroReceiptCount {
			return reporting.ReportDraft{}, reporting.ErrReportVersionConflict
		}
	}
	sort.Strings(fingerprintParts)
	fingerprint := sha256.Sum256([]byte(strings.Join(fingerprintParts, "\n")))
	fingerprintHex := hex.EncodeToString(fingerprint[:])
	if currentVersion > 0 && status == reporting.ReportStatusFinalized &&
		currentSourceFingerprint == fingerprintHex {
		return reporting.ReportDraft{}, reporting.ErrInvalidReportTransition
	}
	if currentVersion > 0 {
		if err := carryRemovalDecisions(ctx, tx, reportID, currentVersion, &command.Content, recordSnapshots, rows); err != nil {
			return reporting.ReportDraft{}, err
		}
	}
	if !command.Content.ScopeLimited {
		indicatorInputs, err := reportIndicatorInputs(ctx, tx, command.Content.Period.SemesterID, command.Content.Period.WeekID, true)
		if err != nil {
			return reporting.ReportDraft{}, err
		}
		indicatorRecords := make([]reporting.Record, 0, len(recordSnapshots))
		for _, snapshot := range command.Records {
			if revised, ok := recordSnapshots[snapshot.Record.ID]; ok {
				indicatorRecords = append(indicatorRecords, revised.Record)
			}
		}
		command.Content.Indicators, err = reporting.CalculateReportIndicators(indicatorInputs, command.Content.Rows, indicatorRecords)
		if err != nil {
			return reporting.ReportDraft{}, err
		}
		reporting.ApplyReportSourceStates(&command.Content)
	}
	contentJSON, err := json.Marshal(command.Content)
	if err != nil {
		return reporting.ReportDraft{}, err
	}
	createdAt := time.Now().UTC()
	_, err = tx.Exec(ctx, `INSERT INTO weekly_report_versions(
 id,report_id,version_no,content_json,source_fingerprint,forced_generation_reason,scope_limited,created_by,created_at)
 VALUES($1::uuid,$2::uuid,$3,$4::jsonb,$5,$6,$7,$8::uuid,$9)`, command.VersionID, reportID,
		versionNo, contentJSON, fingerprintHex, command.ForceReason, command.Content.ScopeLimited, command.ActorID, createdAt)
	if err != nil {
		return reporting.ReportDraft{}, err
	}
	for _, receipt := range zeroReceipts {
		if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_version_zero_receipts(report_version_id,submission_id,source_revision_no)
VALUES($1::uuid,$2::uuid,$3)`, command.VersionID, receipt.ID, receipt.RevisionNo); err != nil {
			return reporting.ReportDraft{}, err
		}
	}
	for _, row := range rows {
		snapshot := recordSnapshots[row.ID]
		tag, err := tx.Exec(ctx, `UPDATE inspection_records SET locked_by_report_id=$2::uuid
 WHERE id=$1::uuid AND row_version=$3 AND status='CONFIRMED' AND deleted_at IS NULL
 AND (locked_by_report_id IS NULL OR locked_by_report_id=$2::uuid)`, row.ID, reportID, row.RowVersion)
		if err != nil {
			return reporting.ReportDraft{}, err
		}
		if tag.RowsAffected() != 1 {
			return reporting.ReportDraft{}, reporting.ErrReportVersionConflict
		}
		if _, ok := recordSnapshots[row.ID]; !ok {
			continue
		}
		includedData, err := json.Marshal(snapshot.Record)
		if err != nil {
			return reporting.ReportDraft{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_version_records(
 report_version_id,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6::jsonb)`, command.VersionID, row.ID, row.SubmissionID,
			row.RevisionNo, row.RowVersion, includedData); err != nil {
			return reporting.ReportDraft{}, err
		}
	}
	// A regenerated source can invalidate an earlier approval. Preserve only
	// approvals whose original public responsibility and source revision are
	// identical; return all others to verification within this transaction.
	staleRows, err := tx.Query(ctx, `UPDATE student_removal_applications a SET status='PENDING',row_version=row_version+1,approved_periods='[]'::jsonb,updated_at=now()
 WHERE a.report_id=$1::uuid AND a.status='APPROVED' AND NOT EXISTS (
 SELECT 1 FROM student_removal_submissions s
 JOIN weekly_report_version_records old ON old.report_version_id=s.publication_version_id AND old.inspection_record_id=a.inspection_record_id
 JOIN weekly_report_version_records fresh ON fresh.report_version_id=$2::uuid AND fresh.inspection_record_id=a.inspection_record_id
 WHERE s.application_id=a.id AND s.version=a.submission_version
 AND old.source_submission_id=fresh.source_submission_id AND old.source_revision_no=fresh.source_revision_no AND old.record_version=fresh.record_version AND old.included_data_json=fresh.included_data_json)
 RETURNING a.id::text`, reportID, command.VersionID)
	if err != nil {
		return reporting.ReportDraft{}, err
	}
	staleIDs := []string{}
	for staleRows.Next() {
		var id string
		if err = staleRows.Scan(&id); err != nil {
			staleRows.Close()
			return reporting.ReportDraft{}, err
		}
		staleIDs = append(staleIDs, id)
	}
	err = staleRows.Err()
	staleRows.Close()
	if err != nil {
		return reporting.ReportDraft{}, err
	}
	for _, id := range staleIDs {
		if err = insertAuditTx(ctx, tx, command.Metadata, audit.Entry{Action: audit.Action("STUDENT_REMOVAL_APPROVAL_INVALIDATED"), ResourceType: "studentRemoval", ResourceID: id, Before: map[string]any{"status": "APPROVED"}, After: map[string]any{"status": "PENDING", "reason": "SOURCE_CHANGED", "reportVersionId": command.VersionID}, CreatedAt: createdAt}); err != nil {
			return reporting.ReportDraft{}, err
		}
	}
	updated, err := tx.Exec(ctx, `UPDATE weekly_reports SET status='DRAFT',current_version=$2,
 row_version=CASE WHEN current_version=0 THEN row_version ELSE row_version+1 END,
 finalized_by=NULL,finalized_at=NULL,
 updated_by=$3::uuid,updated_at=$4 WHERE id=$1::uuid`, reportID, versionNo, command.ActorID, createdAt)
	if err != nil {
		return reporting.ReportDraft{}, err
	}
	if updated.RowsAffected() != 1 {
		return reporting.ReportDraft{}, reporting.ErrReportNotFound
	}
	if err := insertAuditTx(ctx, tx, command.Metadata, audit.Entry{
		Action: audit.ActionReportDraftGenerated, ResourceType: "weeklyReport", ResourceID: reportID,
		Before: map[string]any{"status": status, "versionNo": currentVersion},
		After: map[string]any{"status": reporting.ReportStatusDraft, "versionNo": versionNo,
			"confirmedRecordCount": command.Content.ConfirmedRecordCount, "sourceFingerprint": fingerprintHex,
			"scopeLimited": command.Content.ScopeLimited, "forced": command.ForceReason != ""}, CreatedAt: createdAt,
	}); err != nil {
		return reporting.ReportDraft{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return reporting.ReportDraft{}, err
	}
	newRowVersion := rowVersion
	if currentVersion > 0 {
		newRowVersion++
	}
	return reporting.ReportDraft{ID: reportID, Status: reporting.ReportStatusDraft, RowVersion: newRowVersion,
		VersionNo: versionNo, Content: command.Content, CreatedAt: createdAt}, nil
}

func reportSourceQuery(cells []reporting.ReportCell, semesterID, weekID string) (string, []any) {
	args := []any{semesterID, weekID}
	cellPredicates := make([]string, 0, len(cells))
	for _, cell := range cells {
		args = append(args, cell.DepartmentID, cell.InspectionTypeID)
		departmentParam, typeParam := len(args)-1, len(args)
		cellPredicates = append(cellPredicates, fmt.Sprintf("(ds.department_id IS NOT DISTINCT FROM NULLIF($%d,'')::uuid AND ds.inspection_type_id=$%d::uuid)", departmentParam, typeParam))
	}
	query := `SELECT ir.id::text,ir.row_version,ds.id::text,rev.revision_no,COALESCE(ir.locked_by_report_id::text,'')
FROM department_submissions ds
JOIN department_submission_revisions rev ON rev.submission_id=ds.id AND rev.revision_no=ds.revision_no
JOIN LATERAL unnest(rev.record_ids) AS source_ids(record_id) ON true
JOIN inspection_records ir ON ir.id=source_ids.record_id AND ir.submission_id=ds.id
WHERE ds.semester_id=$1::uuid AND ds.week_id=$2::uuid AND ds.status='CONFIRMED'
 AND ds.submission_kind='RECORDS' AND ir.status='CONFIRMED' AND ir.deleted_at IS NULL
 AND (` + strings.Join(cellPredicates, " OR ") + `)
ORDER BY ir.id
FOR UPDATE OF ir`
	return query, args
}

func queryReportZeroReceipts(ctx context.Context, tx pgx.Tx, cells []reporting.ReportCell, semesterID, weekID string) ([]reportZeroReceipt, error) {
	args := []any{semesterID, weekID}
	cellPredicates := make([]string, 0, len(cells))
	for _, cell := range cells {
		args = append(args, cell.DepartmentID, cell.InspectionTypeID)
		departmentParam, typeParam := len(args)-1, len(args)
		cellPredicates = append(cellPredicates, fmt.Sprintf("(ds.department_id IS NOT DISTINCT FROM NULLIF($%d,'')::uuid AND ds.inspection_type_id=$%d::uuid)", departmentParam, typeParam))
	}
	query := `SELECT ds.id::text,ds.revision_no,COALESCE(ds.department_id::text,''),ds.inspection_type_id::text
FROM department_submissions ds
WHERE ds.semester_id=$1::uuid AND ds.week_id=$2::uuid AND ds.status='CONFIRMED' AND ds.submission_kind='ZERO_RECORD'
 AND ds.zero_receipt_state='ACTIVE'
 AND NOT EXISTS (SELECT 1 FROM inspection_records draft WHERE draft.semester_id=ds.semester_id AND draft.week_id=ds.week_id
   AND draft.department_id IS NOT DISTINCT FROM ds.department_id AND draft.inspection_type_id=ds.inspection_type_id
   AND draft.status='DRAFT' AND draft.deleted_at IS NULL AND draft.locked_by_report_id IS NULL AND draft.attribution_mode<>'ADMINISTRATOR')
 AND (` + strings.Join(cellPredicates, " OR ") + `)
ORDER BY ds.id
FOR UPDATE OF ds`
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	receipts := make([]reportZeroReceipt, 0)
	for rows.Next() {
		var receipt reportZeroReceipt
		if err := rows.Scan(&receipt.ID, &receipt.RevisionNo, &receipt.DepartmentID, &receipt.InspectionTypeID); err != nil {
			return nil, err
		}
		receipts = append(receipts, receipt)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return receipts, nil
}

func reportRecordFingerprintPart(record reportSourceRecord) string {
	return fmt.Sprintf("record:%s:%d:%s:%d", record.ID, record.RowVersion, record.SubmissionID, record.RevisionNo)
}

func reportZeroReceiptFingerprintPart(receipt reportZeroReceipt) string {
	return fmt.Sprintf("receipt:%s:%s:%s:%d", receipt.DepartmentID, receipt.InspectionTypeID, receipt.ID, receipt.RevisionNo)
}

func currentReportSourceFingerprint(ctx context.Context, tx pgx.Tx, semesterID, weekID string, content reporting.ReportVersionContent) (string, error) {
	cells := make([]reporting.ReportCell, 0, len(content.Rows))
	for _, row := range content.Rows {
		cells = append(cells, reporting.ReportCell{DepartmentID: row.DepartmentID, InspectionTypeID: row.InspectionTypeID})
	}
	query, args := reportSourceQuery(cells, semesterID, weekID)
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0)
	for rows.Next() {
		var item reportSourceRecord
		if err := rows.Scan(&item.ID, &item.RowVersion, &item.SubmissionID, &item.RevisionNo, &item.LockedReportID); err != nil {
			rows.Close()
			return "", err
		}
		parts = append(parts, reportRecordFingerprintPart(item))
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", err
	}
	rows.Close()
	zeroReceipts, err := queryReportZeroReceipts(ctx, tx, cells, semesterID, weekID)
	if err != nil {
		return "", err
	}
	for _, receipt := range zeroReceipts {
		parts = append(parts, reportZeroReceiptFingerprintPart(receipt))
	}
	sort.Strings(parts)
	digest := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(digest[:]), nil
}

// AddReportCorrection appends an office-edited report version. Source department
// submissions remain immutable; the reviewed values apply to this report snapshot directly.
func (p *Postgres) AddReportCorrection(ctx context.Context, reportID, actorID string, input reporting.AddReportCorrectionInput,
	permissions []permission.EffectivePermission, metadata audit.Metadata) (reporting.ReportCorrectionResult, error) {
	if input.PoolAction == "" && len(input.Changes) == 0 && len(input.Records) == 0 {
		return reporting.ReportCorrectionResult{}, reporting.ErrInvalidReportCorrection
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	defer tx.Rollback(ctx)
	var state reporting.ReportState
	var currentVersionID, oldContentJSON, sourceFingerprint, forceReason, academicYearID string
	var scopeLimited bool
	err = tx.QueryRow(ctx, `SELECT wr.id::text,wr.semester_id::text,wr.week_id::text,wr.status,wr.current_version,wr.row_version,wr.updated_at,
 v.id::text,v.content_json::text,v.source_fingerprint,v.forced_generation_reason,v.scope_limited,sem.academic_year_id::text
FROM weekly_reports wr JOIN semesters sem ON sem.id=wr.semester_id
JOIN weekly_report_versions v ON v.report_id=wr.id AND v.version_no=wr.current_version
WHERE wr.id=$1::uuid FOR UPDATE OF wr`, reportID).Scan(&state.ID, &state.SemesterID, &state.WeekID, &state.Status,
		&state.VersionNo, &state.RowVersion, &state.UpdatedAt, &currentVersionID, &oldContentJSON, &sourceFingerprint,
		&forceReason, &scopeLimited, &academicYearID)
	if errors.Is(err, pgx.ErrNoRows) {
		return reporting.ReportCorrectionResult{}, reporting.ErrReportNotFound
	}
	if err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	// The report lock serializes retries with the original commit.
	var requestHash [sha256.Size]byte
	if input.RequestID != "" && !input.PreviewOnly && input.PoolAction != "list" {
		payload, err := json.Marshal(struct {
			RowVersion                    int
			Records                       []reporting.CorrectionRecordInput
			PoolAction, PoolToken, ItemID string
		}{input.RowVersion, input.Records, input.PoolAction, input.PoolToken, input.ItemID})
		if err != nil {
			return reporting.ReportCorrectionResult{}, err
		}
		requestHash = sha256.Sum256(payload)
		var resultJSON []byte
		var sameRequest bool
		err = tx.QueryRow(ctx, `SELECT result_json, request_hash=$4 FROM report_correction_requests WHERE report_id=$1 AND actor_id=$2 AND request_id=$3`, reportID, actorID, input.RequestID, requestHash[:]).Scan(&resultJSON, &sameRequest)
		if err == nil {
			if !sameRequest {
				return reporting.ReportCorrectionResult{}, reporting.ErrReportVersionConflict
			}
			var result reporting.ReportCorrectionResult
			if err := json.Unmarshal(resultJSON, &result); err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			if input.PoolAction == "sync" {
				for _, grant := range []struct {
					rules  []permission.EffectivePermission
					action string
				}{{input.ViewRules, permission.ActionReportView}, {input.GenerateRules, permission.ActionReportGenerate}} {
					if err := authorizePoolReplay(ctx, tx, result.Report, academicYearID, grant.rules, grant.action); err != nil {
						return reporting.ReportCorrectionResult{}, err
					}
				}
			}
			if err := authorizeCorrectionReplay(ctx, tx, result.Report, academicYearID, permissions); err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			return result, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return reporting.ReportCorrectionResult{}, err
		}

	}
	if input.RowVersion != state.RowVersion {
		return reporting.ReportCorrectionResult{}, reporting.ErrReportVersionConflict
	}
	if state.Status != reporting.ReportStatusDraft && state.Status != reporting.ReportStatusReturned &&
		state.Status != reporting.ReportStatusFinalized {
		return reporting.ReportCorrectionResult{}, reporting.ErrInvalidReportTransition
	}
	if !input.AllowFinalizedRevision && state.Status == reporting.ReportStatusFinalized {
		return reporting.ReportCorrectionResult{}, reporting.ErrForbidden
	}
	if state.Status == reporting.ReportStatusFinalized {
		started, err := hasReportRevisionIntent(ctx, tx, state.ID, state.VersionNo)
		if err != nil {
			return reporting.ReportCorrectionResult{}, err
		}
		if !started {
			return reporting.ReportCorrectionResult{}, reporting.ErrForbidden
		}
	}
	records := input.Records
	if records == nil {
		records = []reporting.CorrectionRecordInput{{RecordID: input.RecordID, Changes: input.Changes, Reason: input.Reason}}
	} else if state.Status != reporting.ReportStatusDraft && state.Status != reporting.ReportStatusReturned {
		return reporting.ReportCorrectionResult{}, reporting.ErrInvalidReportTransition
	}
	pool, token, err := readSyncPool(ctx, tx, reportID, currentVersionID)
	if err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	var published bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM weekly_report_publications WHERE report_id=$1)", reportID).Scan(&published); err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	if input.PoolAction == "" && !input.PreviewOnly && (len(pool) > 0 || (published && state.Status != reporting.ReportStatusFinalized)) {
		return reporting.ReportCorrectionResult{}, reporting.ErrReportVersionConflict
	}
	if input.PoolAction != "" {
		if state.Status == reporting.ReportStatusFinalized {
			return reporting.ReportCorrectionResult{}, reporting.ErrInvalidReportTransition
		}
		var c reporting.ReportVersionContent
		if err = json.Unmarshal([]byte(oldContentJSON), &c); err != nil {
			return reporting.ReportCorrectionResult{}, err
		}
		for _, row := range c.Rows {
			scope := permission.Scope{AcademicYearID: academicYearID, SemesterID: state.SemesterID, WeekID: state.WeekID, DepartmentID: row.DepartmentID, InspectionTypeID: row.InspectionTypeID}
			if (input.PoolAction == "sync" && !permission.AllowsWholeScope(input.GenerateRules, permission.ActionReportGenerate, scope)) || !permission.AllowsWholeScope(input.ViewRules, permission.ActionReportView, scope) || !permission.AllowsWholeScope(permissions, permission.ActionReportCorrect, scope) {
				return reporting.ReportCorrectionResult{}, reporting.ErrForbidden
			}
		}
		if input.PoolAction == "sync" {
			current, err := currentReportSourceFingerprint(ctx, tx, state.SemesterID, state.WeekID, c)
			if err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			if current != sourceFingerprint {
				return reporting.ReportCorrectionResult{}, reporting.ErrReportSourceChanged
			}
		}
		if input.PoolAction == "list" {
			return reporting.ReportCorrectionResult{Report: state, Items: pool, PoolToken: token}, nil
		}
		if input.PoolAction != "stage" && token != input.PoolToken {
			return reporting.ReportCorrectionResult{}, reporting.ErrReportVersionConflict
		}
		if input.PoolAction == "discard" {
			tag, err := tx.Exec(ctx, "UPDATE report_sync_items SET cancelled_at=now() WHERE id=$1 AND report_id=$2 AND synced_version_id IS NULL AND cancelled_at IS NULL", input.ItemID, reportID)
			if err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			if tag.RowsAffected() != 1 {
				return reporting.ReportCorrectionResult{}, reporting.ErrReportVersionConflict
			}
			return commitPoolEdit(ctx, tx, state, metadata, input)
		}
	}
	removals := map[string][]reporting.SyncItem{}
	if input.PoolAction == "sync" {
		if len(pool) == 0 {
			return reporting.ReportCorrectionResult{}, reporting.ErrInvalidReportCorrection
		}
		records = mergePool(pool, removals)
	}
	poolSync := input.PoolAction == "sync"
	manualExclusions := map[string]reporting.ReportAdjustmentSummary{}
	excluded := []string{}
	updatedRecords := map[string]json.RawMessage{}
	type correctionAudit struct {
		applicationID                  string
		recordID, submissionID, reason string
		id                             string
		field                          string
		beforeJSON                     []byte
		afterJSON                      []byte
	}
	audits := make([]correctionAudit, 0, len(records))
	fields := make([]string, 0, len(records))
	for _, input := range records {
		var recordJSON, submissionID, inspectionTypeID, departmentID, typeCode string
		err = tx.QueryRow(ctx, `SELECT version_record.included_data_json::text,
 version_record.source_submission_id::text,inspection_record.inspection_type_id::text,COALESCE(inspection_record.department_id::text,''),inspection_type.code
FROM weekly_report_version_records version_record
JOIN inspection_records inspection_record ON inspection_record.id=version_record.inspection_record_id
JOIN inspection_types inspection_type ON inspection_type.id=inspection_record.inspection_type_id
WHERE version_record.report_version_id=$1::uuid AND version_record.inspection_record_id=$2::uuid`, currentVersionID, input.RecordID).
			Scan(&recordJSON, &submissionID, &inspectionTypeID, &departmentID, &typeCode)
		if errors.Is(err, pgx.ErrNoRows) {
			return reporting.ReportCorrectionResult{}, reporting.ErrReportCorrectionNotFound
		}
		if err != nil {
			return reporting.ReportCorrectionResult{}, err
		}
		if !permission.AllowsWholeScope(permissions, permission.ActionReportCorrect, permission.Scope{
			AcademicYearID: academicYearID, SemesterID: state.SemesterID, WeekID: state.WeekID,
			InspectionTypeID: inspectionTypeID, DepartmentID: departmentID,
		}) {
			return reporting.ReportCorrectionResult{}, reporting.ErrForbidden
		}
		var recordData map[string]any
		if json.Unmarshal([]byte(recordJSON), &recordData) != nil {
			return reporting.ReportCorrectionResult{}, reporting.ErrInvalidReportCorrection
		}
		details, _ := recordData["details"].(map[string]any)
		originalPeriod, _ := details["period"].(string)
		for _, change := range input.Changes {
			if change.Field == "excludeRecord" && len(input.Changes) == 1 && poolSync {
				manualExclusions[input.RecordID] = reporting.ReportAdjustmentSummary{ID: uuid.NewString(), RecordID: input.RecordID, Operation: "EXCLUDE", Reason: input.Reason, AdjustedBy: actorID, AdjustedAt: time.Now().UTC()}
				excluded = append(excluded, input.RecordID)
				audits = append(audits, correctionAudit{recordID: input.RecordID, submissionID: submissionID, reason: input.Reason, id: uuid.NewString(), field: change.Field, beforeJSON: []byte("true"), afterJSON: []byte(`{"field":"excludeRecord","value":false}`)})
				continue
			}
			path, ok := reporting.ReportCorrectionFieldPath(change.Field)
			if !ok || !reporting.ReportCorrectionValueAllowed(typeCode, change.Field, change.AfterValue) {
				return reporting.ReportCorrectionResult{}, reporting.ErrInvalidReportCorrection
			}
			beforeValue, exists := reportSnapshotValue(recordData, path)
			if !exists {
				beforeValue = nil
			}
			var afterValue any
			if json.Unmarshal(change.AfterValue, &afterValue) != nil || reflect.DeepEqual(beforeValue, afterValue) {
				return reporting.ReportCorrectionResult{}, reporting.ErrInvalidReportCorrection
			}
			setReportSnapshotValue(recordData, path, afterValue)
			beforeJSON, err := json.Marshal(beforeValue)
			if err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			afterJSON, err := json.Marshal(map[string]any{"field": change.Field, "value": afterValue})
			if err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			audits = append(audits, correctionAudit{recordID: input.RecordID, submissionID: submissionID, reason: input.Reason, id: uuid.NewString(), field: change.Field, beforeJSON: beforeJSON, afterJSON: afterJSON})
			fields = append(fields, change.Field)
		}
		for _, removal := range removals[input.RecordID] {
			before, err := json.Marshal(removalSummary(recordData, false))
			if err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			omit, err := mergePeriodEdits(originalPeriod, recordData, input.Changes, removal)
			if err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			if omit {
				// A full student reduction must never be reversible as a manual exclusion.
				delete(manualExclusions, input.RecordID)
				excluded = append(excluded, input.RecordID)
			}
			after, err := json.Marshal(map[string]any{"field": "studentRemoval", "value": removalSummary(recordData, omit)})
			if err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			audits = append(audits, correctionAudit{recordID: input.RecordID, submissionID: submissionID, applicationID: removal.ID, reason: "销记录申请 " + removal.ID, id: uuid.NewString(), field: "studentRemoval", beforeJSON: before, afterJSON: after})
		}
		encoded, err := json.Marshal(recordData)
		if err != nil {
			return reporting.ReportCorrectionResult{}, err
		}
		updatedRecords[input.RecordID] = encoded
	}
	if input.PoolAction == "stage" {
		for _, rec := range records {
			tag, err := tx.Exec(ctx, `INSERT INTO report_sync_items(id,report_id,record_id,actor_id,base_version_id,changes,reason) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, uuid.NewString(), reportID, rec.RecordID, actorID, currentVersionID, rec.Changes, rec.Reason)
			if err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			if tag.RowsAffected() != 1 {
				return reporting.ReportCorrectionResult{}, reporting.ErrReportVersionConflict
			}
		}
		return commitPoolEdit(ctx, tx, state, metadata, input)
	}
	var content reporting.ReportVersionContent
	if err := json.Unmarshal([]byte(oldContentJSON), &content); err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	versionID := uuid.NewString()
	for _, item := range audits {
		content.Corrections = append(content.Corrections, reporting.ReportCorrectionSummary{
			ID: item.id, RecordID: item.recordID, Field: item.field, ApplicationID: item.applicationID,
		})
	}
	updatedRecordJSON, err := json.Marshal(updatedRecords)
	if err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	content.GeneratedAt = time.Now().UTC()
	versionRecords, err := loadReportVersionRecordSnapshots(ctx, tx, currentVersionID)
	if err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	indicatorRecords := make([]reporting.Record, 0, len(versionRecords))
	for _, item := range versionRecords {
		if slices.Contains(excluded, item.ID) {
			if adjustment, ok := manualExclusions[item.ID]; ok {
				if err := json.Unmarshal(updatedRecords[item.ID], &adjustment.Record); err != nil {
					return reporting.ReportCorrectionResult{}, err
				}
				content.Adjustments = append(content.Adjustments, adjustment)
			}
			var dept, kind string
			if err := tx.QueryRow(ctx, "SELECT coalesce(ds.department_id::text,''),ds.inspection_type_id::text FROM weekly_report_version_records vr JOIN department_submissions ds ON ds.id=vr.source_submission_id WHERE vr.report_version_id=$1 AND vr.inspection_record_id=$2", currentVersionID, item.ID).Scan(&dept, &kind); err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
			found := false
			for i, row := range content.Rows {
				if row.DepartmentID == dept && row.InspectionTypeID == kind && row.RecordCount > 0 {
					content.Rows[i].RecordCount--
					content.ConfirmedRecordCount--
					found = true
					break
				}
			}
			if !found {
				return reporting.ReportCorrectionResult{}, reporting.ErrReportVersionConflict
			}
			continue
		}
		if raw, ok := updatedRecords[item.ID]; ok {
			item.Record = reporting.Record{}
			if err := json.Unmarshal(raw, &item.Record); err != nil {
				return reporting.ReportCorrectionResult{}, err
			}
		}
		indicatorRecords = append(indicatorRecords, item.Record)
	}
	if err := refreshReportIndicatorInputs(ctx, tx, &content); err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	if err := reporting.RecalculateReportIndicators(&content, indicatorRecords); err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	if input.PreviewOnly {
		// Only expose whole-report statistics when the actor may see every contributing source.
		for _, row := range content.Rows {
			if !permission.AllowsWholeScope(input.ViewRules, permission.ActionReportView, permission.Scope{AcademicYearID: academicYearID, SemesterID: state.SemesterID, WeekID: state.WeekID, DepartmentID: row.DepartmentID, InspectionTypeID: row.InspectionTypeID}) {
				return reporting.ReportCorrectionResult{}, reporting.ErrForbidden
			}
		}
		return reporting.ReportCorrectionResult{Indicators: content.Indicators}, nil
	}
	contentJSON, err := json.Marshal(content)
	if err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	newVersionNo := state.VersionNo + 1
	createdAt := time.Now().UTC()
	if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_versions(
 id,report_id,version_no,content_json,source_fingerprint,forced_generation_reason,scope_limited,created_by,created_at)
 VALUES($1::uuid,$2::uuid,$3,$4::jsonb,$5,$6,$7,$8::uuid,$9)`, versionID, reportID, newVersionNo,
		contentJSON, sourceFingerprint, forceReason, scopeLimited, actorID, createdAt); err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	for _, adjustment := range manualExclusions {
		if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_version_adjustments(
 id,report_id,report_version_id,inspection_record_id,operation,reason,record_data_json,adjusted_by,adjusted_at)
 VALUES($1,$2,$3,$4,'EXCLUDE',$5,$6::jsonb,$7,$8)`, adjustment.ID, reportID, versionID, adjustment.RecordID, adjustment.Reason, updatedRecords[adjustment.RecordID], actorID, adjustment.AdjustedAt); err != nil {
			return reporting.ReportCorrectionResult{}, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_version_zero_receipts(report_version_id,submission_id,source_revision_no)
 SELECT $1,submission_id,source_revision_no FROM weekly_report_version_zero_receipts WHERE report_version_id=$2`, versionID, currentVersionID); err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	departmentStatus := "NOT_REQUIRED"
	for _, item := range audits {
		if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_corrections(
 id,report_id,report_version_id,inspection_record_id,source_submission_id,before_json,after_json,reason,fact_changed,
 department_reconfirmation_status,corrected_by,corrected_at)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6::jsonb,$7::jsonb,$8,$9,$10,$11::uuid,$12)`,
			item.id, reportID, versionID, item.recordID, item.submissionID, item.beforeJSON, item.afterJSON, item.reason,
			true, departmentStatus, actorID, createdAt); err != nil {
			return reporting.ReportCorrectionResult{}, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_version_records(
 report_version_id,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json)
SELECT $1::uuid,inspection_record_id,source_submission_id,source_revision_no,record_version,
 COALESCE(($3::jsonb)->(inspection_record_id::text),included_data_json)
FROM weekly_report_version_records WHERE report_version_id=$2::uuid AND NOT(inspection_record_id=ANY($4::uuid[]))`, versionID, currentVersionID, updatedRecordJSON, excluded); err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE weekly_reports SET status='DRAFT',current_version=$2,row_version=row_version+1,
 finalized_by=NULL,finalized_at=NULL,updated_by=$3::uuid,updated_at=$4
 WHERE id=$1::uuid AND row_version=$5`, reportID, newVersionNo, actorID, createdAt, state.RowVersion); err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	if input.PoolAction == "sync" {
		if _, err = tx.Exec(ctx, `UPDATE report_sync_items SET synced_version_id=$2 WHERE report_id=$1 AND synced_version_id IS NULL AND cancelled_at IS NULL`, reportID, versionID); err != nil {
			return reporting.ReportCorrectionResult{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE student_removal_applications SET status='APPLIED',applied_version_id=$2,row_version=row_version+1,updated_at=now() WHERE report_id=$1 AND status='APPROVED'`, reportID, versionID); err != nil {
			return reporting.ReportCorrectionResult{}, err
		}
	}
	auditAfter := map[string]any{"status": reporting.ReportStatusDraft, "rowVersion": state.RowVersion + 1, "versionNo": newVersionNo}
	if input.Records == nil {
		auditAfter["recordId"] = input.RecordID
		auditAfter["fields"] = fields
	} else {
		byRecord := make(map[string][]string, len(records))
		for _, item := range audits {
			byRecord[item.recordID] = append(byRecord[item.recordID], item.field)
		}
		auditAfter["recordFields"] = byRecord
	}
	if err := insertAuditTx(ctx, tx, metadata, audit.Entry{
		Action: audit.ActionReportCorrectionAdded, ResourceType: "weeklyReport", ResourceID: reportID,
		Before: map[string]any{"status": state.Status, "rowVersion": state.RowVersion, "versionNo": state.VersionNo},
		After:  auditAfter, CreatedAt: createdAt,
	}); err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	state.Status, state.VersionNo, state.RowVersion, state.UpdatedAt = reporting.ReportStatusDraft, newVersionNo, state.RowVersion+1, createdAt
	result := reporting.ReportCorrectionResult{CorrectionID: audits[0].id, Report: state}
	if input.RequestID != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO report_correction_requests(report_id,actor_id,request_id,request_hash,result_json) VALUES($1,$2,$3,$4,$5)`, reportID, actorID, input.RequestID, requestHash[:], result); err != nil {
			return reporting.ReportCorrectionResult{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return reporting.ReportCorrectionResult{}, err
	}
	return result, nil
}

// A retry can arrive after the actor's correction scope has changed.
func authorizeCorrectionReplay(ctx context.Context, tx pgx.Tx, report reporting.ReportState, academicYearID string, rules []permission.EffectivePermission) error {
	rows, err := tx.Query(ctx, `SELECT DISTINCT r.inspection_type_id::text,coalesce(r.department_id::text,'')
 FROM weekly_report_versions v JOIN weekly_report_corrections c ON c.report_version_id=v.id
 JOIN inspection_records r ON r.id=c.inspection_record_id WHERE v.report_id=$1 AND v.version_no=$2`, report.ID, report.VersionNo)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		scope := permission.Scope{AcademicYearID: academicYearID, SemesterID: report.SemesterID, WeekID: report.WeekID}
		if err := rows.Scan(&scope.InspectionTypeID, &scope.DepartmentID); err != nil {
			return err
		}
		if !permission.AllowsWholeScope(rules, permission.ActionReportCorrect, scope) {
			return reporting.ErrForbidden
		}
		found = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		return reporting.ErrForbidden
	}
	return nil
}

func reportSnapshotValue(data map[string]any, path []string) (any, bool) {
	var value any = data
	for _, part := range path {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return value, true
}

func setReportSnapshotValue(data map[string]any, path []string, value any) {
	current := data
	for _, part := range path[:len(path)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = make(map[string]any)
			current[part] = next
		}
		current = next
	}
	current[path[len(path)-1]] = value
}

// AddReportAdjustment appends an immutable version after including or excluding
// a confirmed source row. Exclusion affects only the new report version.
func (p *Postgres) AddReportAdjustment(ctx context.Context, reportID, actorID string, input reporting.AddReportAdjustmentInput,
	permissions []permission.EffectivePermission, metadata audit.Metadata) (reporting.ReportAdjustmentResult, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	defer tx.Rollback(ctx)
	var state reporting.ReportState
	var currentVersionID, contentJSON, sourceFingerprint, forceReason, academicYearID string
	var scopeLimited bool
	err = tx.QueryRow(ctx, `SELECT wr.id::text,wr.semester_id::text,wr.week_id::text,wr.status,wr.current_version,wr.row_version,wr.updated_at,
 v.id::text,v.content_json::text,v.source_fingerprint,v.forced_generation_reason,v.scope_limited,sem.academic_year_id::text
FROM weekly_reports wr JOIN semesters sem ON sem.id=wr.semester_id
JOIN weekly_report_versions v ON v.report_id=wr.id AND v.version_no=wr.current_version
WHERE wr.id=$1::uuid FOR UPDATE OF wr`, reportID).Scan(&state.ID, &state.SemesterID, &state.WeekID,
		&state.Status, &state.VersionNo, &state.RowVersion, &state.UpdatedAt, &currentVersionID, &contentJSON,
		&sourceFingerprint, &forceReason, &scopeLimited, &academicYearID)
	if errors.Is(err, pgx.ErrNoRows) {
		return reporting.ReportAdjustmentResult{}, reporting.ErrReportNotFound
	}
	if err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	if state.RowVersion != input.RowVersion {
		return reporting.ReportAdjustmentResult{}, reporting.ErrReportVersionConflict
	}
	var published bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM weekly_report_publications WHERE report_id=$1)", reportID).Scan(&published); err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	stageExclusion := published && input.Operation == "EXCLUDE" && state.Status != reporting.ReportStatusFinalized
	if !stageExclusion {
		if err := checkNoPool(ctx, tx, reportID); err != nil {
			return reporting.ReportAdjustmentResult{}, err
		}
	}
	if state.Status != reporting.ReportStatusDraft && state.Status != reporting.ReportStatusReturned &&
		state.Status != reporting.ReportStatusFinalized {
		return reporting.ReportAdjustmentResult{}, reporting.ErrInvalidReportTransition
	}
	if !input.AllowFinalizedRevision && state.Status == reporting.ReportStatusFinalized {
		return reporting.ReportAdjustmentResult{}, reporting.ErrForbidden
	}
	if state.Status == reporting.ReportStatusFinalized {
		started, err := hasReportRevisionIntent(ctx, tx, state.ID, state.VersionNo)
		if err != nil {
			return reporting.ReportAdjustmentResult{}, err
		}
		if !started {
			return reporting.ReportAdjustmentResult{}, reporting.ErrForbidden
		}
	}
	var content reporting.ReportVersionContent
	if err := json.Unmarshal([]byte(contentJSON), &content); err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	currentFingerprint, err := currentReportSourceFingerprint(ctx, tx, state.SemesterID, state.WeekID, content)
	if err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	if currentFingerprint != sourceFingerprint {
		return reporting.ReportAdjustmentResult{}, reporting.ErrReportSourceChanged
	}

	var sourceSubmissionID, lockedReportID, departmentID, inspectionTypeID string
	var sourceRevisionNo, recordVersion int
	var recordDataJSON string
	if input.Operation == "EXCLUDE" {
		err = tx.QueryRow(ctx, `SELECT version_record.source_submission_id::text,version_record.source_revision_no,
 version_record.record_version,version_record.included_data_json::text,COALESCE(record.department_id::text,''),
 record.inspection_type_id::text,COALESCE(record.locked_by_report_id::text,'')
FROM weekly_report_version_records version_record
JOIN inspection_records record ON record.id=version_record.inspection_record_id
WHERE version_record.report_version_id=$1::uuid AND version_record.inspection_record_id=$2::uuid`,
			currentVersionID, input.RecordID).Scan(&sourceSubmissionID, &sourceRevisionNo, &recordVersion, &recordDataJSON,
			&departmentID, &inspectionTypeID, &lockedReportID)
	} else if input.Operation == "INCLUDE" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM weekly_report_version_records
WHERE report_version_id=$1::uuid AND inspection_record_id=$2::uuid)`, currentVersionID, input.RecordID).Scan(&exists); err != nil {
			return reporting.ReportAdjustmentResult{}, err
		}
		if exists {
			return reporting.ReportAdjustmentResult{}, reporting.ErrInvalidReportAdjustment
		}
		err = tx.QueryRow(ctx, `SELECT record.row_version,submission.id::text,revision.revision_no,
 COALESCE(record.department_id::text,''),record.inspection_type_id::text,COALESCE(record.locked_by_report_id::text,'')
FROM inspection_records record
JOIN department_submissions submission ON submission.id=record.submission_id
JOIN department_submission_revisions revision ON revision.submission_id=submission.id
 AND revision.revision_no=submission.revision_no AND record.id=ANY(revision.record_ids)
WHERE record.id=$1::uuid AND record.semester_id=$2::uuid AND record.week_id=$3::uuid
 AND record.status='CONFIRMED' AND record.deleted_at IS NULL AND submission.status='CONFIRMED'
 AND submission.submission_kind='RECORDS' FOR UPDATE OF record,submission`, input.RecordID, state.SemesterID, state.WeekID).
			Scan(&recordVersion, &sourceSubmissionID, &sourceRevisionNo, &departmentID, &inspectionTypeID, &lockedReportID)
	} else {
		return reporting.ReportAdjustmentResult{}, reporting.ErrInvalidReportAdjustment
	}
	if errors.Is(err, pgx.ErrNoRows) {
		if input.Operation == "EXCLUDE" {
			return reporting.ReportAdjustmentResult{}, reporting.ErrReportCorrectionNotFound
		}
		return reporting.ReportAdjustmentResult{}, reporting.ErrReportCorrectionNotFound
	}
	if err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	if lockedReportID != "" && lockedReportID != reportID {
		return reporting.ReportAdjustmentResult{}, reporting.ErrReportVersionConflict
	}
	if !permission.AllowsWholeScope(permissions, permission.ActionReportCorrect, permission.Scope{
		AcademicYearID: academicYearID, SemesterID: state.SemesterID, WeekID: state.WeekID,
		InspectionTypeID: inspectionTypeID, DepartmentID: departmentID,
	}) {
		return reporting.ReportAdjustmentResult{}, reporting.ErrForbidden
	}
	cellFound := false
	for _, row := range content.Rows {
		if row.InspectionTypeID == inspectionTypeID && row.DepartmentID == departmentID {
			cellFound = true
			break
		}
	}
	if !cellFound {
		return reporting.ReportAdjustmentResult{}, reporting.ErrForbidden
	}
	// Only this validated adjustment path can enqueue a whole-record exclusion.
	if stageExclusion {
		id := uuid.NewString()
		tag, err := tx.Exec(ctx, `INSERT INTO report_sync_items(id,report_id,record_id,actor_id,base_version_id,changes,reason)
 VALUES($1,$2,$3,$4,$5,'[{"field":"excludeRecord","afterValue":"整条排除"}]'::jsonb,$6) ON CONFLICT DO NOTHING`, id, reportID, input.RecordID, actorID, currentVersionID, input.Reason)
		if err != nil {
			return reporting.ReportAdjustmentResult{}, err
		}
		if tag.RowsAffected() != 1 {
			return reporting.ReportAdjustmentResult{}, reporting.ErrReportVersionConflict
		}
		_, err = commitPoolEdit(ctx, tx, state, metadata, reporting.AddReportCorrectionInput{PoolAction: "stage", ItemID: id})
		return reporting.ReportAdjustmentResult{AdjustmentID: id, Report: state}, err
	}
	if input.Operation == "INCLUDE" {
		// Restore only the latest manual exclusion, using its post-reduction snapshot.
		var exclusionID string
		for i := len(content.Adjustments) - 1; i >= 0; i-- {
			a := content.Adjustments[i]
			if a.RecordID == input.RecordID {
				if a.Operation == "EXCLUDE" {
					exclusionID = a.ID
				}
				break
			}
		}
		if exclusionID == "" {
			return reporting.ReportAdjustmentResult{}, reporting.ErrInvalidReportAdjustment
		}
		var previousData, previousSubmissionID string
		var previousRevisionNo, previousRecordVersion int
		previousErr := tx.QueryRow(ctx, `SELECT source_submission_id::text,source_revision_no,record_version,included_data_json::text
FROM weekly_report_version_records version_record
JOIN weekly_report_versions version ON version.id=version_record.report_version_id
WHERE version.report_id=$1::uuid AND version_record.inspection_record_id=$2::uuid
ORDER BY version.version_no DESC LIMIT 1`, reportID, input.RecordID).Scan(
			&previousSubmissionID, &previousRevisionNo, &previousRecordVersion, &previousData)
		if previousErr == nil {
			sourceSubmissionID, sourceRevisionNo, recordVersion = previousSubmissionID, previousRevisionNo, previousRecordVersion
			if err := tx.QueryRow(ctx, `SELECT record_data_json::text FROM weekly_report_version_adjustments WHERE id=$1 AND report_id=$2 AND inspection_record_id=$3 AND operation='EXCLUDE'`, exclusionID, reportID, input.RecordID).Scan(&recordDataJSON); err != nil {
				return reporting.ReportAdjustmentResult{}, err
			}
		} else if errors.Is(previousErr, pgx.ErrNoRows) {
			// The source row may be newly confirmed. It can be added only after the
			// report is regenerated from current sources, so a matching fingerprint
			// without a prior snapshot is an inconsistent source state.
			return reporting.ReportAdjustmentResult{}, reporting.ErrReportSourceChanged
		} else {
			return reporting.ReportAdjustmentResult{}, previousErr
		}
	}
	var record reporting.Record
	if err := json.Unmarshal([]byte(recordDataJSON), &record); err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	if input.Operation == "INCLUDE" {
		if _, err := tx.Exec(ctx, `UPDATE inspection_records SET locked_by_report_id=$2::uuid
 WHERE id=$1::uuid AND row_version=$3 AND status='CONFIRMED' AND deleted_at IS NULL
 AND (locked_by_report_id IS NULL OR locked_by_report_id=$2::uuid)`, input.RecordID, reportID, recordVersion); err != nil {
			return reporting.ReportAdjustmentResult{}, err
		}
	}
	versionRecords, err := loadReportVersionRecordSnapshots(ctx, tx, currentVersionID)
	if err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	indicatorRecords := make([]reporting.Record, 0, len(versionRecords)+1)
	adjustedRecordFound := false
	for _, item := range versionRecords {
		if item.ID == input.RecordID {
			adjustedRecordFound = true
			if input.Operation == "EXCLUDE" {
				continue
			}
		}
		indicatorRecords = append(indicatorRecords, item.Record)
	}
	if input.Operation == "EXCLUDE" && !adjustedRecordFound {
		return reporting.ReportAdjustmentResult{}, reporting.ErrReportCorrectionNotFound
	}
	if input.Operation == "INCLUDE" {
		indicatorRecords = append(indicatorRecords, record)
	}
	if err := refreshReportIndicatorInputs(ctx, tx, &content); err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	if err := reporting.RecalculateReportIndicators(&content, indicatorRecords); err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	change := 1
	if input.Operation == "EXCLUDE" {
		change = -1
	}
	updatedCount := false
	for index := range content.Rows {
		if content.Rows[index].InspectionTypeID == inspectionTypeID && content.Rows[index].DepartmentID == departmentID {
			if content.Rows[index].RecordCount+change < 0 {
				return reporting.ReportAdjustmentResult{}, reporting.ErrInvalidReportAdjustment
			}
			content.Rows[index].RecordCount += change
			updatedCount = true
			break
		}
	}
	if !updatedCount || content.ConfirmedRecordCount+change < 0 {
		return reporting.ReportAdjustmentResult{}, reporting.ErrInvalidReportAdjustment
	}
	content.ConfirmedRecordCount += change
	adjustmentID, versionID, createdAt := uuid.NewString(), uuid.NewString(), time.Now().UTC()
	content.Adjustments = append(content.Adjustments, reporting.ReportAdjustmentSummary{
		ID: adjustmentID, RecordID: input.RecordID, Operation: input.Operation, Reason: input.Reason,
		Record: record, AdjustedBy: actorID, AdjustedAt: createdAt,
	})
	content.GeneratedAt = createdAt
	contentBytes, err := json.Marshal(content)
	if err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	newVersionNo := state.VersionNo + 1
	if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_versions(
 id,report_id,version_no,content_json,source_fingerprint,forced_generation_reason,scope_limited,created_by,created_at)
 VALUES($1::uuid,$2::uuid,$3,$4::jsonb,$5,$6,$7,$8::uuid,$9)`, versionID, reportID, newVersionNo,
		contentBytes, sourceFingerprint, forceReason, scopeLimited, actorID, createdAt); err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	var copyQuery string
	if input.Operation == "EXCLUDE" {
		copyQuery = `INSERT INTO weekly_report_version_records(
 report_version_id,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json)
SELECT $1::uuid,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json
FROM weekly_report_version_records WHERE report_version_id=$2::uuid AND inspection_record_id<>$3::uuid`
		if _, err := tx.Exec(ctx, copyQuery, versionID, currentVersionID, input.RecordID); err != nil {
			return reporting.ReportAdjustmentResult{}, err
		}
	} else {
		copyQuery = `INSERT INTO weekly_report_version_records(
 report_version_id,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json)
SELECT $1::uuid,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json
FROM weekly_report_version_records WHERE report_version_id=$2::uuid`
		if _, err := tx.Exec(ctx, copyQuery, versionID, currentVersionID); err != nil {
			return reporting.ReportAdjustmentResult{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_version_records(
 report_version_id,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json)
VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6::jsonb)`, versionID, input.RecordID, sourceSubmissionID,
			sourceRevisionNo, recordVersion, recordDataJSON); err != nil {
			return reporting.ReportAdjustmentResult{}, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_version_adjustments(
 id,report_id,report_version_id,inspection_record_id,operation,reason,record_data_json,adjusted_by,adjusted_at)
VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7::jsonb,$8::uuid,$9)`, adjustmentID, reportID, versionID,
		input.RecordID, input.Operation, input.Reason, recordDataJSON, actorID, createdAt); err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE weekly_reports SET status='DRAFT',current_version=$2,row_version=row_version+1,
 finalized_by=NULL,finalized_at=NULL,updated_by=$3::uuid,updated_at=$4
 WHERE id=$1::uuid AND row_version=$5`, reportID, newVersionNo, actorID, createdAt, state.RowVersion); err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	if err := insertAuditTx(ctx, tx, metadata, audit.Entry{
		Action: audit.ActionReportAdjustmentAdded, ResourceType: "weeklyReport", ResourceID: reportID,
		Before: map[string]any{"status": state.Status, "rowVersion": state.RowVersion, "versionNo": state.VersionNo},
		After: map[string]any{"status": reporting.ReportStatusDraft, "rowVersion": state.RowVersion + 1,
			"versionNo": newVersionNo, "recordId": input.RecordID, "operation": input.Operation,
			"confirmedRecordCount": content.ConfirmedRecordCount}, CreatedAt: createdAt,
	}); err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return reporting.ReportAdjustmentResult{}, err
	}
	state.Status, state.VersionNo, state.RowVersion, state.UpdatedAt = reporting.ReportStatusDraft, newVersionNo, state.RowVersion+1, createdAt
	return reporting.ReportAdjustmentResult{AdjustmentID: adjustmentID, Report: state}, nil
}

func (p *Postgres) TransitionReport(ctx context.Context, reportID, actorID, action string,
	input reporting.ReportTransitionInput, permissions []permission.EffectivePermission, metadata audit.Metadata) (reporting.ReportState, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return reporting.ReportState{}, err
	}
	defer tx.Rollback(ctx)
	var current reporting.ReportState
	var contentJSON []byte
	var versionID, sourceFingerprint, academicYearID string
	err = tx.QueryRow(ctx, `SELECT wr.id::text,wr.semester_id::text,wr.week_id::text,wr.status,wr.current_version,wr.row_version,wr.updated_at,
 v.id::text,v.content_json::text,v.source_fingerprint,sem.academic_year_id::text
FROM weekly_reports wr JOIN semesters sem ON sem.id=wr.semester_id
JOIN weekly_report_versions v ON v.report_id=wr.id AND v.version_no=wr.current_version
WHERE wr.id=$1::uuid FOR UPDATE OF wr`, reportID).Scan(&current.ID, &current.SemesterID, &current.WeekID,
		&current.Status, &current.VersionNo, &current.RowVersion, &current.UpdatedAt, &versionID, &contentJSON, &sourceFingerprint, &academicYearID)
	if errors.Is(err, pgx.ErrNoRows) {
		return reporting.ReportState{}, reporting.ErrReportNotFound
	}
	if err != nil {
		return reporting.ReportState{}, err
	}
	if input.RowVersion != current.RowVersion {
		return reporting.ReportState{}, reporting.ErrReportVersionConflict
	}
	var content reporting.ReportVersionContent
	if err := json.Unmarshal(contentJSON, &content); err != nil {
		return reporting.ReportState{}, err
	}
	permissionAction := map[string]string{
		reporting.ReportActionSubmit:    permission.ActionReportGenerate,
		reporting.ReportActionApprove:   permission.ActionReportReview,
		reporting.ReportActionReturn:    permission.ActionReportReturn,
		reporting.ReportActionFinalized: permission.ActionReportFinalize,
	}[action]
	if permissionAction == "" || len(content.Rows) == 0 {
		return reporting.ReportState{}, reporting.ErrInvalidReportRequest
	}
	for _, row := range content.Rows {
		if !permission.AllowsWholeScope(permissions, permissionAction, permission.Scope{
			AcademicYearID: academicYearID, SemesterID: current.SemesterID, WeekID: current.WeekID,
			InspectionTypeID: row.InspectionTypeID, DepartmentID: row.DepartmentID,
		}) {
			return reporting.ReportState{}, reporting.ErrForbidden
		}
	}
	if action == reporting.ReportActionFinalized {
		var pending, approved, manual int
		err := tx.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM student_removal_applications WHERE report_id=$1::uuid AND status='PENDING'),
 (SELECT count(*) FROM student_removal_applications WHERE report_id=$1::uuid AND status='APPROVED'),
 (SELECT count(*) FROM report_sync_items WHERE report_id=$1::uuid AND synced_version_id IS NULL AND cancelled_at IS NULL)`, reportID).Scan(&pending, &approved, &manual)
		if err != nil {
			return reporting.ReportState{}, err
		}
		if pending+approved+manual > 0 {
			return reporting.ReportState{}, &reporting.FinalizationBlockedError{Pending: pending, Approved: approved, Manual: manual}
		}
	}
	if action == reporting.ReportActionSubmit || action == reporting.ReportActionApprove || action == reporting.ReportActionFinalized {
		currentFingerprint, fingerprintErr := currentReportSourceFingerprint(ctx, tx, current.SemesterID, current.WeekID, content)
		if fingerprintErr != nil {
			return reporting.ReportState{}, fingerprintErr
		}
		if currentFingerprint != sourceFingerprint {
			return reporting.ReportState{}, reporting.ErrReportSourceChanged
		}
	}
	if action == reporting.ReportActionReturn && strings.TrimSpace(input.Comment) == "" {
		return reporting.ReportState{}, reporting.ErrInvalidReportRequest
	}
	// A late approval needs an authorized return to revision even after review.
	if current.Status == reporting.ReportStatusFinalizing && action == reporting.ReportActionReturn {
		if err := checkNoPool(ctx, tx, reportID); err == nil {
			return reporting.ReportState{}, reporting.ErrInvalidReportTransition
		} else if !errors.Is(err, reporting.ErrReportVersionConflict) {
			return reporting.ReportState{}, err
		}
	}
	nextStatus, err := reporting.NextReportStatus(current.Status, action)
	if err != nil {
		return reporting.ReportState{}, err
	}
	updatedAt := time.Now().UTC()
	finalized := nextStatus == reporting.ReportStatusFinalized
	tag, err := tx.Exec(ctx, `UPDATE weekly_reports SET status=$2,row_version=row_version+1,updated_by=$3::uuid,updated_at=$4,
 finalized_by=CASE WHEN $6 THEN $3::uuid ELSE finalized_by END,
 finalized_at=CASE WHEN $6 THEN $4 ELSE finalized_at END
 WHERE id=$1::uuid AND row_version=$5`, reportID, nextStatus, actorID, updatedAt, input.RowVersion, finalized)
	if err != nil {
		return reporting.ReportState{}, err
	}
	if tag.RowsAffected() != 1 {
		return reporting.ReportState{}, reporting.ErrReportVersionConflict
	}
	if finalized {
		_, err := tx.Exec(ctx, `UPDATE weekly_report_publications SET report_version_id=$2::uuid,published_by=$3::uuid,published_at=$4 WHERE report_id=$1::uuid`, reportID, versionID, actorID, updatedAt)
		if err != nil {
			return reporting.ReportState{}, err
		}
	}
	var revisesFinal bool
	if finalized {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(74077)`); err != nil {
			return reporting.ReportState{}, err
		}
		// Serialize different weeks so the next statement sees other committed finals for this semester.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 69))`, current.SemesterID); err != nil {
			return reporting.ReportState{}, err
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM weekly_report_reviews WHERE report_id=$1 AND action='FINALIZED')`, reportID).Scan(&revisesFinal); err != nil {
			return reporting.ReportState{}, err
		}
		if revisesFinal {
			if _, err := tx.Exec(ctx, "CREATE TEMP TABLE previous_reached_tiers ON COMMIT DROP AS "+semesterDisciplineAmountsSQL+disciplineGroupAmountsSQL+reachedTiersSQL, current.SemesterID); err != nil {
				return reporting.ReportState{}, err
			}
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO weekly_report_reviews(id,report_id,report_version_id,action,comment,actor_id,created_at)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6::uuid,$7)`, uuid.NewString(), reportID, versionID,
		action, strings.TrimSpace(input.Comment), actorID, updatedAt); err != nil {
		return reporting.ReportState{}, err
	}
	if finalized {
		if revisesFinal {
			if err := changeAndNotifyCases(ctx, tx, actorID, semesterDisciplineAmountsSQL+disciplineGroupAmountsSQL+voidLostTiersSQL+" RETURNING d.id::text", current.SemesterID, versionID); err != nil {
				return reporting.ReportState{}, err
			}
		}
		if err := changeAndNotifyCases(ctx, tx, actorID, semesterDisciplineAmountsSQL+disciplineGroupAmountsSQL+generateDisciplineCasesSQL+activeTierConflictSQL+" RETURNING id::text", current.SemesterID, versionID); err != nil {
			return reporting.ReportState{}, err
		}
	}
	if err := insertAuditTx(ctx, tx, metadata, audit.Entry{
		Action: audit.ActionReportWorkflowChanged, ResourceType: "weeklyReport", ResourceID: reportID,
		Before: map[string]any{"status": current.Status, "rowVersion": current.RowVersion, "versionNo": current.VersionNo},
		After: map[string]any{"status": nextStatus, "rowVersion": current.RowVersion + 1,
			"versionNo": current.VersionNo, "action": action, "comment": strings.TrimSpace(input.Comment)}, CreatedAt: updatedAt,
	}); err != nil {
		return reporting.ReportState{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return reporting.ReportState{}, err
	}
	current.Status, current.RowVersion, current.UpdatedAt = nextStatus, current.RowVersion+1, updatedAt
	return current, nil
}
