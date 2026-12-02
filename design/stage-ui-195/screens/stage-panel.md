# 屏：stage-panel（阶段详情面板）

> 出处：技术方案 §8.5「阶段详情面板」+ §3.4 结算与决定 + §7.4/7.5/7.6 + PRD v0.3（issue #228）§4.1 / §4.2 / §4.4。**人的三个动作只在这里发生**（结算 / 推进或完成 / 回退），任务详情里没有这三个按钮。
> 承载：`web/src/features/board/StageDetailPanel.tsx`（新增），复用 `ui/DetailSheet`。

> **段位口径（issue #228，PRD v0.3 §4.1）**：动作集合按**项目实际的阶段序列**收敛，不写死「3 段」——首段 = 最小 `ordinal`，末段 = 最大 `ordinal`，单段配置（1 段）既是首段也是末段，两条规则同时生效。
> 三条规则：① **首段 `open` 不渲染「回退」**；② **末段 `open` 用「完成」替代「推进」**（唯一段同）；③ 中间段一字不改。判定依据：`GET /v1/stages` 每条带 `ordinal`，面板已有 `totalStages`；`GET /v1/flow` 的 `stages[].closing` 标末段（`web/src/api/types.ts:259`）。本期不改接口与项目逻辑。

> 主题：**暗色 = 默认与验收基准**（`refs/<screen>__<viewport>__dark__<state>.png`），亮色 `__light__` 为对照；两套都在 `refs/`（`check.mjs` 按亮色命名校验存在性）。

## 目标

让人在**一条阶段**上把三件事做完：看到这一段产出了什么（结算结果）、决定往下走还是回去改（推进或完成 / 回退）、看谁在什么时候动过这一段（时间线），并顺手处理这一段的任务。

## 结构（自上而下）

1. **面板头**：`#2 方案` + 阶段徽标 + 「第 2 / 3 段」（分母是流程配置的阶段总数，单段项目显示「第 1 / 1 段」）+ `project_id`；右侧关闭按钮。
2. **结算结果区**（`ui/StageSettlement`）
   - 有结算：标题行「结算结果」+ 右侧 `重新结算`（ghost，见决定区禁用规则）；副行「zhang 于 11-26 14:02 结算 · 上次结算任务 t_01J…（可点进任务详情）」——**任务号直接读阶段 DTO 的 `last_settle_task_id`**，不从 `notes` 反推。
   - `交接事项`：`handoff_md` 按 markdown 渲染（`ui/MarkdownViewer`），标题层级从 h3 起，避免抢面板标题。
   - `问题清单`：`issues[]` 逐条渲染 —— 序号 + 「归属 N 方案」阶段徽标（`issues[].stage` 映射到 `stage_label`；映射不到时显示原值）+ 详情文本；≥1 条时标题带计数。0 条时一行「这次结算没有提出待办问题」。
   - 无结算：空态块（不是白板）——标题「尚未结算」+ 说明「结算会派一张任务给编排 agent：它把这一段的交接事项与问题清单写回来，结果直接记在这条阶段上，不用你审批。」+ 主按钮 `结算`（仅 `status=open` 显示）。
   - 结算进行中（`settling_task_id` 非空、`settled_at` 仍空）：说明「结算任务 t_… 已派出，等编排 agent 交回结果」+ 该任务号 + 派出时间（时间取该任务 `create_time`）；`重新结算` 禁用，原因「这张结算还没交回：平台会复用同一张，不会重复派」。**判定只看 `settling_task_id` 是否非空**，不看 `notes`。
3. **决定区**（`ui/StageDecision`，唯一放了三个动作的地方）
   - 一句提示：`open` → 「这一段做完了吗？往下走，还是回去改？」；**末段 / 唯一段 `open`** → 「这一段做完了吗？完成后项目里没有进行中的阶段。」（PRD §4.2）；`done` → 「这一段已完成，只读」；`pending` → 「这一段还没开始」。
   - 动作按钮**按段位 × 状态收敛**（逐格对照见下方「段位 × 状态动作矩阵」）：
     - 首段 `open`：`推进`（primary）+ `结算 / 重新结算`（ghost，落在结算区标题行）；**没有 `回退`**
     - 中间段 `open`：`推进`（primary）+ `回退`（default）+ 结算（ghost，同前）——**一字不改**
     - 末段 `open`：**`完成`**（primary，替代 `推进`）+ `回退` + 结算（ghost）
     - 唯一段 `open`：**`完成`**（primary）；**没有 `回退`**；结算照旧——两条规则同时生效
     - 任意段 `done`：只 `回退`（首段 `done` 的回退目标是首段自身）
     - `pending` / 已退回：不出任何动作按钮，只留说明
   - 底栏组成（与决定区同一组派生，不另算）：
     - 桌面 = `关闭` + [`回退` —— 首段 / 唯一段 `open` 不渲染] + [`推进` 或 `完成`]（结算入口只在结算区标题行，不重复）
     - 移动端 = `关闭` + `结算` + [`回退`] + [`推进` 或 `完成`]（固定底栏，结算必须一屏可达）
   - **底栏与决定区共用同一组派生**（`stageActions(stage, { openTasks, settling, segment })` → `canAdvance / canRollback / canSettle / showRollback / advanceLabel / reason`）：同一屏不允许出现两个结论。其中
     `advanceLabel` = 末段 / 唯一段 `'完成'`，其余 `'推进'`；
     `showRollback` = `status === 'done' || (status === 'open' && segment 不是首段、也不是唯一段)`（**不渲染 ≠ 置灰**）。
     禁用时底栏按钮同样 `disabled`，`title` 与 `aria-describedby` 指向决定区的同一条原因文案（`#decision-reason`）。这是设计卡返工点 1 的落点，本期把段位并进同一条派生（PRD M3：决定区与底栏结论不一致的屏数必须为 0）。
   - **只渲染有意义的动作**，**禁用与禁用原因**写按钮下方 `.decision-note`，不是只给置灰：
     - `status !== open` → 没有主按钮与结算按钮（`done` 的重新结算一并禁用），原因「只有进行中的阶段能推进或结算」（末段 / 唯一段换词为「…能完成或结算」）；
     - `settled_at` 空 → 主按钮禁用，原因「先结算，再决定：推进要求这条阶段上已经有结算结果。」（末段 / 唯一段为「…完成要求这条阶段上已经有结算结果。」，PRD §4.4 逐字）+ 行内链接「去结算」（同页滚动到结算区，不发请求）；
     - `open_tasks > 0` → 主按钮禁用，原因「还有 2 个未完成业务任务：t_01J…、t_01J…」+「去取消任务」（`POST /v1/tasks/cancel`，见 §7.8 出口）；
     - 全部满足 → 原因行「已结算、业务任务全部完成：可以推进。」；**末段 / 唯一段「已结算、业务任务全部完成：可以完成。」**（PRD §4.2 逐字）；
     - `done` → 只显示 `回退`（唯一动作）+ note「这一段已完成：zhang 于 11-26 14:40 推进。」；**末段 / 唯一段这一行的动词是「完成」**（PRD §4.2 逐字：「这一段已完成：zhang 于 11-26 14:40 完成。」）。
   - **回退口径（issue #228 改写）**：
     - 渲染条件：`status === 'done'`，**或**（`status === 'open'` **且不是首段、也不是唯一段**）。首段 `open` 与唯一段 `open` **不渲染**这颗按钮——DOM 里没有，不是置灰；决定区、桌面底栏、移动底栏三处同一结论，键盘从面板头遍历到底栏也遇不到能打开回退弹层的入口（PRD AC6）。
     - 首段 `done` 保留回退，**目标是首段自身**（回到第一段改）；唯一段 `done` 同理（单段项目完成后唯一的收尾动作就是回退，重开这一段）。
     - **空态 = 防御态**：没有 `done` 阶段可退时点击后，回退弹层给空态「暂时没有可以回退的目标」（`screens/rollback-dialog.md` 的 `empty`）。本期删掉首段 `open` 的回退入口之后，正常路径上**不可达**：其余能渲染回退的格（中间段 / 末段 `open`、任意段 `done`）都至少有一个 done 阶段可退，首段 `done` 的回退目标就是首段自身。它只在**并发或数据不同步**（阶段状态刚被别处改掉、阶段行与流程配置对不上）时仍会落到。**不作为验收路径**；分支与 refs（`refs/rollback-dialog__*__empty.png`）都保留，**谁都不许当死代码删**。
4. **时间线**（`ui/StageTimeline`，只读）
   - `notes[]` 逐条一行：时间（`MM-DD HH:mm`）+ 动作标签 + 主体 + 关联任务 chip（可点进任务详情）。
   - 动作标签固定 6 个（§8.2 的 action 全集）：进入阶段 / 派结算 / 结算已交付 / 推进（阶段完成）/ 被回退到此 / 因「<from>」回退退回待开始。`suspended` 条目**直接用 `from` 渲染**（`{action:"suspended", from:"方案", from_key:"solution"}` → 「因「方案」回退退回待开始」），前端不做 ordinal → label 映射。
   - **末段 / 唯一段的「完成」记录**：动作仍是 `advance`（接口与 action 名不变），**条目标签写「完成 · 阶段完成」**（PRD §4.2）；中间段与首段保持「推进 · 阶段完成」。
   - 空态：「还没有动作记录」。
   - **粒度口径（本卡自定，见缺口清单）**：一条 `notes` 一行，不做「阶段内任务事件」合并；任务级事实留在任务详情的流水里。
5. **本阶段任务区**
   - `业务任务`：按状态分组（待处理 / 待领取 / 进行中 / 待审核 / 已完成 / 失败 / 已取消），每组一个小标题 + 计数 + `ui/TaskCard` 列表；组为空不渲染该组。
   - `编排过程`（**独立一栏**，不与业务任务混排）：平台任务行（`ui/PlatformTaskRow`）——`编排`/`结算` 徽标 + 状态徽标 + 标题 + 时间 + `task_id` mono。说明行：「平台任务由平台创建，不阻塞阶段推进。」
   - 任务区右上：`新建任务`（`status=open` 才可用，打开 `screens/create-task.md` 的弹层）。
   - 空态：业务任务为 0 时一行「这一段还没有业务任务。编排 agent 会在阶段开始时安排，也可以自己新建。」

## 视觉口径

- 面板 = 右侧 drawer，宽度 `min(760px, 100vw)`（比任务详情 720 宽一档：这里要容纳 markdown 交接事项与问题清单两列信息）。
- 分区之间用 `space.5` 与 1px `border.subtle` 分隔线；分区标题 `text.h3`，副行 `text.small` + `text.muted`。
- `open` 阶段的决定区顶部有一条 2px 品牌渐变线（与看板列头同构），`done`/`pending` 为普通描边——「能动作的区域」与「只读区域」在视觉上可分辨。
- **末段 / 唯一段的「完成」与中间段的「推进」视觉完全同构**（同一个 primary 按钮，只换字与语义）：不给「完成」加危险色或额外强调——它不承担项目收尾，加重会把人引向「点完项目就关了」的误读。

## 使用 token

`surface.canvas` `surface.raised` `surface.overlay` `border.subtle` `border.default` `action.primary` `feedback.success` `feedback.warning` `feedback.danger` `text.primary` `text.muted` `space.2~6` `radius.8/12` `shadow.e1/e2/e3` `text.h3` `text.small` `text.caption` `text.mono`

## 组件

`ui/DetailSheet`（底座复用）、`ui/StageStatusPill`、`ui/StageSettlement`、`ui/IssueList`、`ui/StageDecision`、`ui/StageTimeline`、`ui/PlatformTaskRow`、`ui/TaskCard`、`ui/MarkdownViewer`、`ui/Button`、`ui/Alert`、`ui/Chip`、`ui/EmptyState`、`ui/SkeletonCard`。

## 断点

| 断点 | 形态 |
|---|---|
| ≥1280 | 720→`min(760px,100vw)` 右侧抽屉，遮罩下看板仍可见（背景不暗到看不见阶段条：`scrim` 32% 不变） |
| 768–1279 | 同抽屉，宽度吃满右侧；分区单列 |
| <768 | 全屏 sheet：头部 sticky（阶段名 + 徽标 + 关闭），底部固定操作条（`结算` / [`回退`] / [`推进` 或 `完成`]，高 44，与滚动区分离防误触）；决定区在滚动区顶部而不是底部重复出现 |

移动端底栏的宽度分配：`推进` / `完成` 占 2 份（primary），`回退` 1 份，`结算` 进「更多」？——**不设更多菜单**：动作都保留在底部条（`结算` ghost，字号 `small`），因为结算是 prerequisite 而不是次要动作，藏起来会让人找不到主按钮为什么置灰。**首段 `open` 与唯一段 `open` 只有两颗**（`结算` + 主按钮），主按钮吃满剩余宽度。

## 状态矩阵

| 状态 | 内容 | 截图 |
|---|---|---|
| `default` | **中间段**（第 2 / 3 段）open 未结算、编排任务 `in_progress`、3 个未完成业务任务、无结算空态、时间线 2 条（进入阶段 / 派编排）、推进禁用（先结算）+ 回退可点 | refs/stage-panel__{desktop,tablet,mobile}__dark__default.png |
| `settling` | 结算任务在跑：`重新结算` 禁用 + 原因；结算任务 chip；推进仍禁用（`settled_at` 空） | refs/stage-panel__{desktop,tablet,mobile}__dark__settling.png |
| `settled-open` | 已结算（交接事项 + 3 条问题清单，其中 1 条归属「实施」）、仍有 2 个未完成业务任务 → 推进禁用 + 原因列任务号 + 「去取消任务」 | refs/stage-panel__{desktop,tablet,mobile}__dark__settled-open.png |
| `settled-clear` | 已结算、业务任务全完成 → 推进可点（primary 实心）+ 回退可点；平台任务 `done` | refs/stage-panel__{desktop,tablet,mobile}__dark__settled-clear.png |
| `done` | **中间段**已完成：决定区只剩 `回退`（推进与结算都不渲染）＋ note「这一段已完成：zhang 于 11-26 14:40 推进。」；结算结果照常可读；时间线含「推进」；任务全 done | refs/stage-panel__{desktop,tablet,mobile}__dark__done.png |
| `first-open` | **首段**（第 1 / 3 段）open、未结算、0 个未完成业务任务、编排任务在跑：决定区 = `推进`（禁用：先结算）+ `结算`（可点）；**决定区、桌面底栏、移动底栏三处都没有 `回退`** | refs/stage-panel__{desktop,tablet,mobile}__dark__first-open.png |
| `single-open` | **唯一段**（单段配置，第 1 / 1 段）open、已结算、业务任务全完成：决定区只有 `完成`（可点），**没有 `推进`、没有 `回退`**；底栏只有 `完成`；结算入口在结算区标题行的 `重新结算` | refs/stage-panel__{desktop,tablet,mobile}__dark__single-open.png |
| `rolled-back` | 被上游回退的 pending 阶段：徽标「已退回」+ 决定区说明「上游回退后这一阶段退回待开始，历史任务原样保留、暂不派单」+ 时间线末条「因「方案」回退退回待开始」（`notes.from` = 方案）；**不给动作按钮**（没有可推进/可结算的东西） | refs/stage-panel__{desktop,tablet,mobile}__dark__rolled-back.png |
| `pending` | 未到的 pending 阶段：无结算、无任务、时间线空态；决定区只有一句「这一段还没开始」+ 说明，无动作按钮 | refs/stage-panel__{desktop,tablet,mobile}__dark__pending.png |
| `loading` | 面板内骨架：头保留（阶段名来自阶段条，不闪），结算区/决定区/时间线各 2 行骨架 | refs/stage-panel__{desktop,tablet,mobile}__dark__loading.png |
| `error` | `GET /v1/stages?id=` 失败：面板顶部错误条「阶段加载失败」+「重试」；决定区与底栏的动作**全部禁用且共用一个原因**「阶段数据没读全：先重试，动作暂时全部禁用」；保留上次数据 | refs/stage-panel__{desktop,tablet,mobile}__dark__error.png |

> `done` 出的是**中间段**（第 2 段）的图。首段 `done`、末段 `done`、唯一段 `done` 与它同构（回退是唯一动作），差异只有两处：note 动词（末段 / 唯一段为「完成」）与回退弹层里的目标列表（首段 / 唯一段的目标是自身），见 `rollback-dialog.md`；本期不另出图。

## 文案定稿（PRD §4.2 逐字对照，本屏涉及的行）

| 位置 | 中间段 / 首段（不变） | 末段 / 唯一段（本期） |
|---|---|---|
| 决定区提示句 | 这一段做完了吗？往下走，还是回去改？ | **这一段做完了吗？完成后项目里没有进行中的阶段。** |
| 决定区主按钮 | 推进 | **完成** |
| 底栏主按钮（桌面 / 移动） | 推进 | **完成** |
| 决定区 ok 态原因 | 已结算、业务任务全部完成：可以推进。 | **已结算、业务任务全部完成：可以完成。** |
| 完成态决定区 note | 这一段已完成：zhang 于 11-26 14:40 推进。 | **这一段已完成：zhang 于 11-26 14:40 完成。** |
| 时间线条目 | 推进 · 阶段完成 | **完成 · 阶段完成** |
| 完成后轻确认 | 「#2 方案 已完成，#3 实施 已开始」 | **最后一段已完成**（只说这一段结束；不提关闭项目、不说项目收尾） |

> 阶段状态徽标「已完成」不动——那是状态，不是动作（PRD §4.2 规则句）。弹层内的标题 / 主按钮 / 身份行 / 正文见 `screens/advance-confirm.md` 的同名表。

> **已知取舍（不在本期裁定）**：首段 `open` 的提示句按 PRD §4.2 保持原文案「往下走，还是回去改？」——本期首段没有回退入口，这句里的「回去改」略有歧义（改的入口在阶段条另选一段）。PRD 明确「中间段与首段保持原文案」，本卡不私改；列为交付说明里的遗留风险，下一轮若动文案另立卡。

## 段位 × 状态动作矩阵（PRD §4.1 逐格对照）

读法：✓ = 渲染且可点（受 §4.4 闸门约束）；**不渲染** = DOM 里没有这颗按钮（不是置灰）；— = 该状态下这颗按钮不会出现。

| 段位 | 阶段状态 | 结算 | 推进 | 完成 | 回退 | 证据（图 / 说明） |
|---|---|---|---|---|---|---|
| 首段（项目 ≥2 段） | open | ✓（不变） | ✓（不变） | — | **不渲染（新）** | refs/stage-panel__*__dark__first-open.png |
| 首段 | done | — | — | — | ✓（保留，目标 = 自身） | 与 done 同构（回退是唯一动作）；目标是自身见 rollback-dialog.md |
| 首段 | pending / 已退回 | 不出任何动作按钮 | — | — | — | 首段起步就是 open，这两种状态在首段上不会出现（脏数据也不给动作） |
| 中间段 | open | ✓ | ✓ | — | ✓ | refs/stage-panel__*__dark__default.png / settled-open / settled-clear |
| 中间段 | done | — | — | — | ✓ | refs/stage-panel__*__dark__done.png |
| 中间段 | pending / 已退回 | 不出任何动作按钮 | — | — | — | refs/stage-panel__*__dark__pending.png、__rolled-back.png |
| 末段（项目 ≥2 段） | open | ✓ | **不渲染（新）** | **✓（新）** | ✓ | refs/advance-confirm__*__dark__last.png 的背景面板（决定区 完成 + 回退，底栏 完成 + 回退） |
| 末段 | done | — | — | — | ✓ | 与 done 同构（note 动词「完成」） |
| 末段 | pending / 已退回 | 不出任何动作按钮 | — | — | — | 同 pending / rolled-back |
| 唯一段（单段配置） | open | ✓ | 不渲染 | ✓ | 不渲染 | refs/stage-panel__*__dark__single-open.png（决定区只有 完成，底栏只有 完成） |
| 唯一段 | done | — | — | — | ✓（目标 = 自身） | 与 done 同构；单段项目完成后唯一的收尾动作就是回退（重开这一段） |
| 唯一段 | pending / 已退回 | 不出任何动作按钮 | — | — | — | 单段项目没有 pending 阶段 |
| 任意段 | 项目已关闭 | 现状不变（按钮仍渲染，请求撞 409 project_closed） | — | — | — | 既有边界，本期不动（PRD §2.3-5 / §5 延后） |

## 交互

1. 打开：阶段条 chip / `?stage=` 直达；关闭回看板（清 `?stage=`）。
2. `结算` → `POST /v1/stages/settle {stage_id, actor}`；201 后面板内联提示「结算任务已派出：t_…（编排 agent 交回后结果会出现在这里）」并 15s 轮询；幂等命中（200 同一张）时不重复提示，说明改「已有结算任务在跑」。
3. `推进`（首段 / 中间段）或 `完成`（末段 / 唯一段）→ 打开 `screens/advance-confirm.md` 的确认弹层（二次确认后才发 `POST /v1/stages/advance`，接口与字段不变）。
4. `回退` → 打开 `screens/rollback-dialog.md`（只在渲染回退的格：中间段 / 末段 `open`、任意段 `done`）。
5. `重新结算` → 同 `结算` 路径；成功后旧结果被覆盖，时间线追加「派结算」。
6. 409 处理全部落在本面板内联（不弹 toast）：`stage_not_open` → 顶部错误条 + 「刷新阶段」；`stage_has_open_cards` → 决定区禁用原因刷新为服务端返回的任务号列表；`settle_required` → 决定区原因 + 结算区高亮一次（200ms 描边，`prefers-reduced-motion` 下不动）。
7. 成功反馈：推进 / 完成 / 回退成功后，阶段条与看板列随即刷新，面板内容换成新状态；轻确认用 toast（右下 / 移动底部 tabbar 之上，3s 自动消失）。**「完成」成功后的 toast 只说这一段结束**（「最后一段已完成」），不出现「项目已关闭」这类项目后果。

## 数据来源

`GET /v1/stages?id=<stage_id>`（含 `handoff_md` / `issues` / `settled_at` / `settled_by` / `decided_by` / `done_at` / `open_tasks` / `done_tasks` / `notes` / `kinds` + 两个派生字段 `settling_task_id` / `last_settle_task_id`）+ `GET /v1/tasks?stage_id=`（§6.1 新增的过滤；平台任务由 `kind` 分流到「编排过程」栏）。**段位**取阶段自身 `ordinal` 与阶段序列长度 `totalStages`（`GET /v1/stages` 已带 ordinal；`GET /v1/flow` 的 `stages[].closing` 标末段），不新增接口字段。

## 不做

- **没有「审核结算」「通过结算」「驳回结算」**：结算任务交付即完成，人的决定只落在推进 / 完成 / 回退（方案 §3.4）。
- 不在面板里内联编辑交接事项（那是编排 agent 的产物，要改就重新结算）。
- 不做阶段的评论/留言（方案 §3.5）。
- 不在面板里做「当前阶段」切换器：面板是「某一条阶段」，切换靠阶段条。
- **不改结算与关闭项目的入口或文案**：项目侧出口仍是阶段条的「全部阶段已完成」+「关闭项目」（PRD §4.6 / F5）。
- 不扩大范围到「项目关闭后面板只读」「回退理由必填还是可空」：后者是既有口径分歧（本文件与 `flows.md` 写「理由可空」，实现 `RollbackDialog.tsx:50` 是必填），**只标注、不在本期裁定**。
