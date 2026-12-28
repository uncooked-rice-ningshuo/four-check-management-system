package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/mobile"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/workflow"
	"github.com/gin-gonic/gin"
)

type mobileBusiness interface {
	MobileWrite(context.Context, mobile.Session, mobile.Request, audit.Metadata) (mobile.Receipt, error)
	MobileTypes(context.Context) ([]mobile.Type, error)
}

func (h *handler) registerMobileBusiness(g *gin.RouterGroup) {
	g.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		a, sid, ok := h.currentMobileAccount(c)
		if !ok {
			c.Abort()
			return
		}
		if c.Request.Method != "GET" && !studentOrigin(c, h.secureCookie) {
			writeError(c, 403, "INVALID_ORIGIN", "请求来源无效")
			c.Abort()
			return
		}
		if _, ok := h.operations.(mobileBusiness); !ok || h.inspections == nil || h.workflow == nil || h.academic == nil || h.permission == nil || h.inspectionContextOptions == nil || h.inspectionOptions == nil || h.morningSchedules == nil {
			writeError(c, 503, "MOBILE_UNAVAILABLE", "移动业务暂不可用")
			c.Abort()
			return
		}
		c.Set("mobileActor", a)
		c.Set("mobileSession", mobile.Session{ActorID: a.ID, SID: sid, Version: a.SessionVersion, AccessExpiresAt: c.GetTime("mobileAccessExpiresAt")})
		c.Next()
	})
	g.GET("/me", h.mobileMe)
	g.GET("/inspections", h.mobileList)
	g.GET("/inspections/:id", h.mobileDetail)
	g.GET("/inspections/:id/edit-options", h.mobileDetail)
	g.GET("/context-options", h.mobileOptions)
	g.GET("/entry-options", h.mobileOptions)
	g.POST("/options/search", h.mobileOptions)
	g.GET("/morning-schedule/:weekId", h.mobileOptions)
	g.GET("/submission-candidates", h.mobileList)
	g.POST("/submission-candidates/search", h.mobileList)
	g.POST("/submission-candidates/verify", h.mobileVerify)
	g.GET("/submissions", h.mobileBatches)
	g.GET("/submissions/:id", h.mobileBatches)
	g.POST("/inspections", h.mobileWrite("CREATE"))
	g.PATCH("/inspections/:id", h.mobileWrite("UPDATE"))
	g.POST("/submissions", h.mobileWrite("SUBMIT"))
	g.POST("/submissions/:id/resubmit", h.mobileWrite("RESUBMIT"))
}

func actorForMobile(c *gin.Context) auth.Account { return c.MustGet("mobileActor").(auth.Account) }
func mobileBody(c *gin.Context, v any) bool {
	b, e := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10))
	return e == nil && mobile.UniqueJSON(b) && json.Unmarshal(b, v) == nil
}

func (h *handler) mobileMe(c *gin.Context) {
	a := actorForMobile(c)
	ctx := c.Request.Context()
	types, err := h.operations.(mobileBusiness).MobileTypes(ctx)
	if err != nil {
		writeInspectionError(c, err)
		return
	}
	current, err := h.academic.CurrentWeek(ctx, time.Now())
	if err != nil {
		writeInspectionError(c, err)
		return
	}
	effective, err := h.permission.Effective(ctx, a.ID)
	if err != nil {
		writeInspectionError(c, err)
		return
	}
	available := []mobile.Type{}
	for _, item := range types {
		var scoped permission.EffectiveResult
		for _, r := range effective.Permissions {
			if r.Scope.InspectionTypeID == "" || r.Scope.InspectionTypeID == item.ID {
				scoped.Permissions = append(scoped.Permissions, r)
			}
		}
		item.CanView = a.IsSuperAdmin || scoped.HasAnyAllowed(permission.ActionInspectionView)
		item.CanEnter = item.WriteEnabled && (a.IsSuperAdmin || scoped.HasAnyAllowed(permission.ActionInspectionEnter))
		item.CanSubmit = item.CanEnter || item.WriteEnabled && scoped.HasAnyAllowed(permission.ActionInspectionManage)
		item.CanReadBatches = item.CanView || scoped.HasAnyAllowed(permission.ActionInspectionEnter) || scoped.HasAnyAllowed(permission.ActionInspectionManage) || scoped.HasAnyAllowed(permission.ActionInspectionReview)
		if item.CanReadBatches || item.CanSubmit {
			available = append(available, item)
		}
	}
	if current != nil {
		current.Note = ""
	}
	c.JSON(200, gin.H{"id": a.ID, "name": a.Name, "systemRole": a.SystemRole, "isSuperAdmin": a.IsSuperAdmin, "departmentIds": append([]string{}, a.DepartmentIDs...), "currentWeek": current, "types": available})
}

func (h *handler) mobileOptions(c *gin.Context) {
	actor := mobile.ManualActor(actorForMobile(c))
	ctx := c.Request.Context()
	var result any
	var err error
	switch {
	case c.Param("weekId") != "":
		schedule, e := h.morningSchedules.Get(ctx, actor, c.Param("weekId"))
		schedule.CanEdit = false
		result, err = gin.H{"plannedDates": schedule.PlannedDates}, e
	case strings.HasSuffix(c.FullPath(), "/context-options"):
		var q inspection.ContextOptionQuery
		if c.ShouldBindQuery(&q) != nil || q.Purpose == "review" {
			err = inspection.ErrInspectionRequest
			break
		}
		result, err = h.inspectionContextOptions.ContextOptions(ctx, actor, q)
	default:
		var q inspection.EntryOptionQuery
		if c.Request.Method == "POST" {
			if !mobileBody(c, &q) {
				err = inspection.ErrInspectionRequest
				break
			}
		} else if c.ShouldBindQuery(&q) != nil || q.Keyword != "" {
			err = inspection.ErrInspectionRequest
			break
		}
		result, err = h.inspectionOptions.EntryOptions(ctx, actor, q)
	}
	if err != nil {
		writeInspectionError(c, err)
		return
	}
	c.JSON(200, result)
}

// Candidates can be visible without ordinary detail permission. Keep the
// selection summary independent of provenance, free text and master-data IDs.
func mobileRecord(r inspection.InspectionRecord, detail bool) (gin.H, error) {
	names := func(items []inspection.EntryOption) string {
		labels := []string{}
		for _, o := range items {
			labels = append(labels, o.Label)
		}
		return strings.Join(labels, "、")
	}
	if r.StudentName == "" {
		r.StudentName = names(r.ResponsibleStudents)
	}
	if r.ClassName == "" {
		r.ClassName = names(r.ResponsibleClasses)
	}
	if r.CurrentDormitoryName == "" {
		r.CurrentDormitoryName = names(r.ResponsibleDormitories)
	}
	item := gin.H{"id": r.ID, "rowVersion": r.RowVersion, "typeCode": r.TypeCode, "inspectionTypeId": r.InspectionTypeID, "status": r.Status, "studentName": r.StudentName, "className": r.ClassName, "currentDormitoryName": r.CurrentDormitoryName, "currentCourseName": r.CurrentCourseName, "currentClassroomName": r.CurrentClassroomName, "canEdit": r.CanEdit, "semesterId": r.SemesterID, "weekId": r.WeekID}
	if detail {
		item["departmentId"] = r.DepartmentID
		item["attributionMode"] = r.AttributionMode
		item["source"] = r.Source
		item["currentDormitoryAreaId"] = r.CurrentDormitoryAreaID
		item["currentDormitoryBuildingId"] = r.CurrentDormitoryBuildingID
		item["currentReasonLabel"] = r.CurrentReasonLabel
		item["details"] = r.Details
	} else {
		var summary struct {
			Date         string  `json:"date"`
			Time         string  `json:"time,omitempty"`
			Period       string  `json:"period,omitempty"`
			Result       string  `json:"result,omitempty"`
			Round        string  `json:"round,omitempty"`
			AbsenceHours float64 `json:"absenceHours,omitempty"`
			AbsenceCount int     `json:"absenceCount,omitempty"`
		}
		b, err := json.Marshal(r.Details)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(b, &summary); err != nil {
			return nil, err
		}
		item["details"] = summary
	}
	return item, nil
}

func (h *handler) mobileDetail(c *gin.Context) {
	read := h.inspections.Detail
	if strings.HasSuffix(c.FullPath(), "/edit-options") {
		service, ok := h.inspections.(interface {
			MobileEditOptions(context.Context, inspection.ManualActor, string) (inspection.InspectionRecord, error)
		})
		if !ok {
			writeError(c, 503, "MOBILE_UNAVAILABLE", "编辑暂不可用")
			return
		}
		read = service.MobileEditOptions
	}
	r, err := read(c.Request.Context(), mobile.ManualActor(actorForMobile(c)), c.Param("id"))
	if err != nil {
		writeInspectionError(c, err)
		return
	}
	item, e := mobileRecord(r, true)
	if e != nil {
		writeInspectionError(c, e)
		return
	}
	c.JSON(200, item)
}
func (h *handler) mobileList(c *gin.Context) {
	a := actorForMobile(c)
	var f inspection.InspectionFilter
	search := c.Request.Method == "POST"
	if search {
		var q struct {
			SemesterID       string `json:"semesterId"`
			WeekID           string `json:"weekId"`
			DepartmentID     string `json:"departmentId"`
			InspectionTypeID string `json:"inspectionTypeId"`
			ClassID          string `json:"classId"`
			Keyword          string `json:"keyword"`
			Page             int    `json:"page"`
			PageSize         int    `json:"pageSize"`
		}
		if !mobileBody(c, &q) || strings.TrimSpace(q.Keyword) == "" {
			writeInspectionError(c, inspection.ErrInspectionRequest)
			return
		}
		f = inspection.InspectionFilter{SemesterID: q.SemesterID, WeekID: q.WeekID, InspectionTypeID: q.InspectionTypeID, DepartmentID: q.DepartmentID, ClassID: q.ClassID, Keyword: q.Keyword, Page: q.Page, PageSize: q.PageSize}
	} else if c.ShouldBindQuery(&f) != nil || f.Keyword != "" || f.StudentName != "" || f.StudentNumber != "" || f.ClassName != "" || f.ImportBatchID != "" {
		writeInspectionError(c, inspection.ErrInspectionRequest)
		return
	}
	f.SubmissionCandidatesOnly = search || strings.HasSuffix(c.FullPath(), "/submission-candidates")
	if f.SubmissionCandidatesOnly {
		if f.DepartmentID == "" || f.SemesterID == "" || f.WeekID == "" || f.InspectionTypeID == "" || !validSubmissionDestination(a, f.DepartmentID) {
			writeInspectionError(c, inspection.ErrScopeMismatch)
			return
		}
		f.Status = inspection.RecordStatusDraft
	}
	page, e := h.inspections.List(c.Request.Context(), mobile.ManualActor(a), f)
	if e != nil {
		writeInspectionError(c, e)
		return
	}
	items := make([]gin.H, 0, len(page.Items))
	for _, r := range page.Items {
		item, e := mobileRecord(r, false)
		if e != nil {
			writeInspectionError(c, e)
			return
		}
		items = append(items, item)
	}
	c.JSON(200, gin.H{"items": items, "total": page.Total, "page": page.Page, "pageSize": page.PageSize})
}

func (h *handler) mobileVerify(c *gin.Context) {
	var q struct {
		Scope   workflow.Scope             `json:"scope"`
		Records []workflow.VersionedRecord `json:"records"`
	}
	if !mobileBody(c, &q) || len(q.Records) < 1 || len(q.Records) > 100 || !mobile.ValidID(q.Scope.SemesterID) || !mobile.ValidID(q.Scope.WeekID) || !mobile.ValidID(q.Scope.InspectionTypeID) {
		writeInspectionError(c, inspection.ErrInspectionRequest)
		return
	}
	a := actorForMobile(c)
	if q.Scope.DepartmentID == "" {
		q.Scope.DepartmentID = inspection.CollegeDepartmentOptionID
	}
	if !validSubmissionDestination(a, q.Scope.DepartmentID) {
		writeInspectionError(c, inspection.ErrScopeMismatch)
		return
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, r := range q.Records {
		if seen[r.ID] || !mobile.ValidID(r.ID) || r.Version < 1 {
			writeInspectionError(c, inspection.ErrInspectionRequest)
			return
		}
		seen[r.ID] = true
		ids = append(ids, r.ID)
	}
	page, e := h.inspections.List(c.Request.Context(), mobile.ManualActor(a), inspection.InspectionFilter{IDs: strings.Join(ids, ","), PageSize: 100, SubmissionCandidatesOnly: true, SemesterID: q.Scope.SemesterID, WeekID: q.Scope.WeekID, DepartmentID: q.Scope.DepartmentID, InspectionTypeID: q.Scope.InspectionTypeID})
	if e != nil {
		writeInspectionError(c, e)
		return
	}
	summaries := map[string]gin.H{}
	versions := map[string]int{}
	for _, r := range page.Items {
		versions[r.ID] = r.RowVersion
		summaries[r.ID], e = mobileRecord(r, false)
		if e != nil {
			writeInspectionError(c, e)
			return
		}
	}
	items := []gin.H{}
	for _, r := range q.Records {
		items = append(items, gin.H{"id": r.ID, "version": versions[r.ID], "eligible": versions[r.ID] == r.Version, "summary": summaries[r.ID]})
	}
	c.JSON(200, gin.H{"items": items})
}

func mobileBatchSummary(r workflow.Submission, detail bool) gin.H {
	out := gin.H{"id": r.ID, "scope": r.Scope, "semesterName": r.SemesterName, "weekNo": r.WeekNo, "departmentName": r.DepartmentName, "status": r.Status, "rowVersion": r.RowVersion, "revisionNo": r.RevisionNo, "submittedAt": r.SubmittedAt, "returnReason": r.ReturnReason, "recordCount": len(r.RecordIDs)}
	if detail {
		out["records"] = r.Records
		out["revisions"] = r.Revisions
	}
	return out
}
func (h *handler) mobileBatches(c *gin.Context) {
	a := actorForMobile(c)
	actor := workflow.Actor{ID: a.ID, IsSuperAdmin: a.IsSuperAdmin, MobileOnly: true}
	ctx := c.Request.Context()
	if id := c.Param("id"); id != "" {
		r, e := h.workflow.Detail(ctx, actor, id)
		if e != nil {
			writeWorkflowReadError(c, e)
			return
		}
		c.JSON(200, mobileBatchSummary(r, true))
		return
	}
	var q workflow.ListQuery
	if c.ShouldBindQuery(&q) != nil {
		writeWorkflowReadError(c, workflow.ErrInvalidSubmit)
		return
	}
	page, e := h.workflow.List(ctx, actor, q)
	if e != nil {
		writeWorkflowReadError(c, e)
		return
	}
	items := make([]gin.H, 0, len(page.Items))
	for _, r := range page.Items {
		items = append(items, mobileBatchSummary(r, false))
	}
	c.JSON(200, gin.H{"items": items, "total": page.Total, "page": page.Page, "pageSize": page.PageSize})
}

func (h *handler) mobileWrite(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body map[string]json.RawMessage
		var key string
		if !mobileBody(c, &body) || json.Unmarshal(body["operationKey"], &key) != nil {
			writeInspectionError(c, inspection.ErrInspectionRequest)
			return
		}
		delete(body, "operationKey")
		payload, e := json.Marshal(body)
		if e != nil {
			writeInspectionError(c, inspection.ErrInspectionRequest)
			return
		}
		req := mobile.Request{OperationKey: key, Operation: kind, TargetID: c.Param("id"), Payload: payload}
		r, e := h.operations.(mobileBusiness).MobileWrite(c.Request.Context(), c.MustGet("mobileSession").(mobile.Session), req, requestMetadata(c, ""))
		switch {
		case e == nil:
			c.JSON(200, r)
		case errors.Is(e, mobile.ErrInvalid), errors.Is(e, workflow.ErrInvalidSubmit):
			writeInspectionError(c, inspection.ErrInspectionRequest)
		case errors.Is(e, mobile.ErrSession):
			writeError(c, 401, "UNAUTHENTICATED", "请重新登录")
		case errors.Is(e, mobile.ErrClosed):
			writeError(c, 403, "MOBILE_WRITE_DISABLED", "该检查暂未开放移动写入")
		case errors.Is(e, mobile.ErrConflict):
			writeError(c, 409, "OPERATION_KEY_CONFLICT", "请核对原操作")
		case errors.Is(e, workflow.ErrSubmissionScope):
			writeInspectionError(c, inspection.ErrScopeMismatch)
		case errors.Is(e, workflow.ErrRecordUnavailable), errors.Is(e, workflow.ErrSubmissionMissing):
			writeError(c, 404, "NOT_FOUND", "记录不可用，请到管理网页核对")
		case errors.Is(e, workflow.ErrVersionConflict):
			writeInspectionError(c, inspection.ErrRecordVersionConflict)
		case errors.Is(e, workflow.ErrInvalidTransition):
			writeError(c, 409, "INVALID_SUBMISSION_STATE", "提交状态已变化，请重新核对")
		default:
			writeInspectionError(c, e)
		}
	}
}
