package httpapi

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"four-check-management-system/server/internal/auth"
	"github.com/gin-gonic/gin"
)

func registerMobileAuth(v1 *gin.RouterGroup, h *handler) {
	g := v1.Group("/mobile/auth")
	g.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		}
		if h.mobileAuth == nil {
			writeError(c, 503, "MOBILE_AUTH_UNAVAILABLE", "移动认证暂不可用")
			c.Abort()
			return
		}
		if c.Request.Method != http.MethodGet && !studentOrigin(c, h.secureCookie) {
			writeError(c, 403, "INVALID_ORIGIN", "请求来源无效")
			c.Abort()
			return
		}
		c.Next()
	})
	cookie := func(c *gin.Context, token auth.Tokens) {
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("mobile_refresh_token", token.RefreshToken, int(time.Until(token.RefreshExpiresAt).Seconds()), "/api/v1/mobile/auth", "", h.secureCookie, true)
	}
	clear := func(c *gin.Context) {
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("mobile_refresh_token", "", -1, "/api/v1/mobile/auth", "", h.secureCookie, true)
	}
	fail := func(c *gin.Context, err error) {
		switch {
		case errors.Is(err, auth.ErrSessionEvicted):
			writeError(c, 401, "SESSION_EVICTED", "账号已在其他设备登录")
		case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrInvalidRefreshToken), errors.Is(err, auth.ErrInvalidAccessToken):
			writeError(c, 401, "UNAUTHENTICATED", "账号或登录状态无效")
		case errors.Is(err, auth.ErrInvalidInput):
			writeError(c, 400, "INVALID_REQUEST", "请检查填写的信息")
		case errors.Is(err, auth.ErrVersionConflict):
			writeError(c, 409, "VERSION_CONFLICT", "账号状态已变化，请重新登录")
		default:
			writeAuthServiceError(c, err)
		}
	}
	limiter := &studentRateLimiter{entries: map[string][]time.Time{}}
	g.POST("/login", func(c *gin.Context) {
		if !limiter.allow("ip:"+c.ClientIP(), time.Now(), 120) {
			writeError(c, 429, "RATE_LIMITED", "登录过于频繁，请稍后重试")
			return
		}
		var in struct {
			LoginName string `json:"loginName"`
			Password  string `json:"password"`
		}
		if c.ShouldBindJSON(&in) != nil {
			writeError(c, 400, "INVALID_REQUEST", "请输入账号和密码")
			return
		}
		identifier := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(in.LoginName))))
		if !limiter.allow(fmt.Sprintf("account:%s:%x", c.ClientIP(), identifier), time.Now(), 10) {
			writeError(c, 429, "RATE_LIMITED", "登录过于频繁，请稍后重试")
			return
		}
		t, e := h.mobileAuth.Login(c.Request.Context(), in.LoginName, in.Password)
		if e != nil {
			fail(c, e)
			return
		}
		cookie(c, t)
		c.JSON(200, gin.H{"accessToken": t.AccessToken, "expiresAt": t.AccessExpiresAt})
	})
	g.POST("/refresh", func(c *gin.Context) {
		raw, e := c.Cookie("mobile_refresh_token")
		if e != nil {
			fail(c, auth.ErrInvalidRefreshToken)
			return
		}
		t, e := h.mobileAuth.Refresh(c.Request.Context(), raw)
		if e != nil {
			if errors.Is(e, auth.ErrInvalidRefreshToken) || errors.Is(e, auth.ErrSessionEvicted) {
				clear(c)
			}
			fail(c, e)
			return
		}
		cookie(c, t)
		c.JSON(200, gin.H{"accessToken": t.AccessToken, "expiresAt": t.AccessExpiresAt})
	})
	g.POST("/logout", func(c *gin.Context) {
		raw, _ := c.Cookie("mobile_refresh_token")
		header := c.GetHeader("Authorization")
		if header != "" && (!strings.HasPrefix(header, "Bearer ") || len(header) <= len("Bearer ")) {
			fail(c, auth.ErrInvalidAccessToken)
			return
		}
		if e := h.mobileAuth.LogoutMobile(c.Request.Context(), strings.TrimPrefix(header, "Bearer "), raw); e != nil {
			fail(c, e)
			return
		}
		clear(c)
		c.Status(204)
	})
	g.GET("/me", func(c *gin.Context) {
		a, sid, ok := h.mobileAccount(c, true)
		if !ok {
			return
		}
		c.JSON(200, gin.H{"id": a.ID, "name": a.Name, "mustChangePassword": a.MustChangePassword, "sessionTag": fmt.Sprintf("%x", sha256.Sum256([]byte("mobile-session:"+sid)))})
	})
	g.POST("/change-password", func(c *gin.Context) {
		a, sid, ok := h.mobileAccount(c, true)
		if !ok {
			return
		}
		var in struct {
			CurrentPassword string `json:"currentPassword"`
			NewPassword     string `json:"newPassword"`
		}
		if c.ShouldBindJSON(&in) != nil {
			writeError(c, 400, "INVALID_REQUEST", "请检查密码信息")
			return
		}
		expires, _ := c.Get("mobileAccessExpiresAt")
		accessExpiresAt, ok := expires.(time.Time)
		if !ok {
			writeError(c, 401, "UNAUTHENTICATED", "登录状态已失效")
			return
		}
		if e := h.mobileAuth.ChangeMobilePassword(c.Request.Context(), a, sid, accessExpiresAt, in.CurrentPassword, in.NewPassword, requestMetadata(c, "")); e != nil {
			if errors.Is(e, auth.ErrInvalidCredentials) || errors.Is(e, auth.ErrInvalidInput) {
				writeError(c, 400, "PASSWORD_CHANGE_FAILED", "当前密码错误，或新密码不符合要求")
			} else {
				fail(c, e)
			}
			return
		}
		clear(c)
		c.Status(204)
	})
}

func (h *handler) mobileAccount(c *gin.Context, allowPasswordChange bool) (auth.Account, string, bool) {
	if h.mobileAuth == nil {
		writeError(c, 503, "MOBILE_AUTH_UNAVAILABLE", "移动认证暂不可用")
		return auth.Account{}, "", false
	}
	header := c.GetHeader("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		writeError(c, 401, "UNAUTHENTICATED", "请先登录")
		return auth.Account{}, "", false
	}
	a, sid, expiresAt, err := h.mobileAuth.AuthenticateAccessTokenWithSession(c.Request.Context(), strings.TrimPrefix(header, "Bearer "))
	if err != nil {
		if errors.Is(err, auth.ErrSessionEvicted) {
			writeError(c, 401, "SESSION_EVICTED", "账号已在其他设备登录")
		} else if errors.Is(err, auth.ErrInvalidAccessToken) {
			writeError(c, 401, "UNAUTHENTICATED", "登录状态已失效")
		} else {
			writeAuthServiceError(c, err)
		}
		return auth.Account{}, "", false
	}
	if a.MustChangePassword && !allowPasswordChange {
		writeError(c, 403, "PASSWORD_CHANGE_REQUIRED", "请先修改密码")
		return auth.Account{}, "", false
	}
	c.Set("mobileAccessExpiresAt", expiresAt)
	return a, sid, true
}

// currentMobileAccount permits only fully activated mobile sessions for business routes.
func (h *handler) currentMobileAccount(c *gin.Context) (auth.Account, string, bool) {
	return h.mobileAccount(c, false)
}
