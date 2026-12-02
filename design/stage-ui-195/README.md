# 驿传 Echuan · 阶段交互设计实例（issue #195）

本目录是**阶段交互（设计卡）**的完整设计契约与效果图，供 dev 照做、tester 对照。它**增量于**仓库里已有的 `design/`（Web UI 重做 v0.3）：品牌色、字体栈、断点、22 个既有组件一概沿用，本卡只新增「阶段」相关的屏、组件与流程。

- 上游技术方案：`/workspace/deliver5/tech-spec-195-flow-stage-v7.md`（本目录所有界面口径都落在它的 §3.2 / §3.4 / §6.3 / §7.4–7.6 / §8.5 / §10.2）
- 参考实现现状（只读）：`/workspace/repo/web`（React 18 + Mantine 8 + Vite + react-router），`/workspace/repo/design`（既有设计实例）
- **本目录不改任何产品代码**：`/workspace/repo` 未被写入。

## 30 秒看懂

| 你想知道 | 看这里 |
|---|---|
| 阶段条长什么样、4 种阶段状态怎么表达 | `screens/stage-bar.md` + `refs/stage-bar__*` |
| 人怎么在阶段上结算 / 推进 / 回退 | `screens/stage-panel.md` + `refs/stage-panel__*` |
| 回退弹层、推进确认怎么写文案、怎么报 409 | `screens/rollback-dialog.md`、`screens/advance-confirm.md` |
| 平台任务（编排 / 结算）怎么和业务任务分开 | `screens/tasks.md`、`screens/task-detail.md` |
| 新建任务为什么只能选白名单类型 | `screens/create-task.md` |
| 用户怎么走完这些流程 | `flows.md`（F6–F10） |
| 组件规格与 Mantine 映射 | `components.md` |
| dev / tester 各自看什么、要改哪些文件 | `handoff.md` |
| 界面缺口与需 CTO 拍板的点 | `handoff.md` §6 |

## 文件

| 文件 | 用途 |
|---|---|
| `tokens.json` | 与既有 `design/tokens.json` **同一份**（17 个 semantic 角色、沙色中性 + 品牌蓝、暗色 `dsh.modes`）。本卡不新增 token、不新增 hex |
| `components.md` | 组件增量：12 个新组件（`ui/StageBar` … `ui/StageTargetList`、`ui/IdentityBadge`）+ 3 个既有组件的增量口径 + 阶段状态色映射 + Mantine 8 映射 |
| `screens/*.md` | 7 屏规格：`stage-bar`、`stage-panel`、`rollback-dialog`、`advance-confirm`、`tasks`、`task-detail`、`create-task` |
| `flows.md` | 流程增量：F6 结算→推进、F7 回退、F8 新建任务、F9 平台任务、F10 移动端；F1 一句话增量 |
| `mock/src/` | 原型**唯一源**（`mock.js` / `styles.css` / `tokens.css`）：`?state=<state>&theme=<light\|dark>` 驱动，状态写到 `document.documentElement.dataset.state` |
| `mock/<screen>/` | 每屏一个可截图目录（`index.html` 里 `window.__SCREEN__`），文件由脚本从 `mock/src` 复制，md5 全等 |
| `mock/build-mocks.mjs` | 生成 `mock/<screen>/` |
| `mock/shoot.sh` | 截图脚本（三视口 × 状态矩阵 × light/dark），产出 `refs/` 并同步 `shots/` |
| `refs/` | 264 张截图 = 7 屏 × 44 个状态 × 3 视口 × 2 主题（`<screen>__<viewport>__<theme>__<state>.png`）。**验收基准 = `__dark__`**（沿用既有 design 的暗色默认）；`__light__` 为对照，两套都在，`check.mjs` 按亮色命名逐张校验存在性。v3（issue #228）新增 `stage-panel` 的 `first-open` / `single-open` 两态（+12 张），并重出 `advance-confirm__*__last` 6 张 |
| `shots/` | 与 `refs/` 逐字节相同的副本（本卡交付口径要求 `shots/`，命名完全一致） |
| `handoff.md` | 交接单 v3：design_ref、屏/状态清单（44 态）、文件落点、验收口径、G 清单裁决、缺口与风险 |

## 复现命令

```bash
cd /workspace/design-195
KIT=/home/node/.dsh/profiles/web/node_modules/dsh-agent-cto/design-kit

# 1) 令牌 → CSS 变量（只有 tokens.json 变了才需要重跑）
node $KIT/scripts/tokens-to-css.mjs tokens.json mock/src/tokens.css

# 2) 生成每屏截图目录（mock/src → mock/<screen>/）
node mock/build-mocks.mjs

# 3) 出图：7 屏 × 状态矩阵 × desktop/tablet/mobile × dark（验收基准）+ light（对照），并同步 shots/
bash mock/shoot.sh both
# 单主题 / 单屏（dark = 验收基准；light 只出对照图）：
bash mock/shoot.sh dark
bash mock/shoot.sh dark tasks

# 4) 契约校验（必须 0 错误）
node $KIT/scripts/check.mjs .
# → [check] 通过（0 个警告）
```

截图依赖一个 browserless CDP 端点，本环境：

```bash
bash mock/shoot.sh both
# 内部使用：--url "ws://browserless:3000?token=test-token" --browser-host dsh-agent
# 换环境：DSH_BROWSER_CDP_URL / DSH_BROWSER_HOST / DESIGN_KIT 三个变量覆盖
```

确定性：脚本固定 `prefers-reduced-motion: reduce`，mock 无动画、无外部字体、无随机数；同一命令重跑 PNG 逐字节一致（已验证：同一 `--states` 重跑 md5 相同）。

## 视口

| 名字 | 尺寸 | 说明 |
|---|---|---|
| `desktop` | 1440×900 | 左栏 240 + 阶段条一行 + 看板/面板 |
| `tablet` | 1024×768 | 左栏 64 图标栏；阶段条横向滚动 |
| `mobile` | 390×844 | 无侧栏 + 底部 TabBar；阶段条横向滚动、面板全屏、弹层贴底 |

## v2 相对 v1 的变化（CTO 裁决与返工 6 条）

- **同一屏两个结论已修**：阶段动作的启用态由 `lib/stage.ts` 的 `stageActions()` 一处派生，决定区、桌面底栏、移动底栏共用；禁用主按钮改成中性底 + 灰字（不只靠透明度）。证据图 `refs/stage-panel__desktop__light__settled-open.png`。
- **身份入口搬家**：从推进确认弹层里的必填输入框，改成**看板页头一次性设定**（`ui/IdentityBadge`，localStorage），弹层里只读一行「以 zhang 身份推进 · 改」；身份为空时新增 `advance-confirm` 的 `identity-unset` 态（第 42 态）。
- **结算区改确定断言**：`settling_task_id` 非空 = 结算在跑；`last_settle_task_id` = 上次用的是哪张。删掉「从 notes 反推」的说法。
- **时间线用 `notes.from`**：一条 `suspended` 直接渲染「因「方案」回退退回待开始」。
- **「按阶段」收紧为渲染分支**：看板页 `?view=stages`，不新增导航项 / 路由 / 页面组件，默认仍是 7 列。
- **board.md 旧 refs 处置**：见 `handoff.md` §5 里可直接粘进 `design/screens/board.md` 的说明段落。

## v3 相对 v2 的变化（issue #228：动作集合按段位收敛）

- **段位判定进同一条派生**：`stageActions(stage, {openTasks, settling, segment})` 增加 `segment`（首段 / 中间段 / 末段 / 唯一段，按 `ordinal` + 阶段总数判定，不写死 3 段）、`advanceLabel`（末段 / 唯一段 = “完成”）、`showRollback`（首段 open 与唯一段 open 不渲染回退）。决定区、桌面底栏、移动底栏仍共用这一份。
- **末段 / 唯一段换词**：决定区提示句、主按钮、底栏主按钮、ok 态原因、完成态 note、时间线条目、弹层标题 / 主按钮 / 身份行 / 轻确认全部按 PRD §4.2 定稿（弹层正文沿用既有那句，不改写成“完成后项目关闭”）。
- **首段 open 不出回退**：DOM 里没有这颗按钮，不是置灰；键盘遍历也遇不到回退入口。
- **回退弹层 empty 态 = 防御态**：唯一的真实入口被本期收掉后正常路径不可达，分支与 refs 保留，不作为验收路径（`screens/stage-panel.md` 与 `screens/rollback-dialog.md` 都写了这句）。
- **三处文档同步**：`screens/advance-confirm.md`（last 态）、`screens/stage-panel.md`（回退口径 + 段位 × 状态动作矩阵）、`flows.md`（F6 末段分支 / F7 入口）。
- **重出三组图**：`advance-confirm__*__last`、`stage-panel__*__first-open`、`stage-panel__*__single-open`（三断点 × 双主题）。另 `rollback-dialog` 全 24 张重出：它的背景就是阶段面板本身，末段的背景主按钮跟着变「完成」、首段的背景不再有「回退」，`empty` 场景的时间线也修掉了「未结算却显示结算已交付」的矛盾。其余 222 张逐字节未变（全量重跑后 md5 对比；段位逻辑只在 `open` 分支上生效）。

## 与既有 design 的关系（重要）

- `tokens.json` 与仓库 `design/tokens.json` **内容一致**（复制而来，只改了 `$description` 一句话）。`tokens.css` 由本目录的 `tokens.json` 重新生成：仓库里 `design/mock/**/tokens.css` 的 `--color-surface-overlay`（暗色）是 `#101a2b`，而 `tokens.json` 里是 `#0f141e`——**旧副本落后于令牌源**，本目录按令牌源生成；差异只影响暗色 overlay 一个值，肉眼不可辨，入 repo 时建议整份替换旧副本。
- 既有 8 屏（board / task-detail / …）的 `refs` 不重出：本卡的 7 屏是**增量**，`board` 的既有 36 张仍是旧形态（没有阶段条）。入 repo 后 `board` 屏需要重出（清单见 `handoff.md` §5）。
- 术语：中文一律「产品 / 项目 / 阶段 / 任务」；任务类型叫「任务类型」；全文无「环节」二字（历史遗留的 `web/src/lib/flow.ts` 注释里还有，属实现侧清理项，见 `handoff.md` §6）。

## 谁看哪部分

| 角色 | 看什么 |
|---|---|
| dev | `handoff.md` §3（文件落点）→ 对应 `screens/*.md` → `components.md` → `refs/` 对照 |
| tester | `handoff.md` §4（验收口径）+ 每屏状态矩阵表里的截图文件名 |
| CTO / OWNER | `handoff.md` §6（缺口与待拍板） |
