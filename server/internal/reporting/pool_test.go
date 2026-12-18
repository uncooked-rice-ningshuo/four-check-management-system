package reporting

import (
	"context"
	"four-check-management-system/server/internal/audit"
	"testing"
)

func TestPoolPreviewRejectsWriteActions(t *testing.T) {
	for _, action := range []string{"stage", "discard", "list"} {
		_, err := (&Service{}).AddReportCorrection(context.Background(), "", "a0000000-0000-0000-0000-000000000009", AddReportCorrectionInput{PreviewOnly: true, PoolAction: action, RowVersion: 1, PoolToken: "token", ItemID: "a0000000-0000-0000-0000-000000000010", RequestID: "a0000000-0000-0000-0000-000000000008"}, audit.Metadata{})
		if err != ErrInvalidReportCorrection {
			t.Fatalf("%s: %v", action, err)
		}
	}
}
