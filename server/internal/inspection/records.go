package inspection

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/permission"
	"github.com/google/uuid"
)

// InspectionInput contains client fields only. Type code and snapshots are resolved by the server.
type InspectionInput struct {
	SemesterID       string          `json:"semesterId"`
	WeekID           string          `json:"weekId"`
	InspectionTypeID string          `json:"inspectionTypeId"`
	DepartmentID     string          `json:"departmentId"`
	AttributionMode  string          `json:"attributionMode,omitempty"`
	Details          json.RawMessage `json:"details"`
}

// InspectionEdit replaces business fields without changing provenance or inspection type.
type InspectionEdit struct {
	Version int             `json:"version"`
	Reason  string          `json:"reason"`
	Record  InspectionInput `json:"record"`
}

// InspectionRecord is the shared API aggregate, with typed details and immutable provenance.
type InspectionRecord struct {
	// CanEdit is an interaction hint; mutations always recheck scope, state and version.
	CanEdit bool `json:"canEdit"`
	// CanDelete excludes returned submissions even when they remain editable.
	CanDelete bool `json:"canDelete"`
	// Current reference labels are live master-data names, never historical snapshots.
	CurrentDormitoryName string `json:"currentDormitoryName"`
	// Housing identifiers let entry preselect the area and building of a room.
	CurrentDormitoryAreaID     string `json:"currentDormitoryAreaId,omitempty"`
	CurrentDormitoryBuildingID string `json:"currentDormitoryBuildingId,omitempty"`
	CurrentCourseName          string `json:"currentCourseName"`
	CurrentClassroomName       string `json:"currentClassroomName"`
	CurrentAreaName            string `json:"currentAreaName,omitempty"`
	// Responsibility labels are persisted snapshots, so later master-data renames do not rewrite history.
	ResponsibleClasses  []EntryOption `json:"responsibleClasses,omitempty"`
	ResponsibleStudents []EntryOption `json:"responsibleStudents,omitempty"`
	// Room labels are current master-data names; this relation has no name snapshot column.
	ResponsibleDormitories []EntryOption `json:"responsibleDormitories,omitempty"`
	CurrentReasonLabel     string        `json:"currentReasonLabel,omitempty"`
	// Display fields are persisted record snapshots, not current master-data values.
	StudentNumber     string            `json:"studentNumber"`
	StudentName       string            `json:"studentName"`
	ClassName         string            `json:"className"`
	ClassID           string            `json:"classId,omitempty"`
	Grade             string            `json:"grade"`
	ID                string            `json:"id"`
	SemesterID        string            `json:"semesterId"`
	WeekID            string            `json:"weekId"`
	InspectionTypeID  string            `json:"inspectionTypeId"`
	TypeCode          string            `json:"typeCode"`
	DepartmentID      string            `json:"departmentId"`
	AttributionMode   string            `json:"attributionMode"`
	Details           InspectionDetails `json:"details"`
	PenaltyMultiplier *int              `json:"-"`
	Status            string            `json:"status"`
	Source            string            `json:"source"`
	ImportBatchID     string            `json:"importBatchId,omitempty"`
	ImportRowNo       int               `json:"importRowNo,omitempty"`
	RowVersion        int               `json:"rowVersion"`
	CreatedBy         string            `json:"createdBy"`
	CreatedByName     string            `json:"createdByName"`
	// SubmitterName is retained as a compatibility alias for older clients.
	SubmitterName   string               `json:"submitterName"`
	SubmittedByName string               `json:"submittedByName,omitempty"`
	SubmittedAt     *time.Time           `json:"submittedAt,omitempty"`
	CreatedAt       time.Time            `json:"createdAt"`
	UpdatedAt       time.Time            `json:"updatedAt"`
	HasSubmission   bool                 `json:"-"`
	HasReportLock   bool                 `json:"-"`
	Normalized      ValidatedDetails     `json:"-"`
	References      InspectionReferences `json:"-"`
}

// ClassReference and StudentReference are server-owned snapshots used for scope and persistence.
type ClassReference struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Grade string `json:"grade"`
}
type StudentReference struct {
	ID      string `json:"id"`
	ClassID string `json:"classId"`
	Number  string `json:"number"`
	Name    string `json:"name"`
}
type InspectionReferences struct {
	Classes  []ClassReference   `json:"classes"`
	Students []StudentReference `json:"students"`
}

// InspectionContext is locked in the write transaction to prevent configuration changes during validation.
type InspectionContext struct {
	DetailContext
	TypeCode, AcademicYearID    string
	AttendancePenaltyMultiplier *int
	MorningPlannedDates         []string
	MorningDefaultPlannedDates  []string
}

// InspectionFilter supports bounded, structured list queries.
type InspectionFilter struct {
	IDs                      string `form:"ids"`
	CollegeOnly              bool   `form:"-"`
	ConfirmedSubmissionOnly  bool   `form:"-"`
	SubmissionCandidatesOnly bool   `form:"-"`
	ImportBatchID            string `form:"importBatchId"`
	Keyword                  string `form:"keyword"`
	StudentNumber            string `form:"studentNumber"`
	StudentName              string `form:"studentName"`
	ClassName                string `form:"className"`
	SemesterID               string `form:"semesterId"`
	WeekID                   string `form:"weekId"`
	InspectionTypeID         string `form:"inspectionTypeId"`
	DepartmentID             string `form:"departmentId"`
	ClassID                  string `form:"classId"`
	Grade                    string `form:"grade"`
	Status                   string `form:"status"`
	Source                   string `form:"source"`
	AttributionMode          string `form:"attributionMode"`
	Sort                     string `form:"sort"`
	Page                     int    `form:"page"`
	PageSize                 int    `form:"pageSize"`
}
type InspectionPage struct {
	Items    []InspectionRecord `json:"items"`
	Total    int                `json:"total"`
	Page     int                `json:"page"`
	PageSize int                `json:"pageSize"`
}

// DetailsValidationError contains safe domain issues, never the submitted payload.
type DetailsValidationError struct{ Issues []DetailIssue }

func (*DetailsValidationError) Error() string { return "invalid inspection details" }

var ErrInspectionRequest = errors.New("invalid inspection request")

// InspectionTransaction exposes aggregate operations; the service owns transaction orchestration.
type InspectionTransaction interface {
	Context(context.Context, InspectionInput) (InspectionContext, error)
	References(context.Context, InspectionRecord, InspectionContext, MutationAccess, string) (InspectionReferences, error)
	Read(context.Context, string, MutationAccess, string, bool) (InspectionRecord, error)
	Save(context.Context, InspectionRecord, *InspectionRecord, MutationAccess) (InspectionRecord, error)
	Delete(context.Context, InspectionRecord, MutationAccess) error
	Audit(context.Context, audit.Metadata, audit.Entry) error
}
type InspectionRepository interface {
	WithInspectionTransaction(context.Context, func(InspectionTransaction) error) error
	GetInspection(context.Context, string, MutationAccess) (InspectionRecord, error)
	ListInspections(context.Context, InspectionFilter, MutationAccess) (InspectionPage, error)
}

// RecordService implements scoped CRUD without widening the existing draft mutation rule.
type RecordService struct {
	repository  InspectionRepository
	permissions manualPermissions
}

func NewRecordService(r InspectionRepository, p manualPermissions) *RecordService {
	return &RecordService{r, p}
}
func (s *RecordService) access(ctx context.Context, a ManualActor) (MutationAccess, error) {
	result := MutationAccess{MobileOnly: a.MobileOnly, ActorID: a.ID, Unrestricted: a.IsSuperAdmin}
	if _, ok := canonicalDetailID(a.ID); !ok {
		return result, ErrScopeMismatch
	}
	if a.IsSuperAdmin {
		return result, nil
	}
	p, err := s.permissions.Effective(ctx, a.ID)
	result.ConfirmedOnly = p.ConfirmedInspectionsOnly
	result.CanRouteAdministrator = p.SystemRole == permission.SystemRoleAdmin
	result.CanRouteOwn = p.SystemRole == permission.SystemRoleAdmin || len(p.DepartmentIDs) > 0
	result.RestrictReadDepartment = false
	result.ReadDepartmentID = p.PrimaryDepartmentID
	if p.SystemRole == permission.SystemRoleMember {
		result.EntryDepartmentIDs = append([]string{}, p.DepartmentIDs...)
	}
	result.Permissions = p.Permissions
	return result, err
}
func normalizeInspectionInput(i *InspectionInput) error {
	if i.DepartmentID == CollegeDepartmentOptionID {
		i.DepartmentID = ""
	}
	for _, p := range []*string{&i.SemesterID, &i.WeekID, &i.InspectionTypeID} {
		v, ok := canonicalDetailID(*p)
		if !ok {
			return ErrInspectionRequest
		}
		*p = v
	}
	if i.DepartmentID != "" {
		v, ok := canonicalDetailID(i.DepartmentID)
		if !ok {
			return ErrInspectionRequest
		}
		i.DepartmentID = v
	}
	switch i.AttributionMode {
	case "", AttributionModeDepartment, AttributionModeCollege, AttributionModeAdministrator:
	default:
		return ErrInspectionRequest
	}
	if i.AttributionMode == AttributionModeDepartment && i.DepartmentID == "" ||
		(i.AttributionMode == AttributionModeCollege || i.AttributionMode == AttributionModeAdministrator) && i.DepartmentID != "" {
		return ErrInspectionRequest
	}
	return nil
}

func resolveInspectionAttribution(actor ManualActor, input *InspectionInput) error {
	administrator := actor.IsSuperAdmin || actor.IsAdmin
	if administrator && (strings.TrimSpace(input.DepartmentID) != "" || (input.AttributionMode != "" && input.AttributionMode != AttributionModeAdministrator)) {
		return ErrScopeMismatch
	}
	departmentID, err := ResolveEntryDepartment(actor, input.DepartmentID)
	if err != nil {
		return err
	}
	input.DepartmentID = departmentID
	mode := strings.TrimSpace(input.AttributionMode)
	if mode == "" {
		if administrator && departmentID == "" {
			mode = AttributionModeAdministrator
		} else if departmentID == "" {
			mode = AttributionModeCollege
		} else {
			mode = AttributionModeDepartment
		}
	}
	if mode == AttributionModeAdministrator && (!administrator || departmentID != "") {
		return ErrScopeMismatch
	}
	input.AttributionMode = mode
	return normalizeInspectionInput(input)
}
func (s *RecordService) prepare(ctx context.Context, tx InspectionTransaction, i InspectionInput, a MutationAccess, owner string, prior *InspectionRecord) (InspectionRecord, error) {
	c, err := tx.Context(ctx, i)
	if err != nil {
		return InspectionRecord{}, err
	}
	if c.TypeCode == InspectionTypeEveningSelfStudy {
		values, decodeErr := decodeDetailObject(i.Details)
		if decodeErr != nil {
			return InspectionRecord{}, &DetailsValidationError{[]DetailIssue{detailIssue("details", "INVALID_OBJECT")}}
		}
		for _, field := range []string{"period", "absenceHours", "penaltyMultiplier", "penaltyHours", "penaltyCount"} {
			if _, provided := values[field]; provided {
				return InspectionRecord{}, &DetailsValidationError{[]DetailIssue{detailIssue("details."+field, "SERVER_OWNED_FIELD")}}
			}
		}
		values["period"] = json.RawMessage(`"9-10"`)
		i.Details, err = json.Marshal(values)
		if err != nil {
			return InspectionRecord{}, err
		}
	}
	v, issues := ValidateDetails(c.TypeCode, c.DetailContext, i.Details)
	if len(issues) > 0 {
		return InspectionRecord{}, &DetailsValidationError{issues}
	}
	if c.TypeCode == InspectionTypeMorning {
		morning, ok := v.Details.(*MorningAttendanceDetails)
		if !ok || !ContainsPlannedDate(c.MorningPlannedDates, morning.Date) {
			return InspectionRecord{}, &DetailsValidationError{[]DetailIssue{detailIssue("details.date", "NOT_PLANNED")}}
		}
	}
	multiplier := c.AttendancePenaltyMultiplier
	if (c.TypeCode == InspectionTypeAttendance || c.TypeCode == InspectionTypeEveningSelfStudy) && prior != nil && prior.HasSubmission {
		previous, previousOK := prior.Details.(*AttendanceDetails)
		current, currentOK := v.Details.(*AttendanceDetails)
		if c.TypeCode == InspectionTypeEveningSelfStudy {
			previousEvening, eveningPreviousOK := prior.Details.(*EveningSelfStudyDetails)
			currentEvening, eveningCurrentOK := v.Details.(*EveningSelfStudyDetails)
			if eveningPreviousOK && eveningCurrentOK && prior.WeekID == i.WeekID && previousEvening.Date == currentEvening.Date {
				if previousEvening.PenaltyMultiplier == nil {
					return InspectionRecord{}, ErrAttendanceLegacyRuleUnknown
				}
				multiplier = previousEvening.PenaltyMultiplier
			}
			previous, previousOK, current, currentOK = nil, false, nil, false
		}
		if previousOK && currentOK && prior.WeekID == i.WeekID && previous.Date == current.Date {
			if previous.PenaltyMultiplier == nil {
				return InspectionRecord{}, ErrAttendanceLegacyRuleUnknown
			}
			multiplier = previous.PenaltyMultiplier
		}
	}
	// A submitted 无机课堂 record keeps the multiplier it was counted with; only an
	// unsubmitted or re-dated record follows the current week configuration.
	if c.TypeCode == InspectionTypeUnattended && prior != nil && prior.HasSubmission {
		previous, previousOK := prior.Details.(*UnattendedClassroomDetails)
		current, currentOK := v.Details.(*UnattendedClassroomDetails)
		if previousOK && currentOK && prior.WeekID == i.WeekID && previous.Date == current.Date {
			if previous.PenaltyMultiplier == nil {
				return InspectionRecord{}, ErrAttendanceLegacyRuleUnknown
			}
			multiplier = previous.PenaltyMultiplier
		}
	}
	if (c.TypeCode == InspectionTypeAttendance || c.TypeCode == InspectionTypeUnattended || c.TypeCode == InspectionTypeEveningSelfStudy) && multiplier == nil {
		return InspectionRecord{}, ErrAttendancePenaltyUnconfigured
	}
	if c.TypeCode == InspectionTypeEveningSelfStudy {
		evening, ok := v.Details.(*EveningSelfStudyDetails)
		if !ok {
			return InspectionRecord{}, ErrInvalidAttendanceRecord
		}
		evening.PenaltyMultiplier = multiplier
		if multiplier != nil {
			penaltyCount := *multiplier
			evening.PenaltyCount = &penaltyCount
		}
	}
	// 无机课堂 counts one violation per record, so the stored count is 1 × week multiplier.
	if c.TypeCode == InspectionTypeUnattended {
		unattended, ok := v.Details.(*UnattendedClassroomDetails)
		if !ok || multiplier == nil {
			return InspectionRecord{}, ErrInvalidAttendanceRecord
		}
		unattended.PenaltyMultiplier = multiplier
		penaltyCount := *multiplier
		unattended.PenaltyCount = &penaltyCount
	}
	r := InspectionRecord{ID: uuid.NewString(), SemesterID: i.SemesterID, WeekID: i.WeekID, InspectionTypeID: i.InspectionTypeID, TypeCode: c.TypeCode, DepartmentID: i.DepartmentID, AttributionMode: i.AttributionMode, Details: v.Details, Normalized: v, Status: RecordStatusDraft, Source: RecordSourceManual, RowVersion: 1, CreatedBy: a.ActorID}
	r.PenaltyMultiplier = multiplier
	refs, err := tx.References(ctx, r, c, a, owner)
	if err != nil {
		return InspectionRecord{}, err
	}
	r.References = refs
	return r, nil
}

func ContainsPlannedDate(dates []string, target string) bool {
	for _, date := range dates {
		if date == target {
			return true
		}
	}
	return false
}
func (s *RecordService) Create(ctx context.Context, actor ManualActor, i InspectionInput, m audit.Metadata) (InspectionRecord, error) {
	if err := resolveInspectionAttribution(actor, &i); err != nil {
		return InspectionRecord{}, err
	}
	a, err := s.access(ctx, actor)
	if err != nil {
		return InspectionRecord{}, err
	}
	var result InspectionRecord
	m.ActorID = actor.ID
	err = s.repository.WithInspectionTransaction(ctx, func(tx InspectionTransaction) error {
		r, e := s.prepare(ctx, tx, i, a, "", nil)
		if e != nil {
			return e
		}
		result, e = tx.Save(ctx, r, nil, a)
		if e != nil {
			return e
		}
		return tx.Audit(ctx, m, audit.Entry{Action: audit.ActionInspectionRecordCreated, ResourceType: "inspectionRecord", ResourceID: result.ID, After: InspectionAuditSnapshot(result, false)})
	})
	if err != nil {
		return InspectionRecord{}, err
	}
	return result, nil
}

// MobileEditOptions permits form initialization without granting ordinary
// read permission. It uses the same scoped read as Update, without a row lock.
func (s *RecordService) MobileEditOptions(ctx context.Context, actor ManualActor, id string) (InspectionRecord, error) {
	id, ok := canonicalDetailID(id)
	if !ok || !actor.MobileOnly {
		return InspectionRecord{}, ErrInspectionRequest
	}
	a, err := s.access(ctx, actor)
	if err != nil {
		return InspectionRecord{}, err
	}
	a.ConfirmedOnly = false
	var row InspectionRecord
	err = s.repository.WithInspectionTransaction(ctx, func(tx InspectionTransaction) error {
		var e error
		row, e = tx.Read(ctx, id, a, "mutate", false)
		if e != nil {
			return e
		}
		if !row.CanEdit {
			return ErrRecordNotEditable
		}
		return nil
	})
	if err != nil {
		return InspectionRecord{}, err
	}
	return row, nil
}

func (s *RecordService) Detail(ctx context.Context, actor ManualActor, id string) (InspectionRecord, error) {
	id, ok := canonicalDetailID(id)
	if !ok {
		return InspectionRecord{}, ErrInspectionRequest
	}
	a, err := s.access(ctx, actor)
	if err != nil {
		return InspectionRecord{}, err
	}
	return s.repository.GetInspection(ctx, id, a)
}
func (s *RecordService) List(ctx context.Context, actor ManualActor, f InspectionFilter) (InspectionPage, error) {
	if f.IDs != "" {
		ids := strings.Split(f.IDs, ",")
		if len(ids) > 100 {
			return InspectionPage{}, ErrInspectionRequest
		}
		for _, id := range ids {
			if _, ok := canonicalDetailID(id); !ok {
				return InspectionPage{}, ErrInspectionRequest
			}
		}
	}
	if f.DepartmentID == CollegeDepartmentOptionID {
		f.DepartmentID = ""
		f.CollegeOnly = true
	}
	for _, p := range []*string{&f.SemesterID, &f.WeekID, &f.InspectionTypeID, &f.DepartmentID, &f.ClassID, &f.ImportBatchID} {
		if *p != "" {
			v, ok := canonicalDetailID(*p)
			if !ok {
				return InspectionPage{}, ErrInspectionRequest
			}
			*p = v
		}
	}
	if f.Page == 0 {
		f.Page = 1
	}
	if f.PageSize == 0 {
		f.PageSize = 20
	}
	if f.Sort == "" {
		f.Sort = SortOccurredAtDescending
	}
	f.Keyword = strings.TrimSpace(f.Keyword)
	f.StudentNumber = strings.TrimSpace(f.StudentNumber)
	f.StudentName = strings.TrimSpace(f.StudentName)
	f.ClassName = strings.TrimSpace(f.ClassName)
	if f.Page < 1 || f.Page > 1000000 || f.PageSize < 1 || f.PageSize > 100 || utf8.RuneCountInString(f.Keyword) > 80 ||
		utf8.RuneCountInString(f.StudentNumber) > 32 || utf8.RuneCountInString(f.StudentName) > 64 || utf8.RuneCountInString(f.ClassName) > 96 ||
		(f.Sort != SortOccurredAtAscending && f.Sort != SortOccurredAtDescending && f.Sort != SortStudentNoAscending && f.Sort != SortStudentNoDescending) || !validAttendanceStatus(f.Status) || !validAttendanceSource(f.Source) {
		return InspectionPage{}, ErrInspectionRequest
	}
	a, err := s.access(ctx, actor)
	if err != nil {
		return InspectionPage{}, err
	}
	if actor.MobileOnly && f.SubmissionCandidatesOnly && !a.Unrestricted {
		effective := permission.EffectiveResult{Permissions: a.Permissions}
		if actor.IsMember {
			effective.SystemRole = permission.SystemRoleMember
		}
		a.SourcePermissions = a.Permissions
		a.Permissions = effective.ForDepartment(f.DepartmentID).Permissions
	}
	if !a.Unrestricted {
		allowed := false
		for _, p := range a.Permissions {
			actionOK := p.Action == permission.ActionInspectionView
			if actor.MobileOnly && f.SubmissionCandidatesOnly {
				actionOK = p.Action == permission.ActionInspectionEnter || p.Action == permission.ActionInspectionManage
			}
			if actionOK && p.Effect == permission.EffectAllow {
				allowed = true
			}
		}
		if !allowed {
			return InspectionPage{}, ErrScopeMismatch
		}
	}
	return s.repository.ListInspections(ctx, f, a)
}
func validateInspectionMutation(r InspectionRecord, version int) error {
	return ValidateMutationRecord(AttendanceRecord{Status: r.Status, RowVersion: r.RowVersion, HasSubmission: r.HasSubmission, HasReportLock: r.HasReportLock}, version)
}
func validateInspectionUpdate(r InspectionRecord, version int) error {
	if r.Status == RecordStatusReturned && r.HasSubmission && !r.HasReportLock {
		if r.RowVersion != version {
			return ErrRecordVersionConflict
		}
		return nil
	}
	return validateInspectionMutation(r, version)
}
func (s *RecordService) Update(ctx context.Context, actor ManualActor, id string, i InspectionEdit, m audit.Metadata) (InspectionRecord, error) {
	id, ok := canonicalDetailID(id)
	if !ok || i.Version < 1 || !validMutationReason(i.Reason) {
		return InspectionRecord{}, ErrInspectionRequest
	}
	departmentID, err := ResolveEntryDepartment(actor, i.Record.DepartmentID)
	if err != nil {
		return InspectionRecord{}, err
	}
	i.Record.DepartmentID = departmentID
	if i.Record.AttributionMode != "" {
		if err := normalizeInspectionInput(&i.Record); err != nil {
			return InspectionRecord{}, err
		}
	}
	a, err := s.access(ctx, actor)
	if err != nil {
		return InspectionRecord{}, err
	}
	var result InspectionRecord
	m.ActorID = actor.ID
	m.Reason = strings.TrimSpace(i.Reason)
	err = s.repository.WithInspectionTransaction(ctx, func(tx InspectionTransaction) error {
		old, e := tx.Read(ctx, id, a, "mutate", true)
		if e != nil {
			return e
		}
		if e = validateInspectionUpdate(old, i.Version); e != nil {
			return e
		}
		if old.InspectionTypeID != i.Record.InspectionTypeID {
			return ErrInspectionRequest
		}
		if i.Record.AttributionMode != "" && i.Record.AttributionMode != old.AttributionMode {
			return ErrScopeMismatch
		}
		if i.Record.DepartmentID != "" && i.Record.DepartmentID != old.DepartmentID {
			return ErrScopeMismatch
		}
		i.Record.DepartmentID = old.DepartmentID
		if i.Record.AttributionMode == "" {
			i.Record.AttributionMode = old.AttributionMode
		}
		if err := normalizeInspectionInput(&i.Record); err != nil {
			return err
		}
		if actor.IsMember && old.DepartmentID != i.Record.DepartmentID {
			return ErrScopeMismatch
		}
		if old.HasSubmission && (old.SemesterID != i.Record.SemesterID || old.WeekID != i.Record.WeekID || old.DepartmentID != i.Record.DepartmentID) {
			return ErrRecordNotEditable
		}
		owner := old.CreatedBy
		if actor.MobileOnly {
			owner = actor.ID
		}
		r, e := s.prepare(ctx, tx, i.Record, a, owner, &old)
		if e != nil {
			return e
		}
		r.ID, r.CreatedBy, r.Source, r.ImportBatchID, r.CreatedAt = old.ID, old.CreatedBy, old.Source, old.ImportBatchID, old.CreatedAt
		r.Status, r.HasSubmission, r.HasReportLock = old.Status, old.HasSubmission, old.HasReportLock
		result, e = tx.Save(ctx, r, &old, a)
		if e != nil {
			return e
		}
		return tx.Audit(ctx, m, audit.Entry{Action: audit.ActionInspectionRecordUpdated, ResourceType: "inspectionRecord", ResourceID: id, Before: InspectionAuditSnapshot(old, false), After: InspectionAuditSnapshot(result, false)})
	})
	if err != nil {
		return InspectionRecord{}, err
	}
	return result, nil
}
func (s *RecordService) Delete(ctx context.Context, actor ManualActor, i DeleteAttendanceInput, m audit.Metadata) error {
	if len(i.Items) < 1 || len(i.Items) > 100 || !validMutationReason(i.Reason) {
		return ErrInspectionRequest
	}
	items := append([]VersionedRecord(nil), i.Items...)
	seen := map[string]bool{}
	for n, item := range items {
		id, ok := canonicalDetailID(item.ID)
		if !ok || item.Version < 1 || seen[id] {
			return ErrInspectionRequest
		}
		seen[id] = true
		items[n].ID = id
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	a, err := s.access(ctx, actor)
	if err != nil {
		return err
	}
	m.ActorID = actor.ID
	m.Reason = strings.TrimSpace(i.Reason)
	return s.repository.WithInspectionTransaction(ctx, func(tx InspectionTransaction) error {
		records := make([]InspectionRecord, 0, len(items))
		for _, item := range items {
			r, e := tx.Read(ctx, item.ID, a, "mutate", true)
			if e != nil {
				return e
			}
			if e = validateInspectionMutation(r, item.Version); e != nil {
				return e
			}
			records = append(records, r)
		}
		for _, r := range records {
			if e := tx.Delete(ctx, r, a); e != nil {
				return e
			}
			after := r
			after.RowVersion++
			if e := tx.Audit(ctx, m, audit.Entry{Action: audit.ActionInspectionRecordDeleted, ResourceType: "inspectionRecord", ResourceID: r.ID, Before: InspectionAuditSnapshot(r, false), After: InspectionAuditSnapshot(after, true)}); e != nil {
				return e
			}
		}
		return nil
	})
}

// InspectionAuditSnapshot retains typed business values while redacting user-entered free text.
func InspectionAuditSnapshot(r InspectionRecord, deleted bool) map[string]any {
	raw, _ := json.Marshal(r.Details)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	for _, key := range []string{"remark", "description", "period", "round"} {
		if _, ok := fields[key]; ok {
			fields[key] = json.RawMessage(`"[已脱敏]"`)
		}
	}
	return map[string]any{"details": fields, "semesterId": r.SemesterID, "weekId": r.WeekID, "inspectionTypeId": r.InspectionTypeID, "departmentId": r.DepartmentID, "source": r.Source, "status": r.Status, "rowVersion": r.RowVersion, "importBatchId": r.ImportBatchID, "deleted": deleted}
}

// DecodeStoredInspectionDetails decodes trusted storage without revalidating historical references.
func DecodeStoredInspectionDetails(code string, raw []byte) (InspectionDetails, error) {
	a, ok := detailAdapters[code]
	if !ok {
		return nil, ErrUnknownInspectionType
	}
	v := a.newDetails()
	if err := json.Unmarshal(raw, v); err != nil {
		return nil, err
	}
	return v, nil
}

// InspectionDetailReferences extracts identifiers from the closed model set.
func InspectionDetailReferences(d InspectionDetails) (student, class, course, classroom, dorm, area string, h *HygieneDetails, rooms []string) {
	switch v := d.(type) {
	case *AttendanceDetails:
		student, class, course, classroom = v.StudentID, v.ClassID, v.CourseID, v.ClassroomID
	case *UnattendedClassroomDetails:
		student, class, course, classroom = v.StudentID, v.ClassID, v.CourseID, v.ClassroomID
	case *EveningSelfStudyDetails:
		student, class, classroom = v.StudentID, v.ClassID, v.ClassroomID
	case *MorningAttendanceDetails:
		student, class = v.StudentID, v.ClassID
	case *LateReturnDetails:
		student, class, dorm = v.StudentID, v.ClassID, v.DormitoryID
	case *DormitoryHygieneDetails:
		dorm, h = v.DormitoryID, &v.HygieneDetails
	case *ClassroomHygieneDetails:
		classroom, area, h = v.ClassroomID, v.AreaID, &v.HygieneDetails
	case *PublicDormitoryHygieneDetails:
		area, h, rooms = v.AreaID, &v.HygieneDetails, v.ResponsibleDormitoryIDs
	}
	return
}

// AllowsInspectionScope is evaluated for every responsibility class on writes.
func AllowsInspectionScope(a MutationAccess, scope permission.Scope, owner string) bool {
	if a.Unrestricted {
		return true
	}
	p := (permission.EffectiveResult{Permissions: a.Permissions}).ForDepartment(scope.DepartmentID)
	if owner == "" {
		return p.Allowed(permission.ActionInspectionEnter, scope)
	}
	return (owner == a.ActorID && p.Allowed(permission.ActionInspectionEnter, scope)) || p.Allowed(permission.ActionInspectionManage, scope)
}
