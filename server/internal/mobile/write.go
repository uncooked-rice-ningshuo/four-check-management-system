package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/workflow"
)

var ErrClosed = errors.New("mobile writes disabled")

// Result never includes submitted content. References require fresh read permission.
type Result struct {
	ResourceID string
	Version    int
	Revision   *int
}

// Execute uses services bound to the receipt transaction by the repository.
func Execute(ctx context.Context, account auth.Account, req Request, records *inspection.RecordService, batches *workflow.Service, meta audit.Metadata) (Result, error) {
	var body struct {
		inspection.InspectionEdit
		Scope   workflow.Scope             `json:"scope"`
		Records []workflow.VersionedRecord `json:"records"`
	}
	if err := json.Unmarshal(req.Payload, &body); err != nil {
		return Result{}, ErrInvalid
	}
	switch req.Operation {
	case "CREATE", "UPDATE":
		actor := ManualActor(account)
		var rec inspection.InspectionRecord
		var err error
		if req.Operation == "CREATE" {
			rec, err = records.Create(ctx, actor, body.Record, meta)
		} else {
			rec, err = records.Update(ctx, actor, req.TargetID, body.InspectionEdit, meta)
		}
		if err != nil {
			return Result{}, err
		}
		_, _, _, _, _, _, h, rooms := inspection.InspectionDetailReferences(rec.Details)
		if h != nil && (len(h.ResponsibleStudentIDs) != 1 || len(h.ResponsibleClassIDs) != 1 || len(rooms) > 1) {
			return Result{}, inspection.ErrInspectionRequest
		}
		return Result{ResourceID: rec.ID, Version: rec.RowVersion}, nil
	case "SUBMIT", "RESUBMIT":
		actor := workflow.Actor{ID: account.ID, IsSuperAdmin: account.IsSuperAdmin, MobileOnly: true}
		var batch workflow.Submission
		var err error
		if req.Operation == "SUBMIT" {
			batch, err = batches.Submit(ctx, actor, workflow.SubmitInput{Kind: workflow.SubmissionKindRecords, Scope: body.Scope, Records: body.Records, IdempotencyKey: req.OperationKey}, meta)
		} else {
			batch, err = batches.Resubmit(ctx, actor, req.TargetID, workflow.ResubmitInput{Kind: workflow.SubmissionKindRecords, Version: body.Version, Records: body.Records}, meta)
		}
		if err != nil {
			return Result{}, err
		}
		return Result{ResourceID: batch.ID, Version: batch.RowVersion, Revision: &batch.RevisionNo}, nil
	default:
		return Result{}, ErrInvalid
	}
}

func ManualActor(a auth.Account) inspection.ManualActor {
	return inspection.ManualActor{MobileOnly: true, ID: a.ID, IsAdmin: a.SystemRole == auth.SystemRoleAdmin, IsMember: a.SystemRole == auth.SystemRoleMember, IsSuperAdmin: a.IsSuperAdmin, PrimaryDepartmentID: a.PrimaryDepartmentID, DepartmentIDs: a.DepartmentIDs}
}

type Type struct {
	ID             string `json:"id"`
	Code           string `json:"code"`
	Name           string `json:"name"`
	WriteEnabled   bool   `json:"writeEnabled"`
	CanView        bool   `json:"canView"`
	CanEnter       bool   `json:"canEnter"`
	CanReadBatches bool   `json:"canReadBatches"`
	CanSubmit      bool   `json:"canSubmit"`
}
