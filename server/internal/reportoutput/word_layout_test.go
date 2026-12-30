package reportoutput

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"four-check-management-system/server/internal/reporting"
)

func TestLongRemarkLayoutReservesSpaceAndRepeatsHeaders(t *testing.T) {
	columns := []column{{title: "年级"}, {title: "班级"}, {title: "姓名"}, {title: "学号"}, {title: "日期"}, {title: "寝室"}, {title: "时间"}, {title: "备注"}}
	widths := wordColumnWidths(columns, false)
	total := 0
	for _, width := range widths {
		total += width
	}
	if total != 15000 || widths[7] <= widths[1] || widths[1] <= widths[0] {
		t.Fatalf("unexpected column widths: %v", widths)
	}
	records := make([]reporting.Record, 40)
	for index := range records {
		records[index] = reporting.Record{TypeCode: "LATE_RETURN", Grade: "2026级", ClassName: "虚构测试班", Details: reporting.RecordDetails{Remark: strings.Repeat("虚构长文本", 8)}}
	}
	data, err := RenderWord(reporting.ReportVersionContent{Period: reporting.PeriodOption{SemesterName: "示例学期", WeekNo: 9}}, records, []string{"LATE_RETURN"}, "示例说明", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateGeneratedFile("WORD", data); err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("REPORT_OUTPUT_SAMPLE_PATH"); path != "" {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, part := range archive.File {
		if part.Name != "word/document.xml" && part.Name != "word/settings.xml" && part.Name != "word/footer1.xml" {
			continue
		}
		reader, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[part.Name] = string(content)
	}
	document := parts["word/document.xml"]
	positions := []int{
		strings.Index(document, "示例说明"),
		strings.Index(document, "附件1：晚归检查情况"),
		strings.Index(document, `<w:type w:val="nextPage"/>`),
		strings.Index(document, "<w:tbl>"),
	}
	for index, position := range positions {
		if position < 0 || index > 0 && position <= positions[index-1] {
			t.Fatalf("cover or attachment order is wrong: %v", positions)
		}
	}
	tables := strings.Count(document, "<w:tbl>")
	if tables != 1 || strings.Count(document, "<w:tblHeader/>") != 1 || strings.Contains(document, `w:type="page"`) {
		t.Fatalf("single subtable must stay continuous without intra-table page breaks: tables=%d headers=%d", tables, strings.Count(document, "<w:tblHeader/>"))
	}
	if !strings.Contains(parts["word/settings.xml"], `w:val="15"`) || !strings.Contains(parts["word/footer1.xml"], `w:instr="PAGE"`) {
		t.Fatal("missing modern compatibility mode or page footer")
	}
}

func TestWordAttachmentTitleAndTableFormattingMatchReference(t *testing.T) {
	if got := wordAttachmentTitle("ATTENDANCE_RATE", 8); got != "第八周旷课检查通报" {
		t.Fatalf("attachment title=%q", got)
	}
	if got := chineseNumber(12); got != "十二" {
		t.Fatalf("Chinese week=%q", got)
	}
	columns := []column{{title: "年级"}, {title: "缺课同学"}, {title: "课程"}, {title: "缺课总课时"}}
	var document strings.Builder
	renderWordTablePages(&document, wordAttachmentTitle("ATTENDANCE_RATE", 8), "ATTENDANCE_RATE", columns, [][]string{{"2026级", "", "", ""}}, false, wordLayout{width: 15000, usable: 10106})
	xml := document.String()
	if strings.Count(xml, `>无</w:t>`) != 2 || !strings.Contains(xml, `<w:vAlign w:val="center"/>`) || !strings.Contains(xml, `<w:trHeight w:val="600" w:hRule="atLeast"/>`) || !strings.Contains(xml, `<w:tblHeader/>`) {
		t.Fatalf("Word table did not match reference empty values, alignment, row height or repeated header: %s", xml)
	}
	if strings.Contains(xml, `>无</w:t></w:r></w:p></w:tc></w:tr>`) {
		t.Fatal("missing numeric metric was changed to 无")
	}
}

func TestTallWordRowSharesPageWhenFollowingRowsFit(t *testing.T) {
	widths := []int{1000, 1000}
	big := []string{"2026级", strings.Repeat("甲", 30)}
	lines := [][]string{{"2026级", "短"}, big, {"2026级", "短二"}, {"2026级", "短三"}}
	pages := paginateWordRows(lines, widths, nil, wordLayout{usable: 7400})
	if len(pages) != 1 || len(pages[0].lines) != 4 {
		t.Fatalf("tall row unnecessarily created a new page: %v", pages)
	}
}

func TestTallWordRowMovesOnlyWhenRemainingSpaceIsInsufficient(t *testing.T) {
	widths := []int{1000, 1000}
	lines := [][]string{{"年级", "一"}, {"年级", "二"}, {"年级", "三"}, {"年级", "四"}, {"年级", "五"}, {"年级", strings.Repeat("甲", 30)}, {"年级", "六"}}
	pages := paginateWordRows(lines, widths, nil, wordLayout{usable: 7400})
	if len(pages) != 2 || len(pages[0].lines) != 5 || len(pages[1].lines) != 2 {
		t.Fatalf("tall row should move with its following short row: %v", pages)
	}
}

func TestWordRowsOnSamePageShareHeightBelowCap(t *testing.T) {
	natural := []int{200, 300, 400, 300, 200, 250, 200}
	if got := equalizedWordRowHeights(natural, 300, 300); !reflect.DeepEqual(got, []int{300, 300, 400, 300, 300, 300, 300}) {
		t.Fatalf("equalized heights=%v", got)
	}
	pages := paginateWordRowHeights(natural, 1000, 1000, 300, 300)
	want := [][]int{{300, 300}, {400, 300}, {250, 250, 250}}
	if !reflect.DeepEqual(pages, want) {
		t.Fatalf("page row heights=%v, want %v", pages, want)
	}
}

// A clean class must not stretch to the height of a class that reported an
// absence, otherwise the page is filled with empty air.
func TestQuietClassRowStaysCompactBesideViolationRow(t *testing.T) {
	columns := []column{{title: "年级"}, {title: "班级"}, {title: "应到/实到"}, {title: "缺课同学"}, {title: "课程"}, {title: "班主任"}, {title: "缺课总课时"}, {title: "到课率"}}
	lines := [][]string{
		{"2023级", "计算机一班", "30/30", "", "", "张三", "0", "100.00%"},
		{"2023级", "计算机二班", "28/30", "李四", "高等数学", "王五", "2", "93.33%"},
	}
	widths := wordColumnWidths(columns, false)
	heights := wordNaturalRowHeights(lines, widths, columns)
	if heights[0] != wordCompactRowHeight {
		t.Fatalf("clean class height=%d, want %d", heights[0], wordCompactRowHeight)
	}
	if heights[1] <= wordCompactRowHeight {
		t.Fatalf("violation row kept a compact height: %d", heights[1])
	}
	var document strings.Builder
	renderWordTablePages(&document, "到课率检查情况", "ATTENDANCE_RATE", columns, lines, false, wordLayout{width: 15000, usable: 10106})
	xml := document.String()
	if strings.Count(xml, fmt.Sprintf(`<w:trHeight w:val="%d" w:hRule="atLeast"/>`, wordCompactRowHeight)) != 1 {
		t.Fatalf("clean row is not compact: %s", xml)
	}
	if strings.Count(xml, fmt.Sprintf(`<w:trHeight w:val="%d" w:hRule="atLeast"/>`, wordRegularRowHeight)) != 2 {
		t.Fatalf("header and violation row should keep the regular height: %s", xml)
	}
}

// Compact class tables print 15pt bold headers; five and six Han characters
// must not wrap. The width comes from the short grade and teacher columns.
func TestCompactSummaryHeadersStayOnOneLine(t *testing.T) {
	columns := []column{{title: "年级"}, {title: "班级"}, {title: "应到/实到"}, {title: "缺课同学"}, {title: "课程"}, {title: "班主任"}, {title: "缺课总课时"}, {title: "到课率"}}
	widths := wordColumnWidths(columns, true)
	// 15pt Han glyphs are 300 twips each, and a cell reserves 216 twips of padding.
	const fiveHanHeader = 5*300 + 216
	if widths[6] < fiveHanHeader {
		t.Fatalf("缺课总课时 column is %d twips, want at least %d: %v", widths[6], fiveHanHeader, widths)
	}
	if widths[0] >= widths[6] || widths[5] >= widths[6] {
		t.Fatalf("年级/班主任 should be narrower than 缺课总课时: %v", widths)
	}
	early := []column{{title: "年级"}, {title: "班级"}, {title: "缺到人员"}, {title: "班主任"}, {title: "缺勤总次数"}, {title: "出勤率"}}
	earlyWidths := wordColumnWidths(early, true)
	if earlyWidths[4] < 6*300+216 {
		t.Fatalf("缺勤总次数 column is %d twips, want at least %d: %v", earlyWidths[4], 6*300+216, earlyWidths)
	}
}

// Word autofits percentage-width footer cells to their text, so the three
// zones must use fixed twips matching the section's text width.
func TestFooterTabTableSpansTheFullWidth(t *testing.T) {
	document := IntroductionDocument{FooterLayout: "custom", FooterText: "学院办公室\t第 {page} 页 共 {totalPages} 页\t"}
	footer := wordFooterDocumentXML(document, "示例学期", 9, 15038)
	if !strings.Contains(footer, `<w:tblW w:w="15038" w:type="dxa"/>`) {
		t.Fatalf("footer table does not use the section width: %s", footer)
	}
	if !strings.Contains(footer, `<w:tcW w:w="5012" w:type="dxa"/>`) || !strings.Contains(footer, `<w:tblLayout w:type="fixed"/>`) {
		t.Fatalf("footer cells do not use equal fixed thirds: %s", footer)
	}
}

// The page budget must follow the real section geometry; a fixed budget used to
// leave roughly a third of every landscape page blank.
func TestLandscapePageFillsItsUsableHeight(t *testing.T) {
	layout := wordPageLayout("landscape", PageMargins{Top: 900, Bottom: 900, Left: 900, Right: 900})
	if layout.usable != 10106 || layout.rowBudget(true) < 8000 || layout.rowBudget(false) <= layout.rowBudget(true) {
		t.Fatalf("landscape budgets=%d/%d (usable=%d)", layout.rowBudget(true), layout.rowBudget(false), layout.usable)
	}
	if portrait := wordPageLayout("portrait", PageMargins{Top: 1080, Bottom: 1080, Left: 1080, Right: 1080}); portrait.rowBudget(true) <= layout.rowBudget(true) {
		t.Fatalf("portrait budget %d should exceed landscape %d", portrait.rowBudget(true), layout.rowBudget(true))
	}
	columns := []column{{title: "年级"}, {title: "班级"}, {title: "缺课同学"}, {title: "缺课总课时"}}
	widths := wordColumnWidths(columns, false)
	lines := make([][]string, 18)
	for index := range lines {
		lines[index] = []string{"2023级", "计算机一班", "", "0"}
	}
	pages := paginateWordRows(lines, widths, columns, layout)
	if len(pages) != 1 || len(pages[0].lines) != 18 {
		t.Fatalf("18 clean rows should share one landscape page, got %d pages", len(pages))
	}
}

func TestWordTableWritesNaturalRowHeightsWithoutSplittingTable(t *testing.T) {
	columns := []column{{title: "年级"}, {title: "备注"}}
	lines := [][]string{{"2026级", "短"}, {"2026级", strings.Repeat("甲", 40)}, {"2026级", strings.Repeat("乙", 80)}}
	widths := wordColumnWidths(columns, false)
	var document strings.Builder
	renderWordTablePages(&document, "测试表格", "LATE_RETURN", columns, lines, false, wordLayout{width: 15000, usable: 10106})
	xml := document.String()
	if strings.Count(xml, "<w:tbl>") != 1 || strings.Contains(xml, `w:type="page"`) {
		t.Fatalf("subtable unexpectedly split or inserted page break: %s", xml)
	}
	for _, line := range lines {
		want := fmt.Sprintf(`<w:trHeight w:val="%d" w:hRule="atLeast"/>`, estimatedRowHeight(line, widths))
		if !strings.Contains(xml, want) {
			t.Fatalf("missing natural row height %s in %s", want, xml)
		}
	}
}

func TestChinesePageFieldsRemainDynamic(t *testing.T) {
	document := IntroductionDocument{FooterLayout: "custom", FooterText: "第{pageChinese}页，共{totalPagesChinese}页 · 第{weekNoChinese}周"}
	footer := wordFooterDocumentXML(document, "示例学期", 8, 15038)
	if !strings.Contains(footer, `w:instr="PAGE \* CHINESENUM1"`) || !strings.Contains(footer, `w:instr="NUMPAGES \* CHINESENUM1"`) || !strings.Contains(footer, "第八周") {
		t.Fatalf("Chinese fields not rendered: %s", footer)
	}
	if wordPageNumberFormat(document) != `<w:pgNumType w:fmt="chineseCounting"/>` {
		t.Fatal("section numbering format missing")
	}
	mixed := wordFooterDocumentXML(IntroductionDocument{FooterLayout: "custom", FooterText: "{pageChinese} / {totalPages}"}, "示例学期", 8, 15038)
	if !strings.Contains(mixed, `w:instr="NUMPAGES \* Arabic"`) || !strings.Contains(mixed, `w:instr="PAGE \* CHINESENUM1"`) {
		t.Fatal("mixed page number formats lost")
	}
}
