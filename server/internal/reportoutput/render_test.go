package reportoutput

import (
	"archive/zip"
	"bytes"
	"io"
	"regexp"
	"strings"
	"testing"

	"four-check-management-system/server/internal/reporting"
	"github.com/xuri/excelize/v2"
)

func TestRenderSelectedOutputsUseFrozenData(t *testing.T) {
	content := reporting.ReportVersionContent{Period: reporting.PeriodOption{SemesterName: "示例学期", WeekNo: 8}, Indicators: &reporting.ReportIndicators{Classes: []reporting.ReportClassIndicators{{Grade: "2026级", ClassName: "一班", ReportIndicatorValues: reporting.ReportIndicatorValues{AttendanceRate: &reporting.ReportAttendanceRateMetric{ExpectedStudentCount: 2, AttendedStudentCount: 1, ViolationStudentCount: 1}}}, {Grade: "2026级", ClassName: "二班", ReportIndicatorValues: reporting.ReportIndicatorValues{AttendanceRate: &reporting.ReportAttendanceRateMetric{ExpectedStudentCount: 0, AttendedStudentCount: 0}}}}}}
	records := []reporting.Record{{TypeCode: "ATTENDANCE_RATE", StudentName: "=HYPERLINK(\"https://example.invalid\")", StudentNumber: "001", Grade: "2026级", ClassName: "一班", CurrentCourseName: "课程A"}, {TypeCode: "LATE_RETURN", StudentName: "张三", StudentNumber: "002", Grade: "2026级", ClassName: "一班"}}
	xlsx, err := RenderExcel(content, records, []string{"ATTENDANCE_RATE", "LATE_RETURN"})
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(xlsx))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	names := book.GetSheetList()
	if len(names) != 2 || names[0] != "旷课检查情况" || names[1] != "晚归检查情况" {
		t.Fatalf("sheets=%v", names)
	}
	for _, cell := range []struct {
		address string
		size    float64
		bold    bool
	}{{"A1", 18, true}, {"A2", 12, true}, {"A3", 12, false}} {
		styleID, err := book.GetCellStyle(names[0], cell.address)
		if err != nil {
			t.Fatal(err)
		}
		style, err := book.GetStyle(styleID)
		if err != nil {
			t.Fatal(err)
		}
		if style.Font == nil || style.Font.Family != "宋体" || style.Font.Size != cell.size || style.Font.Bold != cell.bold {
			t.Fatalf("Excel %s font style=%+v", cell.address, style.Font)
		}
	}
	if got, err := book.GetCellValue(names[0], "G2"); err != nil || got != "本周旷课学时" {
		t.Fatalf("Excel header G2=%q, err=%v", got, err)
	}
	if got := excelTypeColumns("ATTENDANCE_RATE"); len(got) != 8 || got[6] != "本周旷课学时" {
		t.Fatalf("preview columns=%v", got)
	}
	value, err := book.GetCellValue(names[0], "C3")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(value, "'=HYPERLINK") {
		t.Fatalf("unsafe cell=%q", value)
	}
	formula, err := book.GetCellFormula(names[0], "C3")
	if err != nil {
		t.Fatal(err)
	}
	if formula != "" {
		t.Fatalf("formula injection=%q", formula)
	}
	docx, err := RenderWord(content, records, []string{"ATTENDANCE_RATE", "LATE_RETURN"}, "虚构通报说明", true)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	var document string
	for _, part := range archive.File {
		if part.Name != "word/document.xml" {
			continue
		}
		body, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(body)
		body.Close()
		if err != nil {
			t.Fatal(err)
		}
		document = string(content)
	}
	for _, value := range []string{"虚构通报说明", "二班", "晚归检查情况"} {
		if !strings.Contains(document, value) {
			t.Fatalf("DOCX missing %q", value)
		}
	}
	if !strings.Contains(document, `<w:vMerge w:val="continue"/>`) || !strings.Contains(document, `w:orient="landscape"`) || !strings.Contains(document, `<w:rFonts w:ascii="FangSong" w:eastAsia="仿宋"/><w:sz w:val="24"/>`) || !strings.Contains(document, `<w:rFonts w:ascii="FangSong" w:eastAsia="仿宋"/><w:sz w:val="30"/><w:b/>`) {
		t.Fatal("Word table did not preserve the confirmed grade merge, page orientation, or font")
	}
	if !strings.Contains(document, "HYPERLINK(") || strings.Contains(document, `w:instr="HYPERLINK`) {
		t.Fatal("attendance names should remain plain Word text in the class summary")
	}
}

func TestExcelHygieneSituationAndLateReturnColumns(t *testing.T) {
	content := reporting.ReportVersionContent{Period: reporting.PeriodOption{SemesterName: "示例学期", WeekNo: 8}}
	records := []reporting.Record{
		{TypeCode: "DORMITORY_HYGIENE", Details: reporting.RecordDetails{Result: "UNQUALIFIED", Description: "地面有垃圾"}},
		{TypeCode: "PUBLIC_DORMITORY_HYGIENE", Details: reporting.RecordDetails{Result: "QUALIFIED", Description: "整洁"}},
		{TypeCode: "CLASSROOM_HYGIENE", Details: reporting.RecordDetails{Result: "EXCELLENT", Description: "桌面整齐"}},
		{TypeCode: "LATE_RETURN", StudentName: "虚构学生", Details: reporting.RecordDetails{Time: "23:30"}},
	}
	data, err := RenderExcel(content, records, []string{"DORMITORY_HYGIENE", "PUBLIC_DORMITORY_HYGIENE", "CLASSROOM_HYGIENE", "LATE_RETURN"})
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	for _, sample := range []struct{ sheet, cell, want string }{
		{"宿舍卫生检查情况", "C3", "不合格：地面有垃圾"},
		{"宿舍公共卫生检查情况", "C3", "合格：整洁"},
		{"教室卫生检查情况", "F3", "优秀：桌面整齐"},
	} {
		got, err := book.GetCellValue(sample.sheet, sample.cell)
		if err != nil || got != sample.want {
			t.Fatalf("%s %s = %q, err=%v", sample.sheet, sample.cell, got, err)
		}
	}
	for _, code := range []string{"DORMITORY_HYGIENE", "PUBLIC_DORMITORY_HYGIENE", "CLASSROOM_HYGIENE"} {
		for _, title := range excelTypeColumns(code) {
			if title == "原因" {
				t.Fatalf("%s duplicates situation in an explanation column", code)
			}
		}
	}
	for _, title := range excelTypeColumns("LATE_RETURN") {
		if title == "时间" {
			t.Fatal("late return Excel still exposes the removed time column")
		}
	}
	if got, err := book.GetCellValue("晚归检查情况", "G2"); err != nil || got != "备注" {
		t.Fatalf("late return final header = %q, err=%v", got, err)
	}
}

func TestWordAttendanceWithoutIndicatorSnapshotGroupsRecordsByClass(t *testing.T) {
	content := reporting.ReportVersionContent{Period: reporting.PeriodOption{SemesterName: "示例学期", WeekNo: 8}}
	records := []reporting.Record{
		{TypeCode: "ATTENDANCE_RATE", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001", CurrentCourseName: "课程甲"},
		{TypeCode: "ATTENDANCE_RATE", Grade: "2026级", ClassName: "一班", StudentName: "学生乙", StudentNumber: "002", CurrentCourseName: "课程乙"},
	}
	docx, err := RenderWord(content, records, []string{"ATTENDANCE_RATE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range archive.File {
		if part.Name != "word/document.xml" {
			continue
		}
		body, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := io.ReadAll(body)
		body.Close()
		if err != nil {
			t.Fatal(err)
		}
		document := string(encoded)
		if !strings.Contains(document, "应到/实到") || !strings.Contains(document, "学生甲、学生乙") || strings.Count(document, "<w:tr>") != 2 {
			t.Fatal("attendance Word must retain one class row with every student when metrics are unavailable")
		}
		return
	}
	t.Fatal("DOCX document.xml missing")
}

func TestClassRecordNamesKeepsDifferentStudentsWithSameName(t *testing.T) {
	records := []reporting.Record{
		{TypeCode: "ATTENDANCE_RATE", Grade: "2026级", ClassName: "一班", StudentName: "同名学生", StudentNumber: "001"},
		{TypeCode: "ATTENDANCE_RATE", Grade: "2026级", ClassName: "一班", StudentName: "同名学生", StudentNumber: "001"},
		{TypeCode: "ATTENDANCE_RATE", Grade: "2026级", ClassName: "一班", StudentName: "同名学生", StudentNumber: "002"},
	}
	if got := classRecordNames(records, "ATTENDANCE_RATE", reporting.ReportClassIndicators{Grade: "2026级", ClassName: "一班"}); got != "同名学生（2）、同名学生" {
		t.Fatalf("class student names=%q, want two distinct students", got)
	}
}

func TestWordAbsenceNamesShowRepeatedCountInFourTypes(t *testing.T) {
	for _, code := range []string{"ATTENDANCE_RATE", "MORNING_ATTENDANCE", "EVENING_SELF_STUDY", "UNATTENDED_CLASSROOM"} {
		t.Run(code, func(t *testing.T) {
			records := []reporting.Record{
				{TypeCode: code, Grade: "2026级", ClassName: "一班", StudentName: "王宁", StudentNumber: "001"},
				{TypeCode: code, Grade: "2026级", ClassName: "一班", StudentName: "王宁", StudentNumber: "001"},
				{TypeCode: code, Grade: "2026级", ClassName: "一班", StudentName: "学生乙", StudentNumber: "002"},
			}
			data, err := RenderWord(reporting.ReportVersionContent{}, records, []string{code}, "", false)
			if err != nil {
				t.Fatal(err)
			}
			if document := wordDocumentForTest(t, data); !strings.Contains(document, "王　宁（2）、学生乙") {
				t.Fatalf("%s missing repeated absence count", code)
			}
		})
	}
}

func TestWordAttendanceNamesShowHoursWhileOtherTablesShowCounts(t *testing.T) {
	twoHours := 2.0
	attendanceRecords := []reporting.Record{
		{TypeCode: "ATTENDANCE_RATE", Grade: "2024级", ClassName: "计五", StudentName: "李明", StudentNumber: "001", CurrentCourseName: "AI 软件工程", Details: reporting.RecordDetails{AbsenceHours: &twoHours}},
		{TypeCode: "ATTENDANCE_RATE", Grade: "2024级", ClassName: "计五", StudentName: "李明", StudentNumber: "001", CurrentCourseName: "C 语言课程设计", Details: reporting.RecordDetails{AbsenceHours: &twoHours}},
		{TypeCode: "ATTENDANCE_RATE", Grade: "2024级", ClassName: "计五", StudentName: "李明", StudentNumber: "001", CurrentCourseName: "Android 安全", Details: reporting.RecordDetails{AbsenceHours: &twoHours}},
		{TypeCode: "ATTENDANCE_RATE", Grade: "2024级", ClassName: "计五", StudentName: "伍思睿", StudentNumber: "002", CurrentCourseName: "AI 软件工程", Details: reporting.RecordDetails{AbsenceHours: &twoHours}},
	}
	data, err := RenderWord(reporting.ReportVersionContent{}, attendanceRecords, []string{"ATTENDANCE_RATE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	row := wordRowForClass(t, document, "计五")
	if row[3] != "李　明（6）、伍思睿（2）" || row[6] != "8" {
		t.Fatalf("attendance row=%v, want 缺课同学=李　明（6）、伍思睿（2） 缺课总课时=8", row)
	}

	countTwo := 2
	morningRecords := []reporting.Record{
		{TypeCode: "MORNING_ATTENDANCE", Grade: "2024级", ClassName: "计五", StudentName: "张三", StudentNumber: "001", Details: reporting.RecordDetails{AbsenceCount: &countTwo}},
		{TypeCode: "MORNING_ATTENDANCE", Grade: "2024级", ClassName: "计五", StudentName: "张三", StudentNumber: "001"},
		{TypeCode: "MORNING_ATTENDANCE", Grade: "2024级", ClassName: "计五", StudentName: "李四", StudentNumber: "002"},
	}
	morningData, err := RenderWord(reporting.ReportVersionContent{}, morningRecords, []string{"MORNING_ATTENDANCE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	morningRow := wordRowForClass(t, wordDocumentForTest(t, morningData), "计五")
	if morningRow[3] != "张　三（3）、李　四" {
		t.Fatalf("morning row=%v, want 缺到人员=张　三（3）、李　四", morningRow)
	}
}

func TestWordKeepsSameNamedClassesSeparate(t *testing.T) {
	content := reporting.ReportVersionContent{Period: reporting.PeriodOption{SemesterName: "示例学期", WeekNo: 8}, Indicators: &reporting.ReportIndicators{Classes: []reporting.ReportClassIndicators{
		{ClassID: "class-a", Grade: "2026级", ClassName: "一班", MajorName: "软件工程"},
		{ClassID: "class-b", Grade: "2026级", ClassName: "一班", MajorName: "网络工程"},
	}}}
	records := []reporting.Record{
		{TypeCode: "ATTENDANCE_RATE", ClassID: "class-a", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001"},
		{TypeCode: "ATTENDANCE_RATE", ClassID: "class-b", Grade: "2026级", ClassName: "一班", StudentName: "学生乙", StudentNumber: "002"},
	}
	classes := reportWordClasses(content, records, "ATTENDANCE_RATE")
	lines := attendanceWordLines(content, records, nil)
	if len(lines) != 2 || len(classes) != 2 || lines[0][1] != "一班（软件工程）" || lines[0][3] != "学生甲" || lines[1][1] != "一班（网络工程）" || lines[1][3] != "学生乙" {
		t.Fatalf("same-named Word classes mixed: %+v", lines)
	}
}

func TestShortClassLabelsAbbreviateMajorAndNumber(t *testing.T) {
	classes := []reporting.ReportClassIndicators{
		{ClassID: "a", Grade: "2023级", ClassName: "计算机科学与技术一班"},
		{ClassID: "b", Grade: "2023级", ClassName: "数据科学与大数据技术十一班"},
		{ClassID: "c", Grade: "2023级", ClassName: "信息安全二班"},
		{ClassID: "d", Grade: "2023级", ClassName: "一班"},
	}
	labels := wordShortClassLabels(classes)
	for _, sample := range []struct{ id, grade, name, want string }{
		{"a", "2023级", "计算机科学与技术一班", "计一"},
		{"b", "2023级", "数据科学与大数据技术十一班", "数十一"},
		{"c", "2023级", "信息安全二班", "信二"},
		// A name without a major prefix stays readable as it is.
		{"d", "2023级", "一班", "一班"},
	} {
		if got := labels[classOutputKey(sample.id, sample.grade, sample.name)]; got != sample.want {
			t.Fatalf("%s abbreviated to %q, want %q", sample.name, got, sample.want)
		}
	}
}

func TestShortClassLabelsWidenPrefixBeforeFallingBack(t *testing.T) {
	classes := []reporting.ReportClassIndicators{
		{ClassID: "a", Grade: "2023级", ClassName: "软件工程一班"},
		{ClassID: "b", Grade: "2023级", ClassName: "软工技术一班"},
		// 计一 collides, and so does 计算一, so both keep the full name.
		{ClassID: "c", Grade: "2023级", ClassName: "计算机应用技术二班"},
		{ClassID: "d", Grade: "2023级", ClassName: "计算机科学与技术二班"},
		// Same major in another grade is a different table block, so it stays short.
		{ClassID: "e", Grade: "2024级", ClassName: "计算机应用技术二班"},
	}
	labels := wordShortClassLabels(classes)
	want := map[string]string{
		"a": "软件一",
		"b": "软工一",
		"c": "计算机应用技术二班",
		"d": "计算机科学与技术二班",
		"e": "计二",
	}
	for id, value := range want {
		var name string
		for _, class := range classes {
			if class.ClassID == id {
				name = class.ClassName
			}
		}
		grade := "2023级"
		if id == "e" {
			grade = "2024级"
		}
		if got := labels[classOutputKey(id, grade, name)]; got != value {
			t.Fatalf("%s abbreviated to %q, want %q", name, got, value)
		}
	}
}

func TestClassSummaryTableAbbreviatesClassColumn(t *testing.T) {
	content := reporting.ReportVersionContent{Indicators: &reporting.ReportIndicators{Classes: []reporting.ReportClassIndicators{
		{ClassID: "a", Grade: "2023级", ClassName: "计算机科学与技术一班"},
		{ClassID: "b", Grade: "2023级", ClassName: "软件工程二班"},
	}}}
	data, err := RenderWord(content, nil, []string{"ATTENDANCE_RATE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	for _, value := range []string{">计一<", ">软二<"} {
		if !strings.Contains(document, value) {
			t.Fatalf("class summary lost the short label %s", value)
		}
	}
	columns := []column{{title: "年级"}, {title: "班级"}, {title: "缺课同学"}, {title: "课程"}, {title: "班主任"}, {title: "缺课总课时"}}
	wide, narrow := wordColumnWidths(columns, false), wordColumnWidths(columns, true)
	if narrow[1] >= wide[1] || narrow[2] <= wide[2] || narrow[3] < 3000 {
		t.Fatalf("short class label did not free width: wide=%v narrow=%v", wide, narrow)
	}
}

func TestClassNameColumnIsWideEnough(t *testing.T) {
	columns := []column{{title: "年级"}, {title: "班级"}, {title: "应到/实到"}, {title: "缺课同学"}, {title: "课程"}, {title: "班主任"}, {title: "缺课总课时"}, {title: "到课率"}}
	widths := wordColumnWidths(columns, true)
	if widths[3] < 3000 {
		t.Fatalf("student name column too narrow: %d twips", widths[3])
	}
	if widths[1] < 1200 {
		t.Fatalf("abbreviated class column too narrow: %d twips", widths[1])
	}
}

func TestLateReturnTableKeepsFullClassName(t *testing.T) {
	records := []reporting.Record{{TypeCode: "LATE_RETURN", Grade: "2023级", ClassName: "计算机科学与技术一班", StudentName: "学生甲", StudentNumber: "001", Details: reporting.RecordDetails{Date: "2026-11-24", Time: "23:30"}}}
	data, err := RenderWord(reporting.ReportVersionContent{}, records, []string{"LATE_RETURN"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if !strings.Contains(document, "计算机科学与技术一班") || strings.Contains(document, ">计一<") {
		t.Fatal("a per-record attachment must keep the full class name")
	}
}

func TestClassRecordAbsenceHoursKeepsMissingValueBlank(t *testing.T) {
	record := reporting.Record{TypeCode: "ATTENDANCE_RATE", Grade: "2026级", ClassName: "一班"}
	if got := classRecordAbsenceHours([]reporting.Record{record}, "ATTENDANCE_RATE", reporting.ReportClassIndicators{Grade: "2026级", ClassName: "一班"}); got != "" {
		t.Fatalf("missing absence hours=%q, want blank", got)
	}
	zero := 0.0
	record.Details.AbsenceHours = &zero
	if got := classRecordAbsenceHours([]reporting.Record{record}, "ATTENDANCE_RATE", reporting.ReportClassIndicators{Grade: "2026级", ClassName: "一班"}); got != "0" {
		t.Fatalf("explicit zero absence hours=%q, want 0", got)
	}
}

func TestWordMorningWithoutIndicatorsGroupsStudentsByClass(t *testing.T) {
	records := []reporting.Record{
		{TypeCode: "MORNING_ATTENDANCE", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001"},
		{TypeCode: "MORNING_ATTENDANCE", Grade: "2026级", ClassName: "一班", StudentName: "学生乙", StudentNumber: "002"},
	}
	data, err := RenderWord(reporting.ReportVersionContent{}, records, []string{"MORNING_ATTENDANCE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if !strings.Contains(document, "应到/实到") || !strings.Contains(document, "学生甲、学生乙") || strings.Count(document, "<w:tr>") != 2 {
		t.Fatal("morning Word must retain one class row with both students without indicator data")
	}
}

func TestWordMorningUsesFrozenAttendanceCountsAndRate(t *testing.T) {
	rateVal := 85.0
	perfect := 100.0
	content := reporting.ReportVersionContent{Indicators: &reporting.ReportIndicators{Classes: []reporting.ReportClassIndicators{
		{
			Grade: "2026级", ClassName: "一班",
			ReportIndicatorValues: reporting.ReportIndicatorValues{
				ExpectedStudentCount: 30,
				MorningAttendance: &reporting.ReportMorningAttendanceMetric{
					PlannedDayCount: 5, ExpectedPersonTimes: 150, AttendedPersonTimes: 147, AbsencePersonTimes: 3, Rate: &rateVal,
				},
			},
		},
		{
			Grade: "2026级", ClassName: "二班",
			ReportIndicatorValues: reporting.ReportIndicatorValues{
				ExpectedStudentCount: 28,
				MorningAttendance: &reporting.ReportMorningAttendanceMetric{
					PlannedDayCount: 3, ExpectedPersonTimes: 84, AttendedPersonTimes: 84, AbsencePersonTimes: 0, Rate: &perfect,
				},
			},
		},
	}}}
	records := []reporting.Record{
		{TypeCode: "MORNING_ATTENDANCE", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001"},
		{TypeCode: "MORNING_ATTENDANCE", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001"},
		{TypeCode: "MORNING_ATTENDANCE", Grade: "2026级", ClassName: "一班", StudentName: "学生乙", StudentNumber: "002"},
	}
	data, err := RenderWord(content, records, []string{"MORNING_ATTENDANCE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	row1 := wordRowForClass(t, document, "一班")
	if row1[2] != "30/28" || row1[5] != "3" || row1[6] != "85.00%" {
		t.Fatalf("morning row1=%v, want 应到/实到=30/28 缺勤总次数=3 出勤率=85.00%%", row1)
	}
	row2 := wordRowForClass(t, document, "二班")
	if row2[2] != "28/28" || row2[5] != "0" || row2[6] != "100.00%" {
		t.Fatalf("morning row2=%v, want 应到/实到=28/28 缺勤总次数=0 出勤率=100.00%%", row2)
	}
}

func TestWordUnattendedGroupsByClass(t *testing.T) {
	records := []reporting.Record{
		{TypeCode: "UNATTENDED_CLASSROOM", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001", CurrentCourseName: "课程甲"},
		{TypeCode: "UNATTENDED_CLASSROOM", Grade: "2026级", ClassName: "一班", StudentName: "学生乙", StudentNumber: "002", CurrentCourseName: "课程乙"},
	}
	data, err := RenderWord(reporting.ReportVersionContent{}, records, []string{"UNATTENDED_CLASSROOM"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if !strings.Contains(document, "应到/实到") || !strings.Contains(document, "到课率") || !strings.Contains(document, "学生甲、学生乙") || strings.Count(document, "<w:tr>") != 2 {
		t.Fatal("unattended Word must retain class rows with attendance columns and leave counts blank without indicators")
	}
	row := wordRowForClass(t, document, "一班")
	if len(row) != 8 || row[2] != "" || row[3] != "学生甲、学生乙" || row[4] != "课程甲、课程乙" || row[6] != "2" || row[7] != "" {
		t.Fatalf("unattended row without indicators=%v", row)
	}
}

func TestWordUnattendedUsesExpectedCountAndAttendanceRate(t *testing.T) {
	content := reporting.ReportVersionContent{Indicators: &reporting.ReportIndicators{Classes: []reporting.ReportClassIndicators{
		{
			Grade: "2026级", ClassName: "一班",
			ReportIndicatorValues: reporting.ReportIndicatorValues{
				ExpectedStudentCount: 30,
				UnattendedClassroom: &reporting.ReportUnattendedMetric{
					RawRecordCount: 3, ViolationCount: 3, ViolationPersonTimeCount: 3, ViolatingStudentCount: 2,
				},
			},
		},
		{
			Grade: "2026级", ClassName: "二班",
			ReportIndicatorValues: reporting.ReportIndicatorValues{
				ExpectedStudentCount: 25,
				UnattendedClassroom: &reporting.ReportUnattendedMetric{
					RawRecordCount: 0, ViolationCount: 0, ViolationPersonTimeCount: 0, ViolatingStudentCount: 0,
				},
			},
		},
		{
			Grade: "2026级", ClassName: "三班",
			ReportIndicatorValues: reporting.ReportIndicatorValues{
				ExpectedStudentCount: 0,
				UnattendedClassroom: &reporting.ReportUnattendedMetric{
					RawRecordCount: 0, ViolationCount: 0, ViolationPersonTimeCount: 0, ViolatingStudentCount: 0,
				},
			},
		},
	}}}
	records := []reporting.Record{
		{TypeCode: "UNATTENDED_CLASSROOM", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001", CurrentCourseName: "课程甲"},
		{TypeCode: "UNATTENDED_CLASSROOM", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001", CurrentCourseName: "课程甲"},
		{TypeCode: "UNATTENDED_CLASSROOM", Grade: "2026级", ClassName: "一班", StudentName: "学生乙", StudentNumber: "002", CurrentCourseName: "课程乙"},
	}
	data, err := RenderWord(content, records, []string{"UNATTENDED_CLASSROOM"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	row1 := wordRowForClass(t, document, "一班")
	if row1[2] != "30/28" || row1[3] != "学生甲（2）、学生乙" || row1[4] != "课程甲、课程乙" || row1[6] != "3" || row1[7] != "93.33%" {
		t.Fatalf("unattended row1=%v, want 30/28, 学生甲（2）、学生乙, 课程甲、课程乙, 3, 93.33%%", row1)
	}
	row2 := wordRowForClass(t, document, "二班")
	if row2[2] != "25/25" || row2[3] != "无" || row2[4] != "无" || row2[6] != "0" || row2[7] != "100.00%" {
		t.Fatalf("unattended row2=%v, want 25/25, 无, 无, 0, 100.00%%", row2)
	}
	row3 := wordRowForClass(t, document, "三班")
	if row3[2] != "0/0" || row3[7] != "不可计算" {
		t.Fatalf("unattended row3=%v, want 0/0, 不可计算", row3)
	}
}

func TestWordEveningSelfStudyGroupsStudentsByClass(t *testing.T) {
	records := []reporting.Record{
		{TypeCode: "EVENING_SELF_STUDY", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001"},
		{TypeCode: "EVENING_SELF_STUDY", Grade: "2026级", ClassName: "一班", StudentName: "学生乙", StudentNumber: "002"},
	}
	data, err := RenderWord(reporting.ReportVersionContent{}, records, []string{"EVENING_SELF_STUDY"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if !strings.Contains(document, "应到/实到") || !strings.Contains(document, "出勤率") || !strings.Contains(document, "学生甲、学生乙") || strings.Count(document, "<w:tr>") != 2 {
		t.Fatal("evening self-study Word must retain class rows with attendance columns and leave counts blank without indicators")
	}
}

func TestWordEveningSelfStudyUsesExpectedCountAndAttendanceRate(t *testing.T) {
	content := reporting.ReportVersionContent{Indicators: &reporting.ReportIndicators{Classes: []reporting.ReportClassIndicators{
		{
			Grade: "2026级", ClassName: "一班",
			ReportIndicatorValues: reporting.ReportIndicatorValues{
				ExpectedStudentCount: 30,
				EveningSelfStudy:     &reporting.ReportCountMetric{RawRecordCount: 3, Count: 3},
			},
		},
		{
			Grade: "2026级", ClassName: "二班",
			ReportIndicatorValues: reporting.ReportIndicatorValues{
				ExpectedStudentCount: 25,
				EveningSelfStudy:     &reporting.ReportCountMetric{RawRecordCount: 0, Count: 0},
			},
		},
		{
			Grade: "2026级", ClassName: "三班",
			ReportIndicatorValues: reporting.ReportIndicatorValues{
				ExpectedStudentCount: 0,
				EveningSelfStudy:     &reporting.ReportCountMetric{RawRecordCount: 0, Count: 0},
			},
		},
	}}}
	records := []reporting.Record{
		{TypeCode: "EVENING_SELF_STUDY", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001"},
		{TypeCode: "EVENING_SELF_STUDY", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", StudentNumber: "001"},
		{TypeCode: "EVENING_SELF_STUDY", Grade: "2026级", ClassName: "一班", StudentName: "学生乙", StudentNumber: "002"},
	}
	data, err := RenderWord(content, records, []string{"EVENING_SELF_STUDY"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	row1 := wordRowForClass(t, document, "一班")
	if row1[2] != "30/28" || row1[3] != "学生甲（2）、学生乙" || row1[5] != "3" || row1[6] != "93.33%" {
		t.Fatalf("evening row1=%v, want 30/28, 学生甲（2）、学生乙, 3, 93.33%%", row1)
	}
	row2 := wordRowForClass(t, document, "二班")
	if row2[2] != "25/25" || row2[3] != "无" || row2[5] != "0" || row2[6] != "100.00%" {
		t.Fatalf("evening row2=%v, want 25/25, 无, 0, 100.00%%", row2)
	}
	row3 := wordRowForClass(t, document, "三班")
	if row3[2] != "0/0" || row3[6] != "不可计算" {
		t.Fatalf("evening row3=%v, want 0/0, 不可计算", row3)
	}
}

func TestWordLateReturnDoesNotPresentUnrecordedInspectionDenominator(t *testing.T) {
	record := reporting.Record{TypeCode: "LATE_RETURN", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", CurrentDormitoryName: "寝室甲"}
	data, err := RenderWord(reporting.ReportVersionContent{}, []reporting.Record{record}, []string{"LATE_RETURN"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if strings.Contains(document, "共查寝间数") || strings.Contains(document, "缺勤率") || !strings.Contains(document, "晚归人员") {
		t.Fatal("late-return Word must omit denominator and rate unavailable in the frozen report")
	}
}

func TestWordPublicDormitoryUsesFrozenResponsibilityLabels(t *testing.T) {
	record := reporting.Record{TypeCode: "PUBLIC_DORMITORY_HYGIENE", Details: reporting.RecordDetails{Date: "2026-11-01", Description: "公共区域杂物"}, ResponsibleDormitories: []reporting.RecordReference{{Label: "责任寝室甲"}}, ResponsibleClasses: []reporting.RecordReference{{Label: "责任班级甲"}}}
	data, err := RenderWord(reporting.ReportVersionContent{}, []reporting.Record{record}, []string{"PUBLIC_DORMITORY_HYGIENE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if !strings.Contains(document, "责任寝室") || !strings.Contains(document, "责任寝室甲") || !strings.Contains(document, "责任班级甲") || strings.Contains(document, "负责宿舍楼") || strings.Contains(document, "楼层/单元") {
		t.Fatal("public dormitory Word must use the current responsibility snapshot rather than historical area columns")
	}
}

func TestWordDormitoryClassLabelsOmitGradeSuffix(t *testing.T) {
	for _, code := range []string{"DORMITORY_HYGIENE", "PUBLIC_DORMITORY_HYGIENE"} {
		t.Run(code, func(t *testing.T) {
			record := reporting.Record{TypeCode: code, ClassName: "一班", CurrentDormitoryName: "寝室甲", Details: reporting.RecordDetails{Result: "UNQUALIFIED"}, ResponsibleClasses: []reporting.RecordReference{{Label: "一班（2026级）"}, {Label: "二班（2025级级）"}}}
			data, err := RenderWord(reporting.ReportVersionContent{}, []reporting.Record{record}, []string{code}, "", false)
			if err != nil {
				t.Fatal(err)
			}
			document := wordDocumentForTest(t, data)
			if !strings.Contains(document, "一班、二班") || strings.Contains(document, "一班（2026级）") {
				t.Fatalf("%s retained grade suffix in responsible class", code)
			}
		})
	}
}

func TestWordHygieneWithOnlyQualifiedRecordsShowsNoReportableRows(t *testing.T) {
	for _, code := range []string{"DORMITORY_HYGIENE", "PUBLIC_DORMITORY_HYGIENE"} {
		t.Run(code, func(t *testing.T) {
			record := reporting.Record{TypeCode: code, Details: reporting.RecordDetails{Result: "QUALIFIED"}, ResponsibleDormitories: []reporting.RecordReference{{Label: "寝室甲"}}}
			data, err := RenderWord(reporting.ReportVersionContent{}, []reporting.Record{record}, []string{code}, "", false)
			if err != nil {
				t.Fatal(err)
			}
			document := wordDocumentForTest(t, data)
			if !strings.Contains(document, "本周无优秀或不合格记录") || strings.Contains(document, ">合格<") {
				t.Fatalf("%s should show an accurate empty state", code)
			}
		})
	}
}

func TestWordPublicDormitoryShowsExcellentThenUnqualifiedOnly(t *testing.T) {
	records := []reporting.Record{
		{TypeCode: "PUBLIC_DORMITORY_HYGIENE", ResponsibleDormitories: []reporting.RecordReference{{Label: "不合格寝室甲"}}, Details: reporting.RecordDetails{Result: "UNQUALIFIED"}},
		{TypeCode: "PUBLIC_DORMITORY_HYGIENE", ResponsibleDormitories: []reporting.RecordReference{{Label: "合格寝室乙"}}, Details: reporting.RecordDetails{Result: "QUALIFIED"}},
		{TypeCode: "PUBLIC_DORMITORY_HYGIENE", ResponsibleDormitories: []reporting.RecordReference{{Label: "优秀寝室丙"}}, Details: reporting.RecordDetails{Result: "EXCELLENT"}},
	}
	data, err := RenderWord(reporting.ReportVersionContent{}, records, []string{"PUBLIC_DORMITORY_HYGIENE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if strings.Count(document, "<w:tbl>") != 1 || strings.Contains(document, "合格寝室乙") || strings.Index(document, "优秀寝室丙") > strings.Index(document, "不合格寝室甲") {
		t.Fatal("public dormitory Word must keep one table with excellent before unqualified and omit qualified")
	}
}

func TestWordDetailRowsFollowGradeClassDateOrder(t *testing.T) {
	records := []reporting.Record{
		{TypeCode: "LATE_RETURN", Grade: "2026级", ClassName: "二班", StudentName: "学生乙", Details: reporting.RecordDetails{Date: "2026-11-02"}},
		{TypeCode: "LATE_RETURN", Grade: "2026级", ClassName: "一班", StudentName: "学生甲", Details: reporting.RecordDetails{Date: "2026-11-01"}},
	}
	data, err := RenderWord(reporting.ReportVersionContent{}, records, []string{"LATE_RETURN"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if strings.Index(document, "学生甲") >= strings.Index(document, "学生乙") {
		t.Fatal("Word detail rows must be ordered by grade and class before source ID")
	}
}

func TestWordDormitorySeparatesExcellentRoomsFromUnqualifiedDetails(t *testing.T) {
	records := []reporting.Record{
		{TypeCode: "DORMITORY_HYGIENE", Grade: "2026级", ClassName: "一班", CurrentDormitoryName: "优秀寝室甲", Details: reporting.RecordDetails{Result: "EXCELLENT"}},
		{TypeCode: "DORMITORY_HYGIENE", Grade: "2026级", ClassName: "二班", CurrentDormitoryName: "不合格寝室乙", Details: reporting.RecordDetails{Result: "UNQUALIFIED"}},
	}
	data, err := RenderWord(reporting.ReportVersionContent{}, records, []string{"DORMITORY_HYGIENE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if !strings.Contains(document, "优 秀 寝 室") || !strings.Contains(document, "不 合 格 寝 室") || strings.Count(document, "<w:tbl>") != 2 {
		t.Fatal("dormitory Word must show separate excellent and unqualified tables with banner headers")
	}
	if !strings.Contains(document, `<w:gridSpan w:val="8"/>`) || !strings.Contains(document, `<w:gridSpan w:val="6"/>`) {
		t.Fatal("dormitory banner header rows must span their full table column count")
	}
	if !strings.Contains(document, "</w:tbl>"+wordPageBreakXML+"<w:tbl>") {
		t.Fatal("excellent and unqualified dormitory subtables must be separated by a page break")
	}
	if strings.Index(document, "优秀寝室甲") > strings.Index(document, "不合格寝室乙") {
		t.Fatal("excellent dormitories must appear before unqualified dormitories")
	}
}

func TestWordDormitoryOmitsQualifiedAndRetainsLegacyUnknownResults(t *testing.T) {
	records := []reporting.Record{
		{TypeCode: "DORMITORY_HYGIENE", CurrentDormitoryName: "合格寝室甲", Details: reporting.RecordDetails{Result: "QUALIFIED"}},
		{TypeCode: "DORMITORY_HYGIENE", CurrentDormitoryName: "历史寝室乙", Details: reporting.RecordDetails{Result: "LEGACY"}},
	}
	data, err := RenderWord(reporting.ReportVersionContent{}, records, []string{"DORMITORY_HYGIENE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if strings.Contains(document, "合格寝室甲") || !strings.Contains(document, "历史寝室乙") {
		t.Fatal("dormitory Word must omit qualified results but retain unknown results")
	}
}

func TestWordExcellentDormitoryListsAllResponsibleClasses(t *testing.T) {
	record := reporting.Record{TypeCode: "DORMITORY_HYGIENE", CurrentDormitoryName: "优秀寝室甲", ClassName: "一班", Details: reporting.RecordDetails{Result: "EXCELLENT"}, ResponsibleClasses: []reporting.RecordReference{{Label: "一班"}, {Label: "二班"}}}
	data, err := RenderWord(reporting.ReportVersionContent{}, []reporting.Record{record}, []string{"DORMITORY_HYGIENE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if document := wordDocumentForTest(t, data); !strings.Contains(document, "一班、二班") {
		t.Fatal("excellent dormitory Word must list every frozen responsible class")
	}
}

func TestWordExcellentDormitoryPairsTwoRoomsPerRow(t *testing.T) {
	records := []reporting.Record{
		{TypeCode: "DORMITORY_HYGIENE", CurrentDormitoryName: "优秀寝室甲", Details: reporting.RecordDetails{Result: "EXCELLENT"}},
		{TypeCode: "DORMITORY_HYGIENE", CurrentDormitoryName: "优秀寝室乙", Details: reporting.RecordDetails{Result: "EXCELLENT"}},
		{TypeCode: "DORMITORY_HYGIENE", CurrentDormitoryName: "优秀寝室丙", Details: reporting.RecordDetails{Result: "EXCELLENT"}},
	}
	data, err := RenderWord(reporting.ReportVersionContent{}, records, []string{"DORMITORY_HYGIENE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	if strings.Count(document, "<w:tr>") != 4 || strings.Count(document, ">寝室号<") != 2 || !strings.Contains(document, "优 秀 寝 室") {
		t.Fatal("excellent dormitory Word must include a banner row plus paired eight-column rows and retain odd final room")
	}
	for _, dormitory := range []string{"优秀寝室甲", "优秀寝室乙", "优秀寝室丙"} {
		if !strings.Contains(document, dormitory) {
			t.Fatalf("missing excellent dormitory %s", dormitory)
		}
	}
}

func TestWordDormitoryPreviewSectionsMatchGeneratedHeaders(t *testing.T) {
	_, columns := outputTypeLayout("DORMITORY_HYGIENE")
	sections := wordOutputSections("DORMITORY_HYGIENE", columns)
	if len(sections) != 3 || sections[0].Title != "优秀寝室" || sections[1].Title != "不合格寝室" || sections[2].Title != "其他宿舍检查记录" {
		t.Fatalf("unexpected dormitory preview sections: %+v", sections)
	}
	if len(sections[0].Columns) != 8 || sections[0].Columns[0] != "寝室号" || sections[0].Columns[4] != "寝室号" {
		t.Fatalf("excellent dormitory preview must show two room groups: %+v", sections[0].Columns)
	}
}

func TestWordClassroomHygieneShowsFrozenResultWithDescription(t *testing.T) {
	record := reporting.Record{TypeCode: "CLASSROOM_HYGIENE", Grade: "2026级", ClassName: "一班", Details: reporting.RecordDetails{Result: "UNQUALIFIED", Description: "地面有纸屑"}}
	data, err := RenderWord(reporting.ReportVersionContent{}, []reporting.Record{record}, []string{"CLASSROOM_HYGIENE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if document := wordDocumentForTest(t, data); !strings.Contains(document, "不合格：地面有纸屑") {
		t.Fatal("classroom Word must show the frozen check result as well as its description")
	}
}

// Hygiene rows store no inspection class columns, so the frozen responsibility
// class must supply grade, class name and head teacher.
func classroomHygieneTestContent() reporting.ReportVersionContent {
	return reporting.ReportVersionContent{
		Period: reporting.PeriodOption{SemesterName: "示例学期", WeekNo: 8},
		Indicators: &reporting.ReportIndicators{Inputs: reporting.ReportMetricInputs{
			WeekMultiplier: 1,
			Classes: []reporting.ReportClassSizeSnapshot{{
				ClassID: "11111111-1111-1111-1111-111111111111", Grade: "2024级", ClassName: "信息安全一班", HeadTeacherName: "张老师",
			}},
		}},
	}
}

func classroomHygieneTestRecord() reporting.Record {
	return reporting.Record{
		TypeCode:             "CLASSROOM_HYGIENE",
		Details:              reporting.RecordDetails{Date: "2026-11-29", Result: "UNQUALIFIED", Description: "地面有纸屑"},
		CurrentClassroomName: "第一教学楼 101",
		ResponsibleClasses:   []reporting.RecordReference{{ID: "11111111-1111-1111-1111-111111111111", Label: "信息安全一班（2024级）"}},
		ResponsibleStudents:  []reporting.RecordReference{{Label: "伍思睿（2405030119）"}},
	}
}

func TestWordClassroomHygieneUsesFrozenResponsibilityClass(t *testing.T) {
	data, err := RenderWord(classroomHygieneTestContent(), []reporting.Record{classroomHygieneTestRecord()}, []string{"CLASSROOM_HYGIENE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	for _, want := range []string{"2024级", "信息安全一班", "张老师", "第一教学楼 101"} {
		if !strings.Contains(document, want) {
			t.Fatalf("classroom Word must show %q from the responsibility class snapshot", want)
		}
	}
	if strings.Contains(document, "信息安全一班（2024级）") {
		t.Fatal("classroom Word must not repeat the grade suffix inside the class cell")
	}
}

func TestExcelClassroomHygieneUsesFrozenResponsibilityClass(t *testing.T) {
	data, err := RenderExcel(classroomHygieneTestContent(), []reporting.Record{classroomHygieneTestRecord()}, []string{"CLASSROOM_HYGIENE"})
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	for _, sample := range []struct{ cell, want string }{
		{"B2", "年级"}, {"B3", "2024级"}, {"C3", "信息安全一班"}, {"D3", "伍思睿（2405030119）"}, {"E3", "第一教学楼 101"},
	} {
		got, err := book.GetCellValue("教室卫生检查情况", sample.cell)
		if err != nil || got != sample.want {
			t.Fatalf("classroom Excel %s = %q, err=%v", sample.cell, got, err)
		}
	}
}

func TestExcelKeepsFullClassName(t *testing.T) {
	content := reporting.ReportVersionContent{Indicators: &reporting.ReportIndicators{Classes: []reporting.ReportClassIndicators{
		{ClassID: "a", Grade: "2023级", ClassName: "计算机科学与技术一班"},
	}}}
	records := []reporting.Record{{TypeCode: "ATTENDANCE_RATE", ClassID: "a", Grade: "2023级", ClassName: "计算机科学与技术一班", StudentName: "学生甲", StudentNumber: "001"}}
	data, err := RenderExcel(content, records, []string{"ATTENDANCE_RATE"})
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	rows, err := book.GetRows("旷课检查情况")
	if err != nil || len(rows) < 3 {
		t.Fatalf("unexpected Excel rows=%v err=%v", rows, err)
	}
	if !strings.Contains(strings.Join(rows[2], "|"), "计算机科学与技术一班") {
		t.Fatalf("Excel must keep the full class name: %v", rows[2])
	}
}

// wordTableRowsForTest reads rendered rows so assertions can target one class
// instead of relying on substring matches across the whole document.
func wordTableRowsForTest(t *testing.T, document string) [][]string {
	t.Helper()
	var rows [][]string
	for _, row := range regexp.MustCompile(`<w:tr[ >].*?</w:tr>`).FindAllString(document, -1) {
		values := make([]string, 0, 8)
		for _, cell := range regexp.MustCompile(`<w:tc[ >].*?</w:tc>`).FindAllString(row, -1) {
			var text strings.Builder
			for _, part := range regexp.MustCompile(`<w:t(?: [^>]*)?>([^<]*)</w:t>`).FindAllStringSubmatch(cell, -1) {
				text.WriteString(part[1])
			}
			values = append(values, text.String())
		}
		rows = append(rows, values)
	}
	return rows
}

func wordRowForClass(t *testing.T, document, className string) []string {
	t.Helper()
	for _, values := range wordTableRowsForTest(t, document) {
		if len(values) > 2 && values[1] == className {
			return values
		}
	}
	t.Fatalf("class %q missing from the attachment", className)
	return nil
}

// A roster class without confirmed records must still render, with an explicit
// "无" instead of disappearing from the weekly attachment.
func TestWordAttendanceListsRosterClassWithoutRecords(t *testing.T) {
	content := reporting.ReportVersionContent{
		Period: reporting.PeriodOption{SemesterName: "示例学期", WeekNo: 8},
		Indicators: &reporting.ReportIndicators{
			Inputs: reporting.ReportMetricInputs{WeekMultiplier: 1, Classes: []reporting.ReportClassSizeSnapshot{
				{ClassID: "11111111-1111-1111-1111-111111111111", Grade: "2026级", ClassName: "一班"},
				{ClassID: "22222222-2222-2222-2222-222222222222", Grade: "2026级", ClassName: "二班"},
			}},
			Classes: []reporting.ReportClassIndicators{
				{ClassID: "11111111-1111-1111-1111-111111111111", Grade: "2026级", ClassName: "一班", SourceStates: map[string]string{"ATTENDANCE_RATE": "CONFIRMED_ZERO"}},
				{ClassID: "22222222-2222-2222-2222-222222222222", Grade: "2026级", ClassName: "二班", SourceStates: map[string]string{"ATTENDANCE_RATE": "CONFIRMED_WITH_RECORDS"}},
			},
		},
	}
	records := []reporting.Record{{
		TypeCode: "ATTENDANCE_RATE", ClassID: "22222222-2222-2222-2222-222222222222", Grade: "2026级", ClassName: "二班",
		StudentName: "李四", StudentNumber: "002", CurrentCourseName: "课程乙",
	}}
	data, err := RenderWord(content, records, []string{"ATTENDANCE_RATE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	document := wordDocumentForTest(t, data)
	empty := wordRowForClass(t, document, "一班")
	if empty[3] != "无" {
		t.Fatalf("class without records must render 缺课同学=无, got %q", empty[3])
	}
	if empty[6] != "0" {
		t.Fatalf("class without records must render 缺课总课时=0, got %q", empty[6])
	}
	if filled := wordRowForClass(t, document, "二班"); filled[3] != wordPersonName("李四") {
		t.Fatalf("class with records must keep real names, got %q", filled[3])
	}
}

// A class without records reads as a zero week even when the type has an
// unfinished required cell: the attachment shows 无 instead of a marker.
func TestWordAttendanceShowsZeroWeekForClassWithoutRecords(t *testing.T) {
	content := reporting.ReportVersionContent{
		Period: reporting.PeriodOption{SemesterName: "示例学期", WeekNo: 8},
		Indicators: &reporting.ReportIndicators{
			Inputs: reporting.ReportMetricInputs{WeekMultiplier: 1, Classes: []reporting.ReportClassSizeSnapshot{
				{ClassID: "11111111-1111-1111-1111-111111111111", Grade: "2026级", ClassName: "一班"},
			}},
			Classes: []reporting.ReportClassIndicators{
				{ClassID: "11111111-1111-1111-1111-111111111111", Grade: "2026级", ClassName: "一班", SourceStates: map[string]string{"ATTENDANCE_RATE": "SOURCE_INCOMPLETE"}},
			},
		},
		Rows:            []reporting.ReportCountRow{{InspectionTypeID: "type", InspectionTypeCode: "ATTENDANCE_RATE", DataStatus: "NO_CONFIRMED_DATA"}},
		IncompleteCells: []reporting.IncompleteReportCell{{InspectionTypeID: "type", InspectionType: "到课率"}},
	}
	data, err := RenderWord(content, nil, []string{"ATTENDANCE_RATE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	row := wordRowForClass(t, wordDocumentForTest(t, data), "一班")
	if row[3] != "无" {
		t.Fatalf("class without records must render 缺课同学=无, got %q", row[3])
	}
	if row[6] != "0" {
		t.Fatalf("class without records must render 缺课总课时=0, got %q", row[6])
	}
	if strings.Contains(wordDocumentForTest(t, data), "来源未完成") {
		t.Fatal("attachment must not print a 来源未完成 marker")
	}
}

// A department that may enter the type but carried no obligation this week must
// not hide every class's 应到/实到 and 到课率.
func TestWordAttendanceKeepsMetricsWhenOnlyOptionalCellIsEmpty(t *testing.T) {
	content := reporting.ReportVersionContent{
		Period: reporting.PeriodOption{SemesterName: "示例学期", WeekNo: 8},
		Indicators: &reporting.ReportIndicators{
			Inputs: reporting.ReportMetricInputs{WeekMultiplier: 1, Classes: []reporting.ReportClassSizeSnapshot{
				{ClassID: "11111111-1111-1111-1111-111111111111", Grade: "2026级", ClassName: "一班"},
			}},
			Classes: []reporting.ReportClassIndicators{
				{ClassID: "11111111-1111-1111-1111-111111111111", Grade: "2026级", ClassName: "一班",
					SourceStates: map[string]string{"ATTENDANCE_RATE": "CONFIRMED_ZERO"},
					ReportIndicatorValues: reporting.ReportIndicatorValues{
						ExpectedStudentCount: 27,
						AttendanceRate:       &reporting.ReportAttendanceRateMetric{ExpectedStudentCount: 27, AttendedStudentCount: 25, ViolationStudentCount: 2, Rate: func() *float64 { v := 92.59; return &v }()},
					}},
			},
		},
		Rows: []reporting.ReportCountRow{
			{InspectionTypeID: "confirmed", InspectionTypeCode: "ATTENDANCE_RATE", DataStatus: "CONFIRMED_RECORDS", RecordCount: 1},
			{InspectionTypeID: "optional", InspectionTypeCode: "ATTENDANCE_RATE", DepartmentName: "大四年级部", DataStatus: "NO_CONFIRMED_DATA"},
		},
	}
	data, err := RenderWord(content, nil, []string{"ATTENDANCE_RATE"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	row := wordRowForClass(t, wordDocumentForTest(t, data), "一班")
	if row[2] != "27/25" {
		t.Fatalf("应到/实到 must stay visible, got %q", row[2])
	}
	if row[7] != "92.59%" {
		t.Fatalf("到课率 must stay visible, got %q", row[7])
	}
}

func wordDocumentForTest(t *testing.T, data []byte) string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range archive.File {
		if part.Name != "word/document.xml" {
			continue
		}
		body, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := io.ReadAll(body)
		body.Close()
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	t.Fatal("DOCX document.xml missing")
	return ""
}

func TestEmptyOutputKeepsUnsubmittedDimensionDistinctFromConfirmedZero(t *testing.T) {
	for _, source := range []struct {
		status              string
		incomplete          bool
		excelWant, wordWant string
	}{
		{status: "NO_CONFIRMED_DATA", incomplete: true, excelWant: "暂无已确认数据", wordWant: "暂无已确认数据"},
		{status: "CONFIRMED_ZERO_RECORD_RECEIPT", excelWant: "本周无已确认违纪记录", wordWant: "本周无优秀或不合格记录"},
		// No obligation this week: the empty cell is "no data", not "unfinished".
		{status: "NO_CONFIRMED_DATA", excelWant: "本周无已确认违纪记录", wordWant: "本周无优秀或不合格记录"},
	} {
		content := reporting.ReportVersionContent{Period: reporting.PeriodOption{SemesterName: "示例学期", WeekNo: 8}, Rows: []reporting.ReportCountRow{{InspectionTypeID: "type", InspectionTypeCode: "PUBLIC_DORMITORY_HYGIENE", DataStatus: source.status}}}
		if source.incomplete {
			content.IncompleteCells = []reporting.IncompleteReportCell{{InspectionTypeID: "type", InspectionType: "宿舍公共卫生"}}
		}
		xlsx, err := RenderExcel(content, nil, []string{"PUBLIC_DORMITORY_HYGIENE"})
		if err != nil {
			t.Fatal(err)
		}
		book, err := excelize.OpenReader(bytes.NewReader(xlsx))
		if err != nil {
			t.Fatal(err)
		}
		value, cellErr := book.GetCellValue(book.GetSheetName(0), "A3")
		book.Close()
		if cellErr != nil || value != source.excelWant {
			t.Fatalf("%s Excel empty row=%q err=%v", source.status, value, cellErr)
		}
		docx, err := RenderWord(content, nil, []string{"PUBLIC_DORMITORY_HYGIENE"}, "", false)
		if err != nil {
			t.Fatal(err)
		}
		archive, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, part := range archive.File {
			if part.Name != "word/document.xml" {
				continue
			}
			body, openErr := part.Open()
			if openErr != nil {
				t.Fatal(openErr)
			}
			contents, readErr := io.ReadAll(body)
			body.Close()
			if readErr != nil {
				t.Fatal(readErr)
			}
			found = strings.Contains(string(contents), source.wordWant) && strings.Contains(string(contents), "第八周公共宿舍卫生检查通报")
		}
		if !found {
			t.Fatalf("%s Word omitted the empty public dormitory hygiene dimension", source.status)
		}
	}
}

func TestWordAttachmentColumnsUseAvailableFrozenFields(t *testing.T) {
	cases := map[string][]string{
		"ATTENDANCE_RATE":          {"年级", "班级", "应到/实到", "缺课同学", "课程", "班主任", "缺课总课时", "到课率"},
		"CLASSROOM_HYGIENE":        {"年级", "日期", "班级", "负责人员", "班主任", "教室", "检查情况"},
		"DORMITORY_HYGIENE":        {"日期", "寝室号", "情况", "责任人", "所在班级", "班主任"},
		"PUBLIC_DORMITORY_HYGIENE": {"日期", "责任寝室", "情况", "责任班级", "备注"},
		"LATE_RETURN":              {"年级", "日期", "班级", "寝室号", "晚归人员", "班主任", "备注"},
		"MORNING_ATTENDANCE":       {"年级", "班级", "应到/实到", "缺到人员", "班主任", "缺勤总次数", "出勤率"},
		"UNATTENDED_CLASSROOM":     {"年级", "班级", "应到/实到", "违纪学生", "课程", "班主任", "违规次数", "到课率"},
		"EVENING_SELF_STUDY":       {"年级", "班级", "应到/实到", "缺勤学生", "班主任", "缺勤次数", "出勤率"},
	}
	for code, want := range cases {
		_, got := outputTypeLayout(code)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("%s columns=%v, want %v", code, got, want)
		}
	}
}

func TestWordUsesFrozenTeacherWithoutInventingDormitoryCount(t *testing.T) {
	content := reporting.ReportVersionContent{Indicators: &reporting.ReportIndicators{Inputs: reporting.ReportMetricInputs{Classes: []reporting.ReportClassSizeSnapshot{{Grade: "2026级", ClassName: "一班", HeadTeacherName: "Fixture teacher"}}}}}
	records := []reporting.Record{{TypeCode: "LATE_RETURN", Grade: "2026级", ClassName: "一班", StudentName: "Fixture student", CurrentDormitoryName: "寝室 101"}}
	late := recordColumns()[6]
	columns := wordRecordColumns(late, headTeacherNames(content))
	if got := columns[5].value(records[0]); got != "Fixture teacher" {
		t.Fatalf("frozen teacher=%q", got)
	}
	docx, err := RenderWord(content, records, []string{"LATE_RETURN"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range archive.File {
		if part.Name != "word/document.xml" {
			continue
		}
		body, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(body)
		body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "Fixture teacher") || strings.Contains(string(data), "共查寝间数") || strings.Contains(string(data), "缺勤率") {
			t.Fatal("DOCX must use the frozen teacher without an unrecorded dormitory denominator")
		}
		return
	}
	t.Fatal("DOCX document.xml missing")
}
func TestRenderRejectsInvalidSelection(t *testing.T) {
	_, err := RenderExcel(reporting.ReportVersionContent{}, nil, []string{"UNKNOWN"})
	if err != ErrInvalidSelection {
		t.Fatalf("got %v", err)
	}
	_, err = RenderWord(reporting.ReportVersionContent{}, nil, []string{"LATE_RETURN", "LATE_RETURN"}, "", false)
	if err != ErrInvalidSelection {
		t.Fatalf("got %v", err)
	}
}

func TestYearRosterSnapshotOrdersOfficeFiles(t *testing.T) {
	content := reporting.ReportVersionContent{Indicators: &reporting.ReportIndicators{Inputs: reporting.ReportMetricInputs{OrderedRoster: true, Classes: []reporting.ReportClassSizeSnapshot{{ClassID: "z"}, {ClassID: "a"}}}}}
	records := []reporting.Record{{TypeCode: "ATTENDANCE_RATE", ClassID: "a", Grade: "2026", ClassName: "A班", StudentName: "甲"}, {TypeCode: "ATTENDANCE_RATE", ClassID: "z", Grade: "2026", ClassName: "Z班", StudentName: "乙"}}
	codes := []string{"ATTENDANCE_RATE"}
	xlsx, err := RenderExcel(content, records, codes)
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(xlsx))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	student, err := book.GetCellValue(book.GetSheetList()[0], "C3")
	if err != nil || student != "乙" {
		t.Fatalf("first student %q, %v", student, err)
	}
	doc, err := RenderWord(content, records, codes, "", false)
	if err != nil {
		t.Fatal(err)
	}
	xml := wordDocumentForTest(t, doc)
	first, second := strings.Index(xml, "Z班"), strings.Index(xml, "A班")
	if first < 0 || second <= first {
		t.Fatal("Word class rows ignore snapshot order")
	}
}
