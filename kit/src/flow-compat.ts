/**
 * 流程契约（两段回包：`kinds[]` + `stages[]`）的兼容判定，以及两个平台任务类型的本地识别。
 *
 * 为什么需要这个文件：`GET /v1/flow` 从配置 scheme 3 起是一份**两段**回包
 * （`kinds[]` 类型目录 + `stages[]` 阶段序列，方案 §6.2）。老平台（scheme 2 及更早）只有
 * 一段 `stages[]`，每条带的是 `description` 而不是 `label`/`kinds`。两种形状都能
 * "渲染出点东西"，所以**不判形状就一定会静默降级**——最典型的是把阶段名当任务类型名
 * 渲染给模型（方案 §10.2 R2）。这里的选择是：形状不对就显式报错，绝不猜。
 *
 * scheme 的口径（issue #221）：`scheme` 是**平台配置指纹的版本号**，不是回包形状的版本号。
 * scheme 3 与 scheme 4 的回包形状完全一致（e4f9c12 / PR #219 只加了任务类型级的
 * `skipReview` 配置项，`GET /v1/flow` 的 JSON 形状没变），所以判定不写成 `=== 3`，
 * 而是**形状优先 + 版本下限**：`scheme >= 3` 且形状校验全过就放行；比
 * {@link MAX_VERIFIED_FLOW_SCHEME} 更高时照放行，但带一句给模型看的提示
 * （{@link CompatibleFlow.notice}），不假装验证过。
 *
 * 只做判定，不做请求：调用方（`echuan_stage_list`）拿到回包后交给 {@link assertFlowCompat}。
 */
import { EchuanValidationError } from './errors.js'
import type { V3FlowKind, V3FlowStage } from './v3-types.js'

/** 本 kit 要求的最低配置 scheme：3 起才有两段回包（`kinds[]` + `stages[]`）。 */
export const MIN_SUPPORTED_FLOW_SCHEME = 3

/**
 * 本 kit 逐字验证过的最高配置 scheme：4 与 3 的回包形状一致（只多了任务类型级配置项，
 * 不动 `GET /v1/flow` 的 JSON）。比它更高时按形状放行，但会提示「没验证过」。
 */
export const MAX_VERIFIED_FLOW_SCHEME = 4

/**
 * 两个平台任务类型（`tasks.kind` 5 / 6）的 name 与中文 label。
 *
 * 它们不是配置项，也不能手工建（平台 400 `platform_kind`）。kit 在
 * `echuan_task_create` 里本地前置拒绝这四种写法（name 与 label），省掉一次必然失败的
 * 请求，并在错误里说清「这是平台的类型」；词汇与平台 `ResolveKind` 的两类写法一致。
 */
export const PLATFORM_KIND_NAMES: readonly string[] = ['orchestrate', 'settle']

/** 平台任务类型的中文 label（`ResolveKind` 也接受它们）。 */
export const PLATFORM_KIND_LABELS: readonly string[] = ['编排', '结算']

/** 平台任务类型的数字 id（`ResolveKind` 还接受 `"5"` / `"6"` 这种写法）。 */
export const PLATFORM_KIND_IDS: readonly string[] = ['5', '6']

/** 判定一个 kind 写法是否落在两个平台任务类型上（name / label / 数字 id 三种写法都算）。 */
export function isPlatformKind(kind: string): boolean {
  const normalized = kind.trim()
  if (normalized === '') return false
  return PLATFORM_KIND_NAMES.includes(normalized)
    || PLATFORM_KIND_LABELS.includes(normalized)
    || PLATFORM_KIND_IDS.includes(normalized)
}

/** 校验通过后的两段（类型已收窄，渲染层不必再判形状）。 */
export interface CompatibleFlow {
  readonly scheme: number
  readonly kinds: readonly V3FlowKind[]
  readonly stages: readonly V3FlowStage[]
  /**
   * 给模型看的一句提示：只在 `scheme > MAX_VERIFIED_FLOW_SCHEME` 时出现（回包已按形状放行，
   * 但 kit 没验证过那个 scheme），渲染时放在段一之前。
   */
  readonly notice?: string
}

/** 不兼容时给模型看的下一步（一句话，指向可执行的处置）。 */
const NEXT_STEP = '本 kit 要求两段回包（kinds[] + stages[]）且 scheme ≥ 3；'
  + '平台是 scheme 2 及更早（只有 stages[] 一段）：请升级平台，'
  + '或不要在该回包上建任务 / 渲染阶段。'

function fail(reason: string): never {
  throw new EchuanValidationError(
    `平台 /v1/flow 与本 kit 不兼容：${reason}。${NEXT_STEP}`,
    'incompatible_platform',
  )
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

/**
 * 断言 `GET /v1/flow` 的回包是两段形状（`kinds[]` + `stages[]`），返回收窄后的两段。
 *
 * 判定顺序固定（先整体形状，再分段，再逐条），每条失败都带**具体缺什么**，
 * 让模型能一次看懂是「平台老了」还是「配置写坏了」。
 *
 * scheme 只当版本下限用：`scheme < 3`（含缺失 / 非数字）是「平台太老、缺两段形状」，
 * 直接报错；`>= 3` 一律走同一套形状校验，`> MAX_VERIFIED_FLOW_SCHEME` 时在返回值上多带
 * 一句 {@link CompatibleFlow.notice}，不因此收紧或放松任何一条形状校验。
 *
 * @throws EchuanValidationError `code='incompatible_platform'`
 */
export function assertFlowCompat(raw: unknown): CompatibleFlow {
  if (!isRecord(raw)) fail('回包不是 JSON 对象')

  const scheme = raw['scheme']
  if (typeof scheme !== 'number' || !Number.isFinite(scheme)) {
    fail(`回包里没有数字类型的 scheme 字段（收到 ${JSON.stringify(scheme)}，按配置 scheme 2 及更早的形状处理）`)
  }
  if (scheme < MIN_SUPPORTED_FLOW_SCHEME) {
    fail(`平台给出的配置 scheme=${scheme}，低于本 kit 要求的下限 ${MIN_SUPPORTED_FLOW_SCHEME}`
      + '（scheme 2 及更早只有 stages[] 一段，没有 kinds[] 类型目录）')
  }

  const kindsRaw = raw['kinds']
  if (!Array.isArray(kindsRaw) || kindsRaw.length === 0) {
    fail('缺少 kinds[] 段（类型目录），无法把业务类型与平台类型分开')
  }
  const stagesRaw = raw['stages']
  if (!Array.isArray(stagesRaw) || stagesRaw.length === 0) {
    fail('缺少 stages[] 段（阶段序列），无法判断阶段白名单与执行顺序')
  }

  const kinds: V3FlowKind[] = []
  for (const [index, entry] of kindsRaw.entries()) {
    if (!isRecord(entry)) fail(`kinds[${index}] 不是对象`)
    const name = typeof entry['name'] === 'string' ? entry['name'].trim() : ''
    if (name === '') fail(`kinds[${index}] 缺少 name`)
    if (typeof entry['platform'] !== 'boolean') {
      fail(`kinds[${index}]（${name}）缺少 platform 布尔标记，无法判断它是否平台类型`)
    }
    kinds.push({
      id: entry['id'] as number | string,
      name,
      label: typeof entry['label'] === 'string' && entry['label'].trim() !== '' ? entry['label'] : name,
      material: typeof entry['material'] === 'string' ? entry['material'] : '',
      platform: entry['platform'],
    })
  }

  const stages: V3FlowStage[] = []
  for (const [index, entry] of stagesRaw.entries()) {
    if (!isRecord(entry)) fail(`stages[${index}] 不是对象`)
    const name = typeof entry['name'] === 'string' ? entry['name'].trim() : ''
    if (name === '') fail(`stages[${index}] 缺少 name`)
    const kindsOfStage = entry['kinds']
    if (!Array.isArray(kindsOfStage) || kindsOfStage.some(item => typeof item !== 'string')) {
      fail(`stages[${index}]（${name}）缺少 kinds 白名单（字符串数组）`)
    }
    stages.push({
      id: entry['id'] as number | string,
      name,
      label: typeof entry['label'] === 'string' && entry['label'].trim() !== '' ? entry['label'] : name,
      closing: entry['closing'] === true,
      kinds: (kindsOfStage as string[]).map(item => item.trim()).filter(item => item !== ''),
    })
  }

  const notice = scheme > MAX_VERIFIED_FLOW_SCHEME
    ? `平台配置 scheme=${scheme} 高于本 kit 验证过的 ${MAX_VERIFIED_FLOW_SCHEME}；`
      + '按回包形状判定放行，行为差异以平台变更日志为准'
    : undefined
  return notice === undefined ? { scheme, kinds, stages } : { scheme, kinds, stages, notice }
}
