# @casper-mars/dsh-echuan — 驿传平台接入工具包

这是驿传（echuan）的 dsh（Cordis 4）Agent 接入插件：把平台 HTTP 契约接进 Agent。装进一个 profile 后，Agent 能领 work item、续租、交报告，平台也能按 worker 声明的 `kinds`（平台流程里的**任务类型 name**）把派单投递给它。

## 能力边界（先看这段）

插件**只做三件事**：

1. **定时心跳**：上报 `state`（`busy` = 手里有未交付的 work item，`idle` = 没有）、`kinds`（本 worker 能做的任务类型 name，含两个平台类型）与 metadata，并带上平台下发的 `worker_id`（仅存内存）。
2. **投递派单**：心跳只做注册；任务用 `POST /v1/tasks/claim` 拉取。领到后按 `project_id` + `presetByKind` 找/建会话（sessionId = `<project>--<preset>`，分隔符见 `session.ts` 的 `SESSION_ID_SEPARATOR`——宿主 per-record 存储要求键无 `:`；cwd 取会话数最多的 workspace），再投给该会话的 agent。不做 kind → agent 的分流；需要角色 / 模型隔离就拆 worker。
3. **提供 21 个工具**（11 写 + 10 读；0.14.0 起由宿主在全局层注册全量，任一 preset 的会话都能用；三档子路径 `tools/leader|requester|readonly` 是 preset 内的可选收窄，`exclude` 做全局裁剪，见「按 agent 裁剪工具（exclude）」）：
   - 任务写：`echuan_task_claim`（领卡）、`echuan_task_renew`（续租）、`echuan_task_report`（交交付物，转 `in_review`；审核中可不带租约重交）、`echuan_task_create`（建卡）、`echuan_task_update`（改卡：`pending` / `ready` / `in_review`）、`echuan_task_attach`（挂附件）
   - 项目与产品写：`echuan_project_create`（建项目容器，不建卡）、`echuan_project_close`（关项目）、`echuan_project_reopen`（重开项目）、`echuan_product_create`（建产品）、`echuan_product_update`（改产品）
   - 读：`echuan_inbox`（待办）、`echuan_product_list`（产品列表 / 详情）、`echuan_project_list`（项目列表）、`echuan_project_get`（项目详情）、`echuan_stage_list`（配置两段：任务类型目录 + 阶段序列与白名单）、`echuan_project_stage_list`（阶段行：交接事项与问题清单在阶段上）、`echuan_task_list`（任务列表）、`echuan_task_get`（任务详情）、`echuan_material_get`（资料正文）、`echuan_worker_info`（worker 诊断，零 HTTP）

`echuan_worker_info` 只读进程内状态（心跳开关、声明的任务类型 name、打码的 `worker_id`、派单目标 agent、inflight 工作项与租约），**不发任何 HTTP 请求、不写盘、不改状态**；`ctx.agents` 缺失时只降级展示。

**写工具契约（v3）**：

| 工具 | 端点 | 关键入参 | 返回 / 下一步 |
|---|---|---|---|
| `echuan_task_claim` | `POST /v1/tasks/claim` | `kind`（任务类型 name，必填；trim 后 ≤32 字符；平台类型会被平台 204 拒绝，见下） | 领到卡回 `task_id` / `lease_id` / 租约到期 / 归属项目 / 输入物料；平台 204 = 当前无活（`no_work`，不当错误重试）。`worker.poll.enable=true` 时本地拒绝（领卡由心跳负责）；worker 尚未注册时本地拒绝（`conflict`） |
| `echuan_task_renew` | `POST /v1/tasks/lease` | `task_id`、`lease_id` | 新 `lease_id` 与 `lease_until`；之后一律用新租约交报告 |
| `echuan_task_report` | `POST /v1/tasks/report`（缺 `material_id` 时先 `POST /v1/materials` 建物料） | `task_id`，`lease_id`（**可选**：在跑（`in_progress`）的卡必填；不带时先 `GET /v1/tasks` 判状态，只有任务 `in_review` 才按重交发出，其它状态本地拒、不再发报告请求），以及 `material_id` 或 `summary_md`（二选一）；可选 `material_title`、`brief_md`（≤600 字决策简报）、`brief_title` | 任务转 `in_review`；审核中不带租约重交时状态仍是 `in_review`、只追加一版输出（请求体里没有 `lease_id` 键）、不消耗 `attempt`；`brief_md` 落成 kind=context 物料并挂 `output`，简报失败不回滚交付、只回 `brief_error` |
| `echuan_task_create` | `POST /v1/tasks` | `project_id`、`kind`（业务类型 name）、`title`（均必填），可选 `task_id`、`parent_task_id`、`description_md`、`context_md`、`priority`、`max_attempts`、`depends_on`（`task_id` 数组） | 新任务，落在项目当前 open 阶段；kind 不在该阶段白名单 → 平台 409 `kind_not_in_stage`。**`orchestrate` / `settle` 本地直接拒**（`platform_kind`，零请求）：那是平台类型，只由平台在阶段转移时创建 |
| `echuan_task_update` | `PATCH /v1/tasks?id=` | `id`、`title`（必填），可选 `description_md`、`context_md`、`priority` | 更新后的卡；`pending` / `ready` / `in_review` 可改，`in_progress` 与终态（`done` / `failed` / `cancelled`）409 |
| `echuan_task_attach` | `POST /v1/tasks/attach` | `material_id`、`role`（只接受 `input` / `output`），`project_id` 与 `task_id` 二选一，可选 `sort_no` | 附件记录 |
| `echuan_project_create` | `POST /v1/projects` | `product_id`、`name`（必填），可选 `context_md` | 项目容器；**不会建任何卡** |
| `echuan_project_close` | `POST /v1/projects/close?id=` | `id`，可选 `force`（`true` 会取消未完成任务） | 关闭确认 |
| `echuan_project_reopen` | `POST /v1/projects/reopen?id=` | `id` | 重开确认；已取消的任务不会复活 |
| `echuan_product_create` | `POST /v1/products` | `product_id`、`name`、`git_url`（均必填），可选 `description`、`license` | 产品 |
| `echuan_product_update` | `PATCH /v1/products?id=` | `id`（走 query）与可选 `name` / `git_url` / `description` / `license`（共 5 个参数；**省略即保留**——只发调用方真的传了的键） | 更新后的产品（回包缺 `product_id` 时本地报错，无法核对改的是哪个产品）；`product_id` 不可改（平台 400 `is immutable`），故不开放该参数；**错误一律交平台**：空 `id` 不在本地拦，请求照发、由平台 400 `id is required` 判定 |

**任务类型 name（`kind`）的词汇属于平台**：kit 只校验形态（非空、trim 后 ≤32 字符），不维护枚举；名字写错照发请求，平台 400（含「可用类型: …」清单）原样透出。有两处本地知识是**故意的**：`orchestrate` / `settle`（含中文 `编排` / `结算` 与 `"5"` / `"6"`）在 `echuan_task_create` 里本地拒绝——它们不是「拼错的业务类型」，而是平台类型，平台也会 400 `platform_kind`。

**流程配置是两段回包**（方案 §6.2）：`echuan_stage_list` 一次给两段——**任务类型目录**（`kinds[]`，带 `platform` 标记）与**阶段序列**（`stages[]`，每条给白名单 name）。建任务只能填第一段里 `platform: false` 的 name，且必须在当前 open 阶段的白名单里。**0.9.0 起对不兼容平台显式报错**：`/v1/flow` 的 `scheme < 3`（含老平台没有 `scheme` 字段）或缺 `kinds[]` / `stages[]` 段时，`echuan_stage_list` 直接抛 `incompatible_platform`（消息里写清缺什么与下一步），**不会**再把阶段名当任务类型名渲染（方案 §10.2 R2）。**scheme 3 与 4 的回包形状一致**（4 只多了任务类型级 `skipReview` 配置项），判定按形状走：`scheme ≥ 3` 且两段形状校验全过就放行；平台 scheme 更高时照放行，但回显里带一句「高于本 kit 验证过的版本」的提示。

`echuan_task_claim` 的 `worker_id` **不在工具参数里**：它只来自心跳循环的内存（平台契约必填）。`worker.poll.enable=false` 或首轮心跳尚未成功时，领卡会在本地拒绝、零请求。

**典型调用顺序**：`echuan_product_create`（建产品）→ `echuan_project_create`（建项目容器）→ `echuan_task_create` 建卡（或由 `breakdown` 卡的报告生成）→ worker 领卡（心跳派单或 `echuan_task_claim`）→ `echuan_task_report` 交付 → 人工审 → `echuan_project_close`。

**交付物形态由任务的 `kind`（任务类型 name）决定**：所有卡都用 `echuan_task_report` 交付，`summary_md` 就是交付正文（物料类别取平台给这张卡裁定的 `material_kind`）：

| 卡 kind | `summary_md` 写什么 |
|---|---|
| `requirement` / `design` | 需求 / 方案正文（Markdown） |
| `breakdown` | 计划 JSON：`{"items":[{"seq_no":1,"title":"…","body_md":"…","priority":0,"depends_on":[1]}]}`。注意：**0.9.0 起不再按计划自动派生 dev 任务**——下一阶段的任务由编排 agent 在阶段进入时建 |
| `dev` | 代码交付的四段式报告正文 |
| `orchestrate`（编排） | **说明**：建了 / 调整了哪些任务、每条为什么、还差什么（协议见技能正文 §3） |
| `settle`（结算） | 结算 JSON：`{"handoff_md":"…","issues":[{"stage":"<阶段 key/label/序号>","detail":"…"}]}`；平台解析后写进阶段行（技能正文 §4） |

任务类型与阶段以平台配置为准（`echuan_stage_list` 查当前两段）；kit 不维护类型词汇，平台加类型 / 加阶段不需要升级包。

只读工具（都只发 `GET`，不缓存、不落盘）：

| 工具 | 端点 | 入参 | 返回 |
|---|---|---|---|
| `echuan_inbox` | `GET /v1/inbox` | 无 | 待领取 + 待审核的任务 |
| `echuan_product_list` | `GET /v1/products` | 可选 `id`（带 id 即详情）、`after_id`、`limit` | 产品清单或单个产品 |
| `echuan_project_list` | `GET /v1/projects` | 可选 `product_id`、`status`（只认 `open` / `closed`）、`after_id`、`limit` | 项目清单（按新建倒序，最新在前） |
| `echuan_project_get` | `GET /v1/projects?id=` | `id`（必填） | 项目详情 |
| `echuan_stage_list` | `GET /v1/flow` | 无 | 配置**两段**：① 任务类型（id / name / label / 素材类型，平台类型标「平台类型（不能手工建）」）② 阶段序列（`#id name｜白名单｜最后阶段`）。`scheme < 3` 或缺段 → `incompatible_platform` 报错，不静默降级；平台 scheme 高于 kit 验证过的版本（当前 4）时按形状放行并带提示；平台不可达或非 2xx 也直接报错，不回落成空清单 |
| `echuan_project_stage_list` | `GET /v1/stages` | `project_id` 或 `id`（二选一，必填一个） | 阶段行：编号 / 序号 / 显示名 / 三重状态 / 白名单 / 未完成与已完成业务任务数 / **结算结果**（`handoff_md` 交接事项、`issues` 问题清单、`settled_at`）/ 结算是否在跑 |
| `echuan_task_list` | `GET /v1/tasks` | 可选 `project_id`、`kind`（业务类型 name）、`status`、`limit` | 任务清单（每条带所属阶段，平台类型带徽标） |
| `echuan_task_get` | `GET /v1/tasks?id=` | `id`（必填） | 任务详情 |
| `echuan_material_get` | `GET /v1/materials?id=` | `id`（必填） | 资料正文 |
| `echuan_worker_info` | 无（零 HTTP） | 无 | 进程内 worker 诊断 |

21 个工具对应 24 条 HTTP operation（登记在 `src/client.ts` 的 `TOOL_OPERATIONS`，`echuan_worker_info` 零 HTTP）：项目 / 任务各由一个 `GET` 同时承担列表与按 id 取详情；阶段行也由 `GET /v1/stages` 一个端点承担「按项目列」与「按 id 取」。

写工具在本地先校验：必填字段为空或全空白、`echuan_task_attach` 的 `role` 不是 `input` / `output`、类型 name 超过 32 字符，都直接报 `invalid_argument`、**不发请求**；`echuan_task_report` 不带 `lease_id` 时先查任务状态，目标不是 `in_review` 也在本地拒（message 写明「在跑的卡必须带 `lease_id` 交付」）、不交报告；`echuan_task_create` 传平台类型报 `platform_kind`（同样零请求）；平台错误（400 / 404 / 409 / 413）原样透出 code 与 message，`details` 的 `field` / `reason` 会附加到错误文本（如 `（title: is required）`），不自动重试。

`exclude` 只影响**本进程注册哪些工具**：不改工具定义、参数或平台 HTTP 契约，不影响心跳与派单，也**不裁技能**；不写 `exclude` 时宿主在全局层注册全量 21 个（任一 preset 都看得到）；挂了三档子路径的 preset 只在**自己的作用域**里收窄到该档名单（`tools/leader` 21 个、`tools/requester` 17 个、`tools/readonly` 10 个只读）。

**不提供**：验收、返工、取消、改状态——所有审批类动作一律没有。**不代交报告**：交付必须由 agent 自己调 `echuan_task_report`。**不缓存、不落盘**：`worker_id` 只在内存，进程重启后重新注册（会拿到新的 `w_` id）；工具本身不写本地磁盘（物料与简报都只落在平台侧）。

## 编排 agent：部署前提（0.9.0 起）

平台把阶段闸门的两个时机交给**两个平台任务类型**，只有「编排 agent」能领：

| 类型 | 什么时候由平台建 | 编排 agent 要做什么 | 终态 |
|---|---|---|---|
| `orchestrate`（编排） | 阶段变 `open`（项目起步 / 上一阶段完成 / 回退） | 读白名单与上游交接事项 → 用 `echuan_task_create` 建本阶段的业务任务 → 交一份**说明** | 人 decide |
| `settle`（结算） | 人在阶段上点「结算」 | 汇总本阶段任务与产物 → 交 JSON `{"handoff_md","issues":[…]}` | 交付即 `done`（不审批） |

**所以部署时必须有至少一个 worker 声明这两个 kind**——否则阶段进入后会停在「一张 ready 的编排
任务」上，整个项目不再自己往前走（方案 R1，唯一的单点依赖）。做法就是在 `worker.presetByKind` 里
带上这两条：

```yaml
- id: echuan
  config:
    worker:
      poll:
        enable: true
      presetByKind:
        orchestrate: dev-leader     # 换成 Host 上最高层 agent 的 preset id
        settle: dev-leader          # 与上一条同一个（同一张会话接着干活）
```

- **键即心跳声明的 kinds**：写了这两条，本 worker 才领得到编排 / 结算；没写就是领不到（平台答
  204，不是报错）。
- **值填谁**：平台不判断谁是「最高层」，只看 kind。请在 `presetByKind` 里把这两条映射到 Host 上
  负责安排任务的 preset（本仓库默认表写的是 `orchestrator`，那是占位语义：部署时改成真实存在的
  preset id）。解析不到的 preset 只会在派单时 warn 一条并跳过本轮，不会自动兜底。
- **会话隔离**：按 <`项目号`>--<`preset`> 建会话，所以编排任务的会话与业务角色（pm / cto /
  dev-leader）的会话天然分开，不会把编排任务混进业务会话里。
- **两段协议在技能正文里**：拿到编排 / 结算任务后按 `echuan-task-execution` 的 §3 / §4 走，
  不需要读平台代码。编排 agent 还要保留 `echuan_task_create` —— 裁工具时别把它裁掉。
- **缺了它怎么发现**：`GET /v1/workers` 里没有任何 worker 的 kinds 含 `orchestrate`/`settle`，
  且 `tasks` 里 `kind IN (5,6)` 的 `ready` 只增不减。处置与对账 SQL 见
  [`wiki/ops/worker.md`](../wiki/ops/worker.md)。

## 与平台的关系：同仓

`kit/` 与平台在同一个仓库。平台改 `api/openapi.yaml` 契约时，**kit 的客户端与用例必须在同一个 PR 里同步更新**——`pnpm test` 里的契约断言会直接变红，不靠人肉比对。

## 安装

下文 `<name>` 替换成你的 profile 名，例如 `work`。

### 方式一：本地目录（开发时推荐）

在仓库根目录执行（`./kit` 指本仓库的工具包；换机器只需把仓库放到任意路径）：

```bash
# 1) 初始化 profile（已存在可跳过），会创建 ~/.dsh/profiles/<name>/
dsh plugin --profile <name> list

# 2) 装插件：--profile 必须在 add 之前
dsh plugin --profile <name> add ./kit
```

⚠️ `--profile` 位置错了（如 `dsh plugin add ... --profile <name>`）会报 `required option '--profile <name>' not specified`。

⚠️ 全新 profile 只含 `@deepseek-ai/dsh-base` 时，`dsh --profile <name> --help` 会挂起（没有 app bundle 消费启动参数）。在 `~/.dsh/profiles/<name>/package.json` 里补齐 `bundles`。

> `add` 会把 `@casper-mars/dsh-echuan` 自动追加进 `bundles`。**手改时要在现有数组上追加，不要整段覆盖**，否则插件会静默不加载（表现为 0 条 `[dsh-echuan]` 日志、0 心跳）。

```json
"dsh": {
  "profile": {
    "bundles": ["@deepseek-ai/dsh-base", "@deepseek-ai/dsh-acp-app", "dsh-echuan"]
  }
}
```

改完 `dsh --profile <name> --help` 应在数秒内正常退出。

### 方式二：tgz 包

在仓库根目录执行：

```bash
cd kit
pnpm build && pnpm pack            # 产出 dsh-echuan-0.9.0.tgz（已被 gitignore）
dsh plugin --profile <name> add ./dsh-echuan-0.9.0.tgz
```

同样受上面两条 ⚠️ 约束：`--profile` 在前；手工补 `bundles` 时要保留 `@casper-mars/dsh-echuan`。

## 配置

编辑 `~/.dsh/profiles/<name>/cordis.patch.yml`（已有其他条目就追加这一条；重启 dsh 生效）：

```yaml
- id: echuan
  config:
    baseUrl: http://127.0.0.1:8720        # 平台地址，结尾斜杠会被去掉
    actor: agent:echuan                   # X-Actor 声明式身份，不是 worker_id
    requestTimeoutMs: 35000               # 单请求超时
    exclude: []                           # 不注册的工具名；默认 [] = 全量 21 个
    worker:
      name: build-01                      # 节点名称（可选）；trim 后按码点 ≤32，超限启动失败
      poll:
        enable: true                      # 默认关闭；打开才会定时心跳
      presetByKind:                       # 类型 name → preset（角色路由在 worker 侧）
        dev: dev-leader
        orchestrate: dev-leader           # 平台类型：编排（阶段进入时安排任务）
        settle: dev-leader                # 平台类型：结算（阶段结算，往阶段行写结果）
      # 键即本 worker 声明的类型 name（心跳上报的 kinds），不再单独配置 kinds
      metadata:                           # 原样上报，序列化后 ≤8KiB
        host: build-01
        os: darwin
        agent_version: 1.0.0
```

- `worker.presetByKind` 是 **worker 侧的角色路由表**：键是平台里的**任务类型 name**（`GET /v1/flow` 的 `kinds[].name`，也就是建任务 / 领任务时填的 `kind`）。默认 `requirement=pm, design=cto, breakdown=cto, dev=dev-leader, orchestrate=orchestrator, settle=orchestrator`——前四条是内置默认流程的四个业务类型，后两条是**平台类型**（编排 / 结算，见上面「编排 agent」一节）。平台的派单只带类型 name，不带任何 preset 字段——新增角色只改这里（+ 在 Host 装好 preset），平台零改动。写空对象 `{}` 表示不做映射，会话回落 registry 默认 preset。
- **加类型 / 加阶段都不需要升包（0.7.0 / 0.9.0 起）**：平台配置里新增一个业务类型后，在 agent 配置的 `presetByKind` 里加一条 `<类型 name>: <preset>` 即可，心跳、领取、上报全部走名字，kit 不维护词汇。名字写错不会在本地被拒，而是把平台的 `400`（含「可用类型: name(label), …」清单）原样透出。唯一保留的本地校验是形态：非空、trim 后 ≤32 字符（与平台 R3 一致）。
- **`worker.presetByKind` 是唯一的角色/能力配置项**：键即本 worker 声明的 `kinds`（能领什么任务），值即拿到任务后挂哪个 preset。心跳上报的 `kinds` 是它的键（派生值），没有独立的 `worker.kinds` 配置——有映射就必然有可接的任务。两个平台类型必须显式写在映射里才会被派到（平台只派 worker 声明过的 kind）。
- `worker.presetByKind` 为空（`{}`）时**不启动心跳循环**：没有映射就没有可接的 kind，心跳发出去只会每轮 400。此时只 warn 一条，工具仍可正常调用（但 `echuan_task_claim` 因没有 `worker_id` 会在本地拒绝）。
- `worker.poll.enable=false` 是默认值：不建定时器、零请求；**手动领卡需要先注册**（见上一条）。
- `worker.name` 是**节点名称**（可选，默认空串 = 未命名），与 `worker.metadata` 平级：心跳体的 `worker_name` **恒带该键**，未配置时发空串。启动时先把首尾空白去掉，再按**码点**计数，上限 **32**（32 个 emoji 也是 32；不是 UTF-16 长度）：**超限直接启动失败**（`TypeError`，报错点明 32 上限、只回显前 32 个码点以免刷屏），客户端**不截断、不改写**你的名字；纯空白等同空串（未命名）。名称为空时不会从 `metadata` 回落。
- 客户端发版要**晚于**平台心跳入参（`worker_name`）上线：旧平台遇未知字段严格解码会 400，节点会直接掉心跳。
- `metadata` 序列化后超过 8KiB 时插件**不启动心跳循环**并 warn 一条（不是截断），避免每轮都被平台拒。
- `exclude` 默认 `[]`（不排除，宿主全局注册全量 21 个）；工具名写错或含空白项时**插件激活直接失败**（`TypeError`，错误里列出未知项与合法名单），不会静默少注册。
- **一个 worker 一个身份，一个项目按角色拆会话**：派单先按 `kind` 查本机
  `worker.presetByKind` 得到 preset，再按 `project_id` + preset ensureSession，
  会话键 = `项目号--preset`（分隔符见 `session.ts` 的 `SESSION_ID_SEPARATOR`，宿主
  per-record 存储要求键无 `:`；映射未命中时退回「项目号即会话号」的旧键），
  cwd 取会话数最多的 workspace；拿到该会话的 agent 再投递。会话未就绪时只 warn 一条、
  本轮跳过、下一轮重试。**平台不认识 preset 名**：路由表完全属于 worker 侧配置。
- **agentOptions 与 create/resume 同源**：provider/model 取 `agentDefaultModel`，否则恢复出的会话没有模型，首轮 turn 会在 `{{model}}` 插值处失败。
- 真实例子：本机起好平台后，把 `enable` 改成 `true` 并配好 `presetByKind`，`baseUrl` 保持 `http://127.0.0.1:8720`，重启 dsh 即可。

### 按 agent 裁剪工具（exclude）与三档收窄

**0.14.0 起，工具由宿主在全局层注册全量 21 个**（11 写 + 10 读；`exclude` 先裁掉的名字不进全局层）：装好 kit 后，**任一 preset 的新会话**都能看到并使用这 21 个 `echuan_*` 工具，preset 不用再挂任何 echuan 子路径。

三档子路径保留为 **preset 内的可选收窄**（把子路径挂进目标 preset 的 `plugins`，行为按该档名单）：

| 子路径 | 该 preset 里看到 | 名单 |
|---|---|---|
| `@casper-mars/dsh-echuan/tools/leader` | 21 个（11 写 + 10 读） | 全量 |
| `@casper-mars/dsh-echuan/tools/requester` | 17 个（10 读 + 7 写） | 不含 claim / renew / product_create / product_update |
| `@casper-mars/dsh-echuan/tools/readonly` | 10 个只读 | `READ_TOOL_NAMES` |

档位在 preset 作用域内的做法是：注册本档名单（同名以档位为准）**并**调一次 `ctx.tools.restrict({ deny })`，**只隐藏不在本档的 echuan 工具**（`deny` = 全量 21 个 − `exclude` − 本档名单；被 `exclude` 裁掉的不写进去，否则 restrict 判 unknown）。两者同一个 effect，卸载时一并注销。只靠同名遮蔽不够——不同名的全局 echuan 工具会被继承，挂 `tools/readonly` 的 preset 会看到 10 + 11 = 21 个。

**preset 自己挂的非 echuan 工具（bash / fs / jobs / skill / todo / subagent…）不受收窄影响**——它们既不在 `deny` 里，也不依赖同名遮蔽；`tools/readonly` 的 preset 里模型照样看得到并调用这些工具。这里**不能用 `allow`**：`restrict()` 的作用范围是 viewing scope 继承到的全部工具（全局层 + 整条祖先 scope 层），而 preset 自己的插件就注册在 preset 层、agent 的父 scope 正是 preset 层，`allow` 会把它们一起掩掉。restrict 的这条语义与推导线在 `kit/src/tools/profile.ts` 的注释里（唯一正文）。

```yaml
# 在 preset 的 plugins 里挂档位（不是 profile 顶层）
- id: agent-preset-readonly
  name: '@deepseek-ai/dsh-agent-preset'
  config:
    id: readonly-agent
    plugins:
      - id: echuan-tools-readonly
        name: '@casper-mars/dsh-echuan/tools/readonly'
```

⚠️ **顶层挂载从「可用」变成「启动报错」（0.14.0 的行为变更）**：宿主已占住全局层这 21 个名字，把 `tools/leader` / `tools/requester` / `tools/readonly` 挂在 **profile 顶层**（不在 preset 的 `plugins` 里）会启动报错，报错文案指向「把 `tools/*` 挂进 preset」（例：`dsh-echuan 的档位子路径 tools/readonly 只能挂在 preset 的 plugins 里，不能挂在 profile 顶层…请把 tools/readonly 挂进 preset——把这一行从 profile 顶层移到目标 preset 的 plugins 下`），**不会**静默退化成 21 个工具。依据：在隔离 profile（临时 `DSH_HOME` + npm 安装的 dsh 0.3.0-rc.3，只装 kit + 顶层 `tools/readonly` 行）实测——dsh 启动诊断把该行标为未激活（`dsh: warning: 2 entries did not activate` → `echuan-tools-readonly (@casper-mars/dsh-echuan/tools/readonly): Error: …`），文案含上述报错。注意 dsh 对插件激活失败是「记录报错 + 继续启动」，不会让进程非 0 退出——这不是静默退化，而是这一行没有激活。迁移：把这一行从 profile 顶层移到目标 preset 的 `plugins` 下；不再需要收窄的 preset 直接删掉这行（宿主已全局注册）；已挂在 preset 里的三档不用改。

`exclude` 是 **profile 级全局裁剪**：只裁工具、不裁技能（2 份技能始终注册），对本 profile 的所有 preset 生效。过滤只发生在**注册层**——工具定义、参数校验与平台 HTTP 契约都不变，心跳 / 派单也不受影响。

插件日志在宿主服务就绪时输出 `[dsh-echuan] host 服务就绪；已注册 N 个工具（preset 三档为可选收窄）`（N = 21 - exclude 个数）。

**builder（全量）**：不写 `exclude` 即可，也可显式写 `exclude: []`：

```yaml
- id: echuan
  config:
    baseUrl: http://127.0.0.1:8720
    exclude: []
```

**worker（只留领卡 / 续租 / 交报告 + 全部只读）**：在全量 21 个上排除其余 8 个写工具，注册 13 个（3 写 + 10 读）：

```yaml
- id: echuan
  config:
    baseUrl: http://127.0.0.1:8720
    worker:
      poll:
        enable: true                      # worker 通常需要派单，打开心跳
      presetByKind:
        dev: dev-leader
    exclude:
      - echuan_task_create
      - echuan_task_update
      - echuan_task_attach
      - echuan_project_create
      - echuan_project_close
      - echuan_project_reopen
      - echuan_product_create
      - echuan_product_update
```

> 上面是 **dev-only worker** 的裁剪示例。业务任务（`requirement` / `design` / `breakdown` / `dev`）都用 `echuan_task_report` 交付、`summary_md` 就是正文，不需要额外写工具；只有会话里要建任务 / 管项目时才需要上面这些写工具，或直接不传 `exclude`（全量 21 个）。**编排 agent 例外**：它必须能用 `echuan_task_create` 建业务任务，别把它裁掉。

- 名称必须与上文工具表**逐字一致**；写错（拼错一个字母、或写成本进程未声明的名字）会让插件激活直接失败，日志里给出未知项与合法名单。
- `echuan_product_update` 已是合法排除项：它在全量 21 个名单里（`tools/leader` 档位同样包含），写进 `exclude` 即可按 agent 收窄改产品权限。
- 条目会先 `trim` 再去重（保序）；空白项视为配置错误。
- 全部排除也合法（宿主注册 0 个工具，挂档位的 preset 也看到 0 个），技能仍在，心跳与派单照常（是否需要心跳只由 `worker.poll.enable` 与 `worker.presetByKind` 是否为空决定）。
- 挂档位与写 `exclude` 可以叠加：档位只看到「本档名单 ∩ 未排除」，其余 preset 看到「21 个 ∩ 未排除」。

## 确认它真的在工作

先按 profile 里 app bundle 的正常用法启动 dsh（如 `dsh --profile <name>`；ACP profile 会等待 stdin），保持进程不退出，然后在另一个终端：

```bash
curl -fsS http://127.0.0.1:8720/v1/workers | jq '.items[] | {worker_id, state, presence, kinds, current_work_item_id, last_seen}'
curl -fsS --get --data-urlencode 'id=<worker_id>' http://127.0.0.1:8720/v1/workers | jq .
```

- 看到 `w_` 开头的 `worker_id` 且 `presence=active`：已注册。
- `presence` 由服务端按 `last_seen + worker_ttl` 推导，只有 `active` / `offline` 两个值；客户端不自己算过期。
- `kinds` 与配置一致（都是任务类型 name；编排 agent 还会含 `orchestrate` / `settle`）：平台只会派这些类型的任务。
- `current_work_item_id` 非空：正在干活。
- 超过 `worker_ttl`（默认 45s）没有心跳：`presence=offline`。
- `?id=` 详情比列表多 `first_seen` / `heartbeat_interval_ms` / `lease_ttl_seconds`；
  id 不在册是 `404 not_found`，空白 id 是 `400 invalid_argument`（`details[0].field=id`）。

插件日志关键字（启动时 / 卸载时）：

```
[dsh-echuan] 插件加载 ... poll=true kinds=[dev,orchestrate,settle] presets=[dev→dev-leader,orchestrate→dev-leader,settle→dev-leader]
[dsh-echuan] host 服务就绪；已注册 21 个工具（preset 三档为可选收窄）
[dsh-echuan] 已注册技能 echuan-task-execution（source=runtime）
[dsh-echuan] 已注册技能 echuan-project-setup（source=runtime）
[dsh-echuan] worker 心跳已启动（kinds=dev,orchestrate,settle；首轮心跳将在 5000ms 后发出，兜底间隔 15000ms）
[dsh-echuan] worker 心跳已停止（plugin dispose）：定时器已清除，不再产生请求与日志
[dsh-echuan] 已注销技能 echuan-task-execution
[dsh-echuan] 已注销技能 echuan-project-setup
```

日志里的 `worker_id` 一律打码（如 `w_01M6****`），不会输出完整 id。

## 常见故障对照

| 现象 | 原因 | 动作 |
|---|---|---|
| 心跳全部失败，日志 `warn` 网络错误 | `baseUrl` 写错 / 平台没起 / 端口不对 | `curl http://127.0.0.1:8720/readyz` 确认平台活着，再改 `baseUrl` |
| 日志反复出现 `409 conflict`（心跳不会回 409，只会出现在 claim） | 该 `worker_id` 未注册（被保留期清理或平台换库） | 插件会自动清 id 重注册；持续出现则检查平台是否被重置 |
| `echuan_task_claim` 报 `409 conflict`，message 含「未注册，请先发一次心跳」 | 平台注册表里没有这个 `worker_id`（还没心跳过，或已被保留期清理） | 等本进程下一轮心跳成功后再领卡；插件每轮心跳会自动重新注册，不要并发重试 claim |
| 日志 `worker.presetByKind 为空，不启动心跳循环` | 没有任何类型 name → preset 映射 | 补至少一条映射，或保持 `poll.enable=false` |
| 派单来了但没人干（日志 `没有可用 agent`） | 本进程还没有 root agent | 确认插件加载在有 agent 的 profile 里；下一轮心跳会自动重试投递 |
| `echuan_task_claim` 本地拒绝 `worker_id 尚未就绪` | 心跳没开 / 尚未注册成功 | 打开 `worker.poll.enable` 并配好 `presetByKind`，等首轮心跳成功后再领 |
| `echuan_task_claim` 报 `409 conflict`，message 含「已持卡」 | 该 worker 已持有卡（一个 worker 同时只持一张） | 先 `echuan_task_report` 交掉当前卡，不要并发抢卡 |
| 续租报 `409 conflict`（业务码是 `conflict`，不是 `lease_lost`） | 续租只对持卡的 `in_progress` 生效：租约已过期 / 被回收、`lease_id` 与当前租约不匹配，或任务已不在 `in_progress`（`in_review` / 终态 / `pending` / `ready`），`task_id` 不存在也同答这个码 | 卡还在你手里（`in_progress`）：立即停止该卡，旧结果不可再提交，重新 `echuan_task_claim`；卡在 `in_review`：别再续租，按技能正文 §7 不带 `lease_id` 重交；已终态：没有可重交的 |
| 报告报 `409 lease_lost` | `in_review` 的卡却带了 `lease_id`（审核中的卡早已无租约）；`in_progress` 的 `lease_id` 与当前租约不匹配；或任务根本不在 `in_progress` / `in_review`（`pending` / `ready` / 终态 `done` / `failed` / `cancelled`）。（`in_progress` 却不带 `lease_id` 是 400 `invalid_argument`，不是 409） | 卡还在你手里（`in_progress`）：立即停止该卡，旧结果不可再提交，重新 `echuan_task_claim`；卡已不在你手里：`in_review` 的别再带租约重报（卡不在你手里、也领不回来），按技能正文 §7 不带 `lease_id` 重交，状态仍是 `in_review`、不消耗 `attempt`；终态与 `pending` / `ready` 没有可重交的，先 `echuan_task_get` 看状态 |
| `/v1/workers` 显示 `presence=offline` | 插件停了 / 心跳关了 / 超过 45s 没心跳 | 确认 `worker.poll.enable=true`、`presetByKind` 非空、进程在跑、网络通 |
| `echuan_stage_list` 报 `incompatible_platform` | 平台 `/v1/flow` 是 scheme 2 及更早（只有一段 `stages[]`），或缺 `kinds[]` / `stages[]` 段 | 按错误里的下一步：升级平台到 `scheme ≥ 3` 的两段回包，不要在旧回包上建任务；`scheme 4` 与 `3` 形状一致，不必为它报错 |
| `echuan_task_create` 报 `platform_kind` | 传了 `orchestrate` / `settle`（或 `编排` / `结算` / `"5"` / `"6"`） | 平台类型只由平台在阶段转移时创建；改填本阶段白名单里的业务类型（`echuan_stage_list` 里 `platform: false` 的 name） |
| 阶段进入后一直停在「一张 ready 的编排任务」 | 没有 worker 声明 `orchestrate` / `settle`（`GET /v1/workers` 的 kinds 里没有它们） | 起一个 `presetByKind` 含这两条的 worker（见「编排 agent：部署前提」）；急用时先人工建业务任务兜底，别手工建平台任务 |
| 报告被拒 `422 material_required` | 既没有 `material_id` 也没有 `summary_md` | 直接传 `summary_md`（平台落报告物料），或传已有物料的 `material_id`；结算任务必须传 JSON 正文（见「编排 agent」一节） |

## 已知行为（实测）

- 首轮心跳**延迟 5 秒**发出：几秒内就退出的命令（如 `dsh --profile <name> --help`）在 `worker.poll.enable=true` 时不会产生任何请求；若进程存活超过 5s 仍会注册（`--help` 不再是「必然打一次真实 POST」的命令）。
- 心跳成功是 **204 空体**（不返回 worker 对象、不下发指令）：客户端不从心跳回包读任何字段，
  心跳间隔取本进程配置/兜底常量（默认 15s）；平台建议值只由 `GET /v1/workers?id=` 的
  `heartbeat_interval_ms` 发布，供运维核对。
- 每次心跳都上报映射的键（`kinds` = 任务类型 name，含两个平台类型），平台据此覆盖本 worker 的声明；`dispatch` 按 `work_id + lease_id` 去重（内存 LRU 200 条），重复下发只投一次。
- `state` 是**占用声明**，不是 agent 的瞬时运行态：inflight 非空（或上一轮回包 `current_work_item_id` 非空，覆盖手动 `echuan_task_claim` 领的卡）期间**每一轮都上报 `busy`**，所以回合间隙不会被平台当成空闲再派一张卡；只有 `echuan_task_report` 成功（`notifyReported`）或租约过期后才会回到 `idle`。一个 worker 同一时间只持一张卡。
- 心跳失败（网络 / 平台 5xx）按 1s→2s→5s→15s 退避重试，不会打爆平台；心跳任何情况都不返回 409。

## 版本兼容性

**平台流程契约**：0.9.0 起要求平台的 `/v1/flow` 是**两段形状**（`kinds[]` + `stages[]`）且 **`scheme ≥ 3`**。
`scheme 3` 与 `scheme 4` 的回包形状一致（4 只多了任务类型级 `skipReview` 配置项），所以判定是「形状优先 + 版本下限」：
形状校验全过就放行；平台 `scheme` 高于本 kit 验证过的版本（当前 4）时照放行，但回显里带一句提示（行为差异以平台变更日志为准）；
`scheme 2` 及更早（只有一段 `stages[]`）照旧抛 `incompatible_platform`（消息写清是 `scheme` 太低还是缺哪一段，并给下一步），
**不会静默降级**——老 kit 打新平台、或新 kit 打老平台，都必须先对齐这一层。
发版顺序：**先升 kit，再切平台**（方案 §10.2 R2 的窗口期约 1 个工作日：0.8.0 的 kit 对新平台会把阶段名当
任务类型名渲染，这是已知风险，不做硬拦，写在这里当部署前提）。

**声明位置**：`kit/package.json` → `engines.dsh`（当前 `>=0.2.1-rc.2 <0.3.0`）。dsh 安装插件时读它，
不满足直接拒绝安装并打印不满足项——升级 dsh 后装不上，先看这个字段。

仓库根 `.github/workflows/dsh-compat-kit.yml` 在 **kit 变更合并进 main / 每天 09:00 / 手动触发**时，
对 npm 上 dsh 的 `latest`（阻塞）与 `next`（仅提示）做三层校验：

1. **安装准入**：按发布形态 `npm pack` 后装进全新 dsh 环境；
2. **patch 组合**：`dsh --profile <p> --dump-config` 能把 echuan 插件组进配置树；
3. **运行时装配**：冷启动 profile，断言 21 个工具与 2 个技能（`echuan-task-execution`、`echuan-project-setup`）真的注册。

不兼容时自动开 issue（label `dsh-compat`），恢复后自动关闭。本地跑同一条路径：

```bash
cd kit
pnpm compat                 # 校验 npm latest
pnpm compat 0.2.2-rc.2      # 校验指定版本
```

## 卸载

```bash
dsh plugin --profile <name> remove dsh-echuan
```

卸载后：工具与技能从会话消失、心跳停止，再次启动既无 `[dsh-echuan]` 日志也无请求。

## 给维护者：测试与验收

```bash
# 单测：typecheck + 全量用例（在 kit/ 下）
cd kit && pnpm verify

# 真机端到端：独立 compose 栈 18720，约 90s，进/出不动 ~/echuan-data（在仓库根目录）
bash kit/scripts/e2e.sh
```
