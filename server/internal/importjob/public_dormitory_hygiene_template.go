package importjob

// Public dormitory hygiene is attributed to a responsible dormitory.
var publicDormitoryHygieneImportFields = []TemplateField{
	{Code: "responsible_dormitory_name", Header: "宿舍"},
	{Code: "inspection_date", Header: "检查日期"},
	{Code: "result", Header: "检查结果"},
	{Code: "responsible_student_no", Header: "责任学生学号"},
	{Code: "responsible_student_name", Header: "责任学生姓名"},
	{Code: "responsible_class_names", Header: "责任学生班级"},
	{Code: "description", Header: "原因"},
	{Code: "remark", Header: "备注"},
}

// BuildPublicDormitoryHygieneTemplate generates the public dormitory import workbook.
func BuildPublicDormitoryHygieneTemplate() ([]byte, error) {
	return buildImportTemplateVersion("公共宿舍卫生导入", "PUBLIC_DORMITORY_HYGIENE_IMPORT", PublicDormitoryHygieneTemplateVersion, "填写说明：保留前四行，从第5行填写；同一责任宿舍同一责任学生每天只录入一条，不同责任学生可分别录入，不支持复查。此类型不记录公共区域，宿舍只表示责任归属。日期YYYY-MM-DD。不合格须填写原因。每条记录填写一名责任学生班级、姓名和学号。原因为自由文本，不限定字典词条。", publicDormitoryHygieneImportFields)
}

// NewPublicDormitoryHygieneXLSXParser validates the version-locked workbook contract.
func NewPublicDormitoryHygieneXLSXParser(maxBytes int64) *XLSXParser {
	config := NewAttendanceXLSXParser(maxBytes).config
	config.ExpectedTemplateCode = "PUBLIC_DORMITORY_HYGIENE_IMPORT"
	config.ExpectedTemplateVersion = PublicDormitoryHygieneTemplateVersion
	config.LegacyTemplateVersions = []int{CurrentTemplateVersion}
	config.ExpectedSheetName = "公共宿舍卫生导入"
	config.LegacySheetNames = nil
	config.Fields = append([]TemplateField(nil), publicDormitoryHygieneImportFields...)
	return NewXLSXParser(config)
}
