package importjob

import (
	"bytes"
	"four-check-management-system/server/internal/inspection"
	"github.com/xuri/excelize/v2"
	"strings"
	"testing"
)

func TestClassroomHygieneTemplateContract(t *testing.T) {
	data, err := BuildInspectionTemplate(inspection.InspectionTypeClassroomHygiene)
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	instructions, err := book.GetCellValue("教室卫生导入", "A4")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(instructions, "同一教室同一责任学生每天只录入一条") || strings.Contains(instructions, "每间教室每天只录入一条") {
		t.Fatalf("导入模板说明未按责任人表述: %q", instructions)
	}
	fields := []string{"classroom_name", "inspection_date", "result", "responsible_class_names", "responsible_student_name", "responsible_student_no", "description", "remark"}
	values := []string{"教学楼 101", "2026-10-01", "不合格", "示例班", "虚构学生", "000001", "对象检查", "备注"}
	for i, field := range fields {
		cell, _ := excelize.CoordinatesToCellName(i+1, 2)
		got, err := book.GetCellValue("教室卫生导入", cell)
		if err != nil || got != field {
			t.Fatalf("field %d: %s %v", i, got, err)
		}
		cell, _ = excelize.CoordinatesToCellName(i+1, 5)
		if err := book.SetCellStr("教室卫生导入", cell, values[i]); err != nil {
			t.Fatal(err)
		}
	}
	filled, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	parser, err := NewInspectionXLSXParser(inspection.InspectionTypeClassroomHygiene, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := parser.Parse("classroom.xlsx", filled.Bytes())
	if err != nil || len(rows.Rows) != 1 || rows.Rows[0].Values["responsible_student_no"] != "000001" {
		t.Fatal(rows, err)
	}
	dorm, err := NewInspectionXLSXParser(inspection.InspectionTypeDormitoryHygiene, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dorm.Parse("classroom.xlsx", filled.Bytes()); err == nil {
		t.Fatal("cross-type template accepted")
	}
	again, err := BuildInspectionTemplate(inspection.InspectionTypeClassroomHygiene)
	if err != nil || !bytes.Equal(data, again) {
		t.Fatal("template bytes not stable", err)
	}
}
