package importjob

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

type ErrorCode string

const (
	ErrorInvalidFileType          ErrorCode = "INVALID_FILE_TYPE"
	ErrorInvalidXLSXSignature     ErrorCode = "INVALID_XLSX_SIGNATURE"
	ErrorFileTooLarge             ErrorCode = "FILE_TOO_LARGE"
	ErrorXLSXArchiveLimitExceeded ErrorCode = "XLSX_ARCHIVE_LIMIT_EXCEEDED"
	ErrorTemplateVersionMismatch  ErrorCode = "TEMPLATE_VERSION_MISMATCH"
	ErrorInvalidHeader            ErrorCode = "INVALID_HEADER"
	ErrorRowLimitExceeded         ErrorCode = "ROW_LIMIT_EXCEEDED"
	ErrorInvalidWorkbook          ErrorCode = "INVALID_WORKBOOK"
)

// ParseError exposes only a stable code and safe message; parser internals never reach API responses.
type ParseError struct {
	Code    ErrorCode
	Message string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

type TemplateField struct {
	Code   string `json:"code"`
	Header string `json:"header"`
}

type XLSXLimits struct {
	MaxCompressedBytes        int64
	MaxEntries                int
	MaxEntryUncompressedBytes uint64
	MaxTotalUncompressedBytes uint64
	MaxRows                   int
}

type ParserConfig struct {
	ExpectedTemplateCode    string
	ExpectedTemplateVersion int
	LegacyTemplateVersions  []int
	ExpectedSheetName       string
	LegacySheetNames        []string
	Fields                  []TemplateField
	DataStartRow            int
	Limits                  XLSXLimits
}

type ParsedRow struct {
	RowNo  int               `json:"rowNo"`
	Values map[string]string `json:"values"`
}

type ParsedWorkbook struct {
	TemplateCode    string          `json:"templateCode"`
	TemplateVersion int             `json:"templateVersion"`
	SheetName       string          `json:"sheetName"`
	Fields          []TemplateField `json:"fields"`
	Rows            []ParsedRow     `json:"rows"`
}

type XLSXParser struct {
	config ParserConfig
}

// CurrentTemplateVersion is written into every generated workbook and required on upload.
// Bumping it invalidates older files by design; users must download the current template.
const CurrentTemplateVersion = 2
const AttendanceTemplateVersion = 3
const UnattendedTemplateVersion = 3

// ClassroomHygieneTemplateVersion is deliberately independent of
// CurrentTemplateVersion: only the classroom-hygiene worksheet wording changed
// after the dedup identity moved to 「教室 + 责任人」, and bumping the shared
// constant would force the other five v2 templates to be republished as well.
// A same-version content edit cannot be published (the publisher refuses to
// overwrite an existing version with different bytes), so the fix has to carry
// a new version number instead.
const ClassroomHygieneTemplateVersion = 3

// DormitoryHygieneTemplateVersion and PublicDormitoryHygieneTemplateVersion follow
// the same independent versioning pattern: updating the row-4 wording for
// 「寝室 + 责任人」 requires a new template version to publish without disturbing
// unrelated v2 templates, while v2 workbooks remain accepted because the columns
// are unchanged.
const DormitoryHygieneTemplateVersion = 3
const PublicDormitoryHygieneTemplateVersion = 3

var attendanceImportFields = []TemplateField{
	{Code: "student_no", Header: "学号"},
	{Code: "student_name", Header: "姓名"},
	{Code: "class_name", Header: "班级"},
	{Code: "absence_date", Header: "旷课日期"},
	{Code: "course_name", Header: "课程"},
	{Code: "period", Header: "旷课节次"},
	{Code: "absence_hours", Header: "旷课学时"},
	{Code: "classroom_code", Header: "上课地点"},
	{Code: "remark", Header: "备注"},
}

// unattendedImportFields captures the course section used by the weekly duplicate key.
var unattendedImportFields = []TemplateField{
	{Code: "student_no", Header: "学号"},
	{Code: "student_name", Header: "姓名"},
	{Code: "class_name", Header: "班级"},
	{Code: "absence_date", Header: "检查日期"},
	{Code: "course_name", Header: "课程"},
	{Code: "period", Header: "课程节次"},
	{Code: "classroom_code", Header: "上课地点"},
	{Code: "remark", Header: "备注"},
}

// NewAttendanceXLSXParser returns the locked attendance template parser.
func NewAttendanceXLSXParser(maxCompressedBytes int64) *XLSXParser {
	return NewXLSXParser(ParserConfig{
		ExpectedTemplateCode: "ATTENDANCE_IMPORT", ExpectedTemplateVersion: AttendanceTemplateVersion,
		LegacyTemplateVersions: []int{CurrentTemplateVersion},
		ExpectedSheetName:      "旷课导入", LegacySheetNames: []string{"到课率导入"},
		Fields: append([]TemplateField(nil), attendanceImportFields...), DataStartRow: 5,
		Limits: XLSXLimits{MaxCompressedBytes: maxCompressedBytes, MaxEntries: 512, MaxEntryUncompressedBytes: 16 << 20, MaxTotalUncompressedBytes: 64 << 20, MaxRows: 1000},
	})
}

// NewUnattendedXLSXParser shares the hardened parser with its own field contract.
func NewUnattendedXLSXParser(maxCompressedBytes int64) *XLSXParser {
	config := NewAttendanceXLSXParser(maxCompressedBytes).config
	config.ExpectedTemplateCode = "UNATTENDED_CLASSROOM_IMPORT"
	config.ExpectedTemplateVersion = UnattendedTemplateVersion
	config.LegacyTemplateVersions = nil
	config.ExpectedSheetName = "无机课堂导入"
	config.LegacySheetNames = nil
	config.Fields = append([]TemplateField(nil), unattendedImportFields...)
	return NewXLSXParser(config)
}

func NewXLSXParser(config ParserConfig) *XLSXParser {
	config.Limits = defaultXLSXLimits(config.Limits)
	if config.DataStartRow == 0 {
		config.DataStartRow = 5
	}
	return &XLSXParser{config: config}
}

// Parse performs ZIP safety checks before handing the in-memory OOXML package to Excelize.
func (p *XLSXParser) Parse(filename string, content []byte) (ParsedWorkbook, error) {
	if strings.ToLower(filepath.Ext(strings.TrimSpace(filename))) != ".xlsx" {
		return ParsedWorkbook{}, parseError(ErrorInvalidFileType, "仅支持无宏的 .xlsx 文件")
	}
	if int64(len(content)) > p.config.Limits.MaxCompressedBytes {
		return ParsedWorkbook{}, parseError(ErrorFileTooLarge, "文件大小超过限制")
	}
	if len(content) < 4 || !bytes.Equal(content[:4], []byte{'P', 'K', 0x03, 0x04}) {
		return ParsedWorkbook{}, parseError(ErrorInvalidXLSXSignature, "文件不是有效的 XLSX 压缩包")
	}
	normalizedContent, err := preflightXLSXArchive(content, p.config.Limits)
	if err != nil {
		return ParsedWorkbook{}, err
	}

	book, err := excelize.OpenReader(bytes.NewReader(normalizedContent), excelize.Options{
		UnzipSizeLimit:    excelizeLimit(p.config.Limits.MaxTotalUncompressedBytes),
		UnzipXMLSizeLimit: excelizeLimit(p.config.Limits.MaxEntryUncompressedBytes),
	})
	if err != nil {
		return ParsedWorkbook{}, parseError(ErrorInvalidWorkbook, "工作簿结构无效或无法读取")
	}
	defer book.Close()
	sheets := book.GetSheetList()
	if len(sheets) != 1 || !p.matchesSheetName(sheets[0]) {
		return ParsedWorkbook{}, parseError(ErrorInvalidWorkbook, "工作簿必须且只能包含指定业务工作表")
	}
	visible, err := book.GetSheetVisible(sheets[0])
	if err != nil || !visible {
		return ParsedWorkbook{}, parseError(ErrorInvalidWorkbook, "业务工作表必须可见")
	}
	rows, err := book.GetRows(sheets[0])
	if err != nil {
		return ParsedWorkbook{}, parseError(ErrorInvalidWorkbook, "无法读取业务工作表")
	}
	if err := validateVisibleImportGrid(book, sheets[0], rows, len(p.config.Fields)); err != nil {
		return ParsedWorkbook{}, err
	}
	return p.parseRows(sheets[0], rows)
}

func validateVisibleImportGrid(book *excelize.File, sheet string, rows [][]string, fieldCount int) error {
	for rowNo := 3; rowNo <= len(rows); rowNo++ {
		visible, err := book.GetRowVisible(sheet, rowNo)
		if err != nil || !visible {
			return parseError(ErrorInvalidWorkbook, "字段说明和业务数据行不能隐藏")
		}
	}
	for columnNo := 1; columnNo <= fieldCount; columnNo++ {
		column, err := excelize.ColumnNumberToName(columnNo)
		if err != nil {
			return parseError(ErrorInvalidWorkbook, "模板字段列无效")
		}
		visible, err := book.GetColVisible(sheet, column)
		if err != nil || !visible {
			return parseError(ErrorInvalidWorkbook, "模板字段列不能隐藏")
		}
	}
	return nil
}

func excelizeLimit(value uint64) int64 {
	const maxInt64 = uint64(1<<63 - 1)
	if value > maxInt64 {
		return int64(maxInt64)
	}
	return int64(value)
}

func (p *XLSXParser) parseRows(sheetName string, rows [][]string) (ParsedWorkbook, error) {
	if len(rows) < p.config.DataStartRow-1 || len(p.config.Fields) == 0 || p.config.ExpectedTemplateCode == "" || p.config.ExpectedTemplateVersion < 1 {
		return ParsedWorkbook{}, parseError(ErrorInvalidWorkbook, "模板元数据或表头不完整")
	}
	metadata := normalizedRow(rows[0], 4)
	if metadata[0] != "template_code" || metadata[2] != "template_version" || metadata[1] != p.config.ExpectedTemplateCode {
		return ParsedWorkbook{}, parseError(ErrorInvalidWorkbook, "模板编码无效")
	}
	version, err := strconv.Atoi(metadata[3])
	if err != nil || !p.matchesTemplateVersion(version) {
		return ParsedWorkbook{}, parseError(ErrorTemplateVersionMismatch, "模板版本与当前版本不一致")
	}
	if !p.validHeaders(rows[1], rows[2]) {
		return ParsedWorkbook{}, parseError(ErrorInvalidHeader, "模板字段或中文表头已被修改")
	}

	result := ParsedWorkbook{
		TemplateCode: metadata[1], TemplateVersion: version, SheetName: sheetName,
		Fields: append([]TemplateField(nil), p.config.Fields...), Rows: make([]ParsedRow, 0),
	}
	for index := p.config.DataStartRow - 1; index < len(rows); index++ {
		if hasExtraValues(rows[index], len(p.config.Fields)) {
			return ParsedWorkbook{}, parseError(ErrorInvalidWorkbook, fmt.Sprintf("第 %d 行包含模板以外的数据列", index+1))
		}
		values := normalizedRow(rows[index], len(p.config.Fields))
		if blankRow(values) {
			continue
		}
		if len(result.Rows) >= p.config.Limits.MaxRows {
			return ParsedWorkbook{}, parseError(ErrorRowLimitExceeded, "业务数据超过最大行数")
		}
		parsed := ParsedRow{RowNo: index + 1, Values: make(map[string]string, len(p.config.Fields))}
		for fieldIndex, field := range p.config.Fields {
			parsed.Values[field.Code] = values[fieldIndex]
		}
		result.Rows = append(result.Rows, parsed)
	}
	return result, nil
}

func (p *XLSXParser) matchesSheetName(name string) bool {
	return name == p.config.ExpectedSheetName || slices.Contains(p.config.LegacySheetNames, name)
}

func (p *XLSXParser) matchesTemplateVersion(version int) bool {
	return version == p.config.ExpectedTemplateVersion || slices.Contains(p.config.LegacyTemplateVersions, version)
}

func (p *XLSXParser) validHeaders(codes, headers []string) bool {
	if hasExtraValues(codes, len(p.config.Fields)) || hasExtraValues(headers, len(p.config.Fields)) {
		return false
	}
	normalizedCodes := normalizedRow(codes, len(p.config.Fields))
	normalizedHeaders := normalizedRow(headers, len(p.config.Fields))
	for index, field := range p.config.Fields {
		// 旷课学时 was published under the older wording 旷课节次数; accept both spellings.
		legacyAttendanceHeader := p.config.ExpectedTemplateCode == "ATTENDANCE_IMPORT" && field.Code == "absence_hours" && normalizedHeaders[index] == "旷课节次数"
		// 旷课违纪计入倍数 was published under the older wording 到课率违纪计入倍数; accept both spellings.
		legacyAcademicWeekHeader := p.config.ExpectedTemplateCode == "ACADEMIC_WEEKS" && field.Code == "attendance_penalty_multiplier" && normalizedHeaders[index] == "到课率违纪计入倍数"
		if normalizedCodes[index] != field.Code || (normalizedHeaders[index] != field.Header && !legacyAttendanceHeader && !legacyAcademicWeekHeader) {
			return false
		}
	}
	return true
}

func preflightXLSXArchive(content []byte, limits XLSXLimits) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, parseError(ErrorInvalidXLSXSignature, "XLSX 压缩包目录无效")
	}
	if len(reader.File) == 0 || len(reader.File) > limits.MaxEntries {
		return nil, parseError(ErrorXLSXArchiveLimitExceeded, "XLSX 压缩条目数量超过限制")
	}
	seen := make(map[string]struct{}, len(reader.File))
	normalizedNames := make([]string, len(reader.File))
	var totalUncompressed uint64
	needsRewrite := false
	for index, file := range reader.File {
		normalized, ok := normalizeArchiveName(file.Name)
		if !ok || file.Mode()&os.ModeSymlink != 0 {
			return nil, parseError(ErrorXLSXArchiveLimitExceeded, "XLSX 包含不安全的压缩路径")
		}
		if _, exists := seen[normalized]; exists {
			return nil, parseError(ErrorXLSXArchiveLimitExceeded, "XLSX 包含重复压缩条目")
		}
		seen[normalized] = struct{}{}
		normalizedNames[index] = normalized
		if normalized != file.Name {
			needsRewrite = true
		}
		lowerName := strings.ToLower(normalized)
		if strings.Contains(lowerName, "vbaproject") || strings.HasPrefix(lowerName, "xl/macrosheets/") {
			return nil, parseError(ErrorInvalidFileType, "不允许包含宏的工作簿")
		}
		if file.Flags&0x1 != 0 {
			return nil, parseError(ErrorInvalidFileType, "不允许加密的工作簿")
		}
		if file.UncompressedSize64 > limits.MaxEntryUncompressedBytes {
			return nil, parseError(ErrorXLSXArchiveLimitExceeded, "XLSX 解压大小超过限制")
		}
		if totalUncompressed > limits.MaxTotalUncompressedBytes || file.UncompressedSize64 > limits.MaxTotalUncompressedBytes-totalUncompressed {
			return nil, parseError(ErrorXLSXArchiveLimitExceeded, "XLSX 解压总量超过限制")
		}
		totalUncompressed += file.UncompressedSize64
	}
	// Inspect bounded worksheet XML before GetRows: cached formula results can
	// otherwise look like literal input, including formulas outside visible rows.
	var contentTypes *zip.File
	for index, file := range reader.File {
		normalized := normalizedNames[index]
		if normalized == "[Content_Types].xml" {
			contentTypes = file
		}
		if !strings.HasPrefix(normalized, "xl/worksheets/") || !strings.HasSuffix(normalized, ".xml") {
			continue
		}
		entryContent, err := readLimitedZipEntry(file, limits.MaxEntryUncompressedBytes)
		if err != nil {
			return nil, parseError(ErrorXLSXArchiveLimitExceeded, "无法安全读取 XLSX 工作表")
		}
		decoder := xml.NewDecoder(bytes.NewReader(entryContent))
		for {
			token, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, parseError(ErrorInvalidWorkbook, "工作表 XML 无效")
			}
			if start, ok := token.(xml.StartElement); ok && start.Name.Local == "f" {
				return nil, parseError(ErrorInvalidWorkbook, "导入工作表不允许公式，请转换为文本或数值后重试")
			}
		}
	}
	if contentTypes == nil {
		return nil, parseError(ErrorInvalidWorkbook, "XLSX 缺少内容类型声明")
	}
	declaration, err := readLimitedZipEntry(contentTypes, limits.MaxEntryUncompressedBytes)
	if err != nil {
		return nil, parseError(ErrorXLSXArchiveLimitExceeded, "无法安全读取 XLSX 内容类型")
	}
	lowerDeclaration := strings.ToLower(string(declaration))
	// Excelize declares a generic .bin content type even for macro-free files. An actual
	// vbaProject part is rejected above; only a macro-enabled workbook declaration is fatal here.
	if strings.Contains(lowerDeclaration, "macroenabled") {
		return nil, parseError(ErrorInvalidFileType, "不允许包含宏的工作簿")
	}
	if !needsRewrite {
		return content, nil
	}
	rewritten, err := rewriteNormalizedZip(reader, normalizedNames, limits)
	if err != nil {
		return nil, parseError(ErrorXLSXArchiveLimitExceeded, "无法安全读取 XLSX 压缩包")
	}
	return rewritten, nil
}

func rewriteNormalizedZip(reader *zip.Reader, normalizedNames []string, limits XLSXLimits) ([]byte, error) {
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	var totalWritten uint64
	for index, file := range reader.File {
		header := file.FileHeader
		header.Name = normalizedNames[index]
		entryWriter, err := writer.CreateHeader(&header)
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(header.Name, "/") {
			continue
		}
		data, err := readLimitedZipEntry(file, limits.MaxEntryUncompressedBytes)
		if err != nil {
			return nil, err
		}
		if uint64(len(data)) > limits.MaxTotalUncompressedBytes-totalWritten {
			return nil, fmt.Errorf("zip total uncompressed size exceeds limit")
		}
		totalWritten += uint64(len(data))
		if _, err := entryWriter.Write(data); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func defaultXLSXLimits(limits XLSXLimits) XLSXLimits {
	if limits.MaxCompressedBytes <= 0 {
		limits.MaxCompressedBytes = 10 << 20
	}
	if limits.MaxEntries <= 0 {
		limits.MaxEntries = 256
	}
	if limits.MaxEntryUncompressedBytes == 0 {
		limits.MaxEntryUncompressedBytes = 16 << 20
	}
	if limits.MaxTotalUncompressedBytes == 0 {
		limits.MaxTotalUncompressedBytes = 64 << 20
	}
	if limits.MaxRows <= 0 {
		limits.MaxRows = 1000
	}
	return limits
}

// normalizeArchiveName normalizes Windows backslash separators produced by tools
// such as Tencent Docs (e.g. "xl\theme/") into POSIX "/" and rejects empty names,
// drive-qualified paths, absolute paths, and traversal segments.
func normalizeArchiveName(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	normalized := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(normalized, "/") || hasWindowsDrivePrefix(normalized) {
		return "", false
	}
	trimmed := strings.TrimSuffix(normalized, "/")
	if trimmed == "" {
		return "", false
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || cleaned != trimmed {
		return "", false
	}
	return normalized, true
}

func hasWindowsDrivePrefix(name string) bool {
	if len(name) < 2 || name[1] != ':' {
		return false
	}
	c := name[0]
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func readLimitedZipEntry(file *zip.File, limit uint64) ([]byte, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	limited := io.LimitReader(reader, int64(limit)+1)
	content, err := io.ReadAll(limited)
	if err != nil || uint64(len(content)) > limit {
		return nil, fmt.Errorf("zip entry exceeds limit")
	}
	return content, nil
}

func normalizedRow(row []string, width int) []string {
	result := make([]string, width)
	for index := 0; index < width && index < len(row); index++ {
		result[index] = strings.TrimSpace(row[index])
	}
	return result
}

func hasExtraValues(row []string, width int) bool {
	for index := width; index < len(row); index++ {
		if strings.TrimSpace(row[index]) != "" {
			return true
		}
	}
	return false
}

func blankRow(values []string) bool {
	for _, value := range values {
		if value != "" {
			return false
		}
	}
	return true
}

func parseError(code ErrorCode, message string) error {
	return &ParseError{Code: code, Message: message}
}
