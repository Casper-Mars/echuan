# 执行节点屏「元数据」列 · 视觉对照证据（v0.1）

> 卡：`t_echuan2_s3_visual`（视觉对照）。基线 `origin/feature/echuan-2` @ `1bece70`（含 #258 契约、#259 控制台卡）。
> 本卡**只出证据、不改实现**：`web/`、`internal/`、`kit/`、`design/` 全部零改动。
> 口径：业主 2026-12-03 指令把对照收窄到 **5 张关键图**（原 30 张口径作废，见文末「口径变更」）。

## 1. 判定结论

| 计数 | 值 |
|---|---|
| 对照图总数 | **5** |
| PASS | **3**（desktop light default / tablet dark default / mobile light default：元数据列规则全项一致） |
| 豁免（既有偏差，见 §5） | **2**（desktop dark stale 命中 ③；desktop light error 命中 ①） |
| **本期引入偏差** | **0** |

5 = 3 + 2 + 0，无「未比对」项。判定只看两件事：**元数据列的呈现规则**（`design/screens/workers.md`「元数据列」§1–§8）与**本期引入的结构变化**；相对时间戳、壳层差异等非元数据差异按 §6 归为既有差异并逐条写出原因，没有为凑 0 而隐瞒。

## 2. 逐张对照

图名 = `design/refs/` 下的参考图名，实现图与之同名同尺寸（`workers__<viewport>__<theme>__<state>.png`）。

| # | 图名 | 视口 | 主题 | 状态 | 结论 | 偏差说明（哪张图 / 哪个元素 / 差在哪） | 豁免依据 |
|---|---|---|---|---|---|---|---|
| 1 | `workers__desktop__light__default.png` | 1440×900 | light | default | **PASS** | 六列表头、4 行、元数据依次 4 / 5 / `—` / 6 行+`+2`、列宽（元数据 280）、顶端对齐、15 对键值无省略——全部与参考图一致，元数据列找不到可写的差异。参考图第 4 行心跳写 `4m 12s 前`（灰）、本图写 `30s 前`（灰），原因见 §6.5 | 操作列落在既有豁免 **②**（无当前任务的按钮：参考图可点样式 / 实现禁用 + 行内原因），不影响本图元数据列结论 |
| 2 | `workers__tablet__dark__default.png` | 1024×768 | dark | default | **PASS** | 列宽收窄后（元数据 220）15 对键值仍无省略（`scrollWidth == clientWidth` 逐对成立），4 行结构、`—`、`+2` 与参考图一致 | 同上（豁免 ②，仅操作列） |
| 3 | `workers__mobile__light__default.png` | 390×844 | light | default | **PASS** | 卡片式行：「元数据」字段名**独占一行**、键值块**占满卡片内容宽**（实测 316，规格 §6 记 314 量级），首屏 2 张卡片、每卡 4–6 行且无省略，与参考图一致 | 同上（豁免 ②，仅操作列） |
| 4 | `workers__desktop__dark__stale.png` | 1440×900 | dark | stale | **豁免** | 过期行（`w_2fe8c0`）红色心跳徽标 `4m 12s 前` + 整行淡底 + 元数据仍是 6 行 + `+2`，与参考图一致；**唯一差异**：实现多一行红字「心跳过期」（参考图只有红徽标） | 既有豁免 **③**（mock 的过期行只有红徽标，实现另有「心跳过期」文案） |
| 5 | `workers__desktop__light__error.png` | 1440×900 | light | error | **豁免** | 参考图是「错误条 + 保留表格」，实现是**整块 Alert 替换表格**（`tablePresent=false`）；错误文案另有两处小差：Alert 自身前缀「加载失败：」+ 填充底（参考图为描边条） | 既有豁免 **①**（errors 态参考图与实现的差异已在 `design/screens/workers.md` §7 与 `design/README.md` 契约同步记录中登记） |

## 3. 三视口实测（截图同一次渲染里用 `getBoundingClientRect` 取值）

| 视口 | 文档 `scrollWidth` / `innerWidth` | 表格内容宽 | 六列宽 | 元数据列宽 | 键值对省略数 |
|---|---|---|---|---|---|
| desktop 1440×900 | 1440 / 1440（**无横向溢出**） | 1118 | 134 · 89 · 369 · 112 · **280** · 134 | 280 | 0 / 15 |
| tablet 1024×768 | 1024 / 1024（**无横向溢出**） | 878 | 105 · 70 · 290 · 88 · **220** · 105 | 220 | 0 / 15 |
| mobile 390×844 | 390 / 390（**无横向溢出**） | —（卡片 366 / 卡片内容 316） | — | 316 | 0 / 15 |

- 列宽与规格 §5 的实测值逐列相同（desktop 1118 → 134/89/369/112/280/134，tablet 878 → 105/70/290/88/220/105）。
- 行内顶端对齐：`vertical-align: top`（六格同为 top，多行单元格首行同基线）。
- 元数据字号：`12px` / 行高 `18px`（`--text-caption-size` × 1.5），等宽字体栈 `IBM Plex Mono, ui-monospace, …`。
- 移动档 §6 专项：`td[data-label="元数据"]` 的 `flex-direction: column`；字段名到键值块的垂直间距 29px（= 字段名行高 + `gap`）；键值块宽 = 卡片内容宽 316（占满，无左列 72px 缩进）。
- 过期态：第 4 行 `data-warn=true`、行底色 amber 12% 透明；心跳徽标红 + 「心跳过期」；页头 `2 个忙碌 · 1 个空闲 · 1 个心跳过期`。

## 4. 出图条件（第三人可照此复现）

### 4.1 构建与服务

```bash
# 容器 dsh-echuan-dev（go1.26.11 / make 4.4.1 / curl / jq / sqlite3），worktree 内
docker exec -e GOCACHE=/workspace/.agent-cache/go -e GOMODCACHE=/workspace/.agent-cache/gomod \
  -w <worktree> dsh-echuan-dev bash -c 'make build'          # 前端 go:embed 产物 internal/web/dist 已随基线提交，无需 make web
# 服务：数据目录放仓库外，监听 0.0.0.0:8799
docker exec -e ECHUAN_LISTEN=0.0.0.0:8799 \
  -e ECHUAN_DATA_DIR=/workspace/.verify/echuan2-s3-visual/data \
  -w <worktree> dsh-echuan-dev ./echuan
# 页面地址（浏览器容器视角，不能用 127.0.0.1）：http://dsh-echuan-dev:8799/#/workers
```

- 未改任何配置项：`worker_ttl` 保持默认 **45s**、`heartbeat_interval` 15s（过期判定口径不动）。
- 数据库：`$ECHUAN_DATA_DIR/state.db`（SQLite，schema v4）。
- 浏览器：环境自带 browserless（`ws://browserless:3000?token=test-token&--no-proxy-server=true`），`deviceScaleFactor=1`，截图尺寸 = 视口尺寸。

### 4.2 造数形态（还原参考图构型）

| worker_id | 状态 | 当前任务 | 元数据（真实心跳上报的原文） |
|---|---|---|---|
| `w_d6f2a1` | 忙碌 | `t_01M7TKBXJ4KAMEWN07J6YQX4` | 4 键：`host: build-01` / `os: linux 6.1` / `agent_version: 0.6.0` / `region: cn-hangzhou` |
| `w_a91c33` | 忙碌 | `t_01M7TKBXJ4KAMEWN07J6YQX5` | 5 键：`host: build-02` / `os: darwin 14.5` / `agent_version: 0.6.0` / `cores: 8` / `model: qwen-max` |
| `w_77b0e4` | 空闲 | `—` | `{}` → 渲染单个 `—` |
| `w_2fe8c0` | 忙碌 | `t_01M7TKBXJ4KAMEWN07J6YQX6` | 8 键：`host: race-box` / `os: linux 6.1` / `agent_version: 0.5.3` / `cores: 16` / `gpu: true` / `pid: 9182` / `region: cn-shanghai` / `zone: cn-shanghai-b` → 6 行 + `+2` |

- 元数据一律经**真实心跳接口** `POST /v1/workers/heartbeat`（`{"worker_id","kinds":["dev"],"metadata":{…}}`，204）写入，不使用 mock：排序、截断、`+2` 都是服务端原文 → 前端 `metadata.ts` 的真实计算。
- 当前任务用真实接口建（`POST /v1/products` → `POST /v1/projects` → 3×`POST /v1/tasks`），随后**停服 → sqlite 改库 → 起服**完成三件事（服务运行中改库的 WAL 可见性不稳定，故不在跑着的时候改）：
  1. 3 张任务的 `task_id` 改成参考图里的 `t_01M7TK…QX4/5/6`，置 `status=3`(in_progress) + 远期 `lease_until`（避免维护扫描把占位回收）；
  2. `workers` 三行 `state=2`(busy) 并绑定 `current_task_id`，空闲行清空占位；
  3. `workers.last_seen` 写成`出图时刻 − 3s / 8s / 21s`（+ 第 4 行按态：default = −30s，stale = −252s）。
- 为什么第 4 行是 `30s` 而不是参考图的 `4m 12s`：见 §6.5（真实 `presence` 口径下 `4m 12s` 必然 offline，参考图 default 与 stale 两图对同一行同一数值自相矛盾）。
- 造数与数据窗口脚本在仓库外：`/workspace/.verify/echuan2-s3-visual/ops.sh`（`init` / `prep default` / `prep stale` / `show`）。

### 4.3 主题与状态怎么切

| 项 | 做法 |
|---|---|
| 主题 | `localStorage['echuan-theme'] = 'light' \| 'dark'`，随后整页重载（`index.html` 首屏脚本按它落 `<html data-theme>`） |
| default | 上面 4 行数据 + 三行 active、第 4 行 30s（active） |
| stale | 同一批数据，第 4 行 `last_seen = 出图时刻 − 252s` → `presence=offline` → 红徽标 + 淡底 |
| error | 仓库外的故障注入反代 `/workspace/.verify/echuan2-s3-visual/faultproxy/main.go`（`go run main.go`，监听 `0.0.0.0:8798`）：`GET /v1/workers` 返回 `503` + `{"message":"执行节点加载失败：连接超时"}`，其余请求透传到真服务 8799；页面用 `http://dsh-echuan-dev:8798/#/workers`。真服务与真数据全程在 8799 正常跑 |
| 截图 | 每次出图前重写 `last_seen`（停服→改库→起服），出图到渲染相隔约 1s，故图上相对时长可能比目标值大 1s（本批实测 3s / 8s / 21s 与目标一致） |

### 4.4 本次产出的实现图（仓库外，不入库）

```
/workspace/.verify/echuan2-s3-visual/shots/workers__desktop__light__default.png   1440×900
/workspace/.verify/echuan2-s3-visual/shots/workers__tablet__dark__default.png     1024×768
/workspace/.verify/echuan2-s3-visual/shots/workers__mobile__light__default.png     390×844
/workspace/.verify/echuan2-s3-visual/shots/workers__desktop__dark__stale.png      1440×900
/workspace/.verify/echuan2-s3-visual/shots/workers__desktop__light__error.png     1440×900
```

## 5. 既有偏差豁免清单（对照时的判定口径）

| # | 内容 | 本次命中 |
|---|---|---|
| ① | 错误态参考图是「错误条 + 保留表格」，实现是整块 Alert 替换表格 | 图 5 |
| ② | mock 里无当前任务的按钮是可点样式，实现是禁用 + 行内原因（`当前没有任务`） | 图 1 / 2 / 3（`w_77b0e4` 行） |
| ③ | mock 的过期行只有红徽标，实现另有「心跳过期」文案 | 图 4 |
| ④ | 移动档 stale 卡片在首屏折叠下方看不到（以桌面 / 平板图为对照，不用滚动后截图） | 本次未出 mobile stale 图 |

## 6. 既有差异（非本期、非元数据列规则，逐条写清原因）

以下差异都会出现在 5 张实现图上，逐条说明**为什么不算本期偏差**。

1. **壳层顶栏面包屑**：参考图固定写 `产品 / echuan / echuan-1`，实现 `#/workers` 显示段名「执行节点」（`features/shell/AppFrame.tsx` `crumbsOf`：非 `/projects/*` 路由只给段名）。属既有壳层口径，全屏通用，与元数据列无关。
2. **侧栏 / 移动 TabBar 条目**：参考图侧栏有「看板」、移动 TabBar 有「看板·收件箱·产品·更多」；实现按 issue #102 §7.6 D5 把「看板」从一级导航移除（收件箱 · 产品 · 执行节点 / 更多）。既有差异。
3. **顶栏刷新样式**：参考图纯文本「刷新」，实现带刷新图标（`ui/Button variant="ghost"` + 图标）。既有壳层差异。
4. **状态徽标配色（亮色）**：实现亮色主题下「忙碌 / 空闲」pill 底色比参考图更浅（令牌层既有取值，本轮未动）。既有主题差异。
5. **第 4 行相对心跳时长**：参考图 default 写 `4m 12s 前`（灰、未判过期），实现写 `30s 前`（灰）。原因：实现只认服务端 `presence`，而 `presence = last_seen + worker_ttl`，`worker_ttl` 默认 **45s** → `4m 12s` 在真实服务里必然 `offline`（变红徽标 + 淡底），与参考图 default 的灰色不符。参考图 stale 对同一行同一数值却判过期、页头也计 `1 个心跳过期`，说明参考图 default 的 `presence` 是 mock 硬编码为 active。为保住「default 四行全 active」的构型，本图第 4 行取 30s；元数据列三者完全相同。
6. **页头计数**：参考图 default `2 个忙碌 · 1 个空闲`（3 行显示忙碌却只数 2、且不计过期）→ 与它自己的表格矛盾（同图第 4 行显示「忙碌」）；stale 图则是 `2 个忙碌 · 1 个空闲 · 1 个心跳过期`（与实现一致，本次 stale 图逐字相同）。实现按 `state === busy && !stale` 计数（`WorkersPage.tsx` `busyCount`），default 实测 `3 个忙碌 · 1 个空闲`。属同一 mock 硬编码来源，不是本期引入。
7. **错误态文案前缀与底色**：Alert 组件自带标题「加载失败：」（→ `加载失败：执行节点加载失败：连接超时（GET /v1/workers）`）与填充底；参考图是描边条 +`执行节点加载失败：连接超时（GET /v1/workers）`。随豁免 ① 一起登记。
8. **行密度**：同一行内元数据行距两图一致（12px/18px、行间隔 4px），但单元格上下内边距实现比参考图略大（4 行行高实现 95px / 参考图目测约 78–90px），累计到第 4 行差 ~20px。属既有 `ui/DataTable` 密度，规格未给行高，元数据列规则（行数、排序、截断、`+N`、列宽、顶端对齐）不受影响。

## 7. 未出图的两态（empty / loading）

按业主口径二者不出图，依据：`design/screens/workers.md` §7「metadata 只在有行时出现：`empty`（无节点）与 `loading`（骨架）没有表格行，故没有该单元格」。本卡要判定的是元数据列，这两态不含该单元格，**不涉及**元数据列；同时也没出非 workers 屏的图、没做滚动截图补齐。

## 8. 口径变更记录

- 原卡口径：30 张（5 态 × 3 视口 × 2 主题）逐张对照，PASS + 豁免 + 本期偏差 = 30。
- 业主 2026-12-03 指令：收窄到 **5 张关键图**（本文 §2），其余 25 组**按业主口径未逐张登记**（`empty` × 6 与 `loading` × 6 见 §7；`default`/`stale`/`error` 的其余视口与主题组合不在本次对照范围）。实现图未删，保留在仓库外取证目录。
- 判定要求不变：本期引入偏差 = 0、三视口无横向溢出、移动档字段名独占一行且键值块 314 量级、出图条件可复现、豁免四条不变。

## 9. 未覆盖项与残余风险

- **未覆盖**：`empty` / `loading` 两态（见 §7，按口径不出图）；mobile `stale`（豁免 ④，过期卡在折叠下方）；本条只对 5 张图负责，不代表其余 25 组视觉已确认。
- **未覆盖**：像素级 diff 与行高逐值比对未做（参考图是设计 mock 出图，与实现不是同一渲染管线）；本表用「列宽 / 行数 / 截断 / 溢出 / 对齐」这些可判定的量对照。
- **残余风险 1**：参考图 default 的「4m 12s 仍 active」在真实 `worker_ttl=45s` 下不可复现（§6.5）。若将来把 `worker_ttl` 调到 >5m，该图能逐字复现，但那时 stale 图又需要更长的心跳差——两图无法同时逐字对齐，属 mock 与真实 presence 口径的固有落差。
- **残余风险 2**：第 4 行 `last_seen` 是停服改库写入的，出图渲染相隔约 1s，相对时长可能比目标值大 1s；本次 5 张图实测均为 3s / 8s / 21s（+ stale 4m 12s）、desktop 第 4 行 30s，与造数目标一致。
- **残余风险 3**：error 态经仓库外反代注入故障（真服务与真数据在 8799 正常跑），仅替换 `GET /v1/workers` 的响应；若后端将来换错误码 / 文案，本图需重出。
