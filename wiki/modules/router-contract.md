# 模块页：路由与契约

一次端点改动要同时落四处，缺哪处后果不同：

| 改哪儿 | 缺了会怎样 | 谁抓得到 |
|---|---|---|
| ① `internal/api/router_v3.go#routeSpecsV3` ／ ② `api/openapi.yaml` | `make contract` 变红 | 契约测试 |
| ③ handler + 在 `NewRouter` 里挂进 `handlers[...]` | 启动 panic `route ... has no handler` | 起不来 |
| ④ 传给 `cmd/echuan/main.go#api.NewRouter` 的调用点 | 被 `enabled[service]` 静默跳过，运行时 404 | **没人**（contract 不读 main.go） |

新增端点后必须手动打一次路径：404 而路由表里有，就是漏了 ④。

## 接口易错项

- 列表与详情共用路径，`?id=` 选详情；一个 method+path 算一个 operation。
- 错误体四字段；`details` 永远是数组（无明细写 `[]`），`request_id` 与 `X-Request-Id` 同值。
- 评审接口（`decide`）的版本守卫走**请求体的 `material_id`**：`approve` 且卡有正文输出时，缺失 → `400 invalid_argument`（`details.field=material_id`），带的不是当前正文输出 → `409 invalid_version`（消息里给出当前那版 `material_id`）；`reject` 不守卫（`internal/store/v3/task.go#checkApprovedMaterial`）。**本单不实现 `If-Match`**：服务端不读版本请求头，评审的版本不对一律以 `material_id` 守卫的结果（400 / `409 invalid_version`）为准。口径与「为什么」见 [in-review](../concepts/in-review.md)。
- 中间件顺序固定：`Recover → RequestID → UnifiedErrors → AccessLog → Timeout(30s)`（`internal/api/middleware.go#UnifiedErrors`），改顺序会改变错误体形状。
- `X-Actor` 是身份声明，不是认证；平台没有鉴权。