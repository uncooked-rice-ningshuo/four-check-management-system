# 管理端移动开发首轮验证

本轮在 feat-0.5 上以 f1f2a906 为历史对照。业务范围仍为八类本人手工录入、本人送审、退回更正和原批重提，分批验收。进度按[实施计划](../plans/2026-12-27-admin-mobile-implementation.md)记录。下列结果只适用于开发工作区和一次性测试库。

| 类别 | 已完成 | 尚未验收 |
| --- | --- | --- |
| 模型与迁移 | 095 回填旧会话 WEB，独立移动刷新表以账号、用途和父会话复合关联。096 保存操作指纹、终态及受控引用。就绪检查覆盖两表和用途列 | 学校库未迁移 |
| API | 移动认证和最小结果查询、结束未确认尝试。新老管理凭据分开验签，Web 与移动共享三会话上限 | 本人读取与选项、四项业务写入、查看授权后的资源引用 |
| 页面 | Web、学生端沿用原有实现 | 未新增移动应用，未验浏览器并发、跨标签与断网恢复 |
| 模板及初始配置 | 无业务模板变更，移动签发默认关闭 | 学校密钥、开关与网关配置未加载 |
| 真实环境 | 临时 PostgreSQL、当前代码及旧版本认证代码隔离验证 | 未部署，未验证学校指定二进制、混版、回退及真机 |
| 角色 | 合成身份与 HTTP 三主体交叉验证 | 八类逐角色、实际授权范围及数据回归未验 |

## 当前可调用范围

仅当所有实例兼容性已经核实、显式配置 `MOBILE_AUTH_COMPAT_VERIFIED=true`，且独立 `MOBILE_JWT_SECRET` 至少 32 字节并与 Web 和派生学生签名密钥不同，才启用移动认证与恢复服务。开关只能记录操作者判断，不能自动检测其它实例。本轮未开启部署开关。开放前还需验证登录限速、浏览器 Cookie 竞争、敏感授权撤销矩阵和回退。

以 `/api/v1/mobile` 为前缀。认证使用 `POST /auth/login`、`/auth/refresh`、`/auth/logout`、`/auth/change-password` 与 `GET /auth/me`。强制改密期间不能进入恢复接口。改密后重新登录。已复现并修复新密码超过 bcrypt 72 字节上限时误报 500 的问题。HTTP 回归验证 73 字节返回 400 PASSWORD_CHANGE_FAILED 且会话可重试，72 字节中文密码改密和重新登录成功。移动 Cookie 限认证路径，业务调用单独校验移动访问凭据。

- `GET /operations/:operationKey` 只读。未见已提交行返回 404 `NOT_FOUND`，客户端应保留原键和原参数。查不到、锁超时及服务失败都不能证明写入未执行。
- 仅在用户确认结束未决尝试时调用 `POST /operations/resolve`。外层传 `operationKey`、`operation`、修改或重提路径中的 `targetId`。将原请求除操作键外的完整字段放入 `payload`。四种操作为 CREATE、UPDATE、SUBMIT、RESUBMIT。对象字段名限 ASCII 且不能重复，中文字段值正常保留，数组顺序参与指纹。请求上限 128 KiB。
- 同人同键异参返回 409 `OPERATION_KEY_CONFLICT`。仅返回操作键和终态。已提交为 APPLIED，成功结束未执行的尝试为 NOT_APPLIED，后到原请求不能执行。每人每分钟最多新增 30 条未执行登记，累计最多 10000 条，超过返回 429。已登记结果仍可查询，不自动清理。以上数值是当前实现限额，需按试运行数据评估。
- 四项业务写路由未注册。现有成功分支在真实 PostgreSQL 中使用探针表模拟事务内业务写。实际业务数据、成功审计、批次修订和授权引用均未据此验收。

## 锁顺序与后续接入条件

| 入口 | 当前顺序或风险 |
| --- | --- |
| SaveDepartmentDefaults、UpsertScope | 部门或职责行先于受影响账号，覆盖的账号集合需逐入口比对，尤其多部门成员 |
| AssignUserRole | 组织角色、部门、账号、个人规则，会与个人规则变更出现逆序 |
| CreateRule、UpdateRule、DeleteRule | 规则写入后更新账号版本并撤会话 |
| 禁用、改密、登录、轮换及移动退出 | 账号、相关父会话、刷新行。旧 Web 退出直接更新父会话后撤销刷新行，不先锁账号。移动改密在锁内重新检查凭据有效期 |
| 当前 resolve | READ COMMITTED，账号、移动父会话、操作键、本人限额协调锁，随后重新查访问期限、父会话期限与刷新行。无跨业务授权读写 |
| Web 送审、审核及重提 | 现有范围锁、批次、记录及修订由原事务管理。直接在外层启动独立业务事务无法保证与收据共同提交 |

下一步按 2.1–2.2 先做本人范围与批次历史的 SQL 过滤。3.1 对部门、职责、组织和个人授权变更按稳定顺序协调部门集合与账号，集合变化则回滚重试。在同事务获得全部协调锁后另发查询重读账号、sid 和完整授权，验证先撤权及先写入两种次序。先完成真实库屏障验证，再让 3.2 和 4.1–4.2 接入共享事务，逐项验证业务行、审计、修订、同键重放和丢响应。不得将当前探针回调直接替换成自行提交的 Web 用例。

## 可复核证据

在仓库根执行 `python3 server/scripts/verify-mobile-postgres.py`。依赖本机 PostgreSQL 的 initdb、pg_ctl 和 createdb，脚本只启用私有临时 Unix socket，按用例分配独立空库，按 Go JSON 事件核对命中与结果，退出时停止并清理。可加 `--race` 或列出精确用例名。沙箱阻止共享内存时需获准在沙箱外执行。没有连接学校业务库。

- 改动前七个用例五项通过，两项失败。当前版本十个用例八项通过，两项失败。旧版归档独立复现相同位置。检查记录失败在 `inspection_integration_test.go` 1080 的管理员来源与删除能力组合断言、1199 的录入者修改他人记录错误码。部门提交失败在 `workflow_integration_test.go` 476 的扩展类型夹具插入。未调整原断言，未根治，整套脚本仍应返回非零。
- 分库带竞态检测通过 TestReadyRequiresCurrentSchema、TestDeviceSessionLimitPostgres、TestDeviceSessionMigrationPreservesNewestThreePostgres、TestRefreshAtomicPostgres、TestAccountMutationAtomicPostgres、TestMobileSessionMigration、TestMobileSessionLimit、TestMobileResolve。末轮改动后单独重跑就绪及三个移动测试。恢复用例包含同键写与结束并发等待、事务失败、登记约束回滚、锁超时、限频、失效会话、异参冲突与迟到请求。
- 临时编译 f1f2a906 的 Go 认证服务与仓储，在应用 096 后的临时库中验证旧服务拒绝移动访问及刷新凭据，旧服务退出不撤销移动会话，旧 Web 访问及刷新正常。此为单次隔离对照，未启动完整旧版 HTTP 实例。
- 在 server 目录用可写临时 GOCACHE 和 GOPROXY=off 运行 `go vet ./...`、`go test -count=1 ./...`、`go test -race -count=1 ./...`。以上三项通过。终审修正后再次运行 vet、普通全量及 `go test -race ./...`，并单独重跑带竞态检测的 TestMobileSessionLimit，均通过。无库变量的普通全量不覆盖数据库条件用例。真实库结果独立列在上方。
- 使用项目固定 pnpm 11.7.0。Web 与学生端 lint、build 通过，学生端 19 项通过。Web 全量 643/644 通过，PhaseOnePages.test.tsx 的“每个检查项独立编辑岗位默认动作”超过 30 秒，原超时设置下单项重跑通过。全量仍记为未通过。
