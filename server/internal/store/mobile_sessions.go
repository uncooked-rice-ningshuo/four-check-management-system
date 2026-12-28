package store

import (
	"context"
	"errors"
	"four-check-management-system/server/internal/auth"
	"github.com/jackc/pgx/v5"
	"time"
)

// MobileSessions isolates refresh credentials while sharing logical session limits.
type MobileSessions struct{ DB *Postgres }

func (m MobileSessions) Save(ctx context.Context, s auth.RefreshSession, version int) error {
	return m.DB.saveSession(ctx, s, version, "MOBILE")
}
func (m MobileSessions) RevokeAll(ctx context.Context, accountID string, now time.Time) error {
	return m.DB.RevokeAll(ctx, accountID, now)
}

func (m MobileSessions) FindRefreshSession(ctx context.Context, hash string, now time.Time) (auth.RefreshSession, error) {
	var s auth.RefreshSession
	var reason *string
	err := m.DB.Pool.QueryRow(ctx, `SELECT r.id,r.account_id,r.token_hash,r.login_session_id,r.expires_at,r.revoked_at,l.revoked_reason
		FROM mobile_refresh_sessions r JOIN login_sessions l ON l.id=r.login_session_id WHERE r.token_hash=$1 AND l.purpose='MOBILE'`, hash).Scan(&s.ID, &s.AccountID, &s.TokenHash, &s.LoginSessionID, &s.ExpiresAt, &s.RevokedAt, &reason)
	if err == nil && reason != nil && *reason == "EVICTED" {
		return auth.RefreshSession{}, auth.ErrSessionEvicted
	}
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (s.RevokedAt != nil || !s.ExpiresAt.After(now))) {
		return auth.RefreshSession{}, auth.ErrInvalidRefreshToken
	}
	return s, err
}

// Rotate commits consumption and replacement together. Lock the account before
// sessions, matching password/status/permission mutations and preventing a stale
// account read from creating a session after those mutations have invalidated it.
func (m MobileSessions) Rotate(ctx context.Context, hash string, now time.Time, replacement auth.RefreshSession, expectedVersion int) error {
	tx, err := m.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var accountID string
	err = tx.QueryRow(ctx, `SELECT id FROM accounts WHERE id=$1 AND status='ACTIVE' AND session_version=$2 FOR UPDATE`, replacement.AccountID, expectedVersion).Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrInvalidRefreshToken
	}
	if err != nil {
		return err
	}
	var parentRevokedAt *time.Time
	var reason *string
	err = tx.QueryRow(ctx, `SELECT revoked_at,revoked_reason FROM login_sessions WHERE id=$1 AND account_id=$2 AND expires_at>clock_timestamp() AND purpose='MOBILE' FOR UPDATE`, replacement.LoginSessionID, accountID).Scan(&parentRevokedAt, &reason)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && parentRevokedAt != nil) {
		if reason != nil && *reason == "EVICTED" {
			return auth.ErrSessionEvicted
		}
		return auth.ErrInvalidRefreshToken
	}
	if err != nil {
		return err
	}
	consumed, err := tx.Exec(ctx, `UPDATE mobile_refresh_sessions SET revoked_at=$2 WHERE token_hash=$1 AND account_id=$3 AND login_session_id=$4 AND revoked_at IS NULL AND expires_at>clock_timestamp()
 AND EXISTS(SELECT 1 FROM login_sessions WHERE id=$4 AND expires_at>clock_timestamp())`, hash, now, accountID, replacement.LoginSessionID)
	if err != nil {
		return err
	}
	if consumed.RowsAffected() != 1 {
		return auth.ErrInvalidRefreshToken
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mobile_refresh_sessions(id,account_id,token_hash,login_session_id,expires_at) VALUES($1,$2,$3,$4,$5)`, replacement.ID, accountID, replacement.TokenHash, replacement.LoginSessionID, replacement.ExpiresAt); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE login_sessions SET expires_at=$2,last_seen_at=GREATEST(last_seen_at,$3) WHERE id=$1`, replacement.LoginSessionID, replacement.ExpiresAt, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Revoke 在退出登录时幂等地作废刷新会话。
func (m MobileSessions) Revoke(ctx context.Context, hash string, now time.Time) error {
	tx, err := m.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var accountID, sessionID string
	// A just-rotated token still identifies its own logical session. The account
	// lock serializes logout with rotation and prevents a new active refresh row.
	err = tx.QueryRow(ctx, `SELECT account_id,login_session_id FROM mobile_refresh_sessions WHERE token_hash=$1 AND expires_at>$2`, hash, now).Scan(&accountID, &sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return revokeMobileSession(ctx, tx, accountID, sessionID, now)
}

// RevokeMobileSession binds logout to the verified access session.
func (m MobileSessions) RevokeMobileSession(ctx context.Context, accountID, sessionID string, now time.Time) error {
	tx, err := m.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	return revokeMobileSession(ctx, tx, accountID, sessionID, now)
}

func revokeMobileSession(ctx context.Context, tx pgx.Tx, accountID, sessionID string, now time.Time) error {
	var err error
	var locked string
	if err = tx.QueryRow(ctx, `SELECT id FROM accounts WHERE id=$1 FOR UPDATE`, accountID).Scan(&locked); errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE login_sessions SET revoked_at=COALESCE(revoked_at,$2),revoked_reason=COALESCE(revoked_reason,'LOGOUT') WHERE id=$1 AND account_id=$3 AND purpose='MOBILE'`, sessionID, now, accountID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE mobile_refresh_sessions SET revoked_at=COALESCE(revoked_at,$2) WHERE login_session_id=$1 AND revoked_at IS NULL AND account_id=$3`, sessionID, now, accountID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// CheckAccessSession makes individual device revocation effective on the next API request.
func (m MobileSessions) CheckAccessSession(ctx context.Context, accountID, sessionID string, now time.Time) error {
	var lastSeen time.Time
	err := m.DB.Pool.QueryRow(ctx, `SELECT s.last_seen_at FROM login_sessions s
		WHERE s.id=$1 AND s.account_id=$2 AND s.purpose='MOBILE' AND s.revoked_at IS NULL AND s.expires_at>$3
		AND EXISTS (SELECT 1 FROM mobile_refresh_sessions r WHERE r.login_session_id=s.id AND r.revoked_at IS NULL AND r.expires_at>$3)`, sessionID, accountID, now).Scan(&lastSeen)
	if errors.Is(err, pgx.ErrNoRows) {
		var reason *string
		if e := m.DB.Pool.QueryRow(ctx, `SELECT revoked_reason FROM login_sessions WHERE id=$1 AND account_id=$2`, sessionID, accountID).Scan(&reason); e == nil && reason != nil && *reason == "EVICTED" {
			return auth.ErrSessionEvicted
		} else if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		return auth.ErrInvalidAccessToken
	}
	if err != nil {
		return err
	}
	if now.Sub(lastSeen) < 5*time.Minute {
		return nil
	}
	_, err = m.DB.Pool.Exec(ctx, `UPDATE login_sessions SET last_seen_at=$3 WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL AND last_seen_at<($3::timestamptz - interval '5 minutes')`, sessionID, accountID, now)
	return err
}
