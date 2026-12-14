package studentauth_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"four-check-management-system/server/internal/store"
	"four-check-management-system/server/internal/studentauth"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// This requires an empty disposable database because audit rows are immutable.
func TestStudentSessionsPostgres(t *testing.T) {
	url := os.Getenv("STUDENT_AUTH_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires an empty disposable database")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	files, err := filepath.Glob("../../migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatal("migrations unavailable")
	}
	for _, file := range files {
		b, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Pool.Exec(ctx, string(b)); e != nil {
			t.Fatalf("%s: %v", file, e)
		}
	}
	_, err = db.Pool.Exec(ctx, `INSERT INTO grades(id,name) VALUES('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','fixture'); INSERT INTO students(id,student_no,name,grade_id) VALUES('11111111-1111-4111-8111-111111111111','fixture','fixture','aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa')`)
	if err != nil {
		t.Fatal(err)
	}
	svc := studentauth.New(store.StudentAuthStore{DB: db}, []byte("test-secret-with-at-least-32-bytes"), time.Minute, time.Hour, "")
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; errs <- svc.Activate(ctx, "fixture", "fixture", "longpassword123") }()
	}
	close(start)
	wg.Wait()
	close(errs)
	success, rejected := 0, 0
	for e := range errs {
		if e == nil {
			success++
		} else if errors.Is(e, studentauth.ErrInvalidCredentials) {
			rejected++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || rejected != 1 {
		t.Fatalf("activation results: %d/%d", success, rejected)
	}
	if _, err = db.Pool.Exec(ctx, `CREATE FUNCTION reject_student_login_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='STUDENT_LOGIN' THEN RAISE EXCEPTION 'audit unavailable'; END IF; RETURN NEW; END $$; CREATE TRIGGER reject_student_login_audit BEFORE INSERT ON audit_logs FOR EACH ROW EXECUTE FUNCTION reject_student_login_audit()`); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Login(ctx, "fixture", "longpassword123"); err == nil {
		t.Fatal("login succeeded despite audit failure")
	}
	var sessions int
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM student_sessions`).Scan(&sessions); err != nil || sessions != 0 {
		t.Fatalf("audit failure left a session: %d %v", sessions, err)
	}
	if _, err = db.Pool.Exec(ctx, `DROP TRIGGER reject_student_login_audit ON audit_logs; DROP FUNCTION reject_student_login_audit()`); err != nil {
		t.Fatal(err)
	}
	first, err := svc.Login(ctx, "fixture", "longpassword123")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Login(ctx, "fixture", "longpassword123")
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := svc.Refresh(ctx, second.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Refresh(ctx, second.RefreshToken); !errors.Is(err, studentauth.ErrInvalidSession) {
		t.Fatalf("refresh replay: %v", err)
	}
	third, err := svc.Login(ctx, "fixture", "longpassword123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Authenticate(ctx, first.AccessToken); !errors.Is(err, studentauth.ErrInvalidSession) {
		t.Fatalf("evicted access: %v", err)
	}
	if _, err = svc.Authenticate(ctx, rotated.AccessToken); err != nil {
		t.Fatal(err)
	}
	if err = svc.Logout(ctx, second.RefreshToken, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Authenticate(ctx, rotated.AccessToken); !errors.Is(err, studentauth.ErrInvalidSession) {
		t.Fatalf("stale-token logout: %v", err)
	}
	if _, err = db.Pool.Exec(ctx, `UPDATE students SET enabled=false WHERE student_no='fixture'; UPDATE students SET enabled=true WHERE student_no='fixture'`); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Authenticate(ctx, third.AccessToken); !errors.Is(err, studentauth.ErrInvalidSession) {
		t.Fatalf("session revived: %v", err)
	}

	// Hold the session row as refresh would, then start a logout whose UPDATE
	// snapshot predates the refresh commit. The second lookup must see history.
	raceToken, err := svc.Login(ctx, "fixture", "longpassword123")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(raceToken.RefreshToken))
	oldHash := hex.EncodeToString(sum[:])
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var sessionID string
	if err = tx.QueryRow(ctx, `SELECT id FROM student_sessions WHERE token_hash=$1 FOR UPDATE`, oldHash).Scan(&sessionID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- svc.Logout(ctx, raceToken.RefreshToken, "") }()
	deadline := time.Now().Add(5 * time.Second)
	blocked := false
	for time.Now().Before(deadline) {
		if err = db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE wait_event_type='Lock' AND query LIKE 'UPDATE student_sessions SET revoked_at=%')`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("logout did not reach the session lock")
	}
	if _, err = tx.Exec(ctx, `INSERT INTO student_refresh_history(token_hash,session_id,expires_at) SELECT token_hash,id,expires_at FROM student_sessions WHERE id=$1`, sessionID); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE student_sessions SET token_hash=repeat('b',64) WHERE id=$1`, sessionID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Authenticate(ctx, raceToken.AccessToken); !errors.Is(err, studentauth.ErrInvalidSession) {
		t.Fatalf("racing logout left session active: %v", err)
	}

	const actor = "55555555-5555-4555-8555-555555555555"
	if _, err = db.Pool.Exec(ctx, `INSERT INTO accounts(id,student_no,login_name,name,password_hash,status) VALUES($1,'admin-fixture','admin-fixture','admin','hash','ACTIVE')`, actor); err != nil {
		t.Fatal(err)
	}
	admin := studentauth.NewAdmin(store.StudentAuthStore{DB: db}, "default-password")
	page, err := admin.List(ctx, studentauth.AccountFilter{Page: 1, PageSize: 20})
	if err != nil || page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("directory: %+v %v", page, err)
	}
	item := page.Items[0]
	target := studentauth.AccountTarget{AccountID: item.AccountID, Version: item.Version}
	if err = admin.SetStatus(ctx, actor, []studentauth.AccountTarget{target}, "DISABLED", "fixture"); err != nil {
		t.Fatal(err)
	}
	if err = admin.SetStatus(ctx, actor, []studentauth.AccountTarget{target}, "ACTIVE", "fixture"); !errors.Is(err, studentauth.ErrVersionConflict) {
		t.Fatalf("stale status: %v", err)
	} else {
		var conflict studentauth.VersionConflict
		if !errors.As(err, &conflict) || conflict.Index != 0 {
			t.Fatalf("conflict index: %v", err)
		}
	}
	target.Version++
	if err = admin.Reset(ctx, actor, target, "fixture"); err != nil {
		t.Fatal(err)
	}
	page, err = admin.List(ctx, studentauth.AccountFilter{Page: 1, PageSize: 20})
	if err != nil || page.Items[0].AccountStatus != "DISABLED" {
		t.Fatalf("reset changed disabled status: %+v %v", page, err)
	}
	if _, err = svc.Login(ctx, "fixture", "default-password"); !errors.Is(err, studentauth.ErrInvalidCredentials) {
		t.Fatalf("disabled login: %v", err)
	}
}
