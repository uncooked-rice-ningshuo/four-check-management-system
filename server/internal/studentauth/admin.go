package studentauth

import (
	"context"
	"github.com/google/uuid"
	"strings"
	"time"
)

// AccountFilter bounds and filters the roster-backed account directory.
type AccountFilter struct {
	Page          int    `json:"page"`
	PageSize      int    `json:"pageSize"`
	Sort          string `json:"sort"`
	StudentNo     string `json:"studentNo"`
	Name          string `json:"name"`
	GradeID       string `json:"gradeId"`
	MajorID       string `json:"majorId"`
	ClassID       string `json:"classId"`
	AccountStatus string `json:"accountStatus"`
}

// AccountRow intentionally excludes credentials and detailed student records.
type AccountRow struct {
	StudentID             string     `json:"studentId"`
	StudentNo             string     `json:"studentNo"`
	Name                  string     `json:"name"`
	Grade                 string     `json:"grade"`
	Major                 string     `json:"major"`
	Class                 string     `json:"class"`
	StudentEnabled        bool       `json:"studentEnabled"`
	EnrollmentStatus      string     `json:"enrollmentStatus"`
	EnrollmentStatusLabel string     `json:"enrollmentStatusLabel"`
	AccountID             string     `json:"accountId"`
	AccountStatus         string     `json:"accountStatus"`
	MustChangePassword    bool       `json:"mustChangePassword"`
	Version               int64      `json:"version"`
	ActivatedAt           *time.Time `json:"activatedAt"`
	LastLoginAt           *time.Time `json:"lastLoginAt"`
}

// AccountPage is a roster-backed page, including students without accounts.
type AccountPage struct {
	Items    []AccountRow `json:"items"`
	Total    int          `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"pageSize"`
}

// DirectoryOption is a public name/id pair for directory filtering.
type DirectoryOption struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Grade    string   `json:"grade,omitempty"`
	GradeID  string   `json:"gradeId,omitempty"`
	MajorID  string   `json:"majorId,omitempty"`
	GradeIDs []string `json:"gradeIds,omitempty"`
}

// DirectoryOptions contains all roster-associated filter values.
type DirectoryOptions struct {
	Grades  []DirectoryOption `json:"grades"`
	Majors  []DirectoryOption `json:"majors"`
	Classes []DirectoryOption `json:"classes"`
}

// AccountTarget carries the optimistic version selected by the operator.
type AccountTarget struct {
	AccountID string `json:"accountId"`
	Version   int64  `json:"version"`
}

var ErrVersionConflict = errConflict{}

// VersionConflict identifies a stale target by its input position, without exposing additional data.
type VersionConflict struct{ Index int }

func (e VersionConflict) Error() string { return ErrVersionConflict.Error() }
func (e VersionConflict) Unwrap() error { return ErrVersionConflict }

type errConflict struct{}

func (errConflict) Error() string { return "student account version conflict" }

// AdminRepository enforces versions, session revocation and audit atomically.
type AdminRepository interface {
	ListStudentAccounts(context.Context, AccountFilter) (AccountPage, error)
	ListStudentAccountOptions(context.Context) (DirectoryOptions, error)
	SetStudentAccountStatus(context.Context, string, []AccountTarget, string, string) error
	ResetStudentAccountPassword(context.Context, string, AccountTarget, string, string) error
}

// AdminService contains account management rules, without exposing the default credential.
type AdminService struct {
	repo            AdminRepository
	defaultPassword string
}

func NewAdmin(repo AdminRepository, defaultPassword string) *AdminService {
	return &AdminService{repo: repo, defaultPassword: defaultPassword}
}
func (s *AdminService) List(ctx context.Context, f AccountFilter) (AccountPage, error) {
	f.StudentNo = strings.TrimSpace(f.StudentNo)
	f.Name = strings.TrimSpace(f.Name)
	if f.Page < 1 || f.Page > 1000000 || f.PageSize < 1 || f.PageSize > 100 || len([]rune(f.StudentNo)) > 32 || len([]rune(f.Name)) > 64 {
		return AccountPage{}, ErrInvalidInput
	}
	switch f.Sort {
	case "", "studentNo", "-studentNo", "name", "-name":
	default:
		return AccountPage{}, ErrInvalidInput
	}
	if f.AccountStatus != "" && f.AccountStatus != "UNACTIVATED" && f.AccountStatus != "ACTIVE" && f.AccountStatus != "DISABLED" {
		return AccountPage{}, ErrInvalidInput
	}
	for _, id := range []*string{&f.GradeID, &f.MajorID, &f.ClassID} {
		if *id != "" {
			parsed, err := uuid.Parse(*id)
			if err != nil {
				return AccountPage{}, ErrInvalidInput
			}
			*id = parsed.String()
		}
	}
	return s.repo.ListStudentAccounts(ctx, f)
}
func (s *AdminService) Options(ctx context.Context) (DirectoryOptions, error) {
	return s.repo.ListStudentAccountOptions(ctx)
}
func (s *AdminService) SetStatus(ctx context.Context, actor string, targets []AccountTarget, status, reason string) error {
	if actor == "" || len(targets) == 0 || len(targets) > 100 || (status != "ACTIVE" && status != "DISABLED") || strings.TrimSpace(reason) == "" || len([]rune(reason)) > 255 {
		return ErrInvalidInput
	}
	seen := map[string]bool{}
	targets = append([]AccountTarget(nil), targets...)
	for i := range targets {
		parsed, err := uuid.Parse(targets[i].AccountID)
		if err != nil {
			return ErrInvalidInput
		}
		targets[i].AccountID = parsed.String()
		if targets[i].Version < 1 || seen[targets[i].AccountID] {
			return ErrInvalidInput
		}
		seen[targets[i].AccountID] = true
	}
	return s.repo.SetStudentAccountStatus(ctx, actor, targets, status, strings.TrimSpace(reason))
}
func (s *AdminService) Reset(ctx context.Context, actor string, target AccountTarget, reason string) error {
	if actor == "" || target.AccountID == "" || target.Version < 1 || strings.TrimSpace(reason) == "" || len([]rune(strings.TrimSpace(reason))) > 255 || !passwordValid(s.defaultPassword) {
		return ErrInvalidInput
	}
	parsed, err := uuid.Parse(target.AccountID)
	if err != nil {
		return ErrInvalidInput
	}
	target.AccountID = parsed.String()
	hash, err := hashPassword(s.defaultPassword)
	if err != nil {
		return err
	}
	return s.repo.ResetStudentAccountPassword(ctx, actor, target, hash, strings.TrimSpace(reason))
}
