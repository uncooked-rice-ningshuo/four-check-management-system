package httpapi

import (
	"bytes"
	"context"
	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/studentauth"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type studentRejectRepo struct{}

func (studentRejectRepo) Activate(context.Context, string, string, string) error {
	return studentauth.ErrInvalidCredentials
}
func (studentRejectRepo) FindForLogin(context.Context, string) (studentauth.Principal, error) {
	return studentauth.Principal{}, studentauth.ErrInvalidCredentials
}
func (studentRejectRepo) StartSession(context.Context, studentauth.Principal, studentauth.Session, time.Time) error {
	return nil
}
func (studentRejectRepo) RotateSession(context.Context, string, studentauth.Session, time.Time) (studentauth.Principal, string, error) {
	return studentauth.Principal{}, "", studentauth.ErrInvalidSession
}
func (studentRejectRepo) CheckSession(context.Context, string, string, time.Time) (studentauth.Principal, error) {
	return studentauth.Principal{}, studentauth.ErrInvalidSession
}
func (studentRejectRepo) RevokeSession(context.Context, string, string, time.Time) error { return nil }
func (studentRejectRepo) ChangePassword(context.Context, studentauth.Principal, string) error {
	return nil
}
func TestStudentRoutesOriginAndAnonymousFailures(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	svc := studentauth.New(studentRejectRepo{}, []byte("01234567890123456789012345678901"), time.Minute, time.Hour, "default-password")
	registerStudentRoutes(router.Group("/api/v1"), svc, nil, false)
	send := func(path, origin string, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "http://example.test"+path, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	body := []byte(`{"studentNo":"fixture","name":"fixture","password":"longpassword123","confirmPassword":"longpassword123"}`)
	if got := send("/api/v1/student/auth/activate", "https://other.test", body); got.Code != 403 {
		t.Fatalf("cross-origin: %d", got.Code)
	}
	if got := send("/api/v1/student/auth/activate", "http://example.test", body); got.Code != 401 {
		t.Fatalf("unmatched: %d", got.Code)
	}
	if got := send("/api/v1/student/auth/login", "http://example.test", []byte(`{"studentNo":"fixture","password":"longpassword123"}`)); got.Code != 401 {
		t.Fatalf("login: %d", got.Code)
	}
	for _, path := range []string{"/api/v1/student/removal-applications", "/api/v1/student/removal-applications/id/resubmit", "/api/v1/student/removal-applications/id/withdraw", "/api/v1/student/removal-attachments"} {
		if got := send(path, "http://example.test", []byte(`{}`)); got.Code != 401 {
			t.Errorf("anonymous %s: %d", path, got.Code)
		}
	}
	for _, path := range []string{"/api/v1/student/records", "/api/v1/student/removal-attachments/id"} {
		req := httptest.NewRequest(http.MethodGet, "http://example.test"+path, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 401 {
			t.Errorf("anonymous %s: %d", path, w.Code)
		}
	}
	if got := send("/api/v1/student/auth/refresh", "http://example.test", nil); got.Code != 401 {
		t.Fatalf("refresh: %d", got.Code)
	}
}

type studentAdminRepo struct{}

func (studentAdminRepo) ListStudentAccounts(_ context.Context, f studentauth.AccountFilter) (studentauth.AccountPage, error) {
	return studentauth.AccountPage{Items: []studentauth.AccountRow{}, Page: f.Page, PageSize: f.PageSize}, nil
}
func (studentAdminRepo) ListStudentAccountOptions(context.Context) (studentauth.DirectoryOptions, error) {
	return studentauth.DirectoryOptions{}, nil
}
func (studentAdminRepo) SetStudentAccountStatus(context.Context, string, []studentauth.AccountTarget, string, string) error {
	return studentauth.VersionConflict{Index: 0}
}
func (studentAdminRepo) ResetStudentAccountPassword(context.Context, string, studentauth.AccountTarget, string, string) error {
	return nil
}
func TestStudentAdminAuthorizationAndConflict(t *testing.T) {
	repository := &accounts{values: map[string]auth.Account{}}
	authService := auth.NewService(repository, &sessions{map[string]auth.RefreshSession{}}, []byte("01234567890123456789012345678901"), time.Minute, time.Hour)
	admin, _ := authService.BootstrapAdmin(context.Background(), "admin", "admin", "InitialPassword123")
	admin.MustChangePassword = false
	repository.values[admin.LoginName] = admin
	tokens, err := authService.Login(context.Background(), "admin", "InitialPassword123")
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(authService, false, AdminServices{StudentAdmin: studentauth.NewAdmin(studentAdminRepo{}, "default-password")})
	if result := performJSON(router, "GET", "/api/v1/admin/student-accounts", nil, ""); result.Code != 401 {
		t.Fatalf("anonymous: %d", result.Code)
	}
	if result := performJSON(router, "GET", "/api/v1/admin/student-accounts", nil, tokens.AccessToken); result.Code != 200 {
		t.Fatalf("admin list: %d %s", result.Code, result.Body.String())
	}
	if result := performJSON(router, "GET", "/api/v1/admin/student-accounts?studentNo=123", nil, tokens.AccessToken); result.Code != 400 {
		t.Fatalf("sensitive GET accepted: %d", result.Code)
	}
	if result := performJSON(router, "POST", "/api/v1/admin/student-accounts/search", map[string]any{"page": 1, "pageSize": 20, "studentNo": "123"}, tokens.AccessToken); result.Code != 200 {
		t.Fatalf("POST search: %d %s", result.Code, result.Body.String())
	}
	member := admin
	member.ID = "11111111-1111-4111-8111-111111111112"
	member.LoginName = "member"
	member.IsSuperAdmin = false
	member.SystemRole = auth.SystemRoleMember
	repository.values[member.LoginName] = member
	memberTokens, err := authService.Login(context.Background(), "member", "InitialPassword123")
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []struct{ method, path string }{{"GET", "/api/v1/admin/student-accounts"}, {"POST", "/api/v1/admin/student-accounts/search"}, {"POST", "/api/v1/admin/student-accounts/status"}, {"POST", "/api/v1/admin/student-accounts/11111111-1111-4111-8111-111111111111/reset-password"}} {
		if got := performJSON(router, route.method, route.path, nil, memberTokens.AccessToken); got.Code != 403 {
			t.Fatalf("member %s: %d %s", route.path, got.Code, got.Body.String())
		}
	}
	body := map[string]any{"targets": []map[string]any{{"accountId": "11111111-1111-4111-8111-111111111111", "version": 1}}, "status": "DISABLED", "reason": "test"}
	result := performJSON(router, "POST", "/api/v1/admin/student-accounts/status", body, tokens.AccessToken)
	if result.Code != 409 || !bytes.Contains(result.Body.Bytes(), []byte(`"path":"targets[0]"`)) {
		t.Fatalf("conflict: %d %s", result.Code, result.Body.String())
	}
}

func TestStudentProfileMasked(t *testing.T) {
	profile := studentProfileResponse(studentauth.Principal{Name: "测试", StudentNo: "12345678", Grade: "2026级", Gender: "FEMALE", ClassName: "一班", Major: "测试专业"})
	if len(profile) != 7 || profile["studentNo"] != "****5678" || profile["name"] != "*试" || profile["className"] != "一班" || profile["gender"] != "FEMALE" || profile["grade"] != "2026级" || profile["major"] != "测试专业" {
		t.Fatal("invalid student profile")
	}
}
