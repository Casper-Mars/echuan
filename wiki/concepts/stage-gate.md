# 概念页：阶段闸门

项目 = 一条需求；阶段是闸门；任务是闸门里的内容。一个项目**同时只有一个** `open` 阶段。

## 唯一性靠索引，不靠代码自觉

`ux_project_stages_open` 是部分唯一索引，条件 `WHERE status = 2`（锚点：`migrations/0004_stage_layer.sql#ux_project_stages_open`）。这意味着「两个阶段同时 open」在数据库层就不可能，绕过它的代码会直接撞唯一约束。

## 「当前阶段」不是一个字段

没有 `current_stage_id` 这种东西，也不该有：当前阶段 = 查 `status = open` 的那一条。两个真相必然打架，所以只留一个。

## UI 上的第四态是派生的

阶段在库里只有三态：`pending`(1) / `open`(2) / `done`(3)。前端看到的「已退回」**不落库**，它是 `pending` + `notes` 里有 `suspended` 条目推导出来的。改这一段要同时改前端推导逻辑，别往库里加第四态。

## 任务状态由服务端推导

客户端只能提交**意图**（`claim` / `report` / `decide` / `renew`，项目的 `close` / `reopen`，阶段的 `settle` / `advance` / `rollback`），不能直接写 `status`。目标状态由白名单推导，合法边集中在 `internal/domain/project.go#projectTransitions`，表外组合一律 `409 invalid_state`。

两个容易混淆的地方：

- 任务决策只有一个入口：`POST /v1/tasks/decide` 的 `approve` / `reject`（`reject` 必须带 `reason`）；`approve` **不再派生下游任务**。
- 结算任务不走评审：交付即 `done`，对它调 `decide` 是 `409 settle_no_review`。推进 / 回退是人的动作，agent 侧没有对应工具。