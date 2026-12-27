package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"four-check-management-system/server/internal/mobile"
	"github.com/gin-gonic/gin"
)

type mobileOperations interface {
	QueryMobileOperation(context.Context, mobile.Session, string) (mobile.Receipt, error)
	ResolveMobileOperation(context.Context, mobile.Session, mobile.Request) (mobile.Receipt, error)
}

func (h *handler) registerMobileOperations(g *gin.RouterGroup) {
	limiter := &studentRateLimiter{entries: map[string][]time.Time{}}
	g.GET("/operations/:operationKey", func(c *gin.Context) {
		if !limiter.allow("query:"+c.ClientIP(), time.Now(), 600) {
			writeError(c, 429, "RATE_LIMITED", "查询过于频繁，请稍后重试")
			return
		}
		h.mobileOperation(c)
	})
	g.POST("/operations/resolve", h.mobileOperation)
}

func (h *handler) mobileOperation(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	a, sid, ok := h.currentMobileAccount(c)
	if !ok {
		return
	}
	if h.operations == nil {
		writeError(c, 503, "MOBILE_RECOVERY_UNAVAILABLE", "查询服务暂不可用，请保留原操作")
		return
	}
	session := mobile.Session{AccessExpiresAt: c.GetTime("mobileAccessExpiresAt"), ActorID: a.ID, SID: sid, Version: a.SessionVersion}
	var r mobile.Receipt
	var err error
	if c.Request.Method == http.MethodGet {
		r, err = h.operations.QueryMobileOperation(c.Request.Context(), session, c.Param("operationKey"))
	} else {
		if !studentOrigin(c, h.secureCookie) {
			writeError(c, 403, "INVALID_ORIGIN", "请求来源无效")
			return
		}
		var req mobile.Request
		raw, readErr := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10))
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if readErr != nil || !mobile.UniqueJSON(raw) || dec.Decode(&req) != nil {
			err = mobile.ErrInvalid
		} else {
			r, err = h.operations.ResolveMobileOperation(c.Request.Context(), session, req)
		}
	}
	switch {
	case err == nil:
		c.JSON(200, r)
	case errors.Is(err, mobile.ErrMissing):
		writeError(c, 404, "NOT_FOUND", "暂未查到操作结果，请保留原操作")
	case errors.Is(err, mobile.ErrSession):
		writeError(c, 401, "UNAUTHENTICATED", "登录状态已失效")
	case errors.Is(err, mobile.ErrInvalid):
		writeError(c, 400, "INVALID_REQUEST", "请核对原操作参数")
	case errors.Is(err, mobile.ErrConflict):
		writeError(c, 409, "OPERATION_KEY_CONFLICT", "操作与原请求不一致，请核对")
	case errors.Is(err, mobile.ErrQuota):
		writeError(c, 429, "RESOLVE_LIMIT", "已达到结束尝试的限额，请保留原操作并查询")
	default:
		writeError(c, 503, "OPERATION_UNKNOWN", "结果尚未确认，请保留原操作并稍后查询")
	}
}
