package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/mobile"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"strings"
)

// The probe table simulates a business effect. This test covers the transaction
// boundary independently of record and department authorization tests.
func TestMobileResolve(t *testing.T) {
	db, ctx, s := mobileFixture(t)
	var err error
	if _, err = db.Pool.Exec(ctx, "CREATE TABLE probe(id uuid PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"CREATE", "UPDATE", "SUBMIT", "RESUBMIT"} {
		t.Run(kind, func(t *testing.T) {
			req := mobile.Request{OperationKey: uuid.NewString(), Operation: kind}
			payload := map[string]any{}
			switch kind {
			case "CREATE", "UPDATE":
				payload["record"] = map[string]any{"semesterId": rf("03"), "weekId": rf("04"), "inspectionTypeId": rf("05"), "details": map[string]int{"value": 1}}
				if kind == "UPDATE" {
					req.TargetID = uuid.NewString()
					payload["version"] = 1
					payload["reason"] = "fixture"
				}
			case "SUBMIT", "RESUBMIT":
				payload["records"] = []map[string]any{{"id": rf("07"), "version": 1}}
				if kind == "SUBMIT" {
					payload["scope"] = map[string]string{"semesterId": rf("03"), "weekId": rf("04"), "inspectionTypeId": rf("05")}
				} else {
					req.TargetID = uuid.NewString()
					payload["version"] = 1
				}
			}
			req.Payload, _ = json.Marshal(payload)
			op, err := req.Normalize()
			if err != nil {
				t.Fatal(err)
			}
			write := func(ctx context.Context, tx pgx.Tx) (mobileResult, error) {
				_, e := tx.Exec(ctx, "INSERT INTO probe VALUES($1)", op.Key)
				result := mobileResult{ResourceID: uuid.NewString(), Version: 1}
				if kind == "SUBMIT" || kind == "RESUBMIT" {
					n := 1
					result.Revision = &n
				}
				return result, e
			}
			injected := errors.New("abort before commit")
			_, err = db.runMobileOperation(ctx, s, op, func(ctx context.Context, tx pgx.Tx) (mobileResult, error) {
				r, e := write(ctx, tx)
				if e != nil {
					return r, e
				}
				return r, injected
			})
			if !errors.Is(err, injected) {
				t.Fatal(err)
			}
			if r, e := db.QueryMobileOperation(ctx, s, op.Key); !errors.Is(e, mobile.ErrMissing) {
				t.Fatal(r, e)
			}
			// Hold the first write before commit. Queries remain unknown while resolve waits.
			ready, release := make(chan struct{}), make(chan struct{})
			done := make(chan error, 1)
			go func() {
				_, e := db.runMobileOperation(ctx, s, op, func(ctx context.Context, tx pgx.Tx) (mobileResult, error) {
					r, e := write(ctx, tx)
					close(ready)
					select {
					case <-release:
					case <-ctx.Done():
						return r, ctx.Err()
					}
					return r, e
				})
				done <- e
			}()
			select {
			case <-ready:
			case e := <-done:
				t.Fatal(e)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if r, e := db.QueryMobileOperation(ctx, s, op.Key); !errors.Is(e, mobile.ErrMissing) {
				close(release)
				t.Fatal(r, e)
			}
			resolved := make(chan error, 1)
			concurrent := make(chan error, 1)
			go func() {
				r, e := db.runMobileOperation(ctx, s, op, write)
				if e == nil && r.Outcome != "APPLIED" {
					e = errors.New("failed concurrent replay")
				}
				concurrent <- e
			}()
			go func() {
				r, e := db.ResolveMobileOperation(ctx, s, req)
				if e == nil && r.Outcome != "APPLIED" {
					e = errors.New("lost committed write")
				}
				resolved <- e
			}()
			for {
				var waiting int
				if e := db.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted AND database=(SELECT oid FROM pg_database WHERE datname=current_database())`).Scan(&waiting); e != nil {
					close(release)
					t.Fatal(e)
				}
				if waiting >= 2 {
					break
				}
				select {
				case e := <-resolved:
					close(release)
					t.Fatal("resolve did not wait", e)
				case e := <-concurrent:
					close(release)
					t.Fatal("retry did not wait", e)
				case <-time.After(time.Millisecond):
				}
			}
			close(release)
			if e := <-concurrent; e != nil {
				t.Fatal(e)
			}
			if e := <-done; e != nil {
				t.Fatal(e)
			}
			if e := <-resolved; e != nil {
				t.Fatal(e)
			}
			req.Payload, _ = json.MarshalIndent(payload, "", " ")
			retry, _ := req.Normalize()
			r, e := db.runMobileOperation(ctx, s, retry, write)
			if e != nil || r.Outcome != "APPLIED" {
				t.Fatal(r, e)
			}
			if read, e := db.QueryMobileOperation(ctx, s, op.Key); e != nil || read != r {
				t.Fatal(read, e)
			}
			req.Payload = bytes.ReplaceAll(req.Payload, []byte(": 1"), []byte(": 2"))
			if _, e = db.ResolveMobileOperation(ctx, s, req); !errors.Is(e, mobile.ErrConflict) {
				t.Fatal(e)
			}
			req.OperationKey = uuid.NewString()
			if r, e = db.ResolveMobileOperation(ctx, s, req); e != nil || r.Outcome != "NOT_APPLIED" {
				t.Fatal(r, e)
			}
			late, _ := req.Normalize()
			if r, e = db.runMobileOperation(ctx, s, late, write); e != nil || r.Outcome != "NOT_APPLIED" {
				t.Fatal(r, e)
			}
		})
	}
	req := mobile.Request{OperationKey: uuid.NewString(), Operation: "RESUBMIT", TargetID: uuid.NewString(), Payload: []byte(`{"version":1,"records":[{"id":"a0000000-0000-0000-0000-000000000007","version":1}]}`)}
	op, err := req.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	// A receipt constraint violation must roll back even a successful callback.
	if _, err = db.runMobileOperation(ctx, s, op, func(ctx context.Context, tx pgx.Tx) (mobileResult, error) {
		_, e := tx.Exec(ctx, "INSERT INTO probe VALUES($1)", op.Key)
		return mobileResult{}, e
	}); err == nil {
		t.Fatal("invalid receipt committed")
	}
	var count int
	if err = db.Pool.QueryRow(ctx, "SELECT count(*) FROM probe").Scan(&count); err != nil || count != 4 {
		t.Fatal(count, err)
	}
	lock, e := db.Pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Rollback(ctx)
	if _, e = lock.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "mobile:"+s.ActorID+":"+op.Key); e != nil {
		t.Fatal(e)
	}
	if r, e := db.ResolveMobileOperation(ctx, s, req); e == nil || r.Outcome != "" {
		t.Fatal("timeout must not end attempt", r, e)
	}
	if e = lock.Rollback(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = db.QueryMobileOperation(ctx, s, op.Key); !errors.Is(e, mobile.ErrMissing) {
		t.Fatal(e)
	}
	if _, e = db.Pool.Exec(ctx, `INSERT INTO mobile_operations(actor_id,operation_key,operation,fingerprint,outcome) SELECT $1,gen_random_uuid(),'CREATE',decode(repeat('ab',32),'hex'),'NOT_APPLIED' FROM generate_series(1,30)`, s.ActorID); e != nil {
		t.Fatal(e)
	}
	if _, e = db.ResolveMobileOperation(ctx, s, req); !errors.Is(e, mobile.ErrQuota) {
		t.Fatal(e)
	}
	// A stale application clock cannot renew a refresh that expired during lock contention.
	if _, e = db.Pool.Exec(ctx, "UPDATE mobile_refresh_sessions SET expires_at=clock_timestamp()-interval '1 second' WHERE login_session_id=$1", s.SID); e != nil {
		t.Fatal(e)
	}
	sessions := MobileSessions{DB: db}
	e = sessions.Rotate(ctx, strings.Repeat("a", 64), time.Now().Add(-time.Minute), auth.RefreshSession{
		ID: uuid.NewString(), AccountID: s.ActorID, LoginSessionID: s.SID, TokenHash: strings.Repeat("c", 64), ExpiresAt: time.Now().Add(time.Hour)}, s.Version)
	if !errors.Is(e, auth.ErrInvalidRefreshToken) {
		t.Fatal("renewed expired refresh", e)
	}
	if _, e = db.Pool.Exec(ctx, "UPDATE mobile_refresh_sessions SET expires_at=clock_timestamp()+interval '1 hour' WHERE login_session_id=$1", s.SID); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Pool.Exec(ctx, "UPDATE mobile_refresh_sessions SET revoked_at=now() WHERE login_session_id=$1", s.SID); e != nil {
		t.Fatal(e)
	}
	if _, e = db.ResolveMobileOperation(ctx, s, req); !errors.Is(e, mobile.ErrSession) {
		t.Fatal(e)
	}
	if _, e = db.QueryMobileOperation(ctx, s, req.OperationKey); !errors.Is(e, mobile.ErrSession) {
		t.Fatal(e)
	}
	if _, err = db.Pool.Exec(ctx, "UPDATE login_sessions SET revoked_at=now() WHERE id=$1", s.SID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.QueryMobileOperation(ctx, s, uuid.NewString()); !errors.Is(err, mobile.ErrSession) {
		t.Fatal(err)
	}
}

func mobileFixture(t *testing.T) (*Postgres, context.Context, mobile.Session) {
	t.Helper()
	url := os.Getenv("MOBILE_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires empty disposable PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	db, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	files, err := filepath.Glob("../../migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatal("migrations missing")
	}
	for _, path := range append(files, "testdata/phase_two_extension_seed.sql") {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Pool.Exec(ctx, string(b)); e != nil {
			t.Fatal(path, e)
		}
	}
	s := mobile.Session{AccessExpiresAt: time.Now().Add(time.Hour), ActorID: rf("01"), SID: uuid.NewString()}
	if err = db.Pool.QueryRow(ctx, `INSERT INTO login_sessions(id,account_id,purpose,expires_at) VALUES ($1,$2,'MOBILE',now()+interval '1 hour') RETURNING (SELECT session_version FROM accounts WHERE id=$2)`, s.SID, s.ActorID).Scan(&s.Version); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Pool.Exec(ctx, `INSERT INTO mobile_refresh_sessions(id,account_id,token_hash,login_session_id,expires_at)
 VALUES($1,$2,repeat('a',64),$3,now()+interval '1 hour')`, uuid.NewString(), s.ActorID, s.SID); err != nil {
		t.Fatal(err)
	}
	return db, ctx, s
}

// Observe a blocked lock in PostgreSQL, rather than inferring ordering from a delay.
func TestMobileAuthorizationLockOrder(t *testing.T) {
	db, ctx, s := mobileFixture(t)
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			var blocked bool
			if e := db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks WHERE locktype='advisory' AND database=(SELECT oid FROM pg_database WHERE datname=current_database()) AND classid=42026 AND objid=301 AND NOT granted)`).Scan(&blocked); e != nil {
				t.Fatal(e)
			}
			if blocked {
				return
			}
			time.Sleep(time.Millisecond * 5)
		}
		t.Fatal("expected a waiter for authorization fence")
	}
	op, err := (mobile.Request{OperationKey: uuid.NewString(), Operation: "CREATE", Payload: json.RawMessage(`{"record":{"semesterId":"` + rf("03") + `","weekId":"` + rf("04") + `","inspectionTypeId":"` + rf("05") + `","details":{"value":1}}}`)}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	revoke := func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(42026,301)"); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, "UPDATE accounts SET session_version=session_version+1 WHERE id=$1", s.ActorID)
		return e
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err = revoke(tx); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, e := db.runMobileOperation(ctx, s, op, func(context.Context, pgx.Tx) (mobileResult, error) {
			return mobileResult{}, errors.New("unauthorized write")
		})
		done <- e
	}()
	wait()
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if e := <-done; !errors.Is(e, mobile.ErrSession) {
		t.Fatal("revocation first", e)
	}
	s.Version++
	tx2, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback(ctx)
	revoked := make(chan error, 1)
	_, err = db.runMobileOperation(ctx, s, op, func(context.Context, pgx.Tx) (mobileResult, error) {
		go func() {
			e := revoke(tx2)
			if e == nil {
				e = tx2.Commit(ctx)
			}
			revoked <- e
		}()
		wait()
		return mobileResult{ResourceID: uuid.NewString(), Version: 1}, nil
	})
	if err != nil && !errors.Is(err, mobile.ErrSession) {
		t.Fatal(err)
	}
	if e := <-revoked; e != nil {
		t.Fatal(e)
	}
	var count int
	if e := db.Pool.QueryRow(ctx, "SELECT count(*) FROM mobile_operations WHERE operation_key=$1 AND outcome='APPLIED'", op.Key).Scan(&count); e != nil || count != 1 {
		t.Fatal("write first", count, e)
	}
	if _, e := db.QueryMobileOperation(ctx, s, op.Key); !errors.Is(e, mobile.ErrSession) {
		t.Fatal("stale receipt", e)
	}
}
