# 设计交接单 · 阶段交互（issue #195 + #228）· v3

按 `ui-handoff` 模板填写。**本卡只交付设计**（物料路径 `design/stage-ui-195/`）：不写产品代码，仓库里只改 `design/`。

- v2 = 按 CTO 裁决（G1–G13）与返工 6 条更新：修正「同一屏两个推进状态矛盾」、身份入口搬家、结算区改确定断言、时间线用 `from`、按阶段视图收紧、board.md 旧 refs 处置说明。
- **v3 = issue #228（PRD v0.3 §4.1 / §4.2）：动作集合按段位收敛**——首段 `open` 不渲染回退、末段 / 唯一段 `open` 用「完成」替代「推进」、中间段一字不改；三处文档改写 + 三组图重出（详见 §5 的 v3 行）。

## 1. 交接单

- 项目：驿传 Echuan · 阶段交互（技术方案 `tech-spec-195-flow-stage-v7.md`，已按 §6.1/§6.3/§7.4/§8.2/§8.5 的更新对齐）
- 设计包：`/workspace/design-195/`（= 待入 repo 的 `design/` 增量）
- **design_ref：本次入库 commit**（分支 `design/228-stage-segment`；取值见 §2，回填 commit 只改本行与 `MANIFEST.sha256`）
- 涉及屏：`stage-bar`、`stage-panel`、`rollback-dialog`、`advance-confirm`、`tasks`、`task-detail`、`create-task`
- 必须覆盖的状态（**44 个**，清单见 §4）：
  - `stage-bar`：default / settling / settled-open / settled-clear / last-done / rolled-back / loading / error
  - `stage-panel`：default / settling / settled-open / settled-clear / done / rolled-back / pending / loading / error / **first-open** / **single-open**（v3 新增，段位收敛的两格）
  - `rollback-dialog`：default / empty / submitting / error
  - `advance-confirm`：default / last / settle-required / open-cards / stale / **identity-unset**（本版新增）
  - `tasks`：default / empty / loading / error / no-open-stage
  - `task-detail`：default / stage-record / orchestrate / settle / loading / error
  - `create-task`：default / no-open-stage / loading / error
- 三视口：`desktop 1440×900` / `tablet 1024×768` / `mobile 390×844`；双主题 **`dark`（默认与验收基准）** + `light`（对照）——沿用既有 `design/README.md`「B 暗色仪表盘」与 `web/src/theme` 的 `DEFAULT_THEME_MODE = 'dark'`
- 验收方式：对照 **`refs/<screen>__<viewport>__dark__<state>.png`**（与 `shots/` 逐字节相同）；`__light__` 同名文件是同状态的亮色对照，不进验收基准。`check.mjs` 只校验「亮色命名的 264 张都在」，不改变验收基准口径
- 契约校验：`node <design-kit>/scripts/check.mjs design/stage-ui-195` → **通过（0 错误 0 警告）**
- 截图总量：44 态 × 3 视口 × 2 主题 = **264 张**（`refs/` 264；`shots/` 可由脚本重生成）。v3 新增 `stage-panel` 两态 12 张、重出 `advance-confirm` 的 `last` 6 张；另 `rollback-dialog` 全 24 张重出（它的背景面板就是阶段面板：末段背景主按钮变「完成」、首段背景不再有「回退」；`empty` 场景的时间线同时修掉「未结算却显示结算已交付」）
- 未覆盖（本期不做）：阶段类型/任务类型配置界面；账号、登录、权限（§6.5）；阶段级评论留言（§3.5）；`settle_invalid`（只发生在 agent 交付路径，人看不到）；阶段流水与任务事件合并展示。

## 2. design_ref 与凭据

1. **design_ref = 本次 v3 内容 commit**（分支 `design/228-stage-segment`）。物料路径：`design/stage-ui-195/`。取值：该分支上「docs(design): 段位收敛」那条 commit 的 sha——回填 commit 会把具体 sha 写在本行，只改本行与 `MANIFEST.sha256`，不动 `refs/`。
2. 历史沿革：v1 `628a405`（物料入库，`refs/` 252 张）、v2 `408e0f8`（口径修正，只改文档）、v2 回填 `b1980aa`。**取图与取口径都以本次 design_ref 为准**，历史 sha 只用于追溯。
3. `MANIFEST.sha256`（281 项，`node manifest.mjs` 生成）是内容完整性凭据，用于核对「dev 手里的图与设计手里的图是同一批」；它是内容哈希，**不是** design_ref（无法被 `git cat-file` 解析）。
4. `shots/` 未入库（与 `refs/` 逐字节相同，可由 `mock/build-mocks.mjs` + `mock/shoot.sh` 重生成）。
5. dev 卡在拿到 commit sha 前不得开工（`ui-handoff` 规则）；本包的 sha 在回填后即就位。

## 3. 屏清单与文件落点

落点按 `web/src` 现有分层：`ui/` = 展示组件（唯一出口 `ui/index.ts`），`features/<域>/` = 数据与交互。页面层不得 `import '@mantine/core'`。

| 屏 | 落点文件 | 类型 |
|---|---|---|
| `stage-bar` | `web/src/ui/StageBar.tsx`、`ui/StageChip.tsx`、`ui/StageStatusPill.tsx`、`ui/IdentityBadge.tsx` | 新增 ui |
| `stage-bar` | `web/src/features/board/BoardPage.tsx`（页头身份 chip + 阶段条 + `?stage=` 开面板 + `?view=stages` 渲染分支） | 改 |
| `stage-panel` | `web/src/ui/StageDetailPanel.tsx`、`ui/StageSettlement.tsx`、`ui/StageDecision.tsx`、`ui/StageTimeline.tsx` | 新增 ui |
| `stage-panel` | `web/src/features/board/StageDetailSheet.tsx`（数据容器：`GET /v1/stages?id=` + `GET /v1/tasks?stage_id=`、调 4 个接口、把 409 映射成面板内联态） | 新增 feature |
| `stage-panel` | `web/src/ui/DetailSheet.tsx`（新增可选 `width`，阶段面板用 760） | 改 |
| `rollback-dialog` | `web/src/ui/StageTargetList.tsx`、`web/src/features/board/RollbackDialog.tsx` | 新增 |
| `advance-confirm` | `web/src/features/board/AdvanceConfirm.tsx`（复用 `ui/ConfirmModal` 底座；身份只读行 + `identity-unset` 态） | 新增 |
| `tasks` | `web/src/ui/StageGroup.tsx`、`ui/PlatformTaskRow.tsx`、`ui/PlatformTaskBadge.tsx` | 新增 ui |
| `tasks` | `web/src/features/board/BoardPage.tsx` 的 `?view=stages` **渲染分支**（不新增路由/导航/页面组件） | 改 |
| `tasks`、`task-detail` | `web/src/features/task-detail/StageRecordTab.tsx`（新增）；`TaskDetailRoute.tsx`（元信息加阶段、页签、平台任务分支、结算任务无评审区与底部按钮） | 新增 + 改 |
| `create-task` | `web/src/features/board/CreateTaskSheet.tsx`（类型下拉 = open 阶段白名单；`no-open-stage` 空态；`kind_not_in_stage` 内联） | 改 |
| 收件箱（既有屏，不新增屏） | `web/src/features/inbox/InboxPage.tsx`（编排任务用 `ui/PlatformTaskBadge` + 阶段名） | 改（小） |
| 数据层 | `web/src/api/types.ts`（新增 `Stage`：含 **`settling_task_id` / `last_settle_task_id` 两个派生字段**；`Task` 增 `project_stage_id` / `stage_key` / `stage_label`；`Flow.kinds[].platform`；`Flow.stages[]` 改阶段定义含 `kinds` 白名单）、`web/src/api/client.ts`（`listStages` / `settleStage` / `advanceStage` / `rollbackStage` / `cancelTask`；`listTasks` 增可选 `stage_id`） | 改 |
| 派生层 | `web/src/lib/stage.ts`（**新增**：`stageActions(stage, {openTasks, settling})` → `{canAdvance, canRollback, canSettle, reason}` —— **决定区与两处底栏共用这一份**、`openStageOf`、`stageTone`、`isRolledBack`）、`lib/labels.ts`（阶段 4 态文案）、`lib/flow.ts`（`stages` 语义改阶段清单；`stageKindsOf` 白名单过滤）、`lib/identity.ts`（**新增**：读写 localStorage + 1–64 字符 / 不以 `agent:` 开头的校验） | 新增 + 改 |
| 校验脚本 | `scripts/ui-imports-check.mjs`（导出面 22 → 34）、`web/README.md`（组件数与屏清单） | 改 |

建议拆 5 张 dev 卡（同一 `design_ref`）：

| 卡 | 范围 | 必须覆盖的状态 |
|---|---|---|
| D1 | ui 组件层 12 个 + `ui/index.ts` + `ui.css` + `ui-imports-check` | `components.md` 各组件状态矩阵 |
| D2 | 页头身份 + 阶段条 + 阶段面板（4 接口、409 内联、底栏与决定区共用派生、段位收敛） | `stage-bar` 8 态、`stage-panel` 11 态（含 v3 的 `first-open` / `single-open`） |
| D3 | 回退弹层 + 推进确认（身份只读行） | `rollback-dialog` 4 态、`advance-confirm` 6 态 |
| D4 | 任务详情阶段记录页签 + 平台任务分支 + 新建任务白名单 + 「按阶段」渲染分支 | `task-detail` 6 态、`create-task` 4 态、`tasks` 5 态 |
| D5 | 移动端收口（阶段条滚动、面板底栏、弹层贴底、身份 chip）+ 亮色对照 | 全部屏 `mobile` 列 + `light` 对照 |

## 4. 状态清单（44 个，`refs/` 264 张 = 44 × 3 视口 × 2 主题）

| 屏 | 状态 | 这个状态要证明什么 |
|---|---|---|
| `stage-bar` | `default` | open 未结算 + 编排任务在跑；open 高亮 = 当前阶段；页头有身份 chip |
| | `settling` | 结算任务在跑（`settled_at` 仍空）时条上怎么标 |
| | `settled-open` | 已结算但仍有未完成业务任务（计数可见） |
| | `settled-clear` | 已结算且清零（可推进） |
| | `last-done` | 无 open 阶段：末段提示 + 关闭项目 + 新建任务置灰 |
| | `rolled-back` | 上游回退后下游「已退回」标记 |
| | `loading` / `error` | 条骨架 / 条位置错误条 + 重试，看板不受影响 |
| `stage-panel` | `default` | 未结算空态 + 推进禁用原因（先结算）；**底栏推进同步禁用** |
| | `settling` | 「结算任务 t_… 已派出，等 agent 交回」+ 重新结算禁用原因；**底栏推进同步禁用** |
| | `settled-open` | 结算结果完整可读（上次结算任务号）+ 推进禁用原因列任务号；**底栏推进同步禁用**（返工点 1 的核心证据） |
| | `settled-clear` | 推进可点（决定区与底栏同时可点） |
| | `done` | 只读 + 只留回退（中间段；末段 / 唯一段这一行的 note 动词是「完成」） |
| | `first-open` | **v3 新增**：首段 open → 推进（禁用：先结算）+ 结算；决定区、桌面底栏、移动底栏三处都没有回退 |
| | `single-open` | **v3 新增**：唯一段（单段配置）open → 决定区只有「完成」，没有「推进」、没有「回退」；底栏同 |
| | `rolled-back` | 已退回说明 + 无动作按钮 + 时间线「因「方案」回退退回待开始」 |
| | `pending` | 未到的阶段：三处空态，不白屏 |
| | `loading` / `error` | 骨架 / 错误条 + 动作全禁用（共用一个原因） |
| `rollback-dialog` | `default` | 选目标 + 理由 + 影响提示 + 身份只读行 |
| | `empty` | 没有 done 阶段可退（理由框禁用） |
| | `submitting` | 提交中防重复 |
| | `error` | 409 `stage_not_done` |
| `advance-confirm` | `default` | 说清「下一段 open + 平台发编排任务」+ 身份只读行 |
| | `last` | 末段：完成后没有 open 阶段 |
| | `settle-required` | 409 `settle_required` → 去结算 |
| | `open-cards` | 409 `stage_has_open_cards` → 列任务号 |
| | `stale` | 409 `stage_not_open` → 刷新阶段 |
| | `identity-unset` | 身份未设定：推进不可用 + `去设定身份`（本版新增的第 42 态） |
| `tasks` | `default` | 按阶段分组 + 平台任务单独成栏 |
| | `empty` | 新项目：只有编排任务在跑 |
| | `loading` / `error` | 骨架 / 保留上次数据 |
| | `no-open-stage` | 末段完成后新建任务被阻断的说明 |
| `task-detail` | `default` | 业务任务：元信息有阶段 + 页签 + 评审区 |
| | `stage-record` | 阶段记录页签：结算结果（`last_settle_task_id`）+ 时间线（只读） |
| | `orchestrate` | 编排任务：平台徽标 + 说明条 + 无评审 |
| | `settle` | 结算任务：**没有评审区 / 没有通过按钮** |
| | `loading` / `error` | 骨架 / 错误条 + 保留正文 |
| `create-task` | `default` | 下拉只有白名单两项（方案 / 拆解） |
| | `no-open-stage` | 无 open 阶段：不给表单 |
| | `loading` | 白名单读取中，创建禁用 |
| | `error` | 409 `kind_not_in_stage` → 列可用类型 |

## 5. 本次改了什么（v1 → v2）

| 文件 | 改了什么 | 重出哪些图 |
|---|---|---|
| `mock/src/mock.js`、`styles.css` | ① 新增 `stageActions()` 派生，**决定区 + 桌面底栏 + 移动底栏共用**（返工点 1）；禁用主按钮改中性底（不再只靠透明度）；② 页头身份 chip（标题块左侧）+ 弹层身份只读行，推进确认去掉必填输入框，新增 `identity-unset` 态（返工点 2）；③ 结算区：`settling_task_id`/`last_settle_task_id` 确定断言（返工点 3）；④ 时间线 `suspended` 用 `notes.from` 渲染（返工点 4） | **全部 7 屏、全部状态**（页头结构变化影响每一屏） |
| `screens/stage-panel.md` | 结算区确定断言（删「从 notes 反推」）、底栏与决定区共用派生 + `#decision-reason`、时间线 `from`、error 态统一原因、数据来源加 `stage_id` 过滤 | 与 mock 同步 |
| `screens/advance-confirm.md` | 身份只读行 + `改`、删必填输入框、新增 `identity-unset` 行 | advance-confirm 全 6 态 |
| `screens/rollback-dialog.md` | 身份只读行、`actor` 取自页头 | rollback-dialog 全 4 态 |
| `screens/tasks.md` | 改成「看板页渲染分支」（不新增路由/导航/页面组件）、`?stage_id=` 拉取 | tasks 全 5 态 |
| `screens/stage-bar.md` | 页头身份入口写法与位置理由（标题块，因右侧动作区会被抽屉盖住） | stage-bar 全 8 态 |
| `screens/task-detail.md` | 阶段记录页签读 `last_settle_task_id`；结算在跑显示弱断言 | task-detail 全 6 态 |
| `components.md` | 新增 §ui/IdentityBadge（含为何不复用 Chip/KindBadge/StatusPill）、§ui/StageDecision 补「共用派生」口径、导出面 22 → **34** | — |
| `flows.md` | F6/F7/F10 补身份与确定断言；新增 **F11 身份设定** | — |
| `mock/shoot.sh` | `advance-confirm` 状态列表加 `identity-unset` | — |
| `handoff.md`、`README.md` | G 清单状态、42 态、252 张、变更表、board.md 处置说明 | — |
| `mock/src/mock.js`、`screens/stage-panel.md`、`components.md` | **v2.1 文案收尾**：`suspended` 时间线行按 `notes.from` 渲染「因「方案」回退退回待开始」（原来写死「上游回退」，与规格第 32 行不一致）；状态矩阵行与 §ui/StageTimeline 的动作文案同步 | 重出 `stage-panel` 全 9 态 54 张；**内容变化的只有 `rolled-back` 6 张**（desktop/tablet/mobile × light/dark），其余 48 张逐字节不变（已用 md5 对比确认） |
| `MANIFEST.sha256` | 重算 | — |
| **v3（issue #228：动作集合按段位收敛）** `mock/src/mock.js`、`mock/shoot.sh`、`screens/stage-panel.md`、`screens/advance-confirm.md`、`flows.md`、`README.md`、`handoff.md`、`MANIFEST.sha256` | ① `stageActions` 增加 `segment` / `advanceLabel` / `showRollback`：首段 open 与唯一段 open 不渲染回退，末段 / 唯一段 open 用「完成」；② 末段弹层的标题 / 主按钮 / 身份行 / 轻确认按 PRD §4.2 换词，正文沿用既有那句；③ 状态矩阵补 `first-open` / `single-open` 两态与「段位 × 状态动作矩阵」逐格对照（PRD §4.1）；④ `flows.md` F6 末段分支、F7 入口与 empty 防御态改写；⑤ `rollback-dialog` empty 场景的时间线修正（未结算的 intake 不再显示「结算已交付」） | 新增 `stage-panel__*__first-open` / `__single-open` 各 6 张（三断点 × 双主题）；重出 `advance-confirm__*__last` 6 张；`rollback-dialog` 全 24 张重出（背景面板段位换词 + empty 时间线修正）；**其余 222 张逐字节未变**（全量重跑后 md5 对比：252 张旧图中 6 + 24 张有变化） |
| **v2.2（口径修正，无图变化）** `README.md`、`handoff.md`、7 份 `screens/*.md`、`mock/shoot.sh` 注释 | 验收基准方向纠正：**`dark` = 默认与验收基准、`light` = 对照**（与既有 `design/README` 与 `web/src/theme` 的 `DEFAULT_THEME_MODE = 'dark'` 一致）；状态矩阵第三列的路径由 `__light__` 改指 `__dark__`；并写明 `check.mjs` 只按亮色命名校验「252 张都在」，不代表验收基准。另删除出图时的开发残留 `.tmp/probe*.mjs` | **不重出图**（252 张两套都在，未增删；`refs/` 未变） |

### 可直接粘进 `design/screens/board.md` 的说明（返工点 6）

```md
> **阶段条（issue #195）**：看板页头已有阶段条（`design/screens/stage-bar.md`），本文件描述的是 7 列看板本身。
> 阶段条的形态、状态徽标（待开始 / 进行中 / 已完成 / 已退回）、页头身份入口、以及「按阶段」渲染分支
> 一律以 `screens/stage-bar.md` 与 `refs/stage-bar__*` / `refs/stage-panel__*` 为准。
> 本文件既有的 36 张 refs（`refs/board__*`）是**阶段条引入之前**的历史参考，不再重出：
> 它们仍然有效描述「7 列 / 列折叠 / 长列表 / 空态 / 错误条」这些看板行为，但画面里没有阶段条与身份入口；
> 实现时看板列部分对照这些历史图，阶段条部分对照 `refs/stage-bar__*`，两者不冲突。
```

## 6. G 清单状态（按 CTO 裁决更新）

| # | v1 状态 | v2 状态 | 落地动作 |
|---|---|---|---|
| G1 `issues[]` 结构 | 缺口 | **已定** | `{stage, detail}`，`stage` 可写 key/label/序号，平台解析成 `stage_key`（解析不到 → 409 `settle_invalid`）。渲染方式不变（序号 + 归属阶段徽标 + 详情），不再等字段。 |
| G2 上次结算任务 | 缺口 | **已定** | stage DTO 派生字段 `last_settle_task_id`；结算区直接显示「上次结算任务 t_…」。 |
| G3 结算在跑 | 缺口 | **已定** | 派生字段 `settling_task_id`（非空即结算在跑）；「重新结算」禁用理由与「已派出」文案都由它决定，**删除从 `notes` 反推的实现说明**。 |
| G4 `suspended` 归因 | 缺口 | **已定** | notes 条目改 `{action:"suspended", from:"方案", from_key:"solution"}`，时间线直接渲染「因「方案」回退退回待开始」，删除 ordinal → label 映射。 |
| G5 `GET /v1/tasks` 无 `stage_id` | 缺口 | **已定** | 接口增可选 `?stage_id=`；阶段面板与按阶段分支逐段拉，`limit=300` 隐患作废。 |
| G6 `no_open_stage` 关闭项目沿用 F5 | 待确认 | **接受** | 沿用既有 F5（含 409 后二次确认 + `force`）。 |
| G7 `actor` 自述 | 待拍板 | **定案** | 页头一次性设定身份（localStorage），弹层只读「以 zhang 身份推进 · 改」；为空时动作禁用 + 原因；新增 `identity-unset` 态（第 42 态）。 |
| G8 结算失败文案 | 缺口 | **接受** | 面板只说「结算任务仍在跑或已失败，可重新结算」，失败原因看任务详情。 |
| G9 时间线粒度 | 缺口 | **接受** | 一条 `notes` 一行，按数组顺序。 |
| G10 按阶段视图 | 待拍板 | **定案（收紧）** | 同一路由渲染分支 `?view=stages`，不新增导航/页面组件；默认仍 7 列；平台任务单独成栏。 |
| G11 面板区块合并 | 记录差异 | **接受** | 「重算」并入结算结果标题行。 |
| G12 done/pending 不渲染推进 | 记录差异 | **接受（有意偏离 §8.5 措辞）** | §8.5 写「没有结算时按钮置灰」；本卡在 `done`/`pending` **不渲染**推进与结算（没有可推进的东西，置灰是噪音），只在 `open` 上做置灰 + 原因。**tester 不得把这条当缺陷报**。 |
| G13 `kinds[]` 为空的空态 | 边界 | **接受** | 下拉禁用 + 「这一段没有可建的任务类型（检查 flow 配置）」。 |

## 7. 组件清单（含是否复用 Mantine 现成组件）

| 组件 | Mantine 8 底座 | 复用/新写 | 出现在 |
|---|---|---|---|
| `ui/StageBar` | `Paper` + `ScrollArea` + `Flex` | 新写（组合现成） | 看板、按阶段 |
| `ui/StageChip` | `UnstyledButton` | 新写 | 同上 |
| `ui/StageStatusPill` | `Badge` | 新写（不复用 `ui/StatusPill`：那是任务七态） | 全部 |
| `ui/StageDetailPanel` | `Drawer`（经 `ui/DetailSheet`） | 新写 | 阶段面板 |
| `ui/StageSettlement` | `Stack` + `ui/MarkdownViewer` + `List` | 新写（复用 markdown 组件） | 面板、任务详情页签 |
| `ui/StageDecision` | `Group` + `Button` | 新写（**启用态来自 `lib/stage.ts` 的 `stageActions`，与底栏共用**） | 面板、底栏 |
| `ui/StageTimeline` | `Timeline` | 新写 | 面板、任务详情页签 |
| `ui/PlatformTaskBadge` | `Badge`(outline) + `ThemeIcon` | 新写 | 列表、面板、详情、收件箱 |
| `ui/PlatformTaskRow` | `UnstyledButton` | 新写 | 编排过程栏 |
| `ui/StageGroup` | `Paper` + `Divider` | 新写 | 按阶段分支 |
| `ui/StageTargetList` | `Radio.Group` + `Radio.Card` | 新写 | 回退弹层 |
| `ui/IdentityBadge` | `UnstyledButton` + `Badge` | 新写（**不能**复用 Chip/KindBadge/StatusPill：那三者分别是只读标识、任务类型、状态，都不承载「可点开改 + 未设定态 + actor 校验」） | 页头、推进确认、回退弹层 |
| `ui/DetailSheet` | `Drawer` | **复用 + 加 `width`** | 阶段面板 |
| `ui/Segmented` | `SegmentedControl` | **复用**（首个使用方，加 `size`） | 页签、视图切换 |
| `ui/TaskCard` | `UnstyledButton` + `Paper` | **复用**（徽标槽位支持平台徽标） | 全部 |
| `ui/Button` / `IconButton` / `Alert` / `EmptyState` / `SkeletonCard` / `MarkdownViewer` / `Chip` / `TextField` / `TextArea` / `SelectField` / `ConfirmModal` / `ContentModal` | 各自 Mantine 底座 | **全部复用，零改动**（弹层内容在 `features/board/*`） | 全部 |

导出面：22 → **34**（新增 12：`StageBar` `StageChip` `StageStatusPill` `StageDetailPanel` `StageSettlement` `StageDecision` `StageTimeline` `PlatformTaskBadge` `PlatformTaskRow` `StageGroup` `StageTargetList` `IdentityBadge`）。`scripts/ui-imports-check.mjs` 的数字要同步。

## 8. 验收口径

### dev 自查（提 PR 前）

1. 对照 **`refs/<screen>__<viewport>__dark__<state>.png`** 逐屏实现（暗色是默认与验收基准）；亮色 `__light__` 是同一套 CSS 换 `data-theme` 的对照，用来抓对比度与硬编码颜色。
2. `grep -r "@mantine/core" web/src/features` 必须为空；页面只用 `web/src/ui/index.ts`。
3. 不出现 hex / px 字面量（`ui.css` 也只允许 `var(--*)` 与 `calc`）。
4. 42 个状态都要能出现，且**禁用都带原因**（`role="note"` + `aria-describedby`）。
5. **同一屏不允许两个结论**：`lib/stage.ts` 的 `stageActions` 是唯一派生，决定区与桌面/移动底栏都读它（返工点 1；验收基准图 `stage-panel__*__dark__settled-open`，亮色同名文件作对照）。
6. 409/400 的落地位置与文案按 §4 与各屏规格，**不允许降级成 toast**。
7. 界面里**不出现**「审核结算 / 通过结算 / 驳回结算」，也不出现「环节」。
8. 不新增 token、不改 17 个 semantic 角色、不引新 UI 库。
9. 身份只从页头（+ 弹层里的「改」）来：弹层里不出现身份输入框；`actor` 校验 1–64 字符、不以 `agent:` 开头。
10. **段位只派生一处**：`stageActions` 输出 `advanceLabel` 与 `showRollback`，决定区 + 桌面底栏 + 移动底栏同读；不许在按钮上散落 `if (isLast)` 改字或 `if (isFirst)` 藏按钮。段位按 `ordinal` + 阶段总数判定，单段配置也要成立（AC17）。

### tester 点检

1. 每张图对位：结构、层级、间距、字号、颜色、状态齐全（不一致 → 回设计卡）。
2. 走 `flows.md` F6–F11 的每条分支：结算 → 推进 → 回退 → 末段 → 并发 409 → 身份未设定。
3. 关键否证：
   - **`settled-open` / `default` / `settling` / `error` 四态里，决定区与底栏的「推进」必须同时禁用**（返工点 1）；
   - 结算任务详情没有任何「通过/驳回」按钮；平台任务不出现在看板 7 列；
   - 回退后目标段变进行中、下游变「已退回」，历史任务仍在；时间线写「因「方案」回退退回待开始」；
   - 末段完成后新建任务被阻断并给关闭项目出口；
   - 身份未设定时推进不可点，给出 `去设定身份`；
   - `done` / `pending` 上**没有**推进按钮（G12：有意偏离，不报缺陷）；
   - **段位收敛（v3）**：首段 open 的决定区与三处底栏都没有「回退」，键盘遍历遍历不到回退入口（AC4–AC6）；末段 open 与唯一段 open 的主按钮都是「完成」、不出现「推进」（AC1–AC3、AC17），唯一段 open 同时没有「回退」；中间段 open 仍是「推进」+「回退」（AC14）；
   - 末段弹层标题 / 主按钮 / 身份行全是「完成」，正文仍讲「项目里没有进行中的阶段」而不是「项目关闭」（AC7、AC8）；末段完成后项目 `status` 仍是 `open`，阶段条尾部仍是「全部阶段已完成」+「关闭项目」（AC9、AC10）；
   - 首段 done 的回退弹层列出首段自身，不给空态（AC15）；回退弹层的 empty 态只作**防御态**，不作为验收路径。
4. 移动端 390：阶段条可切到第 3 段、面板底栏按钮可达、身份 chip 可点、结算结果与问题清单可读、无横向溢出。
5. 亮色对照：`refs/*__light__*` 看对比度与硬编码颜色（重点：禁用主按钮的中性底、已退回虚线与警告色在浅底上的可读性）；暗色为验收基准，逐屏按 `__dark__` 判。

## 9. 取舍风险（v2，按风险排序）

1. **身份放在页头（G7 定案）**：好处是「一键推进」不被身份输入打断；代价是「当前以谁的身份操作」变成一个不显眼的状态——用户换了机器/清了 localStorage 后可能以旧名或空名操作。缓解：chip 带「身份」字样 + 名字 + 说明句；为空时所有阶段动作禁用；弹层里再显示一次「以 zhang 身份推进 · 改」。仍需 CTO 接受这条残余风险。
2. **「按阶段」是看板页的渲染分支（G10 定案）**：不新增导航项，代价是这个能力**不容易被发现**（只在页头的 `看板 / 按阶段` 切换里）。若后续要提升可发现性（如空态里给「按阶段查看」入口），需要新的设计卡。
3. **结算任务号与「结算在跑」依赖两个派生字段**：DTO 不落列、由后端查出来，好处是前端不必反推；代价是阶段行本身看不出「结算在跑」，对账要靠任务表。若后端实现成「查不到就返回空」，面板会退化成「尚未结算」的展示，需要 tester 用 `settling` 态专门验证。

## 10. 证据索引

| 证据 | 位置 |
|---|---|
| 契约校验通过 | `node <kit>/scripts/check.mjs /workspace/design-195` → `[check] 通过（0 个警告）` |
| 截图总数 | `ls refs \| wc -l` → `264`（`shots/` 由 `mock/shoot.sh` 重生成，不入库） |
| 命名规则 | `<screen>__<desktop\|tablet\|mobile>__<light\|dark>__<state>.png`；**`__dark__` = 验收基准**，`__light__` = 对照 |
| 复现命令 | `README.md` §复现命令（`mock/build-mocks.mjs` → `mock/shoot.sh both`） |
| 物料哈希 | `MANIFEST.sha256`（`node manifest.mjs`） |
| v2.1 文案收尾的证据图 | `refs/stage-panel__*__dark__rolled-back.png`（时间线末条「因「方案」回退退回待开始」；亮色同名文件为对照） |
| 返工点 1 的证据图 | `refs/stage-panel__desktop__dark__settled-open.png`（决定区与底栏同时禁用；亮色对照 `__light__`） |
| 身份态证据图 | `refs/advance-confirm__desktop__dark__identity-unset.png`、`refs/stage-bar__desktop__dark__default.png`（页头 chip） |
| v3 首段 open 证据图 | `refs/stage-panel__*__dark__first-open.png`（决定区 = 推进 + 结算，**没有回退**；桌面底栏只有推进，移动底栏是结算 + 推进） |
| v3 唯一段 open 证据图 | `refs/stage-panel__*__dark__single-open.png`（唯一段：决定区只有 `完成`，没有 `推进`、没有 `回退`；底栏只有 `完成`） |
| v3 末段 last 证据图 | `refs/advance-confirm__*__dark__last.png`（标题「完成最后一个阶段？」/ 主按钮 `完成` / 身份行「以 zhang 身份完成」；背景面板的决定区与底栏也是 `完成` + `回退`） |
