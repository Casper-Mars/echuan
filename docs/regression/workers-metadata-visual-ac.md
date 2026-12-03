# 执行节点屏「元数据」列 · 视觉对照证据（v0.2）

- 任务：`t_echuan2_s3_visual`（视觉对照：执行节点屏 5 张关键图逐张校验与偏差登记）
- 分支 / 基线：`task/t_echuan2_s3_visual` / `origin/feature/echuan-2` = **1bece70**（含 #258 后端契约、#259 控制台卡）
- 任务 PR：**#260** https://github.com/Casper-Mars/echuan/pull/260 （base `feature/echuan-2`）
- 本文件的提交：首个版本 **b554fd0**；本版（v0.2）是评审返修的新增 commit，哈希见 PR #260 的最新一次推送（不 amend、不 force push）
- 视觉口径唯一来源：`design_ref = 7fab71a5da3814105ffeef0059962873afd328c5`（= PR #256 / issue #249；refs 内容提交 `adad90a`「docs(design): 执行节点列表新增元数据列，重出 workers 30 张 refs」，`adad90a..HEAD` 内 `design/refs` 无改动，即本次对照的就是这一版 refs 的 30 张 `workers__*.png`）
- 判定依据文档：`design/screens/workers.md`「元数据列」§1–§8 + 状态矩阵；`design/README.md`（契约同步记录）
- 本卡**不改实现**：`web/`、`internal/`、`kit/`、`design/` 零改动；仓库内只新增本文件，截图 / 造数脚本 / 故障注入反代全部在仓库外 `/workspace/.verify/echuan2-s3-visual/`
- 口径：业主 2026-12-03 指令把对照由 30 张收窄到 **5 张关键图**（见 §8）
- 评审返修：v0.1 收到 1 major + 8 minor，逐条处理见 §11

## 1. 判定结论

### 1.1 判定规则（先定规则，逐行只按它结案）

1. **本期偏差**：该图的**元数据列**出现任一项与 `design/screens/workers.md` §1–§8 不一致的呈现——位置（第 5 列）、排序（host→os→agent_version→字典序）、行数上限 6、末行 `+N`、键 ≤16 / 值 ≤24 码点截断、空值单个 `—`、列宽（desktop 280 / tablet 220）、顶端对齐、窄屏字段名独占一行。任一项不符即计本期偏差（元数据列判定＝不一致）。
2. **豁免**：元数据列判定＝一致，但**元数据列所在块**的呈现结构与本卡豁免清单（§5）里的 ①/③ 有出入——① 错误态整表被 Alert 替换（元数据列无从呈现）、③ 过期行元数据旁多一句「心跳过期」。一图最多计 1 张豁免。
3. **PASS**：元数据列判定＝一致，且 ① / ③ 都没命中。
4. **只作注记、不参与计数**——两类：
   - §6「既有差异」的 8 条（壳层面包屑、侧栏条目、刷新图标、亮色徽标底色、相对心跳时长、页头计数、错误文案前缀 / 副标题、行密度、移动卡片宽度）：既非本期引入，也不落在元数据列规则上；
   - **§5 的 ②（操作列禁用样式）**：作用域是「操作」列——本卡的判定对象是「元数据」列，且参考图在这条上才是偏离契约的一方（`design/screens/workers.md:113`）。若把 ② 也计入，则**任何** default 态图都只能判豁免、元数据列的结论会被一条与它无关的列差异吞掉，所以本文把 ② 固定为注记：§5 表里照旧列出编号与出处（承认它是既有偏差、不算不通过），但不进入 §1.2 的三数。
5. 一行一图、一图一号，故 **PASS + 豁免 + 本期偏差 = 对照图数 = 5**，任意第三人按 §2 的「元数据列判定」与「整图结论」两列可直接加出下面三个数。

### 1.2 计数

| 计数 | 值 | 由 §2 哪几行加出 |
|---|---|---|
| 对照图数 | **5** | 图 1–5 |
| 元数据列判定＝一致 | **5** | 图 1、2、3、4、5 |
| 元数据列判定＝不一致（＝**本期引入偏差**） | **0** | — |
| 整图结论 PASS | **3** | 图 1、2、3 |
| 整图结论 豁免 | **2** | 图 4（③）、图 5（①） |
| **本期引入偏差（两个轴都是 0）** | **0** | — |

5 = 3 + 2 + 0；无「未比对」项。两个轴独立：**元数据列判定 5 一致 / 0 不一致 → 本期引入偏差 = 0**；整图口径的 2 张豁免（①③）都落在 §5 的既有豁免清单内，且 §5 每条都给了出处（③ 的出处见 §5：任务卡豁免清单给定，但与 `screens/workers.md:75` 正文有出入，需设计侧补登记）。§5 的 ②（操作列禁用样式）按 §1.1 规则 4 只作注记、不进三数，命中图 1/2/3。

## 2. 逐张对照

图名 = `design/refs/` 下的参考图名；实现图与其同名同尺寸。

| # | 图名 | 视口 | 主题 | 状态 | 元数据列判定 | 整图结论 | 偏差说明（哪张图 / 哪个元素 / 差在哪） | 既有差异与豁免命中 |
|---|---|---|---|---|---|---|---|---|
| 1 | `workers__desktop__light__default.png` | 1440×900 | light | default | 一致（位置 / 4·5·`—`·6 行+`+2` / 排序 / 无截断 / 列宽 280 / 顶端对齐 全对） | **PASS** | 元数据列找不到可写差异。图上的差异只有 §6 注记项：壳层面包屑、侧栏无「看板」、刷新带图标、第 4 行 `30s 前`（参考图 `4m 12s 前`，见 §6.5）、页头 `3 个忙碌`（参考图 `2 个忙碌`，见 §6.6）、行密度（§6.8） | 注记 **②**（操作列：`w_77b0e4` 行「禁用 + 行内原因」，见 §5 ②，按 §1.1 规则 4 不计数）+ §6.1–§6.8 |
| 2 | `workers__tablet__dark__default.png` | 1024×768 | dark | default | 一致（列宽收窄到 220 后 15 对键值逐对 `scrollWidth == clientWidth`） | **PASS** | 同上（§6 注记同图 1，本图是暗色、不涉 §6.4 亮色徽标底）；元数据列无差异 | 注记 **②**（同上，仅操作列，不计数）+ §6 注记同图 1 |
| 3 | `workers__mobile__light__default.png` | 390×844 | light | default | 一致（「元数据」字段名独占一行、键值块占满卡片内容宽 316、6 行+`+2`、无截断） | **PASS** | 同上；移动卡片宽度 316 与规格 §6 记的 314 量级的关系见 §6.9 | 注记 **②**（同上，仅操作列，不计数）+ §6 注记 + §6.9 |
| 4 | `workers__desktop__dark__stale.png` | 1440×900 | dark | stale | 一致（过期行元数据仍 6 行 + `+2`，未因过期改呈现） | **豁免 ③** | 过期行（`w_2fe8c0`）红徽标 `4m 12s 前` + 整行淡底 + 元数据 6 行+`+2`，与参考图一致；**唯一差异**：实现多一行红字「心跳过期」（参考图只有红徽标） | 豁免 **③**（§5 有出处与「需设计侧登记」的说明） |
| 5 | `workers__desktop__light__error.png` | 1440×900 | light | error | 一致（参考图那张表格里的元数据列内容同样是 4·5·`—`·6+`+2`，本次实现未走到该渲染分支，故按「无反向证据」判一致，差异计入下方豁免 ①） | **豁免 ①** | 参考图是「错误条 + 保留表格」，实现是**整块 Alert 替换表格**（`tablePresent=false`）；另有两处形态差：Alert 自带标题前缀「加载失败：」+ 填充底（参考图为描边条）；**页头副标题也不同**——实现写「数据加载失败」，参考图写「2 个忙碌 · 1 个空闲」（对照 §6.7） | 豁免 **①**（§5） |

## 3. 三视口实测（同一帧里用 `getBoundingClientRect` 取值）

| 视口 | 文档 `scrollWidth` / `innerWidth` | 表格内容宽 | 六列宽 | 元数据列宽 | 键值对省略数 | 元数据行数 |
|---|---|---|---|---|---|---|
| desktop 1440×900 | 1440 / 1440（**无横向溢出**） | 1118 | 134 · 89 · 369 · 112 · **280** · 134 | 280 | 0 / 15 | 4 · 5 · 0 · 6（+`+2`） |
| tablet 1024×768 | 1024 / 1024（**无横向溢出**） | 878 | 105 · 70 · 290 · 88 · **220** · 105 | 220 | 0 / 15 | 4 · 5 · 0 · 6（+`+2`） |
| mobile 390×844 | 390 / 390（**无横向溢出**） | 卡片 366 / 卡片内容 316 | 表头列在 <768 被 CSS 隐藏（`thead th` 实测宽 0） | 316 | 0 / 15 | 4 · 5 · 0 · 6（+`+2`） |

- 列宽与规格 §5 的实测值逐列相同（desktop 1118 → 134/89/369/112/280/134；tablet 878 → 105/70/290/88/220/105）。
- 顶端对齐：`vertical-align: top`；行高实测 desktop 95 / 115 / 71 / 135 px。
- 元数据字号 `12px` / 行高 `18px`（`--text-caption-size` × 1.5），字体栈 `IBM Plex Mono, ui-monospace, SFMono-Regular, monospace`。
- 移动档 §6 专项：`td[data-label="元数据"]` 的 `flex-direction: column`、`::before` 内容为 `"元数据"`、键值块宽 = 卡片内容宽 316（占满、无 72px 左列缩进）。
- 过期态：第 4 行 `data-warn=true`、行底色 amber 12% 透明；心跳徽标红 + 「心跳过期」；页头 `2 个忙碌 · 1 个空闲 · 1 个心跳过期`（与参考图 stale 逐字一致）。

## 4. 出图条件（第三人可照此复现）

### 4.1 构建与服务

```bash
# 项目容器 dsh-echuan-dev（go1.26.11 / make 4.4.1 / curl / jq / sqlite3），在 worktree 内
docker exec -e GOCACHE=/workspace/.agent-cache/go -e GOMODCACHE=/workspace/.agent-cache/gomod \
  -w /workspace/.worktrees/echuan-t_echuan2_s3_visual dsh-echuan-dev bash -c 'make build'
# 服务（数据目录在仓库外；页面地址按容器网络写，不能用 127.0.0.1）
docker exec -d -e ECHUAN_LISTEN=0.0.0.0:8799 \
  -e ECHUAN_DATA_DIR=/workspace/.verify/echuan2-s3-visual/data \
  -w /workspace/.worktrees/echuan-t_echuan2_s3_visual dsh-echuan-dev ./echuan
curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8799/healthz   # 在容器内 → 200 才算起好
```

- 未改任何配置项：`worker_ttl` = 默认 **45s**、`heartbeat_interval` = 15s（过期判定口径不动）。
- 数据库：`$ECHUAN_DATA_DIR/state.db`（SQLite，schema v4）。

### 4.2 造数形态（还原参考图构型）

| worker_id | 状态 | 当前任务 | 元数据（真实心跳上报的原文） |
|---|---|---|---|
| `w_d6f2a1` | 忙碌 | `t_01M7TKBXJ4KAMEWN07J6YQX4` | 4 键：`host: build-01` / `os: linux 6.1` / `agent_version: 0.6.0` / `region: cn-hangzhou` |
| `w_a91c33` | 忙碌 | `t_01M7TKBXJ4KAMEWN07J6YQX5` | 5 键：`host: build-02` / `os: darwin 14.5` / `agent_version: 0.6.0` / `cores: 8` / `model: qwen-max` |
| `w_77b0e4` | 空闲 | `—` | `{}` → 渲染单个 `—` |
| `w_2fe8c0` | 忙碌 | `t_01M7TKBXJ4KAMEWN07J6YQX6` | 8 键：`host: race-box` / `os: linux 6.1` / `agent_version: 0.5.3` / `cores: 16` / `gpu: true` / `pid: 9182` / `region: cn-shanghai` / `zone: cn-shanghai-b` → 6 行 + `+2` |

- 元数据一律经**真实心跳接口** `POST /v1/workers/heartbeat`（`{"worker_id","kinds":["dev"],"metadata":{…}}` → 204）写入，不走 mock；排序 / 截断 / `+2` 都由前端 `web/src/features/workers/metadata.ts` 在服务端原文上真算。
- 当前任务用真实接口建（`POST /v1/products` → `POST /v1/projects` → 3×`POST /v1/tasks`），再**停服 → sqlite 改库 → 起服**做三件事（服务运行中外部改库的 WAL 可见性不稳定，故不在跑着的时候改）：
  1. 3 张任务的 `task_id` 改成参考图的 `t_01M7TK…QX4/5/6`、`status=3`(in_progress) + 远期 `lease_until`（避免维护扫描回收占位）；
  2. `workers` 三行 `state=2`(busy) 并绑定 `current_task_id`，空闲行清空占位；
  3. `workers.last_seen` 写成`出图时刻 − 3s / 8s / 21s`（第 4 行按态：default = −30s，stale = −252s）。

### 4.3 取图与测量（一条命令一步到位）

仓库外脚本（不入库）：

| 文件 | 作用 |
|---|---|
| `/workspace/.verify/echuan2-s3-visual/ops.sh` | `init`（建产品/项目/3 任务 + 4 次真实心跳）、`prep default\|stale`（停服状态下改库 + 写 `last_seen`）、`show`（打印 `/v1/workers` 摘要） |
| `/workspace/.verify/echuan2-s3-visual/capture.mjs` | 连 CDP → 设视口 → 落主题 → 重载 → 等首屏 → 截图 → 在同一帧量列宽 / 省略 / 溢出 / 移动档键值块宽，打印 JSON 并写同名 `.json` 旁注 |
| `/workspace/.verify/echuan2-s3-visual/capture-one.sh` | 串起上面两步 + 起服 + 等健康：`bash capture-one.sh <default\|stale> <宽> <高> <dark\|light> <输出 png> [tag]` |
| `/workspace/.verify/echuan2-s3-visual/faultproxy/main.go` | **仅 error 态**用：`GET /v1/workers` 返回 503 + `{"message":"执行节点加载失败：连接超时"}`，其余请求透传到真服务 8799 |

取图所用的浏览器与参数（写死在 `capture.mjs` 里，可 `--cdp` 覆盖）：

```
CDP:      ws://browserless:3000/?token=test-token&--no-proxy-server
          （自动回退 ws://host.docker.internal:3000/?token=test-token&--no-proxy-server）
实现:     puppeteer-core 23.11（从 /workspace/.agent-env/browser-tools 解析）
视口:     desktop 1440×900 / tablet 1024×768 / mobile 390×844（isMobile+hasTouch）
缩放:     deviceScaleFactor = 1（截图尺寸 = 视口尺寸）
主题:     localStorage['echuan-theme'] = 'dark' | 'light'，随后**整页重载**才生效
          （index.html 首屏脚本据此写 <html data-theme>；只改 query，hash 路由段不能动）
等待:     等 table tbody tr / .wk-card--skeleton / .ui-alert 出现即取图
```

完整调用示例（5 张原样）：

```bash
cd /workspace/.verify/echuan2-s3-visual
bash capture-one.sh default 1440 900 light shots/workers__desktop__light__default.png d1
bash capture-one.sh default 1024 768 dark  shots/workers__tablet__dark__default.png  t1
bash capture-one.sh default  390 844 light shots/workers__mobile__light__default.png  m1
bash capture-one.sh stale   1440 900 dark  shots/workers__desktop__dark__stale.png   st1

# error：真服务与真数据全程在 :8799 正常跑，只让 GET /v1/workers 经反代失败，再从 :8798 取图。
# 该态不渲染表格，所以数据窗口内容不影响成像（页头 + Alert 才是被对照的对象）。
docker exec -d -e GOCACHE=/workspace/.agent-cache/go -e GOMODCACHE=/workspace/.agent-cache/gomod \
  -w /workspace/.verify/echuan2-s3-visual/faultproxy dsh-echuan-dev bash -c 'go run main.go'   # :8798
curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8798/v1/workers    # 期望 503
node capture.mjs --url 'http://dsh-echuan-dev:8798/?v=er1#/workers' --w 1440 --h 900 --theme light \
  --out shots/workers__desktop__light__error.png
```

### 4.4 本次交付的 5 张实现图与对账指纹（仓库外，不入库）

目录：`/workspace/.verify/echuan2-s3-visual/shots/`（`ls shots/*.png | wc -l` → `5`）。

| 实现图 | 尺寸 | sha256 |
|---|---|---|
| `workers__desktop__light__default.png` | 1440×900 | `4276139b6387e97f99724c130e62606fc0cda211f488cf96cbffeb6d35e42a9e` |
| `workers__tablet__dark__default.png` | 1024×768 | `dfcd59c5ca61bf18bb09314e571ee764102093253bd8bcdca8aa7d07fc09e933` |
| `workers__mobile__light__default.png` | 390×844 | `5a3f3a021736f5aad3f3022fadb1b8b4134379b519e4c6daf8efdcbc7f83df85` |
| `workers__desktop__dark__stale.png` | 1440×900 | `a17be2d5b809e30ee4d1d547a6e88ed68814cfc3fdf1520af02174345cd0812b` |
| `workers__desktop__light__error.png` | 1440×900 | `9564fe3bcfa747f79d57d6fac414965baf40e612ebf6825787b810424c47a6f1` |

- 绝对路径前缀：`/workspace/.verify/echuan2-s3-visual/shots/`。
- sha256 只对应**本次交付的这 5 个文件**。用 §4.3 重跑时结构、列宽、行数、省略数会完全一致，但心跳列是相对时长文案，重跑时刻若与造数时刻差 1s，图上读数会从 `3s 前` 变成 `4s 前`，PNG 字节随之不同——对账请以「尺寸 + §3 的测量值 + §2 的元数据列内容」为准。
- 已实测重跑一致性（`shots-recheck/`）：desktop light default 重跑得 `tableContentW=1118`、六列 `134.2/89.4/368.9/111.8/279.5/134.2`、`metaLines=4,5,0,6`、`pairs=15 clippedPairs=0`，与交付图逐项相同（心跳读数 `4s/9s/22s/31s`，即 §4.4 末尾说的 ±1s 现象）；mobile 重跑得 `cardW=366 / metaCellW=316 / blockW=316 / flexDirection=column / ::before="元数据"`，同样与交付图一致且心跳读数正好 `3s/8s/21s/30s`；error 经 :8798 反代重跑得 `tablePresent=false`、`subtitle="数据加载失败"`、`alertText="加载失败：执行节点加载失败：连接超时（GET /v1/workers）重试"`，与交付图一致。

## 5. 既有偏差豁免清单（本卡豁免清单给定，逐条给出处）

| # | 内容 | 出处 / 说明 | 作用域 | 本次命中 | 进 §1.2 三数 |
|---|---|---|---|---|---|
| ① | 错误态参考图是「错误条 + 保留表格」，实现是整块 Alert 替换表格 | 该偏差已登记在 `design/screens/workers.md:77`（正文自己写了「与当前实现有偏差…已登记在 `design/README.md` 的契约同步记录里，不在本卡修」） | 元数据列所在块（整表） | 图 5 | 是（计豁免） |
| ② | mock 里无当前任务的按钮是可点样式，实现是禁用 + 行内原因（`当前没有任务`） | 契约正面要求见 `design/screens/workers.md:113`：「反查失败…或节点本来没有当前任务时，按钮**禁用 + 行内可见原因**」——即**参考图 / mock 才是偏离契约的一方**，实现按契约做 | 操作列（本列不受本卡判定） | 图 1 / 2 / 3（仅 `w_77b0e4` 行的操作列） | 否（按 §1.1 规则 4 只作注记） |
| ③ | mock 的过期行只有红徽标，实现另有「心跳过期」文案 | 两句依据：a) **任务卡豁免清单**已把这条声明为既有偏差（不算不通过）；b) 它与 `design/screens/workers.md:75` 正文有出入（正文写「行不变，只有心跳列换红色徽标 + 整行淡底」，未提文案），且 `design/README.md` 的契约同步记录里**没有**这一条（只有 ①）——**需设计侧补登记**，本卡不改 `design/` | 元数据列所在块（表格行） | 图 4 | 是（计豁免） |

> 覆盖口径（不是偏差豁免，放在 §7）：mobile `stale` 卡片在首屏折叠下方、以 desktop/tablet 图为对照，这条属「取哪张图」的覆盖规则。

## 6. 既有差异（非本期、非元数据列规则，逐条写清原因与归属）

1. **壳层顶栏面包屑**：参考图固定 `产品 / echuan / echuan-1`，实现 `#/workers` 显示段名「执行节点」（`web/src/features/shell/AppFrame.tsx` 的 `crumbsOf`：非 `/projects/*` 路由只给段名）。既有壳层口径，全屏通用。
2. **侧栏 / 移动 TabBar 条目**：参考图侧栏有「看板」、移动 TabBar 是「看板·收件箱·产品·更多」；实现按 issue #102 §7.6 D5 把「看板」从一级导航移除（收件箱 · 产品 · 执行节点 / 收件箱 · 产品 · 更多）。既有差异。
3. **顶栏刷新样式**：参考图纯文本「刷新」，实现带刷新图标（`ui/Button variant="ghost"` + 图标）。
4. **状态徽标配色（亮色）**：实现亮色下「忙碌 / 空闲」pill 底色比参考图更浅（令牌层既有取值，本轮未动）。
5. **第 4 行相对心跳时长（`30s 前` vs 参考图 `4m 12s 前`）——分两层归因**：
   - (a) **实现侧（既有）**：过期判定只认服务端 `presence`，`presence = last_seen + worker_ttl`，`worker_ttl` 默认 **45s**（`internal/app/v3/worker.go` `presenceAt`）。因此 `4m 12s` 在真实服务里必然 `offline` → 红徽标 + 淡底，与参考图 default 的灰字不符；参考图 stale 对同一行同一数值却判过期、页头也计 `1 个心跳过期`，说明参考图 default 的 `presence` 是 mock 硬编码为 active（两图自相矛盾）。
   - (b) **本次取证取舍**：为保住「default 四行全 active」这个构型，本图第 4 行取 **30s**（仍大于第 3 行的 21s，保证行序与参考图一致）。**实现并没有把 `4m 12s` 显示成 `30s`**——换成 `4m 12s` 的数据，实现会显示 `4m 12s 前` 并判过期（图 4 就是证据）。
6. **页头计数**：参考图 default `2 个忙碌 · 1 个空闲`，但同图表格里有 3 行「忙碌」、且不计过期——参考图自身矛盾；实现按 `state === busy && !stale` 计数（`WorkersPage.tsx` `busyCount`），default 实测 `3 个忙碌 · 1 个空闲`。stale 图则与实现逐字一致（`2 个忙碌 · 1 个空闲 · 1 个心跳过期`）。
7. **错误态的颜色、文案前缀与页头副标题**：实现是填充底 Alert + 自带标题「加载失败：」（全文 `加载失败：执行节点加载失败：连接超时（GET /v1/workers）`），参考图是描边条 + `执行节点加载失败：连接超时（GET /v1/workers）`；副标题实现写「数据加载失败」（`subtitleOf(failed)`），参考图仍写「2 个忙碌 · 1 个空闲」（mock 不因错误态改计数）。随豁免 ① 一起登记。
8. **行密度**：元数据行距两图一致（12px/18px、行间隔 4px），但单元格上下内边距实现比参考图略大——4 行行高实现 `95px`、参考图目测约 78–90px，累计到第 4 行差 ~20px。属既有 `ui/DataTable` 密度；规格未给行高，元数据列规则（行数、排序、截断、`+N`、列宽、顶端对齐）不受影响。
9. **移动卡片宽度 316 的来源（与规格 §6 的 332 / 314 闭合）**：规格 §6 记「卡片内容宽 332、键值块 314」。实现实测：卡片（`tr`）宽 **366**，减去卡片左右内距 2×**25** = 内容宽 **316**，键值块取满该内容宽 → **316**。与 mock 的差（316 vs 332）来自壳层页面水平内距口径不同，键值块 = 卡片内容宽这条规则本身完全成立（316/316）；314 与 316 属同一量级，规则一致、绝对值随卡片宽度联动。

## 7. 覆盖口径（为什么只对照这 5 张）

| 项 | 处理 |
|---|---|
| 本次出图并逐张登记 | 5 张（§2） |
| `empty` / `loading`（6+6 组） | **不出图**：两态没有表格行，也就没有元数据单元格，不涉及本卡的判定对象（`design/screens/workers.md:74`「metadata 只在有行时出现」） |
| `default` / `stale` / `error` 的其余视口与主题组合 | **未出图、未登记**：按业主收窄口径（§8），由这 5 张覆盖「六列表头 + 四格状态 + 两档列宽 + 卡片形态 + 过期态 + 错误态」全部判定维度 |
| mobile `stale` | 覆盖规则：过期卡在 390×844 首屏折叠下方，按口径以 desktop / tablet 的 stale 图对照，**不做滚动后截图** |
| 非 workers 屏 | 不在本卡范围 |

补充（回应「实现图未删」的措辞）：`/workspace/.verify/echuan2-s3-visual/shots/` 里实测就是 **5 张**（`ls shots/*.png | wc -l` → 5）；按收窄口径**只出了这 5 张，其余 25 组未出图、也未登记**。

## 8. 口径变更记录

- 原卡口径：30 张（5 态 × 3 视口 × 2 主题）逐张对照，要求 PASS + 豁免 + 本期偏差 = 30。
- 业主 2026-12-03 指令：收窄到 **5 张关键图**（desktop light default / tablet dark default / mobile light default / desktop dark stale / desktop light error），计数改为 5 = PASS + 豁免 + 本期偏差；`empty`/`loading` 不出图，证据表用一句话交代（§7）。
- 判定要求不变：本期引入偏差 = 0、三视口无横向溢出、移动档字段名独占一行且键值块 314 量级、出图条件可复现、豁免清单不变。

## 9. 未覆盖项与残余风险

- **未覆盖**：`empty` / `loading`（§7：无表格行、不涉元数据列）；`default`/`stale`/`error` 的其余 25 组视口×主题组合（按收窄口径未出图、未登记）；mobile `stale` 不取滚动后截图。本表只对 §2 的 5 张负责。
- **未覆盖**：像素级 diff 与行高逐值比对没做（参考图来自设计 mock，与实现不是同一渲染管线）；改用「列宽 / 行数 / 截断 / 溢出 / 对齐」这些可判定量与 `getBoundingClientRect` 实测值对照。
- **残余风险 1**：参考图 default 第 4 行「4m 12s 仍 active」在真实 `worker_ttl=45s` 下不可复现（§6.5）。把 `worker_ttl` 调到 >5m 能让 default 逐字复现，但那时 stale 图需要更长的心跳差——两图无法同时逐字对齐，属 mock 与真实 presence 的固有落差。
- **残余风险 2**：心跳列是相对时长，造数写库到页面渲染约 1s，读数可能比目标值大 1s（本次 5 张实测：desktop/tablet/mobile default 均 `3s/8s/21s` + 第 4 行 `30s`；stale `3s/8s/21s` + `4m 12s`）。
- **残余风险 3**：error 态经仓库外故障注入反代（:8798）替换 `GET /v1/workers` 的响应，真服务与真数据全程在 :8799 正常跑；若后端将来换错误码 / 文案，本图需重出。

## 10. 自检命令与退出码（本次交付复跑）

| 命令 | 退出码 | 关键输出 |
|---|---|---|
| `make build` | 0 | `built ./echuan (kit-v0.10.0-26-g1bece70 @ 1bece70)` |
| `gofmt -l .` | 0 | 输出 0 行（0 个未格式化文件） |
| `go vet ./...` | 0 | 输出 0 行 |
| `go build ./...` | 0 | 输出 0 行 |
| `go test ./... -count=1` | 0 | 全部包 `ok`（`internal/api` 2.820s / `internal/app/v3` 1.824s / `internal/store/v3` 1.201s / `internal/web` 0.006s …），无 FAIL |
| 三视口 `scrollWidth == innerWidth` | — | 1440/1440、1024/1024、390/390（§3） |
| `ls shots/*.png \| wc -l` | 0 | `5`（§7） |

## 11. 本版（v0.2）评审返修清单

| 评审意见 | 处理 |
|---|---|
| **major**：计数口径与逐行数据不自洽（5 张全命中豁免却只算 2 张豁免） | §1.1 先给 5 条判定规则，§1.2 给「两个轴」的计数表并注明每一数由哪几行加出；§2 拆成 `元数据列判定` 与 `整图结论` 两列，另设「既有差异与豁免命中」列 → 5 = 3(PASS) + 2(豁免) + 0(偏差)，且元数据列判定 5 一致 / 0 不一致 |
| minor 1：图 5 漏「副标题变数据加载失败」 | §2 图 5 偏差说明 + §6.7 补上 |
| minor 2：豁免 ③ 归因口径 | §5 ③ 改为 a) 任务卡豁免清单给定 + b) 与 `screens/workers.md:75` 有出入、`design/README.md` 无此条、需设计侧补登记；不再挂在「mock 与实现的差异」名下 |
| minor 3：豁免 ② 补出处 | §5 ② 补 `design/screens/workers.md:113`（参考图/mock 才是偏离契约的一方） |
| minor 4：「实现图未删」措辞与目录不符 | §7 改为「只出 5 张，其余 25 组未出图、未登记」，并附 `wc -l` 实测 |
| minor 5：出图条件缺取图步骤 | §4.3 新增 `capture.mjs` / `capture-one.sh`（含 CDP 地址、视口、`deviceScaleFactor=1`、theme 键、等待条件与完整调用），§4.4 补 5 张 PNG 的 sha256 与重跑一致性实测 |
| minor 6：316 与 §6 的 332/314 未闭合 | §6.9 写明来源：卡 366 − 2×25 内距 = 内容 316 = 键值块 316，与 mock 的差来自壳层内距口径 |
| minor 7：30s 归因 | §6.5 拆两层：(a) 实现只认服务端 presence（既有）+ (b) 本卡为保住 default 四行全 active 取 30s（取证取舍），并点明实现并非把 `4m 12s` 显示成 `30s` |
| minor 8：补 design_ref 与参考图 commit | 文首补 `design_ref=7fab71a`、PR #256 / issue #249、refs 内容提交 `adad90a` 且 `adad90a..HEAD` 内 `design/refs` 无改动 |
| minor 9：§5 把 mobile stale 覆盖规则列成豁免 ④ | §5 只留 ①②③，覆盖口径移到 §7（并注明「不是偏差豁免」） |
| 另：缺交付 commit / PR 链接、缺带退出码自检表 | 文首补 PR #260 与 commit；§10 补「命令 / 退出码」表（同 `docs/regression/issue-228-ac.md` 的先例） |
