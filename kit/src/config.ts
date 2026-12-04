/**
 * dsh-echuan 配置声明（技术方案 v0.6 §5）。
 *
 * 用 Cordis 原生 Schema（`@deepseek-ai/schemastery`）声明配置，宿主在插件激活前
 * 用这份 Schema 校验 patch 行里的 `config`，并把默认值填好再传给 `apply`。
 * `resolveConfig` 是**唯一**的归一化出口：`apply` 与单测都走它，避免两套默认值。
 *
 * 注意 `worker` 是嵌套对象：`config.worker.poll.enable` / `config.worker.name` /
 * `config.worker.metadata`。
 */
import Schema from '@deepseek-ai/schemastery'

/** 平台地址默认值。 */
export const DEFAULT_BASE_URL = 'http://127.0.0.1:8720'
/** `X-Actor` 默认值：写操作身份，**不是** worker_id。 */
export const DEFAULT_ACTOR = 'agent:echuan'
/** 单请求超时默认值（毫秒）。 */
export const DEFAULT_REQUEST_TIMEOUT_MS = 35_000
/** `worker.metadata` 序列化后的上限（字节）。 */
export const WORKER_METADATA_MAX_BYTES = 8 * 1024

/**
 * `worker.name` 的码点上限（ADR-0005 §1.5）。
 *
 * 平台侧**不做**长度校验（服务只 trim，然后按原值落库），32 是客户端启动时的
 * 唯一一道门：超限直接让配置解析失败，而不是静默截断——截断会让节点名字与
 * 使用者以为的不一致，且平台不会替我们发现。
 */
export const WORKER_NAME_MAX_CODE_POINTS = 32

/**
 * 默认「环节 name → preset」映射（V3 角色表）。
 *
 * 角色路由属于 **worker 侧**：kit 最清楚本 Host 装了哪些 preset，也天然承担
 * 「换 agent 运行时」的适配责任。平台只发它自己的环节 name（kind），不认识
 * preset 名，所以新增角色只需改这里 + 在 Host 装好对应 preset，平台零改动。
 *
 * 四个业务键就是平台**内置默认流程**的四个环节 name（ADR-0003 §8.7 逐字段等价，
 * R15 保证它们不会被改嫁），所以存量 agent 配置零改动：默认流程下不必动这里。
 * 平台配置里加了新环节时，在 agent 配置的 `presetByKind` 里补一条
 * `<环节 name>: <preset>` 即可——kit 不维护环节词汇，不需要升级执行侧包。
 *
 * requirement → pm；design / breakdown → cto（CTO 同时负责技术方案与任务拆解）；
 * dev → dev-leader（dev Host 的编排 preset；developer / tester 是会话内派生的
 * subagent preset，不会收到派单）。
 *
 * 0.9.0 起再加两条**平台类型**（`orchestrate` / `settle`，方案 §10.2）：它们是阶段
 * 闸门的两个时机——阶段进入时安排任务、阶段完成前写结算结果。缺了这两条，本进程
 * 不声明这两个 kind，阶段进入后就停在「一张 ready 的编排任务」上（R1）。
 * 值写 `orchestrator`：这两位必须落到**最高层 agent** 的会话里（它手里才有建任务的
 * 权限与全局视角），而且要与业务角色的会话分开——所以用一个独立 preset id。
 * 部署时如果 Host 上的最高层 preset 不叫这个名字，**把它改成那个 id**；
 * 解析不到的 preset 会让派单在 ensureSession 处只 warn 一条、本轮跳过。
 */
export const DEFAULT_PRESET_BY_KIND: Readonly<Record<string, string>> = {
  requirement: 'pm',
  design: 'cto',
  breakdown: 'cto',
  dev: 'dev-leader',
  // 平台任务类型（阶段闸门的两个时机）：只由平台创建、只派给声明了它们的 worker。
  orchestrate: 'orchestrator',
  settle: 'orchestrator',
}

/**
 * 环节 name → preset 映射；键是平台流程里的环节 name（`GET /v1/flow` 的
 * `stages[].name`）。空对象表示不做映射（回落 registry 默认）。
 */
export type PresetByKind = Readonly<Record<string, string>>

/** 插件收到的原始配置：字段均可缺省，由 Schema 的默认值补齐。 */
export interface ConfigInput {
  baseUrl?: string | null
  actor?: string | null
  requestTimeoutMs?: number | null
  exclude?: string[] | null
  worker?: {
    poll?: { enable?: boolean | null } | null
    /** 节点名称（与 `metadata` 平级）；缺省按空串＝未命名。 */
    name?: string | null
    presetByKind?: Record<string, string> | null
    sessionKey?: 'project' | 'project-preset' | null
    metadata?: Record<string, unknown> | null
  } | null
}

/** 归一化后的运行期配置。 */
export interface ResolvedConfig {
  /** 已去掉结尾斜杠的平台地址。 */
  baseUrl: string
  /** `X-Actor` 声明值。 */
  actor: string
  /** 单请求超时（毫秒）。 */
  requestTimeoutMs: number
  /** 不注册的工具名（已 trim、去重、保序）；默认 `[]` 表示全部注册。 */
  exclude: string[]
  worker: {
    poll: {
      /** 是否启用定时心跳；默认 false。 */
      enable: boolean
    }
    /**
     * 节点名称（ADR-0005 §1）：已 trim，按码点计 ≤ {@link WORKER_NAME_MAX_CODE_POINTS}；
     * 空串表示未命名。心跳体**恒带** `worker_name` 键，未命名时发空串。
     */
    name: string
    /**
     * 派生值：`presetByKind` 的键（保序），即本 worker 声明的**环节 name**。
     * 心跳上报与平台派单匹配都用它；不作为独立配置项存在——有映射就必然有可接的环节。
     */
    kinds: string[]
    /** 环节 name → preset 映射（已 trim）；键即声明的 kinds，空对象表示不启动心跳。 */
    presetByKind: Record<string, string>
    /** 会话键：project = 一个项目一个会话；project-preset = 项目+角色（默认）。 */
    sessionKey: 'project' | 'project-preset'
    /** 任意 JSON 对象，原样上报。 */
    metadata: Record<string, unknown>
  }
}

/**
 * Schema 的输出形状：`kinds` 在这里仍是 `string[]`（枚举校验在 `resolveConfig`
 * 里做），避免 schemastery 的 `.default([])` 与窄联合类型互相打架。
 */
export type SchemaConfig = Omit<ResolvedConfig, 'worker'> & {
  worker: {
    poll: { enable: boolean }
    name: string
    presetByKind: Record<string, string>
    sessionKey: 'project' | 'project-preset'
    metadata: Record<string, unknown>
  }
}

/**
 * 配置 Schema：导出的名字必须是 `Config`，宿主按此名读取。
 *
 * 类型显式标注（而非依赖推断）是因为 schemastery 的实例类型引用了
 * `@deepseek-ai/cosmokit` 的 `Dict`：不标注时 `declaration` 生成会报
 * TS2742「inferred type cannot be named」。
 */
export const Config: Schemastery<ConfigInput, SchemaConfig> = Schema.object({
  baseUrl: Schema.string()
    .default(DEFAULT_BASE_URL)
    .description('驿传平台地址，例如 http://127.0.0.1:8720（结尾斜杠会被去掉）'),
  actor: Schema.string()
    .default(DEFAULT_ACTOR)
    .description('X-Actor 声明值，写操作身份；不是 worker_id'),
  requestTimeoutMs: Schema.natural()
    .min(1)
    .default(DEFAULT_REQUEST_TIMEOUT_MS)
    .description('单请求超时（毫秒）'),
  exclude: Schema.array(Schema.string())
    .default([])
    .description('不注册的工具名；默认全部注册（只影响本进程注册，不改 HTTP 契约）'),
  worker: Schema.object({
    poll: Schema.object({
      enable: Schema.boolean()
        .default(false)
        .description('是否由插件定时心跳并接收派单；关闭时插件不创建任何定时器'),
    })
      .default({})
      .description('心跳与派单接收'),
    name: Schema.string()
      .default('')
      .description(
        '节点名称，与 metadata 平级（心跳体的 worker_name）。首尾空白会去掉，'
        + '按码点计不超过 ' + WORKER_NAME_MAX_CODE_POINTS
        + '；超限启动失败、不截断。留空表示未命名（心跳仍上报空串）',
      ),
    presetByKind: Schema.dict(Schema.string())
      .default({ ...DEFAULT_PRESET_BY_KIND })
      .description(
        '环节 name → preset 映射（角色路由在 worker 侧）。键即本 worker 声明的环节 name'
        + '（心跳上报的 kinds），所以这是唯一的角色/能力配置；默认 requirement=pm, '
        + 'design=cto, breakdown=cto, dev=dev-leader，以及两个平台类型 orchestrate/settle'
        + '=orchestrator（阶段编排与结算，缺了阶段会卡住）。平台流程加环节时在这里补一条'
        + ' name → preset，不需要升级执行侧包。写空对象表示不接任何卡（不启动心跳）',
      ),
    sessionKey: Schema.union(['project', 'project-preset'] as const)
      .default('project-preset')
      .description('会话键：project = 一个项目一个会话；project-preset = 项目+角色'),
    metadata: Schema.dict(Schema.any())
      .default({})
      .description('任意 JSON 对象，随心跳原样上报（序列化后 ≤ 8KiB）'),
  })
    .default({})
    .description('worker 声明与心跳配置'),
}).description('dsh-echuan 插件配置')

/** 无配置时的完整默认值（单测与文档可直接引用）。 */
export const DEFAULT_CONFIG: ResolvedConfig = {
  baseUrl: DEFAULT_BASE_URL,
  actor: DEFAULT_ACTOR,
  requestTimeoutMs: DEFAULT_REQUEST_TIMEOUT_MS,
  exclude: [],
  worker: {
    poll: { enable: false },
    name: '',
    kinds: Object.keys(DEFAULT_PRESET_BY_KIND),
    presetByKind: { ...DEFAULT_PRESET_BY_KIND },
    sessionKey: 'project-preset',
    metadata: {},
  },
}

/**
 * 把任意输入（含 `undefined` / `null` / 部分字段）归一化成完整的运行期配置。
 *
 * 行为：
 * - 缺省字段回落默认值（Schema 的 `.default()` 负责）；
 * - `baseUrl` 去掉结尾斜杠，为空则回落默认值；
 * - `worker.metadata` 原样保留（不做深拷贝、不做键裁剪）；
 * - `worker.name` trim 后按**码点**计 ≤ {@link WORKER_NAME_MAX_CODE_POINTS}，超限
 *   抛 `TypeError`（启动失败），不截断；纯空白等于空串（未命名）；
 * - `worker.presetByKind` 键值 trim，空键 / 空 preset 抛 `TypeError`；
 *   `worker.kinds` 是它的键（派生值，不是配置项）；
 * - `exclude` 每项做 `trim`、去重（保序），空白项抛 `TypeError`；工具名是否合法
 *   由 `tool-names.ts` 的 `validateExclude` 在插件入口校验（config 不依赖 dsh-tools）。
 *
 * 输入非法（如 `requestTimeoutMs` 传字符串）时按 Schema 语义抛 `TypeError`，
 * 由宿主在激活阶段报错——配置错误不应被静默吞掉。
 */
export function resolveConfig(input?: ConfigInput | null): ResolvedConfig {
  const resolved = Config(input ?? {})
  const baseUrl = normalizeBaseUrl(resolved.baseUrl)
  const actor = (resolved.actor ?? '').trim()
  const presetByKind = normalizePresetByKind(resolved.worker.presetByKind)
  const workerConfig = {
    poll: { enable: resolved.worker.poll.enable },
    name: normalizeWorkerName(resolved.worker.name),
    presetByKind,
    kinds: Object.keys(presetByKind),
    sessionKey: resolved.worker.sessionKey,
    metadata: resolved.worker.metadata,
  }
  return {
    baseUrl,
    // S-02：actor 是写操作身份，前后空白没有语义；trim 后为空则回落默认值。
    actor: actor === '' ? DEFAULT_ACTOR : actor,
    requestTimeoutMs: resolved.requestTimeoutMs,
    exclude: normalizeExclude(resolved.exclude),
    worker: workerConfig,
  }
}

/**
 * 归一化并校验 `worker.name`（ADR-0005 §1.5）。
 *
 * - 首尾空白先去掉再计数：`'  ' + 32 个字符` 是合法的（空白不算名字的一部分）；
 * - 纯空白 / 空串 = **未命名**（空串），合法，心跳仍发 `worker_name: ''`；
 * - 计数按**码点**（`Array.from`）而不是 `String#length`（UTF-16 码元）：32 个 emoji
 *   是 64 个码元，用 `length` 会把合法名字误判超限；
 * - 超限抛 `TypeError`，文案点明 32 上限；**不截断、不改写其余字符**——静默截断
 *   会让节点名字与使用者以为的不一致，而平台侧没有第二道长度校验。
 *
 * 这里刻意**不**读 `worker.metadata` 里的任何字段兜底（ADR-0005 §2 禁止回落）。
 */
function normalizeWorkerName(value?: string | null): string {
  const name = (value ?? '').trim()
  const chars = Array.from(name)
  if (chars.length > WORKER_NAME_MAX_CODE_POINTS) {
    // 只回显前 N 个码点：超限名字可能上千码点，整条 JSON.stringify 进 message
    // 会把日志刷屏（也容易把敏感内容带进日志）。计数单独给出，定位足够。
    const prefix = chars.slice(0, WORKER_NAME_MAX_CODE_POINTS).join('')
    throw new TypeError(
      `worker.name 超过 ${WORKER_NAME_MAX_CODE_POINTS} 个码点（收到 ${chars.length} 个码点）：`
        + `${JSON.stringify(prefix)}…（只回显前 ${WORKER_NAME_MAX_CODE_POINTS} 个码点）。`
        + `下一步：把名字缩短到 ${WORKER_NAME_MAX_CODE_POINTS} 个字符以内（首尾空白不计）后重启；`
        + '客户端不会截断你的名字。',
    )
  }
  return name
}

/**
 * 归一化 `worker.presetByKind`：键值 trim，空键 / 空 preset 抛 `TypeError`。
 *
 * 空对象是合法输入，含义是「不做映射」：会话回落 registry 默认 preset。
 * 空白项不能静默丢弃——那会让「以为配了某角色」变成「其实没配」。
 */
function normalizePresetByKind(input?: Record<string, string> | null): Record<string, string> {
  if (input === undefined || input === null) return { ...DEFAULT_PRESET_BY_KIND }
  const normalized: Record<string, string> = {}
  for (const [rawKind, rawPreset] of Object.entries(input)) {
    const kind = rawKind.trim()
    const preset = (rawPreset ?? '').trim()
    if (kind === '' || preset === '') {
      throw new TypeError(
        `worker.presetByKind 存在空键或空 preset：${JSON.stringify(rawKind)} → `
          + `${JSON.stringify(rawPreset)}。下一步：填写 kind 与 preset id，或删掉该条目。`,
      )
    }
    normalized[kind] = preset
  }
  return normalized
}

/**
 * 归一化 `exclude`：trim、去重（保序）、空白项抛错。
 *
 * 这里只做**形态**归一化，不判断工具名是否合法（那是 `tool-names.ts` 的职责，
 * 它在插件入口同步执行）。空白项不能静默丢弃：那会让「以为排除了某工具」变成
 * 「其实没排除」，属于配置错误。
 */
function normalizeExclude(exclude?: readonly string[] | null): string[] {
  if (exclude === undefined || exclude === null || exclude.length === 0) return []
  const normalized: string[] = []
  const seen = new Set<string>()
  for (const item of exclude) {
    const name = item.trim()
    if (name === '') {
      throw new TypeError(
        'exclude 不能包含空白工具名。请填写完整工具名，或直接删掉该条目（exclude: [] 表示不排除）。',
      )
    }
    if (seen.has(name)) continue
    seen.add(name)
    normalized.push(name)
  }
  return normalized
}

/**
 * 归一化并校验 `baseUrl`（S-03）。
 *
 * - 空白 → 默认值；
 * - 必须是合法 URL，且协议为 http/https；
 * - 不允许带账号、查询串或片段（它们会与 `/v1` 路径拼接产生歧义）；
 * - 去掉结尾斜杠，避免与 `/v1/...` 拼出双斜杠。
 *
 * 非法输入直接抛带中文说明的 `TypeError`，**不要**把坏 URL 交给 fetch。
 */
function normalizeBaseUrl(value?: string | null): string {
  const raw = (value ?? '').trim()
  if (raw === '') return DEFAULT_BASE_URL

  let url: URL
  try {
    url = new URL(raw)
  } catch {
    throw new TypeError(
      `baseUrl 不是合法的 URL：${raw}。请改成 http://host:port 形式（仅支持 http/https）。`,
    )
  }

  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    throw new TypeError(
      `baseUrl 只支持 http/https，收到 ${url.protocol}//：${raw}。请检查配置项 baseUrl。`,
    )
  }
  if (url.username !== '' || url.password !== '') {
    throw new TypeError(
      `baseUrl 不能包含账号或密码：${raw}。请把凭据移到部署环境，不要写进平台地址。`,
    )
  }
  if (url.search !== '' || url.hash !== '') {
    throw new TypeError(
      `baseUrl 不能带查询串或片段：${raw}。请只保留协议、主机与端口（可带路径前缀）。`,
    )
  }

  return raw.replace(/\/+$/, '')
}

/**
 * `worker.metadata` 序列化后的字节数（UTF-8）。
 *
 * 用于 `apply` 阶段的超限告警与客户端的发送前置校验（D-01），不触发截断——
 * 上报内容由平台契约决定，插件不替调用方做有损处理。
 *
 * S-04：含循环引用 / BigInt 等不可序列化值时**抛错**，不能返回 0 让预算告警失效。
 */
export function metadataByteLength(metadata: Record<string, unknown>): number {
  let json: string | undefined
  try {
    json = JSON.stringify(metadata)
  } catch (err) {
    const reason = err instanceof Error ? err.message : String(err)
    throw new TypeError(
      `worker.metadata 无法序列化为 JSON（${reason}）。`
        + '请移除循环引用 / BigInt 等不可序列化值后再试。',
    )
  }
  if (json === undefined) {
    throw new TypeError(
      'worker.metadata 无法序列化为 JSON。请传入普通对象，而不是函数或 Symbol。',
    )
  }
  return Buffer.byteLength(json, 'utf8')
}
