# AGENTS.md

> 本文档最近一次与代码核对：2026-12-16 @ `dfbc8c7`（核过：目录结构、配置校验编号（R1–R18，依据 `internal/platform/flow_yaml.go` 的 R18）、§3 常用命令与 Makefile 目标、§5 不变式 7（改内容与重交不是状态迁移）、§7 的 decide 版本守卫口径、§9 测试地图（含 in_review 相关改动与 decide 版本守卫用例）与 CI 门禁、`api/openapi.yaml` 的 PATCH / report / decide 三段；死代码与静态检查的实测条数写在 `wiki/pitfalls/v2-dead-code.md`）

面向在本仓库工作的 AI 编码代理与开发者。**先读这一份**，再去翻设计文档。

## 1. 这是什么

驿传平台（echuan）：单机协作平台，产品 → 项目 → 阶段 → 任务。
阶段是闸门（`pending`/`open`/`done`，一个项目同时只有一个 `open`），任务是它的内容；
两个**平台任务类型**（`orchestrate` 编排 / `settle` 结算）由平台在阶段转移时创建，只派给声明了它们的编排 agent。
形态是「带事务的队列 + 一份版本化的文档库」。

**项目只是容器**：需求、方案、拆解、开发都是任务，产出物料（material），附件走 `POST /v1/tasks/attach`。
物料本身不记归属，归属由持有方声明（`attachments` 行的 `role=input/output`）。
旧的「项目携带需求 + 多份独立方案 + 资料包」模型（`/v1/specs`、`/v1/projects/package`、`project_specs` 表）已移除，不要再按它对接。

技术栈（有意保持窄）：

- **Go 1.26**，只用标准库 `net/http`，无第三方 router / ORM / 日志库（日志用 `log/slog`）
- **SQLite**，纯 Go 驱动 `modernc.org/sqlite`，WAL，单写者
- **React 18 + Vite 6 + TypeScript**，构建产物经 `go:embed` 打进二进制
- 交付形态：一个静态二进制，启动即 Web 服务

## 2. 目录结构

| 路径 | 职责 |
|---|---|
| `cmd/echuan/` | `main.go`：配置 → 日志 → 建目录 → 开库并迁移 → 装配服务 → 监听 → 信号优雅退出（10s） |
| `internal/api/` | HTTP 层：路由表、中间件链、错误契约、各端点的编解码 |
| `internal/app/` | 用例编排与**事务边界**：顶层 product / material，其余在 `app/v3/`（service / project / stage / worker / gate / claim_envelope / notify / auto_settle） |
| `internal/domain/` | 纯逻辑，无 IO：状态机、决策合法性、领域错误 |
| `internal/store/` | SQLite：写池 1 连接、读池 N 连接、迁移执行、就绪检查 |
| `internal/material/` | 内容寻址对象存储：`objects/<sha 前 2 位>/<sha256>` |
| `internal/inbox/` | 待办推导（待评审项目 + 待决策任务） |
| `internal/contract/` | 契约校验：`routeSpecs` 与 `api/openapi.yaml` 的 operation 集合必须一致 |
| `internal/platform/` | 配置加载（YAML + 环境变量）+ 任务流程定义（`flow` 段、R1–R18 启动校验、内置默认流程、派生卡描述三级解析）、日志、时钟、版本注入 |
| `internal/web/` | 前端嵌入点（`//go:embed dist`） |
| `web/` | 前端源码；`make web` 构建后同步到 `internal/web/dist` |
| `migrations/` | SQL 迁移，`//go:embed` 打包（README 不打包） |
| `api/openapi.yaml` | 接口契约，与路由表强校验 |
| `configs/echuan.yaml` | 配置样例（含 `flow` 段）；服务默认读 `./echuan.yaml`（`-config` 可指定），文件不存在则全部走默认值。容器用 `configs/echuan.container.yaml` |
| `wiki/` | 代码知识层：改哪儿 / 别碰哪儿 / 为什么。入口 `wiki/index.md`；锚点用 `路径 + # + 符号`，`make lint-wiki` 校验 |
| `kit/` | dsh 接入工具包：`dsh-echuan` 插件（TypeScript / Cordis 4，独立 pnpm 包，含自己的 `pnpm-lock.yaml`）。声明 `dsh.bundle.patch` 把自己插进 dsh profile；只依赖平台 HTTP 契约，**不 import 任何 Go 代码**，不参与 Go 构建 |

## 3. 常用命令

```bash
make build      # CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" → ./echuan
make test       # go test ./... -race（全量含竞态检测，首次约 15s）
make lint       # go vet + 死代码门禁（deadcode@v0.54.0）+ staticcheck v0.8.2 基线门禁（未安装/版本不符则已跳过）
make lint-deadcode    # 只跑死代码门禁：deadcode@v0.54.0 扫 ./cmd/echuan，比对 scripts/deadcode-baseline.txt（只降不升）
make lint-staticcheck # 只跑静态检查门禁：staticcheck v0.8.2，比对 scripts/staticcheck-baseline.txt（未安装/版本不符则已跳过）
make contract   # 只跑契约校验：go test ./internal/contract -count=1
make web        # pnpm --dir web build && 同步产物到 internal/web/dist
make fmt        # gofmt -w .
make clean      # 删除 ./echuan
```

Docker（部署唯一形态，细节见 §10）：

```bash
make docker-build   # 构建镜像；收尾全局清理 build cache + 悬空镜像，并打印镜像 size/id
make docker-up      # docker compose up -d（不重新构建）
make docker-down    # 停容器（数据目录保留）
make docker-logs    # docker compose logs -f --tail=100
make docker-size    # 打印运行镜像体积
make docker-clean   # 删本项目容器/镜像并清构建缓存（不动宿主机数据）
```

本地起服务（开发）：

> **本机 8720 / 8721 常被已部署的 `echuan` / `echuan-v2` 容器占用**，直接 `./echuan` 会 `address already in use`；
> 且默认数据目录 `~/.echuan` 可能已有线上数据。开发**一律**用独立端口 + 独立数据目录，
> 两个变量一起给才是完全隔离；不要停线上容器。

```bash
DEV_DIR=$(mktemp -d)
ECHUAN_LISTEN=127.0.0.1:18720 \
ECHUAN_DATA_DIR="$DEV_DIR" \
./echuan

curl -s 127.0.0.1:18720/healthz   # 200 即活
curl -s 127.0.0.1:18720/readyz    # 库可写 + 迁移版本匹配
```

容器停掉、8721 空闲时才用下面这条（`configs/echuan.yaml` 指向 `~/echuan-v2-data`，会读写该目录，别对着线上数据用）：

```bash
./echuan -config configs/echuan.yaml
```

前端热更新：`cd web && pnpm dev`（没有 `make dev`）。`web/vite.config.ts` 把 `/v1`、`/healthz`、`/readyz`、`/version` 的 proxy 硬编码到 `127.0.0.1:8721`，不跟随上面的 18720。

改完代码的验收顺序固定为：`make build && make test`，涉及路由改动再加 `make contract`；
动了 `wiki/` 或改了被锚点引用的文件，再加 `make lint-wiki`（它只查锚点是否还活着，查不出"描述过时"。）

## 4. 配置

优先级：**环境变量 `ECHUAN_*` > 配置文件 > 内置默认值**。默认读 `./echuan.yaml`，文件不存在不报错。
格式只支持 YAML（`.yaml`/`.yml`），传 `.toml` 直接报错。
配置非法（含 `flow` 段的 R1–R18）时启动直接失败，输出 `<路径>:<行号>: <原因>`；`flow` 子树对未知字段是严格的（顶层未知字段仍忽略）。
任务流程、校验规则与派生卡取值顺序见 `wiki/ops/flow-config.md`（决策背景见 `wiki/decisions.md`）。

| 键 | 环境变量 | 默认 |
|---|---|---|
| `listen` | `ECHUAN_LISTEN` | `127.0.0.1:8720` |
| `data_dir` | `ECHUAN_DATA_DIR` | `~/.echuan` |
| `read_pool_size` | `ECHUAN_READ_POOL_SIZE` | `4`（写池恒为 1） |
| `lease_ttl` | `ECHUAN_LEASE_TTL` | `90s` |
| `max_attempts` | `ECHUAN_MAX_ATTEMPTS` | `3` |
| `poll_timeout` | `ECHUAN_POLL_TIMEOUT` | `25s` |
| `review_stale_hours` | `ECHUAN_REVIEW_STALE_HOURS` | `72` |
| `material_max_bytes` | `ECHUAN_MATERIAL_MAX_BYTES` | `20971520`（20 MiB） |
| `log_level` | `ECHUAN_LOG_LEVEL` | `info` |

数据目录布局：`{data_dir}/state.db`、`{data_dir}/objects/`、`{data_dir}/tmp/`。

## 5. 数据不变式（违反即视为 bug，不接受"先合并再修"）

1. **版本链单向往回指。** `materials.previous_material_id` 指向前一版；`materials` 表**没有** `subject_type` / `subject_id`。
2. **归属由持有方声明。** 资料本身不记归属，也没有 `subject_type`/`subject_id`：谁指向它谁就算持有方。唯一持有方是 `attachments` 行（`role=input|output`），它挂在**项目或任务之一**上（`CHECK ((project_id IS NULL) <> (task_id IS NULL))`）；`projects` / `tasks` 都没有 `*_material_id` 列。
3. **表关联用自增 `id`，对外用业务编号。** `product_id`=`APP`、`project_id`=`APP-1`、`task_id`=`APP-1-T0001`、`material_id`=ULID 形态 26 位字符串。
4. **枚举落库一律存整数。** 名字只是代码别名（`taskStatusNames`），**永不持久化**。
5. **SQLite 单写者。** 写池固定 1 连接，`BEGIN IMMEDIATE`；读池 `query_only=1`，只读。不要新开写连接，不要在事务外写库。
6. **时间一律存文本；列集合按表型分三档。** 实体表（`products`/`projects`/`project_stages`/`tasks`/`materials`/`workers`）有 `id`+`create_time`+`update_time`；只追加的事件/日志表（`task_events`/`gate_decisions`/`im_action_log`/`attachments`）**没有** `update_time`；投影表用业务主键（`im_doc` 用 `material_id`，`im_action_log` 用 `idem_key`，`worker_kinds` 用复合主键）。新表按所属档位对齐，别硬套三件套。
7. **状态迁移只有白名单。** 任务状态迁移的执行点在 `internal/store/v3`，都是按当前 status 判定：条件更新写成 `WHERE id = ? AND status = ?`（`ClaimTask`、`promoteDependents`）或 `status IN (…)`（`FailTask`、`CancelTask`），先读后判的是 `DecideTask`、`ResetTask`。表外组合一律 `409`，但 JSON 的 `code` 依错误类型而定：任务链路的非法迁移走 `storev3.ErrInvalidTransition` → `internal/app/v3/errors.go` 的 `conflict()`，`code` 是 `conflict`；`invalid_state` 只由 `domain.InvalidStateError` 产生（`internal/api/errors.go` 里单列的分支，当前生产者是 IM 卡片动作 `internal/im/actions.go`），两者状态码同为 409、`code` 不同。`internal/domain/taskstate` 是规则副本、**当前没有调用点**（缺口记录见 issue #278），且与执行点不完全一致：`in_review → failed` 只在副本里成立（`FailTask` 的守卫只接受 pending/ready/in_progress）；`in_progress → done`（免评审交付、结算任务转 done）与 `in_progress → ready`（租约过期回收）只在 store/v3 里成立。项目只有 `open`/`closed` 两态，阶段三态由部分唯一索引与 app 层约束。**改内容与重交不是状态迁移**：`PATCH /v1/tasks` 只写传入的内容列、状态不动（`pending` / `ready` / `in_review` 可改，`in_progress` 与终态仍 `409 conflict`）；`POST /v1/tasks/report` 在 `in_review` 且不带 `lease_id` 时是**重交**（只对走评审的业务卡成立——结算卡与 `skipReview:true` 的类型交付即 `done`，永远不进 `in_review`；真有卡停在那里，结算卡落到 settlement 分支答 409 `conflict`，免审类型走 `ReportTaskWithoutReview` 答 409 `lease_lost`）——追加一版 `role=output` 附件、状态留在 `in_review`、租约三列仍 NULL、`attempt` 不变，写一条 `reported` 事件（`detail_json` 带 `resubmitted:true`，`actor` 取 `X-Actor`）。一张 `in_review` 卡的「当前正文输出」就是它的评审对象，`approve` 只能落在这版上（守卫见 §7）。
8. **一个项目至多一个 open 阶段。** 由部分唯一索引 `ux_project_stages_open`（`WHERE status = 2`）保证；「当前阶段」一律查 `status = open` 那一条，**不存在**「当前阶段」字段或指针（两个真相必然打架）。
9. **只派当前阶段的任务。** `POST /v1/tasks/claim` 的选卡 SQL 必须 join 阶段并要求 `project_stages.status = 2`（`internal/store/v3/task.go`）；阶段还是 `pending`（回退让其让位）或已 `done` 的任务不可领。
10. **平台类型不可手建。** `orchestrate`（id 5）/ `settle`（id 6）只由平台在阶段转移时创建：`POST /v1/tasks` 必须答 `400 platform_kind`，它们不进任何阶段白名单，也不参与「阶段还有未完成业务任务」的判定；worker 只领自己心跳声明过的 kind（未声明 = `204`）。

## 6. 状态机

项目：`open`（1）· `closed`（2）
阶段（`project_stages.status`）：`pending`（1，没到 / 被回退让位）· `open`（2，进行中，全项目至多一个）· `done`（3，人决定完成）。UI 上的第四态「已退回」是派生：`pending` + `notes` 里有 `suspended` 条目，**不落库**
任务：`pending`（1，依赖未满足）· `ready`（2）· `in_progress`（3）· `in_review`（4）· `done`（5）· `failed`（6）· `cancelled`（7）
任务类型：业务类型 1–4（配置可追加，名字即对外标识）+ 平台类型 5 `orchestrate` / 6 `settle`

规则：

- 客户端**只能提交意图**（任务的 `claim` / `report` / `decide` / `renew`，项目的 `close` / `reopen`，阶段的 `settle` / `advance` / `rollback`），不能直接写 `status`
- 目标状态由服务端按白名单推导；客户端传来的 `status` 一律忽略或拒绝
- 任务决策只有一个入口：`POST /v1/tasks/decide` 的 `approve` / `reject`（`reject` 必须带 `reason`）；`approve` **不再派生下游任务**
- 结算任务不走评审：交付即 `done`，对结算任务调 `decide` 是 `409 settle_no_review`
- 推进 / 回退是**阶段上的人动作**（要求该阶段已有结算结果 / 目标阶段 `done`），agent 侧没有对应工具

## 7. 接口约定

- 列表与详情**共用同一路径**，`?id=` 选详情。所以一个 `method+path` 只算一个 operation：当前 `api/openapi.yaml` 有 28 个 path / 37 个 operation（含 `/healthz`、`/readyz`、`/version`），与 `routeSpecsV3` 逐条对齐。
- 路径只写资源名（`/v1/tasks/attach`），语义参数走 JSON body，标识走 query。
- `X-Actor` 是**身份声明，不是认证**——没有鉴权，别把它当安全边界。
- 响应带 `X-Request-Id`；错误体是四字段 `{code, message, details[], request_id}`。`details` **永远是数组**（无明细为 `[]`），元素形如 `{field?, reason?}`（两个字段都 omitempty）；响应体里的 `request_id` 与 `X-Request-Id` 响应头**是同一个值**，排障和前端错误提示都依赖它。
- 评审类接口（`/decide`）的版本守卫走**请求体的 `material_id`**（不做 HTTP 条件写，服务端不读版本请求头）：`approve` 且任务有正文输出时 `material_id` 必填，缺 → `400 invalid_argument`（`details.field=material_id`）；带的不是当前正文输出（`role=output`、`material.kind` 1–4、`attachments.id` 最大）→ `409 invalid_version`，消息里给出当前那版 `material_id`。比对与落库在同一笔事务里。`reject` 不加守卫；无正文输出的历史 `in_review` 卡也不守卫。
- 中间件顺序固定（外→内）：`Recover → RequestID → UnifiedErrors → AccessLog → Timeout(30s)`。
- **新增端点必须同时改四处**：① `internal/api/router_v3.go` 的 `routeSpecsV3`；② `api/openapi.yaml`；③ 对应 handler（并在 `NewRouter` 里挂到 `handlers[...]`）；④ 把依赖/handler 传给 `cmd/echuan/main.go` 的 `api.NewRouter(...)`。漏 ①↔② 任一侧 → `make contract` 变红；漏 ③（`routeSpecs` 有、`handlers` 无）→ 启动即 panic `api: route ... has no handler`，`make contract` 同样红；漏 ④ → **不 panic**，该路由被 `enabled[service]` 静默跳过、运行时 404，`make contract` 抓不到（它只比对 `routeSpecs` ↔ `openapi.yaml`，不读 `main.go`）。

## 8. 提交与变更

- Conventional Commits，正文中文：`feat(task-09): 任务 CRUD` / `fix(web): 静态资源 404`
- 一个 PR 只做一件事；重构与功能不要混
- **迁移只增不改**：已合并的 `0001` / `0002` 不得编辑。新增迁移版本号 = 当前最大值 + 1，文件名 `NNNN_描述.sql`
- 迁移脚本里**不要写** `PRAGMA user_version`，由执行器统一回写
- 代码注释用英文、只解释 why；文档用中文
- 新增第三方依赖必须在 PR 里写清理由。当前只有 `modernc.org/sqlite` 与 `gopkg.in/yaml.v3`，门槛很高

## 9. 测试地图

| 包 | 覆盖点 |
|---|---|
| `internal/domain` | 状态机、任务决策矩阵、typed errors（无 IO） |
| `internal/store` | SQL、迁移与 readyz、**并发抢同一张卡**、阶段闸门派卡、租约回收与丢失、编号并发 |
| `internal/app` | 用例编排与事务边界：claim 信封、decide（含免审类型）、阶段推进/回退/结算、项目任务图、附件、material |
| `internal/api` | handler、中间件、错误契约；`flow_test.go` 用 httptest 跑全链路 |
| `internal/store/v3`（in_review 相关） | `patch_test.go`：`TestUpdateTaskContentInReviewIsEditable`、`TestUpdateTaskContentRefusesStartedAndTerminal`；`report_resubmit_test.go`：`TestReportResubmitKeepsInReview`（状态仍 `in_review`、`attempt` 不变、`resubmitted:true` 与 `actor` 落库）、`TestReportLeaseRefusals`（`in_review` 带租约、`in_progress` 缺/错租约，以及 `pending` / `ready` / `done` / `failed` / `cancelled` 五种状态逐条）；`decide_guard_test.go`：`TestApproveRecordsTheReviewedVersion`、`TestApproveWithStaleOutputIsRejected`、`TestApproveWithoutMaterialIDWithOutputIsRequired`、`TestRejectIsNotGuarded`、`TestApproveWithoutOutputKeepsOldBehaviour`、`TestApproveGuardFollowsLatestOutput` |
| `internal/app/v3`（in_review 相关） | `patch_update_test.go`：`TestUpdateTaskInReviewSucceedsAndInProgressConflicts`；`report_resubmit_test.go`：`TestReportResubmitInReview`、`TestReportLeaseOrder`（先读任务、再按状态判 `lease_id`）；`decide_material_guard_test.go`：`TestDecideApproveStaleVersionIsInvalidVersion`、`TestDecideApproveMissingMaterialIDIsAFieldError`、`TestReviewMaterialMissingAliasIsTheRequiredSentinel` |
| `internal/api`（in_review 相关） | `v3_patch_api_test.go`：`TestPatchInReviewTaskSucceeds`、`TestPatchRefusesStartedAndTerminalCards`；`v3_report_resubmit_api_test.go`：`TestReportResubmitOnInReview`（无租约 200 / `in_review` 带租约 409 `lease_lost` / `in_progress` 缺租约 400）；`v3_error_matrix_api_test.go`：`TestDecideApproveVersionGuardMatrix`（缺 `material_id` 400 与过期版本 409 `invalid_version` 两行） |
| `internal/contract` | `routeSpecsV3` 与 `api/openapi.yaml` 的 37 个 operation 双向一致 |
| `internal/inbox` / `internal/material` / `internal/web` | 待办推导 / 内容寻址写入 / SPA fallback 与缺失静态 404 |
| `migrations` | 嵌入、排序、非法文件名/重复版本拒绝 |
| CI 门禁（workflow `go ci`，`.github/workflows/go-ci.yml`） | 四道门禁（build / vet / test / deadcode + staticcheck）：`go build ./...` / `go vet ./...` / `CGO_ENABLED=0 go test ./... -count=1` / 死代码门禁（`make lint-deadcode`）+ 静态检查门禁（`make lint-staticcheck`，`REQUIRE_TOOL=1` 不许跳过）；workflow 另有 checkout / setup-go / go install staticcheck 等准备 step，不算门禁；触发=所有 pull_request + push 到 main |

```bash
go test ./internal/store/v3 -run TestClaimConcurrent -v   # 单跑并发抢卡用例
go test ./... -race -count=1                                        # 全量 + 竞态
# 总覆盖率靠 coverprofile 汇总（go test ./... -cover 只逐包打印，没有总计）；当前 total: 78.1%
go test ./... -coverprofile=/tmp/cover.out && go tool cover -func=/tmp/cover.out | tail -1
```

**变异纪律**：放宽选卡条件、放宽状态机白名单、忽略 `attempt_count >= max_attempts`、让 `seq_no` 恒返回 1，
现有测试都必须变红。新增测试不得为了让实现通过而放宽断言。

新增测试**禁止**联网、占用固定端口、真实 `sleep`；用 `t.TempDir()` 和注入时钟。

## 10. 部署与运维

**Docker 是唯一部署形态**：`make docker-build` → `make docker-up`；部署判据与排障见 `wiki/ops/deploy.md`。

| 项 | 事实 |
|---|---|
| 运行镜像 | 三阶段（node 构前端 → golang 编译 embed → alpine 运行）；UID/GID `10001`；内置 `sqlite3` CLI；不含 go/node/pnpm；体积基线 23.68 MB |
| compose | `restart: unless-stopped`；项目/容器/镜像默认 `echuan-v2`；端口 `127.0.0.1:8721:8720`（容器内 `0.0.0.0:8720`）；`/data` bind mount 到宿主 `~/echuan-v2-data`；`configs/echuan.container.yaml` 只读挂到 `/etc/echuan/echuan.yaml`；json-file 日志 `max-size 10m / max-file 3`；healthcheck 打 `/readyz` |
| 数据 | 全在宿主 `~/echuan-v2-data`：`state.db`、`objects/`、`workspaces/`；删容器不丢数据 |
| 备份/恢复 | `scripts/backup.sh`（`VACUUM INTO` + rsync，同秒并发自动 `-N` 后缀、上限 99，全量 `integrity_check`）；`scripts/restore.sh`（down → 放回 → up → 等 `/readyz`） |

三个必须知道的副作用/前置：

1. `docker builder prune -f` 是**全局**操作，会清掉本机其他项目的构建缓存（`make docker-build` 收尾就执行它）。
2. `docker image prune -f` 同样是**全局**操作（只删 dangling 镜像，仍会影响本机其他项目）。
3. Linux 宿主需 `sudo chown -R 10001:10001 ~/echuan-v2-data`（本机 macOS Docker Desktop/VirtioFS 未复现该需求，**Linux 未实测**）。

**多 worktree 并行**：`compose` 的 `name` / `container_name` 默认固定 `echuan-v2`、宿主端口默认 `8721`，本机两个 worktree
同时 `make docker-up` 仍会撞名/撞端口（同一 v2 仓库的多个 worktree 尤其明显）。部署第二套前先覆盖这三个变量：
`COMPOSE_PROJECT_NAME=echuan-v3 ECHUAN_CONTAINER_NAME=echuan-v3 ECHUAN_PORT=8722 make docker-up`
（先跑 `COMPOSE_PROJECT_NAME=echuan-v3 ECHUAN_CONTAINER_NAME=echuan-v3 ECHUAN_PORT=8722 docker compose config | grep -E 'name:|published'` 确认替换生效）。

> v1（`echuan`）与本仓库（`echuan-v2`）默认值互不冲突，可以在同一台机器上并行部署。

```bash
curl -fsS 127.0.0.1:8721/healthz   # 进程活没活
curl -fsS 127.0.0.1:8721/readyz    # 库可写 + 迁移匹配
curl -fsS 127.0.0.1:8721/version
docker logs echuan-v2 --tail=100   # 默认容器名；改过 ECHUAN_CONTAINER_NAME 就用新名字
```

备份（只读数据，不影响服务）：

```bash
scripts/backup.sh                  # 产物在 ~/echuan-backups/echuan-<时间戳>/
```

> ⚠️ **恢复会中断服务**：`scripts/restore.sh --latest` 先 `compose down`，再放回库与资料、`up -d` 并等 `/readyz`。
> 只在确认要回滚时执行，且先跑一次 `backup.sh` 留住当前状态。

日志一行一条 JSON：`ts/level/msg/request_id/actor/method/path/status/duration_ms`，业务路由额外带 `subject`，错误额外带 `code`。

## 11. 禁止事项

- ❌ 手工改 `state.db`，或用 `sqlite3` 直接写库排查问题
- ❌ 在 `products` 存 root 路径——平台不推导、不下发本地路径
- ❌ 在 handler 里拼 SQL；SQL 只允许出现在 `internal/store`
- ❌ 引入第三方 router / ORM / 日志库
- ❌ 打开 CGO（`CGO_ENABLED=0` 是交付前提）
- ❌ 把 Go / Node 工具链塞进运行镜像
- ❌ 加指标埋点（已明确不做，无 `/metrics`）

## 12. 文档导航

- 《驿传平台 详细技术方案 v0.19》：https://ecn3asgw8dff.feishu.cn/wiki/QdnowbpahiZKxKk7mROc83wfnEb
- 《驿传平台 顶层设计 v0.6》：https://ecn3asgw8dff.feishu.cn/wiki/Jwc3wYQ0bi6DhBkrJITcesr5npd
- 知识层：`wiki/index.md`（模型、运维、陷阱、决策摘要）。设计文档已并入 wiki，历史正文在 git log
- 接口契约：`api/openapi.yaml`（唯一权威，文档与本文件冲突时以它为准）
- 迁移规则：`migrations/README.md`
- 前端说明：`web/README.md`

> 本文件与设计文档冲突时，**代码与 openapi.yaml 优先**，然后回来把这份文件改对。改完代码顺手回来核对本文档（含开头的核对日期与 commit）。别让它变成第二份过期文档。
