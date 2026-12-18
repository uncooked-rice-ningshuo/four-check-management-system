package store

import (
	"context"
	"errors"

	"four-check-management-system/server/internal/studentremoval"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (p *Postgres) SaveStudentRemovalAttachment(ctx context.Context, studentID, actorID, id, key, mime string, size int) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO student_removal_attachments(id,student_id,object_key,content_type,size_bytes) VALUES($1,$2,$3,$4,$5)`, id, studentID, key, mime, size); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,student_actor_id,action,resource_type,resource_id) VALUES($1,$2,'STUDENT_REMOVAL_ATTACHMENT_UPLOADED','student_removal_attachment',$3)`, uuid.NewString(), actorID, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (p *Postgres) FindStudentRemovalAttachment(ctx context.Context, studentID, actorID, id string) (string, string, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback(ctx)
	var key, mime string
	err = tx.QueryRow(ctx, `SELECT object_key,content_type FROM student_removal_attachments WHERE id=$1::uuid AND student_id=$2::uuid AND expired_at IS NULL`, id, studentID).Scan(&key, &mime)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", studentremoval.ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,student_actor_id,action,resource_type,resource_id) VALUES($1,$2,'STUDENT_REMOVAL_ATTACHMENT_READ','student_removal_attachment',$3)`, uuid.NewString(), actorID, id); err != nil {
		return "", "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return key, mime, nil
}
