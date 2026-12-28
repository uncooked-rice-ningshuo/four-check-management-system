package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"four-check-management-system/server/internal/inspection"
)

func TestMobileRecordProjection(t *testing.T) {
	r := inspection.InspectionRecord{StudentNumber: "hidden-number", CreatedBy: "hidden-account", ImportBatchID: "hidden-import",
		Details: &inspection.AttendanceDetails{CourseAbsenceDetails: inspection.CourseAbsenceDetails{StudentID: "hidden-id", AbsenceHours: 1.5, Remark: "hidden-text"}}}
	item, e := mobileRecord(r, false)
	if e != nil {
		t.Fatal(e)
	}
	b, e := json.Marshal(item)
	if e != nil || strings.Contains(string(b), "hidden-") || !strings.Contains(string(b), `"absenceHours":1.5`) {
		t.Fatal("candidate projection changed", e)
	}
	detail, e := mobileRecord(r, true)
	if e != nil {
		t.Fatal(e)
	}
	b, e = json.Marshal(detail)
	if e != nil || strings.Contains(string(b), "hidden-number") || strings.Contains(string(b), "hidden-account") || strings.Contains(string(b), "hidden-import") || !strings.Contains(string(b), "hidden-text") {
		t.Fatal("detail projection changed", e)
	}
}
