package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"four-check-management-system/server/internal/documentpreview"
	"four-check-management-system/server/internal/inbox"
	"four-check-management-system/server/internal/observability"
	"log"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"four-check-management-system/server/internal/academic"
	"four-check-management-system/server/internal/academicimport"
	"four-check-management-system/server/internal/auth"
	"four-check-management-system/server/internal/dashboard"
	"four-check-management-system/server/internal/dictionary"
	"four-check-management-system/server/internal/disciplineconfig"
	"four-check-management-system/server/internal/httpapi"
	"four-check-management-system/server/internal/importjob"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/masterdata"
	"four-check-management-system/server/internal/masterdataimport"
	"four-check-management-system/server/internal/organization"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/reporting"
	"four-check-management-system/server/internal/reportoutput"
	"four-check-management-system/server/internal/storage"
	"four-check-management-system/server/internal/store"
	"four-check-management-system/server/internal/studentauth"
	"four-check-management-system/server/internal/studentremoval"
	"four-check-management-system/server/internal/workflow"
)

type storageRuntimeConfig struct {
	MinIO       storage.MinIOConfig
	MaxFileSize int64
}

func main() {
	if path := os.Getenv("OBSERVABILITY_LOG_PATH"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			log.Print("observability log unavailable")
		} else {
			httpapi.SetObservationLog(observability.AsyncLogSink(f))
		}
	}
	sampleRate := 0.1
	tracingEndpoint := os.Getenv("OBSERVABILITY_OTLP_ENDPOINT")
	if raw := os.Getenv("OBSERVABILITY_TRACE_SAMPLE_RATE"); raw != "" {
		parsed, parseErr := strconv.ParseFloat(raw, 64)
		if parseErr != nil || math.IsNaN(parsed) || parsed < 0 || parsed > 1 {
			log.Print("observability tracing disabled: invalid sample rate")
			tracingEndpoint = ""
		} else {
			sampleRate = parsed
		}
	}
	shutdownTracing, err := observability.Start(context.Background(), tracingEndpoint, sampleRate)
	if err != nil {
		log.Print("observability tracing disabled: invalid configuration")
		shutdownTracing = func(context.Context) error { return nil }
	}

	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = shutdownTracing(ctx)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := store.Open(ctx, mustEnv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err := db.Ready(ctx); err != nil {
		log.Fatal("database schema is not ready; apply pending migrations before starting the API: ", err)
	}
	storageConfig, err := loadStorageConfig(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	objectStorage, err := storage.NewMinIO(storageConfig.MinIO)
	if err != nil {
		log.Fatal("invalid MinIO configuration")
	}
	if len(os.Args) == 2 && os.Args[1] == "expire-removal-proofs" {
		for count := 0; ; count++ {
			cleanup, stop := context.WithTimeout(context.Background(), time.Minute)
			removed, err := db.ExpireRemovalProof(cleanup, objectStorage.Remove)
			stop()
			if err != nil {
				log.Fatal("proof cleanup failed")
			}
			if !removed {
				log.Printf("expired removal proofs: %d", count)
				return
			}
		}
	}
	storageService := storage.NewService(db, objectStorage, storageConfig.MaxFileSize)
	jwtSecret := []byte(mustEnv("JWT_SECRET"))
	svc := auth.NewService(db, db, jwtSecret, 15*time.Minute, 7*24*time.Hour)
	var studentService *studentauth.Service
	studentDefault, configured := os.LookupEnv("STUDENT_DEFAULT_PASSWORD")
	if configured {
		if utf8.RuneCountInString(studentDefault) < 12 || len(studentDefault) > 72 {
			log.Fatal("invalid STUDENT_DEFAULT_PASSWORD length")
		}
		var modelReady bool
		if err := db.Pool.QueryRow(ctx, `SELECT to_regclass('public.student_accounts') IS NOT NULL AND to_regclass('public.student_sessions') IS NOT NULL AND to_regclass('public.student_refresh_history') IS NOT NULL AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='audit_logs' AND column_name='student_actor_id') AND EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid=to_regclass('public.students') AND tgname='student_eligibility_revoke_sessions' AND NOT tgisinternal)`).Scan(&modelReady); err != nil || !modelReady {
			log.Fatal("student account schema is not ready; apply migration 090")
		}
		mac := hmac.New(sha256.New, jwtSecret)
		_, _ = mac.Write([]byte("four-check-student-session-v1"))
		studentService = studentauth.New(store.StudentAuthStore{DB: db}, mac.Sum(nil), 15*time.Minute, 7*24*time.Hour, studentDefault)
	} else {
		log.Print("student account capability disabled: STUDENT_DEFAULT_PASSWORD is not configured")
	}
	if _, err := svc.BootstrapAdmin(ctx, envOr("BOOTSTRAP_ADMIN_LOGIN", "admin"), envOr("BOOTSTRAP_ADMIN_NAME", "系统管理员"), mustEnv("BOOTSTRAP_ADMIN_PASSWORD")); err != nil {
		log.Fatal(err)
	}
	services := newApplicationServices(db, storageService, storageConfig.MaxFileSize)
	services.StudentAuth = studentService
	// Mobile remains disabled until mixed-version rejection has been verified.
	if os.Getenv("MOBILE_AUTH_COMPAT_VERIFIED") == "true" {
		mobileSecret := []byte(os.Getenv("MOBILE_JWT_SECRET"))
		mac := hmac.New(sha256.New, jwtSecret)
		_, _ = mac.Write([]byte("four-check-student-session-v1"))
		if mobileSecretValid(mobileSecret, jwtSecret, mac.Sum(nil)) {
			services.MobileOperations = db
			services.MobileAuth = auth.NewMobileService(db, store.MobileSessions{DB: db}, mobileSecret, 15*time.Minute, 7*24*time.Hour)
		} else {
			log.Print("mobile authentication disabled: invalid signing key configuration")
		}
	}
	services.Documents = documentpreview.New(db, objectStorage)
	services.StudentRemoval = studentremoval.New(db)
	services.StudentRemoval.SetObjects(objectStorage)
	services.StudentRemovalManagement = studentremoval.NewManagement(db, services.Permission, services.StudentRemoval)
	if studentService != nil {
		services.StudentAdmin = studentauth.NewAdmin(store.StudentAuthStore{DB: db}, studentDefault)
	}
	services.PostgresReady = db
	services.ObjectStorageReady = objectStorage
	services.RUMEnabled = os.Getenv("OBSERVABILITY_RUM_ENABLED") == "true"
	r := httpapi.NewRouter(svc, os.Getenv("COOKIE_SECURE") == "true", services)
	if err := httpapi.ConfigureTrustedProxies(r, os.Getenv("TRUSTED_PROXY_CIDRS")); err != nil {
		log.Fatal(err)
	}
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("api listening on %s", addr)
	workerCtx, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	go services.Documents.Warm(workerCtx)
	go runDisciplineDeadlineWorker(workerCtx, db)
	if err := r.Run(addr); err != nil {
		log.Fatal(err)
	}
}

func runDisciplineDeadlineWorker(ctx context.Context, db *store.Postgres) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		changed, err := db.ConfirmExpiredDisciplineCases(ctx)
		if err != nil && ctx.Err() == nil {
			log.Print("discipline deadline scan failed; will retry")
		}
		if err == nil && changed == 100 {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func newApplicationServices(db *store.Postgres, storageService *storage.Service, maxUploadBytes int64) httpapi.AdminServices {
	organizationService := organization.NewService(db)
	academicService := academic.NewService(db)
	permissionService := permission.NewService(db)
	reportService := reporting.NewService(db, permissionService)
	manualAttendance := inspection.NewManualService(db, importjob.NewAttendanceAdapter(db), academicService, organizationService, permissionService)
	return httpapi.AdminServices{Inbox: inbox.New(db),
		Organization: organizationService, Academic: academicService, ReportGrades: academic.NewReportGradeService(db), Permission: permissionService,
		AcademicWeekImports: academicimport.NewService(db, academicService, maxUploadBytes),
		MasterData:          masterdata.NewService(db), MasterDataImports: masterdataimport.NewService(db, db, maxUploadBytes),
		Dictionary: dictionary.NewService(db), Storage: storageService,
		ImportRollback: importjob.NewRollbackService(db, permissionService),
		ImportJobs:     importjob.NewInspectionImportService(db, storageService, importjob.NewAttendanceAdapter(db), importjob.NewMorningAdapter(db), importjob.NewLateReturnAdapter(db), importjob.NewDormitoryHygieneAdapter(db), importjob.NewClassroomHygieneAdapter(db), maxUploadBytes, importjob.NewEveningSelfStudyAdapter(db), importjob.NewPublicDormitoryHygieneAdapter(db)),
		Attendance:     inspection.NewService(db), ImportFiles: storageService, ImportMaxUploadBytes: maxUploadBytes,
		ManualAttendance:         manualAttendance,
		Inspections:              inspection.NewRecordService(db, permissionService),
		MorningSchedules:         inspection.NewMorningScheduleService(db, permissionService),
		InspectionOptions:        inspection.NewEntryOptionService(db, permissionService),
		InspectionContextOptions: inspection.NewContextOptionService(db, permissionService),
		WorkContext:              academic.NewWorkContextService(db),
		AttendanceMutations:      inspection.NewMutationService(db, manualAttendance, permissionService),
		Dashboard:                dashboard.NewService(db, academicService, organizationService, permissionService),
		Workflow:                 workflow.NewService(db, permissionService),
		Reporting:                reportService,
		ReportOutput:             reportoutput.NewService(db, storageService, permissionService, reportService),
		DisciplineConfig:         disciplineconfig.NewService(db),
	}
}

func loadStorageConfig(getenv func(string) string) (storageRuntimeConfig, error) {
	required := func(key string) (string, error) {
		value := getenv(key)
		if strings.TrimSpace(value) == "" {
			return "", fmt.Errorf("%s is required", key)
		}
		return value, nil
	}
	endpoint, err := required("MINIO_ENDPOINT")
	if err != nil {
		return storageRuntimeConfig{}, err
	}
	accessKey, err := required("MINIO_ACCESS_KEY")
	if err != nil {
		return storageRuntimeConfig{}, err
	}
	secretKey, err := required("MINIO_SECRET_KEY")
	if err != nil {
		return storageRuntimeConfig{}, err
	}
	bucket, err := required("MINIO_BUCKET")
	if err != nil {
		return storageRuntimeConfig{}, err
	}
	useTLSRaw, err := required("MINIO_USE_TLS")
	if err != nil {
		return storageRuntimeConfig{}, err
	}
	useTLS, err := strconv.ParseBool(useTLSRaw)
	if err != nil {
		return storageRuntimeConfig{}, fmt.Errorf("MINIO_USE_TLS must be true or false")
	}
	connectTimeout, err := positiveDuration(getenv("MINIO_CONNECT_TIMEOUT"), "MINIO_CONNECT_TIMEOUT")
	if err != nil {
		return storageRuntimeConfig{}, err
	}
	operationTimeout, err := positiveDuration(getenv("MINIO_OPERATION_TIMEOUT"), "MINIO_OPERATION_TIMEOUT")
	if err != nil {
		return storageRuntimeConfig{}, err
	}
	maxFileSize, err := strconv.ParseInt(getenv("MINIO_MAX_FILE_SIZE_BYTES"), 10, 64)
	if err != nil || maxFileSize <= 0 {
		return storageRuntimeConfig{}, fmt.Errorf("MINIO_MAX_FILE_SIZE_BYTES must be a positive integer")
	}
	region := getenv("MINIO_REGION")
	if region == "" {
		region = "us-east-1"
	}
	return storageRuntimeConfig{MinIO: storage.MinIOConfig{
		Endpoint: endpoint, AccessKey: accessKey, SecretKey: secretKey, Bucket: bucket, Region: region,
		UseTLS: useTLS, ConnectTimeout: connectTimeout, OperationTimeout: operationTimeout,
	}, MaxFileSize: maxFileSize}, nil
}

func positiveDuration(raw, key string) (time.Duration, error) {
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", key)
	}
	return value, nil
}
func envOr(k, fallback string) string {
	if value := os.Getenv(k); value != "" {
		return value
	}
	return fallback
}
func mustEnv(k string) string {
	v := os.Getenv(k)
	if v == "" {
		log.Fatalf("%s is required", k)
	}
	return v
}

// mobileSecretValid keeps mobile credentials isolated even during mixed-version rollouts.
func mobileSecretValid(mobileSecret, webSecret, studentSecret []byte) bool {
	return len(mobileSecret) >= 32 && !bytes.Equal(mobileSecret, webSecret) && !bytes.Equal(mobileSecret, studentSecret)
}
