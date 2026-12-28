package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/permission"
	"github.com/google/uuid"
)

var (
	ErrInvalidSubmit     = errors.New("invalid department submission")
	ErrSubmissionScope   = errors.New("submission scope unavailable")
	ErrRecordUnavailable = errors.New("submission record unavailable")
	ErrVersionConflict   = errors.New("submission version conflict")
	ErrIdempotencyReuse  = errors.New("submission idempotency key reused with different records")
	ErrSubmissionMissing = errors.New("department submission not found")
	ErrInvalidDecision   = errors.New("invalid submission decision")
)

// SubmissionKind distinguishes an ordinary record batch from an explicit
// attestation that a configured reporting cell was checked and had no rows.
type SubmissionKind string

const (
	SubmissionKindRecords    SubmissionKind = "RECORDS"
	SubmissionKindZeroRecord SubmissionKind = "ZERO_RECORD"
)

// Scope fixes a submission batch to one week and inspection type. An empty
// DepartmentID denotes an independent college-level batch.
type Scope struct {
	SemesterID       string `json:"semesterId" form:"semesterId"`
	WeekID           string `json:"weekId" form:"weekId"`
	DepartmentID     string `json:"departmentId" form:"departmentId"`
	InspectionTypeID string `json:"inspectionTypeId" form:"inspectionTypeId"`
}

type VersionedRecord struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

type SubmitInput struct {
	Scope          Scope             `json:"scope"`
	Kind           SubmissionKind    `json:"kind"`
	Records        []VersionedRecord `json:"records"`
	IdempotencyKey string            `json:"idempotencyKey"`
	Explanation    string            `json:"explanation"`
}

type Submission struct {
	Revisions        json.RawMessage    `json:"revisions,omitempty"`
	ID               string             `json:"id"`
	Scope            Scope              `json:"scope"`
	SemesterName     string             `json:"semesterName,omitempty"`
	WeekNo           int                `json:"weekNo,omitempty"`
	DepartmentName   string             `json:"departmentName,omitempty"`
	Status           State              `json:"status"`
	Kind             SubmissionKind     `json:"kind"`
	ZeroReceiptState string             `json:"zeroReceiptState,omitempty"`
	RevisionNo       int                `json:"revisionNo"`
	RowVersion       int                `json:"rowVersion"`
	CreatedBy        string             `json:"createdBy"`
	CreatedByName    string             `json:"createdByName,omitempty"`
	SubmittedBy      string             `json:"submittedBy"`
	SubmittedByName  string             `json:"submittedByName,omitempty"`
	ReviewedBy       string             `json:"reviewedBy,omitempty"`
	ReturnReason     string             `json:"returnReason,omitempty"`
	CreatedAt        time.Time          `json:"createdAt"`
	SubmittedAt      time.Time          `json:"submittedAt"`
	ReviewedAt       *time.Time         `json:"reviewedAt,omitempty"`
	RecordIDs        []string           `json:"recordIds"`
	Records          []SubmissionRecord `json:"records"`
}

type SubmissionRecord struct {
	StudentName   string `json:"studentName,omitempty"`
	ClassName     string `json:"className,omitempty"`
	Date          string `json:"date,omitempty"`
	ObjectName    string `json:"objectName,omitempty"`
	CourseName    string `json:"courseName,omitempty"`
	Period        string `json:"period,omitempty"`
	Result        string `json:"result,omitempty"`
	CanEdit       bool   `json:"canEdit,omitempty"`
	ID            string `json:"id"`
	RowVersion    int    `json:"rowVersion"`
	Status        string `json:"status"`
	CreatedBy     string `json:"createdBy"`
	CreatedByName string `json:"createdByName,omitempty"`
}

type ListQuery struct {
	CollegeOnly      bool   `form:"-"`
	SemesterID       string `form:"semesterId"`
	WeekID           string `form:"weekId"`
	DepartmentID     string `form:"departmentId"`
	InspectionTypeID string `form:"inspectionTypeId"`
	Status           State  `form:"status"`
	Page             int    `form:"page"`
	PageSize         int    `form:"pageSize"`
}

type Page struct {
	Items    []Submission `json:"items"`
	Total    int          `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"pageSize"`
}

type ZeroReceiptScopeStatus struct {
	HasEffectiveRecords   bool `json:"hasEffectiveRecords"`
	HasActiveReceipt      bool `json:"hasActiveReceipt"`
	HasPendingReceipt     bool `json:"hasPendingReceipt"`
	HasInvalidatedReceipt bool `json:"hasInvalidatedReceipt"`
	CanConfirm            bool `json:"canConfirm"`
}

type ViewAccess struct {
	MemberDepartmentIDs []string
	MobileOnly          bool
	ConfirmedOnly       bool
	ActorID             string
	Unrestricted        bool
	IsMember            bool
	MemberDepartmentID  string
	Permissions         []permission.EffectivePermission
}

type Actor struct {
	MobileOnly   bool
	ID           string
	IsSuperAdmin bool
}

// SubmitCommand carries validated input and the actor's effective rules to the
// repository, which applies them inside SQL before locking each record.
type SubmitCommand struct {
	DirectConfirm         bool
	CanRouteOwn           bool
	CanRouteAdministrator bool
	ActorID               string
	Unrestricted          bool
	Permissions           []permission.EffectivePermission
	Scope                 Scope
	Kind                  SubmissionKind
	Records               []VersionedRecord
	IdempotencyKey        string
	Fingerprint           string
	Explanation           string
	Metadata              audit.Metadata
}

type Repository interface {
	SubmitDepartmentBatch(context.Context, SubmitCommand) (Submission, error)
	DecideDepartmentBatch(context.Context, DecisionCommand) (Submission, error)
	ResubmitDepartmentBatch(context.Context, ResubmitCommand) (Submission, error)
	ListDepartmentBatches(context.Context, ViewAccess, ListQuery) (Page, error)
	GetDepartmentBatch(context.Context, ViewAccess, string) (Submission, error)
}

type zeroReceiptStatusRepository interface {
	ZeroReceiptStatus(context.Context, Scope) (ZeroReceiptScopeStatus, error)
}

type zeroReceiptPeriodRepository interface {
	AcademicYearIDForScope(context.Context, Scope) (string, error)
}

type ResubmitInput struct {
	Version     int               `json:"version"`
	Kind        SubmissionKind    `json:"kind"`
	Records     []VersionedRecord `json:"records"`
	Explanation string            `json:"explanation"`
}

type ResubmitCommand struct {
	MemberDepartmentIDs []string
	MemberDepartmentID  *string
	ActorID             string
	Unrestricted        bool
	Permissions         []permission.EffectivePermission
	SubmissionID        string
	Version             int
	Kind                SubmissionKind
	Records             []VersionedRecord
	Explanation         string
	Metadata            audit.Metadata
}

type DecisionInput struct {
	Version int    `json:"version"`
	Reason  string `json:"reason"`
}

type DecisionCommand struct {
	MemberDepartmentIDs []string
	ActorID             string
	Unrestricted        bool
	IsMember            bool
	MemberDepartmentID  string
	Permissions         []permission.EffectivePermission
	SubmissionID        string
	Version             int
	Action              Action
	Reason              string
	Metadata            audit.Metadata
}

type permissionService interface {
	Effective(context.Context, string) (permission.EffectiveResult, error)
}

type Service struct {
	repository  Repository
	permissions permissionService
}

func NewService(repository Repository, permissions permissionService) *Service {
	return &Service{repository: repository, permissions: permissions}
}

// Submit validates the batch envelope and delegates its atomic, scoped record
// lock, state change, revision snapshot and audit to the repository.
func (s *Service) Submit(ctx context.Context, actor Actor, input SubmitInput, metadata audit.Metadata) (Submission, error) {
	if _, err := uuid.Parse(actor.ID); err != nil {
		return Submission{}, ErrInvalidSubmit
	}
	for _, value := range []*string{&input.Scope.SemesterID, &input.Scope.WeekID, &input.Scope.InspectionTypeID} {
		id, err := uuid.Parse(*value)
		if err != nil {
			return Submission{}, ErrInvalidSubmit
		}
		*value = id.String()
	}
	if input.Scope.DepartmentID == inspection.CollegeDepartmentOptionID {
		input.Scope.DepartmentID = ""
	}
	if input.Kind == SubmissionKindZeroRecord && input.Scope.DepartmentID == "" {
		return Submission{}, ErrSubmissionScope
	}
	if input.Scope.DepartmentID != "" {
		id, err := uuid.Parse(input.Scope.DepartmentID)
		if err != nil {
			return Submission{}, ErrInvalidSubmit
		}
		input.Scope.DepartmentID = id.String()
	}
	if input.Kind == "" {
		input.Kind = SubmissionKindRecords
	}
	if input.Kind != SubmissionKindRecords && input.Kind != SubmissionKindZeroRecord {
		return Submission{}, ErrInvalidSubmit
	}
	input.Explanation = strings.TrimSpace(input.Explanation)
	input.IdempotencyKey = strings.TrimSpace(input.IdempotencyKey)
	if len(input.IdempotencyKey) == 0 || len(input.IdempotencyKey) > 128 || len(input.Explanation) > 500 ||
		len(input.Records) > 100 || (input.Kind == SubmissionKindRecords && len(input.Records) == 0) ||
		(input.Kind == SubmissionKindZeroRecord && len(input.Records) != 0) {
		return Submission{}, ErrInvalidSubmit
	}
	records := append([]VersionedRecord(nil), input.Records...)
	for index := range records {
		id, err := uuid.Parse(records[index].ID)
		if err != nil || records[index].Version < 1 {
			return Submission{}, ErrInvalidSubmit
		}
		records[index].ID = id.String()
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	for index := 1; index < len(records); index++ {
		if records[index].ID == records[index-1].ID {
			return Submission{}, ErrInvalidSubmit
		}
	}
	canRouteOwn := actor.IsSuperAdmin
	canRouteAdministrator := actor.IsSuperAdmin
	permissions := []permission.EffectivePermission(nil)
	if !actor.IsSuperAdmin {
		if s.permissions == nil {
			return Submission{}, ErrSubmissionScope
		}
		effective, err := s.permissions.Effective(ctx, actor.ID)
		if err != nil {
			return Submission{}, err
		}
		if effective.SystemRole == permission.SystemRoleMember && !slices.Contains(effective.DepartmentIDs, input.Scope.DepartmentID) {
			return Submission{}, ErrSubmissionScope
		}
		canRouteAdministrator = effective.SystemRole == permission.SystemRoleAdmin
		canRouteOwn = effective.SystemRole == permission.SystemRoleAdmin || slices.Contains(effective.DepartmentIDs, input.Scope.DepartmentID)
		permissions = effective.ForDepartment(input.Scope.DepartmentID).Permissions
		if input.Kind == SubmissionKindZeroRecord && !permission.AllowsWholeScope(permissions, permission.ActionInspectionReview, permission.Scope{
			SemesterID: input.Scope.SemesterID, WeekID: input.Scope.WeekID,
			InspectionTypeID: input.Scope.InspectionTypeID, DepartmentID: input.Scope.DepartmentID,
		}) {
			return Submission{}, ErrSubmissionScope
		}
	}
	hash := sha256.New()
	fmt.Fprintf(hash, "%s/%s/%s/%s/%s/%s", input.Kind, input.Scope.SemesterID, input.Scope.WeekID,
		input.Scope.DepartmentID, input.Scope.InspectionTypeID, input.Explanation)
	for _, record := range records {
		fmt.Fprintf(hash, "/%s:%d", record.ID, record.Version)
	}
	metadata.ActorID = actor.ID
	metadata.Reason = input.Explanation
	return s.repository.SubmitDepartmentBatch(ctx, SubmitCommand{CanRouteAdministrator: canRouteAdministrator, CanRouteOwn: canRouteOwn, ActorID: actor.ID, Unrestricted: actor.IsSuperAdmin,
		DirectConfirm: input.Kind == SubmissionKindZeroRecord,
		Permissions:   permissions, Scope: input.Scope, Kind: input.Kind, Records: records, IdempotencyKey: input.IdempotencyKey,
		Explanation: input.Explanation,
		Fingerprint: hex.EncodeToString(hash.Sum(nil)), Metadata: metadata})
}

// Decide applies an explicit review transition to a whole submission batch.
func (s *Service) Decide(ctx context.Context, actor Actor, id string, action Action, input DecisionInput, metadata audit.Metadata) (Submission, error) {
	actorID, actorErr := uuid.Parse(actor.ID)
	submissionID, idErr := uuid.Parse(id)
	reason := strings.TrimSpace(input.Reason)
	if actorErr != nil || idErr != nil || input.Version < 1 || len(reason) > 500 ||
		(action != Return && action != Confirm) || (action == Return && reason == "") {
		return Submission{}, ErrInvalidDecision
	}
	permissions := []permission.EffectivePermission(nil)
	memberDepartmentID := ""
	var memberDepartmentIDs []string
	isMember := false
	if !actor.IsSuperAdmin {
		if s.permissions == nil {
			return Submission{}, ErrSubmissionScope
		}
		effective, err := s.permissions.Effective(ctx, actorID.String())
		if err != nil {
			return Submission{}, err
		}
		permissions = effective.Permissions
		if effective.SystemRole == permission.SystemRoleMember {
			isMember = true
			memberDepartmentID = effective.PrimaryDepartmentID
			memberDepartmentIDs = effective.DepartmentIDs
		}
	}
	metadata.ActorID, metadata.Reason = actorID.String(), reason
	return s.repository.DecideDepartmentBatch(ctx, DecisionCommand{MemberDepartmentIDs: memberDepartmentIDs, ActorID: actorID.String(), Unrestricted: actor.IsSuperAdmin, IsMember: isMember, MemberDepartmentID: memberDepartmentID,
		Permissions: permissions, SubmissionID: submissionID.String(), Version: input.Version, Action: action,
		Reason: reason, Metadata: metadata})
}

// Resubmit retains the batch identity and advances its revision using every
// returned record's current version. The reviewer may permit an unchanged retry.
func (s *Service) Resubmit(ctx context.Context, actor Actor, id string, input ResubmitInput, metadata audit.Metadata) (Submission, error) {
	actorID, actorErr := uuid.Parse(actor.ID)
	submissionID, idErr := uuid.Parse(id)
	if input.Kind == "" {
		input.Kind = SubmissionKindRecords
	}
	input.Explanation = strings.TrimSpace(input.Explanation)
	if actorErr != nil || idErr != nil || input.Version < 1 || len(input.Explanation) > 500 || len(input.Records) > 100 ||
		(input.Kind != SubmissionKindRecords && input.Kind != SubmissionKindZeroRecord) ||
		(input.Kind == SubmissionKindRecords && len(input.Records) == 0) ||
		(input.Kind == SubmissionKindZeroRecord && len(input.Records) != 0) {
		return Submission{}, ErrInvalidSubmit
	}
	records := append([]VersionedRecord(nil), input.Records...)
	for index := range records {
		parsed, err := uuid.Parse(records[index].ID)
		if err != nil || records[index].Version < 1 {
			return Submission{}, ErrInvalidSubmit
		}
		records[index].ID = parsed.String()
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	for index := 1; index < len(records); index++ {
		if records[index].ID == records[index-1].ID {
			return Submission{}, ErrInvalidSubmit
		}
	}
	var memberDepartmentID *string
	var memberDepartmentIDs []string
	permissions := []permission.EffectivePermission(nil)
	if !actor.IsSuperAdmin {
		if s.permissions == nil {
			return Submission{}, ErrSubmissionScope
		}
		effective, err := s.permissions.Effective(ctx, actorID.String())
		if err != nil {
			return Submission{}, err
		}
		if effective.SystemRole == permission.SystemRoleMember {
			memberDepartmentID = &effective.PrimaryDepartmentID
			memberDepartmentIDs = effective.DepartmentIDs
		}
		permissions = effective.Permissions
	}
	metadata.ActorID, metadata.Reason = actorID.String(), input.Explanation
	return s.repository.ResubmitDepartmentBatch(ctx, ResubmitCommand{MemberDepartmentIDs: memberDepartmentIDs, MemberDepartmentID: memberDepartmentID, ActorID: actorID.String(), Unrestricted: actor.IsSuperAdmin,
		Permissions: permissions, SubmissionID: submissionID.String(), Version: input.Version, Kind: input.Kind,
		Records: records, Explanation: input.Explanation, Metadata: metadata})
}

func (s *Service) viewAccess(ctx context.Context, actor Actor) (ViewAccess, error) {
	actorID, err := uuid.Parse(actor.ID)
	if err != nil {
		return ViewAccess{}, ErrInvalidSubmit
	}
	access := ViewAccess{MobileOnly: actor.MobileOnly, ActorID: actorID.String(), Unrestricted: actor.IsSuperAdmin}
	if !actor.IsSuperAdmin {
		if s.permissions == nil {
			return ViewAccess{}, ErrSubmissionScope
		}
		effective, err := s.permissions.Effective(ctx, actorID.String())
		if err != nil {
			return ViewAccess{}, err
		}
		access.ConfirmedOnly = effective.ConfirmedInspectionsOnly
		access.Permissions = effective.Permissions
		if effective.SystemRole == permission.SystemRoleMember {
			access.IsMember = true
			access.MemberDepartmentIDs = effective.DepartmentIDs
			access.MemberDepartmentID = effective.PrimaryDepartmentID
		}
	}
	return access, nil
}

// ZeroReceiptStatus checks the entire selected scope and requires full-cell review authority.
func (s *Service) ZeroReceiptStatus(ctx context.Context, actor Actor, scope Scope) (ZeroReceiptScopeStatus, error) {
	for _, value := range []string{scope.SemesterID, scope.WeekID, scope.InspectionTypeID} {
		if _, err := uuid.Parse(value); err != nil {
			return ZeroReceiptScopeStatus{}, ErrInvalidSubmit
		}
	}
	if scope.DepartmentID == "" {
		return ZeroReceiptScopeStatus{}, ErrInvalidSubmit
	}
	if _, err := uuid.Parse(scope.DepartmentID); err != nil {
		return ZeroReceiptScopeStatus{}, ErrInvalidSubmit
	}
	actorID, err := uuid.Parse(actor.ID)
	if err != nil {
		return ZeroReceiptScopeStatus{}, ErrInvalidSubmit
	}
	periodRepository, ok := s.repository.(zeroReceiptPeriodRepository)
	if !ok {
		return ZeroReceiptScopeStatus{}, ErrSubmissionScope
	}
	academicYearID, err := periodRepository.AcademicYearIDForScope(ctx, scope)
	if err != nil {
		return ZeroReceiptScopeStatus{}, err
	}
	if academicYearID == "" {
		return ZeroReceiptScopeStatus{}, ErrInvalidSubmit
	}
	if !actor.IsSuperAdmin {
		if s.permissions == nil {
			return ZeroReceiptScopeStatus{}, ErrSubmissionScope
		}
		effective, err := s.permissions.Effective(ctx, actorID.String())
		if err != nil {
			return ZeroReceiptScopeStatus{}, err
		}
		if !permission.AllowsWholeScope(effective.Permissions, permission.ActionInspectionReview, permission.Scope{
			AcademicYearID: academicYearID, SemesterID: scope.SemesterID, WeekID: scope.WeekID, DepartmentID: scope.DepartmentID, InspectionTypeID: scope.InspectionTypeID,
		}) {
			return ZeroReceiptScopeStatus{}, ErrSubmissionScope
		}
	}
	repository, ok := s.repository.(zeroReceiptStatusRepository)
	if !ok {
		return ZeroReceiptScopeStatus{}, ErrSubmissionScope
	}
	status, err := repository.ZeroReceiptStatus(ctx, scope)
	if err != nil {
		return ZeroReceiptScopeStatus{}, err
	}
	status.CanConfirm = !status.HasEffectiveRecords && !status.HasActiveReceipt && !status.HasPendingReceipt
	return status, nil
}

// List returns only batches whose entire record set remains visible to the actor.
func (s *Service) List(ctx context.Context, actor Actor, query ListQuery) (Page, error) {
	if query.DepartmentID == inspection.CollegeDepartmentOptionID {
		query.DepartmentID = ""
		query.CollegeOnly = true
	}
	for _, value := range []*string{&query.SemesterID, &query.WeekID, &query.DepartmentID, &query.InspectionTypeID} {
		if *value == "" {
			continue
		}
		id, err := uuid.Parse(*value)
		if err != nil {
			return Page{}, ErrInvalidSubmit
		}
		*value = id.String()
	}
	if query.Status != "" && query.Status != Draft && query.Status != PendingReview && query.Status != Returned && query.Status != Confirmed {
		return Page{}, ErrInvalidSubmit
	}
	if query.Page == 0 {
		query.Page = 1
	}
	if query.PageSize == 0 {
		query.PageSize = 20
	}
	if query.Page < 1 || query.Page > 1000000 || query.PageSize < 1 || query.PageSize > 100 {
		return Page{}, ErrInvalidSubmit
	}
	access, err := s.viewAccess(ctx, actor)
	if err != nil {
		return Page{}, err
	}
	return s.repository.ListDepartmentBatches(ctx, access, query)
}

func (s *Service) Detail(ctx context.Context, actor Actor, id string) (Submission, error) {
	submissionID, err := uuid.Parse(id)
	if err != nil {
		return Submission{}, ErrInvalidSubmit
	}
	access, err := s.viewAccess(ctx, actor)
	if err != nil {
		return Submission{}, err
	}
	return s.repository.GetDepartmentBatch(ctx, access, submissionID.String())
}
