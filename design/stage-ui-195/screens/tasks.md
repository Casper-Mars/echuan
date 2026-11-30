# 屏：tasks（阶段任务清单 · 看板的「按阶段」渲染分支）

> 出处：技术方案 §8.5「任务条」+ §7.8「平台任务不阻塞阶段推进」。要求原文：平台任务「要在任务列表/任务详情里与业务任务视觉区分，并单独成栏，不能混进业务任务清单」。
> 承载：**同一路由内的渲染分支**——`web/src/features/board/BoardPage.tsx` 在 `?view=stages` 时渲染阶段分组列表。**不新增路由、不新增导航项、不新增页面组件**；分组单元是展示组件 `ui/StageGroup`（无请求）。G10 定案口径。

> 主题：**暗色 = 默认与验收基准**（`refs/<screen>__<viewport>__dark__<state>.png`），亮色 `__light__` 为对照；两套都在 `refs/`（`check.mjs` 按亮色命名校验存在性）。

## 为什么需要这一屏

看板 7 列只回答「任务在什么状态」，回答不了「这个任务属于哪一段、这一段还有什么平台任务在跑」。而平台任务**不能**混进 7 列（它们不阻塞推进、也不算业务的活）。所以：看板保持 7 列纯业务任务，另一个视图按阶段分组 + 单独「编排过程」栏。

看板页头右上新增 `ui/Segmented`：`看板` / `按阶段`（写进 URL query，可分享；**默认仍是 7 列看板**）。这是同一页的渲染分支，不是新页面：导航项、面包屑、路由都不变。这也让既有 `ui/Segmented`（此前无使用方）有了第一个使用方。

## 结构

1. **页头**：与看板同构（项目名 · 阶段进度摘要「第 2 / 3 段 · 方案」· 视图切换 · 类型/状态筛选（沿用看板筛选，作用于两个视图）· 新建任务）。
2. **阶段条**：保留（`ui/StageBar`），点 chip 打开阶段面板。
3. **阶段分组列表**：按 `ordinal` 升序，每段一个 `ui/StageGroup`：
   - 组头：`#2 方案` + 阶段徽标 + 「3 个业务任务 · 1 个编排过程」+ 右侧 `打开阶段`（ghost → 面板）。
   - 组体左侧：业务任务按状态分组（组内 `ui/TaskCard`，两列栅格）；右侧（≥1280）或下方（<1280）独立的 `编排过程` 栏（`ui/PlatformTaskRow` 列表，标题带「平台任务」小字说明）。
   - `pending` 阶段：组头降透明度 + 一句「这一段还没开始，任务暂不派单」；组体照常列出历史任务（回退后仍可见，方案 §7.9）。
4. **空态 / 边界**：见状态矩阵。

## 平台任务与业务任务的区分口径（三处一致）

| 维度 | 业务任务 | 平台任务（编排 / 结算） |
|---|---|---|
| 徽标 | `ui/KindBadge` = `kind_label`（需求/方案/拆解/开发…） | `ui/PlatformTaskBadge`：`编排` / `结算`（固定文案，来自 `kind_label`） |
| 位置 | 看板 7 列 + 阶段分组的业务任务区 | 只在「编排过程」栏 / 阶段面板的编排过程栏 / 任务详情（不可从看板列进来） |
| 阻塞 | 参与 `open_tasks` 计数、阻塞推进 | 不参与计数、不阻塞推进；结算任务无评审 |

## 使用 token

`surface.canvas` `surface.raised` `surface.overlay` `border.subtle` `border.default` `action.primary` `feedback.info` `text.primary` `text.muted` `space.2~5` `radius.8/12` `shadow.e1` `text.caption` `text.small`

## 组件

`ui/StageGroup`（新增）、`ui/PlatformTaskRow`（新增）、`ui/PlatformTaskBadge`（新增）、`ui/Segmented`（既有，首个使用方）、`ui/StageBar`、`ui/TaskCard`、`ui/StageStatusPill`、`ui/EmptyState`、`ui/Alert`、`ui/SkeletonCard`、`ui/Button`。

## 断点

| 断点 | 形态 |
|---|---|
| ≥1280 | 组内两栏：业务任务 `1fr` + 编排过程 `320px` 固定右栏 |
| 768–1279 | 单栏堆叠：业务任务在前，编排过程在后（栏头保留「平台任务」标注） |
| <768 | 单栏堆叠，任务卡整宽；组头「打开阶段」变整宽按钮；编排过程行内 `task_id` 省略为 8 字符 + 复制按钮 |

## 状态矩阵

| 状态 | 内容 | 截图 |
|---|---|---|
| `default` | 三段：立项（done，2 业务 + 1 编排 done）、方案（open，4 业务 + 1 结算 done + 1 编排 in_progress）、实施（pending，0 业务 + 1 编排 done 历史）；徽标与阶段归属齐全 | refs/tasks__{desktop,tablet,mobile}__dark__default.png |
| `empty` | 项目刚建：只有立项 open、1 张编排任务在跑，业务任务 0：全局空态「还没有业务任务」+ 说明「这一段的编排任务在跑：编排 agent 会按白名单安排任务，你也可以直接新建」+ 主按钮 `新建任务` | refs/tasks__{desktop,tablet,mobile}__dark__empty.png |
| `loading` | 三段各 2 个骨架卡 + 编排过程 1 行骨架；阶段条正常（阶段数据与任务数据分开取） | refs/tasks__{desktop,tablet,mobile}__dark__loading.png |
| `error` | `GET /v1/tasks` 失败：顶部错误条「任务加载失败：保留上次数据」+ `重试`；阶段条与分组头仍在 | refs/tasks__{desktop,tablet,mobile}__dark__error.png |
| `no-open-stage` | 末段已完成（无 open 阶段）：页头提示「没有进行中的阶段：新建任务前请先关闭项目」+ `新建任务` 置灰；列表仍展示全部历史任务（含编排过程）与关闭项目入口 | refs/tasks__{desktop,tablet,mobile}__dark__no-open-stage.png |

## 交互

1. 点业务任务卡 → 任务详情（同一路由 `?task=` 的抽屉，能力同看板）。
2. 点 `编排过程` 行 → 平台任务详情（`screens/task-detail.md` 的 `orchestrate` / `settle` 态）。
3. 点 `打开阶段` → 阶段面板。
4. `新建任务`：`status=open` 存在才可用；打开 `screens/create-task.md` 弹层。
5. `no_open_stage` 兜底：若仍触发 → 行内错误条「没有进行中的阶段，无法创建任务」+ `关闭项目`（不 toast 就完事）。
6. 筛选（类型/状态）与看板共用 `use-board-filters`，切换视图不清筛选。

## 数据来源

`GET /v1/stages?project_id=` + **按阶段**用 §6.1 新增的 `GET /v1/tasks?stage_id=` 逐段拉（不再「全量 300 条拉回前端分组」，G5 关：上限附近漏数据的隐患作废）。按 `kind` 分平台/业务；`open_tasks` 由阶段 DTO 直接给，不在前端重算。

## 不做

- 不做跨项目的任务清单（本视图属于某个项目）。
- 不在编排过程栏里给 `取消` 之外的批量操作；不把平台任务塞进 7 列看板。
- 不做自定义分组/排序（顺序 = 阶段 ordinal，组内 = 状态固定顺序 + 优先级降序）。
- 不新增导航项 / 独立路由 / 独立页面组件（G10：必须是看板页的渲染分支）。
