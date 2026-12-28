# 校内单机 OpenObserve

独立 Compose 工程，使用 [OpenObserve 开源版](https://github.com/openobserve/openobserve/releases/tag/v1.3.0) 和 [OTLP HTTP 日志接口](https://openobserve.ai/docs/reference/api/ingestion/logs/otlp/)。无阿里云依赖。监控台只绑定宿主机回环地址，关闭产品遥测，不发布 Collector 端口，不挂载 Docker socket。学校如要求完全断网，需另行限制容器出站和浏览器外联并验收。

## 上线前

在学校 Ubuntu 24.04 上核对 Docker Engine（建议 28+）、Compose v2、Python 3、实际内存、Docker 数据目录剩余空间、端口和备份。以 8 核 16 GB 300 GB 为规划，两个容器合计最多 2 核、3.5 GiB。数据卷按 14 天清理，**没有硬容量上限**。建议将卷放在有配额的独立文件系统，先预留 50 GB，配置磁盘告警。首周每天检查增长，空间紧张先停采集。单机故障需由另一台校内机器独立探活。

下列命令从仓库根目录开始。隔离测试只用合成数据，随机项目和端口，结束清理测试卷。不要将测试凭据用于运行环境。

```sh
cd deploy/observability
sh test-gateway.sh
python3 smoke.py
python3 init.py
docker compose config -q
docker compose up -d openobserve
curl --noproxy '*' -fsS http://127.0.0.1:5080/healthz
```

等待初始化后复查健康及实际登录。首次初始化使用常规邮箱和强密码，保管好权限为 0600 的 .env，不执行会显示凭据的完整 config，不把 .env 打入发布包。已有卷改环境变量不等于重置账号。在管理员电脑建立 SSH 隧道 `ssh -N -L 5080:127.0.0.1:5080 管理员@学校主机`，访问 http://127.0.0.1:5080 。校外、校园网直连 5080 都应失败。

## 可选接入现有网关

仅适用于目录结构与 [ip-trial](../ip-trial/compose.yaml) 相同的部署。先核对学校实际 Compose 文件、项目名、镜像、网络及现有覆盖文件，保留原部署参数。不要直接拿试运行配置替换学校配置。新增独立访问日志，不采集原有 stdout、请求体、URL、IP、Cookie 或表单。原有 Nginx 日志策略不变。

1. 在 default 组织创建仅供写入的独立 ingestion token，将其 HTTP Basic 认证值（去掉 Basic 和空格）在受控编辑器内写到 .env 的 INGEST_AUTH。使用前验证可写 gateway、api 和 traces，且不能查询或管理；不得使用普通 service account 或管理员凭据。若当前版本无法提供满足这些条件的令牌，暂停接入。隔离 smoke 脚本仅用一次性管理员创建和查询令牌，采集器使用该独立写入令牌。
2. 在 observability 目录创建专用目录，父目录仅运维人员可访问。确保 Collector 非 root 用户在容器内可读，且不挂载其他文件。按实际绝对路径配置宿主机 logrotate，至少每小时检查一次，使用 `size 20M`、`rotate 3`、`copytruncate`、`missingok`，验证轮转后继续采集。未配置轮转前不要长期启用。
3. API 日志使用预建文件和专用数值组：先从实际 API 镜像确认运行 UID（例如 `docker run --rm --entrypoint id <实际API镜像> -u`），从学校的组号规划中选未占用的 GID，并在本目录和 ip-trial 的 `.env` 中分别设置相同的 `OBSERVABILITY_LOG_GID`。以管理员权限执行下方命令，把占位符替换为已核对的数字。API 和 Collector 各自以附加组访问该文件，Collector 挂载只读；禁止将目录设为全员可读。若文件已存在，保留其内容并单独核对所有者和权限。配置 logrotate 时对 api/api.log 同样使用 copytruncate，并保持文件所有者、组和 0640 模式。API 进程无法打开文件时会丢弃采集文件输出但继续处理业务，排错时检查权限。

```sh
install -d -m 0770 -o <API_UID> -g <OBSERVABILITY_LOG_GID> api
if [ ! -e api/api.log ]; then
  if (umask 077; set -C; : > api/api.log); then
    chown <API_UID>:<OBSERVABILITY_LOG_GID> api/api.log
    chmod 0640 api/api.log
  else
    printf '%s\n' '文件已存在或创建失败，请检查后继续' >&2
  fi
fi
```

4. 在获准的部署窗口执行以下操作。重建 web 和 API 会短暂影响入口。后续业务更新须继续叠加覆盖文件。

```sh
mkdir -p gateway
chmod 755 gateway
docker compose --profile gateway up -d
cd ../ip-trial
docker compose -f compose.yaml -f ../observability/gateway.override.yaml config -q
docker compose -f compose.yaml -f ../observability/gateway.override.yaml up -d --no-deps web api
docker compose exec -T web nginx -t
```

先复查原入口 live、ready 和登录，再用不带身份的只读 API 请求验证拒绝访问。查 gateway 和 api 流最近 5 分钟，以服务端 `diagnostic_id` 关联状态和耗时；无上游响应时网关使用自己的随机编号，无法关联 API。trace 以相同的诊断编号关联。API 默认采样 10%，验收可临时设 `OBSERVABILITY_TRACE_SAMPLE_RATE=1` 并重启 API。`OBSERVABILITY_OTLP_ENDPOINT` 未设置时关闭追踪；队列有限，采集阻塞时可能丢失。仅区分 student/api 粗分类，不能定位具体路由。采集从文件尾开始，重启、轮转或长时故障可能丢失事件。业务审计仍在 PostgreSQL。

## 停用与恢复

先切换或重建使用 `VITE_OBSERVABILITY_ENABLED=false` 构建的 web 镜像，再在原业务目录用不含 gateway 覆盖的原命令重建 web 和 API。刷新页面后检查浏览器网络请求，确认新页面不再上报 RUM；已打开的旧标签在刷新前仍可能发送。确认业务健康，再回到监控目录执行 `docker compose --profile gateway down`，保留卷和 .env。恢复按原顺序启动。升级前停机备份卷和配置并在隔离环境验证恢复，不直接对已迁移的卷降级。学校发布成功后按[同步流程](../../docs/deployment/post-deployment-feishu-sync.md)执行。

## 当前范围

API span 采用服务端新根，不信任浏览器追踪头；数据库 span 仅记录操作耗时，不发送 SQL 或参数；MinIO span 不含对象键或文件名。事件文件只接受应用生成的受控字段，网关与 API 不采集原始 URL、请求体或令牌。观测数据可能因采样、缓冲满、进程退出或采集器故障丢失，不能代替业务审计。浏览器 RUM 需在构建 web 镜像时传入 `--build-arg VITE_OBSERVABILITY_ENABLED=true`（同一镜像含管理端和学生端），并在 ip-trial `.env` 设置 `OBSERVABILITY_RUM_ENABLED=true` 后重建 API；默认均关闭。镜像构建参数 `VITE_OBSERVABILITY_SAMPLE_RATE` 可控制采样，需随镜像重建生效。`VITE_OBSERVABILITY_SAMPLE_RATE` 默认 0.1，隔离验收可设为 1。接收端每秒补充 10 条、突发 20 条；浏览器每秒补充 1 条、突发 100 条。客户端诊断号仅关联本进程最近 5 分钟签发且仍在 4096 项环形集合内的编号，失配时清空；多实例需粘性路由或接受关联丢失。只采集应用、受控页面类别、异常类型、请求状态和耗时及服务端诊断号，不采集地址、查询、输入或异常文本。业务事件仅限成功的导入预览和确认、审核、报告操作、学生申请及文书预览/下载，不能当作业务审计或完整使用量。

## 隔离联调证据

一次性 OpenObserve、PostgreSQL 和 MinIO 环境中，合成网关/API 日志及 OTLP trace 可写入并查询，ingestion token 查询被拒绝。Chrome 159.0.8154.113 管理端和学生端实际前端与服务联调查回 route、request、error、performance 和 business 五类；错误为注入，未采集原文。学生文书预览按客户端诊断号关联 API 与 PostgreSQL、MinIO span；一次进入可能产生多个成功请求，事件按请求计数而非人数。以上为隔离环境证据，学校环境和角色验收尚未执行。
