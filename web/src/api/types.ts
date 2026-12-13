/**
 * 任务类型 = 流程配置里某个环节的 `stage.name`（唯一对外标识）。
 *
 * 词汇由 `GET /v1/flow` 的 `stages[].name` 给出，前端不再写死联合类型：
 * 配置里加一个环节（如 `safety_review`），只要重启后端就能出现新类型，
 * 不需要改前端代码与类型。显示名一律取 DTO 的 `kind_label`（缺省 = name）。
 */
export type TaskKind = string
export type TaskStatus =
  | 'pending'
  | 'ready'
  | 'in_progress'
  | 'in_review'
  | 'done'
  | 'failed'
  | 'cancelled'

export interface Product {
  product_id: string
  name: string
  git_url: string
  description?: string | null
  license?: string | null
  /** `GET /v1/products?id=` 已返回；列表响应可能缺省，缺省时回退调用方的本地计数。 */
  project_count?: number
}

export interface Project {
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

export interface Task {
  task_id: string
  project_id: string
  parent_task_id?: string | null
  /** 环节 name（例：`design`；配置里新加的环节也是原值），不是显示名 */
  kind: TaskKind
  /** 环节 id（= 库里的 `tasks.kind` 整数），前端不使用，留着便于排查 */
  kind_id?: number
  /** 显示名：配置的 `label`，未配置时后端回退成 name；徽标用这个 */
  kind_label?: string
  /** 交付物素材类别（`requirement|design|plan|report|context|other`） */
  material_kind?: string
  title: string
  description_md: string
  context_md: string
  priority: number
  status: TaskStatus
  attempt: number
  max_attempts: number
  lease_id?: string | null
  lease_until?: string | null
  worker_id?: string | null
  /**
   * 租约持有者的名称（任务读接口 LEFT JOIN workers 带出，方案 §4.3）。
   *
   * 只有「租约中且节点行存在」时才出现在响应里：未命名时是空串（空串是一个值，不是缺键），
   * 没有节点行 / 不在租约中时整体缺键。显示规则收在 features/task-detail/worker-name.ts。
   */
  worker_name?: string | null
  reason?: string | null
  /**
   * 任务挂在哪一条阶段上（方案 §4.2 `tasks.project_stage_id`）：阶段业务号 `ps_…`。
   * 旧任务是 NULL——它们不参与阶段闸门，界面上按「无阶段」渲染。
   */
  project_stage_id?: string | null
  /** 阶段 key 快照（与 `Stage.key` 同源）；平台任务与旧任务可能为空 */
  stage_key?: string | null
  /** 阶段显示名快照；徽标/详情用这个，不走配置反查 */
  stage_label?: string | null
  /**
   * 这个**任务类型**现在要不要人审（后端派生字段，方案 §5.3）= `!skipReview(kind)`。
   *
   * `false` 表示这类卡「交付即完结」：交付直接 done、不进 in_review，decide 会被
   * 409 `review_not_required` 拒掉。它是派生值不是历史记录——配置一改，老卡的取值也跟着变；
   * 「当时谁审过」看 `GET /v1/decisions`。
   *
   * 声明为可选只为兼容更早的服务端（缺字段 = 不渲染免审说明），新服务端恒返回。
   */
  review_required?: boolean
  create_time: string
  update_time: string
}

export interface AttachmentRef {
  material_id: string
  title: string
  kind: string
  role: 'input' | 'output'
  /**
   * 简报指向它解释的那一版正文。接口本来就在返回（`v3ClaimInput`），这里补声明：
   * `lib/current-versions` 的「简报跟随正文」（R-e）需要它。
   */
  source_material_id?: string
}

/**
 * 阶段的三态（方案 §3.2）：未到 / 进行中 / 已完成。
 *
 * 「已退回」**不是**第四种状态：回退把下游一律置回 `pending`（§7.6），界面上那个徽标由
 * `status === 'pending'` 且 `notes` 里存在 `action === 'suspended'` 派生（`lib/stage.ts`）。
 */
export type StageStatus = 'pending' | 'open' | 'done'

/** `GET /v1/stages` 的 `kinds[]`：阶段白名单快照（只含业务任务类型，平台类型由 R9 挡在配置期） */
export interface StageKind {
  id: number
  name: string
  label: string
  material: string
}

/** `issues_json` 的一条：`{stage, detail}`（方案 §7.4），`stage` 写 key 或 label 都算命中 */
export interface StageIssue {
  stage?: string
  detail?: string
}

/**
 * `notes_json` 的一条（阶段动作流水，方案 §8.2）。
 *
 * 字段都是 omitempty：一个结构承载全部动作，缺键表示「这个动作与任务无关」，
 * 而不是「这个动作的任务是空串」。`action` 的 6 个取值见 `lib/stage.ts` 的 `NOTE_LABEL`。
 */
export interface StageNote {
  at?: string
  action?: string
  by?: string
  task?: string
  settle?: string
  reason?: string
  /**
   * `settle` 专用：这次派结算的来源（方案 §3.4）。
   * `auto` = 平台在业务卡进入终态后自动派出；`manual` = 人点的「派结算 / 重派结算」。
   * **本功能上线前的旧记录没有这个键**——读侧一律当人工，不补默认值、不改写历史流水。
   */
  source?: string
  /** `suspended` 专用：退回来源阶段的显示名（时间线直接渲染，不做 ordinal → label 映射） */
  from?: string
  from_key?: string
  suspended?: number[]
}

/**
 * `GET /v1/stages` 的一行（阶段读模型，方案 §6.3）。
 *
 * **没有 `current_stage`**：一个项目恰好一行 `status = open`，客户端自己挑那一条。
 * 两个派生字段由后端从任务表查出来，客户端**不从 `notes` 反推**：
 * `settling_task_id` 非空 = 结算任务在跑；`last_settle_task_id` = 上次结算任务号。
 */
export interface Stage {
  stage_id: string
  /** 阶段 key（= 配置里的 `stages[].name`），任务 DTO 的 `stage_key` 指向它 */
  key: string
  /** 显示名快照：配置改了不影响在跑项目 */
  label: string
  /**
   * 在**配置序列**里的位置（1..M），不是项目内的第几条：从第 N 段起步的项目行号是 N..M。
   * 与 `StageList.stage_total` 配对渲染「第 ordinal / stage_total 段」。
   */
  ordinal: number
  status: StageStatus
  kinds?: StageKind[]
  /** 结算交接事项（markdown，标题层级从 h3 起） */
  handoff_md?: string
  issues?: StageIssue[]
  settled_at?: string | null
  settled_by?: string | null
  decided_by?: string | null
  done_at?: string | null
  /** 未完成**业务**任务数（平台任务不计，与 §7.8 同口径） */
  open_tasks: number
  done_tasks: number
  notes?: StageNote[]
  settling_task_id?: string | null
  last_settle_task_id?: string | null
}

/**
 * `GET /v1/projects/materials` 的一行：材料按任务归属，项目视图是派生结果。
 * source_material_id 把简报指向它解释的那一版正文；普通产物为空。
 *
 * `task_id` 是产出这条材料的任务业务号（`internal/api/v3_handlers.go` 的 `v3ProjectMaterialItem`
 * 一直在返回它），资料区的 (任务, kind) 去重靠它。声明为可选：响应缺该字段（旧后端窗口）时
 * `lib/current-versions` 按 R-g 当作「每条各成一版」不隐藏，而不是静默藏件。
 */
export interface ProjectMaterial extends AttachmentRef {
  source_material_id?: string
  task_id?: string
}

/**
 * `GET /v1/workers` 的一行（字段见 `internal/api/v3_handlers.go` 的 `v3WorkerResponse`；
 * 真正挂载的是 V3 路由，见 `cmd/echuan/main.go` 的 `NewRouterV3`）。
 *
 * `current_work_item_id` 是**任务业务标识**（`t_...` 字符串），不是自增 id；
 * 无当前任务时后端返回显式 null。此处曾按 V3 行 id 口径写成数字型任务 id 字段，
 * 与实际响应不一致，导致忙碌节点的「当前任务」取不到值（issue #89 C1 / E4）。
 * V3 响应里的自增行 id 字段（旧字段）仍保留给潜在消费者，前端不使用。
 */
export interface Worker {
  worker_id: string
  state: 'idle' | 'busy'
  current_work_item_id: string | null
  last_seen: string
  /**
   * 服务端按 `last_seen + worker_ttl` 推导的在线态（`domain.Presence`），只有 `active` / `offline`。
   *
   * 过期判定**只**认这个字段：`worker_ttl` 只有服务端知道，前端不再用 `last_seen` + 本地阈值兜底。
   * 类型上放宽为可选字符串：响应缺字段或取值非法时按「不是 offline」处理（不淡底、不计数），
   * 而不是把缺字段误判成过期。
   */
  presence?: string
  /**
   * 最近一次心跳上报的 metadata 原文（列表与详情同源，见 `design/screens/workers.md` §8）。
   *
   * 服务端整体替换存的是原始 JSON、按原样透传：可能是对象，也可能是合法但非对象的 JSON
   * （数组 / 字符串 / 数字）或 null；心跳没报过、以及脏行都退化为 `{}`。所以这里只能标
   * `unknown`——「有没有可读的键值」由显示层判定（`features/workers/metadata.ts`），
   * 类型层不假装它一定是对象。缺字段也不崩：按「没有元数据」处理。
   */
  metadata?: unknown
}

export interface ListResponse<T> {
  items: T[]
}

/**
 * `GET /v1/projects` 的一页（游标分页，issue #289 全局项目列表）。
 *
 * `next_after_id` 是**本页最后一行的自增 id**（页序是 `id DESC`，所以它是"下一页的起点"），
 * 回传时作 `after_id`；取到空页时后端写 0。
 *
 * 前端**不用它判断"有没有下一页"**（design/screens/projects-all.md「自动刷新」：后端对任何一页
 * 都回游标，空不空都能回一个数）——判据是"这一页取回几条"：满 `limit` 条才认为可能还有下一页。
 */
export interface ProjectPage extends ListResponse<Project> {
  next_after_id: number
}

/**
 * `GET /v1/stages?project_id=` 的响应（issue #209 A-3）。
 *
 * `stage_total` 是**配置里的阶段总数 M**，不是 `items.length`：从第 N 段起步的项目只有
 * N..M 行（`items.length = M - N + 1`），而它仍属于一条 M 段的序列。
 * 「第 x / y 段」的分母只能取 `stage_total`；取条目数会把中间起步的项目显示成
 * 「第 N / (M-N+1) 段」，这是本接口明确不再支持的口径。
 *
 * 单阶段形式（`GET /v1/stages?id=`）返回裸 `Stage`，不带该字段：一段不需要分母。
 */
export interface StageList extends ListResponse<Stage> {
  stage_total: number
}

/**
 * `GET /v1/flow` 的 `kinds[]`：业务任务类型目录（配置 v3，方案 §6.2）。
 *
 * 只有 `name` / `label` 对界面有意义：提交给 `POST /v1/tasks` 的 `kind` 与筛选下拉的 value 都用
 * `name`，显示用 `label`（后端保证「未配置 label 时 = name」）。
 *
 * `platform: true` 的是两个内置平台类型（`orchestrate` / `settle`）：它们不是配置、
 * 不能手工建，「新建任务」的类型下拉里**永不出现**（靠白名单交叉天然过滤，见 `lib/flow`）。
 */
export interface FlowKind {
  id: number
  name: string
  label: string
  /** 产物类别（`requirement|design|plan|report`），界面不消费，留给运维排查 */
  material: string
  /** true = 平台内置类型（编排 / 结算）：不可选中、不进任何阶段白名单 */
  platform: boolean
}

/**
 * `GET /v1/flow` 的 `stages[]`：阶段定义（配置 v3 的 `flow.stages`），数组顺序 = 执行顺序。
 *
 * `kinds` 是该阶段接受的任务类型**白名单**（业务 type name，配置期 R9 已挡住平台类型）：
 * 新建任务的下拉 = 当前 open 阶段的这份白名单，平台类型因此天然选不到。
 */
export interface FlowStage {
  id: number
  name: string
  /** 显示名；后端保证「未配置 label 时 = name」，所以界面可以无条件用 */
  label: string
  /** 末段标记（`closing: true` 只能出现在最后一个阶段） */
  closing?: boolean
  /** 白名单：该阶段接受的业务类型 name */
  kinds: string[]
}

/**
 * `GET /v1/flow` 的快照（配置 v3，两段式：任务类型 `kinds[]` + 阶段 `stages[]`）。
 *
 * 界面消费方式：类型徽标/筛选取 `kinds[]`（按 `platform` 过滤），阶段白名单与执行顺序取
 * `stages[]`。`scheme` 是指纹口径版本（v3 = 3），只在排查兼容问题时看。
 */
export interface Flow {
  default: boolean
  source: string
  /** 指纹口径版本（配置 v3 = 3）；旧后端窗口可能缺该键 */
  scheme?: number
  fingerprint: string
  kinds: FlowKind[]
  stages: FlowStage[]
}
