import type {
  AttachmentRef,
  Flow,
  ListResponse,
  Product,
  Project,
  ProjectMaterial,
  ProjectPage,
  Stage,
  StageList,
  Task,
  TaskKind,
  TaskStatus,
  Worker,
} from './types'

const BASE = ''

/**
 * 接口错误。
 *
 * `code` 是后端 `ErrorBody.code`（`internal/api/errors.go`）：阶段闸门的 409 各有
 * 一个码（`settle_required` / `stage_has_open_cards` / `stage_not_open` / `stage_not_done` /
 * `no_open_stage`），界面据**码**决定行内落点与出口文案，不去解析中文 `message`。
 * 缺字段时为空串（旧后端窗口 / 非 JSON 错误体），调用方按「未知错误」处理。
 *
 * `requestId` 是后端 `ErrorBody.request_id`（`internal/api/errors.go` 的 `RequestID`）：
 * 服务端访问日志每条都打同一个值（`internal/api/middleware.go` 的 AccessLog），所以它能把
 * 「用户报错 → 按 id 去服务端日志对账」串起来。同样是**加性**字段：旧后端窗口 / 非 JSON 错误体 /
 * 空串一律空串，既不改变上面 status / message / code 的取值语义，也不参与任何错误分支的判定。
 */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly code = '',
    readonly requestId = '',
  ) {
    super(message)
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`${BASE}${path}`, {
    ...init,
    headers: {
      ...(init?.body === undefined ? {} : { 'content-type': 'application/json' }),
      ...(init?.headers ?? {}),
    },
  })
  if (response.status === 204) return undefined as T
  const text = await response.text()
  const body = text === '' ? undefined : JSON.parse(text)
  if (!response.ok) {
    throw new ApiError(
      response.status,
      body?.message ?? `HTTP ${response.status}`,
      body?.code ?? '',
      // 只有真的是字符串才带出来：字段缺失 / null / 非字符串一律空串，不往界面塞 "undefined"
      typeof body?.request_id === 'string' ? body.request_id : '',
    )
  }
  return body as T
}

const q = (params: Record<string, string | number | undefined>) => {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== '') search.set(key, String(value))
  }
  const text = search.toString()
  return text === '' ? '' : `?${text}`
}

export const api = {
  /**
   * `GET /v1/flow`：当前进程实际加载的环节表（配置里加了环节并重启，这里就多一段）。
   *
   * 类型下拉与筛选的唯一来源；失败时界面回退本地 4 个默认 name→中文映射（见 `lib/flow`），
   * 不影响已有卡片渲染（卡片显示名来自任务 DTO 的 `kind_label`）。
   */
  getFlow: () => request<Flow>('/v1/flow'),

  listProducts: () => request<ListResponse<Product>>('/v1/products'),
  getProduct: (id: string) => request<Product>(`/v1/products${q({ id })}`),
  createProduct: (body: { product_id: string; name: string; git_url: string }) =>
    request<Product>('/v1/products', { method: 'POST', body: JSON.stringify(body) }),

  listAllProjects: (status?: 'open' | 'closed') => request<ListResponse<Project>>(`/v1/projects${q({ status })}`),
  /**
   * `GET /v1/projects` 的一页（游标分页，issue #289 全局项目列表）。
   *
   * 与 `listAllProjects` 同一条接口、同一个后端排序（`id DESC`），区别只在显式带 `limit` /
   * `after_id` 并返回游标：分页与"按已加载页重放"都靠它。没有游标时（首屏）不传 `after_id`。
   */
  listProjectPage: (query: { status?: 'open' | 'closed'; limit?: number; afterId?: number }) =>
    request<ProjectPage>(
      `/v1/projects${q({ status: query.status, limit: query.limit, after_id: query.afterId })}`,
    ),
  // 顺序与筛选只有一个真相：服务端（`id DESC` + 可选 `product_id`/`status`，ADR-0002 §2）。
  // 前端不排序、不按状态过滤，只把两个参数原样传下去（空串由 `q` 视同不传，与后端 `TrimSpace` 口径一致）。
  listProjects: (query: { productId: string; status?: 'open' | 'closed' }) =>
    request<ListResponse<Project>>(`/v1/projects${q({ product_id: query.productId, status: query.status })}`).then(
      result => ({
        ...result,
        // ADR-0002 §4 C3（方案 §8.2「旧后端窗口」）：1 行防御性再过滤，兜住「新前端 + 未升级后端」——
        // 旧后端忽略 `product_id` 会返回他产品的项目，不兜就会串产品显示。这是部署防线，不是筛选机制。
        items: result.items.filter(project => project.product_id === query.productId),
      }),
    ),
  getProject: (id: string) => request<Project>(`/v1/projects${q({ id })}`),
  getProjectMaterials: (id: string) => request<ListResponse<ProjectMaterial>>(`/v1/projects/materials${q({ id })}`),
  createProject: (body: { product_id: string; name: string; context_md?: string }) =>
    request<Project>('/v1/projects', { method: 'POST', body: JSON.stringify(body) }),
  closeProject: (id: string, force = false) =>
    request<void>(`/v1/projects/close${q({ id, force: force ? '1' : undefined })}`, { method: 'POST' }),
  reopenProject: (id: string) =>
    request<void>(`/v1/projects/reopen${q({ id })}`, { method: 'POST' }),

  listTasks: (query: {
    project_id?: string
    kind?: TaskKind | ''
    status?: TaskStatus
    /** 阶段业务号（`ps_…`）：§6.1 新增的过滤，阶段面板与「按阶段」逐段拉 */
    stage_id?: string
    limit?: number
  }) => request<ListResponse<Task>>(`/v1/tasks${q(query)}`),
  getTask: (id: string) => request<Task>(`/v1/tasks${q({ id })}`),
  createTask: (body: {
    project_id: string
    kind: TaskKind
    title: string
    description_md?: string
    context_md?: string
    depends_on?: string[]
    priority?: number
  }) => request<Task>('/v1/tasks', { method: 'POST', body: JSON.stringify(body) }),
  updateTask: (id: string, body: { title: string; description_md?: string; context_md?: string; priority?: number }) =>
    request<Task>(`/v1/tasks${q({ id })}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteTask: (id: string) => request<void>(`/v1/tasks${q({ id })}`, { method: 'DELETE' }),
  decideTask: (body: { task_id: string; decision: 'approve' | 'reject'; material_id?: string; decided_by: string; reason?: string }) =>
    request<Task>('/v1/tasks/decide', { method: 'POST', body: JSON.stringify(body) }),
  resetTask: (task_id: string) =>
    request<Task>('/v1/tasks/reset', { method: 'POST', body: JSON.stringify({ task_id }) }),

  dependencies: (taskId: string) =>
    request<ListResponse<string>>(`/v1/tasks/dependencies${q({ task_id: taskId })}`),
  attachments: (taskId: string) =>
    request<ListResponse<AttachmentRef>>(`/v1/tasks/attachments${q({ task_id: taskId })}`),
  uploadMaterial: (body: { kind: string; title: string; body_md: string }) =>
    request<{ material_id: string }>('/v1/materials', { method: 'POST', body: JSON.stringify(body) }),

  /**
   * `GET /v1/stages`：阶段读模型（方案 §6.3）。`id` 与 `project_id` 二选一，
   * `id` 返回单条，`project_id` 返回该项目全部阶段（按 ordinal 升序，服务端保证）
   * 与 `stage_total`（配置阶段总数 M）。分母用它，不用 `items.length`：
   * 中间起步的项目只有 M-N+1 行（issue #209 A-3）。
   */
  listStages: (projectId: string) => request<StageList>(`/v1/stages${q({ project_id: projectId })}`),
  getStage: (id: string) => request<Stage>(`/v1/stages${q({ id })}`),

  /**
   * 派（或重派）一条阶段的结算任务：201 = 新派了一张，200 = 复用了在跑的那张（幂等）。
   * `actor` 是页头身份（自述，不做鉴权）。
   */
  settleStage: (body: { stage_id: string; actor: string }) =>
    request<{ settle_task_id: string; reused: boolean }>('/v1/stages/settle', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  /** 推进：完成当前阶段并打开下一段（末段时 `next_stage` 为 null），同事务建编排任务 */
  advanceStage: (body: { stage_id: string; actor: string }) =>
    request<{ stage: Stage; next_stage: Stage | null; created_task_id: string }>('/v1/stages/advance', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  /** 回退：把一条已完成阶段重新打开，下游有过的阶段一律退回待开始 */
  rollbackStage: (body: { target_stage_id: string; actor: string; reason?: string }) =>
    request<{ stage: Stage; suspended: Stage[]; created_task_id: string }>('/v1/stages/rollback', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  inbox: () => request<ListResponse<Task>>('/v1/inbox'),
  listWorkers: () => request<ListResponse<Worker>>('/v1/workers'),
}

export const materialURL = (materialId: string) => `/v1/materials${q({ id: materialId })}`
