package reportoutput

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/reporting"
	"github.com/xuri/excelize/v2"
)

type column struct {
	title string
	value func(reporting.Record) string
}
type reportType struct {
	code, title string
	columns     []column
}

func recordColumns() []reportType {
	field := func(title string, value func(reporting.Record) string) column { return column{title, value} }
	common := []column{field("年级", func(r reporting.Record) string { return r.Grade }), field("班级", func(r reporting.Record) string { return r.ClassName }), field("姓名", func(r reporting.Record) string { return r.StudentName }), field("学号", func(r reporting.Record) string { return r.StudentNumber })}
	date := field("日期", func(r reporting.Record) string { return r.Details.Date })
	remark := field("备注", func(r reporting.Record) string { return r.Details.Remark })
	return []reportType{
		{"ATTENDANCE_RATE", "旷课检查情况", append(append([]column{}, common...), date, field("课程", func(r reporting.Record) string { return r.CurrentCourseName }), field("本周旷课学时", func(r reporting.Record) string { return number(r.Details.AbsenceHours) }), remark)},
		{"UNATTENDED_CLASSROOM", "无机课堂检查情况", append(append([]column{}, common...), date, field("课程", func(r reporting.Record) string { return r.CurrentCourseName }), field("节次", func(r reporting.Record) string { return r.Details.Period }), field("教室", func(r reporting.Record) string { return r.CurrentClassroomName }), remark)},
		{"MORNING_ATTENDANCE", "早锻炼早签检查情况", append(append([]column{}, common...), date, field("缺勤次数", func(r reporting.Record) string { return integer(r.Details.AbsenceCount) }), remark)},
		{"EVENING_SELF_STUDY", "晚自习检查情况", append(append([]column{}, common...), date, field("节次", func(r reporting.Record) string { return r.Details.Period }), field("教室", func(r reporting.Record) string { return r.CurrentClassroomName }), remark)},
		{"DORMITORY_HYGIENE", "宿舍卫生检查情况", []column{date, field("寝室", func(r reporting.Record) string { return r.CurrentDormitoryName }), field("情况", func(r reporting.Record) string { return hygieneSituation(r.Details) }), field("责任班级", func(r reporting.Record) string { return references(r.ResponsibleClasses) }), remark}},
		{"PUBLIC_DORMITORY_HYGIENE", "宿舍公共卫生检查情况", []column{date, field("责任寝室", func(r reporting.Record) string { return references(r.ResponsibleDormitories) }), field("情况", func(r reporting.Record) string { return hygieneSituation(r.Details) }), field("责任班级", func(r reporting.Record) string { return references(r.ResponsibleClasses) }), remark}},
		{"LATE_RETURN", "晚归检查情况", append(append([]column{}, common...), date, field("寝室", func(r reporting.Record) string { return r.CurrentDormitoryName }), remark)},
		{"CLASSROOM_HYGIENE", "教室卫生检查情况", []column{date, field("年级", func(r reporting.Record) string { _, grade, _ := classroomHygieneClass(r); return grade }), field("班级", func(r reporting.Record) string { _, _, className := classroomHygieneClass(r); return className }), field("负责学生", func(r reporting.Record) string { return references(r.ResponsibleStudents) }), field("教室", func(r reporting.Record) string { return r.CurrentClassroomName }), field("情况", func(r reporting.Record) string { return hygieneSituation(r.Details) }), remark}},
	}
}

// wordRecordColumns follows the historical attachment tables where the
// immutable report snapshot has corresponding values. Legacy snapshots without
// adviser names keep those cells empty rather than reading mutable live data.
func wordRecordColumns(item reportType, teachers map[string]string) []column {
	field := func(title string, value func(reporting.Record) string) column { return column{title, value} }
	teacher := field("班主任", func(r reporting.Record) string { return teachers[classOutputKey(r.ClassID, r.Grade, r.ClassName)] })
	switch item.code {
	case "CLASSROOM_HYGIENE":
		return []column{
			field("年级", func(r reporting.Record) string { _, grade, _ := classroomHygieneClass(r); return grade }),
			field("日期", func(r reporting.Record) string { return r.Details.Date }),
			field("班级", func(r reporting.Record) string { _, _, className := classroomHygieneClass(r); return className }),
			field("负责人员", func(r reporting.Record) string { return wordStudentReferences(r.ResponsibleStudents) }),
			field("班主任", func(r reporting.Record) string {
				classID, grade, className := classroomHygieneClass(r)
				return teachers[classOutputKey(classID, grade, className)]
			}),
			field("教室", func(r reporting.Record) string { return r.CurrentClassroomName }),
			field("检查情况", func(r reporting.Record) string { return hygieneSituation(r.Details) }),
		}
	case "DORMITORY_HYGIENE":
		return []column{field("日期", func(r reporting.Record) string { return r.Details.Date }), field("寝室号", func(r reporting.Record) string { return r.CurrentDormitoryName }), field("情况", func(r reporting.Record) string { return hygieneSituation(r.Details) }), field("责任人", func(r reporting.Record) string { return wordStudentReferences(r.ResponsibleStudents) }), field("所在班级", responsibleClassNames), teacher}
	case "PUBLIC_DORMITORY_HYGIENE":
		return []column{field("日期", func(r reporting.Record) string { return r.Details.Date }), field("责任寝室", func(r reporting.Record) string { return references(r.ResponsibleDormitories) }), field("情况", func(r reporting.Record) string { return hygieneSituation(r.Details) }), field("责任班级", func(r reporting.Record) string { return wordResponsibleClassNames(r.ResponsibleClasses) }), field("备注", func(r reporting.Record) string { return r.Details.Remark })}
	case "LATE_RETURN":
		return []column{field("年级", func(r reporting.Record) string { return r.Grade }), field("日期", func(r reporting.Record) string { return r.Details.Date }), field("班级", func(r reporting.Record) string { return r.ClassName }), field("寝室号", func(r reporting.Record) string { return r.CurrentDormitoryName }), field("晚归人员", func(r reporting.Record) string { return wordPersonName(r.StudentName) }), teacher, field("备注", func(r reporting.Record) string { return r.Details.Remark })}
	default:
		return item.columns
	}
}

func classKey(grade, className string) string { return grade + "\x00" + className }
func classOutputKey(classID, grade, className string) string {
	if classID != "" {
		return "id:" + classID
	}
	return "legacy:" + classKey(grade, className)
}

func headTeacherNames(content reporting.ReportVersionContent) map[string]string {
	result := make(map[string]string)
	if content.Indicators == nil {
		return result
	}
	for _, class := range content.Indicators.Inputs.Classes {
		result[classOutputKey(class.ClassID, class.Grade, class.ClassName)] = wordPersonName(class.HeadTeacherName)
	}
	return result
}

func hygieneSituation(details reporting.RecordDetails) string {
	result := map[string]string{inspection.HygieneExcellent: "优秀", inspection.HygieneQualified: "合格", inspection.HygieneUnqualified: "不合格"}[details.Result]
	if result == "" {
		return details.Description
	}
	if details.Description == "" {
		return result
	}
	return result + "：" + details.Description
}

func number(value *float64) string {
	if value == nil {
		return ""
	}
	if math.IsNaN(*value) || math.IsInf(*value, 0) {
		return ""
	}
	return fmt.Sprintf("%g", *value)
}
func integer(value *int) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(*value)
}

// wordPersonName aligns two Han characters to the width of a three-character name.
func wordPersonName(name string) string {
	letters := []rune(strings.Join(strings.Fields(name), ""))
	if len(letters) == 2 && unicode.Is(unicode.Han, letters[0]) && unicode.Is(unicode.Han, letters[1]) {
		return string(letters[0]) + "\u3000" + string(letters[1])
	}
	return name
}

func wordStudentReferences(values []reporting.RecordReference) string {
	names := make([]string, 0, len(values))
	for _, student := range values {
		if student.Label != "" {
			names = append(names, wordPersonName(student.Label))
		}
	}
	return strings.Join(names, "、")
}

func references(values []reporting.RecordReference) string {
	names := make([]string, 0, len(values))
	for _, v := range values {
		if v.Label != "" {
			names = append(names, v.Label)
		}
	}
	return strings.Join(names, "、")
}

var wordClassGradeSuffix = regexp.MustCompile(`（[0-9]{4}级+）$`)

func wordResponsibleClassNames(values []reporting.RecordReference) string {
	names := make([]string, 0, len(values))
	for _, value := range values {
		if name := strings.TrimSpace(wordClassGradeSuffix.ReplaceAllString(value.Label, "")); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, "、")
}

func responsibleClassNames(record reporting.Record) string {
	if names := wordResponsibleClassNames(record.ResponsibleClasses); names != "" {
		return names
	}
	return record.ClassName
}

// classroomHygieneClass resolves the single responsibility class of a classroom
// hygiene record. Hygiene rows never populate inspection_records' class columns,
// so the frozen responsibility class snapshot is their only class source; the
// record-level fields remain a fallback for legacy or hand-built snapshots.
func classroomHygieneClass(record reporting.Record) (classID, grade, className string) {
	if len(record.ResponsibleClasses) == 0 {
		return record.ClassID, record.Grade, record.ClassName
	}
	reference := record.ResponsibleClasses[0]
	label, grade := strings.TrimSpace(reference.Label), strings.TrimSpace(reference.Grade)
	if suffix := wordClassGradeSuffix.FindString(label); suffix != "" {
		if grade == "" {
			grade = strings.TrimSuffix(strings.TrimPrefix(suffix, "（"), "）")
		}
		label = strings.TrimSpace(wordClassGradeSuffix.ReplaceAllString(label, ""))
	}
	classID = reference.ID
	if label == "" {
		label = strings.TrimSpace(record.ClassName)
	}
	if grade == "" {
		grade = strings.TrimSpace(record.Grade)
	}
	if classID == "" {
		classID = record.ClassID
	}
	return classID, grade, label
}

func recordInReportClass(record reporting.Record, class reporting.ReportClassIndicators) bool {
	if class.ClassID != "" && record.ClassID != "" {
		return class.ClassID == record.ClassID
	}
	return record.Grade == class.Grade && record.ClassName == class.ClassName
}

func classRecordValues(records []reporting.Record, code string, class reporting.ReportClassIndicators, value func(reporting.Record) string) string {
	seen := make(map[string]bool)
	var values []string
	for _, record := range records {
		if record.TypeCode != code || !recordInReportClass(record, class) {
			continue
		}
		item := strings.TrimSpace(value(record))
		if item != "" && !seen[item] {
			seen[item] = true
			values = append(values, item)
		}
	}
	return strings.Join(values, "、")
}

func classRecordNames(records []reporting.Record, code string, class reporting.ReportClassIndicators) string {
	type studentAbsences struct {
		name     string
		count    int
		hours    float64
		hasHours bool
	}
	positions := make(map[string]int)
	students := make([]studentAbsences, 0)
	for _, record := range records {
		if record.TypeCode != code || !recordInReportClass(record, class) {
			continue
		}
		name := strings.TrimSpace(record.StudentName)
		if name == "" {
			continue
		}
		// A student can have several absence records; names alone cannot identify
		// distinct students when two classmates share the same name.
		identity := strings.TrimSpace(record.StudentNumber)
		if identity == "" {
			identity = "name:" + name
		} else {
			identity = "number:" + identity
		}
		stepCount := 1
		if code == "MORNING_ATTENDANCE" && record.Details.AbsenceCount != nil && *record.Details.AbsenceCount > 0 {
			stepCount = *record.Details.AbsenceCount
		}
		var stepHours float64
		hasHours := false
		if code == "ATTENDANCE_RATE" && record.Details.AbsenceHours != nil && !math.IsNaN(*record.Details.AbsenceHours) && !math.IsInf(*record.Details.AbsenceHours, 0) {
			stepHours = *record.Details.AbsenceHours
			hasHours = true
		}
		if position, exists := positions[identity]; exists {
			students[position].count += stepCount
			if hasHours {
				students[position].hours += stepHours
				students[position].hasHours = true
			}
		} else {
			positions[identity] = len(students)
			students = append(students, studentAbsences{
				name:     wordPersonName(name),
				count:    stepCount,
				hours:    stepHours,
				hasHours: hasHours,
			})
		}
	}
	names := make([]string, 0, len(students))
	for _, student := range students {
		if code == "ATTENDANCE_RATE" {
			if student.hasHours && student.hours > 0 {
				names = append(names, fmt.Sprintf("%s（%g）", student.name, student.hours))
			} else if student.count > 1 {
				names = append(names, fmt.Sprintf("%s（%d）", student.name, student.count))
			} else {
				names = append(names, student.name)
			}
			continue
		}
		if student.count > 1 {
			names = append(names, fmt.Sprintf("%s（%d）", student.name, student.count))
		} else {
			names = append(names, student.name)
		}
	}
	return strings.Join(names, "、")
}

func attendanceWordLines(content reporting.ReportVersionContent, records []reporting.Record, teachers map[string]string) [][]string {
	classes := reportWordClasses(content, records, "ATTENDANCE_RATE")
	labels := wordShortClassLabels(classes)
	metricsAvailable := content.Indicators != nil && !outputSourceUnsubmitted(content, "ATTENDANCE_RATE")
	lines := make([][]string, 0, len(classes))
	for _, class := range classes {
		key := classOutputKey(class.ClassID, class.Grade, class.ClassName)
		names := classRecordNames(records, "ATTENDANCE_RATE", class)
		hours := classRecordAbsenceHours(records, "ATTENDANCE_RATE", class)
		if names == "" && hours == "" {
			// A class without records reads as a zero week: the absence cell is
			// filled with 无 by the table writer, so only the hour total needs an
			// explicit zero.
			hours = "0"
		}
		values := []string{class.Grade, labels[key], "", names, classRecordCourses(records, "ATTENDANCE_RATE", class), teachers[key], hours, ""}
		if metricsAvailable && class.AttendanceRate != nil {
			metric := class.AttendanceRate
			values[2] = fmt.Sprintf("%d/%d", metric.ExpectedStudentCount, metric.AttendedStudentCount)
			values[7] = rate(metric.Rate)
		}
		lines = append(lines, values)
	}
	return lines
}

func versionClassOrder(content reporting.ReportVersionContent) map[string]int {
	if content.Indicators == nil {
		return nil
	}
	return content.Indicators.Inputs.ClassOrder()
}

// A multi-class inspection appears at its earliest configured responsibility class.
func recordRosterPosition(record reporting.Record, order map[string]int) int {
	position := order[record.ClassID]
	for _, class := range record.ResponsibleClasses {
		if rank := order[class.ID]; rank > 0 && (position == 0 || rank < position) {
			position = rank
		}
	}
	return position
}

func reportWordClasses(content reporting.ReportVersionContent, records []reporting.Record, code string) []reporting.ReportClassIndicators {
	classes := make(map[string]reporting.ReportClassIndicators)
	// The frozen roster is authoritative for the attachment: a class without
	// confirmed records still gets a row so an empty week reads as "no
	// violation" instead of silently dropping the class from the table.
	if content.Indicators != nil {
		for _, class := range content.Indicators.Classes {
			classes[classOutputKey(class.ClassID, class.Grade, class.ClassName)] = class
		}
	}
	for _, record := range records {
		if record.TypeCode == code && record.Grade != "" && record.ClassName != "" {
			key := classOutputKey(record.ClassID, record.Grade, record.ClassName)
			if _, exists := classes[key]; !exists {
				classes[key] = reporting.ReportClassIndicators{ClassID: record.ClassID, Grade: record.Grade, ClassName: record.ClassName}
			}
		}
	}
	keys := make([]string, 0, len(classes))
	for key := range classes {
		keys = append(keys, key)
	}
	order := versionClassOrder(content)
	sort.Slice(keys, func(i, j int) bool {
		left, right := classes[keys[i]], classes[keys[j]]
		if order[left.ClassID] != order[right.ClassID] {
			return order[left.ClassID] < order[right.ClassID]
		}
		if left.Grade != right.Grade {
			return left.Grade < right.Grade
		}
		if left.ClassName != right.ClassName {
			return left.ClassName < right.ClassName
		}
		return keys[i] < keys[j]
	})
	result := make([]reporting.ReportClassIndicators, 0, len(keys))
	for _, key := range keys {
		result = append(result, classes[key])
	}
	return result
}

// wordClassNamePattern splits 计算机科学与技术一班 into its major and its number.
var wordClassNamePattern = regexp.MustCompile(`^(.+?)([一二三四五六七八九十]+|[0-9]+)班$`)

func wordClassAbbreviation(prefix, number string, width int) string {
	runes := []rune(prefix)
	if len(runes) > width {
		runes = runes[:width]
	}
	return string(runes) + number
}

// wordShortClassLabels abbreviates the classes of the four class-summary
// attachments: 计算机科学与技术一班 reads 计一. A name keeps its full form when it
// cannot be parsed, or when two classes of the same grade would still read the
// same after widening the prefix to two characters.
func wordShortClassLabels(classes []reporting.ReportClassIndicators) map[string]string {
	labels := make(map[string]string, len(classes))
	type candidate struct {
		key, grade, prefix, number, full string
	}
	pending := make([]candidate, 0, len(classes))
	for _, class := range classes {
		key := classOutputKey(class.ClassID, class.Grade, class.ClassName)
		full := wordClassLabel(class, classes)
		match := wordClassNamePattern.FindStringSubmatch(class.ClassName)
		if match == nil {
			labels[key] = full
			continue
		}
		pending = append(pending, candidate{key: key, grade: class.Grade, prefix: match[1], number: match[2], full: full})
	}
	for width := 1; width <= 2 && len(pending) > 0; width++ {
		short := make(map[string]string, len(pending))
		counts := make(map[string]int, len(pending))
		for _, item := range pending {
			value := wordClassAbbreviation(item.prefix, item.number, width)
			short[item.key] = value
			counts[item.grade+"\x00"+value]++
		}
		remaining := pending[:0]
		for _, item := range pending {
			if counts[item.grade+"\x00"+short[item.key]] == 1 {
				labels[item.key] = short[item.key]
				continue
			}
			remaining = append(remaining, item)
		}
		pending = remaining
	}
	for _, item := range pending {
		labels[item.key] = item.full
	}
	return labels
}

func wordClassLabel(class reporting.ReportClassIndicators, classes []reporting.ReportClassIndicators) string {
	for _, other := range classes {
		if other.ClassID != class.ClassID && other.Grade == class.Grade && other.ClassName == class.ClassName {
			parts := []string{}
			if class.FacultyName != "" {
				parts = append(parts, class.FacultyName)
			}
			if class.MajorName != "" {
				parts = append(parts, class.MajorName)
			}
			if len(parts) > 0 {
				return class.ClassName + "（" + strings.Join(parts, "·") + "）"
			}
		}
	}
	return class.ClassName
}

func classRecordCount(records []reporting.Record, code string, class reporting.ReportClassIndicators) int {
	count := 0
	for _, record := range records {
		if record.TypeCode == code && recordInReportClass(record, class) {
			count++
		}
	}
	return count
}

func classDistinctStudentCount(records []reporting.Record, code string, class reporting.ReportClassIndicators) int {
	seen := make(map[string]struct{})
	for _, record := range records {
		if record.TypeCode != code || !recordInReportClass(record, class) {
			continue
		}
		identity := strings.TrimSpace(record.StudentNumber)
		if identity != "" {
			identity = "number:" + identity
		} else if name := strings.TrimSpace(record.StudentName); name != "" {
			identity = "name:" + name
		} else {
			continue
		}
		seen[identity] = struct{}{}
	}
	return len(seen)
}

func classExpectedStudentCount(content reporting.ReportVersionContent, class reporting.ReportClassIndicators) int {
	if class.ExpectedStudentCount > 0 {
		return class.ExpectedStudentCount
	}
	if class.AttendanceRate != nil && class.AttendanceRate.ExpectedStudentCount > 0 {
		return class.AttendanceRate.ExpectedStudentCount
	}
	if content.Indicators != nil {
		key := classOutputKey(class.ClassID, class.Grade, class.ClassName)
		for _, item := range content.Indicators.Inputs.Classes {
			if classOutputKey(item.ClassID, item.Grade, item.ClassName) == key && item.ExpectedStudentCount > 0 {
				return item.ExpectedStudentCount
			}
		}
	}
	if class.MorningAttendance != nil && class.MorningAttendance.PlannedDayCount > 0 && class.MorningAttendance.ExpectedPersonTimes > 0 {
		return class.MorningAttendance.ExpectedPersonTimes / class.MorningAttendance.PlannedDayCount
	}
	return class.ExpectedStudentCount
}

func morningWordLines(content reporting.ReportVersionContent, records []reporting.Record, teachers map[string]string) [][]string {
	classes := reportWordClasses(content, records, "MORNING_ATTENDANCE")
	labels := wordShortClassLabels(classes)
	metricsAvailable := content.Indicators != nil && !outputSourceUnsubmitted(content, "MORNING_ATTENDANCE")
	lines := make([][]string, 0, len(classes))
	for _, class := range classes {
		key := classOutputKey(class.ClassID, class.Grade, class.ClassName)
		names := classRecordNames(records, "MORNING_ATTENDANCE", class)
		absence := ""
		if names == "" {
			absence = "0"
		}
		values := []string{class.Grade, labels[key], "", names, teachers[key], absence, ""}
		if metricsAvailable && class.MorningAttendance != nil {
			metric := class.MorningAttendance
			expected := classExpectedStudentCount(content, class)
			absentStudents := classDistinctStudentCount(records, "MORNING_ATTENDANCE", class)
			attended := expected - absentStudents
			if attended < 0 {
				attended = 0
			}
			values[2] = fmt.Sprintf("%d/%d", expected, attended)
			values[5] = fmt.Sprint(metric.AbsencePersonTimes)
			if metric.Rate != nil {
				values[6] = rate(metric.Rate)
			} else if metric.ExpectedPersonTimes > 0 {
				values[6] = fmt.Sprintf("%.2f%%", float64(metric.AttendedPersonTimes)*100/float64(metric.ExpectedPersonTimes))
			} else {
				values[6] = "不可计算"
			}
		}
		lines = append(lines, values)
	}
	return lines
}

func unattendedWordLines(content reporting.ReportVersionContent, records []reporting.Record, teachers map[string]string) [][]string {
	classes := reportWordClasses(content, records, "UNATTENDED_CLASSROOM")
	labels := wordShortClassLabels(classes)
	metricsAvailable := content.Indicators != nil && !outputSourceUnsubmitted(content, "UNATTENDED_CLASSROOM")
	lines := make([][]string, 0, len(classes))
	for _, class := range classes {
		key := classOutputKey(class.ClassID, class.Grade, class.ClassName)
		count := classRecordCount(records, "UNATTENDED_CLASSROOM", class)
		if metricsAvailable && class.UnattendedClassroom != nil {
			count = class.UnattendedClassroom.RawRecordCount
		}
		names, countText := classRecordNames(records, "UNATTENDED_CLASSROOM", class), fmt.Sprint(count)
		values := []string{class.Grade, labels[key], "", names, classRecordCourses(records, "UNATTENDED_CLASSROOM", class), teachers[key], countText, ""}
		if metricsAvailable && (class.UnattendedClassroom != nil || classExpectedStudentCount(content, class) > 0) {
			expected := classExpectedStudentCount(content, class)
			violatingStudents := classDistinctStudentCount(records, "UNATTENDED_CLASSROOM", class)
			if violatingStudents == 0 && class.UnattendedClassroom != nil && class.UnattendedClassroom.ViolatingStudentCount > 0 {
				violatingStudents = class.UnattendedClassroom.ViolatingStudentCount
			}
			attended := expected - violatingStudents
			if attended < 0 {
				attended = 0
			}
			values[2] = fmt.Sprintf("%d/%d", expected, attended)
			if expected > 0 {
				values[7] = fmt.Sprintf("%.2f%%", float64(attended)*100/float64(expected))
			} else {
				values[7] = "不可计算"
			}
		}
		lines = append(lines, values)
	}
	return lines
}

func eveningWordLines(content reporting.ReportVersionContent, records []reporting.Record, teachers map[string]string) [][]string {
	classes := reportWordClasses(content, records, "EVENING_SELF_STUDY")
	labels := wordShortClassLabels(classes)
	metricsAvailable := content.Indicators != nil && !outputSourceUnsubmitted(content, "EVENING_SELF_STUDY")
	lines := make([][]string, 0, len(classes))
	for _, class := range classes {
		key := classOutputKey(class.ClassID, class.Grade, class.ClassName)
		count := classRecordCount(records, "EVENING_SELF_STUDY", class)
		if metricsAvailable && class.EveningSelfStudy != nil {
			count = class.EveningSelfStudy.RawRecordCount
		}
		names, countText := classRecordNames(records, "EVENING_SELF_STUDY", class), fmt.Sprint(count)
		values := []string{class.Grade, labels[key], "", names, teachers[key], countText, ""}
		if metricsAvailable && (class.EveningSelfStudy != nil || classExpectedStudentCount(content, class) > 0) {
			expected := classExpectedStudentCount(content, class)
			absentStudents := classDistinctStudentCount(records, "EVENING_SELF_STUDY", class)
			attended := expected - absentStudents
			if attended < 0 {
				attended = 0
			}
			values[2] = fmt.Sprintf("%d/%d", expected, attended)
			if expected > 0 {
				values[6] = fmt.Sprintf("%.2f%%", float64(attended)*100/float64(expected))
			} else {
				values[6] = "不可计算"
			}
		}
		lines = append(lines, values)
	}
	return lines
}

func classRecordCourses(records []reporting.Record, code string, class reporting.ReportClassIndicators) string {
	return classRecordValues(records, code, class, func(record reporting.Record) string { return record.CurrentCourseName })
}

func classRecordAbsenceHours(records []reporting.Record, code string, class reporting.ReportClassIndicators) string {
	var total float64
	found := false
	for _, record := range records {
		if record.TypeCode == code && recordInReportClass(record, class) && record.Details.AbsenceHours != nil {
			total += *record.Details.AbsenceHours
			found = true
		}
	}
	if !found {
		return ""
	}
	return fmt.Sprintf("%g", total)
}
func safeCell(value string) string {
	if value != "" && strings.ContainsRune("=+-@", rune(value[0])) {
		return "'" + value
	}
	return value
}

func chosenTypes(codes []string) ([]reportType, error) {
	catalog := recordColumns()
	lookup := make(map[string]reportType, len(catalog))
	for _, item := range catalog {
		lookup[item.code] = item
	}
	if len(codes) == 0 || len(codes) > len(catalog) {
		return nil, ErrInvalidSelection
	}
	seen := make(map[string]bool, len(codes))
	result := make([]reportType, 0, len(codes))
	for _, code := range codes {
		item, ok := lookup[code]
		if !ok || seen[code] {
			return nil, ErrInvalidSelection
		}
		seen[code] = true
		result = append(result, item)
	}
	return result, nil
}

// outputTypeLayout exposes the attachment title and primary columns used by
// the DOCX renderer; dormitory subtable headings are in wordOutputSections.
func outputTypeLayout(code string) (string, []string) {
	for _, item := range recordColumns() {
		if item.code != code {
			continue
		}
		if code == "ATTENDANCE_RATE" {
			return item.title, []string{"年级", "班级", "应到/实到", "缺课同学", "课程", "班主任", "缺课总课时", "到课率"}
		}
		if code == "MORNING_ATTENDANCE" {
			return item.title, []string{"年级", "班级", "应到/实到", "缺到人员", "班主任", "缺勤总次数", "出勤率"}
		}
		if code == "UNATTENDED_CLASSROOM" {
			return item.title, []string{"年级", "班级", "应到/实到", "违纪学生", "课程", "班主任", "违规次数", "到课率"}
		}
		if code == "EVENING_SELF_STUDY" {
			return item.title, []string{"年级", "班级", "应到/实到", "缺勤学生", "班主任", "缺勤次数", "出勤率"}
		}
		headings := make([]string, 0, len(item.columns))
		for _, column := range wordRecordColumns(item, nil) {
			headings = append(headings, column.title)
		}
		return item.title, headings
	}
	return "", nil
}

func wordOutputSections(code string, columns []string) []OutputSection {
	if code != "DORMITORY_HYGIENE" {
		return nil
	}
	excellent := []string{"寝室号", "所在班级", "责任人", "班主任"}
	return []OutputSection{
		{Title: "优秀寝室", Columns: append(append([]string{}, excellent...), excellent...)},
		{Title: "不合格寝室", Columns: columns},
		{Title: "其他宿舍检查记录", Columns: columns},
	}
}

func excelTypeColumns(code string) []string {
	for _, item := range recordColumns() {
		if item.code == code {
			columns := make([]string, 0, len(item.columns))
			for _, column := range item.columns {
				columns = append(columns, column.title)
			}
			return columns
		}
	}
	return nil
}

// The frozen version distinguishes an unsubmitted required source from a
// confirmed empty one. Only cells the week actually required are listed in
// IncompleteCells: a department that may enter the type but carried no
// obligation keeps an empty cell without turning the whole attachment into
// "source unfinished", which used to blank every class's numbers.
func outputSourceUnsubmitted(content reporting.ReportVersionContent, code string) bool {
	if len(content.IncompleteCells) == 0 {
		return false
	}
	typeCodes := make(map[string]string, len(content.Rows))
	for _, row := range content.Rows {
		if row.InspectionTypeID != "" && row.InspectionTypeCode != "" {
			typeCodes[row.InspectionTypeID] = row.InspectionTypeCode
		}
	}
	for _, cell := range content.IncompleteCells {
		if typeCodes[cell.InspectionTypeID] == code {
			return true
		}
	}
	return false
}

func emptyOutputText(content reporting.ReportVersionContent, code string) string {
	if outputSourceUnsubmitted(content, code) {
		// No data at all: say so plainly instead of naming an internal state.
		return "暂无已确认数据"
	}
	return "本周无已确认违纪记录"
}

func emptyWordOutputText(content reporting.ReportVersionContent, code string) string {
	if outputSourceUnsubmitted(content, code) {
		return emptyOutputText(content, code)
	}
	if code == "DORMITORY_HYGIENE" || code == "PUBLIC_DORMITORY_HYGIENE" {
		return "本周无优秀或不合格记录"
	}
	return emptyOutputText(content, code)
}

// RenderExcel creates only the selected inspection sheets from immutable records.
func RenderExcel(content reporting.ReportVersionContent, records []reporting.Record, codes []string) ([]byte, error) {
	types, err := chosenTypes(codes)
	if err != nil {
		return nil, err
	}
	if order := versionClassOrder(content); order != nil {
		records = append([]reporting.Record(nil), records...)
		sort.SliceStable(records, func(i, j int) bool {
			return recordRosterPosition(records[i], order) < recordRosterPosition(records[j], order)
		})
	}
	book := excelize.NewFile()
	defer book.Close()
	first := book.GetSheetName(0)
	titleStyle, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "宋体", Size: 18, Bold: true}, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"}})
	if err != nil {
		return nil, err
	}
	headerStyle, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "宋体", Size: 12, Bold: true}, Border: []excelize.Border{{Type: "bottom", Color: "000000", Style: 1}, {Type: "top", Color: "000000", Style: 1}, {Type: "left", Color: "000000", Style: 1}, {Type: "right", Color: "000000", Style: 1}}, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}})
	if err != nil {
		return nil, err
	}
	bodyStyle, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "宋体", Size: 12}, NumFmt: 49, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}})
	if err != nil {
		return nil, err
	}
	morningBodyStyle, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "宋体", Size: 11}, NumFmt: 49, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}})
	if err != nil {
		return nil, err
	}
	for index, item := range types {
		name := item.title
		if index == 0 {
			if err := book.SetSheetName(first, name); err != nil {
				return nil, err
			}
		} else {
			if _, err := book.NewSheet(name); err != nil {
				return nil, err
			}
		}
		last, err := excelize.ColumnNumberToName(len(item.columns))
		if err != nil {
			return nil, err
		}
		if err := book.MergeCell(name, "A1", last+"1"); err != nil {
			return nil, err
		}
		if err := book.SetCellStr(name, "A1", fmt.Sprintf("%s 第%d周 %s", content.Period.SemesterName, content.Period.WeekNo, item.title)); err != nil {
			return nil, err
		}
		if err := book.SetCellStyle(name, "A1", last+"1", titleStyle); err != nil {
			return nil, err
		}
		if err := book.SetRowHeight(name, 1, 30); err != nil {
			return nil, err
		}
		for column, definition := range item.columns {
			letter, _ := excelize.ColumnNumberToName(column + 1)
			if err := book.SetCellStr(name, letter+"2", definition.title); err != nil {
				return nil, err
			}
			if err := book.SetColWidth(name, letter, letter, 22); err != nil {
				return nil, err
			}
		}
		if err := book.SetCellStyle(name, "A2", last+"2", headerStyle); err != nil {
			return nil, err
		}
		rowNo := 3
		for _, record := range records {
			if record.TypeCode != item.code {
				continue
			}
			for column, definition := range item.columns {
				cell, _ := excelize.CoordinatesToCellName(column+1, rowNo)
				if err := book.SetCellStr(name, cell, safeCell(definition.value(record))); err != nil {
					return nil, err
				}
			}
			rowNo++
		}
		if rowNo == 3 {
			if err := book.SetCellStr(name, "A3", emptyOutputText(content, item.code)); err != nil {
				return nil, err
			}
			rowNo++
		}
		itemBodyStyle := bodyStyle
		if item.code == "MORNING_ATTENDANCE" {
			itemBodyStyle = morningBodyStyle
		}
		if err := book.SetCellStyle(name, "A3", fmt.Sprintf("%s%d", last, rowNo-1), itemBodyStyle); err != nil {
			return nil, err
		}
		if err := book.SetPanes(name, &excelize.Panes{Freeze: true, YSplit: 2, TopLeftCell: "A3", ActivePane: "bottomLeft"}); err != nil {
			return nil, err
		}
	}
	book.SetActiveSheet(0)
	var buffer bytes.Buffer
	if err := book.Write(&buffer); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func xmlText(value string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}
func paragraph(value string) string {
	return `<w:p><w:pPr><w:jc w:val="center"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="SimSun" w:eastAsia="宋体"/><w:sz w:val="28"/></w:rPr><w:t xml:space="preserve">` + xmlText(value) + `</w:t></w:r></w:p>`
}
func cell(value string, width int, merge string, header bool, hygiene bool) string {
	property := `<w:vAlign w:val="center"/>`
	if merge != "" {
		property += `<w:vMerge w:val="` + merge + `"/>`
	}
	font := "仿宋"
	if hygiene {
		font = "仿宋_GB2312"
	}
	size, bold := "24", ""
	if header {
		size, bold = "30", `<w:b/>`
	}
	return fmt.Sprintf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>%s</w:tcPr><w:p><w:pPr><w:jc w:val="center"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="FangSong" w:eastAsia="%s"/><w:sz w:val="%s"/>%s</w:rPr><w:t xml:space="preserve">`, width, property, font, size, bold) + xmlText(value) + `</w:t></w:r></w:p></w:tc>`
}
func row(values []string, widths []int, gradeMerge string, header bool, hygiene bool, minimumHeight int) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<w:tr><w:trPr><w:trHeight w:val="%d" w:hRule="atLeast"/>`, minimumHeight))
	if header {
		b.WriteString(`<w:tblHeader/>`)
	}
	if estimatedRowHeight(values, widths) <= 6500 {
		b.WriteString(`<w:cantSplit/>`)
	}
	b.WriteString(`</w:trPr>`)
	for index, value := range values {
		merge := ""
		if index == 0 {
			merge = gradeMerge
			if gradeMerge == "continue" {
				value = ""
			}
		}
		b.WriteString(cell(value, widths[index], merge, header, hygiene))
	}
	b.WriteString(`</w:tr>`)
	return b.String()
}

func sortedWordRecords(content reporting.ReportVersionContent, records []reporting.Record, code string) []reporting.Record {
	selected := make([]reporting.Record, 0)
	for _, record := range records {
		if record.TypeCode == code {
			if (code == "DORMITORY_HYGIENE" || code == "PUBLIC_DORMITORY_HYGIENE") && record.Details.Result == inspection.HygieneQualified {
				continue
			}
			selected = append(selected, record)
		}
	}
	order := versionClassOrder(content)
	sort.SliceStable(selected, func(i, j int) bool {
		left, right := selected[i], selected[j]
		if code == "PUBLIC_DORMITORY_HYGIENE" {
			resultOrder := func(result string) int {
				switch result {
				case inspection.HygieneExcellent:
					return 0
				case inspection.HygieneUnqualified:
					return 1
				default:
					return 2
				}
			}
			if resultOrder(left.Details.Result) != resultOrder(right.Details.Result) {
				return resultOrder(left.Details.Result) < resultOrder(right.Details.Result)
			}
		}
		if l, r := recordRosterPosition(left, order), recordRosterPosition(right, order); l != r {
			return l < r
		}
		for index, value := range []string{left.Grade, left.ClassName, left.Details.Date, left.CurrentDormitoryName, left.StudentNumber, left.ID} {
			other := []string{right.Grade, right.ClassName, right.Details.Date, right.CurrentDormitoryName, right.StudentNumber, right.ID}[index]
			if value != other {
				return value < other
			}
		}
		return false
	})
	return selected
}

func wordRecordLines(records []reporting.Record, columns []column) [][]string {
	lines := make([][]string, 0, len(records))
	for _, record := range records {
		values := make([]string, 0, len(columns))
		for _, definition := range columns {
			if definition.value == nil {
				values = append(values, "")
			} else {
				values = append(values, definition.value(record))
			}
		}
		lines = append(lines, values)
	}
	return lines
}

const wordPageBreakXML = `<w:p><w:r><w:br w:type="page"/></w:r></w:p>`

func spacedBannerTitle(title string) string {
	runes := []rune(strings.TrimSpace(title))
	if len(runes) <= 1 {
		return string(runes)
	}
	parts := make([]string, len(runes))
	for i, r := range runes {
		parts[i] = string(r)
	}
	return strings.Join(parts, " ")
}

func bannerHeaderRow(title string, colSpan, totalWidth int) string {
	return fmt.Sprintf(
		`<w:tr><w:trPr><w:trHeight w:val="620" w:hRule="atLeast"/><w:tblHeader/><w:cantSplit/></w:trPr>`+
			`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:gridSpan w:val="%d"/><w:vAlign w:val="center"/></w:tcPr>`+
			`<w:p><w:pPr><w:jc w:val="center"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="STXinwei" w:eastAsia="华文新魏"/><w:sz w:val="38"/></w:rPr>`+
			`<w:t xml:space="preserve">%s</w:t></w:r></w:p></w:tc></w:tr>`,
		totalWidth, colSpan, xmlText(spacedBannerTitle(title)),
	)
}

func renderWordTablePages(document *strings.Builder, title, code string, columns []column, lines [][]string, grouped bool, layout wordLayout) {
	renderWordTable(document, "", code, columns, lines, grouped, layout)
}

func renderWordTable(document *strings.Builder, bannerTitle, code string, columns []column, lines [][]string, grouped bool, layout wordLayout) {
	widths := wordColumnWidths(columns, grouped && wordClassCellsShort(lines, columns))
	tableWidth := layout.width
	if tableWidth <= 0 {
		tableWidth = 15000
	}
	if tableWidth != 15000 {
		remaining := tableWidth
		for i, w := range widths {
			widths[i] = w * tableWidth / 15000
			remaining -= widths[i]
		}
		widths[len(widths)-1] += remaining
	}
	rowHeights := wordNaturalRowHeights(lines, widths, columns)
	var grid strings.Builder
	for _, width := range widths {
		grid.WriteString(fmt.Sprintf(`<w:gridCol w:w="%d"/>`, width))
	}
	document.WriteString(fmt.Sprintf(`<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/><w:tblLayout w:type="fixed"/><w:tblBorders><w:top w:val="single"/><w:left w:val="single"/><w:bottom w:val="single"/><w:right w:val="single"/><w:insideH w:val="single"/><w:insideV w:val="single"/></w:tblBorders></w:tblPr><w:tblGrid>%s</w:tblGrid>`, tableWidth, grid.String()))
	if strings.TrimSpace(bannerTitle) != "" {
		document.WriteString(bannerHeaderRow(bannerTitle, len(columns), tableWidth))
	}
	headings := make([]string, 0, len(columns))
	for _, item := range columns {
		headings = append(headings, item.title)
	}
	hygiene := code == "DORMITORY_HYGIENE" || code == "PUBLIC_DORMITORY_HYGIENE" || code == "CLASSROOM_HYGIENE"
	document.WriteString(row(headings, widths, "", true, hygiene, 600))
	for index, line := range lines {
		values := append([]string(nil), line...)
		if len(values) > 0 && !strings.HasPrefix(values[0], "本周无") && !strings.HasPrefix(values[0], "暂无已确认数据") {
			for columnIndex, definition := range columns {
				if values[columnIndex] == "" && (definition.title == "缺课同学" || definition.title == "课程" || definition.title == "缺到人员" || definition.title == "违纪学生" || definition.title == "缺勤学生") {
					values[columnIndex] = "无"
				}
			}
		}
		gradeMerge := ""
		if grouped && values[1] != "" {
			gradeMerge = "restart"
			if index > 0 && lines[index-1][0] == line[0] {
				gradeMerge = "continue"
			}
		}
		document.WriteString(row(values, widths, gradeMerge, false, hygiene, rowHeights[index]))
	}
	document.WriteString(`</w:tbl>`)
}

func dormitoryWordTables(document *strings.Builder, content reporting.ReportVersionContent, records []reporting.Record, item reportType, teachers map[string]string, layout wordLayout) {
	if layout.width <= 0 {
		layout.width = 15000
	}
	field := func(title string, value func(reporting.Record) string) column { return column{title, value} }
	excellentColumns := []column{
		field("寝室号", func(r reporting.Record) string { return r.CurrentDormitoryName }),
		field("所在班级", responsibleClassNames),
		field("责任人", func(r reporting.Record) string { return wordStudentReferences(r.ResponsibleStudents) }),
		field("班主任", func(r reporting.Record) string { return teachers[classOutputKey(r.ClassID, r.Grade, r.ClassName)] }),
	}
	pairedExcellentColumns := append(append([]column{}, excellentColumns...), excellentColumns...)
	groups := []struct {
		result, title string
		columns       []column
	}{
		{inspection.HygieneExcellent, "优秀寝室", pairedExcellentColumns},
		{inspection.HygieneUnqualified, "不合格寝室", wordRecordColumns(item, teachers)},
	}
	selected := sortedWordRecords(content, records, item.code)
	written := false
	for _, group := range groups {
		var members []reporting.Record
		for _, record := range selected {
			if record.Details.Result == group.result {
				members = append(members, record)
			}
		}
		if len(members) == 0 {
			continue
		}
		if written {
			document.WriteString(wordPageBreakXML)
		}
		lines := wordRecordLines(members, group.columns)
		if group.result == inspection.HygieneExcellent {
			lines = nil
			for index := 0; index < len(members); index += 2 {
				line := make([]string, len(pairedExcellentColumns))
				for offset := 0; offset < 2 && index+offset < len(members); offset++ {
					for columnIndex, column := range excellentColumns {
						line[offset*len(excellentColumns)+columnIndex] = column.value(members[index+offset])
					}
				}
				lines = append(lines, line)
			}
		}
		renderWordTable(document, group.title, item.code, group.columns, lines, false, layout)
		written = true
	}
	var other []reporting.Record
	for _, record := range selected {
		if record.Details.Result != inspection.HygieneUnqualified && record.Details.Result != inspection.HygieneExcellent && record.Details.Result != inspection.HygieneQualified {
			other = append(other, record)
		}
	}
	if len(other) > 0 {
		if written {
			document.WriteString(wordPageBreakXML)
		}
		columns := wordRecordColumns(item, teachers)
		renderWordTable(document, "其他宿舍检查记录", item.code, columns, wordRecordLines(other, columns), false, layout)
		written = true
	}
	if !written {
		columns := wordRecordColumns(item, teachers)
		empty := make([]string, len(columns))
		empty[0] = emptyWordOutputText(content, item.code)
		renderWordTable(document, "", item.code, columns, [][]string{empty}, false, layout)
	}
}

func writeReportTable(document *strings.Builder, content reporting.ReportVersionContent, records []reporting.Record, item reportType, teachers map[string]string, wordTitle string, layout wordLayout) {
	columns := wordRecordColumns(item, teachers)
	var lines [][]string
	grouped := false
	if item.code == "ATTENDANCE_RATE" {
		columns = []column{{title: "年级"}, {title: "班级"}, {title: "应到/实到"}, {title: "缺课同学"}, {title: "课程"}, {title: "班主任"}, {title: "缺课总课时"}, {title: "到课率"}}
		lines = attendanceWordLines(content, records, teachers)
		grouped = true
	} else if item.code == "MORNING_ATTENDANCE" {
		columns = []column{{title: "年级"}, {title: "班级"}, {title: "应到/实到"}, {title: "缺到人员"}, {title: "班主任"}, {title: "缺勤总次数"}, {title: "出勤率"}}
		lines = morningWordLines(content, records, teachers)
		grouped = true
	} else if item.code == "UNATTENDED_CLASSROOM" {
		columns = []column{{title: "年级"}, {title: "班级"}, {title: "应到/实到"}, {title: "违纪学生"}, {title: "课程"}, {title: "班主任"}, {title: "违规次数"}, {title: "到课率"}}
		lines = unattendedWordLines(content, records, teachers)
		grouped = true
	} else if item.code == "EVENING_SELF_STUDY" {
		columns = []column{{title: "年级"}, {title: "班级"}, {title: "应到/实到"}, {title: "缺勤学生"}, {title: "班主任"}, {title: "缺勤次数"}, {title: "出勤率"}}
		lines = eveningWordLines(content, records, teachers)
		grouped = true
	} else {
		lines = wordRecordLines(sortedWordRecords(content, records, item.code), columns)
	}
	if len(lines) == 0 {
		empty := make([]string, len(columns))
		empty[0] = emptyWordOutputText(content, item.code)
		lines = append(lines, empty)
	}
	renderWordTablePages(document, wordTitle, item.code, columns, lines, grouped, layout)
}

// RenderWord builds a standard DOCX with a portrait introduction and landscape inspection pages.
func RenderWord(content reporting.ReportVersionContent, records []reporting.Record, codes []string, introduction string, combined bool) ([]byte, error) {
	return RenderWordDocument(content, records, codes, legacyIntroduction(introduction), combined)
}

// RenderWordDocument maps only validated cover formatting to OOXML. The report
// snapshot remains authoritative; this function does not mutate report data.
func RenderWordDocument(content reporting.ReportVersionContent, records []reporting.Record, codes []string, introduction json.RawMessage, combined bool) ([]byte, error) {
	types, err := chosenTypes(codes)
	if err != nil {
		return nil, err
	}
	var cover IntroductionDocument
	if combined {
		cover, err = decodeIntroduction(introduction)
		if err != nil {
			return nil, err
		}
	}
	var document strings.Builder
	document.WriteString(wordDocumentStart)
	if combined && cover.SchemaVersion == 2 {
		if err := renderTemplateBody(&document, cover, content, records, types); err != nil {
			return nil, err
		}
	} else {
		if combined {
			hasStyledTitle := false
			for _, paragraph := range cover.Content {
				if paragraph.Attrs.Style == "title" || paragraph.Attrs.Style == "subtitle" {
					hasStyledTitle = true
					break
				}
			}
			if !hasStyledTitle {
				title := cover.TitleTemplate
				if title == "" {
					title = "{semesterName} 第{weekNo}周日常管理通报"
				}
				title = strings.NewReplacer("{semesterName}", content.Period.SemesterName, "{weekNoChinese}", chineseNumber(content.Period.WeekNo), "{weekNo}", fmt.Sprint(content.Period.WeekNo)).Replace(title)
				document.WriteString(coverTitle(title))
			}
			for index := range cover.Content {
				for run := range cover.Content[index].Content {
					value := cover.Content[index].Content[run].Text
					cover.Content[index].Content[run].Text = strings.NewReplacer("{semesterName}", content.Period.SemesterName, "{weekNoChinese}", chineseNumber(content.Period.WeekNo), "{weekNo}", fmt.Sprint(content.Period.WeekNo)).Replace(value)
				}
			}
			position := len(cover.Content)
			if cover.AttachmentPosition != nil {
				position = *cover.AttachmentPosition
			}
			document.WriteString(renderIntroduction(IntroductionDocument{Content: cover.Content[:position]}))
			if !cover.ManualAttachmentList {
				document.WriteString(coverAttachmentList(types))
			}
			document.WriteString(renderIntroduction(IntroductionDocument{Content: cover.Content[position:]}))
			document.WriteString(`<w:p><w:pPr><w:sectPr><w:type w:val="nextPage"/><w:headerReference w:type="default" r:id="rId4"/><w:footerReference w:type="default" r:id="rId3"/><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:bottom="1440" w:left="1080" w:right="1080"/>` + wordPageNumberFormat(cover) + `</w:sectPr></w:pPr></w:p>`)
		}
		teachers := headTeacherNames(content)
		// The attachments live in the landscape section declared below.
		layout := wordPageLayout("landscape", PageMargins{Top: 900, Bottom: 900, Left: 900, Right: 900})
		layout.width, layout.titled = 15000, true
		for typeIndex, item := range types {
			if typeIndex > 0 {
				document.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
			}
			wordTitle := wordAttachmentTitle(item.code, content.Period.WeekNo)
			document.WriteString(attachmentTitle(wordTitle, item.code))
			if item.code == "DORMITORY_HYGIENE" {
				dormitoryWordTables(&document, content, records, item, teachers, layout)
				continue
			}
			writeReportTable(&document, content, records, item, teachers, wordTitle, layout)
		}
		document.WriteString(`<w:sectPr><w:headerReference w:type="default" r:id="rId4"/><w:footerReference w:type="default" r:id="rId5"/><w:pgSz w:w="16838" w:h="11906" w:orient="landscape"/><w:pgMar w:top="900" w:bottom="900" w:left="900" w:right="900"/>` + wordPageNumberFormat(cover) + `</w:sectPr>`)
	}
	document.WriteString(`</w:body></w:document>`)
	return packageWordDocument(document.String(), cover, content.Period.SemesterName, content.Period.WeekNo)
}

const wordDocumentStart = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"><w:body>`

func packageWordDocument(xml string, cover IntroductionDocument, semester string, week int) ([]byte, error) {
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	withSeal := hasDisciplineSeal(cover)
	pngType := ""
	sealRel := ""
	if withSeal {
		pngType = `<Default Extension="png" ContentType="image/png"/>`
		sealRel = `<Relationship Id="` + sealImageRelID + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/seal.png"/>`
	}
	files := []struct {
		name  string
		value []byte
	}{
		{"[Content_Types].xml", []byte(`<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>` + pngType + `<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/><Override PartName="/word/settings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"/><Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/><Override PartName="/word/footer2.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/><Override PartName="/word/header1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"/></Types>`)},
		{"_rels/.rels", []byte(`<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`)},
		{"word/_rels/document.xml.rels", []byte(`<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/settings" Target="settings.xml"/><Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/><Relationship Id="rId4" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/header" Target="header1.xml"/><Relationship Id="rId5" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer2.xml"/>` + sealRel + `</Relationships>`)},
		{"word/styles.xml", []byte(wordStylesXML)},
		{"word/settings.xml", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:settings xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:updateFields w:val="true"/><w:compat><w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat></w:settings>`)},
		{"word/header1.xml", []byte(wordHeaderXML(cover.HeaderText))},
		{"word/footer1.xml", []byte(wordFooterDocumentXML(cover, semester, week, cover.textWidth("portrait")))},
		{"word/footer2.xml", []byte(wordFooterDocumentXML(cover, semester, week, cover.textWidth("landscape")))},
		{"word/document.xml", []byte(xml)},
	}
	if withSeal {
		files = append(files, struct {
			name  string
			value []byte
		}{"word/media/seal.png", disciplineSealPNG})
	}
	for _, file := range files {
		writer, err := archive.Create(file.name)
		if err != nil {
			return nil, err
		}
		if _, err := writer.Write(file.value); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}
func rate(value *float64) string {
	if value == nil {
		return "不可计算"
	}
	return fmt.Sprintf("%.2f%%", *value)
}
