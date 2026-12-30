package store

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"four-check-management-system/server/internal/inbox"
	"four-check-management-system/server/internal/permission"
	"github.com/google/uuid"
)

// TestInboxFilterSortAndBatchPostgres 在一次性 PostgreSQL 上验证本人消息的日期/类别/排序/分页，
// 以及批量已读的越权原子失败与重复请求幂等。需要 TEST_DATABASE_URL 指向已迁移的空库。
func TestInboxFilterSortAndBatchPostgres(t *testing.T) {
	db := openTestPostgres(t)
	ctx := context.Background()
	owner, other := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{owner, other} {
		if _, err := db.Pool.Exec(ctx, `INSERT INTO accounts(id,student_no,login_name,name,password_hash,status,system_role) VALUES($1,$2,$2,'测试收件人','test-only','ACTIVE','MEMBER')`, id, "ib"+id.String()[:8]); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = db.Pool.Exec(ctx, `DELETE FROM accounts WHERE id = ANY($1::uuid[])`, []uuid.UUID{owner, other})
	})

	beijing := time.FixedZone("Asia/Shanghai", 8*60*60)
	insert := func(account uuid.UUID, category string, at time.Time, body string) int64 {
		t.Helper()
		var id int64
		if err := db.Pool.QueryRow(ctx, `INSERT INTO account_notifications(account_id,category,body,created_at) VALUES($1,$2,$3,$4) RETURNING id`, account, category, body, at).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// 北京时间 11-21、11-23 早、11-23 晚，两条同一时刻用于验证稳定 tie-break。
	idEarly := insert(owner, "organization", time.Date(2026, 11, 21, 9, 0, 0, 0, beijing), "较早消息")
	idA := insert(owner, "permission", time.Date(2026, 11, 23, 9, 0, 0, 0, beijing), "同刻甲")
	idB := insert(owner, "organization", time.Date(2026, 11, 23, 9, 0, 0, 0, beijing), "同刻乙")
	foreign := insert(other, "permission", time.Date(2026, 11, 23, 9, 0, 0, 0, beijing), "他人消息")

	page := func(filter inbox.PageFilter) struct {
		Items []struct {
			ID   string `json:"id"`
			Body string `json:"body"`
			Read bool   `json:"read"`
		} `json:"items"`
		Total   int    `json:"total"`
		Unread  int    `json:"unread"`
		Through string `json:"through"`
	} {
		t.Helper()
		raw, err := db.InboxPageFiltered(ctx, owner.String(), filter)
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Items []struct {
				ID   string `json:"id"`
				Body string `json:"body"`
				Read bool   `json:"read"`
			} `json:"items"`
			Total   int    `json:"total"`
			Unread  int    `json:"unread"`
			Through string `json:"through"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}

	t.Run("日期按北京时间含止日", func(t *testing.T) {
		result := page(inbox.PageFilter{Page: 1, Size: 20, From: "2026-11-23", To: "2026-11-23"})
		if result.Total != 2 {
			t.Fatalf("止日应包含当天全部消息，得到 total=%d", result.Total)
		}
		if result.Unread != 3 || result.Through == "" {
			t.Fatalf("未读数与冻结边界应不受筛选影响：%d %q", result.Unread, result.Through)
		}
		for _, item := range result.Items {
			if item.Body == "较早消息" {
				t.Fatal("日期范围外的消息被返回")
			}
		}
	})

	t.Run("类别筛选与服务端排序稳定", func(t *testing.T) {
		result := page(inbox.PageFilter{Page: 1, Size: 20, Category: "permission", Sort: "newest"})
		if result.Total != 1 || result.Items[0].ID != strconv.FormatInt(idA, 10) {
			t.Fatalf("类别筛选错误：%+v", result)
		}
		newest := page(inbox.PageFilter{Page: 1, Size: 20, Sort: "newest"})
		oldest := page(inbox.PageFilter{Page: 1, Size: 20, Sort: "oldest"})
		if newest.Items[0].ID != strconv.FormatInt(idB, 10) || oldest.Items[0].ID != strconv.FormatInt(idEarly, 10) {
			t.Fatalf("排序错误 newest=%+v oldest=%+v", newest.Items, oldest.Items)
		}
		// 同一时刻按 id 兜底， newest 应为 idB,idA，oldest 应为 idEarly,idA,idB。
		if len(newest.Items) != 3 || newest.Items[1].ID != strconv.FormatInt(idA, 10) {
			t.Fatalf("tie-break 不稳定：%+v", newest.Items)
		}
	})

	t.Run("先过滤排序后分页", func(t *testing.T) {
		first := page(inbox.PageFilter{Page: 1, Size: 2, Sort: "oldest"})
		second := page(inbox.PageFilter{Page: 2, Size: 2, Sort: "oldest"})
		if len(first.Items) != 2 || len(second.Items) != 1 || first.Items[1].ID == second.Items[0].ID {
			t.Fatalf("分页应稳定无重叠：%+v %+v", first.Items, second.Items)
		}
	})

	t.Run("批量已读限定本人且原子失败", func(t *testing.T) {
		found, changed, err := db.ReadInboxBatch(ctx, owner.String(), []int64{idEarly, foreign})
		if err != nil || found || changed != 0 {
			t.Fatalf("混入他人编号应原子失败：found=%v changed=%d err=%v", found, changed, err)
		}
		if page(inbox.PageFilter{Page: 1, Size: 20}).Unread != 3 {
			t.Fatal("原子失败后不应有任何消息被标为已读")
		}
		found, changed, err = db.ReadInboxBatch(ctx, owner.String(), []int64{idEarly, idA})
		if err != nil || !found || changed != 2 {
			t.Fatalf("批量标已读失败：found=%v changed=%d err=%v", found, changed, err)
		}
		found, changed, err = db.ReadInboxBatch(ctx, owner.String(), []int64{idEarly, idA})
		if err != nil || !found || changed != 0 {
			t.Fatalf("重复请求应幂等：found=%v changed=%d err=%v", found, changed, err)
		}
		if page(inbox.PageFilter{Page: 1, Size: 20}).Unread != 1 {
			t.Fatal("批量已读后未读数应只剩一条")
		}
		// 未读优先排序应把剩余未读排在最前。
		unreadFirst := page(inbox.PageFilter{Page: 1, Size: 20, Sort: "unread-first"})
		if unreadFirst.Items[0].Read || !unreadFirst.Items[1].Read {
			t.Fatalf("未读优先排序错误：%+v", unreadFirst.Items)
		}
	})

	t.Run("单条与批量恢复未读限定本人且幂等", func(t *testing.T) {
		// 自包含准备两条已读记录，确保单独运行子测试与整组运行均不依赖执行顺序。
		readOne := insert(owner, "organization", time.Date(2026, 11, 24, 9, 0, 0, 0, beijing), "独立已读甲")
		readTwo := insert(owner, "permission", time.Date(2026, 11, 24, 10, 0, 0, 0, beijing), "独立已读乙")
		t.Cleanup(func() {
			_, _ = db.Pool.Exec(ctx, `DELETE FROM account_notifications WHERE id = ANY($1::bigint[])`, []int64{readOne, readTwo})
		})
		if found, changed, err := db.ReadInboxBatch(ctx, owner.String(), []int64{readOne, readTwo}); err != nil || !found || changed != 2 {
			t.Fatalf("准备已读状态失败：found=%v changed=%d err=%v", found, changed, err)
		}
		unreadBefore := page(inbox.PageFilter{Page: 1, Size: 20}).Unread

		found, changed, err := db.UnreadInboxBatch(ctx, owner.String(), []int64{readOne, foreign})
		if err != nil || found || changed != 0 {
			t.Fatalf("混入他人编号应原子失败：found=%v changed=%d err=%v", found, changed, err)
		}
		found, changed, err = db.UnreadInboxDetailed(ctx, owner.String(), readOne)
		if err != nil || !found || changed != 1 {
			t.Fatalf("单条标未读失败：found=%v changed=%d err=%v", found, changed, err)
		}
		found, changed, err = db.UnreadInboxDetailed(ctx, owner.String(), readOne)
		if err != nil || !found || changed != 0 {
			t.Fatalf("重复标未读应幂等：found=%v changed=%d err=%v", found, changed, err)
		}
		found, changed, err = db.UnreadInboxBatch(ctx, owner.String(), []int64{readOne, readTwo})
		if err != nil || !found || changed != 1 {
			t.Fatalf("批量标未读应只变更已读项：found=%v changed=%d err=%v", found, changed, err)
		}
		if got := page(inbox.PageFilter{Page: 1, Size: 20}).Unread; got != unreadBefore+2 {
			t.Fatalf("恢复未读后未读数应增加 2 条，got=%d want=%d", got, unreadBefore+2)
		}
	})

	t.Run("单条详情查询严格限定本人", func(t *testing.T) {
		raw, found, err := db.InboxItem(ctx, owner.String(), idA)
		if err != nil || !found {
			t.Fatalf("本人查询单条详情失败：found=%v err=%v", found, err)
		}
		var item struct {
			ID   string `json:"id"`
			Body string `json:"body"`
		}
		if err := json.Unmarshal(raw, &item); err != nil || item.ID != strconv.FormatInt(idA, 10) || item.Body != "同刻甲" {
			t.Fatalf("单条详情内容不符：%s err=%v", raw, err)
		}
		if _, foreignFound, err := db.InboxItem(ctx, owner.String(), foreign); err != nil || foreignFound {
			t.Fatalf("跨账号查询单条详情应返回不存在：found=%v err=%v", foreignFound, err)
		}
	})
}

// TestInboxDisciplineRedactionPostgres 验证移交班级、撤销授权和授权到期后，
// 收件箱列表与单条详情均对新旧处分通知做权限重校验和脱敏，同时保证现任老师可见获准详情。
func TestInboxDisciplineRedactionPostgres(t *testing.T) {
	db := openTestPostgres(t)
	ctx := context.Background()

	gradeID, class1ID, class2ID, deptID, orgRoleID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	yearID, semID, weekID, reportID, reportVerID, ruleVersionID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	studentID, caseID := uuid.New(), uuid.New()
	teacherA, teacherB, teacherC := uuid.New(), uuid.New(), uuid.New()
	ruleA, ruleB, ruleC := uuid.New(), uuid.New(), uuid.New()

	t.Cleanup(func() {
		_, _ = db.Pool.Exec(ctx, `DELETE FROM account_notifications WHERE account_id = ANY($1::uuid[])`, []uuid.UUID{teacherA, teacherB, teacherC})
		_, _ = db.Pool.Exec(ctx, `DELETE FROM discipline_cases WHERE id=$1`, caseID)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM discipline_rule_versions WHERE id=$1`, ruleVersionID)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM weekly_report_versions WHERE id=$1`, reportVerID)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM weekly_reports WHERE id=$1`, reportID)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM semester_weeks WHERE id=$1`, weekID)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM semesters WHERE id=$1`, semID)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM academic_years WHERE id=$1`, yearID)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM students WHERE id=$1`, studentID)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM classes WHERE id = ANY($1::uuid[])`, []uuid.UUID{class1ID, class2ID})
		_, _ = db.Pool.Exec(ctx, `DELETE FROM grades WHERE id=$1`, gradeID)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM user_permission_rules WHERE id = ANY($1::uuid[])`, []uuid.UUID{ruleA, ruleB, ruleC})
		_, _ = db.Pool.Exec(ctx, `DELETE FROM user_org_roles WHERE account_id = ANY($1::uuid[])`, []uuid.UUID{teacherA, teacherB, teacherC})
		_, _ = db.Pool.Exec(ctx, `DELETE FROM accounts WHERE id = ANY($1::uuid[])`, []uuid.UUID{teacherA, teacherB, teacherC})
		_, _ = db.Pool.Exec(ctx, `DELETE FROM organization_roles WHERE id=$1`, orgRoleID)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM departments WHERE id=$1`, deptID)
	})

	if _, err := db.Pool.Exec(ctx, `INSERT INTO departments(id,code,name,enabled,discipline_enabled,discipline_scope,permission_version)
 VALUES($1,$2,'脱敏测试部',true,true,ARRAY['DISCIPLINE_CASE_CONFIRM'],1)`, deptID, "DEPT_"+deptID.String()[:6]); err != nil {
		t.Fatal(err)
	}
	roleCode := "ROLE_" + orgRoleID.String()[:6]
	if _, err := db.Pool.Exec(ctx, `INSERT INTO organization_roles(id,code,name,enabled) VALUES($1,$2,'脱敏测试老师',true)`, orgRoleID, roleCode); err != nil {
		t.Fatal(err)
	}
	defaultPerms := `{"version":1,"rolePolicies":[{"roleCode":"` + roleCode + `","disciplineActions":[]}]}`
	for _, acc := range []struct {
		id    uuid.UUID
		login string
		name  string
	}{
		{teacherA, "ta-" + teacherA.String()[:8], "原负责老师A"},
		{teacherB, "tb-" + teacherB.String()[:8], "现任老师B"},
		{teacherC, "tc-" + teacherC.String()[:8], "到期老师C"},
	} {
		if _, err := db.Pool.Exec(ctx, `INSERT INTO accounts(id,student_no,login_name,name,password_hash,status,system_role,primary_department_id) VALUES($1,$2,$2,$3,'test-only','ACTIVE','MEMBER',$4)`, acc.id, acc.login, acc.name, deptID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `INSERT INTO user_org_roles(id,account_id,department_id,organization_role_id,start_at,template_version,default_permissions)
 VALUES($1,$2,$3,$4,now()-interval '2 hours',1,$5::jsonb)`, uuid.New(), acc.id, deptID, orgRoleID, defaultPerms); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO grades(id,name) VALUES($1,$2)`, gradeID, "脱敏年级"+gradeID.String()[:6]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO classes(id,name,grade_id) VALUES($1,'一班脱敏',$3),($2,'二班脱敏',$3)`, class1ID, class2ID, gradeID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO students(id,student_no,name,grade_id,class_id,enrollment_status) VALUES($1,'S-REDACT-001','张三脱敏',$2,$3,'ENROLLED')`, studentID, gradeID, class1ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO academic_years(id,name,start_date,end_date) VALUES($1,$2,'2027-09-01','2028-07-01')`, yearID, "2027-2028-"+yearID.String()[:6]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO semesters(id,academic_year_id,code,name,start_date,end_date) VALUES($1,$2,'FIRST','第一学期','2027-09-01','2028-01-31')`, semID, yearID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO semester_weeks(id,semester_id,week_no,start_date,end_date) VALUES($1,$2,1,'2027-09-01','2027-09-07')`, weekID, semID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO weekly_reports(id,semester_id,week_id,created_by,updated_by) VALUES($1,$2,$3,$4,$4)`, reportID, semID, weekID, teacherA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO weekly_report_versions(id,report_id,version_no,content_json,source_fingerprint,created_by) VALUES($1,$2,1,'{}'::jsonb,repeat('0',64),$3)`, reportVerID, reportID, teacherA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO discipline_rule_versions(id,version,status,created_by,published_by,published_at)
 VALUES($1,(SELECT coalesce(max(version),0)+1 FROM discipline_rule_versions),'PUBLISHED',$2,$2,now())`, ruleVersionID, teacherA); err != nil {
		t.Fatal(err)
	}
	evidence := `{"student":{"name":"张三脱敏","class":"一班脱敏"},"tier":{"name":"院级警告"}}`
	if _, err := db.Pool.Exec(ctx, `INSERT INTO discipline_cases(id,semester_id,student_number,group_key,tier_code,report_version_id,rule_version_id,accumulated_amount,evidence,status,due_at,responsibility_class_id)
 VALUES($1,$2,'S-REDACT-001','evening','WARNING',$3,$4,3,$5::jsonb,'PENDING',now()+interval '24 hours',$6)`,
		caseID, semID, reportVerID, ruleVersionID, evidence, class1ID); err != nil {
		t.Fatal(err)
	}

	grantClass := func(ruleID, accID, classID uuid.UUID, endsAt *time.Time) {
		t.Helper()
		rangesJSON := `[{"classId":"` + classID.String() + `"}]`
		if _, err := db.Pool.Exec(ctx, `INSERT INTO user_permission_rules(id,account_id,action,effect,source_type,source_department_id,mode,operation_ranges,starts_at,ends_at,enabled)
 VALUES($1,$2,$3,'ALLOW','PERSONAL',$4,'ADD',$5::jsonb,now()-interval '2 hours',$6,true)`,
			ruleID, accID, permission.ActionDisciplineConfirm, deptID, rangesJSON, endsAt); err != nil {
			t.Fatal(err)
		}
	}
	grantClass(ruleA, teacherA, class1ID, nil)

	// 1) 初始通知：A 负责一班时收到待核对通知；额外模拟一条历史遗留含学生身份正文的旧通知。
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := notifyDisciplineCases(ctx, tx, []string{caseID.String()}); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var legacyID int64
	if err := db.Pool.QueryRow(ctx, `INSERT INTO account_notifications(account_id,category,body,discipline_case_id,discipline_case_version,discipline_event_status)
 VALUES($1,'discipline','学生 张三脱敏，S-REDACT-001，一班脱敏 待核对档位：院级警告。',$2,99,'PENDING') RETURNING id`, teacherA, caseID).Scan(&legacyID); err != nil {
		t.Fatal(err)
	}

	type inboxItemResp struct {
		ID         string          `json:"id"`
		Body       string          `json:"body"`
		CaseID     *string         `json:"caseId"`
		Restricted bool            `json:"restricted"`
		Discipline json.RawMessage `json:"discipline"`
	}
	type inboxPageResp struct {
		Items []inboxItemResp `json:"items"`
	}

	// A 仍在职责范围内时可见结构化学生详情和可处理标记。
	rawA, err := db.InboxPageFiltered(ctx, teacherA.String(), inbox.PageFilter{Page: 1, Size: 20})
	if err != nil {
		t.Fatal(err)
	}
	var pageA inboxPageResp
	if err := json.Unmarshal(rawA, &pageA); err != nil || len(pageA.Items) != 2 {
		t.Fatalf("在职负责老师应有 2 条通知：%s err=%v", rawA, err)
	}
	for _, it := range pageA.Items {
		var meta struct {
			StudentName string `json:"studentName"`
			CanProcess  bool   `json:"canProcess"`
		}
		if it.Restricted || it.CaseID == nil || json.Unmarshal(it.Discipline, &meta) != nil || meta.StudentName != "张三脱敏" || !meta.CanProcess {
			t.Fatalf("在职负责老师应可见获准详情：%s", rawA)
		}
	}

	// 2) 移交班级：A 改为负责二班，B 接手一班并填写延迟原因。
	if _, err := db.Pool.Exec(ctx, `UPDATE user_permission_rules SET operation_ranges=$2::jsonb WHERE id=$1`, ruleA, `[{"classId":"`+class2ID.String()+`"}]`); err != nil {
		t.Fatal(err)
	}
	grantClass(ruleB, teacherB, class1ID, nil)
	if _, err := db.Pool.Exec(ctx, `UPDATE discipline_cases SET status='DEFERRED',delay_reason='B老师新填延迟原因',row_version=row_version+1 WHERE id=$1`, caseID); err != nil {
		t.Fatal(err)
	}
	tx2, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := notifyDisciplineCases(ctx, tx2, []string{caseID.String()}); err != nil {
		_ = tx2.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	assertItemRedacted := func(label string, item inboxItemResp, raw []byte) {
		t.Helper()
		text := string(raw)
		for _, forbidden := range []string{"张三脱敏", "S-REDACT-001", "一班脱敏", "院级警告", "B老师新填延迟原因"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("%s 泄露敏感信息 %q：%s", label, forbidden, text)
			}
		}
		if !item.Restricted || item.CaseID != nil || string(item.Discipline) != "null" {
			t.Fatalf("%s 缺少脱敏标记或未清空结构化字段：%+v raw=%s", label, item, text)
		}
	}

	// 检查 A 的列表与单条详情（含历史遗留正文和新生成的状态通知）均已脱敏。
	rawAAfterHandoff, err := db.InboxPageFiltered(ctx, teacherA.String(), inbox.PageFilter{Page: 1, Size: 20})
	if err != nil {
		t.Fatal(err)
	}
	var pageAAfter inboxPageResp
	if err := json.Unmarshal(rawAAfterHandoff, &pageAAfter); err != nil || len(pageAAfter.Items) < 3 {
		t.Fatalf("移交班级后原老师应保留历史及新状态通知：%s err=%v", rawAAfterHandoff, err)
	}
	for _, it := range pageAAfter.Items {
		assertItemRedacted("移交班级后原老师列表", it, rawAAfterHandoff)
	}
	rawALegacyDetail, found, err := db.InboxItem(ctx, teacherA.String(), legacyID)
	if err != nil || !found {
		t.Fatalf("移交班级后单条查询失败：found=%v err=%v", found, err)
	}
	var itemALegacy inboxItemResp
	if err := json.Unmarshal(rawALegacyDetail, &itemALegacy); err != nil {
		t.Fatal(err)
	}
	assertItemRedacted("移交班级后旧消息单条详情", itemALegacy, rawALegacyDetail)

	// 现任老师 B（写入一条关联该案的通知后）可见获准详情与延迟原因。
	var bNotifID int64
	if err := db.Pool.QueryRow(ctx, `INSERT INTO account_notifications(account_id,category,body,discipline_case_id,discipline_case_version,discipline_event_status)
 VALUES($1,'discipline','处分事项已延迟处理。',$2,2,'DEFERRED') RETURNING id`, teacherB, caseID).Scan(&bNotifID); err != nil {
		t.Fatal(err)
	}
	rawBDetail, found, err := db.InboxItem(ctx, teacherB.String(), bNotifID)
	if err != nil || !found {
		t.Fatalf("现任老师 B 查询失败：found=%v err=%v", found, err)
	}
	var itemB inboxItemResp
	var metaB struct {
		StudentName string `json:"studentName"`
		DelayReason string `json:"delayReason"`
		CanProcess  bool   `json:"canProcess"`
	}
	if err := json.Unmarshal(rawBDetail, &itemB); err != nil || itemB.Restricted || json.Unmarshal(itemB.Discipline, &metaB) != nil ||
		metaB.StudentName != "张三脱敏" || metaB.DelayReason != "B老师新填延迟原因" || !metaB.CanProcess {
		t.Fatalf("现任老师 B 应看到完整获准详情：%s", rawBDetail)
	}

	// 3) 撤销授权：禁用 B 的授权后，B 再次查询立即脱敏。
	if _, err := db.Pool.Exec(ctx, `UPDATE user_permission_rules SET enabled=false WHERE id=$1`, ruleB); err != nil {
		t.Fatal(err)
	}
	rawBRevoked, found, err := db.InboxItem(ctx, teacherB.String(), bNotifID)
	if err != nil || !found {
		t.Fatalf("撤销授权后查询失败：found=%v err=%v", found, err)
	}
	var itemBRevoked inboxItemResp
	if err := json.Unmarshal(rawBRevoked, &itemBRevoked); err != nil {
		t.Fatal(err)
	}
	assertItemRedacted("撤销授权后详情", itemBRevoked, rawBRevoked)

	// 4) 授权到期：C 的授权已过期，列表与详情均脱敏。
	expired := time.Now().Add(-1 * time.Hour)
	grantClass(ruleC, teacherC, class1ID, &expired)
	var cNotifID int64
	if err := db.Pool.QueryRow(ctx, `INSERT INTO account_notifications(account_id,category,body,discipline_case_id,discipline_case_version,discipline_event_status)
 VALUES($1,'discipline','学生 张三脱敏，S-REDACT-001，一班脱敏 处分事项已延迟处理。',$2,2,'DEFERRED') RETURNING id`, teacherC, caseID).Scan(&cNotifID); err != nil {
		t.Fatal(err)
	}
	rawCDetail, found, err := db.InboxItem(ctx, teacherC.String(), cNotifID)
	if err != nil || !found {
		t.Fatalf("授权到期后查询失败：found=%v err=%v", found, err)
	}
	var itemCExpired inboxItemResp
	if err := json.Unmarshal(rawCDetail, &itemCExpired); err != nil {
		t.Fatal(err)
	}
	assertItemRedacted("授权到期后详情", itemCExpired, rawCDetail)
}
