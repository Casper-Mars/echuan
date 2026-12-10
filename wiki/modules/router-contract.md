# 模块页：路由与契约联动

**职责**：让「服务端实现了什么」和「对外承诺了什么」永远一致。

## 新增端点必须同时改四处

1. `internal/api/router_v3.go#routeSpecs`：路由表与元数据。
2. `api/openapi.yaml`：接口契约，唯一权威。
3. 对应 handler，并在 `NewRouter` 里挂进 `handlers[...]`。
4. 把依赖 / handler 传给 `cmd/echuan/main.go#api.NewRouter` 的调用点。

## 漏了会怎样（本仓库最贵的坑）

| 漏哪儿 | 表现 | 谁抓得到 |
|---|---|---|
| ① 或 ② | `make contract` 变红 | 契约测试 |
| ③ | 启动即 panic `api: route ... has no handler` | 进程起不来，很响 |
| ④ | **不 panic**，路由被 `enabled[service]` 静默跳过，运行时 404 | **没人**——`make contract` 只比对 `routeSpecs` ↔ `openapi.yaml`，不读 `main.go` |

所以新增端点后，除了 `make build && make test`，一定手动打一次那个路径；返回 404 而路由表里明明有，就是第 ④ 处漏了。

## 接口约定里最容易写错的几条

- 列表与详情**共用同一路径**，`?id=` 选详情；一个 `method+path` 只算一个 operation。
- 错误体固定四字段 `{code, message, details[], request_id}`；`details` **永远是数组**，没有明细时是 `[]` 而不是 `null`；响应体里的 `request_id` 与 `X-Request-Id` 响应头是同一个值。
- 评审类接口用 `If-Match` 做乐观并发：缺失或格式错 → `400 invalid_argument`，版本过期 → `409 invalid_version`。
- 中间件顺序固定（外→内）：`Recover → RequestID → UnifiedErrors → AccessLog → Timeout(30s)`，见 `internal/api/middleware.go#UnifiedErrors`。改顺序会改变错误体形状。
- `X-Actor` 是**身份声明，不是认证**。平台没有鉴权，别把它当安全边界用。