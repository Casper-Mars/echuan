# 驿传 echuan

> 面向 AI Agent 团队的需求流转与工作项派发平台。

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](go.mod)
[![React](https://img.shields.io/badge/React-18-61DAFB?logo=react&logoColor=white)](web/package.json)
[![SQLite](https://img.shields.io/badge/SQLite-embedded-003B57?logo=sqlite&logoColor=white)](https://www.sqlite.org/)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

驿传把「需求 → 方案 → 拆解 → 开发」拆成一条可评审、可追溯、可派发的工作项流水线：
人负责在关键节点做评审，Agent（Worker）通过 HTTP 竞争领取任务、提交产出，平台负责状态机、
租约、重试与资料版本管理。

- **单二进制**：Go 编译产物内置 Web 控制台，前端通过 `go:embed` 打包
- **零外部依赖**：SQLite + 本地对象目录，不需要独立数据库或对象存储
- **工作项即派单实体**：四类队列（需求 / 方案 / 拆解 / 开发）统一建模
- **人工门禁**：需求、方案、任务批次三处评审，决策绑定资料版本
- **Agent 友好**：仓库内 `kit/` 提供 dsh（Cordis 4）插件，21 个工具覆盖全流程

## 目录

- [它解决什么问题](#它解决什么问题)
- [核心概念](#核心概念)
- [项目状态机](#项目状态机)
- [工作项与队列](#工作项与队列)
- [Worker 模型](#worker-模型)
- [架构](#架构)
- [快速开始](#快速开始)
- [配置](#配置)
- [Agent 接入（kit）](#agent-接入kit)
- [HTTP API](#http-api)
- [开发与测试](#开发与测试)
- [部署](#部署)
- [项目结构](#项目结构)
- [文档](#文档)
- [License](#license)

## 它解决什么问题

当多个 AI Agent 共同开发一个产品时，真正难的不是「让 Agent 写代码」，而是：

- 需求、方案、拆解结果**存在哪里、以哪一版为准**
- 谁来判断需求可以进入开发、方案是否通过、任务是否验收
- 多个 Agent 如何**不重复领取**同一张任务卡
- Agent 崩溃、超时、断线后任务如何**安全重派**
- 全流程如何留下**可追溯的评审记录与产出物**

驿传用「项目状态机 + 统一工作项 + Worker 租约 + 资料版本」四件事回答上述问题。
平台本身不调用 LLM，也不执行代码；Agent 侧通过 `kit/` 接入，按队列领取并回传结果。

## 核心概念

| 概念 | 说明 |
| --- | --- |
| **产品 Product** | 一个代码仓库/产品实体，包含名称、Git 地址、License 等元信息 |
| **项目 Project** | 一次需求交付，容器层；状态只有 `open` / `closed` |
| **阶段 Stage** | 项目里的一段（立项 / 方案 / 实施 / 配置追加），三态 `pending` / `open` / `done`；一个项目同时只有一个 `open` 阶段，它自带业务类型白名单快照与**结算结果**（交接事项 + 问题清单） |
| **任务 Task** | 唯一派单实体，必须属于某个阶段；类型分**业务类型**（可手工建、进阶段白名单）与**平台类型**（`orchestrate` 编排 / `settle` 结算，只由平台建） |
| **资料 Material** | 版本化的文档/报告，按内容寻址存储，支持版本链与下载 |
| **Worker** | 一个 Agent 进程；心跳声明消费哪些任务类型（`kinds`），从平台领取任务 |
| **编排 agent** | 声明了 `orchestrate` + `settle` 的 worker：阶段进入时安排任务、阶段结算时往阶段行写结果。**它是部署前提**，缺了阶段会卡住（见 [`kit/README`](kit/README.md)） |
| **租约 Lease** | 任务被领取后的独占期；到期未续租自动回到队列，超过最大次数置为 `failed` |

## 阶段与推进

阶段层把「谁安排活」「谁决定这一段做完了」从任务上挪到了阶段上：

```
项目 open
 └─ 阶段 1 open ──(平台建编排任务)──▶ 编排 agent 建业务任务 ──▶ 人干活 / 交任务
        │
        ├─ 人点「结算」──▶ 平台建结算任务 ──▶ 编排 agent 交 {handoff_md, issues[]}
        │                                        │
        │                        平台解析并写进阶段行（交接事项 + 问题清单 + settled_at）
        │                                        │
        └─ 人决定：推进（▶ 下一阶段 open，平台建它的编排任务）／回退（▶ 目标阶段重新 open，下游退回 pending）
```

- **结算是记录，不是评审**：结算任务交付即 `done`，不进 `in_review`、不写 `gate_decisions`；结果只落在阶段行上（`handoff_md` / `issues_json` / `settled_at` / `settled_by`）。
- **推进与回退只有人能点**（`POST /v1/stages/advance` / `rollback`），agent 侧没有对应工具；本期不做鉴权，`actor` 是自述字段。
- **审批不再派生**：`POST /v1/tasks/decide` 的 `approve` 只把这张任务置 `done`，不再按 kind 自动派生下游任务——下一阶段干什么由编排 agent 在阶段进入时决定。
- **一个项目至多一个 open 阶段**（唯一索引 `ux_project_stages_open` 保证），所以「当前阶段」是查出来的（`status = open`），不存指针。
- 阶段动作进 `notes_json`（append-only 流水）；查询与对账 SQL 见 [`wiki/ops/worker-errors.md`](wiki/ops/worker-errors.md)。

## 任务与类型

| 类型 | 名字示例 | 谁建 | 白名单 | 终态 |
| --- | --- | --- | --- | --- |
| 业务类型 | `requirement` / `design` / `breakdown` / `dev`（配置可追加） | agent（`POST /v1/tasks`） | 必须属于当前 open 阶段的白名单 | 人 `decide` 后 `done` |
| 平台类型 | `orchestrate`（编排，id 5）/ `settle`（结算，id 6） | **只有平台**（阶段转移时） | 不进任何白名单 | 编排：人 `decide`；结算：交付即 `done` |

任务七态：`pending`（依赖未满足）→ `ready` → `in_progress`（持租约）→ `in_review` → `done`；`failed`（尝试次数耗尽）/ `cancelled` 为终态。

- **只派当前阶段**：`POST /v1/tasks/claim` 只派 `status = open` 阶段的 `ready` 任务，项目必须 `open`，依赖全部 `done`。
- **派单隔离**：worker 只领自己心跳声明过的 `kind`；没声明的类型平台答 `204`（不是错误）。
- **平台类型不可手建**：`POST /v1/tasks` 传 `orchestrate` / `settle` 是 `400 platform_kind`（kit 在本地就拒）。
- 白名单外的业务类型是 `409 kind_not_in_stage`；没有 open 阶段时建任务 `409 no_open_stage`。

## Worker 模型

- Worker 注册时声明 `kinds`（可多选），平台只派这些类型的任务；**一个 Worker 对应一个 Agent，单租约串行**
- 心跳同时承担「保活」与「接管」两个职责：保活 `worker_ttl`（默认 45s 判离线），领任务走 `POST /v1/tasks/claim`
- 默认参数：租约 90s、心跳间隔 15s、Worker 离线判定 45s、单任务最多尝试 3 次
- 超时未续租的任务自动回到 `ready`，尝试次数耗尽后进入 `failed`
- **至少要有一个 worker 声明 `orchestrate` 与 `settle`**（编排 agent），否则阶段进入后没人安排任务、无法结算；判定与处置见 [`wiki/ops/worker.md`](wiki/ops/worker.md)

运维细节见 [`wiki/ops/worker.md`](wiki/ops/worker.md)。


## 架构

```mermaid
flowchart LR
  subgraph Client["接入层"]
    WEB["Web 控制台<br/>React + Vite"]
    KIT["dsh Agent<br/>kit/ 插件（21 工具）"]
    CURL["脚本 / CI<br/>curl + OpenAPI"]
  end

  subgraph Server["echuan 单二进制"]
    API["HTTP API /v1"]
    APP["应用层<br/>状态机 · 门禁 · 派单"]
    STORE["存储层<br/>SQLite（WAL）"]
    EMB["go:embed<br/>前端静态资源"]
  end

  FS[("数据目录<br/>SQLite + objects")]

  WEB --> API
  KIT --> API
  CURL --> API
  API --> APP
  APP --> STORE
  STORE --> FS
  API --- EMB
```

- 前端构建产物同步到 `internal/web/dist` 后由 `go:embed` 打进二进制
- 资料按内容寻址存放在数据目录，数据库只保存元信息与版本指针
- 列表/详情接口不内联长正文，正文统一走 `GET /v1/materials?id=`，避免轮询搬运大文档

## 快速开始

### Docker（推荐）

```bash
cp .env.example .env      # 可选：自定义端口 / 数据目录 / 构建镜像源
make docker-build         # 多阶段构建：前端 + Go + 最小运行镜像
make docker-up            # docker compose up -d
curl -fsS 127.0.0.1:8721/readyz
```

打开 <http://127.0.0.1:8721> 即可使用 Web 控制台。

- 数据默认落在 `~/echuan-v2-data`，可用 `.env` 的 `ECHUAN_DATA_DIR` 覆盖
- 容器以 UID/GID `10001` 非 root 运行，宿主仅监听 `127.0.0.1:8721`（映射容器内 8720）
- compose 项目/容器/镜像默认名均为 `echuan-v2`，可与 v1 并行部署

### 本地运行

```bash
make web                  # 构建前端并同步到 internal/web/dist
make build                # 生成 ./echuan
./echuan -config configs/echuan.yaml
```

默认读取 `./echuan.yaml`，监听 `127.0.0.1:8720`，数据目录 `~/.echuan`；样例配置使用 `8721` / `~/echuan-v2-data`。
也可以完全不用配置文件，通过 `ECHUAN_*` 环境变量覆盖。

### 健康检查

```bash
curl -fsS 127.0.0.1:8721/healthz   # 存活
curl -fsS 127.0.0.1:8721/readyz    # 就绪（含数据库）
```

## 配置

优先级：**环境变量（`ECHUAN_*`） > YAML 文件 > 内置默认值**。格式只支持 YAML（`.yaml`/`.yml`），
样例见 [`configs/echuan.yaml`](configs/echuan.yaml)；旧的 TOML 配置已不再解析（传 `.toml` 会直接报错指路）。

启动校验失败时进程退出并打印 `<路径>:<行号>: <原因> (Rn)`，例如把一个平台任务类型 id 写进了业务类型目录：

```text
echuan: configs/echuan.yaml:47: flow.kinds[2].id: 5 is reserved for the platform task type "orchestrate" (id 5) and may not be declared in flow.kinds (R2)
```

常用配置：

| 键 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `listen` | `ECHUAN_LISTEN` | `127.0.0.1:8720` | HTTP 监听地址；容器内为 `0.0.0.0:8720` |
| `data_dir` | `ECHUAN_DATA_DIR` | `~/.echuan` | SQLite 与物料对象根目录 |
| `lease_ttl` | `ECHUAN_LEASE_TTL` | `90s` | 工作项租约有效期 |
| `max_attempts` | `ECHUAN_MAX_ATTEMPTS` | `3` | 单卡最大尝试次数 |
| `worker_ttl` | `ECHUAN_WORKER_TTL` | `45s` | 心跳超时判定离线的窗口 |
| `heartbeat_interval` | `ECHUAN_HEARTBEAT_INTERVAL` | `15s` | 建议 Worker 使用的心跳间隔 |
| `poll_timeout` | `ECHUAN_POLL_TIMEOUT` | `25s` | `claim` 长轮询超时 |
| `material_max_bytes` | `ECHUAN_MATERIAL_MAX_BYTES` | `20971520` | 单个物料最大字节数（20 MiB） |

完整配置项、校验规则与调参建议见 [`wiki/ops/deploy.md`](wiki/ops/deploy.md)。

### 任务流程（flow.kinds + flow.stages）

流程是配置驱动的，配置 v3 把它拆成两个数组（完整说明见 [`wiki/ops/flow-config.md`](wiki/ops/flow-config.md)）：

- `flow.kinds[]`：业务任务类型目录。`id` 落库（`tasks.kind`，正整数且永不复用；1–4 是内置 id，
  **5、6 保留给平台类型**）、`name` 是对外标识（kit 配置键、HTTP `kind`、agent 心跳 `kinds`）、
  `label` 只是显示名、`material` 是产物类别。
- `flow.stages[]`：阶段序列。数组顺序 = 执行顺序；`kinds` 是该阶段接受的任务类型白名单
  （一个类型只能属于一个阶段，R10）；最后一个阶段写 `closing: true`。阶段 `id` 是
  `project_stages.flow_stage_id`，与类型 id 无关。

平台任务类型 `orchestrate`（5 编排）与 `settle`（6 结算）是内置的，不写进配置；
`GET /v1/flow` 会把它们列在 `kinds[]` 里并标 `platform: true`，客户端据此把它们从
「新建任务」下拉里排除。删掉整段 `flow` 会启用内置默认流程（4 个业务类型 + 立项/方案/实施三段），
效果与样例逐字段一致（R17）。

v2 的 `derive`、`open_cards`、`title`、`task`、`flow.auto`、
`flow.default_description` **已全部删除**：写了就拒绝启动（R13/R14），错误里点名第一个不认识的键
并给迁移指引——不存在「v2 与 v3 并存」的第二条链路。审批通过不再自动派生下游任务：下一阶段干什么
由编排 agent 在阶段进入时决定。

启动日志第一行 `flow chain loaded` 打印来源、`fingerprint`（`fingerprint_scheme=3`：输入是
`scheme=3` + 按 id 排序的类型目录 + 按配置顺序的阶段序列）、`kinds` 与每阶段一行白名单；
阶段与类型 name/label 重名只打一条 warning（R16），不挡启动。

迁移检查单、R1–R18 与指纹语义见 [`wiki/ops/flow-config.md`](wiki/ops/flow-config.md)。

## Agent 接入（kit）

`kit/` 是同仓的 dsh（Cordis 4）插件，把平台 HTTP 契约封装成 21 个工具，
覆盖产品/项目创建、需求与方案写入、计划提交、任务领取、报告回传、资料下载等完整生命周期。

```bash
cd kit
pnpm install && pnpm build

# 安装到 dsh profile（--profile 必须在 add 之前）
dsh profile init <profile>          # 已存在可跳过
dsh plugin add --profile <profile> ./kit
```

最小配置：

```yaml
echuan:
  base_url: http://127.0.0.1:8721
  worker_id: w_demo_01
  kinds: [dev]          # 该 Agent 消费的队列
```

安装、按 Agent 裁剪工具（`exclude`）、排障与验收脚本见 [`kit/README.md`](kit/README.md)。

## HTTP API

- 契约文件：[`api/openapi.yaml`](api/openapi.yaml)（OpenAPI 3.0.3，31 个 operation）
- 统一前缀 `/v1`；所有响应带 `X-Request-Id`
- 错误体统一为 `Error`，`details` 永远是数组（无明细时为 `[]`）
- 资源列表与详情共用路径，通过 `?id=` 选择详情
- 枚举在 JSON 里是字符串名（`dev` / `ready`），数据库里是整型

核心端点：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/healthz` / `/readyz` | 存活 / 就绪 |
| `POST` / `GET` / `PATCH` / `DELETE` | `/v1/products` | 产品管理 |
| `POST` / `GET` / `PATCH` | `/v1/projects` | 项目容器（名称 / 产品 / 背景上下文 / open-closed） |
| `POST` | `/v1/projects/close` / `/v1/projects/reopen` | 关闭 / 重开项目 |
| `POST` / `GET` / `PATCH` / `DELETE` | `/v1/tasks` | 任务管理（四类 kind、七态） |
| `POST` | `/v1/tasks/attach` | 给项目或任务挂附件 |
| `POST` | `/v1/tasks/claim` / `/v1/tasks/lease` | 领取 / 续租（空队列为 204） |
| `POST` | `/v1/tasks/report` | 写 output 附件并转 in_review |
| `POST` | `/v1/tasks/decide` | 通过 / 驳回 |
| `POST` | `/v1/tasks/reset` | 重置失败任务 |
| `GET` | `/v1/tasks/events` / `/v1/decisions` | 任务时间线 / 评审记录 |
| `POST` / `GET` | `/v1/workers/heartbeat` / `/v1/workers` | Worker 注册与列表 |
| `GET` | `/v1/inbox` | 待领取 + 待审核任务 |
| `GET` | `/v1/materials?id=` | 下载资料正文 |

首次上线的完整 curl 流程（建产品 → 建项目 → 建任务 → 领取 → 报告 → 验收）
见 [`wiki/ops/deploy.md`](wiki/ops/deploy.md) 的排障一节。

## 开发与测试

```bash
make build      # 编译 ./echuan
make test       # go test ./... -race
make lint       # go vet（存在 staticcheck 时一并执行）
make contract   # 接口契约校验（31 个 operation + 校验器自测）
make web        # 构建前端并同步到 internal/web/dist
make e2e        # Worker 全链路端到端验收（临时目录 + 随机端口，约 90s）
```

> 发布二进制前先 `make web`：`make build` 刻意不依赖前端构建（避免纯后端构建强制安装 pnpm），
> 前端由 `go:embed` 打进二进制，不重新构建就会带上一次提交的旧产物。

## 部署

```bash
make docker-build     # 构建镜像
make docker-up        # 启动
make docker-logs      # 查看日志
make docker-down      # 停止（数据保留）
```

- 备份：`scripts/backup.sh`
- 恢复：`scripts/restore.sh --latest`
- 升级、排障与镜像基线：见 [`wiki/ops/deploy.md`](wiki/ops/deploy.md)；回滚见 [`wiki/ops/rollback-195.md`](wiki/ops/rollback-195.md)

## 项目结构

```
.
├── cmd/echuan/          # 进程入口与配置加载
├── internal/
│   ├── api/             # HTTP 路由、请求/响应
│   ├── app/             # 应用服务：状态机、门禁、派单、拆解
│   ├── contract/        # OpenAPI 契约测试
│   ├── domain/          # 项目状态机与领域常量
│   ├── inbox/           # 待评审收件箱
│   ├── material/        # 物料存储与内容寻址
│   ├── platform/        # 平台基础设施
│   ├── store/           # SQLite 持久化
│   └── web/             # go:embed 的前端产物
├── web/                 # React + Vite 前端源码
├── kit/                 # dsh Agent 插件（21 个工具）
├── api/openapi.yaml     # HTTP 接口契约
├── wiki/                # 代码知识层：模型、运维、陷阱、决策摘要
├── migrations/          # SQLite schema 迁移
└── scripts/             # 构建、备份、E2E 脚本
```

## 文档

| 文档 | 内容 |
| --- | --- |
| [`wiki/ops/deploy.md`](wiki/ops/deploy.md) | 部署形态、构建源、配置、探针、备份恢复、升级、排障 |
| [`wiki/index.md`](wiki/index.md) | 面向 agent 的代码知识层：模型、运维、陷阱；`make lint-wiki` 校验锚点 |
| [`wiki/ops/worker.md`](wiki/ops/worker.md) / [`worker-errors`](wiki/ops/worker-errors.md) | Worker 注册、心跳、领卡、错误码、巡检与验收 |
| [`kit/README.md`](kit/README.md) | dsh 插件安装、配置、工具清单与故障对照 |
| [`api/openapi.yaml`](api/openapi.yaml) | 完整 HTTP 契约 |

## 状态

项目处于早期阶段（v0.1）：阶段闸门、任务派发（含编排 / 结算两个平台类型）、Worker 租约、资料版本与 Web 控制台
均已落地；接口契约以 `api/openapi.yaml` 为准。

## License

[Apache-2.0](LICENSE)
