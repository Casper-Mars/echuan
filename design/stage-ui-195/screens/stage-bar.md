# 屏：stage-bar（看板页头 · 阶段条）

> 出处：技术方案 §8.5「阶段条（看板页头）」+ §3.2 阶段三态 + §7.10 最后阶段与项目关闭。
> 主题：**暗色是默认与验收基准**（沿用既有 `design/README.md`「B 暗色仪表盘」与 `web/src/theme` 的 `DEFAULT_THEME_MODE = 'dark'`），验收图看 `refs/stage-bar__<viewport>__dark__<state>.png`；亮色同套保留为对照（`__light__`）。`check.mjs` 的截图存在性校验按亮色命名逐张核对，所以 `refs/` 里两套都在。
> 这是**改动既有屏**（`web/src/features/board/BoardPage.tsx`），不是新屏：阶段条插在页头与看板列之间，列与筛选不动。

## 目标

一眼看清「这个项目走到第几段、哪一段在进行、每段还剩多少活」；阶段条的每一条都是**进入阶段详情面板的入口**。
「当前阶段」不额外画指针或下拉：`status === 'open'` 那一条高亮就是当前阶段（方案 §3.2 不存 `current_stage`）。

## 结构

自上而下：页头（项目名 · 已关闭标识 · 任务数 · 自动刷新提示 · **身份** · 视图切换 · 类型/状态筛选 · 新建任务）→ **阶段条** → 阶段条尾部提示条（仅末段完成态）→ 看板列（7 列不变）。

**身份入口（G7 定案）**：页头标题块左侧一枚 `ui/IdentityBadge` —— `● 身份 zhang` + 一行说明「推进 / 回退会记在这个名字下（自述，不做校验）」（移动端隐藏说明句）。点开可改，值存 localStorage，1–64 字符、不以 `agent:` 开头；为空时显示「身份 未设定」（warning 底），此时推进/结算/回退全部禁用并给原因。**身份放在标题块而不是右侧动作区**：右侧动作区在阶段面板抽屉打开时会被盖住，而身份必须始终可见。

阶段条 = 一条横向滚动条，按 `ordinal` 升序放 N 个阶段 chip，chip 之间一个 `→` 连接符（表达串行）：

| 元素 | 内容 | 说明 |
|---|---|---|
| `序号` | `#1`…`#N`，mono、caption、`text.muted` | 来自 `ordinal`，不猜当前 |
| 显示名 `label` | `stage.label`（单行，超长省略 + `title` 全文） | 显示名快照，配置改了不影响在跑项目 |
| `状态徽标` | 待开始 / 进行中 / 已完成 / 已退回 | 由 `status` + notes 末条 `suspended` 推出，见下 |
| `未完成业务任务数` | `open_tasks`，写「3 未完成」；0 时不显示 | 只算业务任务（平台任务不计，与 §7.8 同口径） |
| `已完成标记` | done 时右侧小字 `done_at` 时分 | 让人知道这一段什么时候结束的 |

状态 → 视觉（`data-state`）：

| 状态 | 语义 | chip 表现 | 徽标 tone |
|---|---|---|---|
| 待开始 `pending` | 未到 | 降透明度（0.72）+ `border.subtle`，无阴影 | neutral（待开始） |
| 进行中 `open` | 进行中（唯一） | `action.primary` 1px 描边 + 2px 品牌左竖条 + `shadow.e2` + 顶线渐光；`aria-current="step"` | info（进行中） |
| 已完成 `done` | 已完成 | 正常描边 + `feedback.success` 左侧竖条 + 完成时间 | success（已完成） |
| 已退回 `rolled-back` | 被上游回退让位 | `pending` 底 + `feedback.warning` 虚线描边 + 徽标「已退回」 | warning（已退回） |

chip 高度对齐看板列头信息密度：单行 + 一行 meta，内距 `space.3`/`space.4`，不与看板列抢高度。

## 末段完成提示（无 open 阶段）

全部阶段 done（`next_stage = null`，项目仍 open）时，阶段条尾部出现一条提示条（`ui/Alert` tone=info，桌面与阶段条同一行右侧；移动端换行到条下）：

- 标题：**全部阶段已完成**
- 正文：「这个项目没有进行中的阶段了。新建任务前请先关闭项目；要回到之前某一段改东西，就打开那段做回退。」
- 动作：`关闭项目`（primary，走既有 F5 关闭流程）+ `按阶段查看`（ghost → 下文的阶段任务清单）

同时页头 `新建任务` 置灰，hover/`title` 提示「没有进行中的阶段」，点击不发请求（不发请求也就拿不到 409 `no_open_stage`；真撞上时的文案见 `screens/create-task.md`）。

## 使用 token

`surface.raised` `surface.overlay` `border.subtle` `border.default` `action.primary` `feedback.success` `feedback.warning` `text.primary` `text.muted` `space.2~5` `radius.12` `shadow.e1/e2` `text.caption` `text.small`

## 组件

`ui/StageBar`（新增，容器 + 滚动 + 「第 N / N 段」指示器）、`ui/StageChip`（新增，单条阶段）、`ui/StageStatusPill`（新增，4 态阶段徽标）、`ui/Alert`（末段提示条）、`ui/Button`、`ui/Segmented`（视图切换，仅 `screens/tasks.md` 用到）。Mantine 映射见 `components.md`。

## 断点

| 断点 | 阶段条形态 |
|---|---|
| ≥1280（desktop） | chip 等宽自适应（`min 156px`，flex 均分剩余空间），N≤5 时铺满不滚动；`→` 连接符可见；提示条与条同行右侧 |
| 768–1279（tablet） | chip `flex: 0 0 168px` 横向滚动 + `scroll-snap: x mandatory`，连接符保留；滚动时首尾切片对齐 |
| <768（mobile） | chip `flex: 0 0 min(64vw,220px)`，条内 `scroll-snap`；条上方一行「第 2 / 3 段 · 方案」指示器（复用看板列指示器样式）；状态徽标与计数保留，完成时间隐藏；提示条整行在条下方，按钮 44 高 |

移动端不让阶段条变成竖向列表：它必须与看板列一样是「横向切」的心智，切段与切列同构（F4 口径）。

## 状态矩阵

| 状态 | 内容 | 截图 |
|---|---|---|
| `default` | 立项 done / **方案 open（进行中，未结算）** / 实施 pending；方案 open_tasks=3；平台任务：方案的编排任务是 `in_progress`（编排过程在跑） | refs/stage-bar__{desktop,tablet,mobile}__dark__default.png |
| `settling` | 同 default，但方案上已派结算任务且仍是 `in_progress`（结算进行中、`settled_at` 仍空）；chip 追加 `结算中` 小标 | refs/stage-bar__{desktop,tablet,mobile}__dark__settling.png |
| `settled-open` | 方案已结算（`settled_at` 有值）+ 仍有 2 个未完成业务任务；平台任务已无在跑（编排 done） | refs/stage-bar__{desktop,tablet,mobile}__dark__settled-open.png |
| `settled-clear` | 方案已结算 + 未完成业务任务为 0（可以推进）；chip 不显示计数 | refs/stage-bar__{desktop,tablet,mobile}__dark__settled-clear.png |
| `last-done` | 三段全 done（`decided_by`/`done_at` 齐），**没有 open 阶段**：无高亮 chip；尾部提示条「全部阶段已完成」+ 关闭项目；新建任务置灰 | refs/stage-bar__{desktop,tablet,mobile}__dark__last-done.png |
| `rolled-back` | 回退到立项：立项 open（重新开始，带 `rollback` 流水）、方案与实施 `pending` + 徽标「已退回」；立项上有回退编排任务在跑 | refs/stage-bar__{desktop,tablet,mobile}__dark__rolled-back.png |
| `loading` | 阶段列表未回来：3 个骨架 chip（宽度按 desktop/tablet/mobile 的 chip 宽度），页头与看板列正常 | refs/stage-bar__{desktop,tablet,mobile}__dark__loading.png |
| `error` | `GET /v1/stages` 失败：阶段条位置一条错误条「阶段加载失败：保留上次数据（GET /v1/stages）」+「重试」；**不整块消失**（看板列照常可读） | refs/stage-bar__{desktop,tablet,mobile}__dark__error.png |

状态维度对照（覆盖要求：阶段状态 × 是否有平台任务在跑）：

| 阶段状态 | 平台任务在跑 | 落在哪个截图 |
|---|---|---|
| 未到 `pending` | 无 | `default` / `settled-*` 里的实施段 |
| 已退回 `pending` | 有（回退编排任务） | `rolled-back` |
| 进行中·未结算 `open` | 有（编排 `in_progress`） | `default` |
| 进行中·结算在跑 `open` | 有（结算任务 `in_progress`） | `settling` |
| 进行中·已结算有待办 `open` | 无 | `settled-open` |
| 进行中·已结算已清 `open` | 无 | `settled-clear` |
| 已完成 `done` | 无 | `last-done`（三段） |

## 交互

1. 点任意 chip → 打开 `screens/stage-panel.md` 的阶段详情面板（URL `?stage=<stage_id>`，可分享；关闭清掉该 query）。
2. 键盘：chip 是 `button`，`←/→` 在条内移动焦点并自动 `scrollIntoView({block:'nearest'})`；Enter/Space 打开。
3. 高亮 chip 的 `aria-current="step"`，读屏播报「第 2 段，方案，进行中，3 个未完成任务」。
4. 15s 自动刷新沿用看板：阶段条与看板列同一个刷新节拍，刷新不打断横向滚动位置、不抢焦点。
5. `已关闭` 项目：阶段条照常渲染（只读），末段提示条换成「项目已关闭」说明，`关闭项目` 换成 `重开项目`（既有 F5）。

## 数据来源

`GET /v1/stages?project_id=`（一次拿全 N 条）；`status` / `open_tasks` / `done_at` / `settled_at` / `notes` 都来自阶段 DTO（§6.3）。**不请求、也不存在 `current_stage`**：高亮 = 本地挑出 `status === 'open'` 的那一条。

## 不做

- 不在阶段条上做任何决定（推进/回退/结算都在面板里）：条上按钮只有入口语义。
- 不做阶段拖拽排序、不做阶段类型管理（本期不做，见任务书）。
- 不在 chip 上显示平台任务数（平台任务不阻塞推进，混进计数会误导）。
