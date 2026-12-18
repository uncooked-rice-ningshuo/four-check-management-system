package httpapi

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"four-check-management-system/server/internal/documentpreview"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"four-check-management-system/server/internal/studentauth"
	"four-check-management-system/server/internal/studentremoval"
	"github.com/gin-gonic/gin"
)

// studentRateLimiter bounds attempts per source without recording credentials.
type studentRateLimiter struct {
	mu      sync.Mutex
	entries map[string][]time.Time
}

func (l *studentRateLimiter) allow(key string, now time.Time, limit int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, attempts := range l.entries {
		if len(attempts) == 0 || now.Sub(attempts[len(attempts)-1]) > time.Minute {
			delete(l.entries, k)
		}
	}
	attempts := l.entries[key]
	kept := attempts[:0]
	for _, at := range attempts {
		if now.Sub(at) < time.Minute {
			kept = append(kept, at)
		}
	}
	if len(kept) >= limit {
		return false
	}
	l.entries[key] = append(kept, now)
	return true
}
func studentOrigin(c *gin.Context, secure bool) bool {
	origin := c.GetHeader("Origin")
	u, err := url.Parse(origin)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host == c.Request.Host && u.User == nil && (!secure || u.Scheme == "https")
}
func maskStudent(s string, keep int) string {
	r := []rune(s)
	if len(r) <= keep {
		return strings.Repeat("*", len(r))
	}
	return strings.Repeat("*", len(r)-keep) + string(r[len(r)-keep:])
}
func studentProfileResponse(p studentauth.Principal) gin.H {
	return gin.H{"name": maskStudent(p.Name, 1), "studentNo": maskStudent(p.StudentNo, 4), "status": p.Status,
		"gender": p.Gender, "grade": p.Grade, "major": p.Major, "className": p.ClassName}
}

func registerStudentRoutes(v1 *gin.RouterGroup, svc *studentauth.Service, removal *studentremoval.Service, secure bool, docs ...*documentpreview.Service) {
	if len(docs) > 0 && docs[0] != nil {
		registerDocuments(v1.Group("/public"), docs[0], nil)
	}
	if svc == nil {
		disabled := v1.Group("/student")
		unavailable := func(c *gin.Context) {
			writeError(c, http.StatusServiceUnavailable, "STUDENT_AUTH_UNAVAILABLE", "学生账号服务暂不可用")
		}
		disabled.GET("/me", unavailable)
		disabled.GET("/records", unavailable)
		disabled.GET("/removal-attachments/:id", unavailable)
		disabled.POST("/removal-attachments", unavailable)
		disabled.POST("/removal-applications", unavailable)
		disabled.POST("/removal-applications/:id/resubmit", unavailable)
		disabled.POST("/removal-applications/:id/withdraw", unavailable)
		for _, path := range []string{"/auth/activate", "/auth/login", "/auth/refresh", "/auth/logout", "/auth/change-password"} {
			disabled.POST(path, unavailable)
		}
		return
	}
	limiter := &studentRateLimiter{entries: map[string][]time.Time{}}
	group := v1.Group("/student")
	group.Use(func(c *gin.Context) {
		if c.Request.Method != "GET" && !studentOrigin(c, secure) {
			writeError(c, http.StatusForbidden, "INVALID_ORIGIN", "请求来源无效")
			c.Abort()
			return
		}
		c.Next()
	})
	cookie := func(c *gin.Context, t studentauth.Tokens) {
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("student_refresh_token", t.RefreshToken, int(time.Until(t.RefreshExpiresAt).Seconds()), "/api/v1/student/auth", "", secure, true)
	}
	clear := func(c *gin.Context) {
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("student_refresh_token", "", -1, "/api/v1/student/auth", "", secure, true)
	}
	fail := func(c *gin.Context, e error) {
		if errors.Is(e, studentauth.ErrInvalidCredentials) || errors.Is(e, studentauth.ErrInvalidSession) {
			writeError(c, 401, "STUDENT_AUTH_FAILED", "账号或凭据无效")
		} else if errors.Is(e, studentauth.ErrInvalidInput) {
			writeError(c, 400, "INVALID_REQUEST", "请检查填写的信息和密码要求")
		} else {
			writeError(c, 500, "INTERNAL_ERROR", "服务暂时不可用，请稍后重试")
		}
	}
	principal := func(c *gin.Context) (studentauth.Principal, bool) {
		raw := c.GetHeader("Authorization")
		if !strings.HasPrefix(raw, "Bearer ") {
			fail(c, studentauth.ErrInvalidSession)
			return studentauth.Principal{}, false
		}
		p, e := svc.Authenticate(c.Request.Context(), strings.TrimPrefix(raw, "Bearer "))
		if e != nil {
			fail(c, e)
			return p, false
		}
		return p, true
	}
	group.POST("/auth/activate", func(c *gin.Context) {
		if !limiter.allow("ip:"+c.ClientIP(), time.Now(), 120) {
			writeError(c, 429, "RATE_LIMITED", "请求过于频繁，请稍后再试")
			return
		}
		var in struct {
			StudentNo       string `json:"studentNo"`
			Name            string `json:"name"`
			Password        string `json:"password"`
			ConfirmPassword string `json:"confirmPassword"`
		}
		if !bind(c, &in) {
			return
		}
		identifier := sha256.Sum256([]byte(strings.TrimSpace(in.StudentNo)))
		if !limiter.allow(fmt.Sprintf("account:%s:%x", c.ClientIP(), identifier), time.Now(), 10) {
			writeError(c, 429, "RATE_LIMITED", "请求过于频繁，请稍后再试")
			return
		}
		if in.Password != in.ConfirmPassword {
			fail(c, studentauth.ErrInvalidInput)
			return
		}
		if e := svc.Activate(c.Request.Context(), in.StudentNo, in.Name, in.Password); e != nil {
			fail(c, e)
			return
		}
		c.Status(204)
	})
	group.POST("/auth/login", func(c *gin.Context) {
		if !limiter.allow("ip:"+c.ClientIP(), time.Now(), 120) {
			writeError(c, 429, "RATE_LIMITED", "请求过于频繁，请稍后再试")
			return
		}
		var in struct {
			StudentNo string `json:"studentNo"`
			Password  string `json:"password"`
		}
		if !bind(c, &in) {
			return
		}
		identifier := sha256.Sum256([]byte(strings.TrimSpace(in.StudentNo)))
		if !limiter.allow(fmt.Sprintf("account:%s:%x", c.ClientIP(), identifier), time.Now(), 10) {
			writeError(c, 429, "RATE_LIMITED", "请求过于频繁，请稍后再试")
			return
		}
		tokens, e := svc.Login(c.Request.Context(), in.StudentNo, in.Password)
		if e != nil {
			fail(c, e)
			return
		}
		cookie(c, tokens)
		c.JSON(200, gin.H{"accessToken": tokens.AccessToken, "mustChangePassword": tokens.MustChangePassword})
	})
	group.POST("/auth/refresh", func(c *gin.Context) {
		if !limiter.allow("ip:"+c.ClientIP(), time.Now(), 120) {
			writeError(c, 429, "RATE_LIMITED", "请求过于频繁，请稍后再试")
			return
		}
		raw, e := c.Cookie("student_refresh_token")
		if e != nil {
			fail(c, studentauth.ErrInvalidSession)
			return
		}
		tokens, e := svc.Refresh(c.Request.Context(), raw)
		if e != nil {
			fail(c, e)
			return
		}
		cookie(c, tokens)
		c.JSON(200, gin.H{"accessToken": tokens.AccessToken, "mustChangePassword": tokens.MustChangePassword})
	})
	group.POST("/auth/logout", func(c *gin.Context) {
		raw, _ := c.Cookie("student_refresh_token")
		sessionID := ""
		if header := c.GetHeader("Authorization"); strings.HasPrefix(header, "Bearer ") {
			if p, err := svc.Authenticate(c.Request.Context(), strings.TrimPrefix(header, "Bearer ")); err == nil {
				sessionID = p.SessionID
			}
		}
		if e := svc.Logout(c.Request.Context(), raw, sessionID); e != nil {
			fail(c, e)
			return
		}
		clear(c)
		c.Status(204)
	})
	if len(docs) > 0 && docs[0] != nil {
		registerDocuments(group, docs[0], principal)
	}
	group.GET("/records", func(c *gin.Context) {
		p, ok := principal(c)
		if !ok {
			return
		}
		if p.MustChangePassword {
			writeError(c, 403, "PASSWORD_CHANGE_REQUIRED", "请先修改密码")
			return
		}
		if removal == nil {
			writeError(c, 503, "STUDENT_RECORDS_UNAVAILABLE", "记录服务暂不可用")
			return
		}
		page, size := 1, 25
		if raw := c.Query("page"); raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil {
				writeError(c, 400, "INVALID_REQUEST", "分页参数无效")
				return
			}
			page = n
		}
		if raw := c.Query("pageSize"); raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil {
				writeError(c, 400, "INVALID_REQUEST", "分页参数无效")
				return
			}
			size = n
		}
		result, e := removal.Records(c.Request.Context(), p.StudentID, page, size, c.Query("finalized") == "true")
		if errors.Is(e, studentremoval.ErrInvalidRequest) {
			writeError(c, 400, "INVALID_REQUEST", "分页参数无效")
			return
		}
		if e != nil {
			writeError(c, 500, "STUDENT_RECORDS_FAILED", "记录读取失败，请重试")
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(200, result)
	})
	removalError := func(c *gin.Context, err error) {
		switch {
		case errors.Is(err, studentremoval.ErrInvalidRequest):
			writeError(c, 400, "INVALID_REMOVAL_REQUEST", "请检查申请信息和材料")
		case errors.Is(err, studentremoval.ErrConflict):
			writeError(c, 409, "REMOVAL_VERSION_CONFLICT", "公示版本或申请状态已变化，请刷新后核对")
		case errors.Is(err, studentremoval.ErrNotFound):
			writeError(c, 404, "REMOVAL_NOT_FOUND", "未找到申请")
		default:
			writeError(c, 500, "REMOVAL_FAILED", "申请操作失败，请稍后重试")
		}
	}
	submit := func(c *gin.Context) {
		p, ok := principal(c)
		if !ok {
			return
		}
		if p.MustChangePassword {
			writeError(c, 403, "PASSWORD_CHANGE_REQUIRED", "请先修改密码")
			return
		}
		if removal == nil {
			writeError(c, 503, "STUDENT_RECORDS_UNAVAILABLE", "记录服务暂不可用")
			return
		}
		var in studentremoval.SubmitInput
		if !bind(c, &in) {
			return
		}
		result, e := removal.Submit(c.Request.Context(), p.StudentID, p.ID, c.Param("id"), c.GetHeader("Idempotency-Key"), in)
		if e != nil {
			removalError(c, e)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(200, result)
	}
	group.POST("/removal-attachments", func(c *gin.Context) {
		p, ok := principal(c)
		if !ok {
			return
		}
		if p.MustChangePassword {
			writeError(c, 403, "PASSWORD_CHANGE_REQUIRED", "请先修改密码")
			return
		}
		if removal == nil {
			writeError(c, 503, "STUDENT_RECORDS_UNAVAILABLE", "记录服务暂不可用")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, (5<<20)+(64<<10))
		file, e := c.FormFile("file")
		if e != nil {
			writeError(c, 400, "INVALID_REMOVAL_REQUEST", "请选择不超过 5 MiB 的图片")
			return
		}
		stream, e := file.Open()
		if e != nil {
			writeError(c, 400, "INVALID_REMOVAL_REQUEST", "图片读取失败")
			return
		}
		defer stream.Close()
		result, e := removal.Upload(c.Request.Context(), p.StudentID, p.ID, stream)
		if e != nil {
			removalError(c, e)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(200, result)
	})
	group.GET("/removal-attachments/:id", func(c *gin.Context) {
		p, ok := principal(c)
		if !ok {
			return
		}
		if p.MustChangePassword {
			writeError(c, 403, "PASSWORD_CHANGE_REQUIRED", "请先修改密码")
			return
		}
		if removal == nil {
			writeError(c, 503, "STUDENT_RECORDS_UNAVAILABLE", "记录服务暂不可用")
			return
		}
		stream, mime, e := removal.ReadAttachment(c.Request.Context(), p.StudentID, p.ID, c.Param("id"))
		if e != nil {
			removalError(c, e)
			return
		}
		defer stream.Close()
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Type", mime)
		if _, e = io.Copy(c.Writer, stream); e != nil {
			c.Error(e)
		}
	})
	group.POST("/removal-applications", submit)
	group.POST("/removal-applications/:id/resubmit", submit)
	group.POST("/removal-applications/:id/withdraw", func(c *gin.Context) {
		p, ok := principal(c)
		if !ok {
			return
		}
		if p.MustChangePassword {
			writeError(c, 403, "PASSWORD_CHANGE_REQUIRED", "请先修改密码")
			return
		}
		if removal == nil {
			writeError(c, 503, "STUDENT_RECORDS_UNAVAILABLE", "记录服务暂不可用")
			return
		}
		var in struct {
			Version int `json:"version"`
		}
		if !bind(c, &in) {
			return
		}
		if e := removal.Withdraw(c.Request.Context(), p.StudentID, p.ID, c.Param("id"), in.Version); e != nil {
			removalError(c, e)
			return
		}
		c.Status(204)
	})
	group.GET("/me", func(c *gin.Context) {
		p, ok := principal(c)
		if !ok {
			return
		}
		if p.MustChangePassword {
			writeError(c, 403, "PASSWORD_CHANGE_REQUIRED", "请先修改密码")
			return
		}
		c.Header("Cache-Control", "private, no-store")
		if c.Query("reveal") == "studentNo" {
			c.JSON(200, gin.H{"fullStudentNo": p.StudentNo})
			return
		}
		c.JSON(200, studentProfileResponse(p))
	})
	group.POST("/auth/change-password", func(c *gin.Context) {
		if !limiter.allow("ip:"+c.ClientIP(), time.Now(), 120) {
			writeError(c, 429, "RATE_LIMITED", "请求过于频繁，请稍后再试")
			return
		}
		p, ok := principal(c)
		if !ok {
			return
		}
		var in struct {
			CurrentPassword string `json:"currentPassword"`
			NewPassword     string `json:"newPassword"`
			ConfirmPassword string `json:"confirmPassword"`
		}
		if !bind(c, &in) {
			return
		}
		if in.NewPassword != in.ConfirmPassword {
			fail(c, studentauth.ErrInvalidInput)
			return
		}
		if e := svc.ChangePassword(c.Request.Context(), p, in.CurrentPassword, in.NewPassword); e != nil {
			fail(c, e)
			return
		}
		clear(c)
		c.Status(204)
	})
}
