# 运维页：Worker 注册与领卡

契约只有四个动作：心跳、领卡、续租、报告。**心跳即注册**，没有单独注册接口。

## 心跳 `POST /v1/workers/heartbeat`

`worker_id` 必填且由客户端生成，成功回 `204` 空体，注册结果只能靠 `GET /v1/workers` 复核。三个字段都是整体替换：

- `kinds`：不传 = 清空能力清单，之后领不到卡。
- `metadata`：不传写成 `{}`，不合并。
- `worker_name`：独立字段、不进 metadata，省略即清空。

心跳不派卡、不改占用；持卡事实只由 `current_task_id` 表达（`internal/api/router_v3.go#/v1/workers/heartbeat`）。

## 时效

`presence`（active / offline）由服务端按 `last_seen + worker_ttl` 推导，客户端不得自设阈值。`worker_retention` 必须严格大于 `worker_ttl`，否则启动失败（`internal/platform/config.go#ECHUAN_WORKER_TTL`）。

后台 `Reclaimer` 每 30s 一轮，固定顺序：回收过期租约 → 释放悬空指针 → 按保留期删行。持卡的 Worker 离线也不会被删。

## 领卡 `POST /v1/tasks/claim`

条件：kind 匹配 + `ready` + 项目 `open` + 依赖全 `done`，按 `priority DESC, id ASC` 取一条（`internal/store/v3/task.go#ClaimTask`）。

| 结果 | 含义 |
|---|---|
| `200` | 拿到卡，转 `in_progress`、`attempt+1`、写租约 |
| `204` | 没卡可领（空队列 / kind 不匹配 / 项目关闭 / 依赖未清），不是错误 |
| `409` 含「未注册」 | 先心跳再领 |
| `409` 含「已持卡」 | 一个 Worker 同时只持一张卡，先报告结清 |

claim 的 409 全是 `code=conflict`，原因只能读 message；阶段闸门的 409 各有独立 code。这个不对称是既定口径。

## 租约与结清

- 续租 `POST /v1/tasks/lease`：`lease_id` 不变，只延到期时间；`lease lost` 后旧结果不能再提交。
- 报告 `POST /v1/tasks/report` 的 `lease_id` **按状态**要求，不是按请求（先读任务再判，见 `internal/app/v3/service.go#Report`）：
  - `in_progress` 交付：`lease_id` 必填且匹配 → 转 `in_review`、释放租约与 worker 指针；缺 `lease_id` 是 `400 invalid_argument`（`details.field=lease_id`），不匹配是 `409 lease_lost`。
  - `in_review` 且**无** `lease_id` = **重交**：追加一版 `role=output` 附件，**状态不动、仍在 `in_review`、租约三列仍 NULL、不消耗 `attempt`**，写一条 `reported` 事件（`detail_json` 带 `resubmitted:true`，`actor` 取 `X-Actor`）。不必走「驳回 → 重领 → 再交」（`internal/store/v3/lifecycle.go#ReportTaskWithOutput`）。
  - `in_review` 带 `lease_id` → 仍 `409 lease_lost`（刻意的：老客户端用旧租约重试交付不会静默变成新版本）；其余状态 `pending` / `ready` / `done` / `failed` / `cancelled` 一律 `409 lease_lost`。
  - **结算卡除外**：`task.Kind` 是结算的类型在两道状态判之后**先**进 settlement 分支，所以它的**租约不匹配**、以及其余状态的租约拒绝都是 `409 conflict`（不是 `lease_lost`）；只有「`in_progress` 缺 `lease_id` 仍 `400`」「`in_review` 带租约仍 `409 lease_lost`」这两个在 kind 之前判的分支保住共享码——结算卡交付即 `done`、永远不进 `in_review`，后一格不可达（`internal/app/v3/gate.go#reportSettle`）。
  - 重交为什么不消耗 `attempt`、为什么状态留在 `in_review`、以及 `X-Actor` 只留痕不鉴权，正文在 [in-review](../concepts/in-review.md)——本页只留运维操作口径，不写第二份不变量正文。
- **没有单任务取消/失败路由**：停一张在跑的卡只能 `POST /v1/projects/close?force=1`。