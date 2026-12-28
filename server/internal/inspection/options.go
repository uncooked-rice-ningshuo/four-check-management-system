package inspection

import (
	"context"
	"strings"
	"unicode/utf8"
)

// EntryOptionQuery selects references within an explicit destination scope.
// RecordID enables draft editing options using the original record's ownership.
type EntryOptionQuery struct {
	SemesterID          string `form:"semesterId"`
	WeekID              string `form:"weekId"`
	InspectionTypeID    string `form:"inspectionTypeId"`
	DepartmentID        string `form:"departmentId"`
	RecordID            string `form:"recordId"`
	ClassID             string `form:"classId"`
	StudentID           string `form:"studentId"`
	DormitoryID         string `form:"dormitoryId"`
	DormitoryAreaID     string `form:"dormitoryAreaId"`
	DormitoryBuildingID string `form:"dormitoryBuildingId"`
	CourseID            string `form:"courseId"`
	ClassroomID         string `form:"classroomId"`
	Keyword             string `form:"keyword"`
	Kind                string `form:"kind"`
	Page                int    `form:"page"`
	PageSize            int    `form:"pageSize"`
}

// EntryOption includes display metadata for grouping authorized choices.
type EntryOption struct {
	// CurrentSemester marks authorized calendar matches independently of week coverage.
	CurrentSemester             bool   `json:"currentSemester,omitempty"`
	ID                          string `json:"id"`
	Label                       string `json:"label"`
	AttendancePenaltyMultiplier *int   `json:"attendancePenaltyMultiplier,omitempty"`
	// Grade is current class metadata, never an authorization input.
	Grade       string `json:"grade,omitempty"`
	FacultyName string `json:"facultyName,omitempty"`
	MajorName   string `json:"majorName,omitempty"`
	// ClassID lets entry derive the responsibility class from a chosen student.
	ClassID   string `json:"classId,omitempty"`
	ClassName string `json:"className,omitempty"`
}
type EntryOptionPage struct {
	Items    []EntryOption `json:"items"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize"`
}

type EntryOptionRepository interface {
	ListEntryOptions(context.Context, EntryOptionQuery, MutationAccess) (EntryOptionPage, error)
}

// EntryOptionService keeps entry references separate from administrative master-data access.
type EntryOptionService struct {
	records    *RecordService
	repository EntryOptionRepository
}

func NewEntryOptionService(r EntryOptionRepository, p manualPermissions) *EntryOptionService {
	return &EntryOptionService{records: NewRecordService(nil, p), repository: r}
}

func (s *EntryOptionService) EntryOptions(ctx context.Context, actor ManualActor, q EntryOptionQuery) (EntryOptionPage, error) {
	q.Keyword = strings.TrimSpace(q.Keyword)
	if utf8.RuneCountInString(q.Keyword) > 128 || (q.Keyword != "" && q.Kind != "courses" && !(actor.MobileOnly && q.Kind == "students")) {
		return EntryOptionPage{}, ErrInspectionRequest
	}
	if actor.IsMember {
		departmentID, err := ResolveEntryDepartment(actor, q.DepartmentID)
		if err != nil {
			return EntryOptionPage{}, err
		}
		q.DepartmentID = departmentID
	}
	input := InspectionInput{SemesterID: q.SemesterID, WeekID: q.WeekID, InspectionTypeID: q.InspectionTypeID, DepartmentID: q.DepartmentID}
	if normalizeInspectionInput(&input) != nil {
		return EntryOptionPage{}, ErrInspectionRequest
	}
	q.SemesterID, q.WeekID, q.InspectionTypeID, q.DepartmentID = input.SemesterID, input.WeekID, input.InspectionTypeID, input.DepartmentID
	for _, id := range []*string{&q.ClassID, &q.CourseID, &q.StudentID, &q.DormitoryID, &q.DormitoryAreaID, &q.DormitoryBuildingID, &q.ClassroomID, &q.RecordID} {
		if *id != "" {
			v, ok := canonicalDetailID(*id)
			if !ok {
				return EntryOptionPage{}, ErrInspectionRequest
			}
			*id = v
		}
	}
	switch q.Kind {
	case "classes":
	case "students":
		// Room-first entry lists a dormitory's members before a class exists;
		// either a class or a dormitory must scope the candidates.
		if q.ClassID == "" && q.DormitoryID == "" {
			return EntryOptionPage{}, ErrInspectionRequest
		}
	case "courses", "classrooms":
	case "dormitories":
		if q.ClassID == "" || q.StudentID == "" {
			return EntryOptionPage{}, ErrInspectionRequest
		}
	case "dormitory-objects":
		// The room catalog does not depend on a responsibility class: entry
		// selects the room first and derives the class from its student.
		if q.StudentID != "" || q.CourseID != "" || q.ClassroomID != "" {
			return EntryOptionPage{}, ErrInspectionRequest
		}
	case "dormitory-areas":
		if q.DormitoryID != "" || q.DormitoryBuildingID != "" || q.StudentID != "" {
			return EntryOptionPage{}, ErrInspectionRequest
		}
	case "dormitory-buildings":
		// Buildings are always scoped to a selected area.
		if q.DormitoryAreaID == "" || q.DormitoryID != "" || q.StudentID != "" {
			return EntryOptionPage{}, ErrInspectionRequest
		}
	case "classroom-objects":
		if q.ClassID == "" || q.StudentID != "" || q.CourseID != "" || q.ClassroomID != "" {
			return EntryOptionPage{}, ErrInspectionRequest
		}
	case "responsible-dormitories":
		if q.StudentID != "" || q.CourseID != "" || q.ClassroomID != "" {
			return EntryOptionPage{}, ErrInspectionRequest
		}
	case "situation-snippets":
		if q.StudentID != "" || q.CourseID != "" || q.ClassroomID != "" {
			return EntryOptionPage{}, ErrInspectionRequest
		}
	default:
		return EntryOptionPage{}, ErrInspectionRequest
	}
	if q.Page < 0 || q.PageSize < 0 || q.PageSize > 200 || (q.Kind == "courses" && q.PageSize > 50) || q.Page > 1000000 {
		return EntryOptionPage{}, ErrInspectionRequest
	}
	if q.Page == 0 {
		q.Page = 1
	}
	if q.PageSize == 0 {
		q.PageSize = 20
	}
	a, err := s.records.access(ctx, actor)
	if err != nil {
		return EntryOptionPage{}, err
	}
	return s.repository.ListEntryOptions(ctx, q, a)
}
