package store

import (
	"context"
	"encoding/json"
	"errors"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/mobile"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/workflow"
	"github.com/jackc/pgx/v5"
)

// Authorization changes are infrequent. A single transaction-scoped exclusive
// barrier avoids racing membership discovery. Mobile writers share it; they
// never lock a department before another department in arbitrary actor order.
func (p *Postgres) withAuthorizationAudit(ctx context.Context, metadata audit.Metadata, entry audit.Entry, mutation func(pgx.Tx) error) error {
	return p.withAudit(ctx, metadata, entry, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(42026,301)"); err != nil {
			return err
		}
		return mutation(tx)
	})
}

type mobileTx struct {
	*Postgres
	tx pgx.Tx
}

func (m mobileTx) Effective(ctx context.Context, id string) (permission.EffectiveResult, error) {
	profile, err := loadAccessProfile(ctx, m.tx, id)
	if err != nil {
		return permission.EffectiveResult{}, err
	}
	return permission.EvaluateProfile(profile), nil
}
func (m mobileTx) WithInspectionTransaction(ctx context.Context, fn func(inspection.InspectionTransaction) error) error {
	return inspectionDBError(fn(&inspectionTx{m.tx}))
}
func (m mobileTx) SubmitDepartmentBatch(ctx context.Context, c workflow.SubmitCommand) (workflow.Submission, error) {
	return runSubmitBatch(ctx, m.tx.Begin, c, true)
}
func (m mobileTx) ResubmitDepartmentBatch(ctx context.Context, c workflow.ResubmitCommand) (workflow.Submission, error) {
	return runResubmitBatch(ctx, m.tx.Begin, c, true)
}

func (p *Postgres) MobileWrite(ctx context.Context, s mobile.Session, req mobile.Request, meta audit.Metadata) (mobile.Receipt, error) {
	op, err := req.Normalize()
	if err != nil {
		return mobile.Receipt{}, err
	}
	return p.runMobileOperation(ctx, s, op, func(ctx context.Context, tx pgx.Tx) (mobileResult, error) {
		var input struct {
			Record inspection.InspectionInput `json:"record"`
			Scope  workflow.Scope             `json:"scope"`
		}
		if err := json.Unmarshal(req.Payload, &input); err != nil {
			return mobileResult{}, mobile.ErrInvalid
		}
		typeID := input.Record.InspectionTypeID
		switch req.Operation {
		case "SUBMIT":
			typeID = input.Scope.InspectionTypeID
		case "RESUBMIT":
			err := tx.QueryRow(ctx, "SELECT ds.inspection_type_id FROM department_submissions ds WHERE ds.id=$1 AND "+mobileBatch("$2"), req.TargetID, s.ActorID).Scan(&typeID)
			if errors.Is(err, pgx.ErrNoRows) {
				return mobileResult{}, workflow.ErrSubmissionMissing
			}
			if err != nil {
				return mobileResult{}, err
			}
		}
		var enabled bool
		err := tx.QueryRow(ctx, `SELECT g.enabled AND it.enabled FROM mobile_write_gates g JOIN inspection_types it ON it.id=g.inspection_type_id WHERE it.id=$1 FOR SHARE OF g,it`, typeID).Scan(&enabled)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !enabled {
			return mobileResult{}, mobile.ErrClosed
		}
		if err != nil {
			return mobileResult{}, err
		}
		account, err := scanAccount(tx.QueryRow(ctx, accountSelect+" WHERE id=$1", s.ActorID))
		if err != nil {
			return mobileResult{}, err
		}
		m := mobileTx{p, tx}
		return mobile.Execute(ctx, account, req, inspection.NewRecordService(m, m), workflow.NewService(m, m), meta)
	})
}

func (p *Postgres) MobileTypes(ctx context.Context) ([]mobile.Type, error) {
	rows, e := p.Pool.Query(ctx, `SELECT it.id,it.code,it.name,coalesce(g.enabled,false) FROM inspection_types it LEFT JOIN mobile_write_gates g ON g.inspection_type_id=it.id WHERE it.enabled ORDER BY it.sort_order,it.id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var result []mobile.Type
	for rows.Next() {
		var item mobile.Type
		if e = rows.Scan(&item.ID, &item.Code, &item.Name, &item.WriteEnabled); e != nil {
			return nil, e
		}
		if activeSubmissionType(item.Code) {
			result = append(result, item)
		}
	}
	return result, rows.Err()
}
