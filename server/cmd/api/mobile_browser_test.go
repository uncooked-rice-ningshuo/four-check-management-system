package main

import (
	"bytes"
	"context"
	"encoding/json"
	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/httpapi"
	"four-check-management-system/server/internal/store"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestMobileBrowser mounts the production app on the same loopback host as the
// real Gin API. No upload endpoints or object storage are needed for this flow.
func TestMobileBrowser(t *testing.T) {
	url := os.Getenv("MOBILE_BROWSER_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires an isolated database and mobile production build")
	}
	ctx := context.Background()
	db, e := store.Open(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	paths, e := filepath.Glob("../../migrations/*.sql")
	if e != nil || len(paths) == 0 {
		t.Fatal("missing migrations")
	}
	for _, path := range append(paths, "../../internal/store/testdata/phase_two_extension_seed.sql") {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Pool.Exec(ctx, string(b)); err != nil {
			t.Fatal(path, err)
		}
	}
	pass := uuid.NewString()
	hash, e := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Pool.Exec(ctx, `UPDATE accounts SET is_super_admin=true,system_role='SUPER_ADMIN',password_hash=$1 WHERE login_name='extension-fixture'`, string(hash)); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Pool.Exec(ctx, `UPDATE mobile_write_gates SET enabled=true;
 INSERT INTO students(id,student_no,name,grade_id,class_id)
 SELECT gen_random_uuid(),'S-OTHER','Alternate student',grade_id,class_id FROM students WHERE id='a0000000-0000-0000-0000-000000000007';
 -- Options must include configured classes and weeks with zero records.
 INSERT INTO classes(id,grade_id,name) SELECT 'b0000000-0000-0000-0000-000000000026',grade_id,'未录入班级' FROM classes WHERE id='a0000000-0000-0000-0000-000000000006';
 INSERT INTO semester_weeks(id,semester_id,week_no,start_date,end_date,attendance_penalty_multiplier)
 VALUES('b0000000-0000-0000-0000-000000000027','a0000000-0000-0000-0000-000000000003',10,'2026-11-03','2026-11-09',1);
 -- Additional draft pages use a separate week so the eight main cases stay deterministic.
 INSERT INTO semester_weeks(id,semester_id,week_no,start_date,end_date,attendance_penalty_multiplier)
 VALUES('a0000000-0000-0000-0000-000000000015','a0000000-0000-0000-0000-000000000003',2,'2026-09-08','2026-09-14',1);
 WITH extra AS (
 INSERT INTO inspection_records(id,inspection_type_id,semester_id,week_id,department_id,occurred_at,source,dedup_key,created_by,remark)
 SELECT gen_random_uuid(),inspection_type_id,semester_id,'a0000000-0000-0000-0000-000000000015',department_id,
 occurred_at+interval '7 days'+n*interval '1 minute',source,lpad(n::text,64,'0'),created_by,'合成跨页用例'
 FROM inspection_records CROSS JOIN generate_series(1,21) n WHERE id='a0000000-0000-0000-0000-000000000014' RETURNING id)
 INSERT INTO attendance_details(record_id,course_id,absence_hours,period_text,classroom_id)
 SELECT extra.id,course_id,absence_hours,period_text,classroom_id FROM extra CROSS JOIN attendance_details WHERE record_id='a0000000-0000-0000-0000-000000000014';
 UPDATE students SET dormitory_id='a0000000-0000-0000-0000-000000000012';
 UPDATE semester_weeks SET attendance_penalty_multiplier=1;
 INSERT INTO department_inspection_scopes(department_id,inspection_type_id,enabled,can_enter,can_review)
 SELECT '10000000-0000-0000-0000-000000000002',id,true,true,true FROM inspection_types ON CONFLICT(department_id,inspection_type_id) DO UPDATE SET enabled=true,can_enter=true,can_review=true;`); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Pool.Exec(ctx, `INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role,is_super_admin,must_change_password)
 VALUES(gen_random_uuid(),'second-fixture','虚构测试人',$1,'ACTIVE','SYSTEM','MEMBER',false,false)`, string(hash)); e != nil {
		t.Fatal(e)
	}
	web := auth.NewService(db, db, []byte(uuid.NewString()), time.Hour, time.Hour)
	services := newApplicationServices(db, nil, 0)
	services.MobileAuth = auth.NewMobileService(db, store.MobileSessions{DB: db}, []byte(uuid.NewString()), time.Hour, time.Hour)
	services.MobileOperations = db
	mux := http.NewServeMux()
	api := httpapi.NewRouter(web, false, services)
	var stale, edited sync.Once
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		// Simulate a concurrent Web save before the mobile editor refetches.
		if id := r.Header.Get("X-Fixture-Edit"); id != "" && r.URL.Path == "/api/v1/mobile/inspections/"+id+"/edit-options" {
			edited.Do(func() {
				if tag, err := db.Pool.Exec(r.Context(), "UPDATE inspection_records SET row_version=row_version+1,remark='外部修订' WHERE id=$1", id); err != nil || tag.RowsAffected() != 1 {
					t.Error("fixture edit failed")
				}
			})
		}
		// The isolated second week changes between selection and verification.
		if r.Header.Get("X-Fixture-Stale") == "yes" && r.URL.Path == "/api/v1/mobile/submission-candidates/verify" {
			stale.Do(func() {
				if _, err := db.Pool.Exec(r.Context(), `UPDATE inspection_records SET row_version=row_version+1 WHERE week_id='a0000000-0000-0000-0000-000000000015'`); err != nil {
					t.Error(err)
				}
			})
		}
		api.ServeHTTP(w, r)
	})
	mux.Handle("/m/assets/", http.StripPrefix("/m/", http.FileServer(http.Dir("../../../apps/mobile/dist"))))
	mux.HandleFunc("/m/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "../../../apps/mobile/dist/index.html")
	})
	host := httptest.NewServer(mux)
	defer host.Close()
	webLogin, e := web.Login(ctx, "extension-fixture", pass)
	if e != nil {
		t.Fatal(e)
	}
	payload, e := json.Marshal(map[string]string{"url": host.URL, "password": pass, "web": webLogin.AccessToken})
	if e != nil {
		t.Fatal(e)
	}
	child := exec.CommandContext(t.Context(), "node", "../../scripts/mobile-browser.mjs")
	child.Stdin = bytes.NewReader(payload)
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	if e = child.Run(); e != nil {
		t.Fatal(e)
	}
	var applied int
	if e = db.Pool.QueryRow(ctx, "SELECT count(*) FROM mobile_operations WHERE outcome='APPLIED'").Scan(&applied); e != nil || applied != 32 {
		t.Fatal("unexpected number of committed operations", applied, e)
	}
}
