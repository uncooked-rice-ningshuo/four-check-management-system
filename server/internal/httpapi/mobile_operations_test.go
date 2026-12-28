package httpapi

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/mobile"
	"github.com/google/uuid"
)

type receiptFixture struct {
	actor string
	err   error
}

func (f *receiptFixture) QueryMobileOperation(_ context.Context, s mobile.Session, key string) (mobile.Receipt, error) {
	if s.ActorID != f.actor || s.SID == "" || s.AccessExpiresAt.IsZero() {
		return mobile.Receipt{}, mobile.ErrSession
	}
	return mobile.Receipt{Key: key, Outcome: "APPLIED"}, f.err
}

func (f *receiptFixture) ResolveMobileOperation(ctx context.Context, s mobile.Session, r mobile.Request) (mobile.Receipt, error) {
	if _, err := r.Normalize(); err != nil {
		return mobile.Receipt{}, err
	}
	return f.QueryMobileOperation(ctx, s, r.OperationKey)
}

func TestMobileRecoveryHTTP(t *testing.T) {
	ctx := context.Background()
	a := &accounts{values: map[string]auth.Account{}}
	newSessions := func() *sessions { return &sessions{values: map[string]auth.RefreshSession{}} }
	web := auth.NewService(a, newSessions(), []byte(uuid.NewString()), time.Minute, time.Hour)
	m := auth.NewMobileService(a, newSessions(), []byte(uuid.NewString()), time.Minute, time.Hour)
	passwd := uuid.NewString()
	account, err := web.BootstrapAdmin(ctx, "fixture", "Fixture", passwd)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range a.values {
		v.MustChangePassword = false
		a.values[k] = v
	}
	tokens, err := m.Login(ctx, "fixture", passwd)
	if err != nil {
		t.Fatal(err)
	}
	f := &receiptFixture{actor: account.ID}
	router := NewRouter(web, false, AdminServices{MobileAuth: m, MobileOperations: f})
	key := uuid.NewString()
	body := `{"operationKey":"` + key + `","operation":"RESUBMIT","targetId":"` + uuid.NewString() + `","payload":{"version":1,"records":[{"id":"` + uuid.NewString() + `","version":1}]}}`
	call := func(method, content, origin string, status int, code string) {
		t.Helper()
		path := key
		if method == "POST" {
			path = "resolve"
		}
		req := httptest.NewRequest(method, "/api/v1/mobile/operations/"+path, strings.NewReader(content))
		req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status || !strings.Contains(w.Body.String(), code) || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "resourceId") || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("expected %d %s, got status %d", status, code, w.Code)
		}
	}
	call("GET", "", "", 200, "APPLIED")
	call("POST", body, "http://example.com", 200, "APPLIED")
	call("POST", body, "http://invalid.example", 403, "INVALID_ORIGIN")
	call("POST", strings.Replace(body, `"version":1`, `"version":1,"Version":2`, 1), "http://example.com", 400, "INVALID_REQUEST")
	f.err = mobile.ErrMissing
	call("GET", "", "", 404, "NOT_FOUND")
	f.err = mobile.ErrQuota
	call("POST", body, "http://example.com", 429, "RESOLVE_LIMIT")
	f.err = mobile.ErrConflict
	call("POST", body, "http://example.com", 409, "OPERATION_KEY_CONFLICT")
	f.err = errors.New("private")
	call("POST", body, "http://example.com", 503, "OPERATION_UNKNOWN")
}
