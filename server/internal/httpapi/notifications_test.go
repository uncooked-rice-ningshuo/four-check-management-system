package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/inbox"
	"github.com/google/uuid"
)

type inboxRepoStub struct {
	pageBody json.RawMessage
	pageErr  error

	detailBody json.RawMessage
	detailFound bool
	detailErr   error
	lastDetailID int64

	readFound   bool
	readChanged int64
	readErr     error
	lastReadID  int64
	lastReadAll bool
	lastReadIDs []int64

	unreadFound   bool
	unreadChanged int64
	unreadErr     error
	lastUnreadID  int64
	lastUnreadIDs []int64
}

func (s *inboxRepoStub) InboxPage(context.Context, string, int, int, bool, string) (json.RawMessage, error) {
	return s.pageBody, s.pageErr
}

func (s *inboxRepoStub) InboxPageFiltered(context.Context, string, inbox.PageFilter) (json.RawMessage, error) {
	return s.pageBody, s.pageErr
}

func (s *inboxRepoStub) InboxItem(_ context.Context, _ string, id int64) (json.RawMessage, bool, error) {
	s.lastDetailID = id
	return s.detailBody, s.detailFound, s.detailErr
}

func (s *inboxRepoStub) ReadInbox(context.Context, string, int64, bool) (bool, error) {
	return s.readFound, s.readErr
}

func (s *inboxRepoStub) ReadInboxDetailed(_ context.Context, _ string, id int64, all bool) (bool, int64, error) {
	s.lastReadID = id
	s.lastReadAll = all
	return s.readFound, s.readChanged, s.readErr
}

func (s *inboxRepoStub) ReadInboxBatch(_ context.Context, _ string, ids []int64) (bool, int64, error) {
	s.lastReadIDs = append([]int64(nil), ids...)
	return s.readFound, s.readChanged, s.readErr
}

func (s *inboxRepoStub) UnreadInboxDetailed(_ context.Context, _ string, id int64) (bool, int64, error) {
	s.lastUnreadID = id
	return s.unreadFound, s.unreadChanged, s.unreadErr
}

func (s *inboxRepoStub) UnreadInboxBatch(_ context.Context, _ string, ids []int64) (bool, int64, error) {
	s.lastUnreadIDs = append([]int64(nil), ids...)
	return s.unreadFound, s.unreadChanged, s.unreadErr
}

func setupNotificationTestAuth(t *testing.T) (*auth.Service, *accounts, auth.Account, string) {
	t.Helper()
	repo := &accounts{values: map[string]auth.Account{}}
	password := uuid.NewString() + "A1"
	svc := auth.NewService(repo, &sessions{values: map[string]auth.RefreshSession{}}, []byte(uuid.NewString()), time.Minute, time.Hour)
	a, err := svc.BootstrapAdmin(context.Background(), "inbox-http-test", "消息测试账号", password)
	if err != nil {
		t.Fatal(err)
	}
	a.MustChangePassword = false
	repo.values[a.LoginName] = a
	tokens, err := svc.Login(context.Background(), a.LoginName, password)
	if err != nil {
		t.Fatal(err)
	}
	return svc, repo, a, tokens.AccessToken
}

func TestNotificationDetailHTTP(t *testing.T) {
	authSvc, repo, account, token := setupNotificationTestAuth(t)

	// 503 when inbox service is nil
	routerNoInbox := NewRouter(authSvc, false)
	if r := performJSON(routerNoInbox, "GET", "/api/v1/notifications/42", nil, token); r.Code != 503 {
		t.Fatalf("nil inbox want 503 got %d: %s", r.Code, r.Body.String())
	}

	stub := &inboxRepoStub{
		detailBody:  json.RawMessage(`{"id":"42","category":"organization","body":"部门已更新","read":false}`),
		detailFound: true,
	}
	router := NewRouter(authSvc, false, AdminServices{Inbox: inbox.New(stub)})

	// 401 unauthenticated
	if r := performJSON(router, "GET", "/api/v1/notifications/42", nil, ""); r.Code != 401 {
		t.Fatalf("unauthenticated want 401 got %d", r.Code)
	}

	// 400 invalid IDs
	for _, rawID := range []string{"abc", "0", "-5"} {
		if r := performJSON(router, "GET", "/api/v1/notifications/"+rawID, nil, token); r.Code != 400 {
			t.Fatalf("invalid id %q want 400 got %d: %s", rawID, r.Code, r.Body.String())
		}
	}

	// 200 success
	r := performJSON(router, "GET", "/api/v1/notifications/42", nil, token)
	if r.Code != 200 || stub.lastDetailID != 42 || !strings.Contains(r.Body.String(), `"id":"42"`) {
		t.Fatalf("detail 200 unexpected: code=%d id=%d body=%s", r.Code, stub.lastDetailID, r.Body.String())
	}

	// 404 not found
	stub.detailFound = false
	if r := performJSON(router, "GET", "/api/v1/notifications/99", nil, token); r.Code != 404 {
		t.Fatalf("not found want 404 got %d: %s", r.Code, r.Body.String())
	}

	// 500 internal error
	stub.detailFound = true
	stub.detailErr = errors.New("db failure")
	if r := performJSON(router, "GET", "/api/v1/notifications/42", nil, token); r.Code != 500 {
		t.Fatalf("repo error want 500 got %d: %s", r.Code, r.Body.String())
	}
	stub.detailErr = nil

	// 403 MustChangePassword
	account.MustChangePassword = true
	repo.values[account.LoginName] = account
	if r := performJSON(router, "GET", "/api/v1/notifications/42", nil, token); r.Code != 403 {
		t.Fatalf("must change password want 403 got %d: %s", r.Code, r.Body.String())
	}
}

func TestNotificationsUnreadHTTP(t *testing.T) {
	authSvc, repo, account, token := setupNotificationTestAuth(t)

	// 503 when inbox service is nil
	routerNoInbox := NewRouter(authSvc, false)
	if r := performJSON(routerNoInbox, "POST", "/api/v1/notifications/unread", map[string]any{"id": "10"}, token); r.Code != 503 {
		t.Fatalf("nil inbox want 503 got %d: %s", r.Code, r.Body.String())
	}

	stub := &inboxRepoStub{unreadFound: true, unreadChanged: 1}
	router := NewRouter(authSvc, false, AdminServices{Inbox: inbox.New(stub)})

	// 401 unauthenticated
	if r := performJSON(router, "POST", "/api/v1/notifications/unread", map[string]any{"id": "10"}, ""); r.Code != 401 {
		t.Fatalf("unauthenticated want 401 got %d", r.Code)
	}

	// 400 invalid single & batch payloads
	for _, payload := range []map[string]any{
		{},
		{"id": "abc"},
		{"id": "0"},
		{"ids": []string{"10", "0"}},
		{"ids": []string{"10", "bad"}},
	} {
		if r := performJSON(router, "POST", "/api/v1/notifications/unread", payload, token); r.Code != 400 {
			t.Fatalf("payload %v want 400 got %d: %s", payload, r.Code, r.Body.String())
		}
	}

	// >200 batch IDs triggers inbox.ErrInvalid -> 400
	tooManyIDs := make([]string, 201)
	for i := range tooManyIDs {
		tooManyIDs[i] = strconv.Itoa(i + 1)
	}
	if r := performJSON(router, "POST", "/api/v1/notifications/unread", map[string]any{"ids": tooManyIDs}, token); r.Code != 400 {
		t.Fatalf(">200 unread ids want 400 got %d: %s", r.Code, r.Body.String())
	}

	// 200 single unread
	r := performJSON(router, "POST", "/api/v1/notifications/unread", map[string]any{"id": "10"}, token)
	if r.Code != 200 || stub.lastUnreadID != 10 || !strings.Contains(r.Body.String(), `"changed":1`) {
		t.Fatalf("single unread unexpected: code=%d id=%d body=%s", r.Code, stub.lastUnreadID, r.Body.String())
	}

	// 200 batch unread (with deduplication in service)
	stub.unreadChanged = 2
	r = performJSON(router, "POST", "/api/v1/notifications/unread", map[string]any{"ids": []string{"12", "15", "12"}}, token)
	if r.Code != 200 || len(stub.lastUnreadIDs) != 2 || stub.lastUnreadIDs[0] != 12 || stub.lastUnreadIDs[1] != 15 || !strings.Contains(r.Body.String(), `"changed":2`) {
		t.Fatalf("batch unread unexpected: code=%d ids=%v body=%s", r.Code, stub.lastUnreadIDs, r.Body.String())
	}

	// 404 not found (single & batch)
	stub.unreadFound = false
	if r := performJSON(router, "POST", "/api/v1/notifications/unread", map[string]any{"id": "10"}, token); r.Code != 404 {
		t.Fatalf("single 404 want 404 got %d", r.Code)
	}
	if r := performJSON(router, "POST", "/api/v1/notifications/unread", map[string]any{"ids": []string{"10", "11"}}, token); r.Code != 404 {
		t.Fatalf("batch 404 want 404 got %d", r.Code)
	}

	// 500 internal error
	stub.unreadFound = true
	stub.unreadErr = errors.New("db failure")
	if r := performJSON(router, "POST", "/api/v1/notifications/unread", map[string]any{"id": "10"}, token); r.Code != 500 {
		t.Fatalf("single 500 want 500 got %d", r.Code)
	}
	if r := performJSON(router, "POST", "/api/v1/notifications/unread", map[string]any{"ids": []string{"10"}}, token); r.Code != 500 {
		t.Fatalf("batch 500 want 500 got %d", r.Code)
	}
	stub.unreadErr = nil

	// 403 MustChangePassword
	account.MustChangePassword = true
	repo.values[account.LoginName] = account
	if r := performJSON(router, "POST", "/api/v1/notifications/unread", map[string]any{"id": "10"}, token); r.Code != 403 {
		t.Fatalf("must change password want 403 got %d: %s", r.Code, r.Body.String())
	}
}

func TestNotificationsReadHTTP(t *testing.T) {
	authSvc, _, _, token := setupNotificationTestAuth(t)
	stub := &inboxRepoStub{readFound: true, readChanged: 1}
	router := NewRouter(authSvc, false, AdminServices{Inbox: inbox.New(stub)})

	// single read
	if r := performJSON(router, "POST", "/api/v1/notifications/read", map[string]any{"id": "7"}, token); r.Code != 200 || stub.lastReadID != 7 || stub.lastReadAll {
		t.Fatalf("single read unexpected: code=%d id=%d all=%v body=%s", r.Code, stub.lastReadID, stub.lastReadAll, r.Body.String())
	}

	// batch read
	stub.readChanged = 2
	if r := performJSON(router, "POST", "/api/v1/notifications/read", map[string]any{"ids": []string{"7", "8"}}, token); r.Code != 200 || len(stub.lastReadIDs) != 2 {
		t.Fatalf("batch read unexpected: code=%d ids=%v body=%s", r.Code, stub.lastReadIDs, r.Body.String())
	}

	// all read with boundary
	stub.readChanged = 3
	if r := performJSON(router, "POST", "/api/v1/notifications/read", map[string]any{"id": "20", "all": true}, token); r.Code != 200 || stub.lastReadID != 20 || !stub.lastReadAll {
		t.Fatalf("all read unexpected: code=%d id=%d all=%v body=%s", r.Code, stub.lastReadID, stub.lastReadAll, r.Body.String())
	}

	// >200 batch IDs triggers inbox.ErrInvalid -> 400
	tooManyIDs := make([]string, 201)
	for i := range tooManyIDs {
		tooManyIDs[i] = strconv.Itoa(i + 1)
	}
	if r := performJSON(router, "POST", "/api/v1/notifications/read", map[string]any{"ids": tooManyIDs}, token); r.Code != 400 {
		t.Fatalf(">200 read ids want 400 got %d: %s", r.Code, r.Body.String())
	}

	// invalid all boundary
	if r := performJSON(router, "POST", "/api/v1/notifications/read", map[string]any{"id": "0", "all": true}, token); r.Code != 400 {
		t.Fatalf("invalid all boundary want 400 got %d", r.Code)
	}
}
