# wiki 索引

代码知识层。回答三件事：**改哪儿、别碰哪儿、为什么**。事实源是代码；`docs/` 留长文与历史。
锚点写「路径 + # + 符号」，不写行号；`make lint-wiki` 校验锚点存活与索引一致。

## 模型与机制

| 页面 | 一句话 | 主锚点 |
|---|---|---|
| [concepts/work-model](concepts/work-model.md) | 项目是容器，需求与方案都是任务物料 | `internal/store/v3_schema_test.go#project_specs` |
| [concepts/stage-gate](concepts/stage-gate.md) | 至多一个 open 阶段靠索引保证 | `migrations/0004_stage_layer.sql#ux_project_stages_open` |
| [modules/task-claim](modules/task-claim.md) | 选卡 join 阶段、单写者、只领声明过的 kind | `internal/store/v3/task.go#project_stages` |
| [modules/router-contract](modules/router-contract.md) | 一次端点改动要落四处，缺第四处静默 404 | `internal/api/router_v3.go#routeSpecs` |

## 运维

| 页面 | 一句话 | 主锚点 |
|---|---|---|
| [ops/deploy](ops/deploy.md) | 镜像与 UID、配置优先级、探针、备份恢复、升级顺序 | `docker-compose.yml#127.0.0.1` |
| [ops/worker](ops/worker.md) | 心跳即注册、整体替换、claim 四结果、清理三步骤 | `internal/platform/config.go#ECHUAN_WORKER_TTL` |
| [ops/im](ops/im.md) | 八个 im 键、卡片形态、排障顺序、230025 上限 | `internal/platform/config.go#ECHUAN_IM_DOC_FOLDER` |
| [ops/worker-errors](ops/worker-errors.md) | 错误码全集、claim 204 的两条巡检 SQL、e2e 九步 | `internal/store/v3/task.go#project_stages` |
| [ops/im-detail](ops/im-detail.md) | 卡片链接逐行判定的 7 步、日志速查、im 三表与回滚 | `internal/platform/config.go#ECHUAN_IM_DOC_FOLDER` |
| [ops/rollback-195](ops/rollback-195.md) | 回滚三件套、WAL 陷阱（readyz 200 却是空库）、不可回滚判据 | `scripts/restore.sh#compose` |

## 陷阱

| 页面 | 一句话 | 主锚点 |
|---|---|---|
| [pitfalls/host-side-effects](pitfalls/host-side-effects.md) | 默认端口/数据目录可能碰线上；docker prune 是全局的 | `web/vite.config.ts#8721` |
| [pitfalls/v2-dead-code](pitfalls/v2-dead-code.md) | 仓库里还有整套 v2 死代码，看到九态项目状态机别当现役 | `docs/tech/v2-dead-code-2026-11-23.md#死代码最集中的文件` |

## 与 docs/ 的分工

`docs/decisions`、`docs/plans`、`docs/tech`、`docs/regression` 是历史，冻结不动。部署/Worker/IM 的操作细节已迁入本目录 `ops/`，原文已删。
冲突时以代码与本目录为准，再回去改 docs。`docs/tech/flow-config-v3-195.md` 被代码与测试的错误信息引用，不能删。