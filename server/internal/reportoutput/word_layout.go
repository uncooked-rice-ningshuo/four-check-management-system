package reportoutput

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const wordStylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="SimSun" w:eastAsia="宋体"/><w:sz w:val="20"/></w:rPr></w:rPrDefault></w:docDefaults>
<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>
<w:style w:type="paragraph" w:styleId="CoverTitle"><w:name w:val="通报标题"/><w:basedOn w:val="Normal"/><w:pPr><w:jc w:val="center"/><w:spacing w:before="0" w:after="0"/></w:pPr><w:rPr><w:rFonts w:ascii="STXinwei" w:eastAsia="华文新魏"/><w:sz w:val="60"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverHeading"><w:name w:val="说明小标题"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:before="240" w:after="120" w:line="420" w:lineRule="exact"/><w:keepNext/></w:pPr><w:rPr><w:rFonts w:ascii="SimHei" w:eastAsia="黑体"/><w:sz w:val="40"/><w:b/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverSubtitle"><w:name w:val="通报副标题"/><w:basedOn w:val="CoverTitle"/><w:pPr><w:jc w:val="center"/><w:spacing w:before="160" w:after="0"/></w:pPr><w:rPr><w:rFonts w:ascii="SimHei" w:eastAsia="黑体"/><w:sz w:val="40"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverHeading1"><w:name w:val="一级标题"/><w:basedOn w:val="CoverHeading"/></w:style>
<w:style w:type="paragraph" w:styleId="CoverHeading2"><w:name w:val="二级标题"/><w:basedOn w:val="CoverHeading"/><w:rPr><w:sz w:val="32"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverHeading3"><w:name w:val="三级标题"/><w:basedOn w:val="CoverHeading"/><w:rPr><w:sz w:val="28"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverBody"><w:name w:val="通报正文"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:after="0" w:line="540" w:lineRule="exact"/></w:pPr><w:rPr><w:rFonts w:ascii="FangSong" w:eastAsia="仿宋"/><w:sz w:val="30"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverSignature"><w:name w:val="落款"/><w:basedOn w:val="CoverBody"/><w:pPr><w:jc w:val="right"/><w:ind w:firstLineChars="0"/><w:spacing w:before="260"/></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverDate"><w:name w:val="日期"/><w:basedOn w:val="CoverSignature"/></w:style>
	<w:style w:type="paragraph" w:styleId="CoverAttachment"><w:name w:val="附件说明"/><w:basedOn w:val="CoverBody"/><w:pPr><w:ind w:firstLineChars="200"/><w:spacing w:before="0" w:after="0" w:line="540" w:lineRule="exact"/></w:pPr></w:style>
<w:style w:type="paragraph" w:styleId="AttachmentTitle"><w:name w:val="附件标题"/><w:basedOn w:val="Normal"/><w:pPr><w:jc w:val="center"/><w:spacing w:after="180"/></w:pPr><w:rPr><w:rFonts w:ascii="SimSun" w:eastAsia="宋体"/><w:sz w:val="44"/><w:b/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="HygieneAttachmentTitle"><w:name w:val="卫生附件标题"/><w:basedOn w:val="AttachmentTitle"/><w:rPr><w:rFonts w:ascii="STXinwei" w:eastAsia="华文新魏"/><w:sz w:val="38"/><w:b w:val="0"/></w:rPr></w:style>
</w:styles>`

func coverTitle(value string) string {
	return `<w:p><w:pPr><w:pStyle w:val="CoverTitle"/></w:pPr><w:r><w:t xml:space="preserve">` + xmlText(value) + `</w:t></w:r></w:p>`
}

func attachmentTitle(value, code string) string {
	style := "AttachmentTitle"
	if code == "DORMITORY_HYGIENE" || code == "PUBLIC_DORMITORY_HYGIENE" || code == "CLASSROOM_HYGIENE" {
		style = "HygieneAttachmentTitle"
	}
	return `<w:p><w:pPr><w:pStyle w:val="` + style + `"/></w:pPr><w:r><w:t xml:space="preserve">` + xmlText(value) + `</w:t></w:r></w:p>`
}

func chineseNumber(value int) string {
	if value < 0 || value >= 10000 {
		return fmt.Sprint(value)
	}
	if value == 0 {
		return "零"
	}
	digits := []string{"零", "一", "二", "三", "四", "五", "六", "七", "八", "九"}
	units := []string{"", "十", "百", "千"}
	result := ""
	zero := false
	for position := 3; position >= 0; position-- {
		base := 1
		for count := 0; count < position; count++ {
			base *= 10
		}
		digit := value / base % 10
		if digit == 0 {
			zero = result != ""
			continue
		}
		if zero {
			result += "零"
		}
		if !(position == 1 && digit == 1 && result == "") {
			result += digits[digit]
		}
		result += units[position]
		zero = false
	}
	return result
}

func wordAttachmentTitle(code string, weekNo int) string {
	titles := map[string]string{
		"ATTENDANCE_RATE":          "旷课检查通报",
		"UNATTENDED_CLASSROOM":     "无机课堂检查通报",
		"MORNING_ATTENDANCE":       "早签通报",
		"EVENING_SELF_STUDY":       "晚自习检查通报",
		"DORMITORY_HYGIENE":        "宿舍卫生检查通报",
		"PUBLIC_DORMITORY_HYGIENE": "公共宿舍卫生检查通报",
		"LATE_RETURN":              "晚归检查通报",
		"CLASSROOM_HYGIENE":        "教室卫生检查通报",
	}
	if weekNo <= 0 {
		return titles[code]
	}
	return "第" + chineseNumber(weekNo) + "周" + titles[code]
}

func coverAttachmentList(types []reportType) string {
	var output strings.Builder
	for index, item := range types {
		label := fmt.Sprintf("附件%d：%s", index+1, item.title)
		output.WriteString(`<w:p><w:pPr><w:pStyle w:val="CoverAttachment"/></w:pPr><w:r><w:t xml:space="preserve">` + xmlText(label) + `</w:t></w:r></w:p>`)
	}
	return output.String()
}

func wordHeaderXML(value string) string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:hdr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:p><w:pPr><w:jc w:val="center"/></w:pPr><w:r><w:t xml:space="preserve">` + xmlText(value) + `</w:t></w:r></w:p></w:hdr>`
}

func wordFooterXML(value string) string {
	return wordFooterLayoutXML(value, "stacked")
}

func wordFooterLayoutXML(value, layout string) string {
	const open = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`
	const close = `</w:ftr>`
	text := `<w:r><w:t xml:space="preserve">` + xmlText(value) + `</w:t></w:r>`
	page := `<w:fldSimple w:instr="PAGE"/>`
	paragraph := func(align, content string) string {
		return `<w:p><w:pPr><w:jc w:val="` + align + `"/><w:spacing w:before="0" w:after="0"/></w:pPr>` + content + `</w:p>`
	}
	switch layout {
	case "textOnly":
		return open + paragraph("left", text) + close
	case "numberOnly":
		return open + paragraph("right", page) + close
	case "inline":
		// A two-cell table keeps text and the PAGE field on one line on both
		// portrait and landscape sections without a page-width-specific tab stop.
		cell := func(align, content string) string {
			return `<w:tc><w:tcPr><w:tcW w:w="2500" w:type="pct"/></w:tcPr>` + paragraph(align, content) + `</w:tc>`
		}
		return open + `<w:tbl><w:tblPr><w:tblW w:w="5000" w:type="pct"/><w:tblBorders><w:top w:val="nil"/><w:left w:val="nil"/><w:bottom w:val="nil"/><w:right w:val="nil"/><w:insideH w:val="nil"/><w:insideV w:val="nil"/></w:tblBorders></w:tblPr><w:tblGrid><w:gridCol w:w="4500"/><w:gridCol w:w="4500"/></w:tblGrid><w:tr>` + cell("left", text) + cell("right", page) + `</w:tr></w:tbl>` + paragraph("left", "") + close
	default:
		return open + paragraph("center", text) + paragraph("center", page) + close
	}
}

// tableWidth is the section's text width in twips. Word ignores percentage
// column widths in footers and autofits to the text, leaving the centre cell
// nowhere near the page centre, so the three columns are fixed in twips.
func wordFooterDocumentXML(document IntroductionDocument, semesterName string, weekNo int, tableWidth int) string {
	if document.FooterLayout != "custom" {
		return wordFooterLayoutXML(document.FooterText, document.FooterLayout)
	}
	if tableWidth <= 0 {
		tableWidth = 15038
	}
	third := tableWidth / 3
	const open = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`
	chinesePages := wordPageNumberFormat(document) != ""
	runs := func(value string) string {
		value = strings.NewReplacer("{semesterName}", semesterName, "{weekNoChinese}", chineseNumber(weekNo), "{weekNo}", fmt.Sprint(weekNo)).Replace(value)
		parts := strings.SplitAfter(value, "}")
		var output strings.Builder
		for _, part := range parts {
			for part != "" {
				start := strings.Index(part, "{")
				if start < 0 {
					output.WriteString(`<w:r><w:t xml:space="preserve">` + xmlText(part) + `</w:t></w:r>`)
					break
				}
				if start > 0 {
					output.WriteString(`<w:r><w:t xml:space="preserve">` + xmlText(part[:start]) + `</w:t></w:r>`)
				}
				field, rest, found := strings.Cut(part[start:], "}")
				if !found {
					output.WriteString(`<w:r><w:t xml:space="preserve">` + xmlText(part[start:]) + `</w:t></w:r>`)
					break
				}
				switch field + "}" {
				case "{page}":
					if chinesePages {
						output.WriteString(`<w:fldSimple w:instr="PAGE \* Arabic"/>`)
					} else {
						output.WriteString(`<w:fldSimple w:instr="PAGE"/>`)
					}
				case "{pageChinese}":
					output.WriteString(`<w:fldSimple w:instr="PAGE \* CHINESENUM1"/>`)
				case "{totalPages}":
					if chinesePages {
						output.WriteString(`<w:fldSimple w:instr="NUMPAGES \* Arabic"/>`)
					} else {
						output.WriteString(`<w:fldSimple w:instr="NUMPAGES"/>`)
					}
				case "{totalPagesChinese}":
					output.WriteString(`<w:fldSimple w:instr="NUMPAGES \* CHINESENUM1"/>`)
				default:
					output.WriteString(`<w:r><w:t xml:space="preserve">` + xmlText(field+"}") + `</w:t></w:r>`)
				}
				part = rest
			}
		}
		return output.String()
	}
	paragraph := func(align, content string) string {
		return `<w:p><w:pPr><w:jc w:val="` + align + `"/><w:spacing w:before="0" w:after="0"/></w:pPr>` + content + `</w:p>`
	}
	align := document.FooterAlign
	if align == "" {
		align = "center"
	}
	var output strings.Builder
	output.WriteString(open)
	for _, line := range strings.Split(document.FooterText, "\n") {
		if strings.Contains(line, "\t") {
			segments := strings.Split(line, "\t")
			if len(segments) == 2 {
				segments = []string{segments[0], "", segments[1]}
			}
			cell := func(cellAlign, content string) string {
				return fmt.Sprintf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/></w:tcPr>`, third) + paragraph(cellAlign, content) + `</w:tc>`
			}
			grid := fmt.Sprintf(`<w:tblGrid><w:gridCol w:w="%d"/><w:gridCol w:w="%d"/><w:gridCol w:w="%d"/></w:tblGrid>`, third, third, third)
			output.WriteString(fmt.Sprintf(`<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/><w:tblLayout w:type="fixed"/><w:tblBorders><w:top w:val="nil"/><w:left w:val="nil"/><w:bottom w:val="nil"/><w:right w:val="nil"/><w:insideH w:val="nil"/><w:insideV w:val="nil"/></w:tblBorders></w:tblPr>`, tableWidth) + grid + `<w:tr>` + cell("left", runs(segments[0])) + cell("center", runs(segments[1])) + cell("right", runs(segments[2])) + `</w:tr></w:tbl>`)
		} else {
			output.WriteString(paragraph(align, runs(line)))
		}
	}
	output.WriteString(`</w:ftr>`)
	return output.String()
}

func wordPageNumberFormat(document IntroductionDocument) string {
	if strings.Contains(document.FooterText, "{pageChinese}") || strings.Contains(document.FooterText, "{totalPagesChinese}") {
		return `<w:pgNumType w:fmt="chineseCounting"/>`
	}
	return ""
}

func renderIntroduction(document IntroductionDocument) string {
	return renderIntroductionWithCellSize(document, "")
}

func renderIntroductionWithCellSize(document IntroductionDocument, cellSize string) string {
	styles := map[string]string{"body": "CoverBody", "title": "CoverTitle", "subtitle": "CoverSubtitle", "heading": "CoverHeading", "heading1": "CoverHeading1", "heading2": "CoverHeading2", "heading3": "CoverHeading3", "signature": "CoverSignature", "date": "CoverDate"}
	alignments := map[string]string{"left": "left", "center": "center", "right": "right", "justify": "both"}
	var output strings.Builder
	for _, paragraph := range document.Content {
		attrs := paragraph.Attrs
		output.WriteString(`<w:p><w:pPr><w:pStyle w:val="` + styles[attrs.Style] + `"/>`)
		writeFlag := func(name string, value *bool) {
			if value != nil {
				fmt.Fprintf(&output, `<w:%s w:val="%t"/>`, name, *value)
			}
		}
		writeFlag("keepNext", attrs.KeepNext)
		writeFlag("keepLines", attrs.KeepLines)
		writeFlag("pageBreakBefore", attrs.PageBefore)
		writeFlag("widowControl", attrs.Widow)
		border := paragraphBorderXML(attrs.Border)
		if attrs.blankLetterhead {
			border = strings.NewReplacer(`w:color="FF0000"`, `w:color="FFFFFF"`, `w:color="auto"`, `w:color="FFFFFF"`).Replace(border)
		}
		output.WriteString(border)
		if attrs.TabStop > 0 {
			fmt.Fprintf(&output, `<w:tabs><w:tab w:val="left" w:pos="%d"/></w:tabs>`, attrs.TabStop)
		}
		writeFlag("bidi", attrs.RTL)
		writeFlag("adjustRightInd", attrs.GridIndent)
		writeFlag("snapToGrid", attrs.ParagraphGrid)
		if attrs.BeforeLines > 0 || attrs.AfterLines > 0 || attrs.SpaceBefore > 0 || attrs.SpaceAfter > 0 || attrs.LineSpacing > 0 || attrs.LineSpacingMode != "" {
			spacing := fmt.Sprintf(`<w:spacing w:before="%d" w:after="%d"`, paragraph.Attrs.SpaceBefore*20, paragraph.Attrs.SpaceAfter*20)
			if attrs.BeforeLines > 0 {
				spacing += fmt.Sprintf(` w:beforeLines="%d"`, attrs.BeforeLines)
			}
			if attrs.AfterLines > 0 {
				spacing += fmt.Sprintf(` w:afterLines="%d"`, attrs.AfterLines)
			}
			switch paragraph.Attrs.LineSpacingMode {
			case "single":
				spacing += ` w:line="240" w:lineRule="auto"`
			case "oneHalf":
				spacing += ` w:line="360" w:lineRule="auto"`
			case "double":
				spacing += ` w:line="480" w:lineRule="auto"`
			case "fixed", "":
				if paragraph.Attrs.LineSpacing > 0 {
					spacing += fmt.Sprintf(` w:line="%d" w:lineRule="exact"`, paragraph.Attrs.LineSpacing*20)
				}
			}
			output.WriteString(spacing + `/>`)
		}
		if attrs.Indent > 0 || attrs.Hanging > 0 || attrs.LeftChars > 0 || attrs.RightChars > 0 {
			output.WriteString("<w:ind")
			if attrs.Indent > 0 {
				fmt.Fprintf(&output, ` w:firstLineChars="%d"`, attrs.Indent*100)
			}
			if attrs.Hanging > 0 {
				fmt.Fprintf(&output, ` w:hangingChars="%d"`, attrs.Hanging*100)
			}
			if attrs.LeftChars > 0 {
				fmt.Fprintf(&output, ` w:leftChars="%d"`, attrs.LeftChars*100)
			}
			if attrs.RightChars > 0 {
				fmt.Fprintf(&output, ` w:rightChars="%d"`, attrs.RightChars*100)
			}
			output.WriteString("/>")
		}
		output.WriteString(`<w:jc w:val="` + alignments[attrs.TextAlign] + `"/>`)
		if attrs.Outline > 0 {
			fmt.Fprintf(&output, `<w:outlineLvl w:val="%d"/>`, attrs.Outline-1)
		}
		paragraphSize := attrs.FontSize
		if paragraphSize == "" {
			paragraphSize = cellSize
		}
		if paragraphSize != "" {
			fmt.Fprintf(&output, `<w:rPr><w:sz w:val="%d"/></w:rPr>`, wordFontHalfPoints[paragraphSize])
		}
		output.WriteString(`</w:pPr>`)
		if attrs.Seal != nil {
			output.WriteString(disciplineSealDrawingXML(attrs.Seal))
		}
		for _, run := range paragraph.Content {
			output.WriteString(`<w:r><w:rPr>`)
			size := paragraphSize
			for _, mark := range run.Marks {
				if mark.Type == "bold" {
					output.WriteString(`<w:b/>`)
				}
				if mark.Type == "italic" {
					output.WriteString(`<w:i/>`)
				}
				if mark.Type == "strike" {
					output.WriteString(`<w:strike/>`)
				}
				if mark.Type == "underline" {
					output.WriteString(`<w:u w:val="single"/>`)
				}
				if mark.Type == "textStyle" && mark.Attrs != nil {
					if mark.Attrs.FontFamily != "" {
						output.WriteString(`<w:rFonts w:ascii="` + xmlText(mark.Attrs.FontFamily) + `" w:eastAsia="` + xmlText(mark.Attrs.FontFamily) + `"/>`)
					}
					if mark.Attrs.Color != "" {
						fmt.Fprintf(&output, `<w:color w:val="%s"/>`, xmlText(strings.TrimPrefix(mark.Attrs.Color, "#")))
					}
					if mark.Attrs.Snap != nil {
						fmt.Fprintf(&output, `<w:snapToGrid w:val="%t"/>`, *mark.Attrs.Snap)
					}
					if mark.Attrs.Spacing != 0 {
						fmt.Fprintf(&output, `<w:spacing w:val="%d"/>`, mark.Attrs.Spacing)
					}
					if mark.Attrs.Scale != 0 {
						fmt.Fprintf(&output, `<w:w w:val="%d"/>`, mark.Attrs.Scale)
					}
					if mark.Attrs.Kern != 0 {
						fmt.Fprintf(&output, `<w:kern w:val="%d"/>`, mark.Attrs.Kern)
					}
					if mark.Attrs.Position != 0 {
						fmt.Fprintf(&output, `<w:position w:val="%d"/>`, mark.Attrs.Position)
					}
					if mark.Attrs.FontSize != "" {
						size = mark.Attrs.FontSize
					}
				}
			}
			if size != "" {
				fmt.Fprintf(&output, `<w:sz w:val="%d"/>`, wordFontHalfPoints[size])
			}
			output.WriteString("</w:rPr>")
			for i, text := range strings.Split(run.Text, "\t") {
				if i > 0 {
					output.WriteString("<w:tab/>")
				}
				output.WriteString(`<w:t xml:space="preserve">` + xmlText(text) + `</w:t>`)
			}
			output.WriteString("</w:r>")
		}
		output.WriteString(`</w:p>`)
	}
	return output.String()
}

func wordColumnWidths(columns []column, compactClasses bool) []int {
	weights := make([]int, len(columns))
	total := 0
	for index, item := range columns {
		weight := 12
		switch item.title {
		case "备注", "原因":
			weight = 36
		case "情况", "责任班级", "责任寝室", "负责学生":
			weight = 24
		case "班级", "课程", "教室", "寝室":
			weight = 20
		case "学号", "日期":
			weight = 16
		}
		// A class-summary attachment prints 计一 instead of 计算机科学与技术一班,
		// so the freed width goes to the columns that used to wrap.
		if compactClasses {
			switch item.title {
			case "班级":
				weight = 10
			case "年级", "班主任":
				// Grade holds "2023级" and the teacher column is often empty;
				// their spare width goes to the long headers below.
				weight = 9
			case "缺课同学", "缺到人员", "违纪学生", "缺勤学生":
				// Four or five names joined by 、 must stay on one line; the
				// row grows automatically when a cell really needs more.
				weight = 31
			case "课程":
				weight = 26
			case "缺课总课时", "缺勤总次数":
				// Just enough for the 15pt bold header on one line; the rest of
				// the freed width belongs to the student-name column.
				weight = 15
			}
		}
		weights[index] = weight
		total += weight
	}
	widths := make([]int, len(columns))
	remaining := 15000
	for index, weight := range weights {
		if index == len(weights)-1 {
			widths[index] = remaining
		} else {
			widths[index] = 15000 * weight / total
			remaining -= widths[index]
		}
	}
	return widths
}

// wordClassCellsShort reports whether the class column already holds the short
// form; the column is only narrowed when every cell still fits on one line.
func wordClassCellsShort(lines [][]string, columns []column) bool {
	index := -1
	for position, item := range columns {
		if item.title == "班级" {
			index = position
			break
		}
	}
	if index < 0 {
		return false
	}
	for _, line := range lines {
		if index >= len(line) || utf8.RuneCountInString(strings.TrimSpace(line[index])) > 4 {
			return false
		}
	}
	return true
}

const (
	// Row heights are the minimum heights written to <w:trHeight>. A class with
	// nothing to report keeps one tight line so a clean week stays short; a
	// class with a violation keeps the roomier reference height.
	wordCompactRowHeight = 420
	wordRegularRowHeight = 600
	wordRowLineStep      = 340
	// Above this height a row stops sharing the page's regular height.
	wordRegularRowLimit = 2000
)

// Vertical space one table page spends outside its data rows: the title
// paragraph, the repeated header row, the paragraph that carries the page
// break, and a small allowance for borders.
const (
	wordPageTitleHeight  = 760
	wordPageHeaderHeight = 600
	// The paragraph holding the page break lands on the continuation page and
	// still occupies a line there, so every page after the first must leave room.
	wordPageTrailingHeight = 360
	// Word renders each row slightly taller than its trHeight minimum, by a
	// little over half a point; ignoring this made a table that the model
	// considered full spill a row onto the next page and repeat its header.
	wordRowHeightAllowance = 30
)

// wordLayout carries the page geometry a table is written into. Pagination must
// follow the real page box: a fixed budget used to leave roughly a third of a
// landscape page empty on every page.
type wordLayout struct {
	width  int  // table width in twips
	usable int  // content height of the page in twips
	titled bool // this renderer writes the attachment title above the table
}

func wordPageLayout(orientation string, margins PageMargins) wordLayout {
	pageWidth, pageHeight := 11906, 16838
	if orientation == "landscape" {
		pageWidth, pageHeight = 16838, 11906
	}
	return wordLayout{width: pageWidth - margins.Left - margins.Right, usable: pageHeight - margins.Top - margins.Bottom}
}

// rowBudget is the height available to data rows on the first page of a table
// and on its continuation pages. Only the renderer's own title repeats, so a
// continuation page without a title must not reserve room for one; the floor
// keeps a misconfigured (tiny) page from producing one row per page.
func (layout wordLayout) rowBudget(first bool) int {
	overhead := wordPageTrailingHeight + wordPageHeaderHeight
	if first || layout.titled {
		overhead += wordPageTitleHeight
	}
	budget := layout.usable - overhead
	if budget < 2400 {
		budget = 2400
	}
	return budget
}

// wordTextWidth estimates the printed width of a cell value in twips at 12pt
// FangSong: a Han character is one em (240 twips) and an ASCII glyph about half.
func wordTextWidth(value string) int {
	width := 0
	for _, letter := range value {
		if letter < 0x2e80 {
			width += 120
		} else {
			width += 240
		}
	}
	return width
}

func estimatedRowHeight(values []string, widths []int) int {
	maxLines := 1
	for index, value := range values {
		// The default cell margins take 216 twips before any glyph fits.
		available := widths[index] - 216
		if available < 240 {
			available = 240
		}
		lines := (wordTextWidth(value) + available - 1) / available
		if lines > maxLines {
			maxLines = lines
		}
	}
	return wordRegularRowHeight + (maxLines-1)*wordRowLineStep
}

// wordQuietRow reports whether a class row carries no violation. Empty absence
// cells are filled with 无 only when the table is written, so both an empty and
// an explicit 无 mean the class is clean.
func wordQuietRow(values []string, columns []column) bool {
	found := false
	for index, item := range columns {
		if index >= len(values) {
			break
		}
		value := strings.TrimSpace(values[index])
		switch item.title {
		case "缺课同学", "缺到人员", "违纪学生", "缺勤学生":
			found = true
			if value != "" && value != "无" {
				return false
			}
		case "缺课总课时", "缺勤总次数", "违规次数", "缺勤次数":
			found = true
			if value != "" && value != "0" {
				return false
			}
		}
	}
	return found
}

func wordNaturalRowHeights(lines [][]string, widths []int, columns []column) []int {
	heights := make([]int, len(lines))
	for index, line := range lines {
		height := estimatedRowHeight(line, widths)
		if height <= wordRegularRowHeight && wordQuietRow(line, columns) {
			height = wordCompactRowHeight
		}
		heights[index] = height
	}
	return heights
}

type wordTablePage struct {
	lines      [][]string
	rowHeights []int
}

// Quiet rows form their own shorter band; every other row on the page shares
// the tallest regular height so a wrapped class name does not make the table
// ragged, and a row above the cap keeps its own height.
func equalizedWordRowHeights(natural []int, compactLimit, regularLimit int) []int {
	compactHeight, regularHeight := 0, 0
	for _, height := range natural {
		switch {
		case height <= compactLimit:
			if height > compactHeight {
				compactHeight = height
			}
		case height <= regularLimit:
			if height > regularHeight {
				regularHeight = height
			}
		}
	}
	result := make([]int, len(natural))
	for index, height := range natural {
		switch {
		case height <= compactLimit:
			result[index] = compactHeight
		case height <= regularLimit:
			result[index] = regularHeight
		default:
			result[index] = height
		}
	}
	return result
}

// A regular row shares its page's largest regular height; a taller row keeps
// its own height and may share the remaining space with other rows.
func paginateWordRowHeights(natural []int, firstBudget, nextBudget, compactLimit, regularLimit int) [][]int {
	pages := make([][]int, 0, 1)
	page := make([]int, 0)
	budget := firstBudget
	for _, height := range natural {
		candidate := append(append([]int(nil), page...), height)
		used := len(candidate) * wordRowHeightAllowance
		for _, displayed := range equalizedWordRowHeights(candidate, compactLimit, regularLimit) {
			used += displayed
		}
		if len(page) > 0 && used > budget {
			pages = append(pages, equalizedWordRowHeights(page, compactLimit, regularLimit))
			page = []int{height}
			budget = nextBudget
		} else {
			page = candidate
		}
	}
	if len(page) > 0 {
		pages = append(pages, equalizedWordRowHeights(page, compactLimit, regularLimit))
	}
	return pages
}

// Hard page boundaries keep grade merges from continuing into a new page.
func paginateWordRows(lines [][]string, widths []int, columns []column, layout wordLayout) []wordTablePage {
	natural := wordNaturalRowHeights(lines, widths, columns)
	pageHeights := paginateWordRowHeights(natural, layout.rowBudget(true), layout.rowBudget(false), wordCompactRowHeight, wordRegularRowLimit)
	pages := make([]wordTablePage, 0, len(pageHeights))
	start := 0
	for _, heights := range pageHeights {
		end := start + len(heights)
		pages = append(pages, wordTablePage{lines: lines[start:end], rowHeights: heights})
		start = end
	}
	return pages
}

func paragraphBorderXML(border string) string {
	const single = ` w:val="single" w:sz="6" w:space="3" w:color="auto"/>`
	switch border {
	case "topBottom":
		return "<w:pBdr><w:top" + single + "<w:bottom" + single + "</w:pBdr>"
	case "redRule":
		return `<w:pBdr><w:bottom w:val="single" w:sz="18" w:space="0" w:color="FF0000"/></w:pBdr>`
	case "bottomDouble":
		return `<w:pBdr><w:bottom w:val="double" w:sz="6" w:space="3" w:color="auto"/></w:pBdr>`
	default:
		return ""
	}
}
