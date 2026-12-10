# 概念页：工作项模型

项目只是容器；需求与技术方案都是任务产出的物料（material），附件走 `POST /v1/tasks/attach`。

## 三条结构事实

- **项目不持有文档**：`projects` 没有需求/方案指针，资料也不记归属；归属由持有方声明（报告、附件行）。
- **阶段是闸门**：全项目至多一个 `open`（见 [stage-gate](stage-gate.md)），任务是闸门里的内容。
- **版本链只往回指**：`materials.previous_material_id` 指上一版，没有「下一版」。

## 旧模型已移除，别再按它对接

`/v1/specs`、`/v1/projects/package`、`project_specs` 表都已不存在：路由表只剩 25 条 path，且 `internal/store/v3_schema_test.go#project_specs` 断言该表必须不存在。要「需求 + 各方案」的合集，用 `api/openapi.yaml#/v1/tasks/attach` 挂附件。

`AGENTS.md` §1/§5/§7 与 `README.md` 仍按旧模型描述，已过时；以本页与路由表为准。