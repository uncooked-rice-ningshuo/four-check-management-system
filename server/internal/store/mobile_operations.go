package store

import (
	"bytes"
	"context"
	"errors"

	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/mobile"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/workflow"
	"github.com/jackc/pgx/v5"
)

// mobileResult is persisted with the business change, never serialized directly.
type mobileResult = mobile.Result

type mobileWrite func(context.Context, pgx.Tx) (mobileResult, error)

// QueryMobileOperation never reserves a key. A missing row can still be in flight.
func (p *Postgres) QueryMobileOperation(ctx context.Context, s mobile.Session, key string) (mobile.Receipt, error) {
	if !mobile.ValidID(key) {
		return mobile.Receipt{}, mobile.ErrInvalid
	}
	r := mobile.Receipt{Key: key}
	tx, err := p.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return mobile.Receipt{}, err
	}
	defer tx.Rollback(ctx)
	var ref mobile.Receipt
	var admin bool
	err = tx.QueryRow(ctx, `SELECT COALESCE(o.outcome,''),COALESCE(o.operation,''),COALESCE(o.resource_id::text,''),COALESCE(o.row_version,0),COALESCE(o.revision_no,0),a.is_super_admin
 FROM accounts a JOIN login_sessions l ON l.account_id=a.id
 LEFT JOIN mobile_operations o ON o.actor_id=a.id AND o.operation_key=$4
 WHERE a.id=$1 AND a.status='ACTIVE' AND NOT a.must_change_password AND a.session_version=$2
 AND l.id=$3 AND l.purpose='MOBILE' AND l.revoked_at IS NULL AND l.expires_at>clock_timestamp() AND $5::timestamptz>clock_timestamp()
 AND EXISTS(SELECT 1 FROM mobile_refresh_sessions f WHERE f.login_session_id=l.id AND f.revoked_at IS NULL AND f.expires_at>clock_timestamp())`, s.ActorID, s.Version, s.SID, key, s.AccessExpiresAt).Scan(&r.Outcome, &ref.Operation, &ref.ResourceID, &ref.RowVersion, &ref.RevisionNo, &admin)
	if errors.Is(err, pgx.ErrNoRows) {
		return mobile.Receipt{}, mobile.ErrSession
	}
	if err == nil && r.Outcome == "" {
		return mobile.Receipt{}, mobile.ErrMissing
	}
	if err != nil || r.Outcome != "APPLIED" {
		return r, err
	}
	// Reauthorize in the same snapshot as ownership. Never replace original
	// receipt versions with current row versions, even after a later resubmission.
	profile, err := loadAccessProfile(ctx, tx, s.ActorID)
	if err != nil {
		return mobile.Receipt{}, err
	}
	effective := permission.EvaluateProfile(profile)
	args := []any{ref.ResourceID}
	var sql string
	if ref.Operation == "CREATE" || ref.Operation == "UPDATE" {
		access := inspection.MutationAccess{ActorID: s.ActorID, MobileOnly: true, Unrestricted: admin, Permissions: effective.Permissions}
		sql = "SELECT EXISTS(SELECT 1 " + inspectionFrom + " WHERE ir.id=$1 AND ir.deleted_at IS NULL AND " + inspectionAccessSQL(access, "read", &args)
		if !admin && effective.ConfirmedInspectionsOnly {
			sql += " AND " + confirmedInspectionSQL
		}
	} else {
		access := workflow.ViewAccess{ActorID: s.ActorID, MemberDepartmentIDs: effective.DepartmentIDs, MobileOnly: true, Unrestricted: admin, IsMember: effective.SystemRole == permission.SystemRoleMember, Permissions: effective.Permissions, ConfirmedOnly: !admin && effective.ConfirmedInspectionsOnly}
		sql = "SELECT EXISTS(SELECT 1 " + submissionTables + " WHERE ds.id=$1 AND " + submissionVisibilitySQL(access, &args)
	}
	var visible bool
	if err = tx.QueryRow(ctx, sql+")", args...).Scan(&visible); err != nil {
		return mobile.Receipt{}, err
	}
	if visible {
		ref.Key, ref.Outcome = r.Key, r.Outcome
		return ref, nil
	}
	return r, nil
}

func (p *Postgres) ResolveMobileOperation(ctx context.Context, s mobile.Session, req mobile.Request) (mobile.Receipt, error) {
	op, err := req.Normalize()
	if err != nil {
		return mobile.Receipt{}, err
	}
	return p.runMobileOperation(ctx, s, op, nil)
}

// runMobileOperation serializes the write and explicit cancellation before any
// effects. After waiting, READ COMMITTED must see the winner's committed receipt.
// A nil write explicitly fences late arrivals. Never call it on lookup failure.
func (p *Postgres) runMobileOperation(ctx context.Context, s mobile.Session, op mobile.Operation, write mobileWrite) (mobile.Receipt, error) {
	var receipt mobile.Receipt
	err := pgx.BeginTxFunc(ctx, p.Pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout='2s'"); err != nil {
			return err
		}
		if write != nil {
			// Serialize changes to permission sources, never unrelated mobile writers.
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(42026, 301)"); err != nil {
				return err
			}
		}
		var ok bool
		err := tx.QueryRow(ctx, `SELECT true FROM accounts WHERE id=$1 AND status='ACTIVE' AND NOT must_change_password AND session_version=$2 FOR SHARE`, s.ActorID, s.Version).Scan(&ok)
		if err == nil {
			err = tx.QueryRow(ctx, `SELECT true FROM login_sessions WHERE id=$1 AND account_id=$2 AND purpose='MOBILE'
 AND revoked_at IS NULL AND expires_at>clock_timestamp() FOR SHARE`, s.SID, s.ActorID).Scan(&ok)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return mobile.ErrSession
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "mobile:"+s.ActorID+":"+op.Key); err != nil {
			return err
		}

		// Finish all advisory lock waits before checking credential expiry.
		if write == nil {
			if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "resolve:"+s.ActorID); err != nil {
				return err
			}
		}
		err = tx.QueryRow(ctx, `SELECT true FROM mobile_refresh_sessions f JOIN login_sessions l ON l.id=f.login_session_id
 WHERE l.id=$1 AND $2::timestamptz>clock_timestamp() AND l.expires_at>clock_timestamp() AND f.revoked_at IS NULL AND f.expires_at>clock_timestamp() FOR SHARE OF f`, s.SID, s.AccessExpiresAt).Scan(&ok)
		if errors.Is(err, pgx.ErrNoRows) {
			return mobile.ErrSession
		}
		if err != nil {
			return err
		}
		var kind string
		receipt.Key = op.Key
		var hash []byte
		err = tx.QueryRow(ctx, `SELECT operation,fingerprint,outcome FROM mobile_operations WHERE actor_id=$1 AND operation_key=$2`, s.ActorID, op.Key).Scan(&kind, &hash, &receipt.Outcome)
		if err == nil {
			if kind != op.Kind || !bytes.Equal(hash, op.Fingerprint[:]) {
				return mobile.ErrConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		var result mobileResult
		if write == nil {
			// Only new tombstones count against quota.
			if err = tx.QueryRow(ctx, `SELECT count(*)<10000 AND count(*) FILTER(WHERE created_at>clock_timestamp()-interval '1 minute')<30
 FROM mobile_operations WHERE actor_id=$1 AND outcome='NOT_APPLIED'`, s.ActorID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return mobile.ErrQuota
			}
			receipt.Outcome = "NOT_APPLIED"
		} else {
			result, err = write(ctx, tx)
			if err != nil {
				return err
			}
			receipt.Outcome = "APPLIED"
		}
		_, err = tx.Exec(ctx, `INSERT INTO mobile_operations(actor_id,operation_key,operation,fingerprint,outcome,resource_id,row_version,revision_no)
 VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,NULLIF($7,0),$8)`, s.ActorID, op.Key, op.Kind, op.Fingerprint[:], receipt.Outcome, result.ResourceID, result.Version, result.Revision)
		return err
	})
	if err != nil {
		return mobile.Receipt{}, err
	}
	if receipt.Outcome == "APPLIED" {
		return p.QueryMobileOperation(ctx, s, op.Key)
	}
	return receipt, nil
}
