package auth_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/store"
)

func mobileDatabase(t *testing.T) (*store.Postgres, context.Context) {
	t.Helper()
	url := os.Getenv("MOBILE_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires empty disposable PostgreSQL database")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	files, err := filepath.Glob("../../migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatal("missing migrations")
	}
	for _, file := range files {
		body, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Pool.Exec(ctx, string(body)); e != nil {
			t.Fatalf("migration %s: %v", filepath.Base(file), e)
		}
	}
	return db, ctx
}

func TestMobileSessionMigration(t *testing.T) {
	db, ctx := mobileDatabase(t)
	var purpose string
	err := db.Pool.QueryRow(ctx, `SELECT column_default FROM information_schema.columns WHERE table_name='login_sessions' AND column_name='purpose'`).Scan(&purpose)
	if err != nil || purpose == "" {
		t.Fatalf("missing purpose default: %v", err)
	}
	var exists bool
	if err = db.Pool.QueryRow(ctx, `SELECT to_regclass('public.mobile_refresh_sessions') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		t.Fatalf("missing mobile table: %v", err)
	}
	if _, err = db.Pool.Exec(ctx, `INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role) VALUES('00000000-0000-4000-8000-000000000095','migration-fixture','Fixture','fixture','ACTIVE','SYSTEM','SUPER_ADMIN')`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Pool.Exec(ctx, `INSERT INTO login_sessions(id,account_id,expires_at) VALUES('00000000-0000-4000-8000-000000000096','00000000-0000-4000-8000-000000000095',now()+interval '1 hour')`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Pool.Exec(ctx, `INSERT INTO mobile_refresh_sessions(id,account_id,token_hash,login_session_id,expires_at) VALUES('00000000-0000-4000-8000-000000000097','00000000-0000-4000-8000-000000000095','fixture','00000000-0000-4000-8000-000000000096',now()+interval '1 hour')`); err == nil {
		t.Fatal("mobile refresh accepted a web parent")
	}

}

func TestMobileSessionLimit(t *testing.T) {
	db, ctx := mobileDatabase(t)
	web := auth.NewService(db, db, []byte("web-signing-key-012345678901234567"), time.Minute, time.Hour)
	mobile := auth.NewMobileService(db, store.MobileSessions{DB: db}, []byte("mobile-signing-key-0123456789012"), time.Minute, time.Hour)
	account, err := web.BootstrapAdmin(ctx, "mobile-fixture", "Mobile fixture", "InitialPassword123")
	if err != nil {
		t.Fatal(err)
	}
	login := func(s *auth.Service) auth.Tokens {
		t.Helper()
		v, e := s.Login(ctx, account.LoginName, "InitialPassword123")
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	m1 := login(mobile)
	w1 := login(web)
	_ = login(mobile)
	_ = login(web)
	if _, err = mobile.AuthenticateAccessToken(ctx, m1.AccessToken); !errors.Is(err, auth.ErrSessionEvicted) {
		t.Fatalf("web did not evict mobile: %v", err)
	}
	if _, err = web.AuthenticateAccessToken(ctx, w1.AccessToken); err != nil {
		t.Fatal(err)
	}
	if _, err = web.AuthenticateAccessToken(ctx, m1.AccessToken); !errors.Is(err, auth.ErrInvalidAccessToken) {
		t.Fatalf("web accepted mobile: %v", err)
	}
	if _, err = mobile.AuthenticateAccessToken(ctx, w1.AccessToken); !errors.Is(err, auth.ErrInvalidAccessToken) {
		t.Fatalf("mobile accepted web: %v", err)
	}
	newest := login(mobile)
	if _, err = web.AuthenticateAccessToken(ctx, w1.AccessToken); !errors.Is(err, auth.ErrSessionEvicted) {
		t.Fatalf("mobile did not evict web: %v", err)
	}
	rotated, err := mobile.Refresh(ctx, newest.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if err = web.Logout(ctx, rotated.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err = mobile.AuthenticateAccessToken(ctx, rotated.AccessToken); err != nil {
		t.Fatalf("web logout affected mobile: %v", err)
	}
	// Logout with the consumed credential must also stop its rotated sid.
	if err = mobile.Logout(ctx, newest.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err = mobile.AuthenticateAccessToken(ctx, rotated.AccessToken); !errors.Is(err, auth.ErrInvalidAccessToken) {
		t.Fatalf("old refresh logout retained sid: %v", err)
	}
	if err = mobile.Logout(ctx, rotated.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err = mobile.AuthenticateAccessToken(ctx, rotated.AccessToken); !errors.Is(err, auth.ErrInvalidAccessToken) {
		t.Fatalf("mobile logout did not revoke: %v", err)
	}
	// Concurrent web and mobile logins are serialized by the account row.
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, service := range []*auth.Service{web, mobile} {
		wg.Add(1)
		go func(svc *auth.Service) {
			defer wg.Done()
			<-start
			_, e := svc.Login(ctx, account.LoginName, "InitialPassword123")
			results <- e
		}(service)
	}
	close(start)
	wg.Wait()
	close(results)
	for e := range results {
		if e != nil {
			t.Fatalf("concurrent login: %v", e)
		}
	}
	var active int
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM login_sessions WHERE account_id=$1 AND revoked_at IS NULL AND expires_at>now()`, account.ID).Scan(&active); err != nil || active != 3 {
		t.Fatalf("active after concurrency: %d %v", active, err)
	}

	// A session revoked after authentication cannot authorize a password change.
	stale := login(mobile)
	staleActor, staleSID, staleExpiry, err := mobile.AuthenticateAccessTokenWithSession(ctx, stale.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if err = mobile.Logout(ctx, stale.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if err = mobile.ChangeMobilePassword(ctx, staleActor, staleSID, staleExpiry, "InitialPassword123", "ReplacementPassword123"); !errors.Is(err, auth.ErrInvalidAccessToken) {
		t.Fatalf("revoked session changed password: %v", err)
	}

	// Changing a password invalidates both audiences and their refresh credentials.
	m2 := login(mobile)
	w2 := login(web)
	actor, sid, expiry, err := mobile.AuthenticateAccessTokenWithSession(ctx, m2.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if err = mobile.ChangeMobilePassword(ctx, actor, sid, expiry, "InitialPassword123", "ReplacementPassword123"); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		service *auth.Service
		token   auth.Tokens
	}{{mobile, m2}, {web, w2}} {
		if _, err = item.service.AuthenticateAccessToken(ctx, item.token.AccessToken); !errors.Is(err, auth.ErrInvalidAccessToken) {
			t.Fatalf("password change retained access: %v", err)
		}
		if _, err = item.service.Refresh(ctx, item.token.RefreshToken); !errors.Is(err, auth.ErrInvalidRefreshToken) {
			t.Fatalf("password change retained refresh: %v", err)
		}
	}

}
