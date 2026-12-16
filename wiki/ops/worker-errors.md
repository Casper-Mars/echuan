# 运维页：Worker 错误码与巡检

主流程见 [worker](worker.md)。本页是处置用的三张表。

## 错误码

所有错误响应统一 `{code, message, details[], request_id}`，并带 `X-Request-Id`。

这个 `request_id` 会到界面上：全局项目列表（侧栏「项目」那一屏）的列表错误条在主文案之后显示「请求标识 <id>」。用户报错时按它 grep 该实例的 access log，同一行里还有 `method` / `path` / `status`，能对上就是那一次请求。错误体里没有 `request_id`（旧版本窗口 / 非 JSON 错误体 / 空串 / 不是可见 ASCII）时错误条回到原样，不显示这一段。这条链路在前端的落点见 [projects-all](../modules/projects-all.md)；「哪些值可以贴到界面上」的判定写在 `web/src/lib/request-id.ts#requestIdOf` 的注释里。

| HTTP | code | 场景 | 处置 |
|---|---|---|---|
| 400 | `invalid_argument` | 字段缺失/类型错/未知字段、枚举非法、驳回不带 `reason`、心跳缺 `worker_id`、`approve` 缺 `material_id`（`details.field=material_id`）、`in_progress` 的报告缺 `lease_id`（`details.field=lease_id`） | 改请求，别重试原 body |
| 400 | `platform_kind` | 手建 `orchestrate`/`settle` | 平台类型只由平台在阶段转移时建 |
| 409 | `conflict` | 租约丢失（**续租** `POST /v1/tasks/lease` 走这条）、**结算卡的 `report` 租约拒绝**（settlement 分支答这条，已知差异）、非法任务迁移、未结清关闭、claim 时未注册或已持卡 | **原因只能读 message**，再决定重新领卡还是先心跳 |
| 409 | `lease_lost` | `report` 的租约拒绝（**结算卡除外**：结算卡走 settlement 分支，答 `conflict`）：`in_progress` 租约不匹配、`in_review` 带 `lease_id` 重交、`pending` / `ready` / `done` / `failed` / `cancelled` 上报，另有免审类型的同类拒绝 | 别原样重试；审核中重交要把 `lease_id` 去掉，凭 code 区分就够，不用读 message |
| 409 | `invalid_version` | `approve` 带的 `material_id` 不是该卡的当前正文输出（评审期间被重交过） | 刷新任务重读最新输出，按消息里给的那版 `material_id` 重新通过；`reject` 不受此限 |
| 409 | `settle_invalid` | 结算正文非法/缺 `handoff_md`/阶段解析不到 | 用**同一个 `lease_id`** 重交，不要重新领 |
| 409 | `settle_required` / `settle_no_review` | 推进前没结算 / 对结算任务调 decide | 先派结算；结算不走评审 |
| 409 | `review_not_required` | 对免审类型调了 `decide` | 该类型交付即完结 |
| 409 | `stage_not_open` / `stage_not_done` / `stage_has_open_cards` / `no_open_stage` / `kind_not_in_stage` | 阶段状态不允许 | 重读 `/v1/stages` 与白名单，别原样重试 |
| 404 | `not_found` | 对象不存在；未注册的 `/v1` 路径（含已删的旧路由） | 查语义或改路径 |
| 413 | `too_large` | 物料超 `material_max_bytes`（20 MiB） | 缩小物料 |
| 204 | — | claim 无卡、心跳/关闭/重开/删除成功 | 都不是错误 |

心跳只回 204 或 400，**永远不返回 409**。

表里 `lease_lost` / `invalid_version` / `approve` 缺 `material_id` 这几行的口径与「为什么」（重交为什么走 report、为什么不消耗 `attempt`、为什么按 `material_id` 绑定被评审版本而不是 `If-Match`）正文在 [in-review](../concepts/in-review.md)，本页只留处置列，不写第二份不变量正文。

## 「看板有卡，claim 却 204」

派卡只看三件事：卡 `ready`、项目 `open`、依赖全 `done`。先跑这两条 SQL（状态码：task 1=pending…7=cancelled，project 1=open 2=closed）：

```sql
-- A：停在 pending（依赖未结清），任何 claim 都看不到
SELECT t.task_id, p.project_id, t.kind, t.title FROM tasks t
  JOIN projects p ON p.id = t.project_id WHERE t.status = 1;

-- B：已 ready 但依赖还没 done
SELECT t.task_id, dep.task_id AS waiting_on, dep.status AS waiting_status FROM tasks t
  JOIN task_deps d ON d.task_id = t.id JOIN tasks dep ON dep.id = d.depends_on_task_id
 WHERE t.status = 2 AND dep.status <> 5;
```

推进 `waiting_on`，**不要手工改下游卡状态**。B 为空还 204，再看项目是否 `closed`、以及该 worker 的 `current_task_id` 是否还挂着旧卡。

## 端到端验收

`make e2e`（`scripts/e2e-worker.sh`）建临时目录 + 随机端口 + 独立配置，跑 9 步：临时环境 → 建项目物化阶段 → 两 worker（业务 + 编排）→ 编排任务派单隔离 → 结算 → 推进 → 回退 → 租约与派单 → 重启/关闭/保留期。每步恰好一条 `PASS`，脚本自己按「九步 × 一条」自查。

要等保留期，完整一轮约 70s；依赖 `bash`/`go`/`jq`/`curl`。

## 两条已上线的行为变化

- **`presence` 由服务端推导**：最后一次心跳超过 `worker_ttl`（默认 45s，严格大于）即 `offline`。以前各看板按 90s 自己算，现在 45–90s 区间会提前翻成过期——不是掉线，是口径统一。只认 `presence`，别再用 `last_seen` 自己算。
- **未注册的 worker claim 直接 409**（不是 204）：先心跳再领卡。插件每轮心跳会自动重注册，宿主侧等下一轮即可，不要硬重试 claim。