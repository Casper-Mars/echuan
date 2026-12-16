/**
 * V3 工具面：21 个工具（11 写 + 10 读）。
 *
 * 与 v2 的差异：
 * - `work_*` 全部改为 `task_*`；交付物统一走任务附件；
 * - 删除需求写入 / 提交评审 / 方案创建 / 方案修订 / 拆分计划 / 资料包；
 * - 新增 `task_attach`、`project_close`、`project_reopen`；
 * - 项目只是容器，建项不再携带需求正文。
 *
 * 边界不变：工具层没有审批 / 驳回 / 取消动作，也不缓存业务状态。
 */
import { defineTool, type ToolDefinition } from '@deepseek-ai/dsh-tools'
import type { EchuanToolOptions, WorkerIdentity } from './write.js'
import { EchuanValidationError } from '../errors.js'
import { assertFlowCompat, isPlatformKind } from '../flow-compat.js'
import { createWorkerInfoTool } from './worker-info.js'
import type { Product } from '../client.js'
import {
  formatMaterial,
  formatV3Attached,
  formatV3Claimed,
  formatV3Inbox,
  formatV3Project,
  formatV3ProjectClosed,
  formatV3ProjectCreated,
  formatV3ProjectList,
  formatV3ProjectReopened,
  formatV3Products,
  formatV3ProductCreated,
  formatV3ProductUpdated,
  formatV3Reported,
  formatV3Renewed,
  formatV3StageList,
  formatV3StageRows,
  formatV3Task,
  formatV3TaskCreated,
  formatV3TaskList,
  formatV3TaskUpdated,
  isRecord,
  NO_WORK_TEXT,
  productIdOf,
  renderTextValue,
  toToolError,
} from './render.js'
import type { V3ClaimInput, V3Project, V3Task, V3TaskKind } from '../v3-types.js'

const jsonObjectSchema = { type: 'object', additionalProperties: true } as const
/** 只读工具的规范值 schema：一段渲染好的中文文本。 */
const textOutputSchema = {
  type: 'object',
  additionalProperties: false,
  properties: {
    text: { type: 'string', required: true, description: '渲染好的中文文本' },
  },
} as const

/**
 * 所有工具共用的 render：优先取规范值里的 `text`（V3 读工具与写工具都会带），
 * 拿不到时退化为缩进 JSON —— 任何情况都不返回空串（issue #65）。
 */
const renderJSON = (_args: unknown, value: unknown) => renderTextValue(value)

function requireText(value: unknown, field: string): string {
  if (typeof value !== 'string' || value.trim() === '') {
    throw new EchuanValidationError(`${field} 不能为空`, 'invalid_argument', field)
  }
  return value.trim()
}

/** 环节 name 的长度上限，与平台 R3（`name` trim 后 1–32 字符）一致。 */
const KIND_NAME_MAX_LENGTH = 32

/**
 * 校验环节 name：非空、trim 后 ≤32 字符。
 *
 * **词汇由平台裁决**（ADR-0003 D7″）：kit 不维护环节枚举，平台流程加一个环节不需要
 * 发新包。这里只拦形态错误（空串、超长），名字拼错时把请求照发，由平台 400 的
 * 「可用环节: name(label), …」原样透传给模型——那比本地白名单更准（平台才知道
 * 当前配置了哪些环节）。
 */
function requireKindName(value: unknown, field = 'kind'): V3TaskKind {
  const kind = requireText(value, field)
  // 按码点计数：环节 name 允许中文，`string.length` 数的是 UTF-16 码元。
  if ([...kind].length > KIND_NAME_MAX_LENGTH) {
    throw new EchuanValidationError(
      `${field} 超过 ${KIND_NAME_MAX_LENGTH} 字符（收到 ${[...kind].length} 字符）：${kind}。`
        + '请填平台流程里的环节 name（见 GET /v1/flow）。',
      'invalid_argument',
      field,
    )
  }
  return kind
}

/**
 * 交付物素材类别：取平台给这张卡裁定的 `material_kind`（ADR-0003 D7″）。
 *
 * 环节 → 素材类别属于**流程配置**（`flow.stages[].material`），kit 不再按 kind 本地猜。
 * 两种情况下平台给不出值，都回落 `report`：旧平台（回滚期）不带这个字段；历史卡的
 * 环节已经被从配置里删掉（平台回 `kind(<id>)` + 空 material_kind）。回落值与 0.6.10
 * 对未知 kind 的落点一致，所以默认流程下 `dev` 卡的素材类别逐字不变。
 */
function requireMaterialKind(task: V3Task | undefined): string {
  const fromPlatform = typeof task?.material_kind === 'string' ? task.material_kind.trim() : ''
  return fromPlatform === '' ? 'report' : fromPlatform
}

function requireWorker(identity: WorkerIdentity): string {
  const workerID = identity.workerId
  if (workerID === undefined || workerID.trim() === '') {
    // 平台对未注册 worker 的 claim 答 409 conflict（message 含「未注册」），
    // 本地前置拒绝沿用同一 code，恢复动作也一致：先成功发一次心跳再领卡。
    throw new EchuanValidationError(
      'worker 尚未注册（心跳循环未就绪），不能领取任务。下一步：等首轮心跳成功'
        + '（或先向 POST /v1/workers/heartbeat 发一次心跳）后再领卡；不要伪造 worker_id。',
      'conflict',
      'worker_id',
    )
  }
  return workerID
}

/**
 * 领卡回包是 envelope（`{ task, project, product, inputs, upstream, … }`），不是扁平任务；
 * 这里统一取出任务与输入物料，兼容平台将来直接回扁平任务。
 */
function unwrapClaim(data: unknown): { task: V3Task; inputs: V3ClaimInput[] } {
  if (isRecord(data) && isRecord(data['task'])) {
    const inputs = Array.isArray(data['inputs'])
      ? (data['inputs'] as V3ClaimInput[])
      : []
    return { task: data['task'] as unknown as V3Task, inputs }
  }
  return { task: data as V3Task, inputs: [] }
}

/**
 * 剔除值为 `undefined` 的键（含嵌套对象与数组元素），保证工具结果是「无损 JSON」。
 *
 * 背景（实测事故）：dsh 侧会对工具返回的规范值做 JSON 快照，对象里只要有一个
 * `undefined` 值的键，快照就不是无损的，整次调用被判成 `invalid output`
 * （`value is not lossless JSON`）——即便副作用已经成功。
 *
 * 具体表现：`echuan_task_report` 在没有简报时返回 `brief_error: undefined`，
 * 于是一次 4/4 交付全部报错，agent 只能靠额外的只读调用去确认「到底成没成」。
 *
 * 统一在写工具出口剔除 undefined，避免每个工具各自记得「只在有值时挂字段」。
 * 只递归普通对象与数组：Date / Map 等非纯 JSON 值原样透传（本就不该出现在工具结果里）。
 */
export function dropUndefined<T>(value: T): T {
  if (Array.isArray(value)) {
    return value
      .filter(item => item !== undefined)
      .map(item => dropUndefined(item)) as unknown as T
  }
  if (value !== null && typeof value === 'object') {
    const proto = Object.getPrototypeOf(value)
    if (proto !== Object.prototype && proto !== null) return value
    const out: Record<string, unknown> = {}
    for (const [key, item] of Object.entries(value as Record<string, unknown>)) {
      if (item === undefined) continue
      out[key] = dropUndefined(item)
    }
    return out as T
  }
  return value
}

function writeTool(
  name: string,
  description: string,
  parameters: Record<string, unknown>,
  run: (args: Record<string, any>) => Promise<unknown>,
): ToolDefinition {
  return defineTool({
    name,
    description,
    parameters: parameters as any,
    output: { schema: jsonObjectSchema, render: renderJSON },
    async execute(args) {
      try {
        // 出口统一净化：`undefined` 键会让整次调用被判 invalid output，见 dropUndefined 注释。
        return dropUndefined((await run(args as Record<string, any>)) as any) as any
      } catch (err) {
        return toToolError(err)
      }
    },
  })
}

/**
 * 只读工具工厂：规范值刻意收成 `{ text }`（与 V2 `read.ts` 对齐）。
 *
 * 只读工具没有第二个消费方，规范值就是模型要读的那段文本；渲染只有一条路径
 * （`renderTextValue`），因此不会出现「拿到数据但渲染成空串」的情况。
 */
function readTool(
  name: string,
  description: string,
  parameters: Record<string, unknown>,
  run: (args: Record<string, any>) => Promise<string>,
): ToolDefinition {
  return defineTool({
    name,
    description,
    parameters: parameters as any,
    output: { schema: textOutputSchema, render: renderJSON },
    async execute(args) {
      try {
        return { text: await run(args as Record<string, any>) } as any
      } catch (err) {
        return toToolError(err)
      }
    },
  })
}

export function createV3WriteTools(options: EchuanToolOptions): ToolDefinition[] {
  const { client, identity } = options

  return [
    writeTool(
      'echuan_task_claim',
      '领取一张 ready 任务（POST /v1/tasks/claim）。无任务时返回 no_work，不要当错误重试。',
      { kind: { type: 'string', required: true, description: '平台流程里的环节 name（见 GET /v1/flow）' } },
      async args => {
        // worker.poll 开启时领卡是心跳循环的职责：再手动 claim 会让同一张卡
        // 出现两个持有者（本会话 + 派单投递到的会话），两边重复干活。
        if (identity.pollEnabled === true) {
          throw new EchuanValidationError(
            'worker.poll 已开启：领卡由 worker 心跳自动完成，不能手动 claim（会让同一张卡出现两个持有者）。收到派单消息即开工。',
            'invalid_argument',
            'kind',
          )
        }
        const result = await client.claimV3Task({ worker_id: requireWorker(identity), kind: requireKindName(args.kind) })
        if (result.kind === 'empty') return { kind: 'no_work', text: NO_WORK_TEXT }
        const claimed = unwrapClaim(result.data)
        identity.notifyReported?.(claimed.task.task_id)
        return { kind: 'claimed', task: claimed.task, text: formatV3Claimed(claimed.task, claimed.inputs) }
      },
    ),
    writeTool(
      'echuan_task_renew',
      '续租一张在跑的任务（POST /v1/tasks/lease）。',
      {
        task_id: { type: 'string', required: true, description: '任务编号' },
        lease_id: { type: 'string', required: true, description: '当前租约' },
      },
      async args => {
        const input = {
          task_id: requireText(args.task_id, 'task_id'),
          lease_id: requireText(args.lease_id, 'lease_id'),
        }
        const result = await client.renewV3Task(input)
        const data = result.kind === 'empty' ? undefined : result.data
        return {
          kind: 'renewed',
          ...(data === undefined ? {} : { result: data }),
          text: formatV3Renewed(input, data),
        }
      },
    ),
    writeTool(
      'echuan_task_report',
      '交付任务（POST /v1/tasks/report）：写 output 附件并把任务转为 in_review。'
        + '在跑的卡（in_progress）必须带 lease_id 交付；不带 lease_id 时先查任务状态，'
        + '只有任务在 in_review 才按「审核中重交」发出（追加一版输出，状态仍是 in_review、不消耗 attempt），'
        + '其它状态本地拒绝（判状态那一次 GET 之后不再发报告请求）。'
        + 'brief_md 可选：一页决策简报，作为任务的第二个产物（kind=context）随交付一起提交。',
      {
        task_id: { type: 'string', required: true },
        lease_id: {
          type: 'string',
          description: '当前租约；在跑的卡必填。不带时只有任务 in_review 才按重交发出',
        },
        material_id: { type: 'string', description: '已上传的交付物编号；与 summary_md 二选一' },
        summary_md: { type: 'string', description: '交付正文；缺 material_id 时由工具创建 material' },
        material_title: { type: 'string' },
        brief_md: {
          type: 'string',
          description: '可选：一页决策简报（人类层，≤600 字）。作为任务的 context 附件提交，不替代交付正文',
        },
        brief_title: { type: 'string', description: '可选：简报标题；缺省为「<任务标题> · 决策简报」' },
      },
      async args => {
        const taskID = requireText(args.task_id, 'task_id')
        // 租约是「在跑」的凭据：任务报告后平台会清掉租约三列，所以审核中重交只能不带 lease_id。
        // 空串 / 空白按「没带」处理——绝不发空串占位（平台把「in_review 却带了 lease_id」判 409 lease_lost）。
        const leaseID = typeof args.lease_id === 'string' ? args.lease_id.trim() : ''
        const briefMD = typeof args.brief_md === 'string' ? args.brief_md.trim() : ''
        let task: V3Task | undefined
        // 不带租约就是重交通道：先查状态，只有 in_review 才发；其它状态本地拒、不再发报告请求。
        if (leaseID === '') {
          const lookup = await client.getV3Task({ id: taskID })
          if (lookup.kind === 'empty') {
            throw new EchuanValidationError('任务不存在，无法判断能否重交', 'not_found', 'task_id')
          }
          task = lookup.data
          if (task.status !== 'in_review') {
            throw new EchuanValidationError(
              `任务 ${taskID} 当前状态是 ${String(task.status ?? '（缺失）')}，不是 in_review：`
                + '在跑的卡必须带 lease_id 交付，只有审核中（in_review）的卡才能不带 lease_id 重交'
                + '（本地校验拒绝，未发报告请求）。',
              'invalid_argument',
              'lease_id',
            )
          }
        }
        // 只在需要推断资料类型或需要 project_id（提交简报）时才查任务（重交通道已经查过）。
        const needsTask = (typeof args.material_id !== 'string' || args.material_id.trim() === '') || briefMD !== ''
        if (needsTask && task === undefined) {
          const lookup = await client.getV3Task({ id: taskID })
          if (lookup.kind === 'empty') {
            throw new EchuanValidationError('任务不存在，无法推断资料类型', 'not_found', 'task_id')
          }
          task = lookup.data
        }
        let materialID = typeof args.material_id === 'string' && args.material_id.trim() !== '' ? args.material_id.trim() : ''
        if (materialID === '') {
          const summary = requireText(args.summary_md, 'summary_md')
          const created = await client.createV3Material({
            kind: requireMaterialKind(task),
            title: typeof args.material_title === 'string' && args.material_title.trim() !== ''
              ? args.material_title
              : (task?.title ?? taskID),
            body_md: summary,
          })
          if (created.kind === 'empty') {
            throw new EchuanValidationError('平台对建资料返回 204', 'unexpected_empty', 'summary_md')
          }
          materialID = created.data.material_id
        }
        // 不带 lease_id 时请求体里连这个键都没有（不是空串占位）：服务端据此走重交分支。
        const result = await client.reportV3Task(
          leaseID === ''
            ? { task_id: taskID, material_id: materialID }
            : { task_id: taskID, lease_id: leaseID, material_id: materialID },
        )
        if (result.kind === 'empty') {
          throw new EchuanValidationError('平台对交报告返回 204，没有回包可核对', 'unexpected_empty', 'material_id')
        }

        // 简报是第二个产物：交付已经被平台接收，简报失败不回滚交付，只回显错误。
        let briefMaterialID: string | undefined
        let briefError: string | undefined
        if (briefMD !== '') {
          try {
            if (task === undefined) throw new EchuanValidationError('缺少任务上下文，无法定位项目', 'not_found', 'task_id')
            const createdBrief = await client.createV3Material({
              kind: 'context',
              title: typeof args.brief_title === 'string' && args.brief_title.trim() !== ''
                ? args.brief_title
                : `${task.title} · 决策简报`,
              body_md: briefMD,
              // 简报指向它解释的那一版交付物：重提版本时一一配对，不会查出两份。
              source_material_id: materialID,
            })
            if (createdBrief.kind === 'empty') {
              throw new EchuanValidationError('平台对建简报资料返回 204', 'unexpected_empty', 'brief_md')
            }
            await client.attachV3({
              task_id: taskID,
              material_id: createdBrief.data.material_id,
              role: 'output',
            })
            briefMaterialID = createdBrief.data.material_id
          } catch (error) {
            briefError = error instanceof Error ? error.message : String(error)
          }
        }

        // 不带 lease_id = 审核中的重交（不是首次交付）：下一步文案由 formatV3Reported 按这个标志换口径，
        // 不能与下面这行补充说明互相打架。
        const resubmitted = leaseID === ''
        const lines = [formatV3Reported({
          task_id: taskID,
          material_id: materialID,
          status: result.data.status,
          resubmitted,
        })]
        if (resubmitted) {
          lines.push('- 审核中重交：追加一版产出物，任务仍是 in_review、不消耗 attempt（评审看最新那版）')
        }
        if (briefMaterialID !== undefined) {
          lines.push(`- 决策简报：${briefMaterialID}（项目输入附件，kind=context）`)
        } else if (briefError !== undefined) {
          lines.push(`- ⚠️ 决策简报未提交：${briefError}`)
        }
        return {
          kind: 'reported',
          ...(resubmitted ? { resubmitted: true } : {}),
          task: result.data,
          brief_material_id: briefMaterialID,
          brief_error: briefError,
          text: lines.join('\n'),
        }
      },
    ),
    writeTool(
      'echuan_task_create',
      '创建任务（POST /v1/tasks）。项目只是容器；依赖未满足时平台会落 pending。'
        + 'kind 只能填本阶段白名单里的业务类型 name（echuan_stage_list 里 platform=false 的条目）；'
        + 'orchestrate / settle 是平台任务类型，只由平台在阶段转移时创建，不能手工建。',
      {
        project_id: { type: 'string', required: true },
        kind: {
          type: 'string',
          required: true,
          description: '业务任务类型 name（见 echuan_stage_list；不能是 orchestrate / settle）',
        },
        title: { type: 'string', required: true },
        task_id: { type: 'string', description: '可选；缺省由平台生成 t_<ULID>' },
        parent_task_id: { type: 'string' },
        description_md: { type: 'string' },
        context_md: { type: 'string' },
        priority: { type: 'integer' },
        max_attempts: { type: 'integer' },
        depends_on: { type: 'array', items: { type: 'string' } },
      },
      async args => {
        const kind = requireKindName(args.kind)
        // 平台类型由平台在阶段转移时创建（方案 §4.3）：本地就拒，省一次必然 400 的请求，
        // 并把「那是什么、为什么不能建」说清楚（平台的 platform_kind 只说不能建）。
        if (isPlatformKind(kind)) {
          throw new EchuanValidationError(
            `kind "${kind}" 是平台任务类型（编排 orchestrate / 结算 settle），由平台在阶段转移时自动创建，`
              + '不能手工建。下一步：用 echuan_stage_list 看本阶段白名单，只建 platform=false 的业务类型；'
              + '要驱动阶段就等人在 Web 上点推进 / 结算，agent 不做这件事。',
            'platform_kind',
            'kind',
          )
        }
        const result = await client.createV3Task(({
          project_id: requireText(args.project_id, 'project_id'),
          kind,
          title: requireText(args.title, 'title'),
          task_id: typeof args.task_id === 'string' ? args.task_id : undefined,
          parent_task_id: typeof args.parent_task_id === 'string' ? args.parent_task_id : undefined,
          description_md: typeof args.description_md === 'string' ? args.description_md : undefined,
          context_md: typeof args.context_md === 'string' ? args.context_md : undefined,
          priority: typeof args.priority === 'number' ? args.priority : undefined,
          max_attempts: typeof args.max_attempts === 'number' ? args.max_attempts : undefined,
          depends_on: Array.isArray(args.depends_on) ? args.depends_on.map((v: unknown) => String(v)) : undefined,
        }) as any)
        if (result.kind === 'empty') {
          throw new EchuanValidationError('平台对建任务返回 204，没有回包可核对', 'unexpected_empty', 'project_id')
        }
        return { kind: 'task_created', task: result.data, text: formatV3TaskCreated(result.data) }
      },
    ),
    writeTool(
      'echuan_task_update',
      '修改任务（PATCH /v1/tasks?id=）：title / description_md / context_md / priority。'
        + 'pending / ready / in_review 可改；in_progress 与终态（done / failed / cancelled）409。'
        + '只更新传入字段，未传保持原值，空串 / 0 表示清空。',
      {
        id: { type: 'string', required: true },
        title: { type: 'string', required: true },
        description_md: { type: 'string' },
        context_md: { type: 'string' },
        priority: { type: 'integer' },
      },
      async args => {
        const result = await client.updateV3Task({
          id: requireText(args.id, 'id'),
          body: {
            title: requireText(args.title, 'title'),
            description_md: typeof args.description_md === 'string' ? args.description_md : undefined,
            context_md: typeof args.context_md === 'string' ? args.context_md : undefined,
            priority: typeof args.priority === 'number' ? args.priority : undefined,
          } as any,
        })
        if (result.kind === 'empty') throw new EchuanValidationError('平台返回 204', 'unexpected_empty', 'id')
        return { kind: 'task_updated', task: result.data, text: formatV3TaskUpdated(result.data) }
      },
    ),
    writeTool(
      'echuan_task_attach',
      '给项目或任务挂附件（POST /v1/tasks/attach）。project_id 与 task_id 必须二选一。',
      {
        project_id: { type: 'string' },
        task_id: { type: 'string' },
        material_id: { type: 'string', required: true },
        role: { type: 'string', required: true, description: 'input / output' },
        sort_no: { type: 'integer' },
      },
      async args => {
        const role = requireText(args.role, 'role')
        if (role !== 'input' && role !== 'output') {
          throw new EchuanValidationError(`role 必须是 input / output，收到 ${role}`, 'invalid_argument', 'role')
        }
        const result = await client.attachV3({
          project_id: typeof args.project_id === 'string' ? args.project_id : undefined,
          task_id: typeof args.task_id === 'string' ? args.task_id : undefined,
          material_id: requireText(args.material_id, 'material_id'),
          role,
          sort_no: typeof args.sort_no === 'number' ? args.sort_no : undefined,
        } as any)
        if (result.kind === 'empty') throw new EchuanValidationError('平台返回 204', 'unexpected_empty', 'material_id')
        return {
          kind: 'attached',
          attachment: result.data,
          text: formatV3Attached(
            {
              project_id: typeof args.project_id === 'string' ? args.project_id : undefined,
              task_id: typeof args.task_id === 'string' ? args.task_id : undefined,
              material_id: requireText(args.material_id, 'material_id'),
              role,
            },
            result.data,
          ),
        }
      },
    ),
    writeTool(
      'echuan_project_create',
      '创建项目容器（POST /v1/projects）：product_id / name / context_md / start_stage / tasks。'
        + ' 不传 tasks 时不产生业务工作（只有项目容器、阶段行与开场编排卡）；'
        + ' tasks 是可选数组，每条给 kind / title（必填，与 echuan_task_create 同一口径）、'
        + 'task_id / parent_task_id / description_md / context_md / priority / max_attempts / depends_on，'
        + '这些任务与它们的附件跟项目在同一个事务里落库：要么全写，要么一条都不写。'
        + ' 每条任务可带 attachments（数组）：每项 material_id（必填）+ role（input / output）+ sort_no'
        + '（缺省由平台取 0，不传就不要自己补）；附件挂在那条任务上，随任务一起出现在项目素材视图里。'
        + ' start_stage 是配置里的阶段 name（如 delivery），可指定从哪个阶段起步，缺省为第一个阶段；'
        + '指定后只物化该段及其后的阶段（ordinal 沿用配置位置，被跳过的阶段在项目里不存在，'
        + '也不能做结算 / 回退 / 挂任务的目标）；预置的任务都落在起步阶段，kind 必须在该阶段白名单里。',
      {
        product_id: { type: 'string', required: true },
        name: { type: 'string', required: true },
        context_md: { type: 'string' },
        start_stage: {
          type: 'string',
          description: '起始阶段 name（见 echuan_stage_list 的阶段序列）；省略 = 第一个阶段',
        },
        tasks: {
          type: 'array',
          description: '可选；不传 = 不产生业务工作。每项是一条业务卡（kind / title 必填），可带 attachments。',
          items: {
            type: 'object',
            additionalProperties: true,
            properties: {
              kind: {
                type: 'string',
                required: true,
                description: '业务任务类型 name（见 echuan_stage_list；不能是 orchestrate / settle）',
              },
              title: { type: 'string', required: true },
              task_id: { type: 'string', description: '可选；缺省由平台生成 t_<ULID>（生成的就无法被 depends_on 引用）' },
              parent_task_id: { type: 'string' },
              description_md: { type: 'string' },
              context_md: { type: 'string' },
              priority: { type: 'integer' },
              max_attempts: { type: 'integer' },
              depends_on: { type: 'array', items: { type: 'string' } },
              attachments: {
                type: 'array',
                description: '可选；挂在这条任务上的素材',
                items: {
                  type: 'object',
                  additionalProperties: true,
                  properties: {
                    material_id: { type: 'string', required: true },
                    role: { type: 'string', description: 'input / output（平台要求，缺了 400）' },
                    sort_no: { type: 'integer', description: '可选；缺省由平台取 0，不传就不要自己补' },
                  },
                },
              },
            },
          },
        },
      },
      async args => {
        // tasks 原样透传：不 trim、不补默认值、不重排——「调用方给的」与「发出去的」必须一致
        // （尤其 sort_no：缺省不发明）。空数组 / 不传都落 undefined，即「没有业务工作」。
        const tasks = Array.isArray(args.tasks) && args.tasks.length > 0 ? args.tasks : undefined
        const result = await client.createV3Project({
          product_id: requireText(args.product_id, 'product_id'),
          name: requireText(args.name, 'name'),
          context_md: typeof args.context_md === 'string' ? args.context_md : undefined,
          start_stage: typeof args.start_stage === 'string' ? args.start_stage : undefined,
          tasks,
        } as any)
        if (result.kind === 'empty') throw new EchuanValidationError('平台返回 204', 'unexpected_empty', 'project_id')
        return { kind: 'project_created', project: result.data, text: formatV3ProjectCreated(result.data) }
      },
    ),
    writeTool(
      'echuan_project_close',
      '关闭项目（POST /v1/projects/close?id=）。有未完成任务时需 force=true，会取消它们。',
      {
        id: { type: 'string', required: true },
        force: { type: 'boolean' },
      },
      async args => {
        const id = requireText(args.id, 'id')
        const force = args.force === true
        await client.closeV3Project({ id, force })
        return { kind: 'project_closed', text: formatV3ProjectClosed(id, force) }
      },
    ),
    writeTool(
      'echuan_project_reopen',
      '重开项目（POST /v1/projects/reopen?id=）。已取消的任务不会复活。',
      { id: { type: 'string', required: true } },
      async args => {
        const id = requireText(args.id, 'id')
        await client.reopenV3Project({ id })
        return { kind: 'project_reopened', text: formatV3ProjectReopened(id) }
      },
    ),
    writeTool(
      'echuan_product_create',
      '创建产品（POST /v1/products）。',
      {
        product_id: { type: 'string', required: true },
        name: { type: 'string', required: true },
        git_url: { type: 'string', required: true },
        description: { type: 'string' },
        license: { type: 'string' },
      },
      async args => {
        const result = await client.createProduct({
          product_id: requireText(args.product_id, 'product_id'),
          name: requireText(args.name, 'name'),
          git_url: requireText(args.git_url, 'git_url'),
          description: typeof args.description === 'string' ? args.description : undefined,
          license: typeof args.license === 'string' ? args.license : undefined,
        } as any)
        if (result.kind === 'empty') throw new EchuanValidationError('平台返回 204', 'unexpected_empty', 'product_id')
        return { kind: 'product_created', product: result.data, text: formatV3ProductCreated(result.data) }
      },
    ),
    writeTool(
      'echuan_product_update',
      '修改产品（PATCH /v1/products?id=）：name / git_url / description / license 任选，只发传入的字段。'
        + 'product_id 不可改（平台会以 400 is immutable 拒绝），因此不开放该参数。'
        + '空 id 也不在本地拦：请求照发，由平台的 400「id is required」判定。',
      {
        id: { type: 'string', description: '产品编号，走 query ?id=' },
        name: { type: 'string' },
        git_url: { type: 'string' },
        description: { type: 'string' },
        license: { type: 'string' },
      },
      async args => {
        // 决策 D2：参数校验全部交平台——id 不走 requireText（空 id 也照发，由平台 400 判定）；
        // body 只装调用方真的传了的键，product_id 不开放，也就不可能被本地塞进去。
        const result = await client.updateProduct({
          id: typeof args.id === 'string' ? args.id : '',
          ...(typeof args.name === 'string' ? { name: args.name } : {}),
          ...(typeof args.git_url === 'string' ? { git_url: args.git_url } : {}),
          ...(typeof args.description === 'string' ? { description: args.description } : {}),
          ...(typeof args.license === 'string' ? { license: args.license } : {}),
        } as any)
        if (result.kind === 'empty') {
          throw new EchuanValidationError('平台对改产品返回 204，没有回包可核对', 'unexpected_empty', 'id')
        }
        // 规范值必须带 product_id：模型靠它确认改的是哪个产品，缺了就判不出结果，宁可本地报错。
        const product = result.data as unknown as Product
        const productId = productIdOf(product)
        if (productId === '') {
          throw new EchuanValidationError(
            '平台对改产品的回包缺少 product_id（只有 id 也没有），无法核对改的是哪个产品',
            'unexpected_empty',
            'id',
          )
        }
        return {
          kind: 'product_updated',
          product_id: productId,
          product,
          text: formatV3ProductUpdated(product),
        }
      },
    ),
  ]
}

export function createV3ReadTools(options: EchuanToolOptions): ToolDefinition[] {
  const { client } = options

  return [
    readTool('echuan_inbox', '待领取 + 待审核任务（GET /v1/inbox）。', {}, async () => {
      const result = await client.getV3Inbox()
      return formatV3Inbox(result.kind === 'empty' ? [] : (result.data.items ?? []))
    }),
    readTool(
      'echuan_product_list',
      '产品列表或详情（GET /v1/products，可带 id）。',
      { id: { type: 'string' }, after_id: { type: 'integer' }, limit: { type: 'integer' } },
      async args => {
        const result = await client.listProducts({
          ...(typeof args.id === 'string' ? { id: args.id } : {}),
          ...(typeof args.after_id === 'number' ? { after_id: args.after_id } : {}),
          ...(typeof args.limit === 'number' ? { limit: args.limit } : {}),
        } as any)
        return formatV3Products(result.kind === 'empty' ? undefined : result.data)
      },
    ),
    readTool(
      'echuan_project_list',
      '项目列表（GET /v1/projects）：按新建倒序（最新在前）返回；after_id 传上一页 next_after_id 可取更早一页；可按 product_id / status 过滤。',
      {
        product_id: { type: 'string', description: '产品业务编号；省略即不按产品过滤' },
        status: { type: 'string' },
        after_id: { type: 'integer', description: '上一页返回的 next_after_id，用于取更早一页' },
        limit: { type: 'integer' },
      },
      async args => {
        const status = args.status === 'open' || args.status === 'closed' ? args.status : undefined
        const result = await client.listV3Projects({
          ...(typeof args.product_id === 'string' ? { product_id: args.product_id } : {}),
          status,
          after_id: typeof args.after_id === 'number' ? args.after_id : undefined,
          limit: typeof args.limit === 'number' ? args.limit : undefined,
        } as any)
        return formatV3ProjectList(result.kind === 'empty' ? [] : (result.data.items ?? []))
      },
    ),
    readTool(
      'echuan_project_get',
      '项目详情（GET /v1/projects?id=）。',
      { id: { type: 'string', required: true } },
      async args => {
        const result = await client.getV3Project({ id: requireText(args.id, 'id') })
        if (result.kind === 'empty') throw new EchuanValidationError('项目不存在', 'not_found', 'id')
        return formatV3Project(result.data)
      },
    ),
    readTool(
      'echuan_stage_list',
      '当前流程的配置两段（GET /v1/flow）：任务类型（含平台类型标记）+ 阶段序列与白名单；'
        + '建任务选 kind、认领前确认类型名、看清阶段顺序时用。',
      {},
      async () => {
        // 无入参、只读：平台不可达 / 非 2xx / 非 JSON 都由客户端抛错（readTool 统一转出），
        // 绝不回落成「空清单」——agent 会把空清单当成「平台没配类型」。
        const result = await client.getV3Flow()
        if (result.kind === 'empty') {
          throw new EchuanValidationError(
            '平台对 GET /v1/flow 返回 204，没有流程配置可读',
            'unexpected_empty',
            undefined,
          )
        }
        // 形状不对（scheme < 3 / 缺 kinds 或 stages 段）直接报错，不静默降级（方案 §10.2 R2）；
        // scheme 3 与 4 同形状，更高则按形状放行并带提示，见 flow-compat.ts。
        return formatV3StageList(assertFlowCompat(result.data))
      },
    ),
    readTool(
      'echuan_project_stage_list',
      '阶段行（GET /v1/stages）：给 project_id 列一个项目的全部阶段（按 ordinal），给 id 取单个阶段；'
        + '结算结果（handoff_md / issues / settled_at）就记在阶段行上。'
        + '条目数可能少于配置阶段数：从第 N 段起步的项目只有 N..M 行，「第 x / y 段」的分母是响应里的'
        + ' stage_total（配置阶段总数），不是条目数。',
      {
        project_id: { type: 'string', description: '项目编号；与 id 二选一' },
        id: { type: 'string', description: '阶段编号 ps_<ULID>；与 project_id 二选一' },
      },
      async args => {
        const id = typeof args.id === 'string' ? args.id.trim() : ''
        const projectId = typeof args.project_id === 'string' ? args.project_id.trim() : ''
        if (id === '' && projectId === '') {
          throw new EchuanValidationError(
            'id 与 project_id 必须给一个：id 取单个阶段，project_id 列该项目的全部阶段',
            'invalid_argument',
            'project_id',
          )
        }
        const result = await client.listV3Stages(id !== '' ? { id } : { project_id: projectId })
        if (result.kind === 'empty') {
          throw new EchuanValidationError('平台对 GET /v1/stages 返回 204，没有阶段可读', 'unexpected_empty', 'project_id')
        }
        return formatV3StageRows(result.data)
      },
    ),
    readTool(
      'echuan_task_list',
      '任务列表（GET /v1/tasks），可按 project_id / kind / status 过滤。',
      {
        project_id: { type: 'string' },
        kind: { type: 'string', description: '环节 name（见 GET /v1/flow）；省略即不按环节过滤' },
        status: { type: 'string' },
        limit: { type: 'integer' },
      },
      async args => {
        const kind = typeof args.kind === 'string' && args.kind !== '' ? requireKindName(args.kind) : undefined
        const result = await client.listV3Tasks({
          project_id: typeof args.project_id === 'string' ? args.project_id : undefined,
          kind,
          status: typeof args.status === 'string' && args.status !== '' ? (args.status as any) : undefined,
          limit: typeof args.limit === 'number' ? args.limit : undefined,
        } as any)
        return formatV3TaskList(result.kind === 'empty' ? [] : (result.data.items ?? []))
      },
    ),
    readTool(
      'echuan_task_get',
      '任务详情（GET /v1/tasks?id=）。',
      { id: { type: 'string', required: true } },
      async args => {
        const result = await client.getV3Task({ id: requireText(args.id, 'id') })
        if (result.kind === 'empty') throw new EchuanValidationError('任务不存在', 'not_found', 'id')
        return formatV3Task(result.data)
      },
    ),
    readTool(
      'echuan_material_get',
      '下载资料正文（GET /v1/materials?id=）。',
      { id: { type: 'string', required: true } },
      async args => {
        const result = await client.getMaterials({ id: requireText(args.id, 'id') })
        if (result.kind === 'empty') throw new EchuanValidationError('资料不存在', 'not_found', 'id')
        return formatMaterial(result.data)
      },
    ),
    createWorkerInfoTool(options),
  ]
}
