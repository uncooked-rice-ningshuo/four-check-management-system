package store

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/permission"
	"four-check-management-system/server/internal/reporting"
	"four-check-management-system/server/internal/reportoutput"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"
)

func TestReportOutputSettingsPostgresMigrationAndVersion(t *testing.T) {
	databaseURL := os.Getenv("REPORT_OUTPUT_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("REPORT_OUTPUT_TEST_DATABASE_URL must point to an empty disposable database")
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
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range migrations {
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(contents)); err != nil {
			t.Fatalf("migration %s: %v", filepath.Base(path), err)
		}
	}
	store := &Postgres{Pool: pool}
	settings, err := store.GetOutputSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Version != 1 || len(settings.IntroductionDocument) != 0 {
		t.Fatalf("legacy settings: %+v", settings)
	}
	settings.Introduction = "虚构说明"
	settings.IntroductionDocument = json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","attrs":{"style":"body","textAlign":"right"},"content":[{"type":"text","text":"虚构说明"}]}]}`)
	updated, err := store.ReplaceOutputSettings(ctx, settings, audit.Metadata{})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 {
		t.Fatalf("version = %d", updated.Version)
	}
	read, err := store.GetOutputSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var savedDocument, requestedDocument any
	if err := json.Unmarshal(read.IntroductionDocument, &savedDocument); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(settings.IntroductionDocument, &requestedDocument); err != nil {
		t.Fatal(err)
	}
	if read.Version != 2 || !reflect.DeepEqual(savedDocument, requestedDocument) {
		t.Fatalf("stored settings: %+v", read)
	}
	if _, err := store.ReplaceOutputSettings(ctx, settings, audit.Metadata{}); !errors.Is(err, reportoutput.ErrConfigConflict) {
		t.Fatalf("stale save: %v", err)
	}
	actorID := uuid.NewString()
	hash, err := bcrypt.GenerateFromPassword([]byte("FictionalPreviewPassword123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role,is_super_admin,must_change_password) VALUES($1,$2,'预览测试账号',$3,'ACTIVE','SYSTEM','MEMBER',false,false)`, actorID, "preview-"+actorID, string(hash)); err != nil {
		t.Fatal(err)
	}
	t.Run("published discipline template and stale save", func(t *testing.T) {
		rule := uuid.NewString()
		if _, err := pool.Exec(ctx, `INSERT INTO discipline_rule_versions(id,version,status,created_by,published_by,published_at) VALUES($1,1,'PUBLISHED',$2,$2,now())`, rule, actorID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO discipline_rule_current(version_id) VALUES($1)`, rule); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO discipline_rule_groups(version_id,group_key,name,sort_order) VALUES($1,'evening','晚自习累计',1)`, rule); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO discipline_rule_tiers(group_id,code,name,lower_bound,sort_order,teacher_confirmation_required,authority_number,clause_reference)
 SELECT id,k,k,n,n,false,'文号'||k,'条款'||k FROM discipline_rule_groups CROSS JOIN (VALUES('FIRST',1),('SECOND',2)) AS tiers(k,n) WHERE version_id=$1`, rule); err != nil {
			t.Fatal(err)
		}
		entry := reportoutput.DisciplineTemplate{RuleID: rule, GroupKey: "evening", TierCode: "FIRST", Document: json.RawMessage(`{"schemaVersion":2,"content":[{"type":"paragraph","content":[{"type":"templateField","attrs":{"key":"discipline.studentName"}}]}]}`)}
		if err := store.SaveDocumentTemplate(ctx, entry, audit.Metadata{ActorID: actorID}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveDocumentTemplate(ctx, entry, audit.Metadata{ActorID: actorID}); !errors.Is(err, reportoutput.ErrConfigConflict) {
			t.Fatalf("stale save: %v", err)
		}
		list, err := store.ListDocumentTemplates(ctx)
		if err != nil || len(list) != 2 || list[0].Revision != 1 || list[0].AuthorityNumber != "文号FIRST" || list[1].ClauseReference != "条款SECOND" {
			t.Fatalf("saved revision: %+v %v", list, err)
		}
		entry.TierCode = "SECOND"
		entry.SourceTemplateID = list[0].TemplateID
		if err := store.SaveDocumentTemplate(ctx, entry, audit.Metadata{ActorID: actorID}); err != nil {
			t.Fatalf("unchanged copy should succeed: %v", err)
		}
		list, err = store.ListDocumentTemplates(ctx)
		if err != nil || list[1].Revision != 1 || list[0].TemplateID == list[1].TemplateID {
			t.Fatalf("tier copy: %v %v", list, err)
		}
		oldSource := list[0]
		updated := oldSource
		updated.Document = json.RawMessage(`{"schemaVersion":2,"orientation":"landscape","content":[{"type":"paragraph","attrs":{"border":"topBottom"},"content":[{"type":"templateField","attrs":{"key":"discipline.studentName"}}]}]}`)
		if err := store.SaveDocumentTemplate(ctx, updated, audit.Metadata{ActorID: actorID}); err != nil {
			t.Fatal(err)
		}
		entry.Revision = 1
		if err := store.SaveDocumentTemplate(ctx, entry, audit.Metadata{ActorID: actorID}); !errors.Is(err, reportoutput.ErrConfigConflict) {
			t.Fatalf("superseded source: %v", err)
		}
		list, err = store.ListDocumentTemplates(ctx)
		if err != nil || list[0].Revision != 2 {
			t.Fatalf("updated source revision: %+v %v", list, err)
		}
		overwrite := list[1]
		overwrite.SourceTemplateID = list[0].TemplateID
		overwrite.Document = list[0].Document
		if err := store.SaveDocumentTemplate(ctx, overwrite, audit.Metadata{ActorID: actorID}); err != nil {
			t.Fatalf("reuse onto configured tier should succeed: %v", err)
		}
		list, err = store.ListDocumentTemplates(ctx)
		if err != nil || list[1].Revision != 2 || list[0].TemplateID == list[1].TemplateID {
			t.Fatalf("overwritten tier copy: %+v %v", list, err)
		}

	})
	versionID := uuid.NewString()
	if err := store.RecordTransientOutput(ctx, reportoutput.File{ReportVersionID: versionID, Format: "WORD", TypeCodes: []string{"LATE_RETURN"}, Combined: true, SettingsVersion: 1}, 1024, audit.Metadata{ActorID: actorID}); err != nil {
		t.Fatal(err)
	}
	var outputRows, outputAudits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM report_output_files`).Scan(&outputRows); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_id=$1::uuid AND action='REPORT_OUTPUT_CHANGED' AND resource_type='reportOutputDownload' AND resource_id=$2`, actorID, versionID).Scan(&outputAudits); err != nil || outputRows != 0 || outputAudits != 1 {
		t.Fatalf("transient output rows=%d audits=%d err=%v", outputRows, outputAudits, err)
	}
	yearID, semesterID, weekID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO academic_years(id,name,start_date,end_date) VALUES($1,'虚构测试学年','2025-09-01','2026-08-31')`, yearID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO semesters(id,academic_year_id,code,name,start_date,end_date) VALUES($1,$2,'SECOND','虚构第二学期','2026-02-01','2026-07-01')`, semesterID, yearID); err != nil {
		t.Fatal(err)
	}
	firstSemesterID := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO semesters(id,academic_year_id,code,name,start_date,end_date) VALUES($1,$2,'FIRST','虚构第一学期','2025-09-01','2026-01-31')`, firstSemesterID, yearID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO semester_weeks(id,semester_id,week_no,start_date,end_date) VALUES($1,$2,8,'2026-03-22','2026-03-28')`, weekID, semesterID); err != nil {
		t.Fatal(err)
	}
	weekDates, err := store.ListWeekDates(ctx)
	if err != nil || len(weekDates) != 1 || weekDates[0].IssueDate != "" || weekDates[0].Version != 0 {
		t.Fatalf("unconfigured week dates: %+v err=%v", weekDates, err)
	}
	t.Run("approved case generates Word from snapshot; pending case is refused", func(t *testing.T) {
		report := uuid.NewString()
		if _, err := pool.Exec(ctx, `INSERT INTO weekly_reports(id,semester_id,week_id,created_by,updated_by) VALUES($1,$2,$3,$4,$4)`, report, semesterID, weekID, actorID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO weekly_report_versions(id,report_id,version_no,content_json,source_fingerprint,created_by) VALUES($1,$2,1,'{}',repeat('0',64),$3)`, versionID, report, actorID); err != nil {
			t.Fatal(err)
		}
		for _, status := range []string{"APPROVED", "PENDING"} {
			id := uuid.NewString()
			if _, err := pool.Exec(ctx, `INSERT INTO discipline_cases(id,semester_id,student_number,group_key,tier_code,report_version_id,rule_version_id,accumulated_amount,evidence,status,decision_source,decided_at,due_at)
                SELECT $1,$2,$3,'evening','FIRST',$4,version_id,3,'{"student":{"name":"虚构学生"},"tier":{"authority_number":"快照文号","clause_reference":"快照条款"}}',$5,CASE WHEN $5='APPROVED' THEN 'RULE' END,CASE WHEN $5='APPROVED' THEN timestamptz '2026-03-23 00:00+08' END,CASE WHEN $5='PENDING' THEN now()+interval '48 hours' END FROM discipline_rule_current`, id, semesterID, status, versionID, status); err != nil {
				t.Fatal(err)
			}
			if status == "APPROVED" {
				meta := audit.Metadata{ActorID: actorID}
				if _, _, err := store.ProcessDisciplineDocument(ctx, id, reportoutput.DocumentRequest{IssueNumber: "伪造字号"}, meta, true); !errors.Is(err, reportoutput.ErrInvalidSelection) {
					t.Fatalf("unissued export: %v", err)
				}
				if count, err := store.IssueDisciplineNumbers(ctx, false, []string{id}, meta); err != nil || count != 1 {
					t.Fatalf("issue: %d %v", count, err)
				}
				if count, err := store.IssueDisciplineNumbers(ctx, true, nil, meta); err != nil || count != 0 {
					t.Fatalf("retry: %d %v", count, err)
				}
				req := reportoutput.DisciplineBatchRequest{CaseIDs: []string{id}, Variant: "letterhead"}
				items, zipData, err := store.ProcessDisciplineBatch(ctx, req, meta, true)
				if err != nil || len(items) != 1 {
					t.Fatalf("batch output: %v %v", items, err)
				}
				z, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
				if err != nil || len(z.File) != 1 || z.File[0].Name != "红头版/院学发〔2025-2026-2〕1号.docx" {
					t.Fatalf("batch archive: %v %v", z, err)
				}
			}
			preview, data, err := store.ProcessDisciplineDocument(ctx, id, reportoutput.DocumentRequest{}, audit.Metadata{ActorID: actorID}, true)
			if status == "PENDING" {
				if !errors.Is(err, reportoutput.ErrNotFound) {
					t.Fatalf("pending case: %v", err)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if preview.Fields["discipline.authorityNumber"] != "快照文号" || preview.Fields["discipline.clauseReference"] != "快照条款" {
				t.Fatal("wrong evidence source", preview.Fields)
			}
			if preview.Fields["discipline.group"] != "晚自习累计" || preview.Fields["discipline.violationName"] != "晚自习累计" {
				t.Fatal("violationName should alias group name", preview.Fields)
			}
			if err := reportoutput.ValidateGeneratedFile("WORD", data); err != nil {
				t.Fatal(err)
			}
			if path := os.Getenv("DISCIPLINE_WORD_SAMPLE_PATH"); path != "" {
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
	date, err := store.SaveWeekDate(ctx, reportoutput.WeekDate{SemesterID: semesterID, WeekID: weekID, IssueDate: "2026-03-30", Version: 0}, audit.Metadata{ActorID: actorID})
	if err != nil || date.Version != 1 {
		t.Fatalf("save week date: %+v err=%v", date, err)
	}
	if _, err := store.SaveWeekDate(ctx, reportoutput.WeekDate{SemesterID: semesterID, WeekID: weekID, IssueDate: "2026-04-01", Version: 0}, audit.Metadata{ActorID: actorID}); !errors.Is(err, reportoutput.ErrConfigConflict) {
		t.Fatalf("stale week date: %v", err)
	}
	date.IssueDate = "2026-04-02"
	updatedDate, err := store.SaveWeekDate(ctx, date, audit.Metadata{ActorID: actorID})
	if err != nil || updatedDate.Version != 2 {
		t.Fatalf("update week date: %+v err=%v", updatedDate, err)
	}
	readDate, err := store.GetWeekDate(ctx, semesterID, weekID)
	if err != nil || readDate.IssueDate != "2026-04-02" || readDate.Version != 2 {
		t.Fatalf("read week date: %+v err=%v", readDate, err)
	}
	var dateAudits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_id=$1::uuid AND action='REPORT_OUTPUT_CHANGED' AND resource_type='reportOutputWeekDate' AND resource_id=$2::text`, actorID, weekID).Scan(&dateAudits); err != nil || dateAudits != 2 {
		t.Fatalf("week date audits=%d err=%v", dateAudits, err)
	}
	for index := 0; index < 10; index++ {
		if err := store.RecordOutputPreview(ctx, []string{"LATE_RETURN"}, audit.Metadata{ActorID: actorID}); err != nil {
			t.Fatalf("preview %d: %v", index, err)
		}
	}
	if err := store.RecordOutputPreview(ctx, []string{"LATE_RETURN"}, audit.Metadata{ActorID: actorID}); !errors.Is(err, reportoutput.ErrPreviewRateLimited) {
		t.Fatalf("eleventh preview: %v", err)
	}
	var auditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_id=$1 AND action='REPORT_OUTPUT_PREVIEWED' AND after_json::text NOT LIKE '%虚构说明%'`, actorID).Scan(&auditCount); err != nil || auditCount != 10 {
		t.Fatalf("preview audits=%d err=%v", auditCount, err)
	}
	t.Run("concurrent issuance and semester scoped counters", func(t *testing.T) {
		makeCase := func(sem, decided string) string {
			id := uuid.NewString()
			_, err := pool.Exec(ctx, `INSERT INTO discipline_cases(id,semester_id,student_number,group_key,tier_code,report_version_id,rule_version_id,accumulated_amount,evidence,status,decision_source,decided_at) SELECT $1,$2,$3,'evening','FIRST',$4,version_id,3,'{}','APPROVED','RULE',$5 FROM discipline_rule_current`, id, sem, "虚构"+id, versionID, decided)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		ids := []string{makeCase(semesterID, "2026-03-23 10:00+08"), makeCase(semesterID, "2026-03-23 11:00+08")}
		// The first allocation reaches the audit table before the second trips this fixture constraint.
		if _, err := pool.Exec(ctx, "ALTER TABLE discipline_issue_numbers ADD CONSTRAINT fixture_fail_second CHECK (case_id <> '"+ids[1]+"'::uuid)"); err != nil {
			t.Fatal(err)
		}
		if _, err := store.IssueDisciplineNumbers(ctx, false, ids, audit.Metadata{ActorID: actorID}); err == nil {
			t.Fatal("expected second allocation failure")
		}
		var remaining, audits, last int
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM discipline_issue_numbers WHERE case_id::text=ANY($1::text[])),(SELECT count(*) FROM audit_logs WHERE action='DISCIPLINE_NUMBER_ISSUED' AND resource_id=ANY($1::text[])),last_number FROM discipline_issue_counters WHERE semester_id=$2`, ids, semesterID).Scan(&remaining, &audits, &last); err != nil || remaining != 0 || audits != 0 || last != 1 {
			t.Fatalf("rollback rows=%d audits=%d last=%d err=%v", remaining, audits, last, err)
		}
		if _, err := pool.Exec(ctx, "ALTER TABLE discipline_issue_numbers DROP CONSTRAINT fixture_fail_second"); err != nil {
			t.Fatal(err)
		}
		var gate sync.WaitGroup
		gate.Add(1)
		results := make(chan error, 2)
		for i := 0; i < 2; i++ {
			go func() {
				gate.Wait()
				n, e := store.IssueDisciplineNumbers(ctx, false, ids, audit.Metadata{ActorID: actorID})
				if e == nil && n != 0 && n != len(ids) {
					e = fmt.Errorf("partial issuance %d", n)
				}
				results <- e
			}()
		}
		gate.Done()
		for i := 0; i < 2; i++ {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		var issued int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM discipline_issue_numbers WHERE case_id=ANY($1::uuid[])`, ids).Scan(&issued); err != nil || issued != 2 {
			t.Fatalf("issued=%d err=%v", issued, err)
		}
		first := makeCase(firstSemesterID, "2025-12-15 10:00+08")
		if n, e := store.IssueDisciplineNumbers(ctx, false, []string{first}, audit.Metadata{ActorID: actorID}); e != nil || n != 1 {
			t.Fatalf("first semester issue %d %v", n, e)
		}
		var firstNumber, secondNumber string
		if e := pool.QueryRow(ctx, `SELECT issue_number FROM discipline_issue_numbers WHERE case_id=$1`, first).Scan(&firstNumber); e != nil {
			t.Fatal(e)
		}
		if e := pool.QueryRow(ctx, `SELECT issue_number FROM discipline_issue_numbers WHERE case_id=$1`, ids[0]).Scan(&secondNumber); e != nil {
			t.Fatal(e)
		}
		if firstNumber != "院学发〔2025-2026-1〕1号" || secondNumber != "院学发〔2025-2026-2〕2号" {
			t.Fatalf("semester numbers %q %q", firstNumber, secondNumber)
		}
		// The configured first group sorts last by key, is checked last and was confirmed later.
		if _, err := pool.Exec(ctx, `INSERT INTO discipline_rule_groups(version_id,group_key,name,sort_order)
		SELECT version_id,'z-first','优先累计项',0 FROM discipline_rule_current`); err != nil {
			t.Fatal(err)
		}
		checkedFirst := makeCase(semesterID, "2026-03-24 09:00+08")
		checkedLast := makeCase(semesterID, "2026-03-24 10:00+08")
		if _, err := pool.Exec(ctx, `UPDATE discipline_cases SET group_key='z-first' WHERE id=$1`, checkedLast); err != nil {
			t.Fatal(err)
		}
		count, err := store.IssueDisciplineNumbers(ctx, false, []string{checkedFirst, checkedLast}, audit.Metadata{ActorID: actorID})
		if err != nil || count != 2 {
			t.Fatalf("group order batch count=%d err=%v", count, err)
		}
		var earlierGroup, laterGroup int
		if err := pool.QueryRow(ctx, `SELECT a.serial_number,b.serial_number FROM discipline_issue_numbers a,discipline_issue_numbers b WHERE a.case_id=$1 AND b.case_id=$2`, checkedLast, checkedFirst).Scan(&earlierGroup, &laterGroup); err != nil || earlierGroup != 4 || laterGroup != 5 {
			t.Fatalf("configured group order: got %d,%d; err=%v", earlierGroup, laterGroup, err)
		}

		// A numbered archive entry still displays the amount for its tier and retains the actual total.
		for _, tc := range []struct{ actual, upper, display int }{{11, 8, 7}, {11, 11, 10}, {11, 0, 11}, {9, 8, 7}, {9, 11, 9}, {7, 8, 7}} {
			id := uuid.NewString()
			_, err := pool.Exec(ctx, `INSERT INTO discipline_cases(id,semester_id,student_number,group_key,tier_code,report_version_id,rule_version_id,accumulated_amount,evidence,status,decision_source,decided_at)
                SELECT $1,$2,$3,'evening','FIRST',$4,version_id,$5,jsonb_build_object('student',jsonb_build_object('name','虚构学生'),'tier',jsonb_build_object('upper_bound',nullif($6::int,0),'authority_number','快照文号','clause_reference','快照条款')),'APPROVED','RULE',timestamptz '2026-03-24 10:00+08' FROM discipline_rule_current`, id, semesterID, "验收"+id, versionID, tc.actual, tc.upper)
			if err != nil {
				t.Fatal(err)
			}
			if n, err := store.IssueDisciplineNumbers(ctx, false, []string{id}, audit.Metadata{ActorID: actorID}); err != nil || n != 1 {
				t.Fatalf("number archive fixture: %d %v", n, err)
			}
			preview, doc, err := store.ProcessDisciplineDocument(ctx, id, reportoutput.DocumentRequest{}, audit.Metadata{ActorID: actorID}, true)
			if err != nil || preview.Fields["discipline.amount"] != fmt.Sprint(tc.display) {
				t.Fatalf("document amount for %+v: %v %v", tc, preview.Fields["discipline.amount"], err)
			}
			if err := reportoutput.ValidateGeneratedFile("WORD", doc); err != nil {
				t.Fatal(err)
			}
			exporter := reporting.NewService(store, reportWorkflowPermissionStub{permissions: []permission.EffectivePermission{
				{Action: "DISCIPLINE_ARCHIVE_VIEW", Effect: permission.EffectAllow}, {Action: "DISCIPLINE_ARCHIVE_EXPORT", Effect: permission.EffectAllow},
			}})
			data, err := exporter.ExportDisciplineArchive(ctx, actorID, reporting.ArchiveFilter{Student: "验收" + id}, audit.Metadata{})
			if err != nil {
				t.Fatal(err)
			}
			book, err := excelize.OpenReader(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			rows, err := book.GetRows("Sheet1")
			if closeErr := book.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err != nil || len(rows) != 2 || len(rows[1]) < 5 || rows[0][1] != "姓名" || rows[0][4] != "累计值" || rows[1][0] != "验收"+id || rows[1][4] != fmt.Sprint(tc.display) {
				t.Fatalf("Excel for %+v: %v %v", tc, rows, err)
			}
			for _, filter := range []reporting.ArchiveFilter{{Student: "验收" + id, Page: 1, PageSize: 20}, {CaseID: id, Page: 1, PageSize: 1}} {
				raw, err := store.DisciplineArchive(ctx, filter)
				if err != nil {
					t.Fatal(err)
				}
				var result struct {
					Items []struct {
						Amount, ActualAmount   int
						GroupName, IssueNumber string
					}
				}
				if err := json.Unmarshal(raw, &result); err != nil || len(result.Items) != 1 {
					t.Fatalf("archive count=%d err=%v", len(result.Items), err)
				}
				item := result.Items[0]
				if item.Amount != tc.display || item.ActualAmount != tc.actual || item.GroupName == "" || item.IssueNumber == "" {
					t.Fatalf("tier fixture %+v: got %+v", tc, item)
				}
			}
		}

	})
	t.Run("superseded rule case falls back to current rule template and reports unconfigured tier", func(t *testing.T) {
		oldRuleID := uuid.NewString()
		oldGroupID := uuid.NewString()
		if _, err := pool.Exec(ctx, `INSERT INTO discipline_rule_versions(id,version,status,created_by,published_by,published_at) VALUES($1,99,'SUPERSEDED',$2,$2,now()-interval '2 days')`, oldRuleID, actorID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO discipline_rule_groups(id,version_id,group_key,name,result_unit,sort_order) VALUES($1,$2,'evening','晚自习累计','次',1)`, oldGroupID, oldRuleID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO discipline_rule_tiers(group_id,code,name,lower_bound,teacher_confirmation_required,sort_order,authority_number,clause_reference) VALUES($1,'FIRST','通报批评',1,false,1,'旧版文号','旧版条款'),($1,'UNCONFIGURED','未配档位',5,false,2,'旧版文号','旧版条款')`, oldGroupID); err != nil {
			t.Fatal(err)
		}
		// Fallback case: old rule has no template binding, current rule has one for ('evening', 'FIRST').
		fallbackID := uuid.NewString()
		if _, err := pool.Exec(ctx, `INSERT INTO discipline_cases(id,semester_id,student_number,group_key,tier_code,report_version_id,rule_version_id,accumulated_amount,evidence,status,decision_source,decided_at)
            VALUES($1,$2,'fallback-student','evening','FIRST',$3,$4,3,'{"student":{"name":"回退学生"},"tier":{"authority_number":"旧版文号","clause_reference":"旧版条款"}}','APPROVED','RULE',timestamptz '2026-03-25 10:00+08')`, fallbackID, semesterID, versionID, oldRuleID); err != nil {
			t.Fatal(err)
		}
		meta := audit.Metadata{ActorID: actorID}
		if count, err := store.IssueDisciplineNumbers(ctx, false, []string{fallbackID}, meta); err != nil || count != 1 {
			t.Fatalf("issue fallback case: %d %v", count, err)
		}
		preview, data, err := store.ProcessDisciplineDocument(ctx, fallbackID, reportoutput.DocumentRequest{}, meta, true)
		if err != nil {
			t.Fatalf("fallback preview/export failed: %v", err)
		}
		if preview.TemplateID == "" || len(preview.Editions) == 0 || preview.Fields["discipline.authorityNumber"] != "旧版文号" {
			t.Fatalf("unexpected fallback preview: %+v", preview)
		}
		if err := reportoutput.ValidateGeneratedFile("WORD", data); err != nil {
			t.Fatalf("fallback word invalid: %v", err)
		}
		before, _, err := store.Documents(ctx, false, "", fallbackID, 1, 10)
		if err != nil || len(before) != 1 {
			t.Fatalf("list fallback document: %+v %v", before, err)
		}
		templates, err := store.ListDocumentTemplates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var current reportoutput.DisciplineTemplate
		for _, template := range templates {
			if template.TemplateID == preview.TemplateID {
				current = template
				break
			}
		}
		if current.TemplateID == "" {
			t.Fatal("current fallback template missing")
		}
		current.Document = json.RawMessage(`{"schemaVersion":2,"content":[{"type":"paragraph","content":[{"type":"text","text":"更新模板"}]}]}`)
		if err := store.SaveDocumentTemplate(ctx, current, meta); err != nil {
			t.Fatal(err)
		}
		after, _, err := store.Documents(ctx, false, "", fallbackID, 1, 10)
		if err != nil || len(after) != 1 || before[0].Version == after[0].Version {
			t.Fatalf("fallback template change must invalidate public document version: before=%+v after=%+v err=%v", before, after, err)
		}
		// Unconfigured tier: neither old rule nor current rule has a binding.
		missingID := uuid.NewString()
		if _, err := pool.Exec(ctx, `INSERT INTO discipline_cases(id,semester_id,student_number,group_key,tier_code,report_version_id,rule_version_id,accumulated_amount,evidence,status,decision_source,decided_at)
            VALUES($1,$2,'missing-template-student','evening','UNCONFIGURED',$3,$4,5,'{"student":{"name":"缺模板学生"},"tier":{"authority_number":"旧版文号","clause_reference":"旧版条款"}}','APPROVED','RULE',timestamptz '2026-03-25 11:00+08')`, missingID, semesterID, versionID, oldRuleID); err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.ProcessDisciplineDocument(ctx, missingID, reportoutput.DocumentRequest{}, meta, false); !errors.Is(err, reportoutput.ErrDisciplineTemplateNotConfigured) {
			t.Fatalf("expected ErrDisciplineTemplateNotConfigured, got: %v", err)
		}
	})
}
