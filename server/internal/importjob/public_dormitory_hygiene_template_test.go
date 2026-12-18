package importjob

import (
	"bytes"
	"four-check-management-system/server/internal/inspection"
	"github.com/xuri/excelize/v2"
	"strings"
	"testing"
)

func TestPublicDormitoryHygieneTemplateContract(t *testing.T) {
	data, err := BuildPublicDormitoryHygieneTemplate()
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	instructions, err := book.GetCellValue("公共宿舍卫生导入", "A4")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(instructions, "同一责任宿舍同一责任学生每天只录入一条") || strings.Contains(instructions, "每个责任宿舍每天只录入一条") {
		t.Fatalf("公共宿舍卫生导入模板说明未按责任人表述: %q", instructions)
	}
	version, err := book.GetCellValue("公共宿舍卫生导入", "D1")
	if err != nil || version != "3" {
		t.Fatalf("公共宿舍卫生模板版本应为 3，实际 %q (err=%v)", version, err)
	}
	fields := []string{"responsible_dormitory_name", "inspection_date", "result", "responsible_student_no", "responsible_student_name", "responsible_class_names", "description", "remark"}
	values := []string{"示例区 示例楼 101", "2026-10-01", "不合格", "000001", "虚构学生", "示例班", "卫生情况说明", "备注"}
	for i, field := range fields {
		cell, _ := excelize.CoordinatesToCellName(i+1, 2)
		got, err := book.GetCellValue("公共宿舍卫生导入", cell)
		if err != nil || got != field {
			t.Fatalf("field %d: %s %v", i, got, err)
		}
		cell, _ = excelize.CoordinatesToCellName(i+1, 5)
		if err := book.SetCellStr("公共宿舍卫生导入", cell, values[i]); err != nil {
			t.Fatal(err)
		}
	}
	filled, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	parser := NewPublicDormitoryHygieneXLSXParser(16 << 20)
	rows, err := parser.Parse("public-area.xlsx", filled.Bytes())
	if err != nil || rows.TemplateVersion != PublicDormitoryHygieneTemplateVersion || len(rows.Rows) != 1 || rows.Rows[0].Values["responsible_student_no"] != "000001" || rows.Rows[0].Values["responsible_dormitory_name"] != "示例区 示例楼 101" {
		t.Fatal(rows, err)
	}
	// 列结构未变化，历史已下载的 v2 模板仍应兼容解析，避免影响既有用户。
	if err := book.SetCellStr("公共宿舍卫生导入", "D1", "2"); err != nil {
		t.Fatal(err)
	}
	legacy, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	genericParser, err := NewInspectionXLSXParser(inspection.InspectionTypePublicDormitoryHygiene, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	legacyRows, err := genericParser.Parse("public-area-v2.xlsx", legacy.Bytes())
	if err != nil || legacyRows.TemplateVersion != CurrentTemplateVersion || len(legacyRows.Rows) != 1 {
		t.Fatalf("legacy v2 public dormitory hygiene template should remain accepted: %+v %v", legacyRows, err)
	}
	if !compatibleTemplateVersion(inspection.InspectionTypePublicDormitoryHygiene, PublicDormitoryHygieneTemplateVersion, CurrentTemplateVersion) {
		t.Fatal("v3 batch must accept legacy v2 public dormitory hygiene workbook")
	}
	dorm, err := NewInspectionXLSXParser(inspection.InspectionTypeDormitoryHygiene, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dorm.Parse("public-area.xlsx", filled.Bytes()); err == nil {
		t.Fatal("cross-type template accepted")
	}
	again, err := BuildPublicDormitoryHygieneTemplate()
	if err != nil || !bytes.Equal(data, again) {
		t.Fatal("template bytes not stable", err)
	}
}

func TestPublicDormitoryHygieneImportIsRegistered(t *testing.T) {
	if _, err := InspectionTemplate(inspection.InspectionTypePublicDormitoryHygiene); err != nil {
		t.Fatal("approved import scope unavailable", err)
	}
}
