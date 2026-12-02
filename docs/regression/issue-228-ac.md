# issue 228 回归验收证据表（AC1–AC28）

- 任务：`t_01M8THABEGVDE7TMY3JTF25MHP`（回归验收与证据归档，项目 echuan-3 · 实施 seq6 收口卡）
- 判定依据：PRD v0.3 的 AC1–AC28（`/workspace/echuan-需求-issue228.md`）+ 技术方案 §3 AC 覆盖表、§9.3 验证环境
- 回归基线：`origin/feature/echuan-3` = **b4047cc**（含 seq1–seq5 全部合并）；本任务分支 `task/t_01M8THABEGVDE7TMY3JTF25MHP`
- 截图目录（三断点，绝对路径）：`/workspace/.probe/t06/shots/`
  - 命名：`<状态>__ge1280.png`（1440×900）/ `__md768.png`（1024×768）/ `__lt768.png`（390×844，移动视口）
  - 共 27 组 × 3 档 = **81 张**；`sha256sum` 全目录校验**无重复字节**（弹层类每档「现开弹层 → 现拍」）
- 取证服务（仓库外临时配置 + 独立数据目录 + 非 8720/8721 端口）：
  - 3 段（立项/方案/实施）18730：`ECHUAN_LISTEN=0.0.0.0:18730 ECHUAN_DATA_DIR=/workspace/.probe/t06/data-3 ./echuan -config configs/echuan.yaml`
  - 2 段 18732：`/workspace/.probe/t06/cfg/two-stage.yaml`（数据 `data-2`）；1 段 18731：`/workspace/.probe/t06/cfg/one-stage.yaml`（数据 `data-1`）
  - 与方案 §9.3 的唯一偏差：单段 / 两段配置必须让每个业务类型都落在某段（启动校验 R11），故单段 intake 白名单写成
    `[requirement, design, breakdown, dev]`、两段把 `dev` 放第 2 段；方案里「只留 intake 一段」的写法会被 R11 拒绝启动
    （实测：`kind "design" is not listed by any stage (R11)`）。段位判定只看 ordinal 与 `stage_total`，与 kinds 归属无关，
    因此该偏差不削弱 AC17–AC19 的验证目的。
- 页面取证方式：browserless（`ws://browserless:3000?token=test-token`）+ puppeteer-core；驱动脚本与原始证据全部在仓库外
  `/workspace/.probe/t06/`（`round2a–e.mjs`、`evidence-r2*.json`、`drive*.mjs`），仓库内没有验证装置。

## 本次返工改了什么（上一轮验收不通过后）

| 文件 | 改动 | 为什么 |
|---|---|---|
| `web/src/lib/stage.ts` | 未结算分支的原因文案由写死「推进」改为随 `advanceLabel` 换词 | 末段 / 唯一段的原因行出现了 PRD AC11 与 §4.4 明令禁止的「推进」字样（上一轮把这条判成 PASS，属证据与结论失真） |
| `web/scripts/stage-actions-matrix.mjs` | 新增 4 条断言（§11b：末段 / 唯一段 → `完成要求`；首段 / 中间段 → `推进要求`），断言数 27 → 31 | 这行只出现在未结算态，截图矩阵查不出来；放进 `make web` 门禁，下次回退在 CI 前就会被拦住 |
| `docs/regression/issue-228-ac.md` | 本文件（AC11 证据换新、AC19 与「项目已关闭」引用真弹层截图、AC16 附加断言如实修正、底栏可见集合与焦点顺序按实测改正） | 上一轮有 2 处引用截图是字节重复（弹层没有有效证据）、1 处附加断言不成立 |

除这三处外未改任何文件：`internal/`、`api/`、`configs/`、其它组件一行动；`internal/web/dist` 提交前已还原。

## 派生层与构建门禁（自动化证据）

| 命令 | 退出码 | 关键输出 |
|---|---|---|
| `node web/scripts/stage-actions-matrix.mjs` | 0 | `[stage-matrix] 断言 31 条，通过 31 条，失败 0 条`（其中 `⑪b 未结算原因按段位换词` 4 条全过） |
| `pnpm --dir web exec tsc --noEmit` | 0 | 无 `error TS` 输出 |
| `make web` | 0 | style-debt 通过 → `[stage-matrix] 断言 31 条，通过 31 条` → vite build → `[size] JS gzip 204378 B <= 阈值 344056 B` → `前端产物已同步到 internal/web/dist` |
| `make build` | 0 | `built ./echuan (56b511c-dirty @ 56b511c)`——这是**工作树含本卡未提交改动**时的构建输出（`-dirty` + 当时的 HEAD `56b511c`），取证用的就是这个二进制。分支头 `bdd3dae` 的干净检出上复跑 `make web && make build` 不会带 `-dirty`，戳会变成 `built ./echuan (<HEAD 短 sha> @ <HEAD 短 sha>)`，所以别把上面这个戳当可复现基线 |

## 28 行证据表

> 「底栏可见」= 该断点下 `getClientRects()` 非空且未被 CSS 隐藏。桌面 / 平板下 `.ui-stage-panel__footSettle`
> 是 `display:none`（结算入口只在结算区，M2 决策），只有 <768 才把「结算 / 重新结算」放进底栏——所以
> 桌面截图里底栏看不到那颗键是**设计如此**，不是缺失。

| AC | 场景 | 证据（命令输出行 / 请求原文 / 截图绝对路径） | 结论 |
|---|---|---|---|
| AC1 | 末段（open）决定区 | 决定区按钮 = `[完成(可点), 回退(可点)]`，DOM 无「推进」：`/workspace/.probe/t06/shots/s3-last-open__ge1280.png`（+ md768/lt768） | PASS |
| AC2 | 末段 open 桌面 / 平板底栏 | 底栏可见 = `[关闭, 回退, 完成]`（1440 与 1024 各一档，`s3-last-open__ge1280.png` / `__md768.png`）；底栏 DOM 里的「重新结算」两颗窄屏才有，见 AC3 | PASS |
| AC3 | 末段 open <768 底栏 | 390×844 底栏可见 = `[关闭, 重新结算, 回退, 完成]`，推进类只有「完成」一颗：`s3-last-open__lt768.png` | PASS |
| AC4 | 首段（open）决定区 | 决定区按钮 = `[推进]`（未结算故禁用），**无「回退」节点**：`s3-first-open__ge1280.png` | PASS |
| AC5 | 首段 open 三处底栏 | 底栏可见 = `[关闭, 推进]`（1440 / 1024）、`[关闭, 结算, 推进]`（390），三档都无「回退」：`s3-first-open__ge1280/md768/lt768.png` | PASS |
| AC6 | 首段 open 键盘 Tab 遍历 | 真按 Tab 24 次：初始焦点在「关闭阶段面板」，随后 `结算 → 去结算 → 新建任务 → 编排阶段任务行 → 关闭（底栏）`，再走出抽屉回到页面背景，然后回到面板头部循环；`tabHasRollback=false`，面板内可聚焦元素清单里也没有「回退」：`/workspace/.probe/t06/evidence-r2a.json` | PASS |
| AC7 | 末段点「完成」的弹层 | 标题 `完成最后一个阶段？`；主按钮 `完成`；身份行 `以 zhang 身份完成`；三档各自现开现拍：`s3-last-complete-dialog__ge1280/md768/lt768.png` | PASS |
| AC8 | 完成后轻确认 | 三个断点各做一次真实完成，提交后立刻确认 `[data-ui="stage-completed-notice"]` 在 DOM 中、文案逐字 `最后一段已完成`（无「关闭项目」）：`s3-last-complete-flash__ge1280/md768/lt768.png`、`evidence-r2d.json` | PASS |
| AC9 | 完成后项目状态 | `GET /v1/projects?id=APP-30`（及 APP-31/32）→ `"status":"open"`，而阶段 1/2/3 全部 done（`evidence-r2d.json`；另 APP-5 同结论见 `evidence-r2a.json`） | PASS |
| AC10 | 完成后阶段条尾部 | 阶段条提示条逐字 `全部阶段已完成 / 这个项目没有进行中的阶段了…` + 动作 `关闭项目`：`s3-last-complete-notice__ge1280/md768/lt768.png`（与 AC8 同一次完成、待轻确认自动消失后再拍，两帧不同图） | PASS |
| AC11 | 末段未结算的决定区 | 原因行 = `!先结算，再决定：完成要求这条阶段上已经有结算结果。` + 出口 `去结算`；**不含「推进」**，与 PRD AC11 / §4.4 文案一致（修复前此处是「推进要求…」）：`s3-last-unsettled__ge1280/md768/lt768.png`、`evidence-r2a.json` | PASS |
| AC12 | 末段 done 的决定区 note | `这一段已完成：zhang 于 12-02 15:34 完成。需要改就回退到这一段。`：`s3-last-done__ge1280/md768/lt768.png` | PASS |
| AC13 | 末段时间线 | 条目 `12-02 15:34 完成 · 阶段完成 zhang <task>`（动作值仍是 advance）：`s3-last-done__*.png`、`evidence-r2a.json` | PASS |
| AC14 | 中间段（第 2 段 open） | 决定区 `[推进(可点), 回退(可点)]`，原因行 `✓已结算、业务任务全部完成：可以推进。`；弹层标题 `推进到「#3 实施」？`（三档一致）：`s3-mid-open__*.png`、`s3-mid-advance-dialog__*.png` | PASS |
| AC15 | 首段（done）回退弹层 | 弹层 `回退到哪个阶段？` 列出目标 `#1 立项 已完成 12-02 15:33 · zhang 推进 已结算`（非空态）：`s3-first-done-rollback-dialog__ge1280/md768/lt768.png` | PASS |
| AC16 | 同屏两处动作一致 | 首段 open：决定区 `[推进(禁用)]`、底栏可见 `[关闭, 推进(禁用)]`，两处禁用 title 同一条 `先结算，再决定：推进要求这条阶段上已经有结算结果。`；末段 open：决定区 `[完成, 回退]` 与底栏可见 `[关闭, 回退, 完成]` 全可点。**如实登记**：决定区那颗禁用按钮**没有** `aria-describedby`——`ui/Button` 只转发 `describedBy` prop，`StageDecision` 传的 `aria-describedby` 被丢弃；底栏那颗有。属既有可访问性缺口：登记在**本卡第二轮独立验收报告** `/workspace/.probe/t06-tester/REPORT.md`（§2 第 4 点、§6「一般」档）；仓库内没有单独的卡号条目（已核 `git log -S describedBy -- web/src/ui/Button.tsx`（唯一命中 `2d47e95`，即阶段面板实现提交，其中无该缺口的登记）、`docs/` 与 `design/` 均无对应条目），本卡不改，也不影响「集合与可点性一致」这一结论 | PASS |
| AC17 | 1 段配置起服务，唯一段（open） | 单段项目：决定区 `[完成]`（未结算禁用）、底栏可见 `[关闭, 完成]`（390 档为 `[关闭, 结算, 完成]`），**无「回退」**；原因行 `完成要求…`；单段 done 后决定区 `[回退]` + note `…zhang 于 … 完成。`：`s1-single-open__*.png`、`s1-single-done__*.png`、`evidence-r2e.json` | PASS |
| AC18 | 2 段配置起服务，第 1 段（open） | 决定区 `[推进]`（禁用原因：先结算）、底栏可见 `[关闭, 推进]`（390 档含「结算」），无「回退」：`s2-first-open__*.png`、`evidence-r2b.json` | PASS |
| AC19 | 2 段第 2 段（open） | 决定区 `[完成, 回退]`、底栏可见 `[关闭, 回退, 完成]`（390 档含「重新结算」）；点「完成」弹层标题 `完成最后一个阶段？`、正文 `这是最后一个阶段…`、身份行 `以 zhang 身份完成`：`s2-last-open__*.png`、`s2-last-complete-dialog__ge1280/md768/lt768.png`（每档现开现拍） | PASS |
| AC20 | pending / 已退回 | pending（3 段项目第 2 段）：决定区 `[]`，note `上一段完成后平台会自动把它打开…`；已退回（回退后第 2 段）：决定区 `[]`，note `上游回退后这一段退回待开始…`，chip 状态 `已退回`：`s3-pending__*.png`、`s3-rolled-back__*.png` | PASS |
| AC21 | 末段决定区提示句 | 逐字 `这一段做完了吗？完成后项目里没有进行中的阶段。`（无「往下走」）：`s3-last-open__ge1280.png` | PASS |
| AC22 | 末段「完成」提交 | CDP 抓到的真实请求：`POST http://dsh-agent:18730/v1/stages/advance`，`postData={"stage_id":"ps_01M8TTRWC0RV3HYFKZVETPCNGV","actor":"zhang"}`（只有两个字段）：`evidence-r2a.json` | PASS |
| AC23 | 409 settle_required 落点 | 弹层不关；warning 条 `这条阶段还没有结算结果（409 settle_required）` + 主按钮 `去结算`。造法：弹层打开后另一客户端回退到首段再走回末段（结算随回退清空）再提交；三档各用一个新项目：`s3-gate-settle-required__ge1280/md768/lt768.png` | PASS |
| AC24 | 409 stage_has_open_cards 落点 | 弹层不关；danger 条 `还有 1 个未完成业务任务（409 stage_has_open_cards）` + 任务号 chip（三档各自不同的真实任务号）+ 主按钮 `去处理任务`：`s3-gate-open-cards__ge1280/md768/lt768.png` | PASS |
| AC25 | 409 stage_not_open 落点 | 弹层不关；换成 `这个阶段已经不在进行中了（409 stage_not_open）` + 主按钮 `刷新阶段`（造法：弹层打开后另一窗口回退掉该段）：`s3-gate-stale__ge1280/md768/lt768.png` | PASS |
| AC26 | 首段「推进」提交 | `POST /v1/stages/advance`，`postData={"stage_id":"ps_01M8TTRWA1B0G84RRNBJ2ZDRW3","actor":"zhang"}`；成功后 `1:done 2:open 3:pending`：`evidence-r2b.json`、`s3-first-advance-after__*.png` | PASS |
| AC27 | 首段 done 回退到首段 | `POST /v1/stages/rollback`，`postData={"target_stage_id":"ps_01M8TTRWDA806632GBTNJ9BDGM",…}` 与首段 stage_id 相同；回退后 `1:open`、`2:pending + suspended`、`3:pending`：`evidence-r2b.json`、`s3-first-done-after-rollback__*.png` | PASS |
| AC28 | 末段 open 已结算时「重新结算」的禁用提示 | 每个断点各做一次——先切好视口再点，settle 响应人为拖慢 8s（脚本 `round2f.mjs` 的 `sleep(8000)`，与「未覆盖项/残余风险」第 3 条同一口径），**截图前那一刻的 DOM 已确认是禁用态**：桌面/平板在**结算区**可见那颗 `重新结算` disabled，title = `正在提交：这一次决定还没回来，等它回来再动手。`（同档底栏那颗 disabled 但被桌面 CSS 隐藏）；<768 档结算区与底栏两颗都可见、都 disabled、同一条 title；原因行 `!正在提交：…` 不以「可以完成」结尾，提交完成后才回到 `已结算、业务任务全部完成：可以完成。`：`s3-last-open-resettle-busy__ge1280/md768/lt768.png`、`evidence-r2f.json` | PASS |

## 回归面逐条（卡片第 6 项）

| 项 | 证据 | 结论 |
|---|---|---|
| AC14 中间段文案与改动前逐字一致 | 与 #228 之前基线 `469d05a` 比字面：`StageDecision.tsx` 的 `这一段做完了吗？往下走，还是回去改？`、`AdvanceConfirm.tsx` 的 `'推进到「' + nextTitle + '」？'`、决定区 `推进`/`回退` 三处字面完全一致（`git show 469d05a:web/src/...` 逐行对照）；界面实测见 AC14 行 | PASS |
| AC15 首段 done 回退目标非空 | 见 AC15 行（目标列表含 `#1 立项`） | PASS |
| AC20 pending / 已退回无动作按钮 | 见 AC20 行（两态决定区均为空数组） | PASS |
| AC26 首段推进仍是 POST /v1/stages/advance，体只有 stage_id + actor | 见 AC26 行（CDP 抓包原文） | PASS |
| AC27 首段 done 回退目标是首段自身 | 见 AC27 行（target_stage_id 与首段 stage_id 逐字相同） | PASS |
| 项目已关闭时阶段面板行为与基线一致（非目标 5） | `POST /v1/projects/close?id=APP-10` → 204；面板照常渲染（决定区 `[完成, 回退]`），阶段条 `项目已关闭 … 重开项目`：`s3-project-closed__ge1280/md768/lt768.png`；点「完成」提交 → 服务端 409 `v3: project is closed: APP-10` → 弹层落 `other` 闸门：danger 条 `完成失败` + 主按钮 `重试`、弹层不关：`s3-project-closed-gate__ge1280/md768/lt768.png`（三档均为真实弹层帧，与面板帧不同图）。除「推进」一词按段位变「完成」外，落点、出口、提示与基线同一套代码路径（`AdvanceConfirm` 的 `other` 分支未改） | PASS |
| 只读页签（阶段记录） | 末段任务详情「阶段记录」页签：纯只读，页签内 `buttons: []`（无「重新结算」等写入口），结算结果与时间线与面板同源：`s3-readonly-stage-record__ge1280/md768/lt768.png`、`evidence-r2b.json` | PASS |

## 必须覆盖状态清单（卡片第 12 项）与对应截图

3 段项目：首段 open `s3-first-open`｜中间段 open `s3-mid-open`｜末段 open `s3-last-open`｜首段 done `s3-first-done-rollback-dialog`｜末段 done `s3-last-done`｜pending `s3-pending`｜已退回 `s3-rolled-back`
2 段项目：第 1 段 `s2-first-open`｜第 2 段 `s2-last-open`
单段项目：唯一段 open `s1-single-open`｜唯一段 done `s1-single-done`
只读页签：`s3-readonly-stage-record`
弹层（可见形态）：末段完成 `s3-last-complete-dialog`、中间段推进 `s3-mid-advance-dialog`、单段完成 `s1-single-complete-dialog`、2 段末段完成 `s2-last-complete-dialog`、回退 `s3-first-done-rollback-dialog`、settle_required `s3-gate-settle-required`、open_cards `s3-gate-open-cards`、stale `s3-gate-stale`
项目已关闭：`s3-project-closed`、`s3-project-closed-gate`
轻确认 / 阶段条提示：`s3-last-complete-flash`、`s3-last-complete-notice`

## 未覆盖项 / 残余风险

1. **弹层 `identity-unset` 态不可达（未执行）**：`web/src/lib/identity.ts` 的 `read()` 在 localStorage 缺失/非法时回落
   `DEFAULT_IDENTITY='operator'`，代码层面身份永不为空，因此「身份未设定」这一弹层分支在真实界面进不去。未构造伪造状态去凑这张图。
2. **派生产物陈旧（观察项，未改）**：`origin/feature/echuan-3` 已提交的 `internal/web/dist` 与源码不一致——提交的
   `index-DVh6Heel.js` 里搜不到 seq5 的 AC8 文案 `最后一段已完成`，本次 `make web` 产出的 `index-BsLio6BK.js` 里有。
   只跑 `make build`（不跑 `make web`）出的二进制会带旧前端。按卡片约束本卡未改该产物，建议发布前用 `make web && make build` 重新固化。
3. **AC28 的禁用态可达面窄**：末段 open 已结算时，「重新结算」只有在「提交中」或「阶段数据没读全」时才禁用（身份永不空、
   已结算时 `settling` 不成立，未完成任务只挡住推进）。本次用「settle 响应拖慢 8s」抓提交中态（脚本 `round2f.mjs` 的 `sleep(8000)`，与 AC28 行同一口径）；桌面上这颗键在结算区、<768 才进底栏，
   两处都是同一条 `actions.reason`。
4. **AC23/AC25 需要并发窗口**：两态都是「弹层打开后服务端状态被另一客户端改掉」，用并行 HTTP 客户端构造（PRD 描述的造法），
   未用两个真浏览器窗口复现。
5. **底栏「结算 / 重新结算」在桌面被 CSS 隐藏**（`.ui-stage-panel__footSettle{display:none}`，<768 才显示）是既有设计
   （M2 决策：结算入口只在结算区），不是本卡引入的回归；docs 里所有「底栏可见」均按实测可见集合登记。
6. **服务与数据都在仓库外**：`/workspace/.probe/t06/`（配置 `cfg/`、数据 `data-1..3`、截图 `shots/`、证据 `evidence*.json`、
   驱动脚本 `round2a–e.mjs`）。复跑需重起三台临时服务（18730/18731/18732）并重新造数。
