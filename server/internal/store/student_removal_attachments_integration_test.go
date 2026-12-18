package store

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/storage"
	"four-check-management-system/server/internal/studentremoval"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func TestStudentRemovalProofPostgresMinIO(t *testing.T) {
	databaseURL := os.Getenv("REMOVAL_PROOF_TEST_DATABASE_URL")
	endpoint, accessKey, secretKey := os.Getenv("TEST_MINIO_ENDPOINT"), os.Getenv("TEST_MINIO_ACCESS_KEY"), os.Getenv("TEST_MINIO_SECRET_KEY")
	if databaseURL == "" || endpoint == "" || accessKey == "" || secretKey == "" {
		t.Skip("requires an empty disposable REMOVAL_PROOF_TEST_DATABASE_URL and disposable TEST_MINIO settings")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var existing bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.accounts') IS NOT NULL").Scan(&existing); err != nil || existing {
		t.Fatal("requires an empty disposable database", err)
	}
	migrations, err := filepath.Glob("../../migrations/*.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("find migrations: %v", err)
	}
	for _, path := range append(migrations, "testdata/phase_two_extension_seed.sql") {
		sql, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("load %s: %v", path, err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	useTLS := os.Getenv("TEST_MINIO_USE_TLS") == "true"
	client, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(accessKey, secretKey, ""), Secure: useTLS})
	if err != nil {
		t.Fatal(err)
	}
	bucket := "removal-proof-" + uuid.NewString()
	if err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for object := range client.ListObjects(cleanup, bucket, minio.ListObjectsOptions{Recursive: true}) {
			if object.Err != nil {
				t.Error(object.Err)
			} else if err := client.RemoveObject(cleanup, bucket, object.Key, minio.RemoveObjectOptions{}); err != nil {
				t.Error(err)
			}
		}
		if err := client.RemoveBucket(cleanup, bucket); err != nil {
			t.Error(err)
		}
	})
	objects, err := storage.NewMinIO(storage.MinIOConfig{
		Endpoint: endpoint, AccessKey: accessKey, SecretKey: secretKey, Bucket: bucket, UseTLS: useTLS,
		ConnectTimeout: 3 * time.Second, OperationTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	store := &Postgres{Pool: pool}
	students := studentremoval.New(store)
	students.SetObjects(objects)
	office := studentremoval.NewManagement(store, permission.NewService(store), students)

	const (
		staffID    = "a0000000-0000-0000-0000-000000000001"
		semesterID = "a0000000-0000-0000-0000-000000000003"
		weekID     = "a0000000-0000-0000-0000-000000000004"
		studentID  = "a0000000-0000-0000-0000-000000000007"
		recordID   = "a0000000-0000-0000-0000-000000000014"
	)
	unprivileged, studentAccount, otherStudent, otherAccount := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("UPDATE accounts SET system_role='SUPER_ADMIN',is_super_admin=TRUE WHERE id=$1", staffID)
	exec(`INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role)
VALUES($1,'proof-outsider','Synthetic outsider','unused','ACTIVE','SYSTEM','MEMBER')`, unprivileged)
	exec("INSERT INTO students(id,student_no,name,grade_id,class_id) SELECT $1,'S-PROOF-PEER',name,grade_id,class_id FROM students WHERE id=$2", otherStudent, studentID)
	exec("INSERT INTO student_accounts(id,student_id,password_hash) VALUES($1,$2,'unused'),($3,$4,'unused')", studentAccount, studentID, otherAccount, otherStudent)

	var proof bytes.Buffer
	if err := png.Encode(&proof, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	upload := func(student, account string) string {
		t.Helper()
		attachment, err := students.Upload(ctx, student, account, bytes.NewReader(proof.Bytes()))
		if err != nil || attachment.ID == "" {
			t.Fatalf("upload a synthetic proof: %+v, %v", attachment, err)
		}
		return attachment.ID
	}
	assertRead := func(stream io.ReadCloser, mime string, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		data, err := io.ReadAll(stream)
		if err != nil || mime != "image/png" || !bytes.Equal(data, proof.Bytes()) {
			t.Fatalf("wrong proof MIME or bytes: %s, %v", mime, err)
		}
	}
	assertCount := func(want int) {
		t.Helper()
		var objectCount, rowCount int
		for object := range client.ListObjects(ctx, bucket, minio.ListObjectsOptions{Recursive: true}) {
			if object.Err != nil {
				t.Fatal(object.Err)
			}
			objectCount++
		}
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM student_removal_attachments WHERE expired_at IS NULL").Scan(&rowCount); err != nil || rowCount != want || objectCount != want {
			t.Fatalf("live proof counts PostgreSQL/MinIO = %d/%d, want %d: %v", rowCount, objectCount, want, err)
		}
	}
	for name, data := range map[string][]byte{"forged PNG": append([]byte("\x89PNG\r\n\x1a\n"), []byte("invalid pixels")...), "oversized": make([]byte, 5<<20+1)} {
		if _, err := students.Upload(ctx, studentID, studentAccount, bytes.NewReader(data)); !errors.Is(err, studentremoval.ErrInvalidRequest) {
			t.Fatalf("%s proof was not rejected: %v", name, err)
		}
	}
	assertCount(0)
	oldProof := upload(studentID, studentAccount)
	newProof := upload(otherStudent, otherAccount)
	assertRead(students.ReadAttachment(ctx, studentID, studentAccount, oldProof))
	if stream, _, err := students.ReadAttachment(ctx, otherStudent, otherAccount, oldProof); !errors.Is(err, studentremoval.ErrNotFound) {
		if stream != nil {
			_ = stream.Close()
		}
		t.Fatalf("other student could read proof: %v", err)
	}

	exec(`CREATE FUNCTION fail_removal_proof_audit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.action='STUDENT_REMOVAL_ATTACHMENT_UPLOADED' THEN
    RAISE EXCEPTION 'fixture upload audit failure';
  END IF;
  RETURN NEW;
END;
$$;
CREATE TRIGGER fail_removal_proof_audit BEFORE INSERT ON audit_logs FOR EACH ROW EXECUTE FUNCTION fail_removal_proof_audit()`)
	if _, err := students.Upload(ctx, studentID, studentAccount, bytes.NewReader(proof.Bytes())); err == nil {
		t.Fatal("upload returned success after its audit failed")
	}
	exec("DROP TRIGGER fail_removal_proof_audit ON audit_logs")
	assertCount(2)

	report, reportVersion := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO weekly_reports(id,semester_id,week_id,status,current_version,created_by,updated_by,finalized_by,finalized_at)
VALUES($1,$2,$3,'FINALIZED',1,$4,$4,$4,now())`, report, semesterID, weekID, staffID)
	exec(`INSERT INTO weekly_report_versions(id,report_id,version_no,content_json,source_fingerprint,created_by)
VALUES($1,$2,1,'{}',repeat('f',64),$3)`, reportVersion, report, staffID)
	exec("INSERT INTO weekly_report_reviews(id,report_id,report_version_id,action,actor_id) VALUES($1,$2,$3,'FINALIZED',$4)", uuid.NewString(), report, reportVersion, staffID)
	for _, fixture := range []struct{ student, attachment, age string }{
		{studentID, oldProof, "5 years"},
		{otherStudent, newProof, "3 years"},
	} {
		application := uuid.NewString()
		exec(`INSERT INTO student_removal_applications(id,report_id,inspection_record_id,student_id,status,submission_version,applied_version_id)
VALUES($1,$2,$3,$4,'PUBLISHED',1,$5)`, application, report, recordID, fixture.student, reportVersion)
		exec(`INSERT INTO student_removal_submissions(application_id,version,report_id,publication_version_id,description,submitted_at)
VALUES($1,1,$2,$3,'Synthetic proof',now() - $4::interval)`, application, report, reportVersion, fixture.age)
		exec("UPDATE student_removal_attachments SET application_id=$1,submission_version=1 WHERE id=$2", application, fixture.attachment)
	}
	assertRead(office.ReadAttachment(ctx, staffID, report, oldProof, audit.Metadata{ActorID: staffID}))
	if stream, _, err := office.ReadAttachment(ctx, unprivileged, report, oldProof, audit.Metadata{ActorID: unprivileged}); !errors.Is(err, studentremoval.ErrForbidden) {
		if stream != nil {
			_ = stream.Close()
		}
		t.Fatalf("unprivileged staff could read proof: %v", err)
	}
	if stream, _, err := office.ReadAttachment(ctx, staffID, uuid.NewString(), oldProof, audit.Metadata{ActorID: staffID}); !errors.Is(err, studentremoval.ErrNotFound) {
		if stream != nil {
			_ = stream.Close()
		}
		t.Fatalf("proof could be read through an unrelated report: %v", err)
	}
	var uploads, studentReads, staffReads int
	err = pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE action='STUDENT_REMOVAL_ATTACHMENT_UPLOADED'),
 count(*) FILTER(WHERE action='STUDENT_REMOVAL_ATTACHMENT_READ' AND student_actor_id=$1),
 count(*) FILTER(WHERE action='STUDENT_REMOVAL_ATTACHMENT_READ' AND actor_id=$2)
FROM audit_logs WHERE resource_id=$3`, studentAccount, staffID, oldProof).Scan(&uploads, &studentReads, &staffReads)
	if err != nil || uploads != 1 || studentReads != 1 || staffReads != 1 {
		t.Fatalf("old proof audit upload/student read/staff read = %d/%d/%d, %v", uploads, studentReads, staffReads, err)
	}

	deleteUnavailable := errors.New("synthetic object-store deletion failure")
	if cleaned, err := store.ExpireRemovalProof(ctx, func(context.Context, string) error { return deleteUnavailable }); cleaned || !errors.Is(err, deleteUnavailable) {
		t.Fatalf("storage failure should leave pending proof available for retry: %t, %v", cleaned, err)
	}
	assertCount(2)
	if cleaned, err := store.ExpireRemovalProof(ctx, objects.Remove); err != nil || !cleaned {
		t.Fatalf("retry should expire the eligible proof: %t, %v", cleaned, err)
	}
	assertCount(1)
	if cleaned, err := store.ExpireRemovalProof(ctx, objects.Remove); err != nil || cleaned {
		t.Fatalf("proof before retention threshold should remain intact: %t, %v", cleaned, err)
	}
	if stream, _, err := students.ReadAttachment(ctx, studentID, studentAccount, oldProof); !errors.Is(err, studentremoval.ErrNotFound) {
		if stream != nil {
			_ = stream.Close()
		}
		t.Fatalf("expired proof remained accessible: %v", err)
	}
	assertRead(students.ReadAttachment(ctx, otherStudent, otherAccount, newProof))
	var auditRetained bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM audit_logs WHERE resource_id=$1 AND action='STUDENT_REMOVAL_ATTACHMENT_UPLOADED')", oldProof).Scan(&auditRetained); err != nil || !auditRetained {
		t.Fatalf("proof expiration lost its upload audit: %t, %v", auditRetained, err)
	}
}
