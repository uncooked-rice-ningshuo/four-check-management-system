package importjob

import (
	"context"
	"encoding/json"
	"four-check-management-system/server/internal/inspection"
	"testing"
)

type hygieneReferences struct {
	fakeAttendanceReferenceRepository
	objects   HygieneImportObjects
	objectErr error
}

func (r *hygieneReferences) LoadHygieneImportObjects(context.Context, HygieneImportLookup) (HygieneImportObjects, error) {
	return r.objects, r.objectErr
}
func hygieneRepository() *hygieneReferences {
	return &hygieneReferences{fakeAttendanceReferenceRepository: fakeAttendanceReferenceRepository{references: morningRefs()}, objects: HygieneImportObjects{Dormitories: map[string][]HygieneNamedReference{"示例区 示例楼 101": {{ID: "c0000000-0000-0000-0000-000000000003", Name: "示例区 示例楼 101"}}}}}
}
func hygieneScope() AttendanceImportScope {
	s := morningScope()
	s.TypeCode = inspection.InspectionTypeDormitoryHygiene
	return s
}
func hygieneRow(n int) ParsedRow {
	return ParsedRow{RowNo: n, Values: map[string]string{"dormitory_name": "示例区 示例楼 101", "inspection_date": "2026-10-01", "result": "优秀", "responsible_class_names": "示例班", "responsible_student_no": "000001"}}
}
func TestDormitoryHygieneAdapterKeepsOneResponsibleStudentAndRejectsSamePersonDuplicate(t *testing.T) {
	repo := hygieneRepository()
	adapter := NewDormitoryHygieneAdapter(repo)
	first, second := hygieneRow(5), hygieneRow(6)
	second.Values["responsible_student_no"] = "000001"
	second.Values["result"] = "合格"
	result, err := adapter.Validate(context.Background(), hygieneScope(), []ParsedRow{first, second})
	if err != nil || result.ValidCount != 1 || result.InvalidCount != 1 || !hasMorningError(result.Rows[1].Errors, ErrorDuplicateInBatch) {
		t.Fatal(result, err)
	}
	duplicateError := validationErrorByCode(result.Rows[1].Errors, ErrorDuplicateInBatch)
	if duplicateError.Message != "第 6 行与第 5 行为同一宿舍同一责任学生同一天" ||
		duplicateError.Suggestion != "同一宿舍同一责任学生每天只保留一条记录" {
		t.Fatalf("宿舍卫生批次内重复提示未按责任人口径: %+v", duplicateError)
	}
	record := result.Rows[0].Record
	var details inspection.DormitoryHygieneDetails
	if err := json.Unmarshal(record.Input.Details, &details); err != nil {
		t.Fatal(err)
	}
	if details.Result != inspection.HygieneExcellent || details.Time != "" || details.Round != "" || len(details.ResponsibleClassIDs) != 1 || len(details.ResponsibleStudentIDs) != 1 || len(record.References.Students) != 1 {
		t.Fatal(details, record.References)
	}
	repo.existing = map[string]struct{}{record.DedupKey: {}}
	result, err = adapter.Validate(context.Background(), hygieneScope(), []ParsedRow{first})
	if err != nil || result.ValidCount != 0 || !hasMorningError(result.Rows[0].Errors, ErrorRecordAlreadyExists) {
		t.Fatal(result, err)
	}
	if msg := validationErrorByCode(result.Rows[0].Errors, ErrorRecordAlreadyExists).Message; msg != "该宿舍当天已有该责任学生的卫生记录" {
		t.Fatalf("宿舍卫生库内重复提示未按责任人口径: %q", msg)
	}
}

func TestDormitoryHygieneAdapterAllowsSeveralStudentsForSameRoomAndDay(t *testing.T) {
	repo := hygieneRepository()
	repo.references.StudentsByNo["000002"] = AttendanceStudentReference{ID: "c0000000-0000-0000-0000-000000000009", StudentNo: "000002", Name: "虚构学生二", ClassID: "c0000000-0000-0000-0000-000000000002", ClassName: "示例班", Grade: "2026级"}
	first, second := hygieneRow(5), hygieneRow(6)
	second.Values["responsible_student_no"] = "000002"
	result, err := NewDormitoryHygieneAdapter(repo).Validate(context.Background(), hygieneScope(), []ParsedRow{first, second})
	if err != nil || result.ValidCount != 2 || result.InvalidCount != 0 {
		t.Fatal(result, err)
	}
	if result.Rows[0].Record.DedupKey == "" || result.Rows[0].Record.DedupKey == result.Rows[1].Record.DedupKey {
		t.Fatalf("责任学生必须参与宿舍卫生记录身份：%q / %q", result.Rows[0].Record.DedupKey, result.Rows[1].Record.DedupKey)
	}
}

func TestPublicDormitoryHygieneAdapterUsesRoomAndStudentDailyKey(t *testing.T) {
	repo := hygieneRepository()
	repo.references.StudentsByNo["000002"] = AttendanceStudentReference{ID: "c0000000-0000-0000-0000-000000000009", StudentNo: "000002", Name: "虚构学生二", ClassID: "c0000000-0000-0000-0000-000000000002", ClassName: "示例班", Grade: "2026级"}
	scope := hygieneScope()
	scope.TypeCode = inspection.InspectionTypePublicDormitoryHygiene
	makeRow := func(n int, studentNo string) ParsedRow {
		return ParsedRow{RowNo: n, Values: map[string]string{
			"responsible_dormitory_name": "示例区 示例楼 101",
			"inspection_date":            "2026-10-01",
			"result":                     "合格",
			"responsible_class_names":    "示例班",
			"responsible_student_no":     studentNo,
		}}
	}
	adapter := NewPublicDormitoryHygieneAdapter(repo)
	// 同责任宿舍同日不同责任学生必须各自成立。
	result, err := adapter.Validate(context.Background(), scope, []ParsedRow{makeRow(5, "000001"), makeRow(6, "000002")})
	if err != nil || result.ValidCount != 2 || result.InvalidCount != 0 {
		t.Fatal(result, err)
	}
	if result.Rows[0].Record.DedupKey == "" || result.Rows[0].Record.DedupKey == result.Rows[1].Record.DedupKey {
		t.Fatalf("责任学生必须参与公共宿舍卫生记录身份：%q / %q", result.Rows[0].Record.DedupKey, result.Rows[1].Record.DedupKey)
	}
	// 同责任宿舍同日同一责任学生仍拒绝批内重复。
	dupResult, err := adapter.Validate(context.Background(), scope, []ParsedRow{makeRow(5, "000001"), makeRow(6, "000001")})
	if err != nil || dupResult.ValidCount != 1 || dupResult.InvalidCount != 1 || !hasMorningError(dupResult.Rows[1].Errors, ErrorDuplicateInBatch) {
		t.Fatal(dupResult, err)
	}
	dupErr := validationErrorByCode(dupResult.Rows[1].Errors, ErrorDuplicateInBatch)
	if dupErr.Message != "第 6 行与第 5 行为同一责任宿舍同一责任学生同一天" ||
		dupErr.Suggestion != "同一责任宿舍同一责任学生每天只保留一条记录" {
		t.Fatalf("公共宿舍卫生批次内重复提示未按责任人口径: %+v", dupErr)
	}
	// 库内已存在同一责任宿舍同日同责任学生时按责任人口径拦截。
	repo.existing = map[string]struct{}{result.Rows[0].Record.DedupKey: {}}
	existingResult, err := adapter.Validate(context.Background(), scope, []ParsedRow{makeRow(5, "000001")})
	if err != nil || existingResult.ValidCount != 0 || !hasMorningError(existingResult.Rows[0].Errors, ErrorRecordAlreadyExists) {
		t.Fatal(existingResult, err)
	}
	if msg := validationErrorByCode(existingResult.Rows[0].Errors, ErrorRecordAlreadyExists).Message; msg != "该责任宿舍当天已有该责任学生的卫生记录" {
		t.Fatalf("公共宿舍卫生库内重复提示未按责任人口径: %q", msg)
	}
}
func TestDormitoryHygieneAdapterRequiresOneStudentAndDescriptionForUnqualified(t *testing.T) {
	for _, row := range []ParsedRow{
		func() ParsedRow { r := hygieneRow(5); r.Values["responsible_student_no"] = ""; return r }(),
		func() ParsedRow { r := hygieneRow(5); r.Values["responsible_student_no"] = "000001;000001"; return r }(),
		func() ParsedRow { r := hygieneRow(5); r.Values["result"] = "不合格"; return r }(),
	} {
		result, err := NewDormitoryHygieneAdapter(hygieneRepository()).Validate(context.Background(), hygieneScope(), []ParsedRow{row})
		if err != nil || result.ValidCount != 0 || result.InvalidCount != 1 {
			t.Fatal("invalid hygiene row accepted", result, err)
		}
	}
	row := hygieneRow(5)
	row.Values["result"], row.Values["description"] = "不合格", "门框积灰"
	result, err := NewDormitoryHygieneAdapter(hygieneRepository()).Validate(context.Background(), hygieneScope(), []ParsedRow{row})
	if err != nil || result.ValidCount != 1 {
		t.Fatal(result, err)
	}
}
