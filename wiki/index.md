# wiki 索引

面向 agent 的代码知识层。**原始素材就是这个仓库**（代码 + `git log` + `docs/`），所以没有 raw 目录；
规则在 [AGENTS.md](../AGENTS.md)；设计文档仍在 `docs/`（`decisions` 是 ADR、`tech` 是技术方案、`plans` 是拆解），
这里不复制它们，只回答三件事：**改哪儿、别碰哪儿、为什么**。

锚点写成「路径 + # + 符号」，不写行号——行号必然随代码漂移。`make lint-wiki` 会校验锚点是否还活着。

| 页面 | 一句话 | 主要锚点 |
|---|---|---|
| [modules/task-claim](modules/task-claim.md) | 领卡怎么选卡、为什么单写者、哪些不变量一破就是数据损坏 | `internal/store/v3/task.go#project_stages` |
| [modules/router-contract](modules/router-contract.md) | 新增端点要同时改四处，漏第四处不 panic 且契约测试抓不到 | `internal/api/router_v3.go#routeSpecs` |
| [concepts/stage-gate](concepts/stage-gate.md) | 阶段闸门与「全项目至多一个 open」，以及 UI 第四态为什么是派生的 | `migrations/0004_stage_layer.sql#ux_project_stages_open` |
| [pitfalls/host-side-effects](pitfalls/host-side-effects.md) | 本机端口与默认数据目录会伤到线上数据；docker prune 是全局操作 | `web/vite.config.ts#8721` |