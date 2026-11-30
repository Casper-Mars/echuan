# 屏：task-detail（任务详情 · 平台任务与阶段记录）

> 出处：技术方案 §6.3 任务 DTO 新增 `project_stage_id/stage_key/stage_label`；§7.7 编排任务终态 = 人 `decide`、结算任务交付即 done 且不进评审；§10.2「任务详情加阶段记录页签」。
> 承载：改动 `web/src/features/task-detail/TaskDetailRoute.tsx` + `sections.tsx`；新增 `web/src/features/task-detail/StageRecordTab.tsx`。底座 `ui/DetailSheet`（既有 720 抽屉）。

> 主题：**暗色 = 默认与验收基准**（`refs/<screen>__<viewport>__dark__<state>.png`），亮色 `__light__` 为对照；两套都在 `refs/`（`check.mjs` 按亮色命名校验存在性）。

## 目标

1. 任何任务都能看出**它属于哪一段**（阶段名 + 阶段状态）。
2. 平台任务在详情里一眼可辨，且**行为正确**：编排任务照常评审（decide）；结算任务**没有评审区**（交付即完成）。
3. 从任务详情能读到该任务所在阶段的**结算结果与时间线**（只读），并且明确「决定要去阶段面板做」。

## 结构

1. **头部**：任务标题 + `ui/PlatformTaskBadge`（平台任务才有）+ 关闭。
2. **页签**（`ui/Segmented`）：`详情` / `阶段记录`（后者仅在任务的 `stage_key` 非空时可点；缺阶段时整个页签隐藏）。
3. `详情` 页：
   - 元信息网格（既有 4 项）**新增第 5 项 `阶段`**：`#2 方案` + 阶段状态徽标（`ui/StageStatusPill`），点击打开阶段面板。
   - **编排任务**：在评审区上方一条 `ui/Alert` tone=info：「这是平台在进入「方案」时创建的**编排任务**：编排 agent 用它安排本阶段的业务任务。评审通过 = 安排没问题；驳回 = 让它重排。」
   - **结算任务**：`ui/Alert` tone=info：「**结算任务**交付即完成，结果已经写进阶段记录，这里不需要审批。要改结果，去阶段面板点「重新结算」。」—— **评审区整块不渲染**（不是禁用），底部操作条只有 `关闭` + `打开阶段记录`。
   - 业务任务：与今天一致（评审区只在该任务 `in_review` 时出现）。
4. `阶段记录` 页（`ui/StageRecordTab`，只读）：该任务所属阶段的身份行（`#2 方案` + 状态徽标 + `settled_at`）→ 结算结果（交接事项 markdown + 问题清单，复用 `ui/StageSettlement` 的只读模式）→ 时间线（`ui/StageTimeline`）→ 底部一条说明：「推进 / 回退 / 结算都是**阶段**上的决定，在阶段面板里做。」+ `打开阶段`（primary）。

## 关键规则

- 平台任务的识别**只靠 `kind`**（`orchestrate` / `settle`，或 `kind_label`），不做任何名字反查；`kind_label` 缺失时回退 `kind`（与 §6.3 一致）。
- `编排`与`结算`的**文案固定**（平台内置类型，不进配置），不读配置的 label。
- 结算任务上**永远不出现**「审核结算」「通过结算」「通过并关闭」这类按钮：`decide` 对它返回 409 `settle_no_review`，界面不应制造这个请求。

## 使用 token

`surface.canvas` `surface.raised` `surface.overlay` `border.subtle` `border.default` `action.primary` `feedback.info` `feedback.warning` `text.primary` `text.muted` `space.2~5` `radius.8/12` `shadow.e1` `text.small` `text.caption` `text.mono`

## 组件

`ui/DetailSheet`（既有）、`ui/Segmented`（既有）、`ui/PlatformTaskBadge`（新增）、`ui/StageStatusPill`（新增）、`ui/StageRecordTab`（新增）、`ui/StageSettlement`（新增，只读模式）、`ui/StageTimeline`（新增）、`ui/Alert`、`ui/MarkdownViewer`、`ui/Chip`、`ui/Button`。

## 断点

| 断点 | 形态 |
|---|---|
| ≥1280 | 右侧 720 抽屉（不变）；元信息网格 5 项 `auto-fit minmax(120px,1fr)` |
| 768–1279 | 同抽屉，满宽切片；`阶段记录` 页签单列 |
| <768 | 全屏 sheet；页签吸顶在头部下方；底部操作条 44 高（业务任务提交评审时同今天；结算任务只有 `打开阶段记录`） |

## 状态矩阵

| 状态 | 内容 | 截图 |
|---|---|---|
| `default` | 业务任务（方案 / `in_review`）：元信息含 `阶段 = #2 方案 · 进行中`；页签 `详情/阶段记录`；评审区照常（驳回原因 + 通过并关闭） | refs/task-detail__{desktop,tablet,mobile}__dark__default.png |
| `stage-record` | 切到 `阶段记录` 页签：`#2 方案` 身份行 + 结算结果（交接事项 + 3 条问题清单）+ 时间线 4 条 +「决定在阶段上做」说明 + `打开阶段` | refs/task-detail__{desktop,tablet,mobile}__dark__stage-record.png |
| `orchestrate` | 编排任务（`kind=orchestrate`，`ready`）：`编排` 徽标 + 元信息含阶段 + 说明条「编排 agent 用它安排任务」；无评审区（`ready` 时本就没有）；底部只有 `关闭`/`打开阶段记录` | refs/task-detail__{desktop,tablet,mobile}__dark__orchestrate.png |
| `settle` | 结算任务（`kind=settle`，`done`）：`结算` 徽标 + 说明条「交付即完成、结果已写进阶段记录」；**没有评审区、没有通过的按钮**；底部 `关闭` + `打开阶段记录` | refs/task-detail__{desktop,tablet,mobile}__dark__settle.png |
| `loading` | 详情骨架（元信息 5 格 + 两个块骨架），页签保留可点 | refs/task-detail__{desktop,tablet,mobile}__dark__loading.png |
| `error` | 详情失败：顶部错误条「详情加载失败：保留上次数据」+ `重试`；正文仍在（不白屏）；`阶段记录` 页签仍可用（阶段数据独立取） | refs/task-detail__{desktop,tablet,mobile}__dark__error.png |

## 交互

1. 元信息里的 `阶段` 与底部 `打开阶段` → 打开阶段面板（关闭任务详情抽屉、打开阶段抽屉，URL 从 `?task=` 换成 `?stage=`）。
1.1 阶段记录页签的结算结果读阶段 DTO：`handoff_md` / `issues` / `settled_at` / `settled_by`，结算任务号取 `last_settle_task_id`（派生字段）；结算在跑时页签显示「结算任务 t_… 已派出，等 agent 交回」，不显示半成品结果。
2. `阶段记录` 页签纯只读：没有任何写操作按钮（写操作只有 `打开阶段` 这一处跳转）。
3. 结算任务详情里若被误发 `decide`（例如旧前端缓存）：409 `settle_no_review` → 行内错误条「结算任务不走评审：结果已经记在阶段上」+ 隐藏评审区。
4. `orchestrate` 任务被 reject → 回 `ready`，说明条追加「上次被驳回：<reason>」（既有驳回原因展示不变）。

## 数据来源

任务 DTO（新增 `project_stage_id` / `stage_key` / `stage_label`）+ `GET /v1/stages?id=<project_stage_id>`（阶段记录页签与元信息里的阶段徽标）。

## 不做

- 不在任务详情里放 `推进` / `回退` / `结算`（决定只在阶段上；方案 §3.4）。
- 不给结算任务做「驳回 / 重派」（重派 = 阶段面板的「重新结算」）。
- 不做任务级的阶段切换（任务归属阶段由平台在建任务时定：白名单 + 当前 open 阶段，§7.2）。
