/** V3 平台的 JSON 形状（只声明工具包读取的字段）。 */
import type { ApiResult } from './client.js'

/**
 * 环节 name：平台流程里的**对外标识**（ADR-0003 D2‴），不是 kit 的枚举。
 *
 * kit **不维护词汇**：能接哪些环节由平台配置决定（`GET /v1/flow` 的
 * `stages[].name`），加环节不需要升包。拼错的名字由平台 400 裁决并回可用清单，
 * 本地只校验形态（非空、≤32 字符），见 `tools/v3.ts` 的 `requireKindName`。
 */
export type V3TaskKind = string

export type V3TaskStatus =
  | 'pending'
  | 'ready'
  | 'in_progress'
  | 'in_review'
  | 'done'
  | 'failed'
  | 'cancelled'

export interface V3Project {
  project_id: string
  product_id: string
  seq_no: number
  name: string
  context_md: string
  status: 'open' | 'closed'
  create_time: string
  update_time: string
  closed_at?: string | null
}

export interface V3Task {
  task_id: string
  project_id: string
  parent_task_id?: string | null
  /**
   * 任务所属阶段行的业务编号（`ps_<ULID>`，方案 §6.3）。阶段层之前建的卡没有这个值
   * （部署清库后不存在），平台也可能给 `null`——渲染层按「无阶段」处理。
   */
  project_stage_id?: string | null
  /** 阶段 name 快照（建卡时的阶段身份）；老卡不带。 */
  stage_key?: string | null
  /** 阶段显示名快照；老卡不带。 */
  stage_label?: string | null
  kind: V3TaskKind
  /** 环节 id（`tasks.kind` 落库的整数）；旧平台不带。 */
  kind_id?: number
  /** 环节显示名（label，缺省等于 name）；旧平台不带。 */
  kind_label?: string
  /**
   * 本环节交付物的素材类别（`requirement` / `design` / `plan` / `report` /
   * `context` / `other`），由平台按流程配置裁定。旧平台不带，历史卡也可能是空串
   * （环节已从配置里删掉）——两种情况都由调用方回落 `report`。
   */
  material_kind?: string
  title: string
  description_md: string
  context_md: string
  priority: number
  status: V3TaskStatus
  attempt: number
  max_attempts: number
  lease_id?: string | null
  lease_until?: string | null
  worker_id?: string | null
  reason?: string | null
  create_time: string
  update_time: string
}

/** 领卡回包里的输入物料（`claim` 的 `inputs[]`）。 */
export interface V3ClaimInput {
  material_id: string
  title?: string
  kind?: string
  role?: string
}

/**
 * 领卡回包：平台返回的是 envelope（`{ task, project, product, inputs, upstream, … }`），
 * 不是扁平的任务对象。工具层必须从 `task` 里取 task_id / lease_id。
 */
export interface V3ClaimEnvelope {
  task: V3Task
  inputs?: V3ClaimInput[]
}

export interface V3Attachment {
  id: number
  project_id?: number | null
  task_id?: number | null
  material_id: number
  role: 'input' | 'output'
  sort_no: number
  create_time: string
}

/**
 * 附件写入入参。
 *
 * `POST /v1/tasks/attach` 与 `POST /v1/projects` 的 `tasks[].attachments` 是**同一份形状**
 * （`material_id` 必填；`role` 只允许 `input` / `output`；`sort_no` 可省，缺省由平台取 0），
 * 所以只有这一个定义，不按调用点各造一套。
 */
export interface V3AttachmentInput {
  material_id: string
  role: 'input' | 'output'
  sort_no?: number
}

export interface V3Event {
  id: number
  event: string
  actor?: string | null
  detail_json: string
  create_time: string
}

export interface V3Decision {
  id: number
  task_id: string
  gate: V3TaskKind
  material_id?: number | null
  decision: 'approve' | 'reject'
  decided_by: string
  reason?: string | null
  create_time: string
}

export interface V3Material {
  material_id: string
  kind: string
  version: number
  title: string
}

/** worker 注册表的**列表项**（`GET /v1/workers` 的 `items[]`）。 */
export interface V3Worker {
  worker_id: string
  state: 'idle' | 'busy'
  current_task_id?: number | null
  current_lease_id?: string | null
  last_seen: string
  /**
   * 最近一次成功心跳上报的元数据（issue #249 起列表项也带，与详情的 `metadata` 同源同形，
   * 同一行同一时刻逐字节相同；平台缺省给 `{}` 而不是缺键）。
   *
   * 类型只能是 `unknown`：平台透传库里 `metadata_json` 的原文，**服务端可能返回非对象**
   * （数组 / 字符串 / 数字 / `null`），声明成 `Record<string, unknown>` 会让
   * `Object.entries(worker.metadata)` 通过编译却在运行时抛错。**读之前先判形状**
   * （`typeof v === 'object' && v !== null && !Array.isArray(v)`），判不出来就当「没有可读元数据」，
   * 不要直接展开。声明为可选是为了兼容还没带该字段的旧平台（回退窗口内不会因为缺键报错）。
   */
  metadata?: unknown
}

export interface V3List<T> {
  items: T[]
}

/**
 * 任务类型（`GET /v1/flow` 的 `kinds[]`，方案 §6.2）。
 *
 * 两类共用一个数组：业务类型（`platform: false`，可手工建、进阶段白名单）与平台类型
 * （`platform: true`：`orchestrate` / `settle`，只由平台在阶段转移时创建）。
 * 客户端必须按 `platform` 把它们从「新建任务」的候选里排除。
 */
export interface V3FlowKind {
  /** 类型 id（平台落库的整数，`tasks.kind`）。 */
  id: number | string
  /** 类型 name（对外标识，agent 建任务 / 认领时按它填 `kind`）。 */
  name: string
  /** 显示名；未配置时等于 name。 */
  label: string
  /** 该类型的交付物素材类别（`requirement` / `design` / `plan` / `report` / …）。 */
  material: string
  /** 平台类型标记：`orchestrate` / `settle` 为 true，手工建会被平台 400 `platform_kind` 拒。 */
  platform: boolean
}

/**
 * 阶段（`GET /v1/flow` 的 `stages[]`，配置 scheme 3 起的两段形状）。
 *
 * 数组顺序就是执行顺序；`kinds` 是**业务类型 name** 的白名单（平台类型永不在里面）。
 * 老平台（scheme 2 及更早）的 `stages[]` 里叫 `description` 而不是 `label`/`kinds`——
 * 那种回包由 `flow-compat.ts` 在渲染前就判成不兼容并显式报错，不在这里做兼容回落。
 */
export interface V3FlowStage {
  /** 阶段 id（`project_stages.flow_stage_id`，与类型 id 无关）。 */
  id: number | string
  /** 阶段 name（对外标识，也是阶段身份快照 `stage_key` 的来源）。 */
  name: string
  /** 阶段显示名；未配置时等于 name。 */
  label: string
  /** 最后阶段标记（`closing: true`）。 */
  closing?: boolean
  /** 本阶段接受的任务类型 name 白名单（只含业务类型）。 */
  kinds: string[]
}

/**
 * `GET /v1/flow` 的回包（配置 scheme 3 起，方案 §6.2）。
 *
 * 两段一起消费：`kinds[]` 是类型目录，`stages[]` 是阶段序列。`scheme` 是**平台配置指纹
 * 的版本号**，不是回包形状的版本号：scheme 3 与 4 的回包形状一致（4 只多了任务类型级的
 * `skipReview` 配置项，不动这里的 JSON）。本 kit 按**形状**校验——`scheme >= 3` 可消费，
 * 高于 kit 验证过的版本时放行并带一句提示；`scheme < 3`（含缺失）由 `flow-compat.ts`
 * 直接报错，不静默降级成「把阶段名当类型名渲染」（方案 §10.2 R2）。
 */
export interface V3Flow {
  /** 内置默认流程标记（`flow` 段整段删掉时为 true）。 */
  default?: boolean
  /** 配置来源（文件路径 / `"builtin"`）。 */
  source?: string
  /** 配置指纹的版本号（平台配置 scheme）；本 kit 要求 >= 3，按回包形状判定。 */
  scheme?: number
  /** 配置指纹（随 scheme 的算法变化）。 */
  fingerprint?: string
  kinds?: V3FlowKind[]
  stages?: V3FlowStage[]
}

/**
 * 阶段行（`GET /v1/stages`，方案 §6.3）。
 *
 * **没有「当前阶段」字段**：哪一个是当前阶段由 `status === 'open'` 决定（一个项目至多
 * 一个 open 阶段），客户端在列表里挑那一条即可。
 *
 * `handoff_md` / `issues` / `settled_at` 就是「结算结果记录在阶段中」的对外表达：
 * 一次结算的结果在阶段对象上一次看全，不必回查结算任务的材料。
 */
export interface V3StageIssue {
  /** 问题归属阶段（阶段 key / label / 序号，平台解析后落 key）。 */
  stage?: string
  /** 一句话问题。 */
  detail?: string
}

export interface V3Stage {
  /** 阶段行业务编号 `ps_<ULID>`。 */
  stage_id: string
  /** 阶段 name 快照（`stage_key`）。 */
  key: string
  /** 阶段显示名快照。 */
  label: string
  /** 配置序列里的位置（1..M），不是项目内第几条：中间起步的项目行号是 N..M。 */
  ordinal: number
  /** 三态：`pending` / `open` / `done`（「已退回」是前端派生，不落库）。 */
  status: 'pending' | 'open' | 'done'
  /** 白名单快照（业务类型；平台类型永不在里面）。 */
  kinds: Array<{ id: number | string; name: string; label: string; material: string }>
  /** 结算产出：交接事项（Markdown，未结算时为空串）。 */
  handoff_md: string
  /** 结算产出：问题清单（`issues_json` 展开）。 */
  issues: V3StageIssue[]
  /** 最近一次结算交付时间；`null` = 还没结算过。 */
  settled_at?: string | null
  /** 派结算的人（自述字段）。 */
  settled_by?: string | null
  /** 谁点的推进（自述字段）。 */
  decided_by?: string | null
  done_at?: string | null
  /** 本阶段未完成的业务任务数（平台类型不计）。 */
  open_tasks: number
  /** 本阶段已完成的业务任务数。 */
  done_tasks: number
  /** 派生字段：本阶段未终态的结算任务；非空即「结算在跑」。 */
  settling_task_id?: string | null
  /** 派生字段：最后一次已交付的结算任务。 */
  last_settle_task_id?: string | null
  /** 阶段动作流水（`notes_json` 展开）。 */
  notes?: Array<Record<string, unknown>>
}

export interface V3StageList {
  items: V3Stage[]
  /**
   * 配置里的阶段总数 M（issue #209 A-3），**不是** `items.length`。
   * 从第 N 段起步的项目只有 N..M 行（`items.length = M - N + 1`），
   * 而它仍属于一条 M 段的序列；「第 x / y 段」的分母只能取这个值。
   * 单阶段查询（`?id=`）不带该字段。
   */
  stage_total: number
}

/**
 * `POST /v1/projects` 里一条待预置的任务（契约：与 `POST /v1/tasks` 的 body 对齐、去掉
 * `project_id`——外层调用已经指了项目——再加一个可选的 `attachments`）。
 *
 * 用 `Omit` 而不是照抄一遍字段：`POST /v1/tasks` 将来加字段时这里自动跟上，不会各说一套。
 */
export type V3ProjectCreateTaskInput = Omit<V3TaskCreateInput, 'project_id'> & {
  /** 该任务的附件（可选）；`sort_no` 不填就是平台默认值，客户端不替调用方补。 */
  attachments?: V3AttachmentInput[]
}

export interface V3ProjectCreateInput {
  product_id: string
  name: string
  context_md?: string
  /**
   * 起始阶段（配置里的阶段 name，如 `delivery`，大小写敏感）：只物化该段及其后的阶段，
   * `ordinal` 沿用配置位置（N..M）。缺省 / 空串 = 从第一阶段起步（今天的行为）。
   * 未知 name 或非字符串都是 400 invalid_argument，details.field = start_stage。
   */
  start_stage?: string
  /**
   * 建项时顺带预置的业务任务（可选）。
   *
   * **不传 / `null` / 空数组是同一件事**：不产生业务工作，行为与 `tasks` 出现之前逐字节
   * 一致（同样的开场编排卡、同样的阶段行、同样的回包）。非空数组时这些任务与它们的附件
   * 和项目在**同一个事务**里落库。见 `api/openapi.yaml` 的 `createProject`。
   */
  tasks?: V3ProjectCreateTaskInput[]
}

export interface V3TaskCreateInput {
  project_id: string
  task_id?: string
  parent_task_id?: string
  kind: V3TaskKind
  title: string
  description_md?: string
  context_md?: string
  priority?: number
  max_attempts?: number
  depends_on?: string[]
}

/**
 * `PATCH /v1/tasks?id=`（operationId `updateTask`）的请求体。
 * 只更新传入的字段：未传（`undefined`）的字段保持库里原值，空串 / `0` 表示清空。
 * `title` 传入时必填（空串是 400）——无标题的卡既没法审，也没法在看板上找到；
 * 一个字段都不传同样是 400；`in_progress` 与终态（`done` / `failed` / `cancelled`）是 409，
 * `pending` / `ready` / `in_review` 可改。
 */
export interface V3TaskUpdateInput {
  title: string
  description_md?: string
  context_md?: string
  priority?: number
}

/**
 * `POST /v1/workers/heartbeat` 的请求体形状（`worker_id` 由客户端生成并持久化，必填）。
 *
 * **这是唯一一处声明**：{@link V3Client.heartbeatV3}、`client.ts` 的 `heartbeatV3` /
 * `createWorkerClient.heartbeat`、以及 `pull-worker.ts` 的心跳循环都复用它——
 * 新增请求字段只改这里，`worker_name` 的可选性也就只有一种说法（各处一致）。
 *
 * `worker_name` 与 `metadata` 平级、是独立字段（ADR-0005 §1.1）：省略按空串
 * 上报（心跳**恒发该键**，不依赖服务端缺省）。32 码点的长度校验只在配置解析
 * （`config.ts` 的 `resolveConfig`）做一次，发送路径不重复校验、也不截断。
 */
export interface WorkerHeartbeatRequest<Kind extends string = V3TaskKind> {
  worker_id: string
  state: 'idle' | 'busy'
  /** 声明可执行的环节 name（必填；每次心跳整体覆盖）。 */
  kinds: readonly Kind[]
  worker_name?: string
  metadata: Record<string, unknown>
}

/** V3 客户端扩展：工具层只依赖这些方法。 */
export interface V3Client {
  createV3Project(input: V3ProjectCreateInput): Promise<ApiResult<V3Project>>
  closeV3Project(input: { id: string; force?: boolean }): Promise<ApiResult<unknown>>
  reopenV3Project(input: { id: string }): Promise<ApiResult<unknown>>
  getV3Project(input: { id: string }): Promise<ApiResult<V3Project>>
  listV3Projects(query?: {
    product_id?: string
    status?: 'open' | 'closed'
    after_id?: number
    limit?: number
  }): Promise<ApiResult<V3List<V3Project>>>
  createV3Task(input: V3TaskCreateInput): Promise<ApiResult<V3Task>>
  /**
   * 修改任务（`PATCH /v1/tasks?id=`）：`pending` / `ready` / `in_review` 可改，`in_progress`
   * 与终态（`done` / `failed` / `cancelled`）409。只更新传入字段，未传保持原值，空串 / `0` 表示清空；
   * `title` 传入时必填。见 {@link V3TaskUpdateInput}。
   */
  updateV3Task(input: { id: string; body: V3TaskUpdateInput }): Promise<ApiResult<V3Task>>
  getV3Task(input: { id: string }): Promise<ApiResult<V3Task>>
  listV3Tasks(query?: {
    project_id?: string
    kind?: V3TaskKind
    status?: V3TaskStatus
    limit?: number
  }): Promise<ApiResult<V3List<V3Task>>>
  claimV3Task(input: { worker_id: string; kind: V3TaskKind }): Promise<ApiResult<V3Task>>
  renewV3Task(input: { task_id: string; lease_id: string }): Promise<ApiResult<{ task_id: string; lease_id: string; lease_until: string }>>
  /**
   * 交付任务（`POST /v1/tasks/report`）。`lease_id` 按状态可选：`in_progress` 必须带且匹配当前租约；
   * `in_review` 重交必须**省略** `lease_id`——带旧租约（非空）一律 409 `lease_lost`。
   * 服务端先 `TrimSpace` 再判空，所以空串 / 空白等同没带：客户端本来就不发该键（见 `client.ts` 的 `reportV3Task`）。
   */
  reportV3Task(input: { task_id: string; lease_id?: string; material_id: string }): Promise<ApiResult<V3Task>>
  createV3Material(input: { kind: string; title: string; body_md: string; source_material_id?: string }): Promise<ApiResult<V3Material>>
  attachV3(input: {
    project_id?: string
    task_id?: string
  } & V3AttachmentInput): Promise<ApiResult<V3Attachment>>
  heartbeatV3(input: WorkerHeartbeatRequest): Promise<ApiResult<unknown>>
  getV3Inbox(): Promise<ApiResult<V3List<V3Task>>>
  /** `GET /v1/flow`：当前流程的类型目录 + 阶段序列（配置 scheme 3 起的两段形状）。 */
  getV3Flow(): Promise<ApiResult<V3Flow>>
  /** `GET /v1/stages?id=` / `?project_id=`：阶段行（结算结果在这里）。 */
  listV3Stages(query: { id?: string; project_id?: string }): Promise<ApiResult<V3Stage | V3StageList>>
  listV3Events(query: { task_id: string; limit?: number }): Promise<ApiResult<V3List<V3Event>>>
  listV3Decisions(query: { task_id: string; limit?: number }): Promise<ApiResult<V3List<V3Decision>>>
  listV3Workers(query?: { limit?: number }): Promise<ApiResult<V3List<V3Worker>>>
}
