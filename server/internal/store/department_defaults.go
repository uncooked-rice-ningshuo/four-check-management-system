package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/organization"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (p *Postgres) GetDepartmentDefaults(ctx context.Context, departmentID string) (organization.DepartmentDefaultPermissions, error) {
	return getDepartmentDefaults(ctx, p.Pool, departmentID)
}

type departmentDefaultsReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func getDepartmentDefaults(ctx context.Context, reader departmentDefaultsReader, departmentID string) (organization.DepartmentDefaultPermissions, error) {
	result := organization.DepartmentDefaultPermissions{DepartmentID: departmentID, Scopes: []organization.DepartmentInspectionScope{}, InspectionRoles: []organization.InspectionRoleDefaults{}, ReportRoles: []organization.ReportRoleDefaults{}}
	if err := reader.QueryRow(ctx, `SELECT permission_version,role_policies,can_manage_morning_schedule,discipline_scope,discipline_enabled FROM departments WHERE id=$1::uuid`, departmentID).Scan(&result.Version, &result.RolePolicies, &result.CanManageMorningSchedule, &result.DisciplineScope, &result.DisciplineEnabled); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return result, organization.ErrInvalidInput
		}
		return result, err
	}
	if len(result.RolePolicies) == 0 {
		result.RolePolicies = organization.InitialRolePolicies()
	}
	result.ReportMaintenance.State = "unassigned"
	maintenanceErr := reader.QueryRow(ctx, `SELECT d.id::text,d.name FROM department_report_scopes s JOIN departments d ON d.id=s.department_id WHERE s.enabled`).Scan(&result.ReportMaintenance.DepartmentID, &result.ReportMaintenance.DepartmentName)
	if maintenanceErr != nil && !errors.Is(maintenanceErr, pgx.ErrNoRows) {
		return result, maintenanceErr
	}
	if maintenanceErr == nil {
		result.ReportMaintenance.State = "assigned"
	}
	err := reader.QueryRow(ctx, `SELECT enabled,can_view,can_generate,can_correct,can_review,can_return,can_finalize,
		can_publish,can_output_settings,can_archive,can_file_output,can_force_generate,can_obligation_manage,can_publication,can_removal_handle FROM department_report_scopes WHERE department_id=$1::uuid`, departmentID).
		Scan(&result.ReportScope.Enabled, &result.ReportScope.CanView, &result.ReportScope.CanGenerate, &result.ReportScope.CanCorrect,
			&result.ReportScope.CanReview, &result.ReportScope.CanReturn, &result.ReportScope.CanFinalize, &result.ReportScope.CanPublish,
			&result.ReportScope.CanOutputSettings, &result.ReportScope.CanArchive, &result.ReportScope.CanFileOutput, &result.ReportScope.CanForceGenerate, &result.ReportScope.CanObligationManage, &result.ReportScope.CanPublication, &result.ReportScope.CanRemovalHandle)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	rows, err := reader.Query(ctx, `SELECT department_id,inspection_type_id,can_enter,can_view,can_manage,can_review,can_export,enabled
		FROM department_inspection_scopes WHERE department_id=$1::uuid ORDER BY inspection_type_id`, departmentID)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var scope organization.DepartmentInspectionScope
		if err := rows.Scan(&scope.DepartmentID, &scope.InspectionTypeID, &scope.CanEnter, &scope.CanView, &scope.CanManage, &scope.CanReview, &scope.CanExport, &scope.Enabled); err != nil {
			rows.Close()
			return result, err
		}
		result.Scopes = append(result.Scopes, scope)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	rows, err = reader.Query(ctx, `SELECT inspection_type_id::text,role_code,can_view,can_enter,can_manage,can_review,can_export
		FROM department_inspection_role_defaults WHERE department_id=$1::uuid ORDER BY inspection_type_id,role_code`, departmentID)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var role organization.InspectionRoleDefaults
		if err := rows.Scan(&role.InspectionTypeID, &role.RoleCode, &role.CanView, &role.CanEnter, &role.CanManage, &role.CanReview, &role.CanExport); err != nil {
			rows.Close()
			return result, err
		}
		result.InspectionRoles = append(result.InspectionRoles, role)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	rows, err = reader.Query(ctx, `SELECT role_code,can_view,can_generate,can_correct,can_review,can_return,can_finalize,
		can_publish,can_output_settings,can_archive,can_file_output,can_force_generate,can_obligation_manage,can_publication,can_removal_handle FROM department_report_role_defaults WHERE department_id=$1::uuid ORDER BY role_code`, departmentID)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var role organization.ReportRoleDefaults
		if err := rows.Scan(&role.RoleCode, &role.CanView, &role.CanGenerate, &role.CanCorrect, &role.CanReview, &role.CanReturn,
			&role.CanFinalize, &role.CanPublish, &role.CanOutputSettings, &role.CanArchive, &role.CanFileOutput, &role.CanForceGenerate, &role.CanObligationManage, &role.CanPublication, &role.CanRemovalHandle); err != nil {
			return result, err
		}
		result.ReportRoles = append(result.ReportRoles, role)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	// Return a complete editable matrix. Missing persisted cells mean disabled,
	// so reading and saving an unchanged configuration remains valid.
	types, err := reader.Query(ctx, `SELECT id::text FROM inspection_types ORDER BY id`)
	if err != nil {
		return result, err
	}
	defer types.Close()
	roles := []string{"MEMBER", "MINISTER", "VICE_MINISTER", "PRESIDIUM", "TEACHER"}
	for types.Next() {
		var id string
		if err := types.Scan(&id); err != nil {
			return result, err
		}
		found := false
		for _, scope := range result.Scopes {
			if scope.InspectionTypeID == id {
				found = true
				break
			}
		}
		if !found {
			result.Scopes = append(result.Scopes, organization.DepartmentInspectionScope{DepartmentID: departmentID, InspectionTypeID: id})
		}
		for _, code := range roles {
			found = false
			for _, role := range result.InspectionRoles {
				if role.InspectionTypeID == id && role.RoleCode == code {
					found = true
					break
				}
			}
			if !found {
				result.InspectionRoles = append(result.InspectionRoles, organization.InspectionRoleDefaults{InspectionTypeID: id, RoleCode: code})
			}
		}
	}
	if err := types.Err(); err != nil {
		return result, err
	}
	for _, code := range roles {
		found := false
		for _, role := range result.ReportRoles {
			if role.RoleCode == code {
				found = true
				break
			}
		}
		if !found {
			result.ReportRoles = append(result.ReportRoles, organization.ReportRoleDefaults{RoleCode: code})
		}
	}
	return result, nil
}

func (p *Postgres) SaveDepartmentDefaults(ctx context.Context, input organization.DepartmentDefaultPermissions, mutation audit.Mutation) (organization.DepartmentDefaultPermissions, error) {
	result := input
	policies, err := json.Marshal(input.RolePolicies)
	if err != nil {
		return result, err
	}
	err = p.withAuthorizationAudit(ctx, mutation.Metadata, mutation.Entry, func(tx pgx.Tx) error {
		for _, policy := range input.RolePolicies {
			for _, action := range policy.OperationRanges {
				if err := validateRangeClasses(ctx, tx, action.Ranges); err != nil {
					return err
				}
			}
		}
		previous, err := getDepartmentDefaults(ctx, tx, input.DepartmentID)
		if err != nil {
			return err
		}
		liveChanged := previous.DisciplineEnabled != input.DisciplineEnabled || !slices.Equal(previous.DisciplineScope, input.DisciplineScope) || !sameDepartmentScopes(previous.Scopes, input.Scopes) || previous.ReportScope != input.ReportScope || previous.CanManageMorningSchedule != input.CanManageMorningSchedule
		if err := tx.QueryRow(ctx, `UPDATE departments SET permission_version=permission_version+1,updated_at=now(),role_policies=$3,can_manage_morning_schedule=$4,discipline_scope=coalesce($5,ARRAY[]::text[]),discipline_enabled=$6
			WHERE id=$1::uuid AND permission_version=$2 RETURNING permission_version`, input.DepartmentID, input.Version, policies, input.CanManageMorningSchedule, input.DisciplineScope, input.DisciplineEnabled).Scan(&result.Version); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return organization.ErrPermissionVersionConflict
			}
			return err
		}
		// The version update locks the department row, also used by department deactivation.
		var enabled, maintaining bool
		if err := tx.QueryRow(ctx, `SELECT d.enabled,COALESCE(s.enabled,false) FROM departments d LEFT JOIN department_report_scopes s ON s.department_id=d.id WHERE d.id=$1::uuid`, input.DepartmentID).Scan(&enabled, &maintaining); err != nil {
			return err
		}
		if maintaining && !input.ReportScope.Enabled {
			return organization.ErrReportMaintenanceRequired
		}
		if input.ReportScope.Enabled && !enabled {
			return organization.ErrInvalidInput
		}
		_, err = tx.Exec(ctx, `INSERT INTO department_report_scopes
			(department_id,enabled,can_view,can_generate,can_correct,can_review,can_return,can_finalize,can_publish,can_output_settings,can_archive,can_file_output,can_force_generate,can_obligation_manage,can_publication,can_removal_handle)
			VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
			ON CONFLICT(department_id) DO UPDATE SET enabled=EXCLUDED.enabled,can_view=EXCLUDED.can_view,
			can_generate=EXCLUDED.can_generate,can_correct=EXCLUDED.can_correct,can_review=EXCLUDED.can_review,
			can_return=EXCLUDED.can_return,can_finalize=EXCLUDED.can_finalize,can_publish=EXCLUDED.can_publish,
			can_output_settings=EXCLUDED.can_output_settings,can_archive=EXCLUDED.can_archive,can_file_output=EXCLUDED.can_file_output,can_force_generate=EXCLUDED.can_force_generate,can_obligation_manage=EXCLUDED.can_obligation_manage,can_publication=EXCLUDED.can_publication,can_removal_handle=EXCLUDED.can_removal_handle`, input.DepartmentID,
			input.ReportScope.Enabled, input.ReportScope.CanView, input.ReportScope.CanGenerate, input.ReportScope.CanCorrect,
			input.ReportScope.CanReview, input.ReportScope.CanReturn, input.ReportScope.CanFinalize, input.ReportScope.CanPublish,
			input.ReportScope.CanOutputSettings, input.ReportScope.CanArchive, input.ReportScope.CanFileOutput, input.ReportScope.CanForceGenerate, input.ReportScope.CanObligationManage, input.ReportScope.CanPublication, input.ReportScope.CanRemovalHandle)
		if err != nil {
			return err
		}
		for _, scope := range input.Scopes {
			_, err := tx.Exec(ctx, `INSERT INTO department_inspection_scopes(department_id,inspection_type_id,can_enter,can_view,can_manage,can_review,can_export,enabled)
				VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8)
				ON CONFLICT(department_id,inspection_type_id) DO UPDATE SET can_enter=EXCLUDED.can_enter,can_view=EXCLUDED.can_view,
				can_manage=EXCLUDED.can_manage,can_review=EXCLUDED.can_review,can_export=EXCLUDED.can_export,enabled=EXCLUDED.enabled,updated_at=now()`,
				scope.DepartmentID, scope.InspectionTypeID, scope.CanEnter, scope.CanView, scope.CanManage, scope.CanReview, scope.CanExport, scope.Enabled)
			if err != nil {
				return err
			}
		}
		for _, role := range input.InspectionRoles {
			_, err := tx.Exec(ctx, `INSERT INTO department_inspection_role_defaults
					(department_id,inspection_type_id,role_code,can_view,can_enter,can_manage,can_review,can_export)
					VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8)
					ON CONFLICT(department_id,inspection_type_id,role_code) DO UPDATE SET can_view=EXCLUDED.can_view,can_enter=EXCLUDED.can_enter,
				can_manage=EXCLUDED.can_manage,can_review=EXCLUDED.can_review,can_export=EXCLUDED.can_export`,
				input.DepartmentID, role.InspectionTypeID, role.RoleCode, role.CanView, role.CanEnter, role.CanManage, role.CanReview, role.CanExport)
			if err != nil {
				return err
			}
		}
		for _, role := range input.ReportRoles {
			_, err := tx.Exec(ctx, `INSERT INTO department_report_role_defaults
				(department_id,role_code,can_view,can_generate,can_correct,can_review,can_return,can_finalize,can_publish,can_output_settings,can_archive,can_file_output,can_force_generate,can_obligation_manage,can_publication,can_removal_handle)
				VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
				ON CONFLICT(department_id,role_code) DO UPDATE SET can_view=EXCLUDED.can_view,can_generate=EXCLUDED.can_generate,
				can_correct=EXCLUDED.can_correct,can_review=EXCLUDED.can_review,can_return=EXCLUDED.can_return,
				can_finalize=EXCLUDED.can_finalize,can_publish=EXCLUDED.can_publish,can_output_settings=EXCLUDED.can_output_settings,
				can_archive=EXCLUDED.can_archive,can_file_output=EXCLUDED.can_file_output,can_force_generate=EXCLUDED.can_force_generate,can_obligation_manage=EXCLUDED.can_obligation_manage,can_publication=EXCLUDED.can_publication,can_removal_handle=EXCLUDED.can_removal_handle`, input.DepartmentID, role.RoleCode, role.CanView, role.CanGenerate, role.CanCorrect,
				role.CanReview, role.CanReturn, role.CanFinalize, role.CanPublish, role.CanOutputSettings, role.CanArchive, role.CanFileOutput, role.CanForceGenerate, role.CanObligationManage, role.CanPublication, role.CanRemovalHandle)
			if err != nil {
				return err
			}
		}
		if liveChanged {
			if _, err := tx.Exec(ctx, `UPDATE accounts SET session_version=session_version+1,updated_at=now() WHERE id IN (SELECT account_id FROM user_org_roles WHERE department_id=$1::uuid)`, input.DepartmentID); err != nil {
				return err
			}
		}
		result.ReportMaintenance = organization.ReportMaintenance{State: "unassigned"}
		ownerErr := tx.QueryRow(ctx, `SELECT d.id::text,d.name FROM department_report_scopes s JOIN departments d ON d.id=s.department_id WHERE s.enabled`).Scan(&result.ReportMaintenance.DepartmentID, &result.ReportMaintenance.DepartmentName)
		if ownerErr != nil && !errors.Is(ownerErr, pgx.ErrNoRows) {
			return ownerErr
		}
		if ownerErr == nil {
			result.ReportMaintenance.State = "assigned"
		}
		if !liveChanged {
			return nil
		}
		if _, err = tx.Exec(ctx, `UPDATE refresh_sessions SET revoked_at=COALESCE(revoked_at,now())
			WHERE account_id IN (SELECT account_id FROM user_org_roles WHERE department_id=$1::uuid) AND revoked_at IS NULL`, input.DepartmentID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE mobile_refresh_sessions SET revoked_at=COALESCE(revoked_at,now())
            WHERE account_id IN (SELECT account_id FROM user_org_roles WHERE department_id=$1::uuid) AND revoked_at IS NULL`, input.DepartmentID)
		return err
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "department_report_scopes_one_enabled" {
			return result, organization.ErrReportMaintenanceAssigned
		}
		return result, err
	}
	return result, nil
}

// Editing templates must not revoke sessions merely because the UI orders rows differently.
func sameDepartmentScopes(left, right []organization.DepartmentInspectionScope) bool {
	if len(left) != len(right) {
		return false
	}
	indexed := make(map[string]organization.DepartmentInspectionScope, len(left))
	for _, scope := range left {
		indexed[scope.InspectionTypeID] = scope
	}
	for _, scope := range right {
		if previous, ok := indexed[scope.InspectionTypeID]; !ok || previous != scope {
			return false
		}
	}
	return true
}
