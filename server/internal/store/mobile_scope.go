package store

import (
	"fmt"
)

// Never infer an Excel owner from the account that performed the import job.
func mobileOwner(alias, actor string) string {
	return fmt.Sprintf(`((%[1]s.source='MANUAL' AND %[1]s.import_batch_id IS NULL AND %[1]s.created_by=%[2]s::uuid)
 OR (%[1]s.source='EXCEL' AND EXISTS(SELECT 1 FROM import_batches mobile_import
 WHERE mobile_import.id=%[1]s.import_batch_id AND mobile_import.status='CONFIRMED' AND mobile_import.created_by=%[2]s::uuid)))`, alias, actor)
}

// All revisions must describe the same live, wholly owned set. A missing
// member, mixed submission, deleted row or unverifiable snapshot fails closed.
func mobileBatch(actor string) string {
	return `(ds.created_by=` + actor + `::uuid AND ds.submission_kind='RECORDS'
 AND EXISTS(SELECT 1 FROM department_submission_revisions latest WHERE latest.submission_id=ds.id AND latest.revision_no=ds.revision_no)
 AND NOT EXISTS(SELECT 1 FROM department_submission_revisions hist WHERE hist.submission_id=ds.id AND (
 cardinality(hist.record_ids)=0 OR cardinality(hist.record_ids)<>(SELECT count(*) FROM inspection_records member WHERE member.submission_id=ds.id AND member.deleted_at IS NULL)
 OR EXISTS(SELECT 1 FROM unnest(hist.record_ids) ids(id) WHERE NOT EXISTS(
 SELECT 1 FROM inspection_records member WHERE member.id=ids.id AND member.submission_id=ds.id AND member.deleted_at IS NULL AND ` + mobileOwner("member", actor) + `))
 OR jsonb_array_length(hist.records_snapshot)<>cardinality(hist.record_ids)
 OR (SELECT count(DISTINCT snap#>>'{record,id}') FROM jsonb_array_elements(hist.records_snapshot) snap)<>cardinality(hist.record_ids)
 OR EXISTS(SELECT 1 FROM jsonb_array_elements(hist.records_snapshot) snap WHERE (snap#>>'{record,id}'=ANY(hist.record_ids::text[])) IS NOT TRUE OR
 (CASE WHEN snap#>>'{record,source}'='MANUAL' THEN snap#>>'{record,created_by}'=` + actor + `::uuid::text
 WHEN snap#>>'{record,source}'='EXCEL' THEN EXISTS(SELECT 1 FROM import_batches b WHERE b.id::text=snap#>>'{record,import_batch_id}' AND b.status='CONFIRMED' AND b.created_by=` + actor + `::uuid)
 ELSE false END) IS NOT TRUE)
 )))`
}

func mobileRecordScope(actorID string, args *[]any) string {
	*args = append(*args, actorID)
	ref := fmt.Sprintf("$%d", len(*args))
	return "(" + mobileOwner("ir", ref) + ` AND (ir.submission_id IS NULL OR EXISTS (SELECT 1 FROM department_submissions ds WHERE ds.id=ir.submission_id AND ` + mobileBatch(ref) + ")))"
}
