# 屏：stage-panel（阶段详情面板）

> 出处：技术方案 §8.5「阶段详情面板」+ §3.4 结算与决定 + §7.4/7.5/7.6。**人的三个动作只在这里发生**（结算 / 推进 / 回退），任务详情里没有这三个按钮。
> 承载：`web/src/features/board/StageDetailPanel.tsx`（新增），复用 `ui/DetailSheet`。

> 主题：**暗色 = 默认与验收基准**（`refs/<screen>__<viewport>__dark__<state>.png`），亮色 `__light__` 为对照；两套都在 `refs/`（`check.mjs` 按亮色命名校验存在性）。

## 目标

让人在**一条阶段**上把三件事做完：看到这一段产出了什么（结算结果）、决定往下走还是回去改（推进/回退）、看谁在什么时候动过这一段（时间线），并顺手处理这一段的任务。

## 结构（自上而下）

1. **面板头**：`#2 方案` + 阶段徽标 + 「第 2 / 3 段」+ `project_id`；右侧关闭按钮。
2. **结算结果区**（`ui/StageSettlement`）
   - 有结算：标题行「结算结果」+ 右侧 `重新结算`（ghost，见决定区禁用规则）；副行「zhang 于 11-26 14:02 结算 · 上次结算任务 t_01J…（可点进任务详情）」——**任务号直接读阶段 DTO 的 `last_settle_task_id`**，不从 `notes` 反推。
   - `交接事项`：`handoff_md` 按 markdown 渲染（`ui/MarkdownViewer`），标题层级从 h3 起，避免抢面板标题。
   - `问题清单`：`issues[]` 逐条渲染 —— 序号 + 「归属 N 方案」阶段徽标（`issues[].stage` 映射到 `stage_label`；映射不到时显示原值）+ 详情文本；≥1 条时标题带计数。0 条时一行「这次结算没有提出待办问题」。
   - 无结算：空态块（不是白板）——标题「尚未结算」+ 说明「结算会派一张任务给编排 agent：它把这一段的交接事项与问题清单写回来，结果直接记在这条阶段上，不用你审批。」+ 主按钮 `结算`（仅 `status=open` 显示）。
   - 结算进行中（`settling_task_id` 非空、`settled_at` 仍空）：说明「结算任务 t_… 已派出，等编排 agent 交回结果」+ 该任务号 + 派出时间（时间取该任务 `create_time`）；`重新结算` 禁用，原因「这张结算还没交回：平台会复用同一张，不会重复派」。**判定只看 `settling_task_id` 是否非空**，不看 `notes`。
3. **决定区**（`ui/StageDecision`，唯一放了三个动作的地方）
   - 一句提示：`status=open` → 「这一段做完了吗？往下走，还是回去改？」；`done` → 「这一段已完成，只读」；`pending` → 「这一段还没开始」。
   - 按钮：`推进`（primary）、`回退`（default）、`结算 / 重新结算`（ghost，落在结算区标题行，不放这里——避免两个主操作并排）。
   - 底栏组成：桌面 = `关闭` + `回退` + `推进`（结算入口只在结算区标题行，不重复）；移动端 = `关闭` + `结算` + `回退` + `推进`（固定底栏，结算必须一屏可达）。
   - **底栏与决定区共用同一组派生**（`canAdvance / canRollback / canSettle` + 同一条 `reason`）：同一屏不允许出现两个结论。禁用时底栏按钮同样 `disabled`，`title` 与 `aria-describedby` 指向决定区的同一条原因文案（`#decision-reason`）。这是设计卡返工点 1 的落点。
   - **只渲染有意义的动作**（`open`：推进 + 回退 + 结算；`done`：只回退；`pending`/`已退回`：不给动作按钮，只留说明）。**禁用与禁用原因**写按钮下方 `.decision-note`，不是只给置灰：
     - `status !== open` → 没有推进与结算按钮（`done` 的重新结算一并禁用），原因「只有进行中的阶段能推进/结算」；
     - `settled_at` 空 → 推进禁用，原因「先结算，再决定」+ 行内链接「去结算」（同页滚动到结算区，不发请求）；
     - `open_tasks > 0` → 推进禁用，原因「还有 2 个未完成业务任务：t_01J…、t_01J…」+「去取消任务」（`POST /v1/tasks/cancel`，见 §7.8 出口）；
     - `done` → 只显示 `回退`（唯一动作）+ 「决定人 张三 · 完成 11-26 14:40」。
   - 回退按钮在 `open`/`done` 都可用；没有 done 阶段可退时点击后弹层给空态（`screens/rollback-dialog.md` 的 `empty`）。
4. **时间线**（`ui/StageTimeline`，只读）
   - `notes[]` 逐条一行：时间（`MM-DD HH:mm`）+ 动作标签 + 主体 + 关联任务 chip（可点进任务详情）。
   - 动作标签固定 6 个（§8.2 的 action 全集）：进入阶段 / 派结算 / 结算已交付 / 推进（阶段完成）/ 被回退到此 / 因「<from>」回退退回待开始。`suspended` 条目**直接用 `from` 渲染**（`{action:"suspended", from:"方案", from_key:"solution"}` → 「因「方案」回退退回待开始」），前端不做 ordinal → label 映射。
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

## 使用 token

`surface.canvas` `surface.raised` `surface.overlay` `border.subtle` `border.default` `action.primary` `feedback.success` `feedback.warning` `feedback.danger` `text.primary` `text.muted` `space.2~6` `radius.8/12` `shadow.e1/e2/e3` `text.h3` `text.small` `text.caption` `text.mono`

## 组件

`ui/DetailSheet`（底座复用）、`ui/StageStatusPill`、`ui/StageSettlement`、`ui/IssueList`、`ui/StageDecision`、`ui/StageTimeline`、`ui/PlatformTaskRow`、`ui/TaskCard`、`ui/MarkdownViewer`、`ui/Button`、`ui/Alert`、`ui/Chip`、`ui/EmptyState`、`ui/SkeletonCard`。

## 断点

| 断点 | 形态 |
|---|---|
| ≥1280 | 720→`min(760px,100vw)` 右侧抽屉，遮罩下看板仍可见（背景不暗到看不见阶段条：`scrim` 32% 不变） |
| 768–1279 | 同抽屉，宽度吃满右侧；分区单列 |
| <768 | 全屏 sheet：头部 sticky（阶段名 + 徽标 + 关闭），底部固定操作条（`结算` / `回退` / `推进`，高 44，与滚动区分离防误触）；决定区在滚动区顶部而不是底部重复出现 |

移动端三按钮的宽度分配：`推进` 占 2 份（primary），`回退` 1 份，`结算` 进「更多」？——**不设更多菜单**：三个动作都保留在底部条（`结算` ghost，字号 `small`），因为结算是 prerequisite 而不是次要动作，藏起来会让人找不到推进为什么置灰。

## 状态矩阵

| 状态 | 内容 | 截图 |
|---|---|---|
| `default` | open 未结算、编排任务 `in_progress`、3 个未完成业务任务、无结算空态、时间线 2 条（进入阶段 / 派编排）、推进禁用（先结算） | refs/stage-panel__{desktop,tablet,mobile}__dark__default.png |
| `settling` | 结算任务在跑：`重新结算` 禁用 + 原因；结算任务 chip；推进仍禁用（`settled_at` 空） | refs/stage-panel__{desktop,tablet,mobile}__dark__settling.png |
| `settled-open` | 已结算（交接事项 + 3 条问题清单，其中 1 条归属「实施」）、仍有 2 个未完成业务任务 → 推进禁用 + 原因列任务号 + 「去取消任务」 | refs/stage-panel__{desktop,tablet,mobile}__dark__settled-open.png |
| `settled-clear` | 已结算、业务任务全完成 → 推进可点（primary 实心）+ 回退可点；平台任务 `done` | refs/stage-panel__{desktop,tablet,mobile}__dark__settled-clear.png |
| `done` | 已完成阶段：决定区只剩 `回退`（推进与结算都不渲染）＋「决定人 / 完成时间」只读行；结算结果照常可读（历史结算结果不因完成而消失）；时间线含「推进」；任务全 done | refs/stage-panel__{desktop,tablet,mobile}__dark__done.png |
| `rolled-back` | 被上游回退的 pending 阶段：徽标「已退回」+ 决定区说明「上游回退后这一阶段退回待开始，历史任务原样保留、暂不派单」+ 时间线末条「因「方案」回退退回待开始」（`notes.from` = 方案）；**不给动作按钮**（没有可推进/可结算的东西） | refs/stage-panel__{desktop,tablet,mobile}__dark__rolled-back.png |
| `pending` | 未到的 pending 阶段：无结算、无任务、时间线空态；决定区只有一句「这一段还没开始」+ 说明，无动作按钮 | refs/stage-panel__{desktop,tablet,mobile}__dark__pending.png |
| `loading` | 面板内骨架：头保留（阶段名来自阶段条，不闪），结算区/决定区/时间线各 2 行骨架 | refs/stage-panel__{desktop,tablet,mobile}__dark__loading.png |
| `error` | `GET /v1/stages?id=` 失败：面板顶部错误条「阶段加载失败」+「重试」；决定区与底栏的动作**全部禁用且共用一个原因**「阶段数据没读全：先重试，动作暂时全部禁用」；保留上次数据 | refs/stage-panel__{desktop,tablet,mobile}__dark__error.png |

## 交互

1. 打开：阶段条 chip / `?stage=` 直达；关闭回看板（清 `?stage=`）。
2. `结算` → `POST /v1/stages/settle {stage_id, actor}`；201 后面板内联提示「结算任务已派出：t_…（编排 agent 交回后结果会出现在这里）」并 15s 轮询；幂等命中（200 同一张）时不重复提示，说明改「已有结算任务在跑」。
3. `推进` → 打开 `screens/advance-confirm.md` 的确认弹层（二次确认后才发 `POST /v1/stages/advance`）。
4. `回退` → 打开 `screens/rollback-dialog.md`。
5. `重新结算` → 同 `结算` 路径；成功后旧结果被覆盖，时间线追加「派结算」。
6. 409 处理全部落在本面板内联（不弹 toast）：`stage_not_open` → 顶部错误条 + 「刷新阶段」；`stage_has_open_cards` → 决定区禁用原因刷新为服务端返回的任务号列表；`settle_required` → 决定区原因 + 结算区高亮一次（200ms 描边，`prefers-reduced-motion` 下不动）。
7. 成功反馈：推进/回退成功后，阶段条与看板列随即刷新，面板内容换成新状态；轻确认用 toast（右下 / 移动底部 tabbar 之上，3s 自动消失）。

## 数据来源

`GET /v1/stages?id=<stage_id>`（含 `handoff_md` / `issues` / `settled_at` / `settled_by` / `decided_by` / `done_at` / `open_tasks` / `done_tasks` / `notes` / `kinds` + 两个派生字段 `settling_task_id` / `last_settle_task_id`）+ `GET /v1/tasks?stage_id=`（§6.1 新增的过滤；平台任务由 `kind` 分流到「编排过程」栏）。

## 不做

- **没有「审核结算」「通过结算」「驳回结算」**：结算任务交付即完成，人的决定只落在推进/回退（方案 §3.4）。
- 不在面板里内联编辑交接事项（那是编排 agent 的产物，要改就重新结算）。
- 不做阶段的评论/留言（方案 §3.5）。
- 不在面板里做「当前阶段」切换器：面板是「某一条阶段」，切换靠阶段条。
