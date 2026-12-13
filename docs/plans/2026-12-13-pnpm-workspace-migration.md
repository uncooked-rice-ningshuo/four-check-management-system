# 阶段 5.0 pnpm 工作区迁移记录

基准：`feat-0.5` 的 `14df896d`，对照 `main`；保留已有未提交文档修改。仅迁移既有 Web，不新增应用或依赖。按用户后续授权，浏览器验证脚本直接使用新目录和根报告路径，不保留兼容链接。

- 将 Web 移至 `apps/web/`，工作区、锁文件移到根目录；锁文件保留原解析版本，将原 importer 改为 `apps/web` 并加入空根 importer。工作区保留 esbuild/sharp 构建策略。
- 根脚本提供 `dev:web`、`test:web`、`lint:web`、`build:web`、`build:webvpn` 和 `test:browser`；两份 Dockerfile 和 Compose 使用新路径。调整测试、Midscene 与证据脚本的相对路径，更新开发说明及忽略规则。
- 对照 HEAD 逐字节检查 337 个 `web/src` 跟踪文件：只有 `types.test.ts` 的服务端 catalog 相对路径变化；此前 `server/` 无差异；后续仅修改 `server/scripts/verify-browser.py` 的路径以移除兼容链接。

## 验证证据（移除兼容链接前的历史证据）

- Node 22.23.0、pnpm 11.7.0：迁移前 `pnpm lint` 通过（3 条既有 fast-refresh 警告），`pnpm build` 与 `pnpm build:webvpn` 通过（产物体积警告）。
- 迁移前 `pnpm test`（Node 22）和 `pnpm test --maxWorkers=4`（Node 24.12）长时间无输出后人为中断，退出 130，均未完成，不能计为通过。
- 迁移前浏览器：Chrome 158、隔离 PostgreSQL 16、MinIO、真实 API/Vite，`weekly-report-obligation-flow` 通过，报告 `output/playwright/a552345e60/summary.json`。
- Node 24.12.0、pnpm 11.7.0：根目录 `pnpm install --frozen-lockfile` 通过，锁文件解析跳过，673 个包复用。初次沙箱内尝试因网络和缓存不可用而中断；许可环境重试成功。
- 迁移后相同浏览器套件通过，报告 `output/playwright/6d337b3768/summary.json`。
- 中断的验证触发依赖目录重建并造成缺失，已将残留移至临时目录后重新冻结安装；确认 vitest 4.1.10 和 vite 7.3.6 可解析，安装记录中的 store 为宿主机默认的 `~/Library/pnpm/store/v11`；沙箱内默认 store 为仓库 `.pnpm-store/v11`，跨环境运行 pnpm 可能触发重新安装。
- 迁移后使用 Node 24.12.0 和 pnpm 11.7.0。根目录 `pnpm lint:web` 通过，仍有 3 条既有警告。检查目录测试 8 项通过。`pnpm build:web`、`pnpm build:webvpn` 及各自的 verify-build.mjs 均通过，仍有大分块警告。
- 两轮 Chrome 158.0.8127.109 报告逐字段一致，共 15 项，覆盖登录、首次改密、校历和零回执。两轮均有同一条 Ant Design 弃用警告。Midscene 发现 19 个文件 44 项，bell-evidence 发现 1 项，仅验证用例发现。
- 普通入口 linux/arm64、IP 试用入口 linux/amd64 各构建 production 和 WebVPN 镜像。四组均通过，回读镜像核对 Nginx 配置和入口，同模式各 17 个静态文件逐字节一致。实际学校网关、目标部署及角色验收待执行。

- 干净冻结安装后根目录 `pnpm test:web` 退出 0，109 个文件、618 项全部通过，无跳过，耗时 712.41 秒。测试日志有 jsdom CSS 解析提示。复跑时采用 pnpm 的 verify-deps-before-run=warn，避免跨沙箱自动重装。17 项运行依赖和 18 项开发依赖与锁一致。`git diff --check main` 和临时索引差异检查均通过。

## 移除兼容链接后的验收

- 根目录 web 和 apps/output 已移除。两路独立审查交叉核对 main 的 391 个服务端文件，390 个内容与模式相同，唯一变化是 server/scripts/verify-browser.py 的资源路径。逆向还原路径后脚本与 main 逐字节一致。原 Web 443 个文件中 428 个原样迁移，13 个适配工程或测试路径，2 个 YAML 移至根目录。锁文件仅有 importer 调整。
- Python 编译通过。8 个 Playwright 入口均可定位，7 个显式报告路径均落在根 output。Playwright 列出 Midscene 44 项和 bell-evidence 1 项，仅检查发现。
- Node 24.12.0、pnpm 11.7.0 下运行 `BROWSER_DB_MODE=native BROWSER_SUITE=weekly-report-obligation-flow pnpm test:browser`，Chrome 158.0.8127.109 隔离真实 API 通过 15 项，含 500 和空错误体注入。[最终报告](../../output/playwright/cc2d3ca0a5/summary.json)与之前两轮逐字段一致，无浏览器异常或清理错误。
- 两套 Compose 配置双模式解析通过。四个 Docker 镜像使用 BuildKit 缓存复构，逐个回读确认入口正确。本轮变更限于路径、忽略规则及文档，未重复运行前述 618 项单测。学校网关、目标部署与角色验收待执行。
