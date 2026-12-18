package store

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
)

// ExpireRemovalProof claims one expired proof at a time. A failed object
// deletion leaves the row available for an idempotent retry on the next run.
func (p *Postgres) ExpireRemovalProof(ctx context.Context, remove func(context.Context, string) error) (bool, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var id, key string
	err = tx.QueryRow(ctx, `SELECT f.id::text,f.object_key FROM student_removal_attachments f
 LEFT JOIN student_removal_submissions s ON s.application_id=f.application_id AND s.version=f.submission_version
 LEFT JOIN student_removal_applications a ON a.id=s.application_id
 WHERE f.expired_at IS NULL AND ((f.application_id IS NULL AND f.created_at<=now()-interval '4 years') OR
 (s.submitted_at<=now()-interval '4 years'
 AND a.status IN ('PUBLISHED','REJECTED','WITHDRAWN') AND EXISTS
 (SELECT 1 FROM weekly_report_reviews w WHERE w.report_id=a.report_id AND w.action='FINALIZED')))
 ORDER BY COALESCE(s.submitted_at,f.created_at),f.id LIMIT 1 FOR UPDATE OF f SKIP LOCKED`).Scan(&id, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !strings.HasPrefix(key, "student-removal/") || strings.Contains(key, "..") {
		return false, errors.New("invalid proof key")
	}
	if err = remove(ctx, key); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, "UPDATE student_removal_attachments SET expired_at=now() WHERE id=$1", id); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
