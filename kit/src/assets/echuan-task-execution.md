# 驿传工作项协议

本文只描述驿传平台的工作项规则：字段含义、状态流转、租约归属、报告契约、门禁红线。
「谁来做、怎么做、什么时候派发」不属于本文——由各领域角色自己的规范决定。

## 1. 工作项是什么

- 工作项来自 `/v1/tasks/claim` 领卡，或 Worker 心跳投递到会话的派单消息；两者字段相同。
- `task_id` / `lease_id` / `project_id` / `material_id` 只能来自派单消息或平台回包，禁止编造。
- `kind` 决定交付物形态：

| kind | 交付物 | 说明 |
| --- | --- | --- |
| `requirement` | 需求正文（Markdown） | 平台落成需求资料 |
| `design` | 技术方案正文（Markdown） | 平台落成方案资料 |
| `breakdown` | `{"items":[...]}` 计划 JSON | 平台按计划生成 N 条 dev 任务 |
| `dev` | 代码交付 + 报告 | 实现与验证方式由领域规范定义 |
| `orchestrate` | 说明（Markdown）：建了 / 调整了哪些任务、为什么 | 平台任务类型，见 §3 |
| `settle` | 结算 JSON：`{"handoff_md","issues":[…]}` | 平台任务类型，见 §4 |

- 阶段卡（`requirement` / `design` / `breakdown`）不产生代码交付物。
- 一张卡对应一次交付：交付后等平台结论；要补交产出物就在审核中不带 `lease_id` 重交（§7），不要用旧 `lease_id` 提交。
- 能领到哪几类由 worker 心跳声明的 `kinds` 决定：没声明的类型平台答 204，不是错误。

## 2. 四级实体与两类任务类型

实体只有四层，从大到小：**产品 → 项目 → 阶段 → 任务**。

- **项目**是容器：一个项目=一次交付，状态只有 `open` / `closed`。
- **阶段**是项目里的一段（立项、方案、实施……），三态：`pending`（没到）/ `open`（当前）/ `done`（人已决定完成）。
  一个项目同一时刻**只有一个** `open` 阶段；没有「当前阶段」字段，看 `status=open` 那一条就是它。
- **任务**必须属于某个阶段（`project_stage_id` / `stage_key` / `stage_label`），只能落在**该阶段的白名单**里。

任务分两类，区别是**谁建、谁领**：

| 类别 | 例子 | 谁建 | 能手工建吗 | 终态 |
| --- | --- | --- | --- | --- |
| 业务类型 | `requirement` / `design` / `dev` 等 | agent（`echuan_task_create`） | 能，且必须在该阶段白名单里 | 人验收后 `done` |
| 平台类型 | `orchestrate`（编排）/ `settle`（结算） | **只有平台**（阶段转移时） | **不能**（本地就拒，平台也 400） | 编排：人 decide；结算：交付即 `done` |

- 查白名单与阶段顺序用 `echuan_stage_list`（`GET /v1/flow` 的两段：任务类型 + 阶段序列）；
  查某项目的阶段行与结算结果用 `echuan_project_stage_list`（`GET /v1/stages`）。
- 建任务前先确认：这个 kind 在**当前 open 阶段**的白名单里。不在就是 409 `kind_not_in_stage`。
- 阶段当前能不能推进、结算结果是什么，是**人的决定**，agent 不碰：不调推进/回退，也不替人写「已通过」。

## 3. 编排任务协议（领到 `orchestrate`）

平台在**阶段进入时**（项目起步 / 上一阶段完成 / 回退）自动建一张编排任务，派给声明了 `orchestrate` 的 worker。
它问的不是「把这段活干完」，而是「这一段该干哪些活」。

任务正文已经给了你需要的一切：

- **白名单**：本阶段能建哪些业务类型（`可用任务类型（白名单）：…`）。
- **上游说明**：上一阶段结算产出的交接事项（`handoff_md`）；回退时是回退理由 + 问题清单。
- **本阶段现有任务**：逐条 task_id / 标题 / 类型 / 状态；为空说明这是首次进入。

做法：

1. 先读正文，再按需补事实：阶段与白名单核对用 `echuan_stage_list`；现有任务用 `echuan_task_list`（按 `project_id`，必要时加 `kind`）；上游正文用 `echuan_material_get`。
2. 现有任务**为空** → 按上游说明与阶段职责，用 `echuan_task_create` 把该干的活建出来：一条任务一件可验收的事，标题写清产出物，`description_md` 写判断标准；有先后顺序就写 `depends_on`，否则按并行派发。
3. 现有任务**不为空** → 逐条判断是否受上游变更影响：受影响就**新建**调整任务（`depends_on` 指向受影响的旧任务），不要删已完成的任务，也不要改动别人在跑的任务。
4. 只用白名单里的业务类型；**不要建 `orchestrate` / `settle`**（平台类型，本地会拒），也不要建其它阶段的任务。
5. 交付用 `echuan_task_report`，`summary_md` 写**说明**而不是业务交付物：建了（或调整了）哪些任务、每条为什么、还差什么、哪些判断需要人确认。
6. 交付后任务进 `in_review`，等人 decide。被驳回时任务回 `ready`、租约已释放：按 `reason` 只补被指出的那部分，重新领卡后再交付。**例外**：若该类型配置 `skipReview: true`，平台收到报告后直接记 `done`（不进入 `in_review`，不需要人 decide）——以 report 回包的 `status` 为准。

## 4. 结算任务协议（领到 `settle`）

人点「结算」时平台建一张结算任务，**交付即 `done`，不进评审**：它不是交付物，是编排 agent 写给阶段的一段记录。
它问的是「这一段产出了什么、还有哪些问题」，不是「这段能不能过」。

做法：

1. 汇总本阶段的**全部任务与产物**：`echuan_task_list`（`project_id` + 本阶段）拿清单与状态，逐条 `echuan_task_get` 看结论，需要正文时 `echuan_material_get`。
2. 交付正文是一段**JSON**（用 `echuan_task_report` 的 `summary_md`，素材类别由平台裁定为 `report`）：

   ```json
   {"handoff_md":"下一阶段需要知道的交接事项（Markdown）","issues":[{"stage":"design","detail":"一句话问题"}]}
   ```

   - `handoff_md`：**必填**，写给下一阶段（或回退目标）的人与 agent：定了什么、边界在哪、下一步的前提是什么。没有交接事项就写「本阶段无交接事项」。
   - `issues`：可以为空数组；每条 `{"stage","detail"}`，`stage` 写**问题归属阶段**（阶段 key / label / 序号都认），`detail` 一句话。只写真实问题，不写表扬。
3. `issues[].stage` 解析不到本项目任一阶段、或 `handoff_md` 缺失 / JSON 结构非法 → **409 `settle_invalid`**，消息里列出可选阶段；此时任务**仍是 `in_progress`**、租约还在，改好正文用**同一个 `lease_id`** 重交，不要重新领任务。
4. **不替人做决定**：不写「建议通过 / 可以推进」当结论，不推进、不回退、不改任务状态，也不建新任务（要补活就在编排任务里做）。
5. 交付成功后阶段行上立刻有 `handoff_md` / `issues` / `settled_at`，人据此决定推进或回退；同一阶段再点一次结算会覆盖阶段行上的结果。

## 5. 字段与状态

状态只由平台产生：`pending` → `in_progress` → `in_review` → `done` / `cancelled`。
Agent 不改状态、不取消任务，也不得**自行**调整优先级（不拿 `priority` 插队、不改排序口径）；按评审人 / 用户的明确要求改内容字段时是唯一的例外：`priority` 与 `title` / `description_md` / `context_md` 同门禁（`pending` / `ready` / `in_review` 可改，`in_progress` 与终态 409，见下条）。

- `status` / `attempt` / `max_attempts`：尝试次数接近上限时不要整卡重写。
- 审核中（`in_review`）的卡可以改内容字段：`title` / `description_md` / `context_md` / `priority`（`echuan_task_update`）；`in_progress`（持卡期间）与终态（`done` / `failed` / `cancelled`）平台一律 409，别等「驳回」才改。
- `rework=true` 或 `reason` 非空：上一版被驳回，本次只改该原因。
- `description_md` / `context_md`：任务正文与上下文；需要项目或物料全文时用只读工具取，不靠标题猜。
- `inputs` / `upstream`：上游产物只给 `material_id`，正文按需 `echuan_material_get`。

## 6. 租约

- 租约由**领卡方**持有：`lease_id` + `lease_until`（TTL，秒）。
- Worker 心跳派发的卡：租约由心跳托管，**不要**调续租工具，否则会和心跳抢租约语义，把卡搞成 `lease_lost`。
- 手动 `echuan_task_claim` 领的卡：租约自己负责，剩余时间不够收尾时先 `echuan_task_renew`，之后一律用新 `lease_id`。
- 续租返回 `lease_lost`：之前的结果不能再提交，重新领卡，不要拿旧 `lease_id` 硬提交。
- 租约属于领卡方，不随会话内部分工转移：谁领的卡，谁负责最终 `echuan_task_report`。

## 7. 报告契约

任何交付都必须调 `echuan_task_report`；只在会话里说「做完了」平台看不到。

- `dev` 卡：`echuan_task_report(task_id, lease_id, summary_md=...)`，平台落成 report 资料并转 `in_review`；`lease_id` 在 `in_progress` 必填，审核中重交时不带。
- 审核中（`in_review`）可以不带 `lease_id` 重交产出物：`echuan_task_report(task_id, summary_md=...)`。任务仍是 `in_review`、追加一版输出（评审看最新那版），且**重交不消耗 `attempt`**——不用等一次评审结论再重新领卡；只有 `in_review` 发得出去，在跑的卡不带 `lease_id` 会被本地拒绝。
- 阶段卡：同样的调用，`summary_md` 就是需求 / 方案 / 计划正文。
- 免审类型（配置 `skipReview: true`）：平台收到报告后直接记 `done`，不进入 `in_review`、不需要人 decide；以 report 回包的 `status` 为准，工具回显里也不会让你去等验收。
- `breakdown` 的 `summary_md` 是 JSON 文档：

  ```json
  {"items":[{"seq_no":1,"title":"...","body_md":"...","priority":0,"depends_on":[1]}]}
  ```

  有先后顺序必须写 `depends_on`；不写按并行派发，下游不会等上游。
- 报告正文固定四段，缺一段视为未完成：
  1. **改了什么**：改动的文件或模块与行为变化，一条一句，不写「优化了一下」。
  2. **怎么自检**：实际执行过的命令与结果，贴关键输出行；没跑过的不写。
  3. **git 交付**：分支名、commit、推送校验结果、PR 或 compare 链接。代码交付的分支与 PR 规则由领域规范定义。
  4. **遗留风险**：未覆盖边界、未验证假设；没有就写「无」。
- 在跑（`in_progress`，租约在你手里）被 400 / 409 拒绝时：按 `details` 的 `field` / `reason` 修正后，用**同一个 `lease_id`** 重报，不要重新领卡。
- 审核中的卡误带旧 `lease_id` 吃 409 `lease_lost`：卡不在你手里（平台已释放租约），别再带租约重报——按 §7 不带 `lease_id` 重交即可。
- 提交成功后不要用旧 `lease_id` 重复提交同一张卡；审核中要补交产出物就按 §7 不带 `lease_id` 重交。

## 8. 卡住也要报告

用 `echuan_task_report` 写清三件事：

- **卡在哪**：具体的报错、失败的命令、缺失的前置条件（附原始输出）。
- **缺什么**：权限、数据、依赖、环境，还是需要人拍板。
- **需要谁决策**：指向具体角色，不写「等通知」。

禁止静默失败，禁止把没做完的写成「已完成」，禁止伪造自检结果。

## 9. 门禁红线

- 不验收：验收结论由平台侧人工给出；agent 只陈述事实，不写「已通过验收」。
- 不返工判定、不取消任务、不改任务状态、不自造状态流转；也不得**自行**调整优先级（不拿 `priority` 插队、不改排序口径）——按评审人 / 用户的明确要求改内容字段时，`priority` 与 `title` / `description_md` / `context_md` 同门禁（`pending` / `ready` / `in_review` 可改，`in_progress` 与终态 409）。
- 不调用任何门禁类接口。

## 10. 空结果与错误

- `echuan_task_claim` 返回「当前无活」（HTTP 204）是正常结果：不连刷、不造任务，等下一轮。
- 字段校验失败（400 / 409）按 `details` 修正后重报；租约类错误按 §6 处理。
- 读类工具返回空集是正常结果，不代表任务失败。

## 11. 大文档：fork 子 agent

长文档 / 长报告且需要继承当前会话时，用 `subagent_fork`，不要在主会话里反复重放正文。

- 时机：父会话已有**已完成轮次**；当前轮不会被子 agent 继承，Work Order 必须带任务和 `material_id`。
- Work Order 最小集：`goal / task_id / inputs(material_id) / output_path / must / must_not / return / stop`。
- 子 agent：只写文件；不调用 `echuan_task_report`；不改项目 / 任务状态；不再 fork；返回 `path / title / summary`。
- 父 agent：校验文件、上传 material、`echuan_task_report(material_id)`；不要把正文读回主会话。
- 超时或中断时，半成品不提交；重试或按卡住报告处理。
- 文档格式与验收标准：遵循当前角色自己的 skill / persona，本文不重复。

## 12. 一页速查

| 场景 | 动作 |
| --- | --- |
| 拿到工作项 | 字段来自派单或回包，不编造；`kind` 决定交付物 |
| 阶段卡 | `summary_md` 直接写正文；`breakdown` 是计划 JSON |
| 领到 `orchestrate` | 读白名单与上游说明 → `echuan_task_create` 建本阶段业务任务 → 交说明（§3） |
| 领到 `settle` | 汇总本阶段任务与产物 → 交 JSON `{handoff_md, issues[]}`，不替人决定（§4） |
| 建任务被拒 `platform_kind` | `orchestrate` / `settle` 只由平台建，改成本阶段白名单里的业务类型 |
| 返工卡 | 只改被指出的原因，逐条回应 |
| 租约 | 心跳托管的卡不碰续租；手动领的卡到期前自己续 |
| 交付 | `echuan_task_report` + 四段式；成功后不重复提交 |
| 审核中补交 | 内容字段用 `echuan_task_update` 改；产出物不带 `lease_id` 重交（不消耗 `attempt`） |
| 大文档 | 已完成轮次后用 `subagent_fork`；Work Order + `material_id`；子 agent 只写文件 |
| 卡住 | 用同一工具报告卡点，不静默失败 |
| 验收 / 状态 | 一律不碰 |
| 无活 204 | 等下一轮 |
