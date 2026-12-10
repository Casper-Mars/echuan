# wiki 索引

面向 agent 的代码知识层。**原始素材就是这个仓库**（代码 + `git log` + `docs/`），所以没有 raw 目录；
规则在 [AGENTS.md](../AGENTS.md)；设计文档仍在 `docs/`（`decisions` 是 ADR、`tech` 是技术方案、`plans` 是拆解），
这里不复制它们，只回答三件事：**改哪儿、别碰哪儿、为什么**。

锚点写成「路径 + # + 符号」，不写行号——行号必然随代码漂移。`make lint-wiki` 会校验锚点是否还活着。

## 模型与机制

| 页面 | 一句话 | 主要锚点 |
|---|---|---|
| [concepts/work-model](concepts/work-model.md) | 项目只是容器，需求与方案都是任务物料；v2 的「多方案 + 资料包」已从代码里移除 | `internal/store/v3_schema_test.go#project_specs` |
| [concepts/stage-gate](concepts/stage-gate.md) | 阶段闸门与「全项目至多一个 open」，以及 UI 第四态为什么是派生的 | `migrations/0004_stage_layer.sql#ux_project_stages_open` |
| [modules/task-claim](modules/task-claim.md) | 领卡怎么选卡、为什么单写者、哪些不变量一破就是数据损坏 | `internal/store/v3/task.go#project_stages` |
| [modules/router-contract](modules/router-contract.md) | 新增端点要同时改四处，漏第四处不 panic 且契约测试抓不到 | `internal/api/router_v3.go#routeSpecs` |

## 运维

| 页面 | 一句话 | 主要锚点 |
|---|---|---|
| [ops/deploy](ops/deploy.md) | 部署形态、健康探针、备份恢复、升级顺序、两个全局副作用 | `docker-compose.yml#127.0.0.1` |
| [ops/worker](ops/worker.md) | 心跳即注册、kinds/metadata 整体替换、领卡四种结果、清理三步骤 | `internal/platform/config.go#ECHUAN_WORKER_TTL` |
| [ops/im](ops/im.md) | 飞书卡片八个键、卡片长什么样、排障顺序、卡片过大（230025）的上限 | `internal/platform/config.go#ECHUAN_IM_DOC_FOLDER` |

## 陷阱

| 页面 | 一句话 | 主要锚点 |
|---|---|---|
| [pitfalls/host-side-effects](pitfalls/host-side-effects.md) | 本机端口与默认数据目录会伤到线上数据；docker prune 是全局操作 | `web/vite.config.ts#8721` |

## 与 docs/ 的分工

- `docs/decisions/`（ADR）与 `docs/plans/` 是**历史**：写下即冻结，代码变了也不改，只在被取代时标注。
- `docs/tech/` 是**逐次实现方案**，多数是历史；其中 `flow-config-v3-195.md` 被代码与测试的错误信息直接引用，不能删。
- `docs/deploy.md`、`worker-ops.md`、`im-runbook.md` 是**当前事实**的长文手册；本目录的 ops 页是它们的导航与判据摘要，细节仍以原文为准。
- 如果两边冲突，**以代码与本目录为准**，然后回去把 docs 改对。