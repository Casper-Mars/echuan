# 参考页：工作流配置（`flow` 段 v3）

流程是配置驱动的：`flow.kinds` 是任务类型目录，`flow.stages` 是阶段序列（数组顺序 = 执行顺序）。出厂两份配置与内置默认流程逐字段一致（R17 有测试断言）。

v2 的六个键全部删除，写了就拒绝启动：`flow.auto`、`flow.default_description`、`stages[].derive`、`stages[].open_cards`、`stages[].title`、`stages[].task`。不存在 v2 / v3 并存的第二条链路。

## 字段

```yaml
flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement, skipReview: false }
    - { id: 2, name: design,      label: 方案, material: design,      skipReview: false }
    - { id: 3, name: breakdown,   label: 拆解, material: plan,        skipReview: false }
    - { id: 4, name: dev,         label: 开发, material: report,      skipReview: false }
    - { id: 5, name: orchestrate, label: 编排, material: report,      skipReview: true }
    - { id: 6, name: settle,      label: 结算, material: report,      skipReview: true }
  stages:
    - { id: 1, name: intake,   label: 立项, kinds: [requirement] }
    - { id: 2, name: solution, label: 方案, kinds: [design, breakdown] }
    - { id: 3, name: delivery, label: 实施, kinds: [dev], closing: true }
```

| 段 | 字段 | 约束 |
|---|---|---|
| `kinds[]` | `id` | 正整数、唯一；1–4 是内置业务 id（名字必须沿用），5/6 是平台 id（**允许声明，只为挂 `skipReview`**） |
| | `name` | 必填，trim 后 1–32 字符、无控制字符、kinds 内唯一；业务类型不得叫 `orchestrate`/`settle` |
| | `label` | 可选 1–32 字符，与 `name` 同命名空间唯一；平台声明只能是「编排」/「结算」 |
| | `material` | 六选一 `requirement/design/plan/report/context/other`；平台声明只能是 `report` |
| | `skipReview` | 可选布尔；缺省 false。写非布尔值拒绝启动（R18） |
| `stages[]` | `id` | 正整数唯一，是 `project_stages.flow_stage_id`，**不是** `tasks.kind` |
| | `name` | 必填 1–32，stages 内唯一（= `stage_key` 快照） |
| | `kinds` | 必填非空，每项是存在的**业务**类型 name；**一个类型只能属于一个阶段** |
| | `closing` | 可选；至多一个阶段且必须排最后 |
| | `description` | 可选纯文本；不渲染、不进任务、不进指纹 |

## 启动校验 R1–R18

任一拒绝都带「路径:行号: 原因 (Rn)」并非 0 退出：进程不监听端口、不建库。

| # | 规则 |
|---|---|
| R1 | `kinds` 与 `stages` 都非空 |
| R2 | kind id 正整数唯一；5/6 允许声明但只贡献 `skipReview`（label/material 必须是内置值） |
| R3 | kind name 必填、1–32、kinds 内唯一；业务类型不得用平台名 |
| R4 | kind label（若给）1–32 且与 name 同命名空间唯一 |
| R5 | kind `material` ∈ 六个合法值 |
| R6 | 声明 id 1–4 沿用内置名；声明 5/6 必须用内置名 |
| R7 | stage id 正整数唯一；stage name 必填、1–32、stages 内唯一 |
| R8 | stage label（若给）1–32 且同命名空间唯一 |
| R9 | stage `kinds` 非空、每项是存在的业务类型，不得写平台类型 |
| R10 | 任一业务类型至多出现在一个阶段的白名单里 |
| R11 | 每个声明的业务类型至少被一个阶段引用 |
| R12 | `closing: true` 至多一个且排最后 |
| R13 | kinds/stages 子项出现未知字段（含 v2 的 derive/open_cards/title/task）→ 拒绝并给迁移指引 |
| R14 | `flow` 段只认 `kinds`/`stages`（含 v2 的 auto/default_description → 拒绝 + 指引） |
| R15 | stage description 不校验、不入指纹 |
| R16 | 阶段与类型 name/label 重名 → **只告警**，不拒绝 |
| R17 | 内置默认流程与仓库样例逐字段一致（测试断言） |
| R18 | `skipReview` 必须是布尔，不静默取缺省 |

报错里的下标是 **1-based 且平台声明也占一条**：`flow.kinds[4]` 是数组第 4 条。出厂配置里第 5 条刚好是 id 5 是巧合，新增业务类型（id 7 起）后两者就对不上——数「第几条」，不要数 id。

## 指纹（scheme 4）

启动日志与 `GET /v1/flow` 给出 12 位 sha256 摘要，`scheme` 字段同时暴露算法版本。输入串三段：业务类型（按 id 排序）、平台两类（恒定两条，按 id）、阶段（按配置顺序）。

| 改什么 | 指纹 |
|---|---|
| 任一类型的 `skipReview` / 增删类型 / 改白名单 / 改阶段顺序 | **变** |
| 不写 `skipReview` 与显式写 `false` | 不变（同一行为同一编码） |
| YAML 键顺序、kinds 数组顺序、白名单内顺序、stage description | 不变 |

scheme 3→4 只影响日志与接口里的一个摘要，**没有落库比对**，回退后日志回到旧值，无数据影响。

## skipReview：任务类型级审核开关

- 业务四类缺省 `false`（交付进 `in_review` 等人 decide）；`settle` 缺省 `true`。
- 缺省不统一成全 false 是因为结算今天就不审，全 false 会让它立刻变成要审——那是行为回退。
- **settle 那一行开关不改变结算行为**：结算交付即 done，分支在开关判断之前就收口。写 `false` 不会让它进 `in_review`，也不会写 `gate_decisions`。
- 写 `true` 的类型交付时：写 output 附件后直接 `done`，不进 `in_review`、不写 `gate_decisions`、**不提升下游依赖**（免审只对平台卡自己），收件箱两桶都不出现它。
- 粒度是**任务类型**，不是单卡也不是阶段；改开关不用改代码，重启即生效。

## 回滚顺序陷阱

把二进制退回到 scheme 3 之前，**必须先删掉 `flow.kinds` 里 id 5、6 的两条声明**（或整份配置回退），否则旧代码按 R2 直接拒绝启动。只回退开关不改代码则没有前置动作。

## 迁移 checklist

1. 删掉 v2 的六个键（R13/R14 会指出是哪一条）。
2. 业务类型 id 1–4 保留原名；类型名不得与阶段名重名（R16 只告警，但重名会让 `GET /v1/flow` 难读）。
3. 每个业务类型恰好属于一个阶段（R10/R11）。
4. 启动看日志里的 `scheme=4` 与 fingerprint；配置非法时进程直接起不来，不会带病运行。
5. 改完跑 `make test`（R17 断言内置默认流程与样例一致）与 `make contract`（`/v1/flow` 是对外契约）。