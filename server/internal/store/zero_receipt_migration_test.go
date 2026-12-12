package store

import (
	"os"
	"strings"
	"testing"
)

func TestZeroReceiptLifecycleMigrationContract(t *testing.T) {
	sql, err := os.ReadFile("../../migrations/089_zero_receipt_lifecycle.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		"zero_receipt_state varchar(16) NOT NULL DEFAULT 'NONE'",
		"zero_receipt_invalidated_by_submission_id",
		"CREATE TABLE department_zero_receipt_events",
		"RECORDS_SUBMITTED",
		"later_submissions",
	} {
		if !strings.Contains(string(sql), fragment) {
			t.Errorf("zero receipt lifecycle migration missing %q", fragment)
		}
	}
}
