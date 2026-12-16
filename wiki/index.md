# wiki 索引

代码知识层。回答三件事：**改哪儿、别碰哪儿、为什么**。事实源是代码；历史在 git log。
锚点写「路径 + # + 符号」，不写行号；`make lint-wiki` 校验锚点存活与索引一致。

## 模型与机制

| 页面 | 一句话 | 主锚点 |
|---|---|---|
| [concepts/work-model](concepts/work-model.md) | 项目是容器，需求与方案都是任务物料 | `internal/store/v3_schema_test.go#project_specs` |
| [concepts/stage-gate](concepts/stage-gate.md) | 至多一个 open 阶段靠索引保证；在审卡改内容与重交都不是状态迁移 | `migrations/0004_stage_layer.sql#ux_project_stages_open` |
| [concepts/in-review](concepts/in-review.md) | 在审可改内容、可重交产出物（不消耗 attempt）、approve 按 `material_id` 绑定被评审那版；不实现 If-Match | `internal/store/v3/task.go#checkApprovedMaterial` |
| [modules/task-claim](modules/task-claim.md) | 选卡 join 阶段、单写者、只领声明过的 kind | `internal/store/v3/task.go#project_stages` |
| [modules/router-contract](modules/router-contract.md) | 一次端点改动要落四处，缺第四处静默 404；评审的版本守卫走请求体 `material_id`，不做 If-Match | `internal/api/router_v3.go#routeSpecsV3` |
| [modules/projects-all](modules/projects-all.md) | 一级入口「项目」的全局列表：query 承载筛选、按已加载页重放刷新、列契约两页共用、看板来源跟随 | `web/src/features/projects-all/list-pages.ts#replay` |

## 运维

| 页面 | 一句话 | 主锚点 |
|---|---|---|
| [ops/deploy](ops/deploy.md) | 镜像与 UID、配置优先级、探针、备份恢复、升级顺序 | `docker-compose.yml#127.0.0.1` |
| [ops/worker](ops/worker.md) | 心跳即注册、整体替换、claim 四结果、report 三档（交付 / 重交 / 拒绝）、清理三步骤 | `internal/platform/config.go#ECHUAN_WORKER_TTL` |
| [ops/im](ops/im.md) | 八个 im 键、卡片形态、排障顺序、230025 上限 | `internal/platform/config.go#ECHUAN_IM_DOC_FOLDER` |
| [ops/worker-errors](ops/worker-errors.md) | 错误码全集（含 approve 缺 material_id 的 400、过期版本的 `invalid_version`、report 独立的 `lease_lost`）、claim 204 的两条巡检 SQL、e2e 九步 | `internal/app/v3/errors.go#Translate` |
| [ops/im-detail](ops/im-detail.md) | 卡片链接逐行判定的 7 步、日志速查、im 三表与回滚 | `internal/platform/config.go#ECHUAN_IM_DOC_FOLDER` |
| [ops/rollback-195](ops/rollback-195.md) | 回滚三件套、WAL 陷阱（readyz 200 却是空库）、不可回滚判据 | `scripts/restore.sh#compose` |
| [ops/flow-config](ops/flow-config.md) | `flow` 段字段、R1–R18 启动校验、指纹 scheme 4、skipReview 与回滚陷阱 | `internal/platform/flow_yaml.go#R1` |
| [decisions](decisions.md) | 四份 ADR 的结论与不可逆判定（正文在 git log）；任务状态迁移的执行点在 `internal/store/v3`，`taskstate` 只是规则副本（与执行点有已知差异）、当前没有调用点 | `internal/domain/taskstate/taskstate.go#CanTransition` |

## 陷阱

| 页面 | 一句话 | 主锚点 |
|---|---|---|
| [pitfalls/host-side-effects](pitfalls/host-side-effects.md) | 默认端口/数据目录可能碰线上；docker prune 是全局的 | `web/vite.config.ts#8721` |
| [pitfalls/v2-dead-code](pitfalls/v2-dead-code.md) | 24 条不可达函数是逐条定性为「保留」的存量（实测 2026-12-11 @ `557b114`）；门禁只降不升，删前先 grep 测试引用 | `internal/domain/enum/enum.go#valuesOf` |

## 与历史的关系

`docs/` 已并入本目录，历史正文只在 `git log` 里（`git log -- docs`）。本目录与代码冲突时以代码为准，然后回来改这里。