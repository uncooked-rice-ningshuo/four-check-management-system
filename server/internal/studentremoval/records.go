package studentremoval

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"four-check-management-system/server/internal/storage"
)

// Record is a student-safe projection of a published responsibility item.
type Record struct {
	CurrentSemester      bool         `json:"currentSemester"`
	ID                   string       `json:"id"`
	PublicationVersionID string       `json:"publicationVersionId"`
	SemesterID           string       `json:"semesterId"`
	SemesterName         string       `json:"semesterName"`
	WeekID               string       `json:"weekId"`
	WeekName             string       `json:"weekName"`
	InspectionTypeCode   string       `json:"inspectionTypeCode"`
	InspectionTypeName   string       `json:"inspectionTypeName"`
	OccurredAt           string       `json:"occurredAt"`
	ClassName            string       `json:"className"`
	CourseName           string       `json:"courseName,omitempty"`
	Periods              []int        `json:"periods"`
	Classroom            string       `json:"classroom,omitempty"`
	Dormitory            string       `json:"dormitory,omitempty"`
	EffectiveAmount      *float64     `json:"effectiveAmount,omitempty"`
	AmountUnit           string       `json:"amountUnit,omitempty"`
	OriginalHours        *float64     `json:"originalHours,omitempty"`
	CanApply             bool         `json:"canApply"`
	Application          *Application `json:"application,omitempty"`
}
type Attachment struct {
	ID string `json:"id"`
}
type Application struct {
	ApprovedPeriods []int        `json:"approvedPeriods"`
	OriginalPeriods []int        `json:"originalPeriods"`
	ExpiredProof    bool         `json:"expiredProof"`
	ID              string       `json:"id"`
	Version         int          `json:"version"`
	Status          string       `json:"status"`
	Description     string       `json:"description"`
	Periods         []int        `json:"periods"`
	StudentMessage  string       `json:"studentMessage,omitempty"`
	SubmittedAt     string       `json:"submittedAt"`
	Attachments     []Attachment `json:"attachments"`
}

// CalendarTerm exposes enabled calendar choices independently of personal records.
type CalendarTerm struct {
	SemesterID      string `json:"semesterId"`
	SemesterName    string `json:"semesterName"`
	CurrentSemester bool   `json:"currentSemester"`
	Weeks           []int  `json:"weeks"`
}

type RecordPage struct {
	Calendar  []CalendarTerm `json:"calendar"`
	Items     []Record       `json:"items"`
	Total     int            `json:"total"`
	Page      int            `json:"page"`
	PageSize  int            `json:"pageSize"`
	Published bool           `json:"published"`
}
type RecordRepository interface {
	StudentRecords(context.Context, string, int, int, ...bool) (RecordPage, error)
}
type Service struct {
	repo    RecordRepository
	objects storage.ObjectStorage
}

func New(repo RecordRepository) *Service { return &Service{repo: repo} }
func (s *Service) Records(ctx context.Context, studentID string, page, size int, finalized bool) (RecordPage, error) {
	if studentID == "" || page < 1 || size < 1 || size > 100 {
		return RecordPage{}, ErrInvalidRequest
	}
	return s.repo.StudentRecords(ctx, studentID, page, size, finalized)
}

var periodPattern = regexp.MustCompile(`^(\d{1,2})(?:\s*[-–~至]\s*(\d{1,2}))?$`)

// ParsePeriods accepts only unambiguous numeric periods; malformed source data
// is never converted into an inferred entitlement.
func ParsePeriods(raw string) ([]int, error) {
	if strings.Contains(raw, "、") {
		var result []int
		for _, v := range strings.Split(raw, "、") {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 10 || len(result) > 0 && result[len(result)-1] >= n {
				return nil, errors.New("invalid period sequence")
			}
			result = append(result, n)
		}
		return result, nil
	}
	match := periodPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if match == nil {
		return nil, errors.New("unrecognized period")
	}
	start, _ := strconv.Atoi(match[1])
	end := start
	if match[2] != "" {
		end, _ = strconv.Atoi(match[2])
	}
	if start < 1 || end < start || end > 20 {
		return nil, errors.New("invalid period")
	}
	result := make([]int, 0, end-start+1)
	for n := start; n <= end; n++ {
		result = append(result, n)
	}
	return result, nil
}
