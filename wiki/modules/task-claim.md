# 模块页：领卡（task claim）

**职责**：把一张 `ready` 任务原子地、唯一地交给某一个 worker，并起租约。

**不做什么**：不判断业务该不该做（那是阶段与依赖的事），不创建任务，只在成功这一次把状态写成 `in_progress`。

## 三条硬约束

1. **只派当前阶段的任务**。选卡 SQL 必须 join 阶段并要求 `project_stages.status = 2`（`open`）；阶段还是 `pending`（被回退让位）或已 `done` 的任务不可领。锚点：`internal/store/v3/task.go#project_stages`。
2. **单写者**。写池固定 1 连接，事务用 `BEGIN IMMEDIATE`（锚点：`internal/store/store.go#BEGIN IMMEDIATE`）；读池 `query_only=1`。不要新开写连接，也不要在事务外写库。
3. **只领自己声明过的 kind**。worker 心跳没声明过的类型，`claim` 答 `204`，这不是错误。平台类型 `orchestrate` / `settle` 不进任何阶段白名单，也不参与「阶段还有未完成业务任务」的判定。

## 为什么并发测试是那个形状

`internal/store` 的并发用例是「20 个 goroutine 抢 1 张卡，必须恰好 1 个赢」。它守的不是性能，是**唯一性**：把选卡 SQL 的 `AND t.status = 1` 放宽，这个用例必须变红，否则等于没有测试。

## 改这里的风险

- 在 claim 里加业务判断 → 事务变长，写池排队，全平台吞吐下降。
- 把阶段 join 去掉 → 回退过的阶段会被重新派单，业务上表现为「已经做完的活又被做一遍」。
- 给 claim 加缓存 → 两个 worker 可能同时命中缓存拿到同一张卡。

## 入口

`internal/store/v3/task.go#FROM tasks`（选卡 SQL）、`internal/app`（事务边界）、`api/openapi.yaml#/v1/tasks/claim`（对外契约）。