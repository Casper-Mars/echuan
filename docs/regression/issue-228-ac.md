# issue 228 回归验收证据表（AC1–AC28）

- 任务：`t_01M8THABEGVDE7TMY3JTF25MHP`（回归验收与证据归档，项目 echuan-3 · 实施 seq6 收口卡）
- 判定依据：PRD v0.3 的 AC1–AC28（`/workspace/echuan-需求-issue228.md`）+ 技术方案 §3 AC 覆盖表、§9.3 验证环境
- 回归基线：`origin/feature/echuan-3` = **b4047cc**（含 seq1–seq5 全部合并）；本任务分支 `task/t_01M8THABEGVDE7TMY3JTF25MHP`
- 本卡**零产品代码改动**：本文件是唯一新增文件，`internal/web/dist` 等构建产物已还原（`git status --short` 只有本文件）
- 截图目录（三断点，绝对路径）：`/workspace/.probe/t06/shots/`
  - 命名：`<状态>__ge1280.png`（1440×900）/ `__md768.png`（1024×768）/ `__lt768.png`（390×844，移动视口）
  - 共 27 组 × 3 档 = **81 张**；弹层类状态的每一档都是「现开弹层→现拍」，避免视口切换把 Mantine 弹层关掉
- 取证服务（均从仓库外临时配置 + 独立数据目录起，未碰 8720/8721 与默认数据目录）：
  - 3 段（立项/方案/实施）：`ECHUAN_LISTEN=0.0.0.0:18730 ECHUAN_DATA_DIR=/workspace/.probe/t06/data-3 ./echuan -config configs/echuan.yaml`
  - 2 段（立项/方案）：`/workspace/.probe/t06/cfg/two-stage.yaml`（127.0.0.1:18732 → 0.0.0.0:18732，数据 `data-2`）
  - 1 段（只有立项）：`/workspace/.probe/t06/cfg/one-stage.yaml`（18731，数据 `data-1`）
  - 与方案 §9.3 的唯一偏差：单段 / 两段配置必须让每个业务类型都落在某一段上（启动校验 R11），
    所以单段的 intake 白名单写成 `[requirement, design, breakdown, dev]`、两段把 `dev` 放到第 2 段；
    方案里「只留 intake 一段」的写法会被 R11 拒绝启动（实测：`kind "design" is not listed by any stage (R11)`）。
- 页面取证方式：browserless（`ws://browserless:3000?token=test-token`）+ puppeteer-core，脚本与产物全部在仓库外
  `/workspace/.probe/t06/`（`drive*.mjs`、`evidence*.json`），未在仓库内留任何验证装置。

## 派生层与构建门禁（自动化证据）

| 命令 | 退出码 | 关键输出 |
|---|---|---|
| `node web/scripts/stage-actions-matrix.mjs` | 0 | `[stage-matrix] 断言 27 条，通过 27 条，失败 0 条` |
| `pnpm --dir web exec tsc --noEmit` | 0 | 无 `error TS` 输出 |
| `make web` | 0 | style-debt 通过 → 矩阵 27/27 → vite build → `[size] JS gzip 204378 B <= 阈值 344056 B` → `前端产物已同步到 internal/web/dist` |
| `make build` | 0 | `built ./echuan (b4047cc-dirty @ b4047cc)`（取证用的二进制即由此产出，前端产物来自上面这次 `make web`） |

## 28 行证据表

| AC | 场景 | 证据（命令输出行 / 请求原文 / 截图绝对路径） | 结论 |
|---|---|---|---|
| AC1 | 末段（open）决定区 | 决定区按钮 = `[完成(可点), 回退(可点)]`，DOM 里无「推进」。截图 `/workspace/.probe/t06/shots/s3-last-open__ge1280.png`（+ md768/lt768） | PASS |
| AC2 | 末段 open 桌面 / 平板底栏 | 底栏 = `[关闭, 重新结算, 回退, 完成]`，推进类只「完成」；截图 `s3-last-open__ge1280.png`（1440）/ `s3-last-open__md768.png`（1024） | PASS |
| AC3 | 末段 open <768 底栏 | 390×844 底栏同样只有「完成」这一颗推进类按钮：`s3-last-open__lt768.png` | PASS |
| AC4 | 首段（open）决定区 | 决定区按钮 = `[推进]`（未结算故禁用），**无「回退」节点**：`s3-first-open__ge1280.png` | PASS |
| AC5 | 首段 open 三处底栏 | 底栏 = `[关闭, 结算, 推进]`，三断点都无「回退」：`s3-first-open__ge1280/md768/lt768.png` | PASS |
| AC6 | 首段 open 键盘 Tab 遍历 | 真按 Tab 22 次，面板内焦点序列：`关闭阶段面板 → 结算 → 去结算 → 新建任务`（`hasRollbackEntry=false`）；面板可聚焦元素清单同样无「回退」：`/workspace/.probe/t06/evidence13.json` | PASS |
| AC7 | 末段点「完成」的弹层 | 标题 `完成最后一个阶段？`；主按钮 `完成`；身份行 `以 zhang 身份完成`：`s3-last-complete-dialog__ge1280/md768/lt768.png` | PASS |
| AC8 | 完成后轻确认 | 看板一次提示 `最后一段已完成`（无「关闭项目」字样）：`s3-last-complete-flash__ge1280/md768/lt768.png` | PASS |
| AC9 | 完成后项目状态 | `GET /v1/projects?id=APP-11` → `"status":"open"`（阶段已全 done，项目仍 open） | PASS |
| AC10 | 完成后阶段条尾部 | 阶段条提示条：`全部阶段已完成 … 关闭项目`（动作仍是关闭项目，本期未改）：`s3-last-complete-notice__ge1280.png`（+md768/lt768） | PASS |
| AC11 | 末段未结算的决定区 | 原因行 `!先结算，再决定：推进要求这条阶段上已经有结算结果。` + 出口按钮 `去结算`，无「推进」字样；`完成` 禁用 title 同一条：`s3-last-unsettled__ge1280.png` | PASS |
| AC12 | 末段 done 的决定区 note | `这一段已完成：zhang 于 12-02 15:12 完成。需要改就回退到这一段。`：`s3-last-done__ge1280.png` | PASS |
| AC13 | 末段时间线 | 时间线条目 `12-02 15:12 完成 · 阶段完成 zhang <task>`（动作值仍是 advance）：`s3-last-done__ge1280.png` | PASS |
| AC14 | 中间段（第 2 段 open） | 决定区 `[推进, 回退]`，原因行 `✓已结算、业务任务全部完成：可以推进。`；弹层标题 `推进到「#3 实施」？`（三档一致）：`s3-mid-open__*.png`、`s3-mid-advance-dialog__*.png` | PASS |
| AC15 | 首段（done）回退弹层 | 弹层 `回退到哪个阶段？` 列出目标 `#1 立项 已完成 12-02 15:05 · zhang 推进 已结算`（非空态）：`s3-first-done-rollback-dialog__*.png` | PASS |
| AC16 | 同屏两处动作一致 | 首段 open：决定区 `[推进(禁用)]` vs 底栏 `[推进(禁用)]`，禁用 title 与 `aria-describedby=decision-reason` 完全相同；末段 open：决定区 `[完成,回退]` vs 底栏 `[回退,完成]` 全部可点，集合与可点性一致。截图为 AC1/AC4 那两组 | PASS |
| AC17 | 1 段配置起服务，唯一段（open） | 单段项目决定区 = `[完成]`（未结算故禁用）、底栏 = `[关闭, 结算, 完成]`，**无「回退」**；单段 done 后决定区 = `[回退]`：`s1-single-open__*.png`、`s1-single-done__*.png` | PASS |
| AC18 | 2 段配置起服务，第 1 段（open） | 决定区 = `[推进]`（禁用原因：先结算）、底栏 = `[关闭, 结算, 推进]`，无「回退」：`s2-first-open__*.png` | PASS |
| AC19 | 2 段第 2 段（open） | 决定区 = `[完成, 回退]`、底栏 = `[关闭, 结算, 回退, 完成]`；点「完成」弹层标题 `完成最后一个阶段？`：`s2-last-open__*.png`、`s2-last-complete-dialog__*.png` | PASS |
| AC20 | pending / 已退回 | pending（3 段项目第 2 段）：决定区 `[]`，note `上一段完成后平台会自动把它打开…`；已退回（回退后第 2 段）：决定区 `[]`，note `上游回退后这一段退回待开始…`，chip `已退回`：`s3-pending__*.png`、`s3-rolled-back__*.png` | PASS |
| AC21 | 末段决定区提示句 | 逐字 `这一段做完了吗？完成后项目里没有进行中的阶段。`（无「往下走」）：`s3-last-open__ge1280.png` | PASS |
| AC22 | 末段「完成」提交 | CDP 抓到的真实请求：`POST http://dsh-agent:18730/v1/stages/advance`，`postData={"stage_id":"ps_01M8TSK6NV6WRZKMAP99KR6DSY","actor":"zhang"}`（只有两个字段）：`/workspace/.probe/t06/evidence5.json` | PASS |
| AC23 | 409 settle_required 落点 | 弹层不关；warning 条 `这条阶段还没有结算结果（409 settle_required）` + 主按钮 `去结算`。造法：弹层打开后另一客户端回退到首段再走回末段（结算随回退清空）再提交：`s3-gate-settle-required__*.png` | PASS |
| AC24 | 409 stage_has_open_cards 落点 | 弹层不关；danger 条 `还有 1 个未完成业务任务（409 stage_has_open_cards）` + 任务号 chip + 主按钮 `去处理任务`（三档逐档现开现提交，chip 为真实任务号）：`s3-gate-open-cards__*.png` | PASS |
| AC25 | 409 stage_not_open 落点 | 弹层不关；换成 `这个阶段已经不在进行中了（409 stage_not_open）` + 主按钮 `刷新阶段`（造法：弹层打开后另一窗口回退掉该段）：`s3-gate-stale__*.png` | PASS |
| AC26 | 首段「推进」提交 | `POST /v1/stages/advance`，`postData={"stage_id":"ps_01M8TS4KT61T1YXY4JWXYGHWM5","actor":"zhang"}`；成功后阶段变 `1:done 2:open 3:pending`：`/workspace/.probe/t06/evidence7.json`、`s3-first-advance-after__*.png` | PASS |
| AC27 | 首段 done 回退到首段 | `POST /v1/stages/rollback`，`postData={"target_stage_id":"ps_01M8TS4KXS2CS7J1DK9GJ81KX4",…}` 与首段 stage_id 相同；回退后 `1:open`、`2:pending + suspended`、`3:pending`：`/workspace/.probe/t06/evidence8.json`、`s3-first-done-after-rollback__*.png` | PASS |
| AC28 | 末段 open 已结算时底栏「重新结算」的禁用提示 | 点「重新结算」后（把 settle 响应人为拖慢 3s 抓提交中态）：底栏 `重新结算` 禁用，title = `正在提交：这一次决定还没回来，等它回来再动手。`（不以「可以完成」结尾）；提交结束后才回到 `已结算、业务任务全部完成：可以完成。`：`s3-last-open-resettle-busy__*.png`、`/workspace/.probe/t06/evidence10.json` | PASS |

## 回归面逐条（卡片第 6 项）

| 项 | 证据 | 结论 |
|---|---|---|
| AC14 中间段文案与改动前逐字一致 | 与 #228 之前基线 `469d05a` 比字面：`StageDecision.tsx` 的 `这一段做完了吗？往下走，还是回去改？`、`AdvanceConfirm.tsx` 的 `'推进到「' + nextTitle + '」？'`、决定区 `推进`/`回退` 三处字面完全一致（`git show 469d05a:web/src/...` 对照）；界面实测见 AC14 行 | PASS |
| AC15 首段 done 回退目标非空 | 见 AC15 行（目标列表含 `#1 立项`） | PASS |
| AC20 pending / 已退回无动作按钮 | 见 AC20 行（两态决定区均为空数组） | PASS |
| AC26 首段推进仍是 POST /v1/stages/advance，体只有 stage_id + actor | 见 AC26 行（CDP 抓包原文） | PASS |
| AC27 首段 done 回退目标是首段自身 | 见 AC27 行（target_stage_id 与首段 stage_id 逐字相同） | PASS |
| 项目已关闭时阶段面板行为与基线一致（非目标 5） | `POST /v1/projects/close?id=APP-10` → 204；面板照常渲染（决定区 `[完成,回退]`）；点「完成」提交 → 服务端 409 `v3: project is closed: APP-10` → 弹层落 `other` 闸门：danger 条 `完成失败` + 主按钮 `重试`，弹层不关；阶段条提示 `项目已关闭 … 重开项目`。除「推进」一词按段位变「完成」外，落点、出口、提示与基线同一套代码路径（`AdvanceConfirm` 的 `other` 分支未改）：`s3-project-closed__*.png`、`s3-project-closed-gate__*.png` | PASS |
| 只读页签（阶段记录） | 末段任务详情「阶段记录」页签：纯只读，无写操作按钮（`buttons: []`），时间线/结算结果与面板同源；页签本身不含「重新结算」入口，第三处调用方的风险在实测形态下不成立：`s3-readonly-stage-record__*.png` | PASS |

## 必须覆盖状态清单（卡片第 12 项）与对应截图

3 段项目：首段 open `s3-first-open`｜中间段 open `s3-mid-open`｜末段 open `s3-last-open`｜首段 done `s3-first-done-rollback-dialog`｜末段 done `s3-last-done`｜pending `s3-pending`｜已退回 `s3-rolled-back`
2 段项目：第 1 段 `s2-first-open`｜第 2 段 `s2-last-open`
单段项目：唯一段 open `s1-single-open`｜唯一段 done `s1-single-done`
只读页签：`s3-readonly-stage-record`
弹层五态（可见形态）：default/last `s3-last-complete-dialog`、中间段 `s3-mid-advance-dialog`、settle_required `s3-gate-settle-required`、open_cards `s3-gate-open-cards`、stale `s3-gate-stale`；回退弹层 `s3-first-done-rollback-dialog`
项目已关闭：`s3-project-closed`、`s3-project-closed-gate`

## 未覆盖项 / 残余风险（交人工判断，不改验收标准）

1. **弹层第 6 态 `identity-unset` 不可达（未执行）**：`web/src/lib/identity.ts` 的 `read()` 在 localStorage 缺失/非法时回落 `DEFAULT_IDENTITY='operator'`，代码层面身份永不为空，因此「身份未设定」这一弹层分支在真实界面进不去。未构造伪造状态去凑这张图。
2. **派生产物陈旧（观察项，未改）**：合并后的 `origin/feature/echuan-3` 里已提交的 `internal/web/dist` 与源码不一致——提交的 `index-DVh6Heel.js` 里搜不到 seq5 的 AC8 文案 `最后一段已完成`（本次 `make web` 产出的 `index-BsLio6BK.js` 里有）。也就是说只跑 `make build`（不跑 `make web`）出的二进制会带上旧的阶段决定区前端。本次取证用的是 `make web` 之后再 `make build` 的二进制。按卡片约束未改该产物，建议在下一次发布前用 `make web && make build` 重新固化。
3. **AC28 的可达禁用态有限**：末段 open 已结算时，底栏「重新结算」只有在「提交中」或「阶段数据没读全」时才禁用（身份永不空、已结算时 `settling` 不成立）。本次用「把 `POST /v1/stages/settle` 响应人为拖慢 3s」抓提交中态取证，另附「有未完成任务」时的禁用 title 一份（同为「为什么不能」句式）。
4. **AC23/AC25 需要并发窗口**：两态都是「弹层打开后服务端状态被另一客户端改掉」，用并行 HTTP 客户端（非同一窗口）构造，属 PRD 描述的造法；未在真机上用两个浏览器窗口复现。
5. **服务与数据都在仓库外**：`/workspace/.probe/t06/`（配置 `cfg/`、数据 `data-1..3`、截图 `shots/`、证据 `evidence*.json`、驱动脚本 `drive*.mjs`）。复跑需重起三台临时服务（端口 18730/18731/18732）。
