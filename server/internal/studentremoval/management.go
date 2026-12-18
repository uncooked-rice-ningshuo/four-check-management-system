package studentremoval

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/permission"
)

type ReviewItem struct {
	ID                 string       `json:"id"`
	StudentName        string       `json:"studentName"`
	StudentNumber      string       `json:"studentNumber"`
	ClassName          string       `json:"className"`
	InspectionTypeName string       `json:"inspectionTypeName"`
	InspectionTypeCode string       `json:"inspectionTypeCode"`
	OccurredAt         string       `json:"occurredAt"`
	CourseName         string       `json:"courseName,omitempty"`
	Periods            []int        `json:"periods"`
	RequestedPeriods   []int        `json:"requestedPeriods"`
	Attachments        []Attachment `json:"attachments"`
	Version            int          `json:"version"`
	SubmissionVersion  int          `json:"submissionVersion"`
	Description        string       `json:"description"`
	Status             string       `json:"status"`
	StudentMessage     string       `json:"studentMessage,omitempty"`
	Classroom          string       `json:"classroom,omitempty"`
	Dormitory          string       `json:"dormitory,omitempty"`
}

// ReviewClass is taken from the publication referenced by the submission.
type ReviewClass struct {
	ClassID   string `json:"classId"`
	ClassName string `json:"className"`
	Grade     string `json:"grade"`
	MajorName string `json:"majorName"`
}
type ReviewPage struct {
	Classes  []ReviewClass `json:"classes"`
	Items    []ReviewItem  `json:"items"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize"`
}
type DecisionInput struct {
	Version           int    `json:"version"`
	SubmissionVersion int    `json:"submissionVersion"`
	Reason            string `json:"reason"`
	StudentMessage    string `json:"studentMessage"`
	Periods           []int  `json:"periods"`
}
type PublishInput struct {
	VersionID  string `json:"versionId"`
	RowVersion int    `json:"rowVersion"`
}
type ReviewFilter struct {
	ClassIDs      []string `json:"classIds"`
	Grade         string   `json:"grade"`
	MajorName     string   `json:"majorName"`
	Keyword       string   `json:"keyword"`
	Status        string
	TypeCode      string `json:"type"`
	ClassID       string
	ApplicationID string
	Page          int
	PageSize      int
}

type ReportLocator struct {
	ID                 string    `json:"id"`
	SemesterID         string    `json:"semesterId"`
	WeekID             string    `json:"weekId"`
	SemesterName       string    `json:"semesterName"`
	WeekNo             int       `json:"weekNo"`
	Status             string    `json:"status"`
	VersionNo          int       `json:"versionNo"`
	RowVersion         int       `json:"rowVersion"`
	UpdatedAt          time.Time `json:"updatedAt"`
	PublishedVersionID string    `json:"publishedVersionId,omitempty"`
	VersionID          string    `json:"versionId"`
}
type ManagementRepository interface {
	ListRemovalWeeks(context.Context) ([]ReportLocator, error)
	ListRemovalApplications(context.Context, string, ReviewFilter) (ReviewPage, error)
	DecideRemovalApplication(context.Context, string, string, string, string, DecisionInput, audit.Metadata) error
	PublishReportVersion(context.Context, string, string, PublishInput, audit.Metadata) error
	FindStaffRemovalAttachment(context.Context, string, string, string, audit.Metadata) (string, string, error)
}
type ManagementService struct {
	repo        ManagementRepository
	permissions *permission.Service
	files       *Service
}

func NewManagement(repo ManagementRepository, permissions *permission.Service, files *Service) *ManagementService {
	return &ManagementService{repo: repo, permissions: permissions, files: files}
}
func (s *ManagementService) authorize(ctx context.Context, actor, action string) error {
	effective, err := s.permissions.Effective(ctx, actor)
	if err != nil {
		return err
	}
	if !permission.AllowsWholeScope(effective.Permissions, action, permission.Scope{}) {
		return ErrForbidden
	}
	return nil
}
func (s *ManagementService) List(ctx context.Context, actor, report string, filter ReviewFilter) (ReviewPage, error) {
	if filter.Page < 1 || filter.PageSize < 1 || filter.PageSize > 100 || len(filter.ClassIDs) > 500 || len(filter.Keyword) > 256 {
		return ReviewPage{}, ErrInvalidRequest
	}
	if err := s.authorize(ctx, actor, permission.ActionReportRemovalHandle); err != nil {
		return ReviewPage{}, err
	}
	return s.repo.ListRemovalApplications(ctx, report, filter)
}
func (s *ManagementService) Decide(ctx context.Context, actor, report, id, action string, in DecisionInput, meta audit.Metadata) error {
	if err := s.authorize(ctx, actor, permission.ActionReportRemovalHandle); err != nil {
		return err
	}
	in.Reason = strings.TrimSpace(in.Reason)
	in.StudentMessage = strings.TrimSpace(in.StudentMessage)
	if in.Version < 1 || in.SubmissionVersion < 1 || in.Reason == "" || len(in.Reason) > 4000 || (action != "approve" && action != "reject") || (action == "reject" && in.StudentMessage == "") || len(in.StudentMessage) > 4000 {
		return ErrInvalidRequest
	}
	return s.repo.DecideRemovalApplication(ctx, actor, report, id, action, in, meta)
}
func (s *ManagementService) Publish(ctx context.Context, actor, report string, in PublishInput, meta audit.Metadata) error {
	if err := s.authorize(ctx, actor, permission.ActionReportPublication); err != nil {
		return err
	}
	if in.VersionID == "" || in.RowVersion < 1 {
		return ErrInvalidRequest
	}
	return s.repo.PublishReportVersion(ctx, actor, report, in, meta)
}

func (s *ManagementService) ReadAttachment(ctx context.Context, actor, report, id string, meta audit.Metadata) (io.ReadCloser, string, error) {
	if err := s.authorize(ctx, actor, permission.ActionReportRemovalHandle); err != nil {
		return nil, "", err
	}
	if s.files == nil || s.files.objects == nil {
		return nil, "", errors.New("attachment service unavailable")
	}
	key, mime, err := s.repo.FindStaffRemovalAttachment(ctx, actor, report, id, meta)
	if err != nil {
		return nil, "", err
	}
	object, err := s.files.objects.Open(ctx, key)
	if err != nil {
		return nil, "", err
	}
	return object.Body, mime, nil
}

func (s *ManagementService) Weeks(ctx context.Context, actor string) ([]ReportLocator, error) {
	effective, err := s.permissions.Effective(ctx, actor)
	if err != nil {
		return nil, err
	}
	if !permission.AllowsWholeScope(effective.Permissions, permission.ActionReportRemovalHandle, permission.Scope{}) && !permission.AllowsWholeScope(effective.Permissions, permission.ActionReportPublication, permission.Scope{}) {
		return nil, ErrForbidden
	}
	return s.repo.ListRemovalWeeks(ctx)
}
