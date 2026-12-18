package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/studentremoval"
	"github.com/gin-gonic/gin"
)

func (h *handler) removalActor(c *gin.Context) (auth.Account, bool) {
	a, ok := h.reportActor(c)
	if !ok {
		return a, false
	}
	if h.studentRemovalManagement == nil {
		writeError(c, 503, "STUDENT_REMOVAL_UNAVAILABLE", "销记录服务暂不可用")
		return a, false
	}
	return a, true
}
func writeRemovalError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, studentremoval.ErrInvalidRequest):
		writeError(c, 400, "INVALID_REMOVAL_REQUEST", "请检查申请信息")
	case errors.Is(err, studentremoval.ErrForbidden):
		writeError(c, 403, "FORBIDDEN_SCOPE", "无权办理该操作")
	case errors.Is(err, studentremoval.ErrConflict):
		writeError(c, 409, "REMOVAL_VERSION_CONFLICT", "记录、材料或通报已变化，请刷新后重新核对")
	case errors.Is(err, studentremoval.ErrNotFound):
		writeError(c, 404, "REMOVAL_NOT_FOUND", "未找到申请或通报")
	default:
		writeError(c, 500, "REMOVAL_FAILED", "操作失败，请稍后重试")
	}
}
func (h *handler) publishStudentReport(c *gin.Context) {
	a, ok := h.removalActor(c)
	if !ok {
		return
	}
	var in studentremoval.PublishInput
	if !bind(c, &in) {
		return
	}
	if err := h.studentRemovalManagement.Publish(c, a.ID, c.Param("id"), in, requestMetadata(c, "")); err != nil {
		writeRemovalError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
func (h *handler) listStudentRemovals(c *gin.Context) {
	a, ok := h.removalActor(c)
	if !ok {
		return
	}
	page, size := 1, 20
	var err error
	if c.Query("page") != "" {
		page, err = strconv.Atoi(c.Query("page"))
		if err != nil {
			writeRemovalError(c, studentremoval.ErrInvalidRequest)
			return
		}
	}
	if c.Query("pageSize") != "" {
		size, err = strconv.Atoi(c.Query("pageSize"))
		if err != nil {
			writeRemovalError(c, studentremoval.ErrInvalidRequest)
			return
		}
	}
	filter := studentremoval.ReviewFilter{Page: page, PageSize: size, Status: c.Query("status"), TypeCode: c.Query("type"), ClassID: c.Query("classId"), ApplicationID: c.Query("applicationId")}
	if c.Request.Method == http.MethodPost && !bind(c, &filter) {
		return
	}
	out, err := h.studentRemovalManagement.List(c, a.ID, c.Param("id"), filter)
	if err != nil {
		writeRemovalError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, out)
}
func (h *handler) approveStudentRemoval(c *gin.Context) { h.decideStudentRemoval(c, "approve") }
func (h *handler) rejectStudentRemoval(c *gin.Context)  { h.decideStudentRemoval(c, "reject") }
func (h *handler) decideStudentRemoval(c *gin.Context, action string) {
	a, ok := h.removalActor(c)
	if !ok {
		return
	}
	var in studentremoval.DecisionInput
	if !bind(c, &in) {
		return
	}
	err := h.studentRemovalManagement.Decide(c, a.ID, c.Param("id"), c.Param("applicationId"), action, in, requestMetadata(c, in.Reason))
	if err != nil {
		writeRemovalError(c, err)
		return
	}
	c.Status(204)
}
func (h *handler) readStaffRemovalAttachment(c *gin.Context) {
	a, ok := h.removalActor(c)
	if !ok {
		return
	}
	stream, mime, err := h.studentRemovalManagement.ReadAttachment(c, a.ID, c.Param("id"), c.Param("attachmentId"), requestMetadata(c, ""))
	if err != nil {
		writeRemovalError(c, err)
		return
	}
	defer stream.Close()
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", mime)
	if _, err = io.Copy(c.Writer, stream); err != nil {
		c.Error(err)
	}
}

func (h *handler) studentRemovalWeeks(c *gin.Context) {
	a, ok := h.removalActor(c)
	if !ok {
		return
	}
	items, err := h.studentRemovalManagement.Weeks(c, a.ID)
	if err != nil {
		writeRemovalError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"items": items})
}
