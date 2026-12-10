# 模块页：领卡

`POST /v1/tasks/claim` 把一张 `ready` 任务唯一地交给一个 worker 并起租约。

## 三条硬约束

1. **只派当前阶段**：选卡 SQL join 阶段并要求 `project_stages.status = 2`（`internal/store/v3/task.go#project_stages`）。
2. **单写者**：写池 1 连接 + `BEGIN IMMEDIATE`（`internal/store/store.go#BEGIN IMMEDIATE`），读池 `query_only`；不要新开写连接，不要事务外写库。
3. **只领声明过的 kind**：没声明过的 kind 回 `204`，不是错误；平台类型 `orchestrate` / `settle` 不进阶段白名单。

## 并发用例守唯一性

多个 goroutine 抢同一张卡必须恰好一个赢。放宽 `status` 条件后该用例必须变红，否则等于没测。

## 三条禁令

- 加业务判断 → 事务变长、写池排队。
- 去掉阶段 join → 回退过的阶段被重派。
- 加缓存 → 两个 worker 可能拿到同一张卡。

入口：`internal/store/v3/task.go#FROM tasks`、`api/openapi.yaml#/v1/tasks/claim`。