# 教室卫生改为「教室 + 责任人」每日唯一（变更说明）

- 日期：2026-12-12
- 分支：`feat/classroom-hygiene-person-dedup`（基于 `origin/feat-0.4`，提交 `07e2fe0`）
- 涉及迁移：`090_classroom_hygiene_person_dedup.sql`（2026-12-13 由 089 改号，原号与上游 `089_zero_receipt_lifecycle.sql` 冲突）
- 部署状态：本地 8088 栈与 8089 测试环境均已生效；**现网未动**

## 1. 一句话结论

同一间教室同一天可以由多名责任学生分别打扫、各自一条记录；但**同一间教室、同一天、同一名责任学生**仍然只能有一条。

## 2. 需求变化

| 场景 | 旧规则 | 新规则 |
| --- | --- | --- |
| 同一教室、同一天、不同责任学生 | 拒绝（提示记录已存在） | **允许，各记一条** |
| 同一教室、同一天、同一责任学生 | 拒绝 | 拒绝（不变） |
| 同一学生、同一天、不同教室 | 允许 | 允许（不变） |
| 宿舍卫生 / 公共宿舍卫生 | 一个对象一天一条 | **不变** |

宿舍卫生与公共宿舍卫生**没有放开**，仍然是一个对象一天一条，换责任学生也算重复。

## 3. 为什么不只是改一个索引

系统里有两条独立的去重链，任何一条不改，第二条记录都进不去：

| 层 | 落点 | 旧身份 | 新身份 |
| --- | --- | --- | --- |
| 逻辑键 | `dedup_key` 列，由 `detailDuplicateKey` 生成，受 `uq_inspection_records_active_dedup` 约束 | 学期 + 周次 + 类型 + 教室 + 日期 | 追加**责任学生** |
| 库索引 | `uq_inspection_records_daily_hygiene`（`dedup_policy = 3`） | 学期 + 周次 + 类型 + 对象 + 日期 | 教室卫生改用新索引 `uq_inspection_records_daily_hygiene_person`，含**责任学生** |

实现上新增了 `dedup_policy = 4`（对象 + 责任人），只赋给教室卫生。原来的 policy 3 索引条件不变，因此宿舍类约束自动保持不变，不需要 `DROP INDEX`。

## 4. 改动清单

**数据库（迁移 090，原 089）**

- `dedup_policy` 取值放开到 `0..4`
- `check_inspection_record_shape`：教室卫生映射为 4；policy 4 且责任学生为空时抛 `23514`（失败关闭，不写入无法去重的记录）
- 回填存量教室卫生记录的 `dedup_policy / dedup_class_id / dedup_student_id`，并按新顺序重算 `dedup_key`
- 新建唯一索引 `uq_inspection_records_daily_hygiene_person`
- 给 `inspection_responsibility_students` 补约束触发器：此前只改责任人时不会校验「一个班一个学生」

**后端**

| 文件 | 改动 |
| --- | --- |
| `internal/inspection/validation.go` | 教室卫生的 `dedup_key` 拼接加入责任学生 |
| `internal/inspection/catalog.json` | `duplicateKey` 增加 `responsibleStudentIds`，规则文案更新 |
| `internal/store/hygiene_import.go` | 导入预览判重改为「教室 + 责任人」 |
| `internal/importjob/hygiene_adapter.go` | 冲突提示改为「该教室当天已有该责任学生的卫生记录」；批次内重复提示按类型分支（教室卫生为「同一教室同一责任学生同一天」） |
| `internal/importjob/classroom_hygiene_template.go` | 模板说明由「每间教室每天只录入一条」改为「同一教室同一责任学生每天只录入一条，不同责任学生可分别录入」 |

**前端**

- `web/src/entities/inspection/model/types.ts`：与 `catalog.json` 保持镜像一致（由 `types.test.ts` 强制校验）
- 录入抽屉不改：每条记录仍然只有一个责任班级、一个责任学生（`maxCount={1}`），只是不再拦同日多条

**测试**

- 新增：同教室同日不同学生必须各自成立
- 改写：原「换责任学生应被拒」用例拆为「宿舍类仍拒绝、教室卫生放开、同学生仍拒绝」

## 5. 使用侧的影响

- **手工录入**：同一教室同一天可以连续录多名学生；录到同一学生时仍会提示「相同检查记录已存在，请核对学生、日期及检查对象」
- **Excel 导入**：模板说明与预览提示统一按「教室 + 责任人」表述；同一文件里同教室同日不同学生视为两条有效记录；同学生重复仍在预览阶段标为 `DUPLICATE_IN_BATCH`（提示「同一教室同一责任学生同一天」）；与库中已有记录冲突时提示改为按责任人描述
- **列表与报表**：同日多条会逐条展示，不做合并
- **统计口径**：不合格次数仍按记录条数累计（一条记录对应一名责任学生），与「次数落在责任人身上」的业务口径一致，本次**未改**报表逻辑
- **编辑**：修改日期、教室或责任人后若与另一条记录撞同一身份，返回 409 `RECORD_ALREADY_EXISTS`

## 6. 验证方式

在后端与前端分别执行：

```bash
# 后端编译与单元测试
go build ./... && go test ./internal/inspection/... ./internal/importjob/... ./internal/httpapi/...

# 前端类型与用例
npx tsc -b && npx vitest run src/features/classroom-hygiene src/pages/inspection/ClassroomHygienePage.test.tsx
```

已实际验证的结果：

- 本地库迁移 090（当时文件名为 089）成功，5 条存量教室记录完成回填，`dedup_key` 与迁移中的重算公式逐条一致
- 事务内插入实验：同教室同日不同学生后该教室活跃记录为 2 条；同学生重复被 `uq_inspection_records_daily_hygiene_person` 拒绝
- 干净库跑 `TestInspectionPostgresCRUD`，教室卫生用例通过
- 前端 14 个相关用例通过

> 已知既有失败：`TestInspectionPostgresCRUD/administrator_records_stay_outside_department_workflows` 在 `origin/feat-0.4` 基线上同样失败（管理员记录 `CanEdit/CanDelete=false`），与本次改动无关。

## 7. 部署记录（8089）

- 镜像：`four-check-api:vmware-test-20261212-hygiene`、`four-check-web:vmware-test-20261212-hygiene`（revision `07e2fe0`）
- 顺序：停 api/web → `pg_dump` 备份 → `docker load` → compose 切换镜像标签 → `up -d`（由 migrate 服务自动应用该迁移，当时编号 089）
- 备份：`/opt/four-check/test-backups/before-hygiene-dedup-20261212-205327/`（含 `database.dump` 与改动前的 `compose.yaml`）
- 终态：迁移账本 `089`（旧文件名的账本行，改号后需同步改名为 `090_classroom_hygiene_person_dedup.sql`）、两个卫生索引与责任人触发器就位、api/web healthy、8089 首页 200
- 8089 库当时教室卫生记录为 0，该迁移的「责任学生数必须为 1」预检无冲突

页面级验收建议（需管理员登录）：

1. 选同一教室、同一日期，录入学生 A → 成功
2. 再录学生 B（同教室同日）→ 成功，列表出现两条
3. 再录学生 A（同教室同日）→ 提示记录已存在
4. 宿舍卫生重复同一操作 → 仍应被拒绝

## 8. 风险与回滚

- **迁移不可无损回退**：一旦存在同教室同日多条，把 `dedup_policy` 改回 3 会让旧索引重建失败。回滚需先导出并清理这些记录，或直接以备份 `database.dump` 恢复。
- **历史数据**：只回填已有教室卫生记录，不新增、不删改业务内容；`dedup_key` 重算是确定性的，可重复执行校验。
- **发布到现网**：尚未执行。现网还缺这一迁移（现编号 090），需按现网发布流程单独走一次（离线包 + 迁移），并注意现网 web 与测试环境的构建模式差异。
- **编号变更的账本影响（2026-12-13）**：原文件 `089_classroom_hygiene_person_dedup.sql` 与上游 `089_zero_receipt_lifecycle.sql` 重号，已改名为 `090_classroom_hygiene_person_dedup.sql`。迁移器按文件名记账，**已按旧名应用过的库（本地 8088、VMware 8089）必须同步改账本行**，否则下次 migrate 会把 090 当成未应用而重复执行，并在 `CREATE CONSTRAINT TRIGGER` 处报「触发器已存在」失败：

```sql
UPDATE schema_migrations SET version='090_classroom_hygiene_person_dedup.sql'
WHERE version='089_classroom_hygiene_person_dedup.sql';
```

## 9. 待确认

- 是否把该分支推到远端并开 PR 到 `feat-0.4`
- 现网是否随下一次更新包一起带上 090

## 10. 模板版本升级 v3（2026-12-14）

**问题**：第 4 节的改动只换了模板说明文案，没有抬高版本号。已发布的 v2 与代码生成的 v2 因此字节不同，线上会一直停留在旧说明「每间教室每天只录入一条」；同时标准发布命令命中原版本比对分支，返回 `ErrTemplatePublicationConflict`（拒绝同版本覆盖不同内容），模板无法用常规流程更新。

**处理**：

| 文件 | 改动 |
| --- | --- |
| `internal/importjob/xlsx_parser.go` | 新增 `ClassroomHygieneTemplateVersion = 3`，**不共用** `CurrentTemplateVersion`，避免其余五类 v2 模板被迫重发 |
| `internal/importjob/classroom_hygiene_template.go` | 改用 `buildImportTemplateVersion`，文件名 `classroom-hygiene-v3.xlsx` |
| `internal/importjob/inspection_template.go` | `InspectionTemplateVersion` 对教室卫生返回新常量；`InspectionTemplate` 文件名对齐 v3 |
| `internal/importjob/classroom_hygiene_template_test.go` | 断言 `D1 = 3`；新增旧 v2 文件必须按 `TEMPLATE_VERSION_MISMATCH` 拒绝的用例 |

**现网执行记录（`/opt/four-check/ip-trial`）**：

- api 镜像 `four-check-api:vmware-20261214-tplv3`：在原 `vmware-20261214-hygiene` 镜像上替换 `api` 与 `publish-attendance-template` 二进制后 commit（含 `c7808ef` 与本次提交）
- 发布：教室卫生 v3（`ac6d57a9…`，23623 字节）、旷课 v3（`bc3f231e…`，25290 字节），两类 v2 均转 `RETIRED`
- `files.original_name` 由 `classroom-hygiene-v2.xlsx` 修正为 `classroom-hygiene-v3.xlsx`，写审计 `TEMPLATE_FILE_RENAMED`
- 其余六类模板版本与哈希未变，每类仍恰好一条 `PUBLISHED`
- 回滚：`compose.yaml.bak-20261214` 把 image 行改回 `vmware-20261214-hygiene` 即回到旧镜像；模板回退不建议（同版本号无法覆盖）

**影响**：教室卫生 v3 生效后，旧 v2 文件上传会被拒（该类型不保留 legacy 版本），已下载旧模板的用户必须重新下载。

