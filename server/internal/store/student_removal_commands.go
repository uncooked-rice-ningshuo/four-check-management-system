package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"four-check-management-system/server/internal/reporting"
	"four-check-management-system/server/internal/studentremoval"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// SubmitStudentRemoval locks the same weekly report row as finalization before
// checking the public version, application state, and creating a submission.
func (p *Postgres) SubmitStudentRemoval(ctx context.Context, studentID, actorID, applicationID, key string, in studentremoval.SubmitInput) (studentremoval.Application, error) {
	var out studentremoval.Application
	if _, e := uuid.Parse(in.PublicationVersionID); e != nil {
		return out, studentremoval.ErrInvalidRequest
	}
	if applicationID != "" {
		if _, e := uuid.Parse(applicationID); e != nil {
			return out, studentremoval.ErrInvalidRequest
		}
	}
	if in.RecordID != "" {
		if _, e := uuid.Parse(in.RecordID); e != nil {
			return out, studentremoval.ErrInvalidRequest
		}
	}
	seen := map[string]bool{}
	for _, id := range in.AttachmentIDs {
		if _, e := uuid.Parse(id); e != nil || seen[id] {
			return out, studentremoval.ErrInvalidRequest
		}
		seen[id] = true
	}
	canonical, _ := json.Marshal(struct {
		ApplicationID string
		Input         studentremoval.SubmitInput
	}{applicationID, in})
	sum := sha256.Sum256(canonical)
	fingerprint := hex.EncodeToString(sum[:])
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	// Replays must succeed after publication advances or the window closes.
	// A key belongs to a student, even when two tabs submit different weeks.
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 52))", studentID+"/"+key); err != nil {
		return out, err
	}
	var existingHash string
	var prior []byte
	err = tx.QueryRow(ctx, "SELECT fingerprint,result_json FROM student_removal_idempotency WHERE student_id=$1 AND key=$2", studentID, key).Scan(&existingHash, &prior)
	if err == nil {
		if existingHash != fingerprint {
			return out, studentremoval.ErrConflict
		}
		err = json.Unmarshal(prior, &out)
		return out, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	var reportID, status string
	err = tx.QueryRow(ctx, `SELECT wr.id::text,wr.status FROM weekly_reports wr JOIN weekly_report_versions v ON v.report_id=wr.id WHERE v.id=$1 FOR UPDATE OF wr`, in.PublicationVersionID).Scan(&reportID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, studentremoval.ErrConflict
	}
	if err != nil {
		return out, err
	}
	var published bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM weekly_report_publications WHERE report_id=$1 AND report_version_id=$2)", reportID, in.PublicationVersionID).Scan(&published); err != nil {
		return out, err
	}
	if !published {
		return out, studentremoval.ErrConflict
	}
	var everFinalized bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM weekly_report_reviews WHERE report_id=$1::uuid AND action='FINALIZED')`, reportID).Scan(&everFinalized); err != nil {
		return out, err
	}
	if status == reporting.ReportStatusFinalized || everFinalized {
		return out, studentremoval.ErrConflict
	}
	recordID := in.RecordID
	if applicationID != "" {
		var currentStatus string
		var currentVersion int
		err = tx.QueryRow(ctx, `SELECT inspection_record_id::text,status,row_version FROM student_removal_applications WHERE id=$1::uuid AND report_id=$2::uuid AND student_id=$3::uuid FOR UPDATE`, applicationID, reportID, studentID).Scan(&recordID, &currentStatus, &currentVersion)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, studentremoval.ErrNotFound
		}
		if err != nil {
			return out, err
		}
		if currentVersion != in.Version || (currentStatus != studentremoval.Withdrawn && currentStatus != studentremoval.Rejected) {
			return out, studentremoval.ErrConflict
		}
	}
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT vr.included_data_json FROM weekly_report_version_records vr JOIN department_submission_revisions rev ON rev.submission_id=vr.source_submission_id AND rev.revision_no=vr.source_revision_no WHERE vr.report_version_id=$1::uuid AND vr.inspection_record_id=$2::uuid AND EXISTS (SELECT 1 FROM jsonb_array_elements(rev.records_snapshot) snap WHERE snap->'record'->>'id'=vr.inspection_record_id::text AND ((snap->'record'->>'student_id'=$3 AND jsonb_array_length(COALESCE(snap->'responsibleStudents','[]'::jsonb))=0) OR EXISTS (SELECT 1 FROM jsonb_array_elements(COALESCE(vr.included_data_json->'responsibleStudents','[]'::jsonb)) person WHERE person->>'id'=$3)))`, in.PublicationVersionID, recordID, studentID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, studentremoval.ErrConflict
	}
	if err != nil {
		return out, err
	}
	var frozen reporting.Record
	if err = json.Unmarshal(raw, &frozen); err != nil {
		return out, err
	}
	var original []int
	if frozen.Details.Period != "" {
		original, _ = studentremoval.ParsePeriods(frozen.Details.Period)
	}
	if err = studentremoval.ValidateSubmission(frozen.TypeCode, in.Description, original, in.Periods, len(in.AttachmentIDs)); err != nil {
		return out, err
	}
	submissionVersion := 1
	if applicationID == "" {
		applicationID = uuid.NewString()
		tag, e := tx.Exec(ctx, `INSERT INTO student_removal_applications(id,report_id,inspection_record_id,student_id,status,submission_version) VALUES($1,$2,$3,$4,'PENDING',1) ON CONFLICT(report_id,inspection_record_id,student_id) DO NOTHING`, applicationID, reportID, recordID, studentID)
		if e != nil {
			return out, e
		}
		if tag.RowsAffected() != 1 {
			return out, studentremoval.ErrConflict
		}
	} else {
		err = tx.QueryRow(ctx, `UPDATE student_removal_applications SET status='PENDING',submission_version=submission_version+1,row_version=row_version+1,student_message='',approved_periods='[]'::jsonb,updated_at=now() WHERE id=$1 RETURNING submission_version`, applicationID).Scan(&submissionVersion)
		if err != nil {
			return out, err
		}
	}
	periods, _ := json.Marshal(in.Periods)
	if in.Periods == nil {
		periods = []byte("[]")
	}
	_, err = tx.Exec(ctx, `INSERT INTO student_removal_submissions(application_id,version,report_id,publication_version_id,description,periods) VALUES($1,$2,$3,$4,$5,$6::jsonb)`, applicationID, submissionVersion, reportID, in.PublicationVersionID, in.Description, periods)
	if err != nil {
		return out, err
	}
	for _, id := range in.AttachmentIDs {
		tag, e := tx.Exec(ctx, `UPDATE student_removal_attachments SET application_id=$1,submission_version=$2 WHERE id=$3 AND student_id=$4 AND application_id IS NULL AND expired_at IS NULL`, applicationID, submissionVersion, id, studentID)
		if e != nil {
			return out, e
		}
		if tag.RowsAffected() != 1 {
			return out, studentremoval.ErrConflict
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,student_actor_id,action,resource_type,resource_id) VALUES($1,$2,'STUDENT_REMOVAL_SUBMITTED','student_removal',$3)`, uuid.NewString(), actorID, applicationID); err != nil {
		return out, err
	}
	out, err = readStudentApplication(ctx, tx, studentID, applicationID)
	if err != nil {
		return out, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO student_removal_idempotency(student_id,key,fingerprint,application_id,result_json) VALUES($1,$2,$3,$4,$5)`, studentID, key, fingerprint, applicationID, out); err != nil {
		return out, err
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

func readStudentApplication(ctx context.Context, tx pgx.Tx, studentID, applicationID string) (studentremoval.Application, error) {
	var out studentremoval.Application
	var periods, attachments []byte
	var submitted time.Time
	err := tx.QueryRow(ctx, `SELECT a.id::text,a.row_version,a.status,s.description,s.periods::text,a.student_message,s.submitted_at,COALESCE((SELECT jsonb_agg(jsonb_build_object('id',id::text) ORDER BY created_at,id) FROM student_removal_attachments WHERE application_id=a.id AND submission_version=a.submission_version AND expired_at IS NULL),'[]'::jsonb)::text FROM student_removal_applications a JOIN student_removal_submissions s ON s.application_id=a.id AND s.version=a.submission_version WHERE a.id=$1::uuid AND a.student_id=$2::uuid`, applicationID, studentID).Scan(&out.ID, &out.Version, &out.Status, &out.Description, &periods, &out.StudentMessage, &submitted, &attachments)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, studentremoval.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(periods, &out.Periods); err != nil {
		return out, err
	}
	if err = json.Unmarshal(attachments, &out.Attachments); err != nil {
		return out, err
	}
	out.SubmittedAt = submitted.Format(time.RFC3339)
	return out, nil
}
func (p *Postgres) WithdrawStudentRemoval(ctx context.Context, studentID, actorID, applicationID string, version int) error {
	if _, err := uuid.Parse(applicationID); err != nil {
		return studentremoval.ErrInvalidRequest
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var reportID string
	err = tx.QueryRow(ctx, `SELECT report_id::text FROM student_removal_applications WHERE id=$1::uuid AND student_id=$2::uuid`, applicationID, studentID).Scan(&reportID)
	if errors.Is(err, pgx.ErrNoRows) {
		return studentremoval.ErrNotFound
	}
	if err != nil {
		return err
	}
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM weekly_reports WHERE id=$1::uuid FOR UPDATE`, reportID).Scan(&status)
	if err != nil {
		return err
	}
	var everFinalized bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM weekly_report_reviews WHERE report_id=$1::uuid AND action='FINALIZED')`, reportID).Scan(&everFinalized); err != nil {
		return err
	}
	if status == reporting.ReportStatusFinalized || everFinalized {
		return studentremoval.ErrConflict
	}
	tag, err := tx.Exec(ctx, `UPDATE student_removal_applications SET status='WITHDRAWN',row_version=row_version+1,updated_at=now() WHERE id=$1::uuid AND student_id=$2::uuid AND row_version=$3 AND status='PENDING'`, applicationID, studentID, version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return studentremoval.ErrConflict
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,student_actor_id,action,resource_type,resource_id) VALUES($1,$2,'STUDENT_REMOVAL_WITHDRAWN','student_removal',$3)`, uuid.NewString(), actorID, applicationID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
