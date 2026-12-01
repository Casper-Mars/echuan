# 配置契约 v3：kinds / stages 拆分与迁移说明

- 状态：已落地（issue #195 / 任务 t_01M8N30QWJW6407XHGRCDPXVV0）
- 依据：技术方案 [flow-stage-refactor-195](flow-stage-refactor-195.md) §5.1–5.4、§4.3、§6.2；[ADR-0004](../decisions/ADR-0004-stage-and-orchestrator.md)
- 适用对象：改 echuan.yaml 的运维 / 开发；实现方是 internal/platform/flow*.go

## 1. 变的是什么

v2 把「任务类型」与「阶段」混在一个 flow.stages[] 数组里，每项既有类型属性（material）又有派生规则（derive）。v3 把它拆成两个数组：

| 数组 | 是什么 | 谁用 |
|---|---|---|
| flow.kinds[] | **业务任务类型目录**：id 落库（tasks.kind）、name 是对外标识、material 是产物类别 | HTTP kind、kit preset 键、agent 心跳 kinds |
| flow.stages[] | **阶段序列**：数组顺序 = 执行顺序；kinds 是该阶段接受的任务类型白名单 | 建项目时物化的 project_stages 行、建任务白名单、派单 |

平台任务类型 orchestrate（5 编排）与 settle（6 结算）**不写进配置**：它们是内置的，GET /v1/flow 会把它们列在 kinds[] 里并标 platform: true。

v2 的六个键全部删除，写了就拒绝启动：flow.auto、flow.default_description、stages[].derive、stages[].open_cards、stages[].title、stages[].task。不存在「v2 与 v3 并存」的第二条链路。

## 2. 字段表

```yaml
flow:
  kinds:                          # 业务任务类型目录（5/6 不在这里，也不能在这里）
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design,      label: 方案, material: design }
    - { id: 3, name: breakdown,   label: 拆解, material: plan }
    - { id: 4, name: dev,         label: 开发, material: report }
  stages:                         # 阶段序列（数组顺序 = 执行顺序）
    - { id: 1, name: intake,   label: 立项, kinds: [requirement] }
    - { id: 2, name: solution, label: 方案, kinds: [design, breakdown] }
    - { id: 3, name: delivery, label: 实施, kinds: [dev], closing: true }
```

| 段 | 字段 | 说明 |
|---|---|---|
| kinds[] | id | 正整数、唯一；1–4 是内置 id（名字必须沿用 requirement/design/breakdown/dev）；**5、6 保留给平台类型** |
| | name | 必填，trim 后 1–32 字符、无控制字符、kinds 内唯一；不得是 orchestrate/settle |
| | label | 可选，1–32 字符；与 name 同一个命名空间内唯一 |
| | material | 六选一：requirement / design / plan / report / context / other |
| stages[] | id | 正整数、唯一；是 project_stages.flow_stage_id，不是 tasks.kind |
| | name | 必填，1–32 字符、stages 内唯一（= stage_key 快照） |
| | label | 可选，1–32 字符；与 name 同一个命名空间内唯一 |
| | kinds | 必填、非空；每项是存在的**业务**类型 name；**一个类型只能属于一个阶段** |
| | closing | 可选；至多一个阶段且必须排在最后（标记项目收尾段） |
| | description | 可选；纯文本，不渲染、不进任务、不进指纹 |

## 3. 启动校验 R1–R17

启动时跑一遍，**任一拒绝都带「路径:行号: 原因 (Rn)」并以非 0 退出**（进程起不来、不监听端口、不建库）：

| 编号 | 规则 | 违反时 |
|---|---|---|
| R1 | flow.kinds 非空；flow.stages 非空 | 拒绝 |
| R2 | kind id 正整数、唯一，且不得用 5、6 | 拒绝 |
| R3 | kind name 必填、trim 1–32 字符、无控制字符、kinds 内唯一；不得用 orchestrate/settle | 拒绝 |
| R4 | kind label（若给）1–32 字符，与 name 同命名空间唯一 | 拒绝 |
| R5 | kind material ∈ 六个合法值 | 拒绝 |
| R6 | 声明 id 1–4 时必须沿用内置名 | 拒绝 |
| R7 | stage id 正整数、唯一；stage name 必填、1–32 字符、stages 内唯一 | 拒绝 |
| R8 | stage label（若给）1–32 字符，与 name 同命名空间唯一 | 拒绝 |
| R9 | stage kinds 非空，每项是存在的业务类型 name；不得写 orchestrate/settle | 拒绝 |
| R10 | 任一业务类型 name 至多出现在一个阶段的 kinds 里 | 拒绝 |
| R11 | 每个声明的业务类型至少被一个阶段引用 | 拒绝 |
| R12 | closing: true 至多一个阶段且排在最后 | 拒绝 |
| R13 | kinds[]/stages[] 子项出现未知字段（含 v2 的 derive/open_cards/title/task） | 拒绝，消息列允许字段 + 迁移指引 |
| R14 | flow 段只认 kinds、stages；其余键（含 v2 的 auto/default_description） | 拒绝 + 迁移指引 |
| R15 | stage description 纯文本：不渲染、不进任务、不进指纹 | 不校验、不入指纹 |
| R16 | 阶段与任务类型 name/label 重名 | **告警**（启动日志 WARN），不拒绝 |
| R17 | 内置默认流程（无 flow 段）与仓库样例逐字段一致 | 测试断言 |

## 4. 指纹 scheme 3

fingerprint 是「这份配置到底是什么」的 12 位摘要（sha256 前 12 位），启动日志与 GET /v1/flow 都会给出，scheme 字段同时暴露算法版本（现在是 3）。

输入串两段：

```text
scheme=3
kind|<id>|<name>|<label>|<material>                              # 按 id 排序
stage|<id>|<name>|<label>|<kinds 排序后逗号连接>|<closing>        # 按配置顺序
```

由此可推出的行为：

| 改动 | 指纹 |
|---|---|
| 改阶段顺序、增删阶段 | **变**（数组顺序就是执行顺序） |
| 增删/改类型、改白名单 | **变** |
| 同一配置把字段顺序打乱（YAML 映射键顺序） | 不变 |
| flow.kinds 数组换个顺序 | 不变（类型目录按 id 排序入指纹） |
| 同一阶段白名单内条目换顺序 | 不变（白名单是集合） |
| 改 stage description | 不变（R15：只是展示文本） |

## 5. 从今天的 yaml 迁到 v3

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

阶段怎么划：上面的 3 段（需求 → 方案+拆解 → 开发）是「与今天最接近」的写法，不是唯一答案。划分原则是「每段结束时你能说清这一段产出了什么、下一步该干什么」，因为结算就发生在那里。

## 6. 跑起来会看到什么

用今天的 v2 配置启动（./echuan -config <v2 文件>）——**非 0 退出**，点名第一个 v3 不认的键并给迁移指引：

```text
configs/echuan.yaml:83: flow.stages[1].derive: 该字段在配置 v3 中已删除 (R13)。配置 v3 把「任务类型」与「阶段」拆成两个数组：
把原 flow.stages[] 里的 id/name/label/material 搬进 flow.kinds[]，阶段改用 flow.stages[]（id/name/label/kinds/closing/description），
derive/open_cards/title/task 与 flow.auto/flow.default_description 一律删除（对照说明见 docs/tech/flow-config-v3-195.md）
```

用 v3 样例（configs/echuan.yaml、configs/echuan.container.yaml）启动——成功，日志里 flow chain loaded 带 fingerprint_scheme=3、kinds 与每阶段一行白名单。

三种最容易被写错的配置，各自的拒绝理由：

| 写法 | 拒绝理由（规则号） |
|---|---|
| 把 id: 5 写进 flow.kinds | R2：5 保留给平台类型 orchestrate |
| 把 orchestrate 写进某阶段 kinds | R9：平台类型不能进白名单 |
| 同一业务类型出现在两个阶段 | R10：一个类型只能属于一个阶段 |

样例文件：仓库里的 configs/echuan.yaml（本地）与 configs/echuan.container.yaml（容器）都已迁到 v3；v2 老配置只作为拒绝用例夹具留在 internal/platform/testdata/echuan-v2.yaml。

## 7. 迁移检查单

1. 把 flow.stages[] 每项的 id/name/label/material 抄进 flow.kinds[]；
2. 删掉 derive、open_cards、title、task 与 flow.auto、flow.default_description；
3. 新写 flow.stages[]：阶段 id 另起（1..N 顺序即执行顺序，与类型 id 无关）、kinds 填业务类型 name、收尾阶段写 closing: true；
4. 启动一次，看 flow chain loaded 的 stages 行是否就是你想要的三/四段流程；
5. 确认 GET /v1/flow 的 kinds[] 末尾带 platform: true 的 orchestrate/settle，且 stages[].kinds 只有业务类型。

> 不用 v3 也可以：**删掉整段 flow** 会启用内置默认流程，与仓库样例逐字段一致（R17）。
