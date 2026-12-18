package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/organization"
	"four-check-management-system/server/internal/permission"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// This test needs an empty disposable database: the caller drops the audit log.
func TestRemovalPermissionSnapshotsPostgres(t *testing.T) {
	url := os.Getenv("REMOVAL_PERMISSION_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires empty disposable REMOVAL_PERMISSION_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var exists bool
	if err = pool.QueryRow(ctx, `SELECT to_regclass('public.accounts') IS NOT NULL`).Scan(&exists); err != nil || exists {
		t.Fatal("requires empty database", err)
	}
	files, err := filepath.Glob("../../migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		raw, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = pool.Exec(ctx, string(raw)); e != nil {
			t.Fatal(path, e)
		}
	}
	db := &Postgres{Pool: pool}
	var office, role string
	if err = pool.QueryRow(ctx, `SELECT id::text FROM departments WHERE code='OFFICE'`).Scan(&office); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT id::text FROM organization_roles WHERE code='MEMBER'`).Scan(&role); err != nil {
		t.Fatal(err)
	}
	config, err := db.GetDepartmentDefaults(ctx, office)
	if err != nil {
		t.Fatal(err)
	}
	config.ReportScope.CanPublication = true
	config.ReportScope.CanRemovalHandle = true
	found := false
	for i := range config.ReportRoles {
		if config.ReportRoles[i].RoleCode == "MEMBER" {
			config.ReportRoles[i].CanPublication = true
			config.ReportRoles[i].CanRemovalHandle = false
			found = true
		}
	}
	if !found {
		t.Fatal("member role template missing")
	}
	mutation := audit.Mutation{Entry: audit.Entry{Action: audit.ActionOrganizationUpdated, ResourceType: "departmentDefaultPermissions", ResourceID: office}}
	config, err = db.SaveDepartmentDefaults(ctx, config, mutation)
	if err != nil {
		t.Fatal(err)
	}
	if !config.ReportScope.CanPublication || !config.ReportScope.CanRemovalHandle {
		t.Fatal("department flags not saved")
	}
	create := func() string {
		t.Helper()
		id := uuid.NewString()
		if _, e := pool.Exec(ctx, `INSERT INTO accounts(id,student_no,login_name,name,password_hash,status,system_role) VALUES($1,$2,$2,'Fixture','test-only','ACTIVE','MEMBER')`, id, "p"+id[:8]); e != nil {
			t.Fatal(e)
		}
		if e := db.AssignUserRole(ctx, organization.UserAssignment{AccountID: id, DepartmentID: office, DepartmentIDs: []string{office}, OrganizationRoleID: role}, audit.Mutation{Entry: audit.Entry{Action: audit.ActionOrganizationUpdated, ResourceType: "userAssignment", ResourceID: id}}); e != nil {
			t.Fatal(e)
		}
		return id
	}
	first := create()
	service := permission.NewService(db)
	check := func(id string, pub, handle bool) {
		t.Helper()
		effective, e := service.Effective(ctx, id)
		if e != nil {
			t.Fatal(e)
		}
		if effective.Allowed(permission.ActionReportPublication, permission.Scope{}) != pub || effective.Allowed(permission.ActionReportRemovalHandle, permission.Scope{}) != handle {
			t.Fatalf("unexpected effective grants for %s: %+v", id, effective.Permissions)
		}
	}
	check(first, true, false)
	for i := range config.ReportRoles {
		if config.ReportRoles[i].RoleCode == "MEMBER" {
			config.ReportRoles[i].CanPublication = false
			config.ReportRoles[i].CanRemovalHandle = true
		}
	}
	config, err = db.SaveDepartmentDefaults(ctx, config, mutation)
	if err != nil {
		t.Fatal(err)
	}
	check(first, true, false)
	second := create()
	check(second, false, true)
	config.ReportScope.CanPublication = false
	config.ReportScope.CanRemovalHandle = false
	if _, err = db.SaveDepartmentDefaults(ctx, config, mutation); err != nil {
		t.Fatal(err)
	}
	check(first, false, false)
	check(second, false, false)
}
