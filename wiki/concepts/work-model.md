# 概念页：工作项模型（当前版本）

一句话：**项目只是容器**，需求与技术方案都是任务产出的物料（material），附件统一走 `POST /v1/tasks/attach`。

## 从数据结构倒推出来的三条

1. **项目不持有需求，也不持有方案。** `projects` 表没有 `requirement_material_id` / `spec_material_id` 这类指针，资料本身也不记归属——**归属由持有方声明**（任务报告指针、附件行）。想知道某份资料属于谁，去看谁指向它。
2. **阶段是闸门。** 阶段承 `pending`/`open`/`done`，全项目至多一个 `open`（靠部分唯一索引，见 [stage-gate](stage-gate.md)）。任务是闸门里的内容。
3. **物料版本链只往回指。** `materials.previous_material_id` 指向上一版，没有「下一版」指针。

## v2 的多方案模型已经移除（别再照它对接）

v2 曾经有「项目携带需求 + 多份独立技术方案 + 资料包下载」这一套（`/v1/specs`、`/v1/projects/package`、`project_specs` 表）。**代码里已经没有了**：

- 路由表里只有 25 个 path，没有 `/v1/specs`，也没有 `/v1/projects/package`（见 `internal/api/router_v3.go#/v1/tasks/attach` 附近的路径清单）。
- `project_specs` 表被测试明确断言「V3 里不许存在」（`internal/store/v3_schema_test.go#project_specs`），同批被删的还有 `work_items` / `work_inputs` / `work_deps` / `work_item_events`。

所以：**要一份「需求 + 各方案」的合集，不该再找资料包接口**。现在的形态是——需求与方案各自作为任务交付物产生，需要合集就在任务/项目维度挂附件（`api/openapi.yaml#/v1/tasks/attach`）。

## 与之相关的旧文档

- `docs/project-specs.md` 自己标了「v2 历史文档，不要再按它对接」，结论正确，留作历史。
- 但 `AGENTS.md` §1/§5/§7 与 `README.md` 仍在按 v2 描述（说「每项目一份需求文档、多份独立技术方案」，说 35 个 operation 含 `/v1/specs`）。**这三处是过时的，改代码前以本页与路由表为准。**