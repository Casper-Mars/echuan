# 概念页：工作项模型

项目只是容器；需求、方案、拆解、开发都是任务，产出物料（material），附件走 `POST /v1/tasks/attach`。

## 三条结构事实

- **项目不持有文档**：`projects` 只有 `project_id` / `product_id` / `name` / `context_md` / `status` 等列，没有任何 `*_material_id`；`materials` 也没有 `subject_type` / `subject_id`。
- **归属由持有方声明**：唯一持有方是 `attachments` 行（`role=input|output`），挂在项目或任务之一（`project_id` 与 `task_id` 恰有一个非空）；谁指向资料，谁就算持有方。
- **版本链只往回指**：`materials.previous_material_id` 指上一版，没有「下一版」。

## 旧模型已移除

`/v1/specs`、`/v1/projects/package`、`project_specs` 表都不存在：`api/openapi.yaml` 只有 28 个 path / 37 个 operation，`internal/store/v3_schema_test.go#project_specs` 断言该表必须不存在。要「需求 + 各方案」的合集，用 `api/openapi.yaml#/v1/tasks/attach` 挂附件。

`docs/project-specs.md` 是 v2 历史留档；`AGENTS.md`、`README.md`、`web/README.md` 已按本页模型改过。