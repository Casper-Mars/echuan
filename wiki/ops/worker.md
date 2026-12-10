# 运维页：Worker 注册与领卡

Worker（执行 agent）与平台的契约只有四个动作：心跳、领卡、续租、报告。**心跳即注册**，没有单独的注册接口。

## 心跳：`POST /v1/workers/heartbeat`

`worker_id` **必填且由客户端生成**（服务端不再生成也不下发），响应 `204` 空体——注册成功与否只能靠 `GET /v1/workers` 复核。

三条整体替换，容易踩：

- `kinds` 每次整体替换，**不传 = 清空能力清单**，之后领不到任何卡。
- `metadata` 同样整体替换，不传写成 `{}`，不是在旧值上合并。
- `worker_name` 独立字段、不进 metadata，省略等于清空。

心跳**不派卡**、不改占用：持卡事实只由 `current_task_id` 表达（见 `internal/api/router_v3.go#/v1/workers/heartbeat` 与清理规则）。所以「心跳在、卡没了」不是心跳干的。

## 时效：`worker_ttl` 是唯一过期判据

`presence`（`active` / `offline`）由服务端按 `last_seen + worker_ttl` 推导，客户端不得用自己的阈值猜。`worker_retention` 必须严格大于 `worker_ttl`，否则启动失败（`internal/platform/config.go#ECHUAN_WORKER_TTL`）。

后台 `Reclaimer` 每 30s 一轮，固定顺序三件事：回收过期租约（放回 `ready`，次数用尽转 `failed`）→ 释放悬空指针 → 按保留期删行。**持卡的 Worker 哪怕离线也不会被删**，先等租约回收。

## 领卡：`POST /v1/tasks/claim`

派卡条件是 kind 匹配 + `ready` + 项目 `open` + 依赖全 `done`，按 `priority DESC, id ASC` 取一条（`internal/store/v3/task.go#ClaimTask`）。

| 结果 | 含义 |
|---|---|
| `200` | 拿到卡，转 `in_progress`、`attempt+1`、写租约 |
| `204` | 没卡可领（队列空 / kind 不匹配 / 项目关闭 / 依赖未清）——**不是错误**，退避重试 |
| `409` message 含「未注册」 | 从没心跳或已过保留期被清理：先心跳再领 |
| `409` message 含「已持卡」 | 一个 Worker 同时只持一张卡：先报告结清 |

claim 的 409 全部是 `code=conflict`，**具体原因只能读 message**；而阶段闸门的 409 各有独立 code。这个不对称是设计选择，别去统一它。

## 租约与结清

- 续租 `POST /v1/tasks/lease`：`lease_id` 不变，只延到期时间；租约丢了（`lease lost`）旧结果不能再提交。
- 报告 `POST /v1/tasks/report`：转 `in_review`，释放租约与 worker 指针。
- 验收 `POST /v1/tasks/decide`：`approve` 直接 `done` 且**不再派生下游任务**（下一阶段干什么由编排 agent 在阶段进入时决定）；`reject` 必须带 `reason`。
- **没有单任务取消/失败路由**：要停一张在跑的卡，只能 `POST /v1/projects/close?force=1` 把项目整体关掉并批量取消。

## 权威在哪

完整配置表、错误码全集、观察与清理的 SQL 巡检、验收脚本在 `docs/worker-ops.md`（658 行）。本页只留改代码/排障时最先要用的那几条。