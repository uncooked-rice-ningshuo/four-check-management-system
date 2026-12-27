# 计算机学院日常管理系统

本项目面向学院内部日常检查工作，代码提供检查记录录入与 Excel 导入、部门审核以及通报版本管理。腾讯云环境目前处于试运行阶段。系统采用 React 前端、Go API、PostgreSQL 和私有 MinIO 文件存储。

## 移动办公

手机管理入口为 `/m/`，本地运行 `pnpm dev:mobile`。支持八类本人录入、送审、退回更正与重提。开发验证和未签收门禁见[移动办公交付记录](docs/reviews/2026-12-27-admin-mobile-delivery.md)。

迁移须包含 095–097。正式入口先验证旧版兼容并配置独立的 `MOBILE_JWT_SECRET`（至少 32 字节，不得复用任何已有签名密钥），再按发布授权设置 `MOBILE_AUTH_COMPAT_VERIFIED=true`。各检查类型的 `mobile_write_gates.enabled` 默认关闭，经逐项验收后按类型启用。停写时先关对应类型，保留查询和恢复服务，待在途写入及未确认结果核清后再切换版本。

### 本机移动认证排查

经授权启用的宿主机环境，在仓库根目录用以下命令**启动或重启已停止的 API**。仅加载可信的本机 shell 配置。根目录 `.env` 保存原有服务配置，权限为 600 的 `.env.mobile.local` 保存本机数据库地址、监听地址、Cookie 设置和上述两项移动配置。两份文件均不入库。直接执行 `go run` 不会自动读取它们。不要将本机文件用于 Compose 或学校环境。

```bash
(
  set -ea
  source ./.env
  source ./.env.mobile.local
  cd server
  exec go run ./cmd/api
)
```

从实际移动入口匿名探测 `curl --noproxy '*' http://127.0.0.1:5175/api/v1/mobile/auth/me`。无会话时应为 401。若返回 503 和 `MOBILE_AUTH_UNAVAILABLE`，检查代理指向的 API 进程是否加载移动开关和独立密钥。数据库迁移和就绪检查不会启用认证。若能登录但无法录入，再核对目标库的类型写入开关和账号授权。

## 项目状态

截至 2026-11-22，当前工作区已实现学年名单、固定年级授权、处分配置、学期违纪台账和本人消息中心。待处分事项、处分归档及相应业务通知尚待接入。各模块的实现和验证记录见[项目状态](docs/project-status.md)。

最近有记录的腾讯云试运行部署为 11 月 9 日的 r7。当次已核验迁移 038–049、服务就绪及八类导入模板发布。通报归档操作、Word/Excel 实际生成与查看、真实角色权限仍待业务验收。上述 11 月下旬功能尚待部署及真实账号验收。详见[部署回执](docs/deployment/ip-trial-deployment-log.md)。

## 功能概览

- **账号与权限**：注册审核、账号生命周期和角色管理。老师和主席团可关联多个部门；按授权来源校验动作、部门职责、检查类型、数据范围和有效日期。部门模板在授予时形成快照。
- **日常检查**：到课率、无机课堂、早锻炼/早签、宿舍卫生、晚归、晚自习、教室卫生、公共宿舍卫生。
- **记录导入与审核**：Excel 文件先解析和预览，再确认入库；部门归属记录按权限进入部门提交、审核、退回更正和确认流程。
- **校历与基础数据**：维护学年、学期、周次、组织、班级、学生、宿舍、教室、课程和字典等数据。管理员在「学期与周次 → 学年」配置年级、专业、班级的范围与顺序。
- **通报与追溯**：工作台按检查类型查看已确认数据、提交状态和版本记录；关键数据变更保留审计记录。部分旧版本未冻结当时的单位或提交人显示名称，详见[项目状态](docs/project-status.md)。
- **通报输出**：选择草稿或定稿版本后即时生成并下载 Word/Excel，导出保留审计，报告版本和状态保持原值。
- **处分管理**：在「学期违纪台账」核对每周最新学办定稿按当前发布规则计算的结果；查看和导出分别授权。「处分配置」维护累计项和处分档位。
- **本人消息中心**：通过顶栏或 `/notifications` 查看组织归属、角色和个人授权变更，支持分类查询、单条及全部标为已读。
- **文件管理**：上传文件存入私有 MinIO Bucket，由 API 校验权限后提供读取。

上述功能说明描述代码能力。各功能在目标环境的加载情况和验收状态请查看[项目状态](docs/project-status.md)。

## 技术栈

| 部分 | 技术 |
| --- | --- |
| 前端 | React 19、TypeScript、Vite、Ant Design、React Router、TanStack Query |
| 后端 | Go 1.25+、Gin，模块化单体 |
| 数据与文件 | PostgreSQL、MinIO |
| 本地部署 | Docker Compose |

```text
浏览器 → React Web → Go API → PostgreSQL
                              ↘ 私有 MinIO
```

## 本地启动

需要安装 Docker 和 Docker Compose。Compose 会启动本地数据库、文件存储、API 与 Web，并对 Compose 数据库执行尚未应用的迁移；请仅用于本地或一次性开发环境。

```bash
test -f .env || cp .env.example .env
```

启动前，编辑 `.env`，为数据库、JWT、初始管理员和 MinIO 分别设置独立的随机凭据。`.env.example` 中的值是待替换的占位符。`.env` 已被 Git 忽略，不要把它提交到仓库。

```bash
docker compose up --build
```

浏览器打开 <http://localhost:8088>。就绪检查地址为 <http://localhost:8088/health/ready>。首次登录后按提示修改初始管理员密码；普通用户注册后需要管理员审核。

全新 Compose 环境不会自动发布 Excel 导入模板；需在对应环境单独发布模板。

### 学生账号本地联调

先在隔离库执行到 `090_student_accounts.sql`，再通过服务端进程环境注入 `STUDENT_DEFAULT_PASSWORD` 并启动 API。设置值至少 12 个字符且 UTF-8 编码不超过 72 字节，不放入前端环境、源码或日志。未设置时管理端仍可启动，学生认证接口返回 503。显式配置无效或缺少对应表时 API 拒绝启动。

学生从启用且在读的档案自主激活，初始密码由学生设置。统一默认密码仅供管理员线下核验后单人重置使用。重置保留禁用状态，撤销所有已有会话，下次登录必须改密。统一密码存在被他人抢先使用的风险。学生端仅返回脱敏身份和账号状态。详见[学生账号方案](docs/plans/2026-12-13-phase-5-1-foundations.md)。

**区分宿主机与 Compose 启动。** 直接执行 `go run ./cmd/api` 不会自动加载根目录的 `.env`。在保留现有数据库、JWT、MinIO 等配置的启动终端或 IDE 中，将 `STUDENT_DEFAULT_PASSWORD` 作为环境变量传入，再重新启动 API。使用 Compose 时在本地 `.env` 设置该变量，重新创建 api 容器后生效。仅修改文件不会改变已运行进程。无需启用学生账号时省略该变量，不能将其置空。

学生端首次访问会尝试恢复会话。未携带学生刷新 Cookie 时返回 401 是正常匿名状态。若返回 503 且错误码为 `STUDENT_AUTH_UNAVAILABLE`，表示当前 API 没启用学生认证，检查上面的启动配置及代理目标。`/health/ready` 成功不能单独证明这项可选能力已启用。以下命令从本地 5174 学生开发入口验证，不发送凭据，端口应替换为实际端口。

```bash
curl --noproxy '*' -i -X POST -H 'Origin: http://localhost:5174' http://localhost:5174/api/v1/student/auth/refresh
```

在仓库根目录运行 `pnpm dev:student`，打开开发服务器下的 `/student/login`。本地开发代理保留浏览器 Host，转发到本机 API。运行 `pnpm lint:student && pnpm test:student && pnpm build:student` 检查学生端。同域入口及回退见下文。

### 管理端与学生端同域部署

两套 Web 镜像都包含管理端和学生端。管理端保留根路径，学生端使用 `/student/`，访问 `/student` 时保留查询参数并补尾斜杠。两端静态资源分别位于 `/assets/` 和 `/student/assets/`。普通模式执行 `pnpm build:student`，学校网关执行 `pnpm build:student:webvpn`，并用 `node apps/web/scripts/verify-build.mjs webvpn student` 检查经典脚本入口。普通模式将命令的 webvpn 换成 production。

在项目根目录使用本地镜像运行隔离检查，不读取业务库。以下命令使用临时请求头回显服务验证路由、资源 404、端口和回退，实际认证另测。

```bash
docker build -f apps/web/Dockerfile -t four-check-local:production .
python3 deploy/verify-frontends.py four-check-local:production production
docker build -f deploy/ip-trial/Dockerfile.web --build-arg WEB_BUILD_MODE=webvpn -t four-check-local:ip-webvpn .
python3 deploy/verify-frontends.py four-check-local:ip-webvpn webvpn --ip-trial
```

- HTTPS 生产入口配置 `COOKIE_SECURE=true`，保持外部 Host 和 Origin 一致。普通 Compose 默认不信任转发头，API 可能按同一个代理地址限流。多人试用前给 Web 代理分配稳定地址，并将 `TRUSTED_PROXY_CIDRS` 限定为该代理的 /32，核验实际来源，禁止信任所有客户端地址。IP 试用已有固定代理地址。经过额外网关时另行核对可信代理链。
- IP 试用升级同时更新匹配版本的 API、迁移、Web 镜像、Compose 和挂载的 nginx.conf。单换镜像不会更新宿主机挂载。首访检查匿名刷新 401、无学生服务配置时 503，以及双身份登录与独立退出。
- 紧急回退时将 [student-off.conf](deploy/student-off.conf) 只读挂载到 Web 容器的 `/etc/nginx/student-switch/off.conf`，重建 Web 容器，确认学生入口及学生 API 返回 503、管理端仍可访问。再移除 API 进程的学生重置密码配置并重建 API，确认直接请求学生认证也返回 503。保留 090、账号及审计，不回滚数据。恢复时先确认 API 可用，再撤销挂载并重建 Web。

## 开发与检查

从旧目录升级前，请先将本地的 `web/.env.midscene.local` 等未跟踪配置备份到仓库外，切换后按需恢复到 `apps/web/`。浏览器回归脚本直接使用 `apps/web/`，报告保存在根目录的 `output/`。

共享基础能力位于 `packages/`：utils、contracts、http-client 和 design-tokens 通过公开入口供管理端使用；认证会话仍由管理端持有。在根目录执行 `pnpm lint:web` 和 `pnpm test:web` 可同时检查共享包。品牌色和字体以 `packages/design-tokens/src/tokens.css` 为准，Web 通过 Vite 的 `?raw` 导入向主题提供同一组值。

前端使用仓库声明的 `pnpm@11.7.0`。执行前先核对本机 Node.js 和 pnpm 版本；版本不一致时先定位工具链，再安装依赖或运行检查。后端使用 Go 1.25 或更新版本。

```bash
(cd server && go vet ./... && go test ./...)
```

```bash
node --version
pnpm --version
pnpm install --frozen-lockfile
pnpm lint:web && pnpm test:web && pnpm build:web
```

需要数据库或 MinIO 的集成验证时，只能连接一次性测试资源。相关测试可能执行全部迁移并写入数据；不要指向生产库、共享数据库或日常业务环境。前端和后端的详细开发约定见 [AGENTS.md](AGENTS.md)。

### 隔离真实服务浏览器回归

在根目录执行 `pnpm test:browser`。脚本需要 Python 3、Go、Node.js 24、MinIO 服务端、mc 和 Google Chrome，默认通过 Docker 启动一次性 PostgreSQL 16。使用本机 PostgreSQL 工具时可设 `BROWSER_DB_MODE=native`。按业务选择用例，例如 `BROWSER_SUITE=evening-self-study pnpm test:browser` 验证晚自习录入、部门审核和周通报链路。脱敏结果保存在 `output/playwright/`。

### Midscene 可视化回归

Midscene 通过截图定位控件并操作页面，独立于现有的隔离 Playwright CLI 套件。使用 Node.js 22.12+、仓库指定的 pnpm 和已安装的 Google Chrome；示例已预配 OpenAI GPT-6 Luna 与 Responses API，在 `apps/web/` 安装依赖后复制 `.env.midscene.example` 为 `.env.midscene.local`，只需填写 `MIDSCENE_MODEL_API_KEY`。只读登录表单冒烟默认启动本地 Vite，报告保存在 `apps/web/midscene_run/report/`，失败跟踪保存在被 Git 忽略的 `output/midscene/`。

```bash
cd apps/web
test -f .env.midscene.local || cp .env.midscene.example .env.midscene.local
corepack pnpm@11.7.0 test:midscene login-visual.spec.ts
```

如需对隔离环境中的其他页面回归，可在 `.env.midscene.local` 设置 `MIDSCENE_BASE_URL` 指向隔离应用地址。Midscene 会把页面截图发送到 OpenAI；仅使用合成数据，勿对生产或共享业务数据运行。

## CodeGraph（本地代码图）

仓库为 Codex 配置了项目级 CodeGraph MCP 服务（`.codex/config.toml`），固定使用 `@colbymchenry/codegraph@1.6.2`。Codex 需将本项目标记为可信后才会加载项目级 MCP 配置；首次启动时 `npx` 会从 npm 获取该版本。该工具只用于开发时的代码结构查询，不是应用运行依赖。

首次建立本地索引，在仓库根目录执行：

```bash
CODEGRAPH_TELEMETRY=0 npx --yes --package=@colbymchenry/codegraph@1.6.2 codegraph init --yes
```

索引位于本地 `.codegraph/`，不会提交到 Git；自动同步由 MCP 服务负责。匿名使用遥测在 Codex 配置和初始化命令中均已关闭。`codegraph.json` 排除了可能含敏感材料的参考文件、页面素材及输出目录。查看索引状态：

```bash
CODEGRAPH_TELEMETRY=0 npx --yes --package=@colbymchenry/codegraph@1.6.2 codegraph status
```

## Pablooo 设计参考

项目使用 [Pablooo](https://pablooo.club/) 查找真实产品案例。使用 `codex mcp get pablooo` 核对开发环境中的连接。先用匿名任务描述检索，再核对原图并记录来源。详见[三端设计规范](Design.md#pablooo-参考与三端规范)。

该连接仅供开发阶段设计研究。前端构建、生产部署、学生登录及未来办公 Agent 均独立于该连接。

## 仓库结构

```text
apps/web/             React 管理端
apps/student/         响应式学生账号 H5
packages/             工具、接口契约、HTTP 传输及品牌变量
server/cmd/api/       Go API 入口
server/internal/      认证、权限、检查、通报和存储等业务模块
server/migrations/    只追加的数据库迁移
docs/                 项目状态、设计方案、验收和部署记录
compose.yaml          本地 Docker Compose 配置
```

## 项目文档

- [项目当前状态与后续任务](docs/project-status.md)：最近部署、验证边界和下一步任务。
- [产品需求文档](PRD-计算机学院日常管理系统.md)：产品范围、角色和业务规则。
- [技术方案](docs/plans/2026-07-11-four-check-management-system-technical-design.md)：架构、数据模型、权限和流程约束。
- [界面设计规范](Design.md)：页面布局、组件样式及交互反馈。
- [页面模块功能梳理](原型页面模块功能梳理.md)：导航、页面归属和交互范围。
- [日常检查调整方案](docs/plans/2026-11-01-daily-inspection-adjustments.md)：八类检查、导入和早签计划的近期调整。
- [按检查类型组织的通报工作台方案](docs/plans/2026-11-01-report-type-first-workbench-design.md)：工作台页面与数据查询调整。
- [腾讯云部署记录](docs/deployment/ip-trial-deployment-log.md)：试运行环境部署核验。
- [测试数据清理说明](docs/deployment/test-business-data-cleanup.md)：试运行环境测试数据清理流程。
- [CodeGraph 官方仓库](https://github.com/colbymchenry/codegraph)：本地代码图与 MCP 工具。

## 数据与安全

本系统处理学院业务记录和个人信息。开发、演示和回归使用虚构数据；生产或试运行数据仅在获批环境中按最小权限访问。不要在日志、问题报告或提交内容中包含密码、令牌、Cookie、完整身份证号、数据库连接凭据或上传文件原文。

### WebVPN 构建

学校网关会把模块入口包装为经典脚本。为该环境构建前端镜像时，在仓库根目录执行以下命令，再在学校部署配置中选择该镜像标签。

```bash
docker build --build-arg WEB_BUILD_MODE=webvpn -f apps/web/Dockerfile -t four-check-web:webvpn .
```

离线试运行环境使用 `deploy/ip-trial/Dockerfile.web` 时可传入相同参数，并使用独立的发布标签。默认构建模式为 `production`。本地可在 `apps/web/` 执行 `pnpm build:webvpn`，生成目录与 `pnpm build` 相同，均为 `dist/`。兼容模式将脚本合并为单个入口，构建时检查其经典脚本语法。部署后使用有效的学校 WebVPN 会话验证登录、登录后导航及深层页面刷新。

使用根目录 Compose 时，执行 `WEB_BUILD_MODE=webvpn docker compose build web`。本地构建后可在 `apps/web/` 运行 `node scripts/verify-build.mjs webvpn` 或 `node scripts/verify-build.mjs production` 检查对应产物。

### 5.2 学生销记录与周通报修订

升级 API 前按顺序应用 `server/migrations/091_student_record_removal.sql`、`server/migrations/092_report_sync_items.sql`、`server/migrations/093_complete_removal_schema.sql`。已执行早期 091、092 的开发库只需追加 093。若旧幂等表已有请求但缺少结果快照，迁移会停止，需先核实历史响应。使用现有私有对象存储。管理员分别分配公示、办理权限，手工修订和生成权限仍单独校验。工作台明确公示后，学生在「我的记录」中查看本人记录并申请。通过项和公示后的手工修订进入共享同步池，全部同步后按新版本重新公示或送审。

补迁移时请核对实际 API 数据库角色。若迁移账号与运行账号不同，使用运行账号执行下方零行写入检查。若报权限不足，由表所有者仅对运行角色补授审核表的 INSERT 权限。不要给审核历史授予更新、删除权限。

```sql
INSERT INTO public.student_removal_reviews(id) SELECT NULL::uuid WHERE false;
```

材料清理为一次性命令。在与 API 相同的数据库和对象存储配置下，从 server 目录运行 `go run ./cmd/api expire-removal-proofs`，或对已构建的 API 可执行文件传入 `expire-removal-proofs`。需由部署环境定期调度。清理会删除符合四年期限、已办结并定稿的证明对象，保留申请及审计历史。先在隔离环境核对目标。

### 学生文书预览

[5.3 范围和接口](docs/plans/2026-12-19-student-services.md)。API 镜像内置 LibreOffice Writer、Poppler 和 Noto CJK。直接运行 Go 时需确保 soffice、pdftoppm 和中文字体可用，临时目录可写，配置私有 MinIO 和已发布模板。公示会匿名展示完整文件内容。

在仓库根运行 `python3 server/scripts/verify-student-documents.py` 可启动一次性 PostgreSQL 16、MinIO 与 API，需具备脚本头部列出的工具。学生浏览器验证在 apps/web 运行 `pnpm exec playwright test -c playwright.student.config.ts`。

宿主机启动前，在实际启动 API 的终端检查 `command -v soffice` 和 `command -v pdftoppm`，并在管理端配置公示周对应的 Word 发文日期。若本机已安装 LibreOffice.app 和 Homebrew Poppler，可在同一终端执行 `export PATH="/Applications/LibreOffice.app/Contents/MacOS:/opt/homebrew/bin:$PATH"` 后复查，再按原业务配置启动。API 健康检查不验证发文日期与文书转换链路。

macOS 无头转换在临时目录生成独立 Fontconfig 配置，读取系统字体。预览缓存标识含 raster-v2，转换策略更改后应更新该标识。用 `cd server && go test -count=1 -v ./internal/documentpreview -run TestMacChinesePreview` 检查中文栅格输出，缺少命令或非 macOS 时跳过。只检查 PDF 提取文字或图片响应状态无法发现空白字形。
