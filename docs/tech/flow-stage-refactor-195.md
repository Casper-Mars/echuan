# 技术方案：流程引擎改造（阶段实体 + 编排 agent）— issue #195

- 版本：v7.1｜日期：2026-11-26｜级别：l（10 章 + ADR + 一页决策简报）
- 来源：issue [#195](https://github.com/Casper-Mars/echuan/issues/195)；项目 context_md；证据基线 `main@404cfbe64a2afa696b6a9caf2304f9a6787a1c72`
- 决策记录：附录 A = ADR-0004

## 0. 一页结论

**实体**：产品 → 项目 → **阶段** → 任务（逐级一到多）。阶段是**独立实体表** `project_stages`：有状态、有白名单快照、**有结算结果（交接事项 + 问题清单）**、有动作流水。

**平台只触发两个时机，活派给「编排 agent」**：

| 时机 | 平台做什么 | 谁做 |
|---|---|---|
| 进入阶段（项目起步之后、上一阶段完成、回退目标重新打开） | 建一张**编排任务** | 编排 agent：看清情况后用 `echuan_task_create` 安排本阶段的业务任务 |
| 阶段完成（人点完成） | 建一张**结算任务** | 编排 agent：产出交接事项 + 问题清单，交人审核 |

**两个专用平台任务类型**（类型即身份，不做任何反查）：

| id | name | 中文 | 谁建 | 谁领 |
|---|---|---|---|---|
| 5 | `orchestrate` | 编排 | 只有平台 | 声明了该 kind 的编排 agent |
| 6 | `settle` | 结算 | 只有平台 | 同上 |

**四类平台任务**：初始（阶段首次进入）、增量（回退后再次进入，已有任务）、回退（人打回时在目标阶段建）——三者都是 `orchestrate`，只是正文数据不同；结算用 `settle`。

**结算结果落在阶段行上**：`project_stages.handoff_md`（交接事项）+ `issues_json`（问题清单）。下一阶段的编排任务读 `handoff_md`；回退按 `issues_json[].stage` 定位目标阶段。这也是阶段必须是实体表的直接原因——结算是阶段自己的业务结果，不是任务的附注。

**人的三个动作**（都在阶段上做，不在任务上做）：**结算**（派一张结算任务，让编排 agent 把这一段的交接事项与问题写出来）、**推进**（看完结算结果，把阶段标为 done、下一阶段 open）、**回退**（看完结算结果，指定退回哪个阶段）。**结算任务不需要审批**：它交付时平台就把结果落进阶段记录，人不审这张任务，只对阶段做决定。

**删两处**：派生引擎（`derive` 段、审批事务里的派生钩子与幂等闸门）；单活跃任务约束（`ux_tasks_open_per_kind` 与 `tasks.kind_parallel`，`open_cards` 配置项消失）。

**结构面**：1 张新表（阶段）+ `tasks.project_stage_id` 一列 + 2 个索引；`tasks` 不重建（`ALTER` 即可）。**存量数据不迁移：升级时人手清空库，平台在空库上启动**——方案里没有归位器、没有回填代码。

**不做鉴权**：阶段推进/回退/结算都走同一套无鉴权 API，`decided_by`/`actor` 是人填的自述字段（本期明确不做账号与口令；kit 不提供这三个工具是产品选择——阶段动作由人在 Web 上点，不是权限控制）。

## 1. 改动面（相对当前代码）

| 层 | 加 | 删 / 改 |
|---|---|---|
| 数据 | `project_stages` 表；`tasks.project_stage_id`；`ix_tasks_stage`；`ux_project_stages_open` | 删 `tasks.kind_parallel`（`DROP COLUMN`）、删 `ux_tasks_open_per_kind`（`DROP INDEX`） |
| 配置 | `flow.stages[]`（阶段定义 + `kinds` 白名单）；`flow.kinds[]` 只留业务类型 | `derive`、`open_cards`、`title`、`task`、`flow.auto`、`flow.default_description` 全部拒收；`platform.Stage` 改名 `platform.Kind`；指纹升 scheme 3 |
| 应用 | 阶段服务（物化阶段行、推进、回退、结算结果落库）；编排与结算两条平台流程 | `flow.go` 的派生规划与审批派生钩子（含幂等闸门）、`AfterApprove` 的派生调用、`kindParallel` 判定；`report` 对结算任务走特殊路径、不进评审 |
| 接口 | `GET /v1/stages`；`POST /v1/stages/settle|advance|rollback`；`POST /v1/tasks/cancel` | `/v1/flow` 的 `stages[].kinds` 从「派生配置」变成「白名单」；项目 DTO 不加 `current_stage` |
| 前端 | 阶段条、阶段详情面板（结算结果 / 推进 / 回退 / 重新结算）、回退弹层 | 按「阶段名 = 任务类型名」渲染的旧路径 |
| kit | `presetByKind` 增 `orchestrate`/`settle`；`echuan_task_execution` 增编排与结算两个协议；`V3Stage` 类型 | 派生相关的字段与文档 |

## 2. 九个问题，逐条结论

| # | 问题 | 结论 | 在哪 |
|---|---|---|---|
| 1 | 阶段与任务类型的关系；类型能否跨阶段重复 | 一个阶段拥有若干业务类型（白名单）；**同一类型只能属于一个阶段**（R10）。类型是「这个阶段产出什么」的定义，跨阶段重复会让「一个任务属于哪个阶段」失去唯一答案，白名单校验也随之失效。要复用就复制出一个新 id 的类型 | §5.1、§5.2 R10 |
| 2 | 编排/结算任务怎么不污染「类型」口径 | 给它们**两个专用平台类型** 5/6：只有平台能建（手工建 400）、不进白名单、不进 `in_review`、不写 `gate_decisions`、不参与 `requirement→design` 审计串、不阻塞阶段完成。类型即身份，不需要任何反查列 | §4.3、§7.7 |
| 3 | v3 里阶段模式与派生模式能否并存 | **不能**。v3 只有阶段模式；`derive` 等 v2 键按未知字段拒绝启动（R13/R14），不存在第二条链路 | §5.3 |
| 4 | 阶段身份稳定性与「跑到一半改 yaml」 | `stage_id` 是 ULID、永不复用；项目创建时把 `flow_stage_id`/`stage_key`/`stage_label`/`kinds_json` **快照**进阶段行，之后改 yaml 不影响在跑项目；库里不在配置中的 `flow_stage_id` 与配置里已删的业务类型都有启动哨兵 WARN | §4.1、§5.2 |
| 5 | 「人点完成」的技术保证 | **本期不做鉴权**：`decided_by`/`actor` 是必填自述字段，只记录不校验；kit 不提供这三个工具是产品选择，不是权限控制。残余风险 R3 | §6.5 |
| 6 | 存量数据归位 | **不归位，直接清空**（OWNER 决定）：0004 只做结构，人清库后平台在空库上启动；没有归位器、没有回填代码 | §4.5、§9.2、§10.5 |
| 7 | 阶段完成时仍有未完成任务 | **阻止**：`409 stage_has_open_cards`，只算业务类型，平台任务不阻塞；不给 force，人的出口是 `POST /v1/tasks/cancel` | §7.8 |
| 8 | 观测与审计 | 结算结果（交接事项 + 问题清单）与阶段动作流水都在**阶段行**：`handoff_md`/`issues_json`/`settled_at` + `notes_json`（append-only），在结算交付的**同一事务**里落定；日志与对账 SQL 见 §8 | §8 |
| 9 | 既有资产同步清单 | #194 预建技能本仓库不存在、不新增；kit 0.8.0→0.9.0（`presetByKind` 加两条、类型加 `V3Stage`）；`echuan-task-execution` 增编排/结算两段协议；`worker-ops`、README/AGENTS、migrations/README、openapi、Web 阶段交互逐项列明 | §10.2 |

**为什么阶段必须是实体表**：结算是阶段自己的业务动作，结果（交接事项 + 问题清单）属于阶段而不是某个任务；阶段还有自己的状态机、白名单快照、动作流水。把这些塞进项目的一列 JSON，读起来省事，但阶段就没法被单独查询、约束、引用——而它确实是这层流程的核心实体。
## 3. 模型

### 3.1 实体与任务类型

```
产品 product  1 ──< N  项目 project  1 ──< N  阶段 project_stages  1 ──< N  任务 tasks
                                                    └── 任务类型 kind：业务类型（阶段白名单）+ 平台类型（5/6）
```

| 实体 | 表 | 业务标识 | 状态 |
|---|---|---|---|
| 产品 | `products` | `product_id` | — |
| 项目 | `projects` | `project_id`（`<product_id>-<序号>`） | `open` / `closed` |
| 阶段 | `project_stages` | `stage_id`（`ps_<ULID>`） | `pending` / `open` / `done` |
| 任务 | `tasks` | `task_id`（`t_<ULID>`） | 七态 `pending`…`cancelled` |

任务类型分两类：业务类型（1–4 及配置追加，进阶段白名单，每类恰好属于一个阶段）与平台类型（5 `orchestrate`、6 `settle`，不进白名单、只能平台建、只派给编排 agent）。

### 3.2 阶段三态与三个人的动作

```
pending ──(项目起步 / 上一阶段完成 / 回退目标重开)──> open
open ──(advance：阶段上已有结算结果 settled_at)──> done
done ──(rollback 到它)──> open；open/done ──(rollback 到更早)──> pending
```

| 状态 | 含义 |
|---|---|
| `pending` | 未到，或被上游回退让位（可能带着历史任务） |
| `open` | 进行中；一个项目至多一个（`ux_project_stages_open`） |
| `done` | 人看完阶段上的结算结果后决定完成 |

**不设「当前阶段」字段**：同一时间有且只有一个阶段是 `open`（`ux_project_stages_open` 保证），所以「当前阶段」是查出来的，不是存出来的。存一个指针只会引入第二份真相：指针与状态不一致时，谁对？现在答案唯一——看 `status`。需要「当前阶段」的地方（看板页头、派单、建任务白名单）一律 `WHERE status = 2`。

### 3.3 四类平台任务

| 任务 | 触发 | 类型 | 正文（模板固定，数据不同） | 终态 |
|---|---|---|---|---|
| 初始 | 阶段首次进入（该阶段没任务） | `orchestrate` | 白名单 + 上一阶段 `handoff_md` + 「把活建出来」 | 人 `decide` |
| 增量 | 阶段再次进入（已有任务） | `orchestrate` | 白名单 + `handoff_md` + 现有任务清单 + 「逐个判断」 | 人 `decide` |
| 回退 | 回退到某阶段 | `orchestrate` | 白名单 + 回退理由 + **问题清单** + 现有任务清单 | 人 `decide` |
| 结算 | 人点「结算」 | `settle` | 本阶段全部任务与产物 + 要求交结算 JSON | 交付即 `done`（不审批）；派错了就 `cancel` |

三种编排任务共用一个类型，差别只在正文数据（现有任务清单是否为空、上游说明来自交接事项还是问题清单）。

### 3.4 结算与决定：结算落阶段，决定在阶段上

**结算任务不需要审批。** 它是编排 agent 写给阶段的记录，不是要被放行的交付物：交付时平台解析结果、写进阶段行，任务直接结束。

```
人点「结算」→ 平台建结算任务(settle)
   → 编排 agent 交 JSON：{handoff_md, issues[]}
   → 平台在 report 事务里：解析 → 写阶段行(handoff_md, issues_json, settled_at) → 结算任务 done
   → 人打开阶段页，看到交接事项与问题清单，决定：
        推进 advance → 阶段 done、下一阶段 open、发初始/增量编排任务
        回退 rollback → 指定目标阶段、建回退编排任务、下游退回 pending
```

| 维度 | 决定 | 理由 |
|---|---|---|
| 结算任务的终态 | 交付即 `done`（**不进 `in_review`、不写 `gate_decisions`、不走 `decide`**） | 它是记录不是交付物；让一张「记录任务」等人审批，会把它变成第二个闸门 |
| 结算结果落哪 | 阶段行的 `handoff_md` + `issues_json` + `settled_at` | 结算是**对阶段**做的；结果属于阶段，下一阶段的编排任务与回退定位都读它 |
| 谁来定推进/回退 | 人，在阶段上操作 | 阶段闸门只能由人触发；结算只是让人能看到「这一段到底产出了什么」 |
| 结算写错怎么办 | 再点一次「结算」：平台覆盖阶段行的结算结果并重派（已终态的旧结算任务保留在历史里） | 不引入「驳回结算」这种第二套评审语义 |
| 结算任务的产出物 | 交付物（material, `report`）+ 阶段行两列快照 | 原始 JSON 留在任务交付物里可追溯，阶段行上的是「当前有效的那一版」 |

### 3.5 平台边界：不做评论与留言

echuan 是工作流程协同，不承载对话。结论性、需被引用与审计的落平台（任务、产物、阶段行与它的流水）；过程性、只在推进中商量的落 DSH 或 IM。平台里唯一像交流的是交接事项：编排 agent 起草、人审、单向、不可回复、进阶段记录。
## 4. 数据模型与迁移（AC1）

### 4.1 阶段表 `project_stages`（阶段是实体）

阶段有自己的业务逻辑，所以是**独立表**，不是项目上的一列 JSON：它有状态、有白名单快照、**有结算结果（交接事项 + 问题清单）**、有动作流水。

```sql
CREATE TABLE project_stages (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  stage_id       TEXT    NOT NULL UNIQUE,                          -- ps_<ULID>，永不复用
  project_id     INTEGER NOT NULL REFERENCES projects(id),
  flow_stage_id  INTEGER NOT NULL CHECK (flow_stage_id > 0),       -- 对齐配置的阶段 id
  stage_key      TEXT    NOT NULL,                                 -- 阶段 name 快照（身份）
  stage_label    TEXT    NOT NULL,                                 -- 显示名快照
  ordinal        INTEGER NOT NULL CHECK (ordinal >= 1),            -- 1..N，执行顺序
  status         INTEGER NOT NULL DEFAULT 1 CHECK (status IN (1,2,3)),  -- 1=pending 2=open 3=done
  kinds_json     TEXT    NOT NULL,                                 -- 白名单快照（业务类型 id 数组）
  handoff_md     TEXT    NOT NULL DEFAULT '',                      -- 结算产出：交接事项
  issues_json    TEXT    NOT NULL DEFAULT '[]',                    -- 结算产出：问题清单
  settled_at     TEXT,                                             -- 最近一次结算交付时间（NULL = 还没结算过）
  settled_by     TEXT,                                             -- 派结算的人（自述，不校验）
  notes_json     TEXT    NOT NULL DEFAULT '[]',                    -- append-only 动作流水
  decided_by     TEXT,                                             -- 谁点的推进（自述，不校验）
  done_at        TEXT,
  create_time    TEXT    NOT NULL,
  update_time    TEXT    NOT NULL,
  UNIQUE (project_id, ordinal),
  UNIQUE (project_id, flow_stage_id)
);

CREATE UNIQUE INDEX ux_project_stages_open ON project_stages(project_id) WHERE status = 2;
CREATE INDEX ix_project_stages_project ON project_stages(project_id, ordinal);
```

| 列 | 为什么需要 |
|---|---|
| `handoff_md` / `issues_json` / `settled_at` / `settled_by` | 结算是对阶段做的，结果就记在阶段上：下一阶段的编排任务读 `handoff_md`；回退时按 `issues_json[].stage` 定位目标阶段；`settled_at` 表示「这一段已经有可看的结算结果」，`settled_by` 供界面显示「谁点过结算」 |
| `notes_json` | 阶段动作的 append-only 流水（谁、何时、做了什么、建了哪张任务）。放在阶段行上而不是单独事件表：一次结算/回退只影响一两个阶段，按阶段读一列就够 |
| `kinds_json` | 白名单快照。配置改了不影响在跑的项目 |
| `decided_by` / `done_at` | 「谁点的完成、什么时候」——闸门的审计锚点，不用去流水里翻 |

`ux_project_stages_open` 是「串行」在数据库层的唯一不变量：一个项目至多一个 `open` 阶段。

### 4.2 任务表改造

```sql
ALTER TABLE tasks ADD COLUMN project_stage_id INTEGER REFERENCES project_stages(id);  -- 可空（防御）：正常情况下清库后不存在 NULL
DROP INDEX ux_tasks_open_per_kind;
ALTER TABLE tasks DROP COLUMN kind_parallel;      -- SQLite ≥3.35（modernc.org/sqlite v1.61 内置）
CREATE INDEX ix_tasks_stage ON tasks(project_stage_id, status, priority DESC, id);
```

`kind_parallel` 处置：**迁移中删除**（先删依赖它的唯一索引）。`ux_tasks_open_per_kind` 同时消失，单活跃约束不复存在。

### 4.3 平台任务类型（本方案的前提）

| id | name | 中文 | material | 谁建 | 谁领 |
|---|---|---|---|---|---|
| 5 | `orchestrate` | 编排 | report | 只有平台 | 编排 agent |
| 6 | `settle` | 结算 | report | 只有平台 | 编排 agent |

它们不进任何阶段的 `kinds` 白名单、不许手工建（400 `platform_kind`）、不阻塞阶段完成（`kind IN (5,6)` 排除）。**类型即身份**：识别、素材类别、排除规则都由 kind 一条表达。

**代码层要动的四处（都很小，但漏一处就会出错）**：

| 位置 | 改什么 | 不改会怎样 |
|---|---|---|
| `internal/domain/enum/enum.go:70-75` | 常量加 `Orchestrate TaskKind = 5`、`Settle TaskKind = 6` | 全代码只能用裸数字 |
| 同文件 `taskKindNames`（:77）与 `TaskKinds()`（:125） | 新增 `platformKindNames`（只含 5/6），在 `String`/`MarshalJSON`/`UnmarshalJSON`/`ParseTaskKind` 里合并查询；**`TaskKinds()` 仍只返回 1–4** | 不合并 → 平台任务的 DTO 无法序列化；把 5/6 塞进 `taskKindNames` → `TaskKinds()` 变了，内置默认流程跟着变 |
| `internal/app/v3/flow_spelling.go:24` `ResolveKind` | 查配置之前先查平台类型名（`orchestrate`/`settle` 与「编排」/「结算」），命中返回 5/6 | 手工建平台任务会被报成「不是流程配置里的环节」（含混），而不是 `platform_kind` |
| `AvailableStages()` | **不含**平台类型 | 400 的可用列表会把平台类型当业务类型推荐给人 |

`Valid()`（`v > 0`）与 `Scan` 本来就是「任何正整数」，不用改；`material` 用现成的 `report`，不新增素材类型。

### 4.4 迁移 `0004_stage_layer.sql`

```sql
-- 1. 阶段表
CREATE TABLE project_stages ( … 见 4.1 … );
CREATE UNIQUE INDEX ux_project_stages_open ON project_stages(project_id) WHERE status = 2;
CREATE INDEX ix_project_stages_project ON project_stages(project_id, ordinal);

-- 2. 任务挂阶段 + 删单活跃约束
ALTER TABLE tasks ADD COLUMN project_stage_id INTEGER REFERENCES project_stages(id);
DROP INDEX ux_tasks_open_per_kind;
ALTER TABLE tasks DROP COLUMN kind_parallel;
CREATE INDEX ix_tasks_stage ON tasks(project_stage_id, status, priority DESC, id);
```

迁移只做结构变更，不写任何数据（SQL 也读不到 YAML）。不重建 `tasks`（`ALTER` 足够），这是相对于「重建 + 复制 + 改名」在迁移风险上的优势。

### 4.5 存量数据：不迁移、不清洗，直接清空（人手工）

**本方案不为存量数据写任何归位逻辑。** 升级步骤里由人清空数据（§9.2 第 3 步），平台在空库上启动。理由：

1. 「哪些旧任务属于哪个阶段」在旧库里**没有事实依据**，只能靠 kind→阶段映射推断；推断出来的阶段状态、交接事项全是编的，比没有更糟。
2. 归位器要读 YAML、要处理「kind 已不在配置」「项目跑到一半」「closed 项目」等一堆分支，是整套方案里最容易出错、最难测的一块，而它的产出对用户毫无价值（旧项目的阶段推进本来就得重新走一遍）。
3. 人手清空一次，比写一个永久的、只在升级那天跑一次的迁移器更省，而且不会留下半归位的中间态。

| 对象 | 处置 |
|---|---|
| 库 | 升级时清空（删 `state.db`，或 `scripts/reset-data.sh`），平台在空库启动并跑 0004 |
| `tasks.project_stage_id` | 列**可空**（防御性）：万一有人没清库就升级，旧任务的该列为 NULL，它们不参与任何阶段、也不会被派单（`claim` 要求所属阶段 `status=open`），等于废数据；正式步骤是清空 |
| 迁移脚本 | 只做结构，**不 DROP 表、不复制数据**——`DROP TABLE tasks` 会静默删数据，不能写在自动化迁移里 |
| 旧配置 | 与旧数据一起退役：v3 配置替换 v2，旧 `derive` 段不再被解析（R14 拒绝启动） |

**代价（写清楚）**：升级即丢历史数据；如果没做备份，旧数据不可恢复（§9.3 的回滚因此变成「回到旧镜像 + 旧库快照」，没有快照就回不去）。这是 OWNER 的明确取舍：现阶段平台还在自用，历史数据没有保留价值。

### 4.6 迁移测试要点

| # | 用例 | 断言 |
|---|---|---|
| M1 | 空库 + `Migrate` | `user_version=4`；`project_stages` 与 `tasks` 结构齐备；`kind_parallel`/`ux_tasks_open_per_kind` 不存在；`ix_tasks_stage`/`ux_project_stages_open` 存在；`foreign_key_check` 空 |
| M2 | 迁移幂等 | 连跑两次 `Migrate`，第二次 applied=0，结构不变 |
| M3 | 唯一索引 | 同一项目插两行 `status=2` → 唯一冲突（串行不变量） |
| M4 | 条件更新 | 对 `status<>2` 的阶段执行推进的 UPDATE → `RowsAffected=0`（状态机只成功一次） |
| M5 | 平台类型 | `tasks.kind` 允许 5/6；`enum.TaskKind.Valid()` 对 5/6 为真；`resolveKind("orchestrate")` 解析到 5 |
| M6 | 空库上的完整流程 | 建产品 → 建项目（阶段行 N 条、第一个 open）→ 建业务任务 → 结算 → 推进，全程无 NULL 阶段 |
## 5. 配置契约 v3（AC2）

### 5.1 字段表

```yaml
flow:
  kinds:                          # 业务任务类型目录（平台类型 5/6 不在这里，也不能在这里）
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design,      label: 方案, material: design }
    - { id: 3, name: breakdown,   label: 拆解, material: plan }
    - { id: 4, name: dev,         label: 开发, material: report }
  stages:                         # 阶段序列（数组顺序 = 执行顺序）
    - { id: 1, name: intake,   label: 立项, kinds: [requirement], description: "需求与范围" }
    - { id: 2, name: solution, label: 方案, kinds: [design, breakdown] }
    - { id: 3, name: delivery, label: 实施, kinds: [dev], closing: true }
```

**平台类型不写进配置**：`orchestrate`(5) 与 `settle`(6) 由平台内置（名字固定、label 固定、`material=report`）。理由是它们不是业务形态，而是「平台发给编排 agent 的内部工作」；写进配置只会让人以为可以改。`GET /v1/flow` 会在 `kinds[]` 里返回它们并标 `platform: true`，方便前端展示与 agent 识别。

**从 v2 删除的配置面**：`flow.auto`、`flow.default_description`、`stages[].derive`、`stages[].open_cards`、`stages[].title`、`stages[].task`。

### 5.2 启动校验 R1–R17

| 编号 | 规则 |
|---|---|
| R1 | `flow.kinds` 非空；`flow.stages` 非空 |
| R2 | kind `id` 正整数、唯一，且不得用 5、6（保留给平台类型） |
| R3 | kind `name` 必填，trim 1–32 字符、无控制字符、kinds 内唯一；不得用 `orchestrate`、`settle` |
| R4 | kind `label`（若给）1–32 字符，与 name 同命名空间唯一 |
| R5 | kind `material` ∈ 六个合法值 |
| R6 | 声明 id 1–4 时必须沿用内置名（requirement / design / breakdown / dev） |
| R7 | stage `id` 正整数、唯一；stage `name` 必填、1–32 字符、stages 内唯一 |
| R8 | stage `label`（若给）1–32 字符，与 name 同命名空间唯一 |
| R9 | stage `kinds` 非空，每项是存在的**业务** kind name；不得写 `orchestrate`/`settle` |
| R10 | 任一业务 kind name 至多出现在一个阶段的 kinds 里 |
| R11 | 每个声明的业务 kind 至少被一个阶段引用 |
| R12 | `closing: true` 至多一个阶段且排在最后 |
| R13 | `kinds[]`/`stages[]` 子项出现未知字段 → 拒绝，消息列允许字段 |
| R14 | `flow` 段只认 `kinds`、`stages`；其余键（含 v2 六个已删键）→ 拒绝并给迁移指引 |
| R15 | stage `description` 纯文本：不渲染、不进任务、不进指纹 |
| R16 | 阶段与任务类型 name/label 重名 → 告警不拒绝 |
| R17 | 内置默认流程（无 `flow` 段）与样例逐字段一致 |

启动后两条哨兵（WARN）：库里有任务、配置里没有的业务 kind（含任务数）；库里的 `project_stages` 有配置里没有的 `flow_stage_id`（含项目数）。

指纹 `scheme=3`：kind 段（只含业务类型）+ stage 段，`sha256` 前 12 位。

**为什么类型不许跨阶段重复（R10 的理由）**：白名单存在的意义是回答「这个任务该不该在这一阶段出现」。如果同一个类型出现在两个阶段，那么「这个任务属于哪个阶段」就只剩创建时刻才知道，回退时「该退到哪个阶段」也跟着失去唯一依据；而任务类型是给人看的词汇（需求 / 方案 / 拆解 / 开发），复用需求本来就低——真要复用就复制一个类型（新 id、可换 label），代价只是配置里多一行。

### 5.4 从今天的 yaml 迁到 v3：对照示例

今天这份配置（`configs/echuan.yaml`）把「阶段」与「任务类型」混在一个 `flow.stages[]` 数组里，每项既有 `material`（类型属性）又有 `derive`（派生规则）。v3 把它拆成两个数组：

迁移前（节选）：

```yaml
flow:
  stages:
    - { id: 1, name: requirement, label: 需求, material: requirement,
        derive: { auto: true, to: design, mode: single } }
    - { id: 2, name: design, label: 方案, material: design, title: "技术方案", task: "",
        derive: { auto: true, to: breakdown, mode: single } }
    - { id: 3, name: breakdown, label: 拆解, material: plan, task: "",
        derive: { auto: true, to: dev, mode: list, source: artifact, format: json } }
    - { id: 4, name: dev, label: 开发, material: report, open_cards: multiple,
        closing: true, derive: { mode: none } }
```

迁移后：

```yaml
flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design,      label: 方案, material: design }
    - { id: 3, name: breakdown,   label: 拆解, material: plan }
    - { id: 4, name: dev,         label: 开发, material: report }
  stages:
    - { id: 1, name: intake,   label: 立项, kinds: [requirement] }
    - { id: 2, name: solution, label: 方案, kinds: [design, breakdown] }
    - { id: 3, name: delivery, label: 实施, kinds: [dev], closing: true }
```

| 今天 | 迁到 v3 | 说明 |
|---|---|---|
| `stages[].id/name/label/material` | `kinds[]` 同名字段 | 类型目录原样保留；id 1–4 的名字固定（R6），不会因为改名而改动历史语义 |
| `stages[].derive.auto/to/mode/source/format` | **删** | 自动派生整套取消；下一阶段干什么由编排 agent 在阶段进入时决定 |
| `stages[].open_cards` | **删** | 单活跃约束取消，同一阶段可以有多张同类型的未完成任务 |
| `stages[].title` / `stages[].task` | **删** | 任务正文模板本来就没被用上（`title` 只进过 DTO）；编排任务的正文由平台模板生成 |
| `stages[].closing` | 移到 `flow.stages[]` 上 | 它是「最后一段」的属性，不是类型属性 |
| （无） | 新增 `flow.stages[]` | 阶段序列与白名单；**这一步必须由人写**，平台不猜你今天想要几个阶段 |

**阶段怎么划**：上面的 3 段划分是「与今天最接近」的写法（需求 → 方案+拆解 → 开发），不是唯一答案。划分原则：每段结束时你能说清「这一段产出了什么、下一步该干什么」，因为结算就发生在那里。

### 5.3 形态互斥

v3 不存在派生模式：v2 配置被 R13/R14 拒绝并点名第一个不认识的键；混合配置同样被拒。不存在两条放行链路。

## 6. 接口契约

### 6.1 路由（新增 5 条）

| 方法 | 路径 | 用途 | 谁 |
|---|---|---|---|
| GET | `/v1/stages` | `?project_id=` 列阶段；`?id=` 取单个 | Web、kit |
| POST | `/v1/stages/settle` | 派/重派结算任务（结算落阶段记录，不需审批） | 人 |
| POST | `/v1/stages/advance` | 推进：用阶段上的结算结果完成本阶段、开下一阶段 | 人 |
| POST | `/v1/stages/rollback` | 打回：指定回退目标，建回退任务 | 只有人 |
| POST | `/v1/tasks/cancel` | 取消任务（含作废一张不合适的结算） | 人 |

既有 `GET /v1/tasks` 增一个可选过滤 `?stage_id=`（阶段面板与「按阶段」视图只拉本阶段的任务，避免按项目全量拉+前端分组在上限附近漏数据）。

### 6.2 `/v1/flow`（破坏性变更）

```json
{"default": false, "source": "…", "scheme": 3, "fingerprint": "…",
 "kinds": [
   {"id":1,"name":"requirement","label":"需求","material":"requirement","platform":false},
   {"id":5,"name":"orchestrate","label":"编排","material":"report","platform":true},
   {"id":6,"name":"settle","label":"结算","material":"report","platform":true}],
 "stages": [{"id":1,"name":"intake","label":"立项","closing":false,"kinds":["requirement"]}]}
```

`stages[].kinds` 只含业务类型 name；`kinds[]` 里平台类型带 `platform: true`，客户端据此把它们从「新建任务」下拉里排除。

### 6.3 DTO

- 阶段：`{stage_id, key, label, ordinal, status, kinds:[{id,name,label,material}], handoff_md, issues, settled_at, settled_by, decided_by, done_at, open_tasks, done_tasks, notes}`。`settled_at` / `settled_by` / `decided_by` / `done_at` 供 UI 判断按钮态（推进要求 `settled_at` 非空）；`notes` 是 `notes_json` 展开的时间线。两个**派生字段**（查出来的，不落列）：`settling_task_id`（本阶段未终态的结算任务，非空即「结算在跑」，用于禁用「重新结算」）、`last_settle_task_id`（最后一次已交付的结算任务，用于面板显示「上次用的是哪张」）。不加这两个字段，前端只能从 `notes` 反推，在「结算失败后重派」「多次重新结算」时会给出含糊结论。**没有「当前阶段」字段**：哪一个是当前阶段由 `status=open` 决定，客户端在列表里挑那一条即可（同一时间有且只有一个）。
- 任务：新增 `project_stage_id`、`stage_key`、`stage_label`；`kind`/`kind_label` 对平台任务返回 `orchestrate`/`编排`、`settle`/`结算`，客户端可据此把它们和业务任务分开显示。
- 阶段的 `handoff_md` / `issues`：直接读阶段行（`handoff_md`、`issues_json` 展开成数组）。这就是「结算结果记录在阶段中」的对外表达——一次结算的结果能在阶段对象上一次看全，不必回查结算任务的材料。
- `material_kind`：直接取该任务 kind 的 `material`（平台类型配 `report`），**没有任何派生逻辑**。
- 项目：**不加** `current_stage` 字段。要看当前阶段就读 `/v1/stages?project_id=`，取 `status=open` 的那条——它就是当前阶段。

### 6.4 派单：只派当前阶段

`POST /v1/tasks/claim` 的 SQL 增一条：

```sql
JOIN project_stages ps ON ps.id = t.project_stage_id AND ps.status = 2   -- 只派 open 阶段
JOIN projects p        ON p.id = t.project_id
WHERE t.kind = ? AND t.status = ready AND p.status = open
  AND (t.not_before IS NULL OR t.not_before <= ?)
  AND NOT EXISTS (…依赖未满足…)
```

编排 agent 的 worker 在心跳里声明 `kinds: ["orchestrate","settle"]`，就只会领到这两类任务；它的 `presetByKind` 把这两个 name 映射到最高层 agent 的 preset。**平台不判断谁是最高层，只按 kind 派单。**

### 6.5 鉴权：本期不做

**明确写下来：阶段结算/推进/回退都不做鉴权。** 与人点完成相关的一切判断都靠约定：`decided_by` / `actor` 是人填的自述字段（必填、1–64 字符、不许 `agent:` 前缀，仅用于记录谁做的）。

| 不做 | 为什么 | 以后怎么做 |
|---|---|---|
| 口令 / 账号 / RBAC | 平台当前是单机单用户部署，做鉴权需要账号体系，超出本需求；而**阶段动作只有人在 Web 上点**，agent 侧不提供这些工具 | 一旦要暴露到公网或多用户，先做账号体系，`actor` 从会话取而不是请求体（ADR-0004 U1） |

**残留风险**：任何能访问 API 的人都能推进或回退。这条写进风险表（R3），不藏着——但它是产品的明确取舍，不是遗漏。

### 6.6 错误码

| 场景 | HTTP | code |
|---|---|---|
| 缺字段 / 非法值 / 阶段不存在 | 400 / 404 | `invalid_argument` / `not_found` |
| 手工建平台类型任务（`orchestrate`/`settle`） | 400 | `platform_kind` |
| 阶段不是 `open`（重复点、并发被抢） | 409 | `stage_not_open` |
| 本阶段仍有未完成任务（结算任务与平台任务除外） | 409 | `stage_has_open_cards` |
| 推进时阶段还没有结算结果 | 409 | `settle_required` |
| 结算 JSON 非法或缺 `handoff_md`（`report` 时拒绝） | 409 | `settle_invalid` |
| 对结算任务调通用 `decide` | 409 | `settle_no_review`（结算任务不进评审，交付即完成） |
| 对免审类型（`skipReview: true`，出厂配置里的编排）的任务调 `decide` | 409 | `review_not_required`（本类型交付即完结，approve / reject 都拒；判定顺序先用类型、再看 status，§5.4） |
| 回退目标不是 `done` | 409 | `stage_not_done` |
| 没有 open 阶段时建任务 | 409 | `no_open_stage` |
| 业务 kind 不在当前阶段白名单 | 409 | `kind_not_in_stage` |

### 6.7 幂等与并发

| 动作 | 机制 | 第二次 / 并发 |
|---|---|---|
| 建初始/增量/回退任务 | 由阶段状态转移驱动（0 行即失败），同一转移只成功一次 | 不会重复建 |
| 派结算 | 本阶段已有一张未终态的 `settle` 任务则复用 | 200 返回同一张 |
| 推进 | `UPDATE project_stages SET status=3 … WHERE id=? AND status=2`，再条件开下一阶段（`WHERE status=1`） | RowsAffected=0 → 409 `stage_not_open`；两个请求同时推进只有一个成功，`ux_project_stages_open` 兜住「两个阶段同时 open」 |
| 回退 | `UPDATE project_stages SET status=2 WHERE id=? AND status=3` | RowsAffected=0 → 409 `stage_not_done` |
## 7. 流程（AC3）

所有写路径在 `store.Tx`（单写连接、立即事务）；对象存储 IO 不进事务。

### 7.1 建项目：物化阶段行

```
BEGIN IMMEDIATE
  1. INSERT projects
  2. for i, st := range flow.Stages:
       INSERT project_stages(stage_id=ps_<ULID>, project_id, flow_stage_id=st.ID,
                             stage_key=st.Name, stage_label=st.LabelOrName(),
                             ordinal=i+1, status=(i==0 ? 2 : 1), kinds_json=json(st.KindsIDs),
                             notes_json=json([{action:opened, by:创建人, at:now}]))
  3. 第一阶段 status=2 之后，同一事务里建它的一张初始编排任务（kind=5，模板见 §7.3）
COMMIT
```

### 7.2 建业务任务：白名单 + 归属

```
POST /v1/tasks {project_id, kind, title, …}
  1. resolveKind(kind) → id；id ∈ {5,6} → 400 platform_kind
BEGIN IMMEDIATE
  2. SELECT ps.* FROM project_stages ps JOIN projects p ON p.id=ps.project_id
      WHERE p.project_id=? AND ps.status=2       -- 无行 → 409 no_open_stage
  3. kind ∉ ps.kinds_json → 409 kind_not_in_stage
  4. INSERT tasks(…, project_stage_id=ps.id, kind)
COMMIT
```

### 7.3 阶段变 open：平台建编排任务（初始 / 增量 / 回退）

| 触发 | 正文模板 |
|---|---|
| 上一阶段完成，目标阶段无任务 | **初始**：白名单 + 交接事项 + 「把活建出来」 |
| 上一阶段完成，目标阶段有任务（回退后重新推进） | **增量**：白名单 + 交接事项 + 现有任务清单 + 「逐个判断」 |
| 回退到某阶段 | **回退**：白名单 + 回退理由 + **目标阶段/当前阶段的问题清单** + 现有任务清单 |

三处调用点（建项目、推进、回退）都在**自己的事务里**做两件事，顺序固定：**先条件转移阶段状态，成功了再建编排任务**。反过来先建任务再转移，一旦转移失败就得回滚一张已经存在的任务，多一处出错面。

```
BEGIN IMMEDIATE
  1. UPDATE project_stages SET status=2, update_time=?, notes_json=json_insert(…)
     WHERE id=? AND status=<1|3>                    -- 0 行 → 这一步不该发生（409 / 事务回滚）
  2. INSERT tasks(project_id, project_stage_id=<阶段>, kind=5, status=ready,
                  title=阶段编排：<label>, description_md=<模板>, parent_task_id=NULL, depends_on=[])
COMMIT
```

**为什么不会重复建**：编排任务没有独立的「幂等键」，幂等来自阶段状态机——每一次「阶段变 open」都是一次带条件的 UPDATE（`status=1 → 2` 或 `status=3 → 2`），第二次执行必然 0 行；建任务与它在同一事务里，所以「转移成功」与「有且仅有一张编排任务」是同一件事。`ux_project_stages_open` 在库层再兜一次：两个阶段不可能同时 open。

编排任务的完整生命周期（AC3 的时序闭环）：

| 阶段 | 谁 | 动作 | 状态变化 |
|---|---|---|---|
| 建 | 平台 | 阶段变 open 的同一事务 | `ready` |
| 认领 | 编排 agent（心跳声明 `orchestrate`） | `POST /v1/tasks/claim` | `ready → in_progress`（持租约） |
| 交付 | 编排 agent | `POST /v1/tasks/report`（说明建了哪些任务、为什么） | `in_progress → in_review` |
| 决定 | 人 | `decide approve` / `reject` | `in_review → done` / `→ ready`（`attempt+1`） |
| 失败重试 | 平台 | 租约过期回收；`attempt > max_attempts` | `→ ready` / `→ failed`（人可 `cancel` 重派） |
| 阶段回退 | 人 | 阶段回到 pending，编排任务**不动** | 任务状态不变；回到 open 时再建一张增量编排任务 |

最后一行是设计取舍：回退**不去改历史编排任务的状态**（它们是那一段发生过的事），而是让下一次进入阶段时新建一张增量编排任务，正文里带上现有任务清单。

模板骨架（三处数据不同）：

```markdown
# 阶段编排：{阶段名}（第 {ordinal}/{total} 阶段）

可用任务类型（白名单）：{kind_label}({kind_name}), …

上游给的说明：
> {上一阶段结算产出的交接事项；回退时为问题清单}

本阶段现有任务：{逐条 task_id、标题、kind_label、status；为空写「无」}

你要做的：
1. 现有任务为空 → 按说明与本阶段职责，用 echuan_task_create 把该干的活建出来；
2. 现有任务不为空 → 逐条判断是否受上游变更影响；受影响就在本阶段建新任务调整，不要删已完成的任务；
3. 不要建其它阶段的任务，不要建平台类型任务；
4. 交付一份说明：建了/调整了哪些任务、为什么、还差什么。
```

### 7.4 结算：派任务 → 交付即落阶段（不审批）

```
POST /v1/stages/settle {stage_id, actor}
  1. body 校验（400）
BEGIN IMMEDIATE
  2. 取阶段 + 项目      -- 404；project closed → 409 project_closed
  3. 阶段 status <> 2    -- → 409 stage_not_open
  4. 已有未终态的结算任务（本阶段、kind=6）→ 200 返回它（幂等，不重复派）
  5. 本阶段未完成的**业务**任务（kind NOT IN (5,6)）> 0 → 409 stage_has_open_cards
     说明：一般等于「活还没干完」，先把业务任务做完再来结算；人若只想看看进展，可以建一张普通任务承载，不必结算
  6. INSERT tasks(project_stage_id=阶段, kind=6, title=阶段结算：<label>, description_md=<结算模板>)
     notes_json += {action: settle, settle: <新任务>, by: actor, at}
COMMIT
201 {settle_task_id}
```

**结算任务交付时的特殊路径**（`POST /v1/tasks/report`）：

```
report(settle 任务)
  1. 租约校验（现状不变：必须 in_progress 且 lease 匹配）
  2. 建 material 附件（现状不变，material_kind=report）
  3. 解析交付正文为 JSON；缺 handoff_md / issues 结构非法 → 409 settle_invalid
     issues[] 每条 = {stage, detail}：stage 可写阶段 key / label / 序号（平台解析成 stage_key 落库），
     detail 是一句话；stage 解析不到本项目任一阶段 → 409 settle_invalid，消息列出可选阶段
     —— 失败时任务**仍是 in_progress**、租约还在，agent 修好正文可以直接重交（不用重新领任务）
  4. 同一事务：写阶段行 handoff_md / issues_json / settled_at / settled_by
               结算任务 → done（不写 gate_decisions：结算不是评审）
               notes_json += {action: settled, settle: <任务>, at}
COMMIT
200 <任务 DTO>（status=done）
```

这就是「结算结果进阶段记录」的落点：**一份结果、一个位置（阶段行）**，任务本身只是产出它的过程。

**重新结算**：阶段上已经有结果、人还想再来一次，就再调一次 `settle`——第 4 步只复用**未终态**的那张，已 `done`/已 `failed` 的不会复用，所以会建一张新的；新结果交付时覆盖阶段行（`settled_at` 更新），旧结果仍留在旧任务的交付物里可追溯。不做「驳回结算」：那等于给结算引入第二套评审语义。

**结算任务失败**：租约过期回收、`attempt > max_attempts` → `failed`。人再点一次 `settle` 就是重派；阶段行上仍是上一次成功的结果（或 `settled_at` 为空），推进按钮的态因此不会因为一次失败而变得含糊。

### 7.5 推进：人看完结算后做决定

```
POST /v1/stages/advance {stage_id, actor}
  1. body 校验（400）
BEGIN IMMEDIATE
  2. 取阶段：status<>2 → 409 stage_not_open
  3. settled_at IS NULL → 409 settle_required（先结算，再决定）
  4. 本阶段未完成的业务任务（kind NOT IN (5,6)）> 0 → 409 stage_has_open_cards
  5. UPDATE project_stages SET status=3, decided_by=?, done_at=?, update_time=?   -- decided_by = actor
       notes_json=json_insert(notes_json,'$[#]', json(?))   -- {action: advance, settle, task, by, at}
     WHERE id=? AND status=2                                -- 0 行 → 409 stage_not_open
  6. 取下一阶段：无 → next=null
     有 → UPDATE project_stages SET status=2 WHERE id=? AND status=1（0 行 → 409）
          建下一阶段的编排任务（初始/增量，看该阶段有没有任务）
COMMIT
200 {stage, next_stage, created_task_id}
```

**为什么「推进」不再带结算参数**：结算结果已经在阶段行上，推进只是人对着它按下的决定。这样一次「推进」不可能引用到另一份结算，也不需要「审核结算任务」这个动作。

### 7.6 回退：人看完结算后做另一个决定

```
POST /v1/stages/rollback {target_stage_id, actor, reason?}
  1. body 校验（400）
BEGIN IMMEDIATE
  2. target 属于本项目且 status=3（done）→ 否则 404 / 409 stage_not_done
  3. UPDATE project_stages SET status=2, update_time=? WHERE id=? AND status=3   -- 0 行 → 409 stage_not_done
  4. UPDATE project_stages SET status=1, update_time=?
      WHERE project_id=? AND ordinal>? AND status IN (2,3)      -- 下游动过的阶段一律退回 pending（含原来 open 的那一个）
  5. 在 target 建回退编排任务（kind=5）：正文 = 回退理由 + issues_json 里归属该阶段的条目
  6. notes_json 追加：target ← {action: rollback, reason, suspended, task}；下游各阶段 ← {action: suspended, cause}
COMMIT
200 {stage, suspended:[…], created_task_id}
```

**回退不需要结算**：人可以在没结算的情况下直接回退（例如目标已经很明显），`reason` 就是唯一依据；有结算时优先用 `issues_json` 里归属该阶段的条目——那是 agent 整理过的、带阶段归属的问题清单。

**回退不需要「当前阶段」这个概念**：动作只依赖「谁是目标」与「谁的 ordinal 更大」。所以最后一个阶段已经 done、项目还没关时，人照样能退回任意一个 done 阶段（这也是不存当前阶段指针的另一处收益）。

### 7.7 编排任务与结算任务的终态

| 类型 | 终态 |
|---|---|
| `orchestrate` | 人 `decide approve/reject`（看它把活安排得对不对；reject 回 ready 重来） |
| `settle` | **交付即 `done`**（平台在 report 事务里落阶段记录）；不进 `in_review`、不写 `gate_decisions`；对它调 `decide` → 409 `settle_no_review` |

### 7.8 阶段完成时仍有未完成任务

**阻止业务任务，忽略平台任务**：未完成 = `status IN (pending, ready, in_progress, in_review)` 且 `kind NOT IN (5,6)`。理由：编排任务在阶段内长期存在是正常的（它自己也会被 `decide` 结束），结算任务更不可能阻塞自己。错误 `409 stage_has_open_cards`，detail 列任务号。不给 force；人的出口是 `POST /v1/tasks/cancel`。

### 7.9 派单：只派当前阶段

`claim` 的 SQL 增一条 join 条件：`JOIN project_stages ps ON ps.id = t.project_stage_id AND ps.status = 2`。回退后下游阶段退回 `pending`，其任务自然领不到——不需要「挂起」状态。

### 7.10 最后阶段与项目关闭

最后阶段完成：`next_stage=null`，项目仍 open、没有 open 阶段；建任务 → 409 `no_open_stage`；看板提示可关闭。不自动关闭项目（关闭会 force-cancel 任务）。关闭不改阶段状态，reopen 原样恢复。
## 8. 观测与审计（问题 8）

### 8.1 原则

1. 阶段动作的审计在**阶段自己的** `project_stages.notes_json`（append-only 数组，应用层只追加，永不修改/删除历史项）。
2. 任务事实仍在 `task_events`；阶段事实不进 `gate_decisions`（后者按 task_id 键、语义是任务级评审）。
3. **平台任务靠 kind 就能查**：`kind IN (5,6)`，不需要反查列、不需要额外索引。

### 8.2 阶段动作流水（`notes_json` 一条）

```json
{"at":"2026-11-26T…","action":"opened","by":"zhang","task":"t_01J…"}
{"at":"…","action":"settle","by":"zhang","settle":"t_01J…"}
{"at":"…","action":"advance","by":"zhang","settle":"t_01J…","task":"t_01J…"}
{"at":"…","action":"rollback","by":"zhang","reason":"并发口径不一致","suspended":[2,3],"task":"t_01J…"}
{"at":"…","action":"suspended","by":"zhang","from":"方案","from_key":"solution"}
```

| action | 含义 | 关键字段 |
|---|---|---|
| `opened` | 阶段变 open（首次或重新进入）并建了初始/增量/回退编排任务 | `task` |
| `settle` | 派了结算任务 | `settle` |
| `settled` | 结算交付、结果落进阶段行 | `settle` |
| `advance` | 人决定推进、阶段完成 | `settle`, `task`（下一阶段任务） |
| `rollback` | 本阶段是回退的目标 | `task`（回退编排任务）, `suspended` |
| `suspended` | 本阶段因上游回退退回 pending | `from`（被谁退回，写阶段 label；`from_key` 同时给） |

每条都带 `at` / `by`（`by` 是自述字符串，不做校验，见 §6.5）。

### 8.3 日志

| 时机 | 行 | 字段 |
|---|---|---|
| 启动 | `flow chain loaded` | kinds（含 platform 标记）、stages、fingerprint、scheme=3 |
| 启动 | `stage rows ready` | projects、stages、elapsed_ms（空库上为 0） |
| 启动 | 哨兵 WARN、**`orchestrator worker missing`** | 见 §10.2 R1 |
| 进入阶段 | `stage entered` | project、stage、task、kind=orchestrate |
| 派结算 | `stage settling` | project、stage、settle_task、actor |
| 结算落库 | `stage settled` | project、stage、settle_task、issues_count |
| 推进 | `stage advanced` | project、stage、next_stage、created_task、by |
| 回退 | `stage rolled back` | project、stage、target、suspended、settle_task、task、actor |

`orchestrator worker missing` 是本方案唯一的单点依赖告警：没有任何 worker 声明 `orchestrate`（或 `settle`）时打出，阶段进入后会停在「一张 ready 的编排任务」。

### 8.4 对账 SQL

```sql
-- A. 一个项目的 open 阶段至多一个（唯一索引应已保证；不一致就是 bug）
SELECT project_id, COUNT(*) FROM project_stages WHERE status = 2 GROUP BY project_id HAVING COUNT(*) > 1;

-- B. 当前阶段还有未完成的业务任务（推进前应清零；平台任务不算）
SELECT ps.project_id, ps.ordinal, COUNT(*)
  FROM tasks t JOIN project_stages ps ON ps.id = t.project_stage_id
 WHERE ps.status = 2 AND t.kind NOT IN (5,6) AND t.status IN (1,2,3,4)
 GROUP BY ps.project_id, ps.ordinal;

-- C. 平台任务积压（编排 agent 在忙什么）
SELECT kind, status, COUNT(*) FROM tasks WHERE kind IN (5,6) GROUP BY kind, status;

-- D. 结算审核走向（衡量编排 agent 的结算质量）
SELECT n.value->>'action' AS action, COUNT(*)
  FROM project_stages ps, json_each(ps.notes_json) n
 WHERE n.value->>'action' IN ('settle','advance','rollback') GROUP BY 1;

-- E. 阶段状态分布与「已结算未推进」的滞留阶段
SELECT status, COUNT(*) FROM project_stages GROUP BY 1;
SELECT project_id, stage_key, settled_at FROM project_stages
 WHERE status = 2 AND settled_at IS NOT NULL;

-- F. 结算结果是否落库（抽查最近完成的阶段）
SELECT stage_key, status, decided_by, done_at, substr(handoff_md,1,40) AS handoff_head, issues_json
  FROM project_stages ORDER BY id DESC LIMIT 20;

-- G. 无阶段任务的守卫 + 某项目的阶段分布
SELECT COUNT(*) FROM tasks WHERE project_stage_id IS NULL;   -- 正常应为 0
SELECT ordinal, status, COUNT(*) FROM project_stages WHERE project_id = ? GROUP BY 1,2;
```

### 8.5 UI：阶段是主界面，任务是它的内容

**阶段条（看板页头）**：按 `ordinal` 横向排开每个阶段——`label`、状态徽标、该阶段未完成业务任务数。`status=open` 的那一条高亮，它就是当前阶段（不需要后端给指针）。

徽标有四态，但**数据库只有三态**：待开始 / 进行中 / 已完成来自 `status`，第四态「已退回」是前端派生——`status = pending` 且 `notes` 里有 `suspended` 条目。这一条派生规则写死在前端 `lib/stage.ts`，不新增状态值。

**阶段详情面板**（点阶段条任意一条打开）：

| 区块 | 内容 | 按钮 |
|---|---|---|
| 结算结果 | `handoff_md`（交接事项，markdown 渲染）、`issues` 列表（每条带归属阶段与详情）、`settled_at` | 没有结算时显示「尚未结算」 |
| 决定 | 一句提示：这一段做完了吗？往下走还是回去改？ | **推进**（`POST /v1/stages/advance`）、**回退**（弹层选目标阶段 + 理由） |
| 重算 | 最后一次结算是什么时候、用的哪张任务 | **重新结算**（`POST /v1/stages/settle`，覆盖结果） |
| 时间线 | `notes_json` 展开（谁在什么时候结算/推进/被退回） | — |
| 任务 | 本阶段的业务任务列表（按状态分组） | 新建任务（kind 下拉 = 本阶段白名单） |

**关键规则（前端）**：推进按钮只有在 `status=open` 且 `settled_at` 非空时可点；没有结算时按钮置灰并提示「先结算」。回退按钮在 `status=open/done` 时可用（目标阶段从 done 的阶段里选）。

**任务条**：平台任务（`kind` = `orchestrate`/`settle`）显示「编排 / 结算」徽标，与业务任务视觉分开；它们不阻塞阶段推进，所以阶段详情里单独一栏「编排过程」，不混进业务任务清单。

## 9. 部署、回滚与兼容（AC4）

### 9.1 发布物

| 项 | 变化 |
|---|---|
| 镜像 | 新 tag（含 0004 与阶段层） |
| 配置 | 必须换 v3 |
| **agent 侧** | **必须有一个声明 `orchestrate` 与 `settle` 的 worker（编排 agent）**，并在 `presetByKind` 给这两个 name 配 preset |
| kit | 0.8.0 → **0.9.0** |
| 库 | **清空数据** + 0004（建阶段表 + 任务加列 + 删单活跃索引/列）；**没有回填** |

发布前：`scripts/backup.sh` 打 `state.db` 与 `objects/` 快照——唯一的回滚凭据。

### 9.2 顺序（含清库）

```
1. 停服（docker compose stop echuan）
2. 备份（可选，但建议）：scripts/backup.sh —— 清库之后唯一的回滚凭据
3. 清空数据：删 /data/state.db（或 scripts/reset-data.sh）
4. 换 v3 配置；先起编排 agent 的 worker（声明 orchestrate/settle），再换平台镜像
5. 平台启动：空库上跑 0004 → 哨兵 → 监听
6. 冒烟：/readyz；/v1/flow 含 platform 类型；建产品 → 建项目 → /v1/stages 阶段行齐备且恰好一个 open
7. 升 kit 0.9.0；确认 echuan_stage_list 两段渲染、编排 agent 心跳声明两个 kind
8. 人在 Web 上重建需要的项目（旧项目不存在了）
```

清库是**必须**的一步，不是可选：新 schema 下 `tasks.project_stage_id` 没有阶段的手工数据毫无意义，旧任务也不会被派单（`claim` 要求所属阶段 `status=open`）。留着它们只会让看板出现一堆僵尸任务。

### 9.3 回滚

| 组合 | 结果 |
|---|---|
| 旧镜像 + v3 配置 | 启动失败：R13/R14 报未知字段 |
| 新镜像 + v2 配置 | 启动失败：R14 报 `flow: unknown field derive` |
| 旧镜像 + 新库（空库） | 能启动：旧代码不读 `project_stages`，但旧 schema 的 `tasks` 已被改成新结构 → `no such column: kind_parallel` → 启动失败。所以回滚必须连库一起退 |

回滚 = **恢复第 2 步的库快照** + 换回上一镜像 + 换回 v2 配置。**没有快照就没有回滚**——清库已经把旧数据删了，这是「存量数据不管」的必然代价（ADR 决策 12、E7）。

### 9.4 不可回滚判据（写死）

1. **清库那一刻起，旧数据不可恢复**（除非第 2 步打了快照）。这是不可逆点，放在发布清单的第一步。
2. 0004 一旦提交，结构层不可原地降级：旧二进制要 `kind_parallel`，已删列 → `no such column`。
3. 空库重建之后，业务上的「回滚」只剩「回到快照重来」，没有第三选项。

### 9.5 兼容矩阵

| 组合 | 心跳与派单 | 建任务 | `echuan_stage_list` | 结论 |
|---|---|---|---|---|
| kit 0.8.0 + 新平台 | 正常 | 正常（可能撞白名单 409） | 把阶段名当任务类型名渲染 | 只允许存在于升级窗口 |
| kit 0.9.0 + 新平台 | 正常 | 正常 | 正常 | 目标态 |
| kit 0.9.0 + 旧平台 | 正常 | 正常 | 老形状缺 kinds，渲染降级 | 安全（只读） |

## 10. 交付配套

### 10.1 测试策略

| 层 | 位置 | 测什么 |
|---|---|---|
| 配置 | `internal/platform/flow_*_test.go` | R1–R17 表驱动；用 id 5/6 或 name `orchestrate`/`settle` 写进 kinds → 拒绝；把平台类型写进 stage `kinds` → 拒绝；每个被删的 v2 键各一条拒绝用例 |
| 迁移 | `internal/store/migrate_0004_test.go` | §4.6 的 M1–M6（空库结构、幂等、唯一索引、条件更新、平台类型、空库全流程） |
| 存储 | `store/v3/stage_test.go` | 阶段行 CRUD、条件更新（状态机只成功一次）、`ux_project_stages_open` 并发、派单过滤（只派 open 阶段） |
| 应用 | `app/v3/stage_test.go` | 四类平台任务的建任务与正文、结算 JSON 解析与落库、推进、回退 |
| 接口 | `api/v3_stage_api_test.go` | 200/201 语义、`platform_kind` 400、`stage_not_open`/`settle_required`/`stage_has_open_cards` 等 409、DTO 的 kind 三件套 |
| Web | `web` | 阶段条、「先结算」置灰与可点两态、回退弹层、平台任务徽标 |
| kit | `kit/tests/*` | `presetByKind` 含 orchestrate/settle、`echuan_stage_list` 两段、`echuan_task_create` 拒绝平台类型 |
| e2e | `scripts/e2e-worker.sh` | 起两个 worker（业务 + 编排）→ 建项目 → 编排任务建首任务 → 交付 → 评审通过 → 人点结算 → 编排 agent 交结算 JSON（落阶段行）→ 人点推进 → 下一阶段编排任务 → 建任务 → 人点回退 → 回退编排任务 → 再结算 → 再推进 |

必测行为：

- **平台类型不可手工建**：`POST /v1/tasks {kind:"orchestrate"}` → 400 `platform_kind`；`{kind:"settle"}` 同。
- **平台类型只由平台建**：进入阶段后恰好一张 `orchestrate`（`project_stage_id` = 该阶段）；人点完成恰好一张 `settle`。
- **派单隔离**：只声明业务 kinds 的 worker claim `orchestrate` → 204 无活；声明了的 → 领到。
- **结算**：`POST /v1/stages/settle` 建一张 `settle` 任务（重复调用复用未终态那张）；有未完成业务任务时 409 `stage_has_open_cards`。
- **结算交付落库**：agent `report` 一张 `settle` 任务 → 阶段行 `handoff_md`/`issues_json`/`settled_at` 被写入、任务直接 `done`、**不写 `gate_decisions`、不进 `in_review`**；JSON 非法 → 409 `settle_invalid` 且任务仍 `in_progress`（租约还在，可直接重交）。
- **推进**：未结算 → 409 `settle_required`；已结算 → 200、阶段 done、下一阶段 open 且 `orchestrate` +1；重复推进 409。
- **状态机条件更新**：把阶段改成 `done` 后再调完成 → 409；两个并发完成只有一个成功（`ux_project_stages_open` 兜底）。
- **阻断**：业务任务未完成 → 409；只有平台任务未完成（例如编排任务还在 `ready`）→ **不阻塞**（`kind IN (5,6)` 排除）。这一点要单测。
- **结算不审批**：对 `settle` 调 `decide` → 409 `settle_no_review`；`settle` 任务从不出现 `in_review` 状态。
- **事务性**：结算落库事务注入失败 → 阶段行未改、任务仍 `in_progress`；推进事务注入失败 → 阶段仍 open、下一阶段没动、`notes_json` 无新增。
- **回退**：目标 done→open、下游到过的 → pending、结算 cancelled、建一张 `orchestrate`（回退模板，正文含问题清单）；重复回退 409。
- **继续不是重来**：回退与再入全程，下游已有任务的 `task_id`/`status`/`update_time` 不变。
- **迁移**：§4.6 的 M1–M6（空库上的结构、索引、条件更新、平台类型）。

### 10.2 既有资产同步（问题 9）与风险

| 文件 | 改成什么 |
|---|---|
| `kit/package.json` | 0.8.0 → **0.9.0** |
| `kit/src/v3-types.ts` | `V3TaskKind` 仍是 `string`；`V3Task` 增 `project_stage_id`/`stage_key`/`stage_label`；`V3Flow.kinds[]` 增 `platform: boolean`；新增 `V3Stage`（阶段行：`stage_id/key/label/ordinal/status/kinds/handoff_md/issues/...`）；**`V3Project` 不加 `current_stage`**——当前阶段由 `listV3Stages` 里 `status==='open'` 的那条决定 |
| `kit/src/config.ts` | **`presetByKind` 必须加两条**：`orchestrate → <编排 agent preset>`、`settle → <同>`；心跳 `kinds` 因此包含它们（kinds 是 presetByKind 的派生值，现有的机制不用改） |
| `kit/src/tools/v3.ts` | `echuan_stage_list` 改「配置两表」，`kinds` 段标出 `platform`；新增只读 `echuan_project_stage_list`；`echuan_task_create` 的 kind 说明里加一句「不能是 orchestrate/settle，那是平台类型」 |
| `kit/src/tools/render.ts` | 阶段清单两段；任务渲染加所属阶段与平台类型徽标 |
| `kit/README.md` | 新增「编排 agent」一节：它是**必须存在的一个 worker**，声明 `orchestrate` 与 `settle`，负责阶段进入时安排任务、阶段完成时结算；缺了它阶段会卡住 |
| `kit/src/assets/echuan-task-execution.md` | 新增三段：① 四级实体与两类任务类型；② **编排任务协议**（领到 `orchestrate` 时：读懂上游说明与现有任务 → 用 `echuan_task_create` 建业务任务 → 交说明，不写业务交付物）；③ **结算任务协议**（领到 `settle` 时：汇总本阶段任务与产物 → 交 JSON `handoff_md` + `issues[]`，`issues[].stage` 写问题归属阶段，不替人做决定） |
| `docs/worker-ops.md` | approve 不再派生；新增「编排 agent 与阶段推进」一节（两个平台类型、结算→落阶段的路径、推进/回退、§8.4 对账 SQL、`orchestrator worker missing` 告警的处置）；删掉与口令相关的段落 |
| `README.md` / `AGENTS.md` | flow 段重写；核心概念加「阶段」与「编排 agent」；`internal/platform` 描述改 R1–R17；数据不变式加「一个项目一个 open 阶段」「只派当前阶段任务」「平台类型不可手建」 |
| `migrations/README.md` | 版本表加 0004（ALTER 而非重建）；列与索引说明；任务类型 5/6 的平台语义；无 down SQL |
| `api/openapi.yaml` | `/v1/flow` 增 platform 字段；新增 5 条路径（202/200）；错误码补 `platform_kind`/`settle_*`/`stage_*`/`no_open_stage`/`kind_not_in_stage` |
| `configs/*.yaml`、`scripts/e2e-worker.sh` | 换 v3 配置；脚本起两个 worker（业务 + 编排） |
| `web/src` | **新增阶段交互**：`StageBar`（阶段条，open 高亮、未完成业务任务数）、`StageDetailPanel`（结算结果：交接事项 + 问题清单 + 结算时间；推进/回退/重新结算三个动作；时间线；本阶段业务任务）、`RollbackDialog`（选目标阶段 + 理由）；平台任务徽标；新建任务弹层 kind 下拉过滤 platform 类型；任务详情加阶段记录页签。**阶段推进的界面主入口就在这里——不在任务上做** |

**#194 的「预建任务」skill**：本仓库不存在（grep 0 命中）；本期不新增——它的意图（提前把全流程任务建好）与阶段闸门冲突，替代物就是编排任务协议。

| # | 风险 | 缓解 |
|---|---|---|
| R1 | **没有编排 agent** → 进入阶段后没人安排任务，阶段卡住。这是本方案唯一的单点 | 启动 WARN `orchestrator worker missing`；看板可见（该阶段只有一张 ready 的编排任务）；人可手工建业务任务兜底；kit README 与本方案都把「必须有一个声明 orchestrate/settle 的 worker」写成部署前提 |
| R2 | kit 0.8.0 与新平台同窗口期把阶段名当任务类型名渲染 | 窗口 ≤1 个工作日；平台 409 列可用类型；发布说明写死先升 kit |
| R3 | **无鉴权**：任何能访问 API 的人都能结算、推进或回退 | 明确的产品取舍（单机部署、动作只在 Web 上发生）；流水记 `decided_by`/`actor` 供追溯；上公网前先做账号体系（U1） |
| R4 | 编排 agent 一次只持一张任务，阶段推进可能排队 | 编排任务很轻（建任务/汇总）；必要时多起一个声明同样 kinds 的 worker（U7） |
| R5 | 回退后下游退回 `pending`，其历史任务暂停派发 | 期望行为；阶段条标「已退回」，恢复后自动可领 |
| R6 | 编排 agent 忙（一个 worker 只持一张任务），阶段推进排队 | 编排任务本身很轻（建任务/汇总），量小；必要时多起一个声明同样 kinds 的 worker |
| R7 | 结算质量取决于编排 agent | 审核是人的动作，打回重派；结算通过率可观测（§8.4 查询 E） |

### 10.3 未决

| # | 项 | 谁定 | 缺什么 |
|---|---|---|---|
| U1 | 写权限边界（账号体系、谁能推进哪个项目） | OWNER + CTO | 用户模型与部署形态 |
| U2 | 业务任务类型能否跨阶段复用 | CTO | 真实需求证据（ADR E1） |
| U3 | 并行阶段 | CTO | 另立 ADR |
| U4 | 最后阶段完成是否自动关项目 | OWNER | 实测频率 |
| U5 | #194 编排 skill 是否在 DSH 侧存在 | CTO（DSH 侧） | DSH 仓库证据 |
| U6 | 平台类型用内置 id 5/6，还是做成可配置保留 id | CTO | 是否有部署需要不同的 5/6（当前判断：不需要） |
| U7 | 编排 agent 是否需要「一次处理多个阶段」的能力（现在一次一张任务） | OWNER | 试运行后排队时长 |

### 10.4 验收口径对照

| AC | 位置 |
|---|---|
| AC1 数据模型可落地（表/列/索引/约束/迁移 0004 + 存量处置 + 迁移测试） | §4.1–4.6 |
| AC2 配置契约 v3 完整（字段表 + R 规则 + 从今天的 yaml 到 v3 的对照） | §5.1–5.4 |
| AC3 编排/结算任务时序闭环（建/认领/交付/决定/失败重试、事务边界、幂等键） | §7.1–7.10、§6.7 |
| AC4 回滚可执行（迁移/镜像/配置三者一起退，不可回滚判据） | §9.2–9.5 |
| AC5 ADR 合格（选项/代价/退出条件/与 ADR-0003 的取代关系） | 附录 A |
| AC6 存量项目的行为变化（点名 `echuan-2`） | §10.5（清空，不做归位） |
| 问题 1–9 逐条结论 | §2 |

### 10.5 存量数据：上线后旧项目去哪了（AC6）

**结论：旧项目不再存在。** 升级步骤里清库（§9.2 第 3 步），所以 `echuan-2` 这个项目、它下面的任务、评审记录、素材元数据全部消失——不是迁移、不是归位，是清空。

| 你可能会问 | 答案 |
|---|---|
| 未验收的任务怎么办？ | 跟着库一起没了。真要保住，升级前在旧平台上把该验收的验收掉，或在 Web 上把结论抄下来 |
| 已派生的任务怎么办？ | 没了。派生引擎同时被删，之后也不会再有这种任务 |
| 正在跑的阶段怎么办？ | 旧平台没有阶段概念，所以没有「在飞阶段」；新平台上按配置重新建项目、重新走 |
| 素材文件（`objects/`）呢？ | 库清空后素材元数据没了，对象文件成为孤儿。要么一起清（`scripts/reset-data.sh` 默认连 `objects/` 一起清），要么手工保留但平台看不到 |
| 能不能只清一部分？ | 不建议。半清状态既没有阶段归属也没有历史，只会让看板出现僵尸任务 |

这不是遗漏：OWNER 的取舍是「存量数据不管，直接清空」。方案因此**没有任何归位/回填代码**（§4.5），ADR 里记为决策 12，代价与不可逆点写在 §9.3/§9.4。
