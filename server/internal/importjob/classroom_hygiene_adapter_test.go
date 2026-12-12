package importjob

import (
	"context"
	"encoding/json"
	"four-check-management-system/server/internal/inspection"
	"testing"
)

func classroomHygieneRepository() *hygieneReferences {
	r := hygieneRepository()
	r.objects.Classrooms = map[string][]HygieneNamedReference{"教学楼 101": {{ID: "c0000000-0000-0000-0000-000000000011", Name: "教学楼 101"}}}
	return r
}
func classroomHygieneRow(n int) ParsedRow {
	r := hygieneRow(n)
	delete(r.Values, "dormitory_name")
	r.Values["classroom_name"] = "教学楼 101"
	return r
}
func classroomHygieneScope() AttendanceImportScope {
	s := hygieneScope()
	s.TypeCode = inspection.InspectionTypeClassroomHygiene
	return s
}
func TestClassroomHygieneAdapterUsesOneStudentAndRoomDayKey(t *testing.T) {
	repo := classroomHygieneRepository()
	row := classroomHygieneRow(5)
	result, err := NewClassroomHygieneAdapter(repo).Validate(context.Background(), classroomHygieneScope(), []ParsedRow{row})
	if err != nil || result.ValidCount != 1 {
		t.Fatal(result, err)
	}
	var details inspection.ClassroomHygieneDetails
	if err := json.Unmarshal(result.Rows[0].Record.Input.Details, &details); err != nil {
		t.Fatal(err)
	}
	if details.ClassroomID != "c0000000-0000-0000-0000-000000000011" || details.AreaID != "" || len(details.ResponsibleStudentIDs) != 1 {
		t.Fatal(details)
	}
	duplicate := classroomHygieneRow(6)
	duplicate.Values["result"] = "合格"
	result, err = NewClassroomHygieneAdapter(repo).Validate(context.Background(), classroomHygieneScope(), []ParsedRow{row, duplicate})
	if err != nil || result.InvalidCount != 1 || !hasMorningError(result.Rows[1].Errors, ErrorDuplicateInBatch) {
		t.Fatal(result, err)
	}
}

// 一个教室同一天可以由多名责任人分别打扫：同教室同日不同学生必须各自成立，
// 重复判定只对「同一教室 + 同一天 + 同一责任人」成立。
func TestClassroomHygieneAdapterAllowsSeveralStudentsForSameRoomAndDay(t *testing.T) {
	repo := classroomHygieneRepository()
	repo.references.StudentsByNo["000002"] = AttendanceStudentReference{ID: "c0000000-0000-0000-0000-000000000009", StudentNo: "000002", Name: "虚构学生二", ClassID: "c0000000-0000-0000-0000-000000000002", ClassName: "示例班", Grade: "2026级"}
	first, second := classroomHygieneRow(5), classroomHygieneRow(6)
	second.Values["responsible_student_no"] = "000002"
	result, err := NewClassroomHygieneAdapter(repo).Validate(context.Background(), classroomHygieneScope(), []ParsedRow{first, second})
	if err != nil || result.ValidCount != 2 || result.InvalidCount != 0 {
		t.Fatal(result, err)
	}
	if result.Rows[0].Record.DedupKey == "" || result.Rows[0].Record.DedupKey == result.Rows[1].Record.DedupKey {
		t.Fatalf("责任学生必须参与记录身份：%q / %q", result.Rows[0].Record.DedupKey, result.Rows[1].Record.DedupKey)
	}
}
