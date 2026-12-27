package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/studentauth"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type studentIsolationRepo struct {
	studentRejectRepo
	principal studentauth.Principal
}

func (r studentIsolationRepo) FindForLogin(context.Context, string) (studentauth.Principal, error) {
	return r.principal, nil
}
func (r studentIsolationRepo) CheckSession(_ context.Context, _, _ string, _ time.Time) (studentauth.Principal, error) {
	return r.principal, nil
}

func TestMobileAuthIsolation(t *testing.T) {
	a := &accounts{values: map[string]auth.Account{}}
	webSessions := &sessions{values: map[string]auth.RefreshSession{}}
	mobileSessions := &sessions{values: map[string]auth.RefreshSession{}}
	web := auth.NewService(a, webSessions, []byte("web-secret-012345678901234567890"), time.Minute, time.Hour)
	mobile := auth.NewMobileService(a, mobileSessions, []byte("mobile-secret-01234567890123456"), time.Minute, time.Hour)
	if _, err := web.BootstrapAdmin(context.Background(), "mobile-fixture", "Fixture", "InitialPassword123"); err != nil {
		t.Fatal(err)
	}
	studentHash, err := bcrypt.GenerateFromPassword([]byte("StudentPassword123"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	student := studentauth.New(studentIsolationRepo{principal: studentauth.Principal{ID: "student-account", PasswordHash: string(studentHash), Status: "ACTIVE"}}, []byte("student-secret-012345678901234567"), time.Minute, time.Hour, "")
	studentTokens, err := student.Login(context.Background(), "fixture", "StudentPassword123")
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(web, false, AdminServices{MobileAuth: mobile, StudentAuth: student})
	call := func(method, path, body, token, origin string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	oversized := `{"loginName":"` + strings.Repeat("x", 70<<10) + `","password":"x"}`
	if w := call("POST", "/api/v1/mobile/auth/login", oversized, "", "http://example.com"); w.Code != 400 {
		t.Fatalf("oversized login accepted: %d", w.Code)
	}
	body := `{"loginName":"mobile-fixture","password":"InitialPassword123"}`
	if w := call("POST", "/api/v1/mobile/auth/login", body, "", "http://evil.example"); w.Code != 403 || !strings.Contains(w.Body.String(), "INVALID_ORIGIN") {
		t.Fatalf("origin: %d %s", w.Code, w.Body.String())
	}
	w := call("POST", "/api/v1/mobile/auth/login", body, "", "http://example.com")
	if w.Code != 200 {
		t.Fatalf("login status: %d", w.Code)
	}
	var result struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(w.Result().Cookies()) != 1 || !w.Result().Cookies()[0].HttpOnly || w.Result().Cookies()[0].Path != "/api/v1/mobile/auth" {
		t.Fatal("mobile cookie isolation")
	}
	// Exercise every registered management route with the mobile bearer. Public,
	// student and cookie authentication endpoints have independent semantics.
	param := regexp.MustCompile(`:[^/]+`)
	for _, route := range router.Routes() {
		path := route.Path
		if !strings.HasPrefix(path, "/api/v1/") || strings.HasPrefix(path, "/api/v1/mobile/") || strings.HasPrefix(path, "/api/v1/student/") || strings.HasPrefix(path, "/api/v1/public/") || strings.HasPrefix(path, "/api/v1/auth/") || strings.HasPrefix(path, "/api/v1/observability/") {
			continue
		}
		path = param.ReplaceAllString(path, "00000000-0000-4000-8000-000000000001")
		response := call(route.Method, path, `{}`, result.AccessToken, "")
		if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), "UNAUTHENTICATED") {
			t.Errorf("mobile bearer reached management route %s %s: %d %s", route.Method, route.Path, response.Code, response.Body.String())
		}
	}
	if w = call("GET", "/api/v1/auth/me", "", result.AccessToken, ""); w.Code != 401 {
		t.Fatalf("mobile accepted on web: %d", w.Code)
	}
	wt, err := web.Login(context.Background(), "mobile-fixture", "InitialPassword123")
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{wt.AccessToken, result.AccessToken} {
		if w = call("GET", "/api/v1/student/me", "", token, ""); w.Code != 401 {
			t.Fatalf("staff token accepted on student endpoint: %d", w.Code)
		}
	}
	if w = call("GET", "/api/v1/mobile/auth/me", "", studentTokens.AccessToken, ""); w.Code != 401 {
		t.Fatalf("student accepted on mobile: %d", w.Code)
	}
	if w = call("GET", "/api/v1/auth/me", "", studentTokens.AccessToken, ""); w.Code != 401 {
		t.Fatalf("student accepted on web: %d", w.Code)
	}
	if w = call("GET", "/api/v1/mobile/auth/me", "", wt.AccessToken, ""); w.Code != 401 {
		t.Fatalf("web accepted on mobile: %d", w.Code)
	}
	if w = call("GET", "/api/v1/mobile/auth/me", "", result.AccessToken, ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "studentNo") {
		t.Fatalf("mobile identity: %d %s", w.Code, w.Body.String())
	}
	current, sessionID, _, err := mobile.AuthenticateAccessTokenWithSession(context.Background(), result.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	noExpiry, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": current.ID, "sid": sessionID, "ver": current.SessionVersion, "purpose": "MOBILE", "aud": []string{"mobile"}}).SignedString([]byte("mobile-secret-01234567890123456"))
	if err != nil {
		t.Fatal(err)
	}
	if w = call("GET", "/api/v1/mobile/auth/me", "", noExpiry, ""); w.Code != 401 {
		t.Fatalf("token without expiry accepted: %d", w.Code)
	}
	// A forced password change grants only identity and the password endpoint.
	h := &handler{mobileAuth: mobile}
	contextRecorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(contextRecorder)
	c.Request = httptest.NewRequest("GET", "/api/v1/mobile/operations/key", nil)
	c.Request.Header.Set("Authorization", "Bearer "+result.AccessToken)
	identityRecorder := httptest.NewRecorder()
	identityContext, _ := gin.CreateTestContext(identityRecorder)
	identityContext.Request = httptest.NewRequest("GET", "/api/v1/mobile/auth/me", nil)
	identityContext.Request.Header.Set("Authorization", "Bearer "+result.AccessToken)
	if _, _, ok := h.mobileAccount(identityContext, true); !ok {
		t.Fatal("mobile identity rejected")
	}
	expiration, ok := identityContext.Get("mobileAccessExpiresAt")
	if !ok {
		t.Fatal("missing access expiry")
	}
	when, ok := expiration.(time.Time)
	if !ok || !when.After(time.Now()) {
		t.Fatal("invalid access expiry")
	}
	if _, _, ok := h.currentMobileAccount(c); ok || contextRecorder.Code != 403 || !strings.Contains(contextRecorder.Body.String(), "PASSWORD_CHANGE_REQUIRED") {
		t.Fatalf("forced password guard: %d %s", contextRecorder.Code, contextRecorder.Body.String())
	}
	if w = call("POST", "/api/v1/mobile/auth/change-password", `{"currentPassword":"wrong","newPassword":"ReplacementPassword123"}`, result.AccessToken, "http://example.com"); w.Code != 400 || !strings.Contains(w.Body.String(), "PASSWORD_CHANGE_FAILED") {
		t.Fatalf("wrong password status: %d", w.Code)
	}
	if w = call("GET", "/api/v1/mobile/auth/me", "", result.AccessToken, ""); w.Code != 200 {
		t.Fatalf("wrong password revoked session: %d", w.Code)
	}
	tooLong := `{"currentPassword":"InitialPassword123","newPassword":"` + strings.Repeat("密", 24) + `a"}`
	if w = call("POST", "/api/v1/mobile/auth/change-password", tooLong, result.AccessToken, "http://example.com"); w.Code != 400 || !strings.Contains(w.Body.String(), "PASSWORD_CHANGE_FAILED") {
		t.Fatalf("73-byte password returned %d", w.Code)
	}
	passwordBody := `{"currentPassword":"InitialPassword123","newPassword":"` + strings.Repeat("密", 24) + `"}`
	if w = call("POST", "/api/v1/mobile/auth/change-password", passwordBody, result.AccessToken, "http://example.com"); w.Code != 204 {
		t.Fatalf("password change: %d %s", w.Code, w.Body.String())
	}
	if w = call("GET", "/api/v1/mobile/auth/me", "", result.AccessToken, ""); w.Code != 401 {
		t.Fatalf("old session after password change: %d", w.Code)
	}

	// Cookie writes require a same-origin request, rotate once, and revoke the sid.
	w = call("POST", "/api/v1/mobile/auth/login", `{"loginName":"mobile-fixture","password":"`+strings.Repeat("密", 24)+`"}`, "", "http://example.com")
	if w.Code != 200 {
		t.Fatalf("second login status: %d", w.Code)
	}
	oldCookie := w.Result().Cookies()[0]
	cookieCall := func(path, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.AddCookie(cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		return rec
	}
	if w = cookieCall("/api/v1/mobile/auth/refresh", "http://evil.example", oldCookie); w.Code != 403 {
		t.Fatalf("refresh origin: %d", w.Code)
	}
	w = cookieCall("/api/v1/mobile/auth/refresh", "http://example.com", oldCookie)
	if w.Code != 200 {
		t.Fatalf("refresh status: %d", w.Code)
	}
	newCookie := w.Result().Cookies()[0]
	var rotated struct {
		AccessToken string `json:"accessToken"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &rotated); err != nil {
		t.Fatal(err)
	}
	if w = cookieCall("/api/v1/mobile/auth/refresh", "http://example.com", oldCookie); w.Code != 401 {
		t.Fatalf("refresh replay: %d", w.Code)
	}
	if w = cookieCall("/api/v1/mobile/auth/logout", "", newCookie); w.Code != 403 {
		t.Fatalf("logout origin: %d", w.Code)
	}
	if w = cookieCall("/api/v1/mobile/auth/logout", "http://example.com", newCookie); w.Code != 204 {
		t.Fatalf("logout status: %d", w.Code)
	}
	if w = call("GET", "/api/v1/mobile/auth/me", "", rotated.AccessToken, ""); w.Code != 401 {
		t.Fatalf("logout retained access: %d", w.Code)
	}

}
