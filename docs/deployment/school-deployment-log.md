# 学校服务器部署记录

## 2026-12-27｜0.5-144c9469-observe

学校主站通过 1Panel 部署。保留旧探针，测试与竞赛环境未改动。基于学校原有 33916be 镜像更新 API 程序与 WebVPN 双端静态资源。运行镜像为 `four-check-api:0.5-144c9469-observe` 和 `four-check-web:0.5-144c9469-observe`。无迁移，PostgreSQL 与 MinIO 未重建。

OpenObserve v1.3.0 和 Collector 0.140.0 由独立 Compose 工程管理。控制台仅监听回环地址，保留 14 天，未设置硬容量配额。日志每小时检查，20 MB 轮转并保留 3 份。采集目录限部署账号访问，挂载日志使用部署账号组。主站依赖 compose.override.yaml，后续升级须同步修改其中的镜像标签。回退时停用该覆盖文件，从 observability/backup 恢复原网关配置并按原编排重建 API、Web。

隔离 smoke.py 通过。上线后 API、Web 健康，两端首页、存活和就绪返回 200，匿名身份查询 401，模拟两端上报 204，非法事件 400。38 个诊断 ID 的合成请求中查到关联网关、API 日志与采样追踪，两个应用的事件均可回查。真实角色操作、浏览器经 WebVPN 的实际采样、容量增长及轮转后持续采集待验收。

[飞书发布记录](https://acna9bso0eml.feishu.cn/wiki/UrU3wf8uPiW9ZzkK89gcal99n4c) 待用户重新授权补写。

2026-12-27 00:42:54（北京时间）已向核对后的日常管理系统 leader 群发送说明，消息 ID 为 `om_x100b7dcaa620e4acb48d08afa916316`。仅需补写并回读 Wiki。
