# 概念页：阶段闸门

一个项目同时只有一个 `open` 阶段；阶段是闸门，任务是内容。

## 唯一性靠索引

`ux_project_stages_open` 是部分唯一索引 `WHERE status = 2`（`migrations/0004_stage_layer.sql#ux_project_stages_open`）。两个阶段同时 open 在库层不可能。

## 没有「当前阶段」字段

当前阶段 = 查 `status = open` 那一条。不要加指针字段，两个真相必然打架。

## UI 第四态不落库

库里只有 `pending` / `open` / `done`；「已退回」= `pending` + `notes` 有 `suspended`，前端推导。改这里要同步改前端。

## 状态由服务端推导

客户端只提交意图（`claim`/`report`/`decide`/`renew`、项目 `close`/`reopen`、阶段 `settle`/`advance`/`rollback`），不写 `status`。任务状态迁移的执行点在 `internal/store/v3`（按当前 status 的条件更新或先读后判，如 `internal/store/v3/task.go#ClaimTask`，判不过即 `internal/store/v3/models.go#ErrInvalidTransition`）；`internal/domain/taskstate` 是规则副本、当前没有调用点（issue 278），且与执行点不完全一致——`in_review → failed` 只在副本里成立，`in_progress → done` 与 `in_progress → ready` 只在 store/v3 里成立；项目只有 `open`/`closed` 两态，阶段三态由部分唯一索引与 app 层约束保证。表外组合一律 409，但 `code` 依错误类型而定：任务链路的非法迁移（`storev3.ErrInvalidTransition` → `internal/app/v3/errors.go` 的 `conflict()`）是 `conflict`；`invalid_state` 只由 `domain.InvalidStateError` 产生（`internal/api/errors.go` 的单列分支，当前只有 IM 卡片动作在用），两者同为 409、`code` 不同。

- `decide` 是任务唯一决策入口；`approve` 不派生下游任务。
- 结算任务不走评审：交付即 `done`，调 `decide` 是 `409 settle_no_review`。

## 在审卡：改内容与重交都不是状态迁移

`in_review` 上开的两扇小门都**不动状态**，所以上面的迁移白名单不变：`PATCH /v1/tasks` 只写内容列（状态门含 `in_review`，`in_progress` 与终态仍 `409 conflict`）；`POST /v1/tasks/report` 在 `in_review` 且不带 `lease_id` 时是**重交**——追加一版输出、状态留在 `in_review`、不消耗 `attempt`（`internal/store/v3/lifecycle.go#ReportTaskWithOutput`）。别为「审核中改字 / 换一版」去加状态或加一次迁移。

## approve 的版本绑定

`approve` 记的是评审人读的那一版，守卫走**请求体的 `material_id`**（服务端不读版本请求头，本单**不实现 `If-Match`**）：`material_id` 必须是该卡当前正文输出，缺 → `400 invalid_argument`，不是当前版 → `409 invalid_version`（消息里给出当前那版），比对在 decide 同一笔事务内（`internal/store/v3/task.go#checkApprovedMaterial`）。`reject` 不守卫，没有正文输出的历史卡也不守卫。细节与「为什么」见 [in-review](in-review.md)。