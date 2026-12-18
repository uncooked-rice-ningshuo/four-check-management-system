package importjob

import (
	"bytes"
	"four-check-management-system/server/internal/inspection"
	"github.com/xuri/excelize/v2"
	"reflect"
	"strings"
	"testing"
)

func TestDormitoryHygieneTemplateObjectFields(t *testing.T) {
	content, err := BuildInspectionTemplate(inspection.InspectionTypeDormitoryHygiene)
	if err != nil {
		t.Fatal(err)
	}
	again, err := BuildInspectionTemplate(inspection.InspectionTypeDormitoryHygiene)
	if err != nil || !bytes.Equal(content, again) {
		t.Fatal("unstable template", err)
	}
	parser, err := NewInspectionXLSXParser(inspection.InspectionTypeDormitoryHygiene, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parser.Parse("hygiene.xlsx", content)
	fields := []TemplateField{{Code: "dormitory_name", Header: "宿舍"}, {Code: "responsible_student_no", Header: "责任学生学号"}, {Code: "responsible_student_name", Header: "责任学生姓名"}, {Code: "responsible_class_names", Header: "责任学生班级"}, {Code: "inspection_date", Header: "检查日期"}, {Code: "result", Header: "检查结果"}, {Code: "description", Header: "原因"}, {Code: "remark", Header: "备注"}}
	if err != nil || parsed.TemplateCode != "DORMITORY_HYGIENE_IMPORT" || parsed.TemplateVersion != DormitoryHygieneTemplateVersion || !reflect.DeepEqual(parsed.Fields, fields) || len(parsed.Rows) != 0 {
		t.Fatal("invalid template", parsed, err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	instructions, err := book.GetCellValue("宿舍卫生导入", "A4")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(instructions, "同一宿舍同一责任学生每天只录入一条") || strings.Contains(instructions, "每间宿舍每天只录入一条") {
		t.Fatalf("宿舍卫生导入模板说明未按责任人表述: %q", instructions)
	}
	row := []any{"示例区 示例楼 101", "000001", "虚构学生", "示例班甲", "2026-10-01", "优秀", "", "示例"}
	if err = book.SetSheetRow("宿舍卫生导入", "A5", &row); err != nil {
		t.Fatal(err)
	}
	filled, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err = parser.Parse("hygiene.xlsx", filled.Bytes())
	if err != nil || len(parsed.Rows) != 1 || parsed.Rows[0].Values["responsible_student_no"] != "000001" || parsed.Rows[0].Values["description"] != "" {
		t.Fatal("responsibilities or granularity lost", parsed, err)
	}
	// 列结构未变化，历史已下载的 v2 模板仍应兼容解析，避免影响既有用户。
	if err := book.SetCellStr("宿舍卫生导入", "D1", "2"); err != nil {
		t.Fatal(err)
	}
	legacy, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	legacyParsed, err := parser.Parse("hygiene-v2.xlsx", legacy.Bytes())
	if err != nil || legacyParsed.TemplateVersion != CurrentTemplateVersion || len(legacyParsed.Rows) != 1 {
		t.Fatalf("legacy v2 dormitory hygiene template should remain accepted: %+v %v", legacyParsed, err)
	}
	if !compatibleTemplateVersion(inspection.InspectionTypeDormitoryHygiene, DormitoryHygieneTemplateVersion, CurrentTemplateVersion) {
		t.Fatal("v3 batch must accept legacy v2 dormitory hygiene workbook")
	}
	if _, err := NewLateReturnXLSXParser(16<<20).Parse("hygiene.xlsx", filled.Bytes()); err == nil {
		t.Fatal("hygiene accepted as late return")
	}
}
