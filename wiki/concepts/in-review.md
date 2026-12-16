# 概念页：在审卡（可改 / 可重交 / 按版本通过）

`in_review` 是唯一「没有持卡人、还继续收新版本」的状态。三条口径：**内容能改、产出物能重交、通过按 `material_id` 绑住评审人读的那一版**。三条都不加状态、不加端点、不加事件类型。

## 改内容：PATCH 的状态门含 `in_review`

`PATCH /v1/tasks` 只写传入的 `title` / `description_md` / `context_md` / `priority`，状态门是 `pending` / `ready` / `in_review`（`internal/store/v3/lifecycle.go#UpdateTaskContent`）；`in_progress` 与终态（`done` / `failed` / `cancelled`）命中 0 行，答 `409 conflict`。

改内容**不是状态迁移**：状态、租约三列、已挂的输出一个都不动，只有 `update_time` 前移。审核中要改字就走这里，别拿 `reject` 换一次编辑权——那会走回 `ready → claim`、`attempt` 再涨一轮的老路。

## 重交：report 的 `in_review` 分支

`POST /v1/tasks/report` 的 `lease_id` 是**按状态**要求的，不是按请求：先读任务、再判 `lease_id`（`internal/app/v3/service.go#Report`）。

| 卡的状态 | `lease_id` | 结果 |
|---|---|---|
| `in_progress` | 匹配当前租约 | 交付：追加输出、转 `in_review`、清租约三列与 worker 指针 |
| `in_progress` | 缺 | `400 invalid_argument`（`details.field=lease_id`）：畸形请求，不是租约冲突 |
| `in_progress` | 不匹配 | `409 lease_lost` |
| `in_review` | 空 | **重交**，见下 |
| `in_review` | 非空 | `409 lease_lost`（刻意的：老客户端拿旧租约重试交付，不许静默变成新版本） |
| `pending` / `ready` / `done` / `failed` / `cancelled` | 任意 | `409 lease_lost` |

**结算卡这一支的码不一样（已知差异）**：状态判完之后、按 `task.Kind` **先**进 settlement 分支（`internal/app/v3/gate.go#reportSettle`），那里的租约拒绝是 `ErrLeaseLost` 经 `internal/app/v3/errors.go#Translate` 变成 `conflict()`，也就是 **`409 conflict` 而不是 `lease_lost`**——所以表里「不匹配」与「其余状态」两行对结算卡给出的是 `conflict`。只有两道状态判（在 kind 之前）的两个格子保住共享码：结算卡 `in_progress` 缺 `lease_id` 仍是 `400 invalid_argument`；结算卡 `in_review` 带租约仍是 `409 lease_lost`（但结算卡交付即 `done`、永远不进 `in_review`，这一格现实不可达）。

重交那一支（`internal/store/v3/lifecycle.go#ReportTaskWithOutput`）只做四件事：追加一行 `role=output` 附件、`update_time` 前移、写一条 `reported` 事件（`detail_json` 带 `resubmitted:true` 与新 `material_id`，`actor` 取 `X-Actor`）。这个函数只返回 `error`，任务对象是 `Service.Report` 末尾再读一次给的。**状态留在 `in_review`、租约三列仍 NULL、`attempt` 不变。**

### 为什么走 report 而不新开端点

- 触发条件是「请求 + 状态」一起定的（该不该带 `lease_id` 取决于这张卡的状态），不是新字段；report 本来就带 `material_id`，语义就是「再交一版输出」。
- 新端点要落四处接线（`internal/api/router_v3.go#routeSpecsV3`、`api/openapi.yaml`、handler、`cmd/echuan/main.go` 的 `api.NewRouterV3` 调用点）+ 契约测试 + kit 新工具，超本单量级。`POST /v1/tasks/attach` 零改动能改掉最新输出，但它**没有状态门、没有交付语义**（不写 `reported` 事件、不判这张卡该不该收这一版；它照样校验 owner 二选一、`material_id` 存在、`role` 合法），所以只能当兜底，不能当结论。
- 代价：重交**不幂等**，每次调用追加一版，网络重试会多一版（与交付一致）。

### 为什么重交不消耗 `attempt`

`attempt = attempt + 1` 只在 claim 的那笔 `UPDATE` 里（`internal/store/v3/task.go#ClaimTask`），含义是「这张卡被领了几轮」；`max_attempts`（默认 3）是给 worker 反复失败的预算。重交不重新领卡、不产生租约，若它也涨 `attempt`，几轮文案修改就把重试预算吃光——那正是「驳回 → 回 ready → 重领 → 再交」这一圈要消掉的东西（`internal/store/v3/report_resubmit_test.go#TestReportResubmitKeepsInReview` 钉住：状态仍 `in_review`、`attempt` 不变）。

### 为什么重交后状态留在 `in_review`

- 没有「已有评审动作」可作废：`gate_decisions` 只在 `internal/store/v3/task.go#DecideTask` 里写，而任何一次决策都会把卡带出 `in_review`（approve → `done`，reject → `ready`）。
- 自动回 `ready` 等于把要消掉的那一圈搬回来：重领卡、`attempt+1`。
- 平台没有「评审人已打开」这个事实可依据，做不到冻结重交；不一致由 `approve` 的守卫在**通过那一刻**兜住。
- 代价：评审人要刷新才看到新版——旧页面点通过吃 `409 invalid_version`，Web 现有逻辑是显示服务端 message + 重拉详情；IM 卡片等下一个轮询 tick（按附件指纹 patch）。

## 通过：approve 绑定被评审的那一版

`approve` 带的 `material_id` 就是评审人读的那一版，`gate_decisions.material_id` 记它。守卫在 decide 的同一笔事务里，比对的是该卡「当前正文输出」（`role=output`、`material.kind` 1–4、`attachments.id` 最大，与 `internal/store/v3/attachment.go#LatestOutput` 同口径），实现在 `internal/store/v3/task.go#checkApprovedMaterial`：

- 卡有正文输出而 `approve` 没带 `material_id` → `400 invalid_argument`（`details.field=material_id`），哨兵是 `internal/store/v3/models.go#ErrReviewMaterialRequired`；
- 带的不是当前正文输出 → `409 invalid_version`，哨兵是 `internal/store/v3/models.go#ErrReviewMaterialStale`，消息里给出当前那版的 `material_id`；
- 没有正文输出的历史 `in_review` 卡：不守卫、不要求 `material_id`；`reject` 一律不守卫。

两个哨兵都在 `internal/app/v3/errors.go#Translate` 里映射。比对在事务内：先落库的重交会让 approve 变成 `invalid_version`，后到的重交随事务回滚，不会出现「批了没人看过的那一版」；与 `LatestOutput` 同口径由 `internal/store/v3/decide_guard_test.go#TestApproveGuardFollowsLatestOutput` 钉住。

### 为什么用 body 里的 `material_id`，而不是 `If-Match`

- 要回答的问题是「我评审的那一版还在不在」，不是 HTTP 条件写 / ETag 语义。`material_id` 恰好是前端已经在传的值，业务编号稳定、`GET /v1/tasks` 不用加响应头、契约面不变，守卫落在一笔事务里。
- `If-Match` 要动 GET 响应头、前端发头、契约与 kit，超本单量级；**本单明确不实现 `If-Match`**，服务端也不读版本请求头。查过没有外部消费方依赖它（平台从来没读这个头），所以结论是改文档而不是实现它。
- 别再把这条写回「平台校验 `If-Match`」：写了必然与实现打架。

## 别碰哪儿

- 不加状态、不加事件类型：`task_events.event` 有 `CHECK (event BETWEEN 1 AND 11)`（`migrations/0001_init.sql` 建表处），加值等于一次迁移；重交复用 `reported` + `detail_json.resubmitted`。
- 不给重交加鉴权：`in_review` 没有持卡人，能留痕的只有 `X-Actor`——它是声明，不是凭证，平台没有认证。
- 免审类型永远不进 `in_review`：结算卡交付即 `done`、结果写在阶段行，`skipReview: true` 的类型（出厂配置里的 orchestrate）交付即完，所以「`in_review` 重交」对它们不可达。**真实可达的是它们 `in_progress` 那一次交付**：租约不对时结算卡落 settlement 分支答 `409 conflict`（见上面那行注脚），免审类型走 `internal/store/v3/lifecycle.go#ReportTaskWithoutReview` 的租约守卫答 `409 lease_lost`。
- 改 `LatestOutput` 的口径，就必须同步改 `checkApprovedMaterial`：它故意不调 `LatestOutput`——守卫要把「没有输出」当「不守卫」，且 409 要给出业务编号。
