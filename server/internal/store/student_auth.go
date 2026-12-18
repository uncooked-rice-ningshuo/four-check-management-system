package store

import (
	"context"
	"errors"
	"time"

	"four-check-management-system/server/internal/studentauth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// StudentAuthStore isolates student principals and their credentials from staff.
type StudentAuthStore struct{ DB *Postgres }

func (s StudentAuthStore) Activate(ctx context.Context, number, name, hash string) error {
	tx, err := s.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var studentID string
	err = tx.QueryRow(ctx, `SELECT id FROM students WHERE student_no=$1 AND name=$2 AND enabled AND enrollment_status='ENROLLED' FOR UPDATE`, number, name).Scan(&studentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return studentauth.ErrInvalidCredentials
	}
	if err != nil {
		return err
	}
	id := uuid.NewString()
	tag, err := tx.Exec(ctx, `INSERT INTO student_accounts(id,student_id,password_hash) VALUES($1,$2,$3) ON CONFLICT(student_id) DO NOTHING`, id, studentID, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return studentauth.ErrInvalidCredentials
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,student_actor_id,action,resource_type,resource_id) VALUES($1,$2::uuid,'STUDENT_ACTIVATED','student_account',$2::uuid::text)`, uuid.NewString(), id)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const studentPrincipalQuery = `SELECT a.id,a.student_id,s.student_no,s.name,a.password_hash,a.status,a.must_change_password,a.version,
 s.gender,g.name,COALESCE(m.name,''),COALESCE(c.name,'')
 FROM student_accounts a JOIN students s ON s.id=a.student_id
 JOIN grades g ON g.id=s.grade_id LEFT JOIN majors m ON m.id=s.major_id LEFT JOIN classes c ON c.id=s.class_id`

func scanStudent(row pgx.Row) (studentauth.Principal, error) {
	var p studentauth.Principal
	err := row.Scan(&p.ID, &p.StudentID, &p.StudentNo, &p.Name, &p.PasswordHash, &p.Status, &p.MustChangePassword, &p.Version, &p.Gender, &p.Grade, &p.Major, &p.ClassName)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, studentauth.ErrInvalidCredentials
	}
	return p, err
}
func (s StudentAuthStore) FindForLogin(ctx context.Context, number string) (studentauth.Principal, error) {
	return scanStudent(s.DB.Pool.QueryRow(ctx, studentPrincipalQuery+` WHERE s.student_no=$1 AND s.enabled AND s.enrollment_status='ENROLLED'`, number))
}
func (s StudentAuthStore) StartSession(ctx context.Context, principal studentauth.Principal, session studentauth.Session, now time.Time) error {
	tx, err := s.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// All multi-row authentication mutations lock roster, account, then session.
	var eligible bool
	err = tx.QueryRow(ctx, `SELECT enabled AND enrollment_status='ENROLLED' FROM students WHERE id=$1 FOR UPDATE`, principal.StudentID).Scan(&eligible)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !eligible) {
		return studentauth.ErrInvalidCredentials
	}
	if err != nil {
		return err
	}
	var version int64
	err = tx.QueryRow(ctx, `SELECT version FROM student_accounts WHERE id=$1 AND student_id=$2 AND status='ACTIVE' FOR NO KEY UPDATE`, principal.ID, principal.StudentID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return studentauth.ErrInvalidCredentials
	}
	if err != nil {
		return err
	}
	if version != principal.Version {
		return studentauth.ErrInvalidCredentials
	}
	_, err = tx.Exec(ctx, `WITH evicted AS (UPDATE student_sessions SET revoked_at=$2 WHERE id IN (SELECT id FROM student_sessions WHERE student_account_id=$1 AND revoked_at IS NULL AND expires_at>$2 ORDER BY last_seen_at DESC,created_at DESC,id DESC OFFSET 1) RETURNING id) INSERT INTO audit_logs(id,student_actor_id,action,resource_type,resource_id) SELECT gen_random_uuid(),$1::uuid,'STUDENT_SESSION_EVICTED','student_session',id::text FROM evicted`, principal.ID, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO student_sessions(id,student_account_id,token_hash,expires_at,created_at,last_seen_at) VALUES($1,$2,$3,$4,$5,$5)`, session.ID, principal.ID, session.TokenHash, session.ExpiresAt, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE student_accounts SET last_login_at=$2 WHERE id=$1`, principal.ID, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,student_actor_id,action,resource_type,resource_id) VALUES($1,$2::uuid,'STUDENT_LOGIN','student_session',$3)`, uuid.NewString(), principal.ID, session.ID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (s StudentAuthStore) RotateSession(ctx context.Context, old string, replacement studentauth.Session, now time.Time) (studentauth.Principal, string, error) {
	tx, err := s.DB.Pool.Begin(ctx)
	if err != nil {
		return studentauth.Principal{}, "", err
	}
	defer tx.Rollback(ctx)
	var id, account, student string
	err = tx.QueryRow(ctx, `SELECT ss.id,ss.student_account_id,a.student_id FROM student_sessions ss JOIN student_accounts a ON a.id=ss.student_account_id WHERE ss.token_hash=$1`, old).Scan(&id, &account, &student)
	if errors.Is(err, pgx.ErrNoRows) {
		return studentauth.Principal{}, "", studentauth.ErrInvalidSession
	}
	if err != nil {
		return studentauth.Principal{}, "", err
	}
	var eligible bool
	err = tx.QueryRow(ctx, `SELECT enabled AND enrollment_status='ENROLLED' FROM students WHERE id=$1 FOR UPDATE`, student).Scan(&eligible)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !eligible) {
		return studentauth.Principal{}, "", studentauth.ErrInvalidSession
	}
	if err != nil {
		return studentauth.Principal{}, "", err
	}
	var active bool
	err = tx.QueryRow(ctx, `SELECT status='ACTIVE' FROM student_accounts WHERE id=$1 AND student_id=$2 FOR NO KEY UPDATE`, account, student).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return studentauth.Principal{}, "", studentauth.ErrInvalidSession
	}
	if err != nil {
		return studentauth.Principal{}, "", err
	}
	err = tx.QueryRow(ctx, `SELECT id FROM student_sessions WHERE id=$1 AND token_hash=$2 AND revoked_at IS NULL AND expires_at>$3 FOR UPDATE`, id, old, now).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return studentauth.Principal{}, "", studentauth.ErrInvalidSession
	}
	if err != nil {
		return studentauth.Principal{}, "", err
	}
	p, err := scanStudent(tx.QueryRow(ctx, studentPrincipalQuery+` WHERE a.id=$1`, account))
	if err != nil {
		return p, "", err
	}
	_, err = tx.Exec(ctx, `DELETE FROM student_refresh_history WHERE expires_at <= $1`, now)
	if err != nil {
		return p, "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO student_refresh_history(token_hash,session_id,expires_at) SELECT token_hash,id,expires_at FROM student_sessions WHERE id=$1`, id)
	if err != nil {
		return p, "", err
	}
	_, err = tx.Exec(ctx, `UPDATE student_sessions SET token_hash=$2,expires_at=$3,last_seen_at=GREATEST(last_seen_at,$4) WHERE id=$1`, id, replacement.TokenHash, replacement.ExpiresAt, now)
	if err != nil {
		return p, "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return p, "", err
	}
	return p, id, nil
}
func (s StudentAuthStore) CheckSession(ctx context.Context, account, id string, now time.Time) (studentauth.Principal, error) {
	tx, err := s.DB.Pool.Begin(ctx)
	if err != nil {
		return studentauth.Principal{}, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE student_sessions ss SET last_seen_at=GREATEST(ss.last_seen_at,$3) FROM student_accounts a,students s WHERE ss.id=$1 AND ss.student_account_id=$2 AND ss.student_account_id=a.id AND a.student_id=s.id AND ss.revoked_at IS NULL AND ss.expires_at>$3 AND a.status='ACTIVE' AND s.enabled AND s.enrollment_status='ENROLLED'`, id, account, now)
	if err != nil {
		return studentauth.Principal{}, err
	}
	if tag.RowsAffected() != 1 {
		return studentauth.Principal{}, studentauth.ErrInvalidSession
	}
	p, err := scanStudent(tx.QueryRow(ctx, studentPrincipalQuery+` WHERE a.id=$1`, account))
	if err != nil {
		return p, err
	}
	if err = tx.Commit(ctx); err != nil {
		return p, err
	}
	return p, nil
}
func (s StudentAuthStore) RevokeSession(ctx context.Context, hash, sessionID string, now time.Time) error {
	tx, err := s.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id, account string
	err = tx.QueryRow(ctx, `UPDATE student_sessions SET revoked_at=$2 WHERE (($3 <> '' AND id::text=$3) OR ($3 = '' AND (token_hash=$1 OR id IN (SELECT session_id FROM student_refresh_history WHERE token_hash=$1 AND expires_at>$2)))) AND revoked_at IS NULL RETURNING id,student_account_id`, hash, now, sessionID).Scan(&id, &account)
	if errors.Is(err, pgx.ErrNoRows) && sessionID == "" {
		// A concurrent rotation may commit after the UPDATE statement snapshot.
		// A new statement sees the consumed-hash mapping and revokes that session.
		err = tx.QueryRow(ctx, `UPDATE student_sessions SET revoked_at=$2 WHERE id IN (SELECT session_id FROM student_refresh_history WHERE token_hash=$1 AND expires_at>$2) AND revoked_at IS NULL RETURNING id,student_account_id`, hash, now).Scan(&id, &account)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,student_actor_id,action,resource_type,resource_id) VALUES($1,$2::uuid,'STUDENT_LOGOUT','student_session',$3)`, uuid.NewString(), account, id)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (s StudentAuthStore) ChangePassword(ctx context.Context, p studentauth.Principal, hash string) error {
	tx, err := s.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE student_accounts a SET password_hash=$2,must_change_password=false,version=version+1,updated_at=now() FROM students s WHERE a.id=$1 AND a.version=$3 AND a.status='ACTIVE' AND s.id=a.student_id AND s.enabled AND s.enrollment_status='ENROLLED'`, p.ID, hash, p.Version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return studentauth.ErrInvalidSession
	}
	_, err = tx.Exec(ctx, `UPDATE student_sessions SET revoked_at=now() WHERE student_account_id=$1 AND revoked_at IS NULL`, p.ID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,student_actor_id,action,resource_type,resource_id) VALUES($1,$2::uuid,'STUDENT_PASSWORD_CHANGED','student_account',$2::uuid::text)`, uuid.NewString(), p.ID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
