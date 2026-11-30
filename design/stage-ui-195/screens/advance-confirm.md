# 屏：advance-confirm（推进确认）

> 出处：技术方案 §7.5「推进：人看完结算后做决定」+ §6.6 错误码 `settle_required` / `stage_has_open_cards` / `stage_not_open` + §7.10 最后阶段。
> 承载：`web/src/features/board/AdvanceConfirm.tsx`（新增），底座 `ui/ConfirmModal`（`Modal`）。

> 主题：**暗色 = 默认与验收基准**（`refs/<screen>__<viewport>__dark__<state>.png`），亮色 `__light__` 为对照；两套都在 `refs/`（`check.mjs` 按亮色命名校验存在性）。

## 目标

把「按下去会发生什么」说清楚再执行：本阶段完成、下一阶段开始、平台会发一张编排任务；末段则告诉人「之后没有进行中的阶段了」。

## 结构

居中浮层，宽 `min(520px, 100vw)`：

1. **标题**：「推进到「#3 实施」？」（末段时「完成最后一个阶段？」）
2. **正文**（`ui/Alert` tone=info，3 行，随场景变）：
   - 「`#2 方案` 将标为已完成。」（**身份不写进正文**：改成下面的身份只读行，见 G7 定案）
   - 「`#3 实施` 变成进行中，平台给它建一张**编排任务**，编排 agent 会按白名单安排这一段的活。」
   - 「这一段的交接事项与问题清单会传给下一段，不用再抄一遍。」
   - 末段版：「这是最后一个阶段。完成后项目里没有进行中的阶段：新建任务前先关闭项目，或回退到某一段继续。」
3. **前置条件行**（只在被满足时出现，正常态全为 ✓ 灰字）：`已结算` / `业务任务全部完成`。
4. **身份只读行**（`ui/IdentityBadge variant="line"`）：`● 以 zhang 身份推进 [改]`；未设定时换成 `● 身份未设定：这会让推进不可用 [去页头设定]`（warning 底）。
5. **底部**：`取消`（ghost）……`推进`（primary；身份未设定时换成 `去设定身份`）。

## 页面上的错误 / 边界态（同一浮层，内容替换）

| 服务端 code | HTTP | 浮层表现 | 动作 |
|---|---|---|---|
| `settle_required` | 409 | 标题不变，正文换成 `ui/Alert` tone=warning：「这条阶段还没有结算结果，先结算再推进。」+ 明确「推进不再带结算参数：结算结果必须在阶段上」 | `去结算`（primary，关闭浮层并触发 `settle`）+ `取消` |
| `stage_has_open_cards` | 409 | `ui/Alert` tone=danger：「还有 2 个未完成业务任务，先处理完再推进。」+ **列任务号**（每条 `t_…` chip，可点进任务详情）+ 说明「平台任务（编排/结算）不算在内」 | `去取消任务`（default，逐条给 `POST /v1/tasks/cancel`）→ 用户回到面板 | 
| `stage_not_open` | 409 | `ui/Alert` tone=warning：「这个阶段已经不在进行中了（可能在另一个窗口被推进或回退）。」 | `刷新阶段`（primary）+ `关闭` |
| 其它非 2xx | — | `ui/Alert` tone=danger：服务端原文 + `重试` | `重试` / `关闭` |

这些提示**不降级成 toast**：动作没成功，就必须让浮层停在那儿并说清原因（toast 只用于成功后的轻确认）。

## 使用 token

`surface.canvas` `surface.raised` `border.subtle` `action.primary` `feedback.warning` `feedback.danger` `feedback.info` `text.primary` `text.muted` `space.2~5` `radius.8/12` `shadow.e3`

## 组件

`ui/ConfirmModal`（底座）、`ui/Alert`、`ui/Button`、`ui/Chip`。无新增组件。

## 断点

| 断点 | 形态 |
|---|---|
| ≥1280 / 768–1279 | 居中浮层，最大高度 80vh |
| <768 | 底部 sheet；按钮整宽 44 高（`推进` 上、`取消` 下） |

## 状态矩阵

| 状态 | 内容 | 截图 |
|---|---|---|
| `default` | 有下一阶段：标题「推进到「#3 实施」？」+ 三条说明 + 前置条件两行 ✓ | refs/advance-confirm__{desktop,tablet,mobile}__dark__default.png |
| `last` | 末段：标题「完成最后一个阶段？」+ 说明「完成后没有进行中的阶段」+ 前置条件两行 ✓；按钮仍是 `推进` | refs/advance-confirm__{desktop,tablet,mobile}__dark__last.png |
| `settle-required` | 409 `settle_required`：warning 条 + `去结算` 主按钮 | refs/advance-confirm__{desktop,tablet,mobile}__dark__settle-required.png |
| `open-cards` | 409 `stage_has_open_cards`：danger 条 + 两个任务号 chip + `去取消任务` | refs/advance-confirm__{desktop,tablet,mobile}__dark__open-cards.png |
| `stale` | 409 `stage_not_open`：warning 条「已经不在进行中了」+ `刷新阶段` + `关闭` | refs/advance-confirm__{desktop,tablet,mobile}__dark__stale.png |
| `identity-unset` | 页头身份未设定：warning 条「还没有设定你是谁」+ 身份行「身份未设定：这会让推进不可用 · 去页头设定」+ 主按钮 `去设定身份`（`推进` 不出现） | refs/advance-confirm__{desktop,tablet,mobile}__dark__identity-unset.png |

## 交互

1. 入口：阶段面板决定区 `推进`（可点状态才进得来）；**禁用态不进浮层**（禁用原因已写在面板里）。身份**不在这个弹层里填**：页头一次性设定，弹层只读显示 + `改`。
2. 提交 `POST /v1/stages/advance {stage_id, actor}`；成功 200 返回 `{stage, next_stage, created_task_id}`。
3. 成功：关闭浮层 → toast「`#2 方案` 已完成，`#3 实施` 已开始」→ 阶段条与看板刷新 → 面板切到刚被打开的下一阶段（`created_task_id` 存在时任务区「编排过程」里高亮那一行）。
4. 末段成功：关闭浮层 → toast「最后一段已完成」→ 阶段条进入 `last-done` 态（提示可关闭项目）。
5. 并发被抢（另一个窗口已推进）：`stale` 态，`刷新阶段` 后浮层关闭、面板重新拉数据。
6. `actor`（G7 定案）：**看板页头一次性设定身份**（`ui/IdentityBadge`，默认取 localStorage，点开可改；1–64 字符、不以 `agent:` 开头）；弹层里只读一行「以 zhang 身份推进 · 改」，`改` 打开同一个身份入口。身份为空时 `推进` 不可用、主按钮换 `去设定身份`（`identity-unset` 态）。理由：把身份放在决定旁边每次都问，会把「一键推进」变成一件事；放页头一次设定，审计字段仍然是**人填的**。

## 数据来源

阶段对象（本页已拉取）；`created_task_id` / `next_stage` 取推进响应。不改项目 DTO：界面上没有 `current_stage`。

## 不做

- 不做「跳过结算直接推进」（`settle_required` 是硬门禁，界面不给绕行）。
- 不在浮层里做结算（只给跳转）。
- 不在浮层里展示交接事项全文（面板里已经读过一遍，浮层只说「会传给下一段」）。
