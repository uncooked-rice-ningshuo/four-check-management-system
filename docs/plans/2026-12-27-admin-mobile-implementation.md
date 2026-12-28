# 管理端移动录入与提交实施计划

2026-12-27 · 八类代码已接入，本地验证与正式验收分列。范围和行为以[需求](2026-12-26-admin-mobile-entry-requirements.md)、[交互](2026-12-26-admin-mobile-interactions.md)及[技术方案](2026-12-26-admin-mobile-technical-design.md)为准。逐角色和逐类型证据记录在[验收清单](2026-12-27-admin-mobile-acceptance.md)。本计划不授权部署、发布或引入新运行时依赖。分批顺序、放行条件、设备、入口及验收人仍待业务确认。他人代交的纯本人批次在确认前引导 Web。

## 执行进度

[开发与验证记录](../reviews/2026-12-27-admin-mobile-delivery.md)取代[首轮历史记录](../reviews/2026-12-27-admin-mobile-foundation.md)作为当前进度。1–4 已接入 095–097 和实际业务事务。5–7 已接入移动应用、恢复与提交。8 的八类均已在真实 Chrome 与临时库联调。9 已有双模式构建和本地 Nginx 检查。尚未完成两项历史库测试的关闭、全部角色和真机签收、目标环境兼容及正式发布。

## 基线与执行约定

开发前基线有 `apps/web`、`apps/student` 和共享包，没有 `apps/mobile`。通用手工记录使用 `/api/v1/inspections`，部门提交使用 `/department-submissions`。旧 `/inspections/attendance` 不作为移动写入口。现有设备会话上限及首次提交去重不等于移动隔离或四类操作恢复已经存在。实施前重新核对分支、工作区、子目录规则、实际代码和运行目标。本文文件名中“拟新增”是定位建议，实施者可按现有分层调整，但不得改变契约与边界。

依赖以编号子任务表为准，1、2 后先实现 3 的恢复基础，4 接入提交/重提，再完成 3 的四写集成门禁。5、6 先完成认证和记录页，7 完成提交页，随后完成 6 的四写浏览器门禁。打包演练不依赖角色签收，真实发布则依赖对应批次全部门禁。任何移动写入口不得在 1–4 的集成门禁通过前开放。每项验收均记录命令、实际命中测试、环境、失败和跳过，不能把 SKIP 当通过。只使用一次性空数据库、独立 Bucket 和虚构对象。测试前确认清理方案，绝不向业务库写入测试数据。

通用检查，前端运行时代码修改前确认 `node --version`、`pnpm --version`、根和应用 `packageManager`、锁文件一致。不自行安装或换包管理器。本次环境复核 PATH 上 Node v25.5.0、pnpm 11.25.0 与仓库 pnpm 11.7.0 不一致。可用 `node "$HOME/.cache/node/corepack/v1/pnpm/11.7.0/bin/pnpm.cjs" --version` 复核指定版本，实际执行仍须确认 Node 兼容、锁文件及各应用配置。新增 workspace 使用既有依赖版本也需按仓库规则核对授权。实现 HTML/CSS/客户端 JS 前调用 `$modern-web-guidance`。设计和评审调用 `$impeccable`，打磨调用 `$unslop`，依照 Design.md 和交互稿记录 Pablooo 参考、未核对项与实屏证据。每次修改先聚焦测试，再执行相关完整检查，`cd server && go vet ./... && go test ./...`，并发改动另 `go test -race ./...`，修改 Go 文件 `gofmt -w`。移动端脚本建立后执行 `pnpm --filter four-check-management-mobile lint`、`test`、`build` 和 WebVPN 构建。Web 运行时代码变更时从 `apps/web` 执行 `pnpm lint && pnpm test && pnpm build`。共享包及学生端受影响时执行其对应 lint、测试、构建。跨端/API 修改还执行相关前后端完整检查。新测试文件和命令以实际实现为准，下面 `-run` 名称是须创建的测试目标，不是当前已存在结果。

## 可执行子任务与直接依赖

拟新增测试名是实施目标，实际落地须保证 `-run` 命中。独立 PostgreSQL 测试每个使用自己的空库，不能复用已迁移的库。每行的退出条件是该子任务的局部门禁，不代替后续集成门禁。

| 编号 | 现有文件 / 拟新增文件 | 直接依赖 | 拟新增聚焦测试 / 退出条件 |
| --- | --- | --- | --- |
| 1.1 | 修改 `server/internal/auth/device_sessions_integration_test.go` 的旧库夹具和执行顺序。`server/migrations/` 追加用途和 refresh。`auth/service.go`、`store/postgres.go`。新增 mobile auth 仓储 | 无 | `TestMobileSessionMigration`，空库前向、旧 Web 会话和约束兼容 |
| 1.2 | `httpapi/router.go`、认证中间件、`cmd/api/`。新增 mobile auth handler | 1.1 | `TestMobileAuthIsolation`，三主体、全旧路由默认拒绝、CSRF、旧版验签与配置失败 |
| 1.3 | `auth/service.go`、`store/postgres.go`、`department_defaults.go` 等全部撤销路径。新增会话集成测试 | 1.1 | `TestMobileSessionLimit`，双向挤出、撤销、轮换、强制改密及并发真实库通过 |
| 2.1 | `inspection/{records,options,context_options,morning_schedule}.go`、对应 store。新增 mobile 读取/选项服务 | 1.2 | `TestMobileReadOptions`，本人 SQL 分页、用途隔离、周计划及 Excel 归因 |
| 2.2 | `store/workflow_read.go`。新增批次/候选投影与 handler | 2.1 | `TestMobileBatchVisibility`，同快照判断当前和历史成员、白名单投影、混合不泄露，带记录 ID 的退回选项与更正共用完整本人校验 |
| 3.1 | `store/{department_defaults,postgres,inspection,workflow}.go`、`auth/`、权限及组织变更路径。新增锁协调与测试 | 1.3、2.1 | `TestMobileAuthorizationLockOrder`，锁序清单及两种事务次序真实库无死锁且授权结果正确 |
| 3.2 | 追加操作登记迁移。`inspection/records.go`、`store/inspection.go`。新增 operation 服务/仓储 | 3.1、2.2 | `TestMobileOperationRecordRecovery`，新建、修改同键/resolve 与故障原子性 |
| 4.1 | `workflow/model.go`、`store/workflow.go`。新增 mobile 提交策略和测试 | 2.2、3.2 | `TestMobileSubmission`，1–100、来源/去向、权限和整批回滚 |
| 4.2 | `store/workflow.go`、mobile handler。新增批次恢复测试 | 4.1 | `TestMobileResubmit`，完整成员与修订、四写收据及竞争故障全部通过 |
| 5.0 | 新增 `server/scripts/verify-mobile-browser.py` 与 `apps/mobile/playwright.config.ts`，搭建隔离环境 | 1.2 | 先自检临时数据库、Bucket、真实 API 和代理，验证清理。5.1 接入移动 Vite |
| 5.1 | 新增 `apps/mobile` app、认证和测试。根脚本、锁文件按需 | 1.3、5.0 | `TestMobileSessionBrowser`，真实浏览器 Cookie 竞争、身份和强制改密 |
| 6.1 | 新增 `features/{inspection-entry,options,operation-recovery}` 和记录页，先实现可真实送审的旷课表单 | 2.1、4.2、5.1 | `TestMobileRecordEntry`，记录录入、编辑与两写恢复 |
| 7.1 | 新增 `features/{submission-selection,submissions}` 和批次页 | 2.2、4.2、6.1 | `TestMobileSubmissionFlow`，跨页复核、送审及整批重提 |
| 6.2 | 扩展 5.0 的脚本，用旷课完成四写故障注入 | 7.1 | `TestMobileFourWriteRecovery`，四写逐一注入前失败、后丢响应和 resolve，真实 API/PG 通过 |
| 8.1 | 补齐 6.1 旷课表单的全部角色与异常回归。`inspection/validation.go`、Web `courseInspectionApi.ts` | 6.2 | `TestMobileAttendance`，节次、学时和重复、倍数及跨端 |
| 8.2 | 新增移动无机课堂表单/测试。`inspection/validation.go`、Web `courseInspectionApi.ts`、079 迁移只读核对 | 6.2 | `TestMobileUnattended`，节次、独立重复键和倍数 |
| 8.3 | 新增移动早签表单/测试。`inspection/morning_schedule.go` | 6.2 | `TestMobileMorning`，生效计划、日期及重复 |
| 8.4 | 新增移动晚自习表单/测试。`inspection/records.go` | 6.2 | `TestMobileEvening`，固定节次、拒绝多余字段及倍数 |
| 8.5 | 新增移动晚归表单/测试。Web `lateReturnApi.ts` | 6.2 | `TestMobileLateReturn`，宿舍住户、自动班级及日期 |
| 8.6 | 新增移动宿舍卫生表单/测试。Web `dormitoryHygieneApi.ts` | 6.2 | `TestMobileDormitoryHygiene`，责任人与结果说明 |
| 8.7 | 新增移动教室卫生表单/测试。Web `classroomHygieneApi.ts` | 6.2 | `TestMobileClassroomHygiene`，教室、责任人及去重 |
| 8.8 | 新增移动公共宿舍卫生表单/测试。Web `publicDormitoryHygieneApi.ts` | 6.2 | `TestMobilePublicDormitoryHygiene`，责任寝室、责任人及去重 |
| 9.1 | `apps/web/Dockerfile`、`deploy/ip-trial/Dockerfile.web`、两套 Nginx/Compose、`apps/web/scripts/verify-build.mjs`、`deploy/verify-frontends.py` | 5.1 | 双镜像双模式构建、静态路由演练。不开放真实入口 |
| 9.1b | 扩展 5.0 脚本与发布开关测试，执行在途回退演练 | 9.1、4.2、6.2 | 停写后能核清回执，兼容旧版能回退和复开 |
| 9.2 | 目标环境 1Panel / override 和部署记录 | 9.1b、对应 8.x、明确部署授权 | 全实例兼容、迁移与健康、灰度及飞书同步完成后逐批放行 |

### 文件定位与执行方式

表中 Go 领域与仓储相对 `server/internal/`，前端业务目录相对 `apps/mobile/src/`，Web 端点对照文件在 `apps/web/src/shared/api/`。下表为拟新增文件。先写对应失败用例并记录失败原因，再实现并重跑，最后执行本端完整检查。不得修改 094 及更早迁移。

| 子任务 | 拟新增文件或测试位置 |
| --- | --- |
| 1.1–1.3 | `server/migrations/NNN_mobile_sessions.sql`、`store/mobile_sessions.go`、`httpapi/mobile_auth.go`、`auth/mobile_sessions_integration_test.go`、`httpapi/mobile_auth_test.go` |
| 2.1–2.2 | `inspection/mobile_options.go`、`store/mobile_inspection_read.go`、`httpapi/mobile_inspections.go`、`store/mobile_read_integration_test.go` |
| 3.1–4.2 | `server/migrations/NNN_mobile_operations.sql`、`store/mobile_operations.go`、`httpapi/mobile_operations.go`、`httpapi/mobile_submissions.go`、`store/mobile_operations_integration_test.go`。两个 NNN 实施时按顺序分配不同的新编号 |
| 5.0–5.1 | `apps/mobile/index.html`、`src/main.tsx`、`src/app/router.tsx`、`src/shared/api/httpClient.ts`、`src/features/auth/refreshLock.ts`、`e2e/session.spec.ts`，后五项相对 `apps/mobile/` |
| 6.1–7.1 | `pages/RecordEntry.tsx`、`pages/SubmissionReview.tsx`、`pages/MySubmissions.tsx`、`shared/api/mobileOperations.ts`、`features/operation-recovery/recovery.test.ts`、`apps/mobile/e2e/recovery.spec.ts` |
| 8.1–8.8 | 按表中 TestMobile 后缀定位 `features/inspection-entry/<后缀>Form.tsx` 与同名测试、`apps/mobile/e2e/inspections.spec.ts`、`store/mobile_inspection_types_test.go`。课程类可共用表单，独立断言载荷 |

**先核对历史失败**　在引入移动变更前，用独立空库单跑下文的 TestInspectionPostgresCRUD 并保存失败子项。[12 月 19 日记录](../reviews/2026-12-19-gray-fixes-05.md)显示管理员草稿、越权码和年级阶段夹具曾有失败。以本次复跑为准。若仍失败，单列复现和修复，不改权限或降低断言，不将局部通过计为全量通过。

**真实库执行**　0 号准备工作是在 `server/scripts/verify-mobile-postgres.py` 新增隔离测试入口，按已有 `verify-integration.py` 的数据库准备方式逐用例建库、迁移和清理。只接收内部生成的临时连接。拟定根目录命令为 `python3 server/scripts/verify-mobile-postgres.py`。按下文用例名枚举，针对每个新增数据库测试单独设置 `MOBILE_TEST_DATABASE_URL`，运行对应包的精确名称，核对 go test -json 的 run/pass 事件。失败、未命中、跳过或清理失败均返回非零。旧基线的环境变量保持各自名称，每次聚焦、全量和 race 分别重建空库。现有脚本不会自动代跑这些新增用例。

在 server 目录分别提供 `READINESS_TEST_DATABASE_URL`、`INSPECTION_TEST_DATABASE_URL`、`WORKFLOW_TEST_DATABASE_URL` 指向三个独立空库，再执行下列旧用例。1.1、3.2 同步修改 `store/postgres.go` 和 `store/readiness_test.go`，缺任一当前必需结构时不就绪，完整迁移后才就绪。

```sh
go test ./internal/store -run '^(TestReadyRequiresCurrentSchema|TestInspectionPostgresCRUD|TestSubmitDepartmentBatchPostgres)$' -count=1 -v
```

## 1. 移动认证与旧服务隔离

**1.1 先修正迁移测试顺序**　[旧会话测试](../../server/internal/auth/device_sessions_integration_test.go) 中 TestDeviceSessionMigrationPreservesNewestThreePostgres 目前跳过建表迁移后继续执行后续文件。新增会话用途列依赖 login_sessions，必须先调整该用例。按完整文件名顺序执行至 027，并执行同号在前的 028_hygiene_reason_dictionaries.sql。在 028_login_device_sessions.sql 前暂停，按当时 schema 准备虚构账号和四条旧刷新记录，避免调用依赖新列的现行建号逻辑。执行建表迁移并保留三条活跃、一条挤出、全部映射和一次审计的原断言。再顺序执行余下迁移，复核旧会话归属 Web、映射和审计不变。保留空库全迁移独立用例，禁止改写历史 SQL。

**文件范围**　追加 `server/migrations/` 会话用途和移动 refresh 表迁移。修改 `server/internal/auth/service.go`、`server/internal/store/postgres.go` 及所有直接撤销 refresh 的调用路径、`server/internal/httpapi/router.go` 和认证中间件。拟新增移动认证 handler/测试及配置，检查 `server/cmd/api/`、部署配置。参考 `server/internal/auth/device_sessions_integration_test.go`、`refresh_integration_test.go`、`server/internal/httpapi/router_test.go`。先梳理会话撤销、权限变更及锁顺序。

**实现**　既有会话兼容回填 Web。移动采用独立签名密钥、受验证用途/audience、内存 access token、独立 refresh 表及摘要命名空间和 HttpOnly Cookie，父 sid 共享每账号三个逻辑会话上限。每个受保护请求核对账号状态、session_version 和 sid 有效性。移动 refresh 轮换保留 sid，第四次事务内挤出最久未活动会话。退出仅撤销自身，禁用、改密及敏感授权变更按现行规则撤销。强制改密前仅开放必要身份、改密、退出，完成后重建可用会话。管理中间件默认拒绝移动凭据访问旧 API，移动专用 API 拒绝 Web 和学生凭据。不可凭 Header、路径或 Cookie Path 授权。Cookie 写操作校验 Origin/CSRF，生产启用 HTTPS/Secure。配置缺失或移动密钥与 Web 密钥或学生端实际派生验签密钥相同时不得签发移动凭据，Web 与学生保持可用。

**验收**　真实一次性 PostgreSQL 验证迁移前向及旧会话兼容。三主体交叉、所有旧管理路由及新增路由默认拒绝、伪造 Header、401/403 和稳定码、刷新轮换、并发第四次登录双向挤出、失败事务回滚、撤销、强制改密与旧 Web 行为。用实际旧版 Go 服务验证拒绝移动 access token、旧 refresh 无法兑换，旧 logout 不撤销移动 sid。不能证明则禁止签发和上线。执行 `cd server && go test ./internal/auth ./internal/store ./internal/httpapi -run 'TestMobileAuthIsolation|TestMobileSessionMigration|TestMobileSessionLimit' -count=1 -v`。在分别提供空库的 `DEVICE_SESSION_TEST_DATABASE_URL` 等测试专用配置后重跑 PostgreSQL 用例并确认无跳过，再执行通用完整及 race 检查。已有测试还须在各自独立空库设置 `DEVICE_SESSION_TEST_DATABASE_URL`、`DEVICE_SESSION_MIGRATION_TEST_DATABASE_URL`、`REFRESH_TEST_DATABASE_URL`、`ACCOUNT_MUTATION_TEST_DATABASE_URL` 后分别运行 `cd server && go test ./internal/auth -run 'TestDeviceSessionLimitPostgres|TestDeviceSessionMigrationPreservesNewestThreePostgres|TestRefreshAtomicPostgres|TestAccountMutationAtomicPostgres' -count=1 -v`，逐项核对运行及无 SKIP。连接信息不打印。

## 2. 本人只读、选项与授权

**依赖**　任务 1。**文件范围**　`server/internal/inspection/{records,options,context_options}.go`、`server/internal/store/{inspection,inspection_options,inspection_context_options,workflow_read}.go`、`server/internal/httpapi/{inspection_handlers,workflow_handlers}.go`。拟新增 mobile handler、应用策略、SQL 与集成测试。参考 `inspection_integration_test.go` 和 `workflow_integration_test.go`。

**实现**　专用 `/mobile/me`、`/mobile/morning-schedule/:weekId`、上下文/录入选项、分页搜索、本人记录和候选、批次列表/详情及候选批量核验。在 SQL 中先与有效权限、本人范围取交集再分页。手工以创建人为准，Excel 以确认导入批次实际导入人为准。普通详情按 read，候选摘要和批量复核按 submit，录入及修改按对应动作授权。仅有 submit 也可取得最小候选核对信息但不可读取普通详情。批次须本人发起、全成员本人且具现有可见权，先检查后加载详情。当前批次和每版历史修订在同一读取快照中核验完整成员及属主，再逐字段白名单投影。退回编辑和带记录 ID 的选项同样先检查完整批次。混合、归属不明和代交批次安全引导 Web，无权与不存在不可区分。学生姓名搜索使用受范围约束的 POST 和最小投影，选项失败不伪装空结果。无当前周不默认首项。

**验收**　真实 PostgreSQL 与 HTTP 测试覆盖超管、管理员、老师、主席团、部门成员及学生、撤权、多部门、来源 A/去向 B、替换 ID、重名分页、混合及历史归属、批次修订不泄露、查看与提交权限不同及失败路径。Web 权限不变。`cd server && go test ./internal/inspection ./internal/store ./internal/httpapi -run 'TestMobileReadOptions|TestMobileBatchVisibility|TestMobileCandidates' -count=1 -v`。对新数据库集成测试提供其明确的空库变量，并分别配置现有 `INSPECTION_TEST_DATABASE_URL`、`WORKFLOW_TEST_DATABASE_URL` 的独立空库，确认执行，再运行完整检查。

## 3. 四类原子写入与未知结果恢复

**依赖**　任务 1、2。本任务先完成记录写入与恢复基础，四写完整验收依赖任务 4。**文件范围**　追加 `server/migrations/` 操作登记迁移。`server/internal/inspection/records.go` 与事务接口、`server/internal/store/inspection.go`、`server/internal/store/workflow.go`（`SubmitDepartmentBatch`、`ResubmitDepartmentBatch` 自管事务）、对应领域模型与 mobile handler。拟新增 operation repository、查询/resolve 用例和 PostgreSQL 故障注入测试。核对现有 `016_department_submissions.sql` 约束。

**实现**　新建、修改、首次提交、原批重提各携带 operationKey。以 actor+key 唯一、规范化指纹覆盖类型、目标和完整请求，登记、业务写、审计与最小收据同事务。移动首次提交在共享事务的专用分支将批次 `idempotency_key` 写 SQL NULL、保留指纹，不改变 Web 去重。同键同参返回原收据，异参稳定冲突。查询重新鉴权，失去查看权只返回最小终态。resolve 与原请求争同一键，已执行返回收据，未执行提交 `NOT_APPLIED` 墓碑围栏迟到请求。查无键、超时、锁等待或失败均保持未知。首期不清理登记与墓碑，后续清理须另行确认并保留迟到请求围栏。按下述锁协调方案在锁内重验会话、权限、本人、状态与版本。限制 resolve 频率和存储。不得保存请求原文、敏感正文或令牌。

**集成退出条件（任务 4 后）**　四类分别在真实 PostgreSQL 注入事务提交前失败和提交后响应丢失。测试并发同键、异参数、重放、查询失败、resolve/迟到请求竞态、锁超时、撤权先后两种锁顺序、Web 并发、跨端同键、原收据不随后续批次状态改变。核对业务行、修订与成功审计至多一次，失败无部分写入。无查看权不泄露引用。`cd server && go test ./internal/inspection ./internal/store ./internal/httpapi -run 'TestMobileAuthorizationLockOrder|TestMobileOperationRecordRecovery|TestMobileWrite|TestMobileResolve' -count=1 -v`，配置一次性空 PostgreSQL 后确认测试实际执行，再执行完整检查及 `go test -race ./...`。

### 3.1 锁协调实施前置

现状不能直接采用账号先锁，`department_defaults.go` 先锁部门/职责再更新账号，`postgres.go` 的个人规则也先规则后账号，而记录和提交事务会锁部门职责。先逐条列出部门默认、职责、组织关系、个人规则、禁用、改密、撤销 sid、移动四写及 Web 审核/重提的锁，重构所有相关入口为同一协调协议。可行实施基线，涉及部门集合的事务先按稳定 ID 排序取得部门事务级协调锁，再按稳定 ID 排序取得受影响账号协调锁，之后才取得现有部门/授权行、账号行、操作键、批次和记录锁。仅账号相关事务取得账号协调锁后不得再反向取得部门协调锁。部门影响账号集合先发现，锁后在同事务复查。集合变化时整体回滚并重试。所有会改变集合的组织和职责路径必须参与同协议。无法证明覆盖时停止实施、先完成锁清单和协议设计，不以超时重试掩盖死锁。移动写事务按 READ COMMITTED 执行。等协调锁全部取得后另发查询，保证锁等待期间已提交的撤权可见。禁止沿用锁前发现集合时的快照。在同一事务内重读 actor、sid 和 `loadAccessProfile`、重新评估完整授权，不沿用事务前计算的权限。

真实 PostgreSQL 以超时与屏障分别测试个人撤权、部门默认/职责及组织变更、禁用/改密/撤 sid 和移动写，以及退回更正对 Web 审核/重提的两种先后次序。先撤权则等待中的写必须拒绝且无成功回执、审计或业务行。先写则撤权等待，提交后的下一写拒绝。持锁一方不得等待被阻塞方完成。

## 4. 提交与重提业务边界

**依赖**　任务 3.2，不依赖任务 3 的四写最终验收。**文件范围**　`server/internal/workflow/`、`server/internal/store/workflow.go` 与 `workflow_read.go`、`server/internal/httpapi/workflow_handlers.go`。拟新增移动写服务和事务集成测试。

**实现**　首次提交仅本人合格草稿，1–100 条。提交前批量核验所有 ID、版本及范围，事务重新核对来源、去向及授权，任一失败全回滚。重提仅本人发起且全成员本人，锁后对规范排序的全部成员集合、批次/记录版本逐一核验，沿原去向创建修订。退回更正保留退回状态。原样可重提。延续 A 来源、B 去向、零回执和审计规则，不添加移动零回执或审核入口。

**验收**　0/1/100/101、跨页选择、混合/代交、超管本人限制、A/B 范围不足、锁后变更、重复和并发整批回滚、原样和更正重提、历史修订、零回执影响均在隔离数据库验证。`cd server && go test ./internal/workflow ./internal/store ./internal/httpapi -run 'TestMobileSubmission|TestMobileResubmit' -count=1 -v`，确认真实 PostgreSQL 用例未跳过并执行完整及 race 检查。

## 5. 移动工程与认证页面

**依赖**　任务 1。写入开放仍依赖 1–4。**文件范围**　拟新增 `apps/mobile/{package.json,vite.config.ts,src/app,src/pages,src/features,src/entities,src/shared}`，修改根 `package.json`、`pnpm-workspace.yaml`（确有必要时）及锁文件。参考 `apps/student/src/features/auth/refreshLock.ts`、`apps/student/vite.config.ts` 和共享包公开入口。

**实现**　独立 `/m/` Vite base、Router basename、Query Provider、登录、强制改密、安全回跳、身份及类型入口。不依赖 Web feature、Ant 或 Web 身份状态。会话代次隔离旧响应，退出/401/切换取消请求并清个人缓存。登录、刷新、退出、改密等所有会写 Cookie 的请求共用跨标签协调，非敏感广播，处理标签崩溃与租约过期。JS 代次不能撤销浏览器已处理的迟到 Set-Cookie，若无法证明旧 Cookie 写请求已结束，暂停切换并采取安全重认证。不以另一账号凭据重放原业务请求。区分响应头已到和未到的竞态，恢复时仅同身份保留操作键。不持久化令牌、敏感缓存或业务内容。满足加载、空、失败、无权、冲突及无当前周。

**验收**　单元/组件测试登录、回跳、强制改密、账号切换在途请求、刷新竞争及租约恢复、退出和缓存隔离。真实浏览器延迟登录、刷新、退出、改密响应头，切换账号及重新载入后验证身份和 Cookie，隔离真实 API 浏览器验证深链、刷新、会话失效和三端独立。`pnpm --filter four-check-management-mobile exec vitest run <实际聚焦文件>`，再运行通用移动检查。拟新增 `server/scripts/verify-mobile-browser.py` 启动一次性 PostgreSQL、独立 Bucket、真实 API 和共享该 API 的管理 Web、移动 Vite，三端冒烟再接入学生端，配合拟新增 `apps/mobile/playwright.config.ts` 及真实浏览器用例。从根目录执行 `python3 server/scripts/verify-mobile-browser.py`，实现后以脚本记录脱敏目标、浏览器版本、注入点与结果。现有 `verify-browser.py` 不代跑移动矩阵。实际运行前核对工具链，不将拟新增脚本当现有能力。

## 6. 录入、选项和四类恢复页面

**依赖**　任务 2–5。先验收新建与修改页面，四写页面验收依赖任务 7。**文件范围**　拟新增 `apps/mobile/src/features/{inspection-entry,options,operation-recovery}/`、相关 pages、API client、测试。共享契约仅在跨端确有复用时修改 `packages/contracts`，传输通过 `packages/http-client` 公开入口。

**实现**　类型、周期及归属与单条字段分离。级联选项父级变化清除下级，搜索分页、重名区分、失败重试。录入成功保留有效上下文但清除单条值，未保存离开提示。修改保留原因、状态和版本。四类写入在结果未知时保留当前页面原键及原参数，先查询，可原键重试或确认 resolve。对未知结果仅收到持久化 NOT_APPLIED 才允许修改后另发。明确结束并保证回滚的普通字段校验错误可直接修正并生成新键，自动刷新凭据重放同一请求时保留原键。账号其他独立操作不被锁住，不承诺刷新、关闭页面或跨设备恢复。敏感响应 `Cache-Control: no-store`，不由共享代理或 service worker 缓存。状态、撤权或版本冲突提示重核，不用相似记录推断成功。

**验收**　先验证新建和修改。任务 7 完成后再对四类写入执行以下完整门禁。组件及真实浏览器依次覆盖首次编辑、新增关闭后编辑、A→B、失败重试、关闭重开、StrictMode、键盘返回和焦点。四类操作各注入提交前失败、提交后响应丢失、查询失败、重试和 resolve，检查无重复与输入保留。聚焦执行移动对应测试文件，再运行移动完整检查和真实 API 浏览器测试。记录故障注入及未覆盖项。

## 7. 勾选、送审和退回重提页面

**依赖**　任务 4.2、6.1，不依赖任务 6.2。**文件范围**　拟新增 `apps/mobile/src/features/{submission-selection,submissions}/`、列表/核对/详情 pages 和测试。

**实现**　分离筛选与去向，跨页保存 ID、版本及摘要，最多 100 条。更改上下文先确认清空。送审前批量复核全部选择，刷新失败或不匹配禁止提交，编辑后更新版本、失格则移除并提示。退回优先、完整原因及原批次核对。修改后仍退回，重提前重新读取整批，不能换去向或拆批。成功后失效本人列表、候选、批次及详情缓存。Web 侧显式刷新核对，不假设其自动焦点刷新。

**验收**　真实 API 浏览器走选择 0/1/100/101、跨页、取消确认、选中项失格、复核失败、Web 退回、原样与修改后重提、版本冲突及重试。手机→Web→手机核对来源/去向、历史和审计。运行对应移动聚焦测试、完整检查及真实浏览器回归。

## 8. 八类纵向联调与角色验收

**依赖**　任务 6、7。**文件范围**　移动各类型表单及测试、`server/internal/inspection/catalog.json`、`validation.go` 和现有各类型 Web API 测试仅在需要修复契约时修改。更新验收清单及项目状态。逐类核实实际实现，不依据旧文案猜字段。

| 建议批次（待确认） | 必查差异 |
| --- | --- |
| A，旷课、无机课堂 | 均参考 `apps/web/src/shared/api/courseInspectionApi.ts`。旷课须发送 `details.absenceHours` 并与节次服务端复算一致。无机课堂核对现行实现、079 迁移及独立重复键 |
| B，早签、晚自习、晚归 | 早签周生效计划。晚自习固定 9–10 节且拒绝客户端 period/absenceHours。晚归宿舍级联、住户及自动班级，不采时间 |
| C，宿舍卫生、教室卫生、公共宿舍卫生 | 对应责任对象、学生、日期、结果和说明。不合格必填说明，同对象同日不同责任人可录。历史多责任对象只读引导 Web |

每类均覆盖合法归属、周期、备注、日期、关联、重复、范围和失败。旷课、无机课堂、晚自习同周同日沿用原倍数，改日采用现周规则，历史倍数缺失必须明确失败。本人已确认 Excel 与手工合批、他人及异常归因、管理员两种合法去向、普通人拒绝管理员通道分别验证。待审核和已确认记录只读。每类分别在隔离真实服务完成新增、修改、选中、送审、Web 退回、原样和修改重提、跨端刷新及故障恢复。记录角色、授权范围、初始模板/配置、数据版本和六项状态（模型/迁移、API、页面、模板/初始配置、真实环境、角色验收）。超管、管理员、老师、主席团、部门成员及学生均验证适用权限和无权路径。学生不能进入管理 API。无权、空、失败、加载、处理中、成功和冲突分开记录。

**验收命令与设备**　逐类运行对应移动测试和 `cd server && go test ./internal/inspection ./internal/store ./internal/httpapi -run 'TestMobile(Attendance|Unattended|Morning|Evening|LateReturn|DormitoryHygiene|ClassroomHygiene|PublicDormitoryHygiene)$' -count=1 -v`（逐类确认命中），随后运行两端完整检查。隔离真实 API 浏览器与真实设备分别记录版本、数据及结果，320/390/768/1440 和 393×852、200% 缩放、长中文与重名、对比度、读屏、焦点、减少动效、4.5:1 对比度、44px 触控、安全区、软键盘、旋转和系统返回。iOS Safari、Android Chrome 按业务确认机型逐类实测。模拟器不替代真机。每批按已确认放行条件单独签收，局部通过不代表总门禁通过。

## 9. 打包演练与真实发布

**依赖**　9.1 打包及静态演练依赖 5.1，涉及业务请求的回退另按 9.1b 执行，不需要角色签收。9.2 真实发布依赖对应批次任务 1–8 门禁、入口、设备、验收人和放行规则确认，并须另获明确部署授权。**文件范围**　`apps/web/Dockerfile`、`deploy/ip-trial/Dockerfile.web`、`deploy/nginx.conf`、`deploy/ip-trial/nginx.conf`、`compose.yaml`、`deploy/ip-trial/compose.yaml`、`apps/web/scripts/verify-build.mjs`、`deploy/verify-frontends.py`、`README.md` 与 `docs/deployment/`。检查实际学校 1Panel 配置与 `compose.override.yaml`，不得仅以仓库文件推断线上状态。

**准备与验收**　普通与 WebVPN 构建均包含三个应用。普通和 IP 两套 Nginx 验证 `/m` 相对跳转保留端口与查询、深链回退、缺失静态资源 404、index 禁缓存及资源更新，同时核对 `/`、`/student/`、`/api/`、`/health/` 不回归。实测 WebVPN 重写和 IIFE、CSP、同源 Cookie、生产 HTTPS。用一次性库验证迁移、旧 API 对新增 schema 兼容与实际旧版拒绝移动 token。默认关闭签发及各类型写开关。先兼容 schema/API，逐实例确认版本和配置、验证混版禁签发与重新开放，再回归旧 Web/学生，最后开放移动静态资源和经批准类型。直接调用 API 验证未放行类型仍拒绝，旧页面保持原行为。记录 API、三端、迁移、配置和镜像版本。沿入口→代理→API→实际库核实 `/health/live`、`/health/ready`、必要迁移及业务初始化，脱敏记录。学校部署历史显示主站依赖 1Panel 的 override 和独立观测工程，先核对当前生效配置并同步镜像标签，保护既有网关与采集，不重建 PostgreSQL/MinIO。历史 `0.5-144c9469-observe` 不是当前状态证明。

**回退演练**　先关闭新业务写并排空在途请求，对迟到请求建立服务端围栏。保持当前移动认证、静态恢复入口、查询及必要 resolve 可达，逐一确认未知操作终态。无法确认时保持新服务的只恢复模式，不撤销会话、不切旧 API。全部处理后才撤销移动 sid/refresh、按相同属性清 Cookie 并通知重新登录，再切换已验证兼容的旧 API。回退静态资源不删除业务数据、修订、审计或操作登记。必须证明旧服务用独立签名拒绝移动 token 且兼容新增 schema，否则禁止回退到该版本。保留追加迁移，不倒迁删除记录。学校 1Panel 和 override 的恢复以部署前实际备份和演练为准，验证 Web、学生、API 与观测链路。真实部署后按仓库规定同步指定飞书 Wiki、回读并发群公告，仅公布已部署功能及待验收项。同步失败只重试失败步骤。

### 构建与静态验证命令

根目录执行。先扩展两套 Dockerfile、构建脚本和验证脚本支持 mobile。构建模式切换会覆盖产物，每次构建后立即核对。通过前不进入 9.1b。以下命令仅供实施时使用。

```sh
set -e
for mode in production webvpn; do
  for app in web student mobile; do
    pnpm --filter "four-check-management-$app" exec vite build --mode "$mode"
    if [ "$app" = web ]; then
      node apps/web/scripts/verify-build.mjs "$mode"
    else
      node apps/web/scripts/verify-build.mjs "$mode" "$app"
    fi
  done
  docker build --build-arg WEB_BUILD_MODE="$mode" -f apps/web/Dockerfile -t "four-check-local:mobile-$mode" .
  python3 deploy/verify-frontends.py "four-check-local:mobile-$mode" "$mode"
  docker build --build-arg WEB_BUILD_MODE="$mode" -f deploy/ip-trial/Dockerfile.web -t "four-check-local:mobile-ip-$mode" .
  python3 deploy/verify-frontends.py "four-check-local:mobile-ip-$mode" "$mode" --ip-trial
done
```

另按环境分别执行 `docker compose -f compose.yaml config --quiet` 与 `docker compose -f deploy/ip-trial/compose.yaml config --quiet`，只使用隔离配置。镜像检查不能代替 TypeScript 构建、真实三端联调、学校网关及角色验收。
