package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"four-check-management-system/server/internal/studentauth"
	"github.com/gin-gonic/gin"
)

func studentAdminError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, studentauth.ErrInvalidInput):
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "请检查查询条件或操作信息")
	case errors.Is(err, studentauth.ErrVersionConflict):
		var conflict studentauth.VersionConflict
		if errors.As(err, &conflict) {
			c.JSON(http.StatusConflict, gin.H{"code": "VERSION_CONFLICT", "message": "账号已变化，整批未执行，请刷新后重新选择", "details": []gin.H{{"path": fmt.Sprintf("targets[%d]", conflict.Index), "code": "STALE_VERSION", "message": "该账号已变化"}}})
			return
		}
		writeError(c, http.StatusConflict, "VERSION_CONFLICT", "账号已变化，整批未执行，请刷新后重试")
	default:
		writeError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "服务暂时不可用，请稍后重试")
	}
}
func (h *handler) listStudentAccounts(c *gin.Context) {
	if h.studentAdmin == nil {
		writeError(c, 503, "STUDENT_AUTH_UNAVAILABLE", "学生账号服务暂不可用")
		return
	}
	if c.Query("studentNo") != "" || c.Query("name") != "" {
		studentAdminError(c, studentauth.ErrInvalidInput)
		return
	}
	page, size := 1, 20
	var err error
	if c.Query("page") != "" {
		page, err = strconv.Atoi(c.Query("page"))
		if err != nil {
			studentAdminError(c, studentauth.ErrInvalidInput)
			return
		}
	}
	if c.Query("pageSize") != "" {
		size, err = strconv.Atoi(c.Query("pageSize"))
		if err != nil {
			studentAdminError(c, studentauth.ErrInvalidInput)
			return
		}
	}
	p, err := h.studentAdmin.List(c, studentauth.AccountFilter{Page: page, PageSize: size, Sort: c.Query("sort"), GradeID: c.Query("gradeId"), MajorID: c.Query("majorId"), ClassID: c.Query("classId"), AccountStatus: c.Query("accountStatus")})
	if err != nil {
		studentAdminError(c, err)
		return
	}
	c.JSON(200, p)
}
func (h *handler) updateStudentAccounts(c *gin.Context) {
	if h.studentAdmin == nil {
		writeError(c, 503, "STUDENT_AUTH_UNAVAILABLE", "学生账号服务暂不可用")
		return
	}
	actor, ok := h.currentAccount(c)
	if !ok {
		return
	}
	var in struct {
		Targets []studentauth.AccountTarget `json:"targets"`
		Status  string                      `json:"status"`
		Reason  string                      `json:"reason"`
	}
	if !bind(c, &in) {
		return
	}
	if err := h.studentAdmin.SetStatus(c, actor.ID, in.Targets, in.Status, in.Reason); err != nil {
		studentAdminError(c, err)
		return
	}
	c.Status(204)
}
func (h *handler) resetStudentAccount(c *gin.Context) {
	if h.studentAdmin == nil {
		writeError(c, 503, "STUDENT_AUTH_UNAVAILABLE", "学生账号服务暂不可用")
		return
	}
	actor, ok := h.currentAccount(c)
	if !ok {
		return
	}
	var in struct {
		Version int64  `json:"version"`
		Reason  string `json:"reason"`
	}
	if !bind(c, &in) {
		return
	}
	if err := h.studentAdmin.Reset(c, actor.ID, studentauth.AccountTarget{AccountID: c.Param("id"), Version: in.Version}, in.Reason); err != nil {
		studentAdminError(c, err)
		return
	}
	c.Status(204)
}

func (h *handler) studentAccountOptions(c *gin.Context) {
	if h.studentAdmin == nil {
		writeError(c, 503, "STUDENT_AUTH_UNAVAILABLE", "学生账号服务暂不可用")
		return
	}
	options, err := h.studentAdmin.Options(c)
	if err != nil {
		studentAdminError(c, err)
		return
	}
	c.JSON(200, options)
}

func (h *handler) searchStudentAccounts(c *gin.Context) {
	if h.studentAdmin == nil {
		writeError(c, 503, "STUDENT_AUTH_UNAVAILABLE", "学生账号服务暂不可用")
		return
	}
	var filter studentauth.AccountFilter
	if !bind(c, &filter) {
		return
	}
	result, err := h.studentAdmin.List(c, filter)
	if err != nil {
		studentAdminError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
