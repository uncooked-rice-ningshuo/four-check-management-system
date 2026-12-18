package store

import (
	"four-check-management-system/server/internal/reporting"
	"testing"
)

func TestSyncPoolPartialHours(t *testing.T) {
	d := map[string]any{"period": "3-5", "absenceHours": float64(3), "penaltyMultiplier": float64(2)}
	record := map[string]any{"typeCode": "ATTENDANCE_RATE", "details": d}
	omit, err := reduceSnapshot(record, reporting.SyncItem{Periods: []int{4}})
	if err != nil || omit || d["period"] != "3、5" || d["penaltyHours"] != float64(4) {
		t.Fatalf("%v %v", record, err)
	}
	if _, err := reduceSnapshot(record, reporting.SyncItem{Periods: []int{4}}); err == nil {
		t.Fatal("duplicate reduction")
	}
	if omit, err := reduceSnapshot(record, reporting.SyncItem{Periods: []int{3, 5}}); !omit || err != nil {
		t.Fatal("remaining periods")
	}
}
func TestSyncPoolSharedRecord(t *testing.T) {
	r := map[string]any{"typeCode": "LATE_RETURN", "responsibleStudents": []any{map[string]any{"id": "a"}, map[string]any{"id": "b"}}}
	omit, err := reduceSnapshot(r, reporting.SyncItem{StudentID: "a"})
	if err != nil || omit || len(r["responsibleStudents"].([]any)) != 1 {
		t.Fatal(r)
	}
}

func TestSyncPoolMergeManualAttendance(t *testing.T) {
	for _, tt := range []struct {
		manual   string
		expected string
		omit     bool
	}{{"1", "1", false}, {"2", "", true}} {
		details := map[string]any{"period": tt.manual, "penaltyMultiplier": float64(2)}
		record := map[string]any{"typeCode": "ATTENDANCE_RATE", "details": details}
		omit, err := mergePeriodEdits("1-2", record, nil, reporting.SyncItem{Periods: []int{2}})
		if err != nil || omit != tt.omit || !omit && details["period"] != tt.expected {
			t.Fatalf("merge %s: %v, %v", tt.manual, record, err)
		}
	}
	record := map[string]any{"typeCode": "ATTENDANCE_RATE", "details": map[string]any{"period": "1-2", "penaltyMultiplier": float64(2)}}
	_, err := mergePeriodEdits("1-2", record, []reporting.ReportCorrectionChange{{Field: "details.penaltyHours", AfterValue: []byte("99")}}, reporting.SyncItem{Periods: []int{2}})
	if err == nil {
		t.Fatal("manual conflicting penalty overwritten")
	}
}
