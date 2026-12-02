# 组件规格（阶段交互增量，issue #195）

> 本文件是**增量**：`web/src/ui/` 既有 22 个组件的规格仍在 `design/components.md`，本卡不改写它们，只补「本卡要动的口径」。落地方式 = 把本文件的三节（`## 总览（增量）`、`## 新增组件`、`### ui/IdentityBadge

- 用途：自述身份的唯一表达（页头 chip / 弹层只读行两种形态）。
- 为什么不能复用既有组件：`ui/Chip` 是只读的等宽标识、`ui/KindBadge` 表达任务类型、`ui/StatusPill` 表达状态——三者都不能承载「可点开改 + 未设定态 + 与 actor 校验规则绑定」这一个语义；单独一个组件才能把「身份」这件事收敛到一处。
- 结构：`variant="chip"`（页头）= 圆点 + 「身份」+ 名字 + 可点击；`variant="line"`（弹层）= 圆点 + 「以 **zhang** 身份推进」+ `改`（末段 / 唯一段的确认弹层写「以 **zhang** 身份完成」；或「身份未设定：这会让推进不可用」+ `去页头设定`）。
- 使用 token：`surface.overlay` `surface.raised` `border.subtle` `border.default` `action.primary-text` `feedback.success`（已设定圆点）`feedback.warning`（未设定）`text.primary` `text.muted` `radius.pill/8` `text.caption`
- 变体：`set`（默认，绿点）/ `unset`（warning 底 + 黄点）。
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 淡底描边 + 圆点 + 名字 | `surface.overlay` |
| hover | 描边加深 | `border.default` |
| focus-visible | 2px 焦点环 | `focus.ring` |
| disabled | 不使用（身份入口始终可点；未设定时用 `unset` 变体） | — |
| loading | 不使用 | — |
| empty | `unset` 变体：「身份 未设定」，页头可点、弹层里给「去页头设定」 | `feedback.warning` |

- 校验口径：1–64 字符、trim 后非空、不以 `agent:` 开头（方案 §6.5）。校验不通过时入口标红一行说明，不允许保存。
- 可访问性：`button` + `aria-label`（「当前身份 zhang，点开可改」/「身份未设定，点开设定」）；弹层里的只读行用 `<p>` 而不是可聚焦控件，`改` 是独立按钮。
- 反例：把身份做成弹层里的必填输入框（每次推进都要填，一键动作变成一件事）；或把身份读取自 URL / 隐藏字段（审计字段就不是人填的了）。

## 既有组件的增量口径`）追加到 `design/components.md` 末尾，并把新增行并入其总览表（见 `handoff.md` §如何 cp 进 repo）。
> 红线不变：业务页面（`web/src/features/**`）不得 `import '@mantine/core'`，只能用 `web/src/ui/index.ts` 的出口。验收：`grep -r "@mantine/core" web/src/features` 必须为空。
> 17 个 semantic 角色不变；**本卡不新增 token、不新增 hex**。阶段的状态色一律复用既有语义色（见下）。

## 总览（增量）

导出面从 22 → **34 个组件**（新增 12 个；`ui-imports-check.mjs` 需同步该数字）。

| 自有组件 | 底层（Mantine 8） | 出现在哪些屏 | 新增/既有 |
|---|---|---|---|
| `ui/StageBar` | `Paper` + `ScrollArea` + `Flex` | 看板、阶段任务清单 | 新增 |
| `ui/StageChip` | `UnstyledButton` | 同上（由 StageBar 渲染） | 新增 |
| `ui/StageStatusPill` | `Badge` | 看板、阶段面板、阶段任务清单、任务详情 | 新增 |
| `ui/StageDetailPanel` | `Drawer`（经 `ui/DetailSheet`） | 看板、阶段任务清单、任务详情（跳转入口） | 新增 |
| `ui/StageSettlement` | `Stack` + `MarkdownViewer` + `List` | 阶段面板、任务详情「阶段记录」 | 新增 |
| `ui/StageDecision` | `Group` + `Button` | 阶段面板、移动端底部操作条 | 新增 |
| `ui/StageTimeline` | `Timeline` | 阶段面板、任务详情「阶段记录」 | 新增 |
| `ui/PlatformTaskBadge` | `Badge`（outline）+ `ThemeIcon` | 任务列表、阶段面板、任务详情、收件箱 | 新增 |
| `ui/PlatformTaskRow` | `UnstyledButton` | 阶段面板「编排过程」栏、阶段任务清单 | 新增 |
| `ui/StageGroup` | `Paper` + `Divider` | 阶段任务清单 | 新增 |
| `ui/StageTargetList` | `Radio.Group` + `Radio.Card` | 回退弹层 | 新增 |
| `ui/IdentityBadge` | `UnstyledButton` + `Badge` | 看板页头、推进确认、回退弹层 | 新增 |
| `ui/DetailSheet` | `Drawer` | — | 既有（新增 `width` prop） |
| `ui/Segmented` | `SegmentedControl` | 任务详情页签、看板视图切换 | 既有（首个真实使用方） |
| `ui/TaskCard` | `UnstyledButton`+`Paper` | — | 既有（徽标槽位支持平台徽标） |

## 阶段的状态色映射（不许新增 token）

| 阶段状态 | 语义 | 色（semantic role） | 徽标文案 |
|---|---|---|---|
| `pending` | 未到 | `border.subtle` + `text.muted` | 待开始 |
| `open` | 进行中（唯一） | `action.primary` | 进行中 |
| `done` | 已完成 | `feedback.success` | 已完成 |
| `pending` + 上游回退 | 已退回 | `feedback.warning` | 已退回 |

`已退回` **不是**第四种 `status`：它由 `status === 'pending'` 且 `notes` 里存在 `action === 'suspended'` 推出（方案 §7.6 只回退下游到 pending，没有额外列）。派生函数 `stageTone(stage)` 放在 `web/src/lib/stage.ts`，页面与 ui 都从它取，不各写一份。

## 新增组件

### ui/StageStatusPill

- 用途：阶段状态的唯一视觉表达（不要拿 `ui/StatusPill` 复用：那是任务七态，文案与色板不同口径）。
- 结构：圆点 + 文案；高 22，`text.caption`；与 `ui/StatusPill` 同几何（并排放不跳动）。
- 使用 token：`surface.overlay` `border.subtle` `action.primary` `feedback.success` `feedback.warning` `text.muted`
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 淡底 + 语义色圆点 + 文案 | 见上 |
| hover | 无变化（非交互） | — |
| focus-visible | 无变化（非交互） | — |
| disabled | 不使用（状态是数据不是控件） | — |
| loading | 不使用（加载中整条用骨架） | — |

- 可访问性：文案本身即语义，不靠颜色；`title` 给「第 2 段 · 进行中」。
- 反例：只画圆点不写文案；用任务状态色板表达阶段。

### ui/StageChip

- 用途：阶段条上的一个阶段。
- 结构：`#2`（mono caption）→ `方案`（`text.small`，单行省略 + `title`）→ `StageStatusPill` → `3 未完成`（caption，仅 >0 显示）→（done）`11-26 14:40`。
- 几何：内距 `space.3` × `space.4`；最小宽 desktop 156 / tablet 168 / mobile `min(64vw,220px)`；圆角 `radius.12`。
- 变体：`pending` / `open` / `done` / `rolled-back`（`data-state`）。
- 使用 token：`surface.raised` `surface.overlay` `border.subtle` `border.default` `action.primary` `feedback.success` `feedback.warning` `text.primary` `text.muted` `space.2~4` `radius.12` `shadow.e1/e2`
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest（pending） | 描边 + 72% 透明度 | `border.subtle`, `text.muted` |
| focused（open） | 品牌描边 + 左侧 2px 竖条 + `shadow.e2` + 顶线渐光 | `action.primary` |
| hover | 描边加深一档，不上位移（避免条内抖动） | `border.default` |
| focus-visible | 2px 焦点环，偏移 2px，自动滚入视口 | `focus.ring` |
| disabled | 不适用（每条都可打开） | — |
| loading | 用 `.sk` 骨架块（宽同 chip），不显示徽标 | `surface.overlay` |
| invalid | 不适用 | — |

- 可访问性：`button`；`aria-current="step"` 只给 `open` 那条；`aria-label` =「第 2 段，方案，进行中，3 个未完成任务」。
- 反例：在 chip 里放「推进」按钮（整条可点 + 内嵌按钮 = 误触；决定在面板）。

### ui/StageBar

- 用途：按 `ordinal` 横向排开全部阶段，`open` 高亮，尾部可挂提示条。
- 结构：滚动容器（`ScrollArea`，`scroll-snap: x mandatory`）→ N 个 `StageChip` + N-1 个 `→` 连接符 → 移动端上方「第 N / N 段 · <label>」指示器 → 可选尾部提示（`ui/Alert`）。
- 使用 token：`space.2~4` `border.subtle` `text.muted` `surface.overlay`
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 条内横向排布，无滚动条（`ScrollArea` 隐藏轨道） | — |
| hover | 由 chip 承担 | — |
| focus-visible | 条容器不聚焦（焦点在 chip） | `focus.ring` |
| disabled | 项目 `closed`：整条只读，chip 仍可打开面板（面板内动作禁用） | `text.muted` |
| loading | 3 个骨架 chip，宽度同断点 | `surface.overlay` |
| error | 位置换成 `ui/Alert` tone=danger + `重试`；**不占位消失**（避免下方看板跳动） | `feedback.danger` |
| empty | 理论上不会空（阶段在项目创建时物化，§7.1）；若返回 0 条 → 一行「这个项目没有阶段记录」+ `刷新` | `text.muted` |

- 可访问性：容器 `role="group"` + `aria-label="阶段"`；`←/→` 在 chip 间移动焦点。
- 反例：把阶段条做成下拉选择器（那就变成「当前阶段选择器」，与本方案「不存 current_stage」冲突）。

### ui/StageDetailPanel

- 用途：某一条阶段的详情面板（人做三个决定的地方）。
- 结构：头部（`#2 方案` + `StageStatusPill` + `第 2 / 3 段` + 关闭）→ 结算结果（`StageSettlement`）→ 决定区（`StageDecision`）→ 时间线（`StageTimeline`）→ 任务区（业务任务分组 + 编排过程栏 `PlatformTaskRow`）。
- 使用 token：`surface.canvas` `surface.raised` `border.subtle` `border.default` `action.primary` `text.primary` `text.muted` `space.3~6` `shadow.e3`
- 变体：`open`（决定区顶线品牌渐变）/ `readonly`（`done`/`pending`，决定区灰描边）。
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 右侧抽屉 760，正文滚动，底部操作条（移动） | `surface.canvas` |
| hover | 由内部组件承担 | — |
| focus-visible | 焦点环按内部组件 | `focus.ring` |
| disabled | 三个动作按 `StageDecision` 规则禁用并给原因 | `text.muted` |
| loading | 分区骨架（头保留） | `surface.overlay` |
| error | 顶部 `ui/Alert` danger + `重试`；动作全禁用 | `feedback.danger` |
| empty | 结算区空态 / 时间线空态 / 任务区空态三处分别有空态，**不出现整屏空白** | `text.muted` |

- 可访问性：`role="dialog"`（`Drawer` 提供）、Esc 关闭、初始焦点落头部；`aria-label` =「阶段：方案」。
- 反例：面板里出现「审核结算」按钮（结算不审批）；面板里做阶段切换下拉。

### ui/StageSettlement

- 用途：一次结算的只读结果（交接事项 + 问题清单 + 时间/人）。
- 结构：标题行（`结算结果` + `重新结算` ghost）+ 副行（`张三 于 11-26 14:02 结算` + 结算任务 chip）+ 交接事项（`MarkdownViewer`，标题从 h3 起）+ 问题清单（有序列表，每条：序号 + 归属阶段徽标 + 详情）。
- 使用 token：`surface.raised` `border.subtle` `text.primary` `text.muted` `space.2~4` `radius.12` `text.small`
- 变体：`editable`（可重新结算，阶段 open）/ `readonly`（任务详情页签、done 阶段）。
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 交接事项 markdown + 问题清单 | `surface.raised` |
| hover | `重新结算` hover 淡底 | `surface.overlay` |
| focus-visible | `重新结算` 焦点环 | `focus.ring` |
| disabled | `重新结算` 禁用（结算在跑 / 阶段非 open）+ 原因行 | `text.muted` |
| loading | 3 行骨架 | `surface.overlay` |
| error | 读取失败 → 行内 `ui/Alert` + `重试` | `feedback.danger` |
| empty | 「尚未结算」+ 为什么 + `结算` 主按钮（阶段 open 时） | `text.muted` |

- 可访问性：`交接事项` / `问题清单` 各有小标题，列表用 `<ol>`；markdown 渲染白名单同 `ui/MarkdownViewer`。
- 反例：把交接事项做成可编辑 textarea（那是编排 agent 的产物，改动走重新结算）。

### ui/StageDecision

- 用途：`推进` / `完成` / `回退` 三个决定的唯一落点 + 禁用原因；**阶段面板底栏与它共用同一组派生**。
- 派生口径（设计卡返工点 1）：`lib/stage.ts` 导出 `stageActions(stage, { openTasks, settling })` → `{ canAdvance, canRollback, canSettle, showRollback, advanceLabel, reason }`；决定区、桌面底栏、移动端底栏三处**只读这一份结果**。同一屏不允许出现「决定区禁用、底栏可点」。禁用按钮 `title` 与 `aria-describedby` 指向同一条 `#decision-reason`。
- **段位（issue #228，PRD §4.1）**：`stageActions` 额外读段位（首段 / 中间段 / 末段 / 唯一段，按阶段 `ordinal` + 序列长度判定）→
  `advanceLabel` = 末段 / 唯一段 `'完成'`，其余 `'推进'`；
  `showRollback` = `done` 恒真，`open` 时首段与唯一段为假（**不渲染**，不是置灰）。
- 结构：提示句（一句）→ 按钮组（`advanceLabel` primary + `回退` default〔`showRollback` 为假时不渲染〕+ 结算 ghost 在结算区标题行）→ 原因行（`role="note"` id=`decision-reason`，1–3 行）。
- 使用 token：`action.primary` `border.default` `feedback.warning` `text.muted` `space.2/3` `radius.8`
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 主按钮可点（open + `settled_at` + `open_tasks === 0`）；按钮字是 `advanceLabel`（末段 / 唯一段「完成」） | `action.primary` |
| hover | 主按钮加深 | `action.primary-hover` |
| focus-visible | 焦点环 | `focus.ring` |
| disabled | 置灰 + 原因行；`title` 同步原因 | `text.muted` |
| loading | 提交中：按钮 loading、两个按钮都禁用、原因行显示「正在提交」 | `text.muted` |
| invalid | 不适用 | — |
| done-only | 只渲染 `回退` + note「这一段已完成：zhang 于 … 推进。」（末段 / 唯一段的动词是「完成」） | `text.muted` |
| first-open（v3） | 首段 open：`推进` + `结算`，**没有 `回退`**（DOM 里没有） | `action.primary` |
| only-open（v3） | 唯一段 open：只有 `advanceLabel`（= `完成`），没有 `推进`、没有 `回退` | `action.primary` |

- 可访问性：禁用不用 `aria-hidden`；原因行 `role="note"` 挂在按钮的 `aria-describedby` 上（读屏能听到为什么不能点）。
- 反例：只置灰不给原因（本期明确要「禁用原因」）；底栏自己算一遍启用态（返工点 1 就是这么来的）。

### ui/StageTimeline

- 用途：阶段动作流水（`notes[]`）的只读渲染。
- 结构：`Timeline` 每项一个点（颜色按 action）→ 动作文案 → 主体（`by`）→ 关联任务 chip。
- 动作 → 文案与配色：`opened` 进入阶段（primary）/ `settle` 派结算（muted）/ `settled` 结算已交付（success）/ `advance` 推进 · 阶段完成（primary；**末段 / 唯一段写「完成 · 阶段完成」**，action 名不变）/ `rollback` 被回退到此（warning）/ `suspended` 因「<from>」回退退回待开始（warning，`from` 取自 `notes`）。
- 使用 token：`action.primary` `feedback.success` `feedback.warning` `border.subtle` `text.muted` `text.small` `space.2/3`
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 时间 + 文案 + 主体 + 任务 chip | 见上 |
| hover | chip hover 淡底 | `surface.overlay` |
| focus-visible | chip 焦点环 | `focus.ring` |
| disabled | 不适用（只读） | — |
| loading | 3 行骨架 | `surface.overlay` |
| error | 不单独报错（随面板/页签错误条） | — |
| empty | 「还没有动作记录」 | `text.muted` |

- 可访问性：`<ol>` 语义；时间用 `time` 元素带 `datetime`。
- 反例：把任务事件（`task_events`）混进阶段流水（两套事实不合并，见缺口清单）。

### ui/PlatformTaskBadge

- 用途：把 `编排` / `结算` 与业务类型徽标在视觉上分开。
- 结构：描边框 + 前缀图标（`ThemeIcon`，16）+ 固定文案；`kind === 'orchestrate'` → 编排，`'settle'` → 结算。
- 使用 token：`feedback.info`（描边与图标）/`text.primary`（文字）/`surface.overlay` `radius.4` `text.caption`
- 变体：`orchestrate` / `settle`（文案不同，色相同：平台任务是一个「类别」，不是两种状态）。
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 淡底 + 虚线？否：实线描边 + 图标 + 文案 | `feedback.info` |
| hover | 无变化（非交互；外层的 `PlatformTaskRow` 承担 hover） | — |
| focus-visible | 无变化 | — |
| disabled | 不适用 | — |
| loading | 不使用 | — |

- 可访问性：文案「编排」「结算」可读；不要只给图标。
- 反例：用 `ui/KindBadge` 假装平台类型（业务类型的色与位置是「类型」，平台任务是「平台内部工作」，必须能一眼分开）。

### ui/PlatformTaskRow

- 用途：「编排过程」栏与阶段任务清单里的一行平台任务。
- 结构：`PlatformTaskBadge` → 标题（单行省略 + `title`）→ 任务状态（`ui/StatusPill`）→ 时间 → `task_id`（mono，移动端截 8 字符 + 复制）。
- 使用 token：`surface.canvas` `border.subtle` `text.primary` `text.muted` `space.2/3` `radius.8` `text.small` `text.caption`
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 白底描边一行 | `surface.canvas` |
| hover | 描边加深（可点进任务详情） | `border.default` |
| focus-visible | 焦点环 | `focus.ring` |
| disabled | 不适用 | — |
| loading | 1 行骨架 | `surface.overlay` |
| error | 不单独报错（随列表错误条） | — |
| empty | 栏内空态「这一段还没有平台任务」 | `text.muted` |

- 可访问性：`button`；`aria-label` =「编排任务：<标题>，<状态>」。
- 反例：把平台任务塞进业务任务的分组列表（要求原文：单独成栏）。

### ui/StageGroup

- 用途：阶段任务清单里的一段（组头 + 业务任务分组 + 编排过程栏）。
- 结构：组头（`#2 方案` + `StageStatusPill` + 计数 + `打开阶段`）→ 两栏（业务任务 `1fr` / 编排过程 `320`，<1280 堆叠）。
- 使用 token：`surface.raised` `border.subtle` `surface.overlay` `text.muted` `space.3~5` `radius.12` `text.h3`
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 组头 + 两栏 | `surface.raised` |
| hover | 组头 `打开阶段` hover 淡底 | `surface.overlay` |
| focus-visible | `打开阶段` 焦点环 | `focus.ring` |
| disabled | `pending` 组：组头降透明度 + 一行「这一段还没开始，任务暂不派单」 | `text.muted` |
| loading | 组内骨架卡 | `surface.overlay` |
| error | 不单独报错（随列表错误条） | — |
| empty | 组内无任务：一行空态（业务/编排分开两句） | `text.muted` |

- 可访问性：`<section aria-labelledby>` 指向组头；计数写成「3 个业务任务 · 1 个编排过程」。
- 反例：用折叠面板藏起 pending 段（回退后历史任务要看得到）。

### ui/StageTargetList

- 用途：回退弹层里选目标阶段（单选列表，不是下拉）。
- 结构：`Radio.Card` 每行：`#1 立项` + `已完成 11-26 11:20` + `已结算` 小标；选中行品牌描边 + 圆点。
- 使用 token：`surface.raised` `surface.overlay` `border.subtle` `border.default` `action.primary` `feedback.success` `text.muted` `space.2~4` `radius.8` `text.small`
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 描边行、未选中 | `border.subtle` |
| hover | 描边加深 | `border.default` |
| focus-visible | 整行焦点环 | `focus.ring` |
| disabled | 提交中：整列表只读 | `text.muted` |
| loading | 2 行骨架 | `surface.overlay` |
| error | 目标已失效：该行标记 + 取消选中（由父层控制） | `feedback.warning` |
| empty | 「还没有已完成的阶段，暂时没有可以回退的目标」 | `text.muted` |

- 可访问性：`Radio.Group` 语义；列表项文案含序号与完成时间。
- 反例：用 `<Select>` 下拉（看不到「完成时间/已结算」，选错代价高）。

### ui/IdentityBadge

- 用途：自述身份的唯一表达（页头 chip / 弹层只读行两种形态）。
- 为什么不能复用既有组件：`ui/Chip` 是只读的等宽标识、`ui/KindBadge` 表达任务类型、`ui/StatusPill` 表达状态——三者都不能承载「可点开改 + 未设定态 + 与 actor 校验规则绑定」这一个语义；单独一个组件才能把「身份」这件事收敛到一处。
- 结构：`variant="chip"`（页头）= 圆点 + 「身份」+ 名字 + 可点击；`variant="line"`（弹层）= 圆点 + 「以 **zhang** 身份推进」+ `改`（末段 / 唯一段的确认弹层写「以 **zhang** 身份完成」；或「身份未设定：这会让推进不可用」+ `去页头设定`）。
- 使用 token：`surface.overlay` `surface.raised` `border.subtle` `border.default` `action.primary-text` `feedback.success`（已设定圆点）`feedback.warning`（未设定）`text.primary` `text.muted` `radius.pill/8` `text.caption`
- 变体：`set`（默认，绿点）/ `unset`（warning 底 + 黄点）。
- 状态矩阵：

| 状态 | 表现 | 使用 token |
|---|---|---|
| rest | 淡底描边 + 圆点 + 名字 | `surface.overlay` |
| hover | 描边加深 | `border.default` |
| focus-visible | 2px 焦点环 | `focus.ring` |
| disabled | 不使用（身份入口始终可点；未设定时用 `unset` 变体） | — |
| loading | 不使用 | — |
| empty | `unset` 变体：「身份 未设定」，页头可点、弹层里给「去页头设定」 | `feedback.warning` |

- 校验口径：1–64 字符、trim 后非空、不以 `agent:` 开头（方案 §6.5）。校验不通过时入口标红一行说明，不允许保存。
- 可访问性：`button` + `aria-label`（「当前身份 zhang，点开可改」/「身份未设定，点开设定」）；弹层里的只读行用 `<p>` 而不是可聚焦控件，`改` 是独立按钮。
- 反例：把身份做成弹层里的必填输入框（每次推进都要填，一键动作变成一件事）；或把身份读取自 URL / 隐藏字段（审计字段就不是人填的了）。

## 既有组件的增量口径

### ui/DetailSheet（新增 `width` prop）

- 新增可选 `width?: number | 'md'`：`md` = 现状 720；数字按 px 推导到 `--radius-*`/间距同源。阶段面板用 `760`，任务详情保持默认。
- 其余（移动全屏、`concealed`、底部固定操作条）不变。实现里宽度必须由 token 推导（`var(--space-*)`/`calc`），不写裸 px。

### ui/Segmented（首个真实使用方）

- 用途从「暂保留」变为两处：任务详情页签（`详情/阶段记录`）、看板视图切换（`看板/按阶段`）。
- 新增可选 `size?: 'sm' | 'md'`（页签在抽屉头部用 `sm`）；`tone` 仍只有 `default`/`danger`。
- 无障碍：页签场景 `ariaLabel="任务视图"`，视图切换 `ariaLabel="看板视图"`；不改变 `radiogroup` 语义（**不用 `Tabs`**：页签在这里是视图切换，不是内容分区，换 `Tabs` 会引入第二套焦点模型）。

### ui/TaskCard（徽标槽位）

- 元信息行的类型徽标槽位允许传入 `ui/PlatformTaskBadge`：平台任务**不进看板列**，但收件箱「待审核」会同时出现业务任务与编排任务（`orchestrate` 需要人 `decide`，§7.7），此时卡片用平台徽标而不是 `KindBadge`。
- 其余几何、断行、省略规则不变（#122 / #180 口径继续生效）。

## 分层与复用红线

1. 业务页面只用 `web/src/ui/index.ts`；`ui/StageDetailPanel` 是容器组件，页面传数据与回调（`onSettle` / `onAdvance` / `onRollback`），不在组件里发请求——请求留在 `features/**`，与其他面板一致。
2. 阶段派生（状态徽标文案、`已退回` 判定、`open_tasks` 展示）集中在 `web/src/lib/stage.ts` 一处；页面不各写一份。
3. 新组件不引第三方库（无日期库、无 markdown 之外的解析器）；时间格式化沿用既有 `Intl` 用法。
