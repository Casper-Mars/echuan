# 配置契约 v3：kinds / stages 拆分与迁移说明

- 状态：已落地（issue #195 / 任务 t_01M8N30QWJW6407XHGRCDPXVV0）；**配置 scheme 4 追加
  `flow.kinds[].skipReview`（issue #209 / 任务 t_01M8RD2MWYRTGTV09KKXEAV09M）**
- 依据：技术方案 [flow-stage-refactor-195](flow-stage-refactor-195.md) §5.1–5.4、§4.3、§6.2；#209 方案 §5.7、§6.4、§7.1–7.3；[ADR-0004](../decisions/ADR-0004-stage-and-orchestrator.md)
- 适用对象：改 echuan.yaml 的运维 / 开发；实现方是 internal/platform/flow*.go

## 1. 变的是什么

v2 把「任务类型」与「阶段」混在一个 flow.stages[] 数组里，每项既有类型属性（material）又有派生规则（derive）。v3 把它拆成两个数组：

| 数组 | 是什么 | 谁用 |
|---|---|---|
| flow.kinds[] | **业务任务类型目录**：id 落库（tasks.kind）、name 是对外标识、material 是产物类别 | HTTP kind、kit preset 键、agent 心跳 kinds |
| flow.stages[] | **阶段序列**：数组顺序 = 执行顺序；kinds 是该阶段接受的任务类型白名单 | 建项目时物化的 project_stages 行、建任务白名单、派单 |

平台任务类型 orchestrate（5 编排）与 settle（6 结算）的**身份内置不可改**：id / name / label / material 写在代码里，永远不进业务类型表、不能进阶段白名单、只能由平台自己创建；GET /v1/flow 把它们列在 kinds[] 里并标 platform: true。

Scheme 4 起，它们**可以**在 `flow.kinds[]` 里出现，但只为挂一个 `skipReview`（见第 5 节）：条目带 skipReview，身份必须与内置逐字段一致（R2 管 label / material，R6 管 name），解析后**不进业务类型表**。

v2 的六个键全部删除，写了就拒绝启动：flow.auto、flow.default_description、stages[].derive、stages[].open_cards、stages[].title、stages[].task。不存在「v2 与 v3 并存」的第二条链路。

## 2. 字段表

```yaml
flow:
  kinds:                          # 业务任务类型目录（5/6 只在需要挂 skipReview 时声明）
    - { id: 1, name: requirement, label: 需求, material: requirement, skipReview: false }
    - { id: 2, name: design,      label: 方案, material: design,      skipReview: false }
    - { id: 3, name: breakdown,   label: 拆解, material: plan,        skipReview: false }
    - { id: 4, name: dev,         label: 开发, material: report,      skipReview: false }
    - { id: 5, name: orchestrate, label: 编排, material: report,      skipReview: true }   # 平台类型：只挂开关
    - { id: 6, name: settle,      label: 结算, material: report,      skipReview: true }   # 平台类型：只挂开关
  stages:                         # 阶段序列（数组顺序 = 执行顺序）
    - { id: 1, name: intake,   label: 立项, kinds: [requirement] }
    - { id: 2, name: solution, label: 方案, kinds: [design, breakdown] }
    - { id: 3, name: delivery, label: 实施, kinds: [dev], closing: true }
```

出厂的两份配置（`configs/echuan.yaml`、`configs/echuan.container.yaml`）与内置默认流程都按上面这份逐字段写出六条：业务四类要审，编排与结算免审。

| 段 | 字段 | 说明 |
|---|---|---|
| kinds[] | id | 正整数、唯一；1–4 是内置 id（名字必须沿用 requirement/design/breakdown/dev）；5、6 是平台 id（**允许声明，但只为挂 skipReview**） |
| | name | 必填，trim 后 1–32 字符、无控制字符、kinds 内唯一；业务类型不得用 orchestrate/settle，平台声明必须用内置名（R6） |
| | label | 可选，1–32 字符；与 name 同一个命名空间内唯一；平台声明的 label 必须是内置的 编排 / 结算（R2） |
| | material | 六选一：requirement / design / plan / report / context / other；平台声明只能是 report（R2） |
| | skipReview | 可选，布尔；缺省 false = 要审。true = 交付即 done（见第 5 节）；写非布尔值拒绝启动（R18） |
| stages[] | id | 正整数、唯一；是 project_stages.flow_stage_id，不是 tasks.kind |
| | name | 必填，1–32 字符、stages 内唯一（= stage_key 快照） |
| | label | 可选，1–32 字符；与 name 同一个命名空间内唯一 |
| | kinds | 必填、非空；每项是存在的**业务**类型 name；**一个类型只能属于一个阶段** |
| | closing | 可选；至多一个阶段且必须排在最后（标记项目收尾段） |
| | description | 可选；纯文本，不渲染、不进任务、不进指纹 |

## 3. 启动校验 R1–R18

启动时跑一遍，**任一拒绝都带「路径:行号: 原因 (Rn)」并以非 0 退出**（进程起不来、不监听端口、不建库）：

| 编号 | 规则 | 违反时 |
|---|---|---|
| R1 | flow.kinds 非空；flow.stages 非空 | 拒绝 |
| R2 | kind id 正整数、唯一；**5/6 允许声明**，但条目只贡献 skipReview：label 若给出必须是内置的 编排 / 结算，material 必须是内置的 report | 拒绝 |
| R3 | kind name 必填、trim 1–32 字符、无控制字符、kinds 内唯一；业务类型不得用 orchestrate/settle（平台名保留给平台） | 拒绝 |
| R4 | kind label（若给）1–32 字符，与 name 同命名空间唯一 | 拒绝 |
| R5 | kind material ∈ 六个合法值 | 拒绝 |
| R6 | 声明 id 1–4 时必须沿用内置名；**声明 5/6 时必须用内置名 orchestrate / settle** | 拒绝 |
| R7 | stage id 正整数、唯一；stage name 必填、1–32 字符、stages 内唯一 | 拒绝 |
| R8 | stage label（若给）1–32 字符，与 name 同命名空间唯一 | 拒绝 |
| R9 | stage kinds 非空，每项是存在的业务类型 name；不得写 orchestrate/settle | 拒绝 |
| R10 | 任一业务类型 name 至多出现在一个阶段的 kinds 里 | 拒绝 |
| R11 | 每个声明的业务类型至少被一个阶段引用 | 拒绝 |
| R12 | closing: true 至多一个阶段且排在最后 | 拒绝 |
| R13 | kinds[]/stages[] 子项出现未知字段（含 v2 的 derive/open_cards/title/task）；kinds[] 允许字段为 id、name、label、material、**skipReview** | 拒绝，消息列允许字段 + 迁移指引 |
| R14 | flow 段只认 kinds、stages；其余键（含 v2 的 auto/default_description） | 拒绝 + 迁移指引 |
| R15 | stage description 纯文本：不渲染、不进任务、不进指纹 | 不校验、不入指纹 |
| R16 | 阶段与任务类型 name/label 重名 | **告警**（启动日志 WARN），不拒绝 |
| R17 | 内置默认流程（无 flow 段）与仓库样例逐字段一致 | 测试断言 |
| R18 | kind skipReview 必须是布尔（`true` / `false`）；写 `"yes"`、映射、空值一律拒绝，**不静默取缺省** | 拒绝 |

> 报错里的下标是 **1-based**，且**平台声明也占一条**：`flow.kinds[4]` = `flow.kinds[]` 里的第 4 条。
> 出厂配置里 `flow.kinds[5]` 就是 `{ id: 5, name: orchestrate, … }` 那条 —— 数与 `id` 恰好相同是巧合，
> 新增业务类型（id 7 起）之后两者就对不上了，改配置时按「第几条」数，不要按 id 数。

## 4. 指纹 scheme 4

fingerprint 是「这份配置到底是什么」的 12 位摘要（sha256 前 12 位），启动日志与 GET /v1/flow 都会给出，scheme 字段同时暴露算法版本（现在是 **4**）。

输入串三段：

```text
scheme=4
kind|<id>|<name>|<label>|<material>|<skipReview>                # 业务类型，按 id 排序
platform|<id>|<name>|<label>|<material>|<skipReview>            # 平台两类，按 id 排序，恒定两条
stage|<id>|<name>|<label>|<kinds 排序后逗号连接>|<closing>       # 按配置顺序
```

平台段恒定编码 5、6 两条（没写就取缺省），因为「进程实际按哪个开关跑」才是配置的语义，而不是「文件里写没写那一行」。

由此可推出的行为：

| 改动 | 指纹 |
|---|---|
| 改任一类型的 skipReview | **变**（开关是配置语义） |
| 改阶段顺序、增删阶段 | **变**（数组顺序就是执行顺序） |
| 增删/改类型、改白名单 | **变** |
| 不写 skipReview 与显式写 `skipReview: false`（settle 缺省 true） | 不变（同一个行为同一种编码） |
| 同一配置把字段顺序打乱（YAML 映射键顺序） | 不变 |
| flow.kinds 数组换个顺序 | 不变（类型目录按 id 排序入指纹） |
| 同一阶段白名单内条目换顺序 | 不变（白名单是集合） |
| 改 stage description | 不变（R15：只是展示文本） |

> 从 3 抬到 4 的代价：同一份配置在旧 / 新二进制下算出的指纹不同。它只出现在启动日志与 GET /v1/flow，**没有落库比对**，所以回退后日志里的指纹回到旧值，没有数据影响。

## 5. skipReview：任务类型级审核开关

`flow.kinds[].skipReview` 决定「这个类型的卡交付时要不要人点一下」。

| 类型 | 缺省 | 含义 | 与 scheme 3 比 |
|---|---|---|---|
| 业务四类（1–4） | `false` | 交付进 in_review，等人 decide | 一致 |
| orchestrate（5） | `false` | 交付进 in_review，等人 decide | 一致 |
| settle（6） | `true` | 交付写阶段行后直接 done | 一致（结算从来不走审核） |

缺省为什么不统一成一句「全 false」：结算今天就不审，全 false 会把它立刻变成要审，那是行为回退。

**settle 那一行的开关不改变结算行为**：它只进指纹（启动日志与 `GET /v1/flow` 的 fingerprint 因此变化）与配置可读性，把 settle 写成 `skipReview: false` **不会**让结算卡进 in_review，也不会写 gate_decisions。原因是结算交付的语义不同：交付正文里的 JSON 写进阶段行（`handoff_md` / `issues` / `settled_at`）就算完成，不存在「等人点一下」的中间态，所以结算分支在开关判断之前就已经把卡收成 done。想让结算卡进审核不是这个开关的职责（也没有可审核的产物）。

**写 true 时交付路径变什么**：写 output 附件，然后直接 done —— 不进 in_review、不写 gate_decisions、**不提升下游依赖**（免审是对平台卡自己的动作，不构成对下游的验收）、收件箱的待领取 / 待审两桶都不出现它。任务仍在项目列表里、详情可读、正文在附件里可取。

**结算前置条件不变**：结算只看本阶段未完成的**业务**卡，平台卡的 done 不参与。

**开关粒度是任务类型**，不是单卡也不是阶段：三张编排卡（开局 / 推进 / 回退）同类型同行为。

**改开关不用改代码**：改这一行重启即生效，回退只需改回 false / 删掉那一行。

```yaml
# 版控里想关掉编排卡的免审（回到「交付后等人点」）：
- { id: 5, name: orchestrate, label: 编排, material: report, skipReview: false }
```

**回滚有顺序陷阱**：把二进制退回 scheme 3 之前，**必须先删掉 flow.kinds 里 id 5、6 的两条声明**（或整份配置回退），否则旧代码按 R2 直接拒绝启动。反过来只回退开关不改代码则没有任何前置动作。

**不做数据迁移**：本卡不动存量数据。已经挂在 in_review 的旧编排卡原样等人点（不自动免审、不批量清理）；人工 reject 后重交会按新口径直接 done。

## 6. 从今天的 yaml 迁到 v3

迁移前（今天的 configs/echuan.yaml 节选）：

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
| stages[].id/name/label/material | kinds[] 同名字段 | 类型目录原样保留；id 1–4 的名字固定（R6） |
| stages[].derive.* | **删** | 自动派生整套取消；下一阶段干什么由编排 agent 在阶段进入时决定 |
| stages[].open_cards | **删** | 单活跃约束取消 |
| stages[].title / stages[].task | **删** | 任务正文模板不再由配置提供 |
| stages[].closing | 移到 flow.stages[] 的某个阶段上 | 它是「最后一段」的属性，不是类型属性 |
| （无） | 新增 flow.stages[] | 阶段序列 + 白名单；**这一步必须由人写**，平台不猜 |
| （无） | 可选：kinds[] 上写 skipReview（含 5/6 两条平台声明） | 不写也合法，缺省就是第 5 节的缺省表；想改审核行为才写 |

阶段怎么划：上面的 3 段（需求 → 方案+拆解 → 开发）是「与今天最接近」的写法，不是唯一答案。划分原则是「每段结束时你能说清这一段产出了什么、下一步该干什么」，因为结算就发生在那里。

## 7. 跑起来会看到什么

用今天的 v2 配置启动（./echuan -config <v2 文件>）——**非 0 退出**，点名第一个 v3 不认的键并给迁移指引：

```text
configs/echuan.yaml:83: flow.stages[1].derive: 该字段在配置 v3 中已删除 (R13)。配置 v3 把「任务类型」与「阶段」拆成两个数组：
把原 flow.stages[] 里的 id/name/label/material 搬进 flow.kinds[]，阶段改用 flow.stages[]（id/name/label/kinds/closing/description），
derive/open_cards/title/task 与 flow.auto/flow.default_description 一律删除（对照说明见 docs/tech/flow-config-v3-195.md）
```

用 v3 / scheme 4 样例（configs/echuan.yaml、configs/echuan.container.yaml）启动——成功，日志里 flow chain loaded 带 fingerprint_scheme=4、kinds 与每阶段一行白名单。

最容易写错的几种配置，各自的拒绝理由：

| 写法 | 拒绝理由（规则号） |
|---|---|
| 声明 id: 5 但换成别的名字 | R6：id 5 必须叫 orchestrate（平台身份内置） |
| 声明 id: 5 但 material / label 改成别的 | R2：平台声明只能带 skipReview |
| 把 orchestrate 写进某阶段 kinds | R9：平台类型不能进白名单 |
| 同一业务类型出现在两个阶段 | R10：一个类型只能属于一个阶段 |
| skipReview 写成 `"yes"` / 映射 / 空值 | R18：必须是布尔（带文件、行号、字段路径） |

样例文件：仓库里的 configs/echuan.yaml（本地）与 configs/echuan.container.yaml（容器）都已迁到 v3；v2 老配置只作为拒绝用例夹具留在 internal/platform/testdata/echuan-v2.yaml。

## 8. 迁移检查单

1. 把 flow.stages[] 每项的 id/name/label/material 抄进 flow.kinds[]；
2. 删掉 derive、open_cards、title、task 与 flow.auto、flow.default_description；
3. 新写 flow.stages[]：阶段 id 另起（1..N 顺序即执行顺序，与类型 id 无关）、kinds 填业务类型 name、收尾阶段写 closing: true；
4. 启动一次，看 flow chain loaded 的 stages 行是否就是你想要的三/四段流程；
5. 确认 GET /v1/flow 的 kinds[] 末尾带 platform: true 的 orchestrate/settle，且 stages[].kinds 只有业务类型；
6. 想关掉某类（或平台两类）的人工审核，就在 flow.kinds[] 对应条目上写 `skipReview: true`（第 5 节），不需要改代码；从 scheme 3 回退二进制前先删掉 5/6 两条声明。

> 不用 v3 也可以：**删掉整段 flow** 会启用内置默认流程，与仓库样例逐字段一致（R17）。
