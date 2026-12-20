package reporting

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/permission"
	"github.com/xuri/excelize/v2"
)

type disciplineArchiveExportStub struct {
	*reportingRepositoryStub
	raw          json.RawMessage
	recordedRows int
}

func (s *disciplineArchiveExportStub) DisciplineArchive(_ context.Context, _ ArchiveFilter) (json.RawMessage, error) {
	return s.raw, nil
}

func (s *disciplineArchiveExportStub) RecordDisciplineArchiveExport(_ context.Context, rows int, _ audit.Metadata) error {
	s.recordedRows = rows
	return nil
}

func TestExportDisciplineArchiveIncludesStudentName(t *testing.T) {
	repo := &disciplineArchiveExportStub{
		reportingRepositoryStub: &reportingRepositoryStub{},
		raw: json.RawMessage(`{
			"total": 1,
			"items": [
				{
					"studentNumber": "20230001",
					"studentName": "张三",
					"semester": "2025-2026-2",
					"tier": "警告",
					"amount": 4,
					"status": "APPROVED",
					"decisionSource": "TEACHER",
					"decidedAt": "2026-05-01T10:00:00Z"
				}
			]
		}`),
	}
	perms := reportingPermissionsStub{
		result: permission.EffectiveResult{
			Permissions: []permission.EffectivePermission{
				{Action: "DISCIPLINE_ARCHIVE_VIEW", Effect: permission.EffectAllow},
				{Action: "DISCIPLINE_ARCHIVE_EXPORT", Effect: permission.EffectAllow},
			},
		},
	}
	svc := NewService(repo, perms)

	data, err := svc.ExportDisciplineArchive(context.Background(), "actor-1", ArchiveFilter{}, audit.Metadata{})
	if err != nil {
		t.Fatalf("ExportDisciplineArchive failed: %v", err)
	}
	if repo.recordedRows != 1 {
		t.Fatalf("recordedRows = %d, want 1", repo.recordedRows)
	}

	book, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open excel: %v", err)
	}
	defer book.Close()

	rows, err := book.GetRows("Sheet1")
	if err != nil {
		t.Fatalf("get rows: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("row count = %d, want 2", len(rows))
	}
	if rows[0][0] != "学号" || rows[0][1] != "姓名" || rows[0][4] != "累计值" {
		t.Fatalf("unexpected headers: %v", rows[0])
	}
	if rows[1][0] != "20230001" || rows[1][1] != "张三" || rows[1][4] != "4" {
		t.Fatalf("unexpected data row: %v", rows[1])
	}
}
