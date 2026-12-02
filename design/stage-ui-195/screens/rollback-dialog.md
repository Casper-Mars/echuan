# 屏：rollback-dialog（回退弹层）

> 出处：技术方案 §7.6「回退：人看完结算后做另一个决定」+ §6.6 错误码 `stage_not_done`。
> 承载：`web/src/features/board/RollbackDialog.tsx`（新增），复用 `ui/ConfirmModal` 的底座（`Modal`），但内容不是一句话确认，而是「选目标 + 理由 + 影响提示」。

> 主题：**暗色 = 默认与验收基准**（`refs/<screen>__<viewport>__dark__<state>.png`），亮色 `__light__` 为对照；两套都在 `refs/`（`check.mjs` 按亮色命名校验存在性）。

## 目标

让人在**知道后果**的前提下把某条已完成阶段重新打开：它能退到哪些段、退下去以后下游怎么办、已有任务会不会丢。

## 结构

居中浮层，宽 `min(560px, 100vw)`，四段：

1. **标题**「回退到哪个阶段？」+ 关闭图标。
2. **目标选择**（`ui/StageTargetList`，单选列表，不是下拉）：只列 `status === 'done'` 的阶段，每行 —— `#1 立项` + `已完成 11-26 11:20` + `已结算` 小标（`settled_at` 非空时才显示）；选中行 `action.primary` 描边 + 单选圆点。默认不预选（避免误提交），首行给出「请选择要重新开始的阶段」。
3. **理由**（`ui/TextArea`，label「回退理由（可空）」，placeholder「例如：并发口径不一致，需要回到方案段重新定」）：可空；说明「理由会写进这张回退编排任务的正文，编排 agent 据此重新安排这一段。」
4. **影响提示**（`ui/Alert` tone=warning，随选中项动态）：
   - 「`#2 方案` 将重新开始（进行中）；它的下游 `#3 实施` 退回待开始。」
   - 下游有任务时追加数字：「`#3 实施` 里现有 3 个任务会保留原样，但暂停派单，等这一段重新开始后自动可领。」
   - 有归属该阶段的问题清单时追加：「这次回退会把结算里归属 `#2 方案` 的 2 条问题带进编排任务正文。」（`issues[].stage` 命中）
5. **身份只读行**（`ui/IdentityBadge variant="line"`）：`● 以 zhang 身份回退 [改]`——与推进确认同一份身份，弹层里不重复问（G7 定案）。
6. **底部**：`取消`（ghost）……`回退`（danger，未选目标时禁用 + `title`「先选一个阶段」）。

## 使用 token

`surface.canvas` `surface.raised` `surface.overlay` `border.subtle` `border.default` `action.primary` `feedback.danger` `feedback.warning` `feedback.success` `text.primary` `text.muted` `space.2~5` `radius.8/12` `shadow.e3` `focus.ring`

## 组件

`ui/StageTargetList`（新增）、`ui/TextArea`、`ui/Alert`、`ui/Button`、`ui/IconButton`；底座 `ui/ContentModal`（`Modal`，居中，`withCloseButton=false` 自绘头部）。

## 断点

| 断点 | 形态 |
|---|---|
| ≥1280 | 居中浮层 560 宽，垂直居中，最大高度 80vh 内部滚动 |
| 768–1279 | 居中浮层 `min(560px, 92vw)` |
| <768 | 底部 sheet：贴底、圆角只在上、`max-height: 88vh`，底部按钮 44 高整宽（`回退` 主、`取消` 次），目标列表可滚动 |

## 状态矩阵

| 状态 | 内容 | 截图 |
|---|---|---|
| `default` | 两条 done 阶段可选（立项、方案），选中「方案」；理由已填一句；提示「`#2 方案` 重新开始，下游 `#3 实施` 退回待开始」；`回退` 可用 | refs/rollback-dialog__{desktop,tablet,mobile}__dark__default.png |
| `empty` | **防御态（不作为验收路径）**：没有 done 阶段可退时，列表位置空态「还没有已完成的阶段，暂时没有可以回退的目标」+ 说明「阶段完成之后才能回退」；`回退` 禁用；`取消` 为唯一动作 | refs/rollback-dialog__{desktop,tablet,mobile}__dark__empty.png |
| `submitting` | 提交中：`回退` 变 loading + 禁用、`取消` 禁用、列表与理由只读（防重复提交）；浮层不关闭 | refs/rollback-dialog__{desktop,tablet,mobile}__dark__submitting.png |
| `error` | 409 `stage_not_done`（另一处已把它退掉或推进了）：顶部错误条「目标阶段已经不是已完成了，可能刚被回退」+ `刷新可回退阶段`；已选目标被标灰并取消选中 | refs/rollback-dialog__{desktop,tablet,mobile}__dark__error.png |

> **`empty` 是防御态（issue #228）**：本期首段 `open` 不再渲染回退入口（PRD §4.1），正常路径上只剩中间段 / 末段 `open` 与任意段 `done` 能打开本弹层，而这些格都至少有一个 done 阶段可退（首段 `done` 的目标就是首段自身）。因此 `empty` 只在**并发或数据不同步**（阶段状态刚被别处改掉、阶段行与流程配置对不上）时落到。分支与 refs 保留，**不作为验收路径**，也不许当死代码删。

## 交互

1. 提交 `POST /v1/stages/rollback {target_stage_id, actor, reason?}`；`actor` = 页头身份（不是弹层里的输入框）。
2. 成功：关闭浮层 → 阶段条与看板刷新（目标变进行中、下游变待开始/已退回）→ toast「已回退到「#2 方案」，下游 1 个阶段退回待开始」→ 打开目标阶段面板（让人立刻看到新一张回退编排任务在跑）。
3. `404`（目标不属于本项目）与 `409 stage_not_done` 同 `error` 态；其它非 2xx → 同位置错误条 + 服务端原文 + `重试`。
4. Esc / 点遮罩 = 取消（不提交）；`submitting` 期间禁用两者。
5. 焦点管理：打开时焦点进列表首项；关闭回焦到「回退」按钮。

## 数据来源

阶段列表复用看板已拉的 `GET /v1/stages?project_id=`（筛 `status === 'done'`）；不额外请求。`issues` 来自目标阶段自身 DTO（只做提示，不参与请求）。

## 不做

- 不做「回退到未完成阶段」（后端只接受 done，前端不给非法选项）。
- 不要求先结算才能回退（方案 §7.6：回退不需要结算）。
- 不在这里列全部下游任务（只给数量与「保留但暂停派单」的口径，避免弹层变成任务列表）。
