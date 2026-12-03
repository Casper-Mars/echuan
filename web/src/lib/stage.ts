// lib/stage —— 阶段派生（唯一一份）：状态徽标、已退回判定、动作启用态与原因、时间线文案
//
// 为什么集中在 lib：
//   * 「已退回」不是第四种数据库状态（方案 §7.6 只把下游置回 pending），它由 notes 里存在
//     `action === 'suspended'` 派生——派生散落到页面里就会出现两处口径；
//   * 决定区、桌面底栏、移动端底栏**共用同一组动作派生**（设计卡返工点 1）：同一屏不允许出现
//     「决定区禁用、底栏可点」。所以 canAdvance / canRollback / canSettle 只从 `stageActions` 出。
//   * 阶段状态色的语义映射（不许新增 token）：pending→border.subtle/text.muted、open→action.primary、
//     done→feedback.success、已退回→feedback.warning。
import type { Stage, StageNote, Task } from '../api/types'

/** 阶段在界面上的四态（三种 status + 派生的「已退回」） */
export type StageDisplayStatus = 'pending' | 'open' | 'done' | 'rolled-back'

/** 徽标文案：任务状态有 7 态（lib/labels），阶段只有这 4 个文案，两套不共用 */
export const STAGE_STATUS_LABEL: Record<StageDisplayStatus, string> = {
  pending: '待开始',
  open: '进行中',
  done: '已完成',
  'rolled-back': '已退回',
}

/** 徽标色调（与 ui/StatusPill 的 tone 同名，色板同源） */
export type StageTone = 'neutral' | 'info' | 'success' | 'warning'

export const STAGE_TONE: Record<StageDisplayStatus, StageTone> = {
  pending: 'neutral',
  open: 'info',
  done: 'success',
  'rolled-back': 'warning',
}

/** 一条 notes 是否代表「被上游回退让位」（§7.6 只对下游写 suspended） */
export function isRolledBack(stage: Pick<Stage, 'status' | 'notes'>): boolean {
  if (stage.status !== 'pending') return false
  return (stage.notes ?? []).some((note) => note.action === 'suspended')
}

export function stageDisplayStatus(stage: Pick<Stage, 'status' | 'notes'>): StageDisplayStatus {
  if (isRolledBack(stage)) return 'rolled-back'
  return stage.status
}

export function stageTone(stage: Pick<Stage, 'status' | 'notes'>): StageTone {
  return STAGE_TONE[stageDisplayStatus(stage)]
}

export function stageStatusLabel(stage: Pick<Stage, 'status' | 'notes'>): string {
  return STAGE_STATUS_LABEL[stageDisplayStatus(stage)]
}

/** 按 ordinal 升序（服务端已排序，这里再兜一次：阶段条的「第 N / N 段」靠它） */
export function sortedStages(stages: Stage[]): Stage[] {
  return [...stages].sort((a, b) => a.ordinal - b.ordinal)
}

/**
 * 当前阶段 = 那一条 status === 'open' 的阶段。
 *
 * 方案 §3.2 不存 `current_stage`：**高亮就是这一条**，没有第二条真相。
 * 理论上一个项目恰好一条 open（唯一索引保证），脏数据下取 ordinal 最小的那条，不抛错。
 */
export function openStageOf(stages: Stage[]): Stage | null {
  const open = stages.filter((stage) => stage.status === 'open')
  if (open.length === 0) return null
  return sortedStages(open)[0]
}

/** 下一个阶段（末段返回 null）：推进确认要说清「推进到哪」 */
export function nextStageOf(stages: Stage[], stage: Stage): Stage | null {
  return sortedStages(stages).find((item) => item.ordinal > stage.ordinal) ?? null
}

/** 已完成、可作为回退目标的阶段（后端只接受 done，前端不给非法选项） */
export function rollbackTargetsOf(stages: Stage[]): Stage[] {
  return sortedStages(stages).filter((stage) => stage.status === 'done')
}

// —— 段位判定（首段 / 末段，issue #228 方案 §5） ————————————————————————

/** 段位：首段与末段的 ordinal；判不准一律 null（调用方据此退回现状，不猜） */
export interface StageSegments {
  first: number | null
  last: number | null
}

/**
 * 由「项目实际的阶段行 + 配置总数 M」算首段 / 末段。
 *
 * 为什么用 ordinal + stage_total、不用条目数、也不写死 3 段：
 *   * 项目可以从第 N 段起步（只物化 N..M），条目数是 M-N+1，用它判末段会把中间段当末段；
 *   * 配置允许单段（internal/platform/flow_test.go 有单段用例），写死段数在那类项目上直接判错。
 * 末段只在「列表里最大 ordinal 等于 M」时确认：对不上说明列表与配置不同步（面板数据滞后 15s 等），
 * 这时宁可当作未知，让调用方退回现状——误判成末段会多出一颗「完成」。
 */
export function stageSegments(
  stages: Pick<Stage, 'ordinal'>[] = [],
  stageTotal = 0,
): StageSegments {
  const ordinals = [
    ...new Set(stages.map((stage) => stage.ordinal).filter((n) => Number.isInteger(n) && n >= 1)),
  ]
  if (ordinals.length === 0) return { first: null, last: null }
  const first = Math.min(...ordinals)
  const last = stageTotal > 0 && Math.max(...ordinals) === stageTotal ? stageTotal : null
  return { first, last }
}

/** 推进类动作的动词：末段换「完成」，其余一律「推进」（PRD §4.2 文案定稿） */
export type StageAdvanceLabel = '推进' | '完成'

/** 动词缺省值：中间段 / 首段 / 段位未知都是它（StageTimeline 与 noteText 的默认入参） */
export const DEFAULT_ADVANCE_LABEL: StageAdvanceLabel = '推进'

/** 平台任务类型：编排（5）/ 结算（6）。它们不进业务任务分组，也不阻塞推进（§7.8） */
export const PLATFORM_KINDS = ['orchestrate', 'settle'] as const

export function isPlatformKind(kind: string): boolean {
  return (PLATFORM_KINDS as readonly string[]).includes(kind)
}

/** 未完成 = 还在流里的四态（pending/ready/in_progress/in_review）。cancelled/done/failed 不算 */
const UNFINISHED = new Set(['pending', 'ready', 'in_progress', 'in_review'])

export function isUnfinishedTask(task: Pick<Task, 'status'>): boolean {
  return UNFINISHED.has(task.status)
}

/** 业务任务分组顺序（面板「本阶段任务」与按阶段视图同一顺序） */
export const TASK_GROUP_ORDER: Task['status'][] = [
  'pending',
  'ready',
  'in_progress',
  'in_review',
  'done',
  'failed',
  'cancelled',
]

// —— 动作派生（决定区 + 桌面底栏 + 移动底栏共用） ————————————————————————

export interface StageActionsInput {
  /** 本阶段未完成的**业务**任务（平台任务不计，与 §7.8 同口径） */
  openTasks: Pick<Task, 'task_id'>[]
  /** 结算任务在跑：只看阶段 DTO 的 `settling_task_id` 是否非空，不从 notes 反推 */
  settling?: boolean
  /** 阶段数据没读全（GET /v1/stages 失败）：动作全禁用并共用一个原因 */
  dataError?: boolean
  /** 提交中（推进/回退/结算请求在飞）：全部禁用防重复 */
  submitting?: boolean
  /** 页头身份：正常永远非空（lib/identity 有系统默认身份）；空串只是兜底，三个动作随之禁用 */
  identity?: string
  /** 项目实际的阶段行（只取 ordinal）：段位判定的唯一输入之一；不传 = 段位未知，退回现状 */
  stages?: Pick<Stage, 'ordinal'>[]
  /** 配置里的阶段总数 M（StageList.stage_total）：与 stages 的最大 ordinal 配对判末段 */
  stageTotal?: number
}

export interface StageActions {
  display: StageDisplayStatus
  isOpen: boolean
  settled: boolean
  /** 结算任务在跑（settling_task_id 非空且未结算） */
  settling: boolean
  canAdvance: boolean
  canRollback: boolean
  /** 派结算（仅在「open 且未结算且没有在跑的结算」时可点） */
  canSettle: boolean
  /** 重新结算（已结算、结算任务不在跑、阶段 open） */
  canResettle: boolean
  /** 启用态的总原因（禁用时就是它能解释为什么不能点）；决定区与底栏共用这一条 */
  reason: string
  /** ok = 可以动作（原因行用 ✓），warn = 被挡住（原因行用 !） */
  reasonTone: 'ok' | 'warn'
  /** 原因后面的出口链接：去结算 / 去处理未完成任务 */
  reasonAction?: 'settle' | 'tasks'
  openTaskIds: string[]
  /** 是首段（ordinal === 最小 ordinal）；段位未知时为 false */
  isFirst: boolean
  /** 是末段（ordinal === stage_total 且为列表最大 ordinal）；段位未知时为 false */
  isLast: boolean
  /** 推进类动作的动词：末段「完成」，其余「推进」（决定区/底栏/弹层/时间线只读它） */
  advanceLabel: StageAdvanceLabel
  /**
   * 是否渲染「回退」入口（渲染开关，与 canRollback 的禁用态正交）。
   * 现状 = open / done 都渲染；本期只加一条：首段 open 不渲染（首段回退目标本来为空）。
   * pending（含已退回）照旧不渲染。
   */
  showRollback: boolean
}

/**
 * 阶段动作的**唯一**派生。
 *
 * 判定顺序即原因优先级：数据没读全 → 身份未设定 → 阶段不是 open（推进/结算不适用）→
 * 结算没交回 → 还没结算 → 还有未完成业务任务 → 可以推进。
 * 回退与推进分别判定：回退在 open / done 上都可用（§7.6 不要求先结算），但也要求身份已设定。
 */
export function stageActions(stage: Stage | null, input: StageActionsInput): StageActions {
  const openTasks = input.openTasks ?? []
  const openTaskIds = openTasks.map((task) => task.task_id)
  const display = stage ? stageDisplayStatus(stage) : 'pending'
  const isOpen = stage?.status === 'open'
  const settled = Boolean(stage?.settled_at)
  const settling = Boolean(input.settling) && !settled
  const busy = Boolean(input.submitting)
  const dataError = Boolean(input.dataError)
  const identity = (input.identity ?? '').trim()
  const hasIdentity = identity !== ''
  const canOpenStage = isOpen && !dataError && !busy

  // 段位（只影响渲染开关与动词，不影响任何 can*：禁用态与段位是两条正交的判定）
  const segments = stageSegments(input.stages ?? [], input.stageTotal ?? 0)
  const isFirst = segments.first !== null && stage?.ordinal === segments.first
  const isLast = segments.last !== null && stage?.ordinal === segments.last
  const advanceLabel: StageAdvanceLabel = isLast ? '完成' : DEFAULT_ADVANCE_LABEL
  // 现状是「不是 pending 就渲染回退」；本期只减一条：首段 open 不渲染（回退目标本来为空）
  const showRollback = (isOpen || stage?.status === 'done') && !(isFirst && isOpen)

  const canRollback = (isOpen || stage?.status === 'done') && hasIdentity && !dataError && !busy
  const canAdvance = canOpenStage && hasIdentity && settled && openTaskIds.length === 0
  const canSettle = canOpenStage && hasIdentity && !settled && !settling
  const canResettle = canOpenStage && hasIdentity && settled && !settling

  let reason = ''
  let reasonTone: StageActions['reasonTone'] = 'ok'
  let reasonAction: StageActions['reasonAction']

  if (!stage) {
    reason = '还没有读到这一条阶段。'
    reasonTone = 'warn'
  } else if (dataError) {
    reason = '阶段数据没读全：先重试，动作暂时全部禁用。'
    reasonTone = 'warn'
  } else if (!hasIdentity && (isOpen || stage.status === 'done')) {
    reason = '还没有设定身份：结算 / 推进 / 回退都会记在这个名字下，先在页头设定一个名字。'
    reasonTone = 'warn'
  } else if (!isOpen) {
    reason = '只有进行中的阶段能推进或结算。'
    reasonTone = 'warn'
  } else if (!settled && settling) {
    reason = '结算任务在跑：等编排 agent 交回结果，再决定。'
    reasonTone = 'warn'
  } else if (!settled) {
    // 动词按段位换词（PRD AC11 / §4.4）：末段与唯一段是「完成要求…」，首段与中间段保持
    // 「推进要求…」原文。这里写死「推进」会让末段的原因行露出一句 PRD 明确禁止的「推进」字样。
    reason = `先结算，再决定：${advanceLabel}要求这条阶段上已经有结算结果。`
    reasonTone = 'warn'
    reasonAction = 'settle'
  } else if (openTaskIds.length > 0) {
    reason = `还有 ${openTaskIds.length} 个未完成业务任务：${openTaskIds.join('、')}。平台任务（编排/结算）不算在内。`
    reasonTone = 'warn'
    reasonAction = 'tasks'
  } else if (busy) {
    // 提交中：动作全禁用，原因就不能再是「可以……」——底栏「重新结算」借同一条 reason 做禁用提示，
    // 露出一句以「可以完成」结尾的结论正是 AC28 指的问题（方案 §11 R7）。
    reason = '正在提交：这一次决定还没回来，等它回来再动手。'
    reasonTone = 'warn'
  } else {
    reason = `已结算、业务任务全部完成：可以${advanceLabel}。`
  }

  return {
    display,
    isOpen,
    settled,
    settling,
    canAdvance,
    canRollback,
    canSettle,
    canResettle,
    reason,
    reasonTone,
    reasonAction,
    openTaskIds,
    isFirst,
    isLast,
    advanceLabel,
    showRollback,
  }
}

// —— 时间线文案（notes[].action 全集，§8.2） ——————————————————————————

export type NoteTone = 'primary' | 'muted' | 'success' | 'warning'

/**
 * `settle` 条目的来源（方案 §3.4）：`auto` = 平台自动派出，`manual` = 人点的。
 * 旧记录没有这个键，与 `manual` 同一表现——不补默认值、不改写历史流水（运维口径同 docs/deploy.md §11.3）。
 */
export const SETTLE_SOURCE_AUTO = 'auto'

/** 平台自己的身份标识（后端 `platformActor`）：流水里显示中文「平台」，不露英文标识 */
export const PLATFORM_ACTOR = 'platform'

/** 自动派结算的文案后缀：动词与人工相同，只多这一句来源 */
const SETTLE_AUTO_SUFFIX = ' · 自动'

export const NOTE_LABEL: Record<string, { text: string; tone: NoteTone }> = {
  opened: { text: '进入阶段', tone: 'primary' },
  settle: { text: '派结算', tone: 'muted' },
  settled: { text: '结算已交付 · 写入阶段记录', tone: 'success' },
  // text 是中间段 / 首段的口径：末段由 noteText 的 advanceLabel 换成「完成 · 阶段完成」，动作值仍是 advance
  advance: { text: '推进 · 阶段完成', tone: 'primary' },
  rollback: { text: '被回退到此', tone: 'warning' },
  suspended: { text: '因上游回退退回待开始', tone: 'warning' },
}

/**
 * 一条 notes 的动作文案：`suspended` 直接读 `notes.from`（不做 ordinal → label 映射）。
 *
 * `advanceLabel` 只换动词、不换动作值与流水（notes 里记的仍是 `advance`）：末段时间线读
 * 「完成 · 阶段完成」，中间段与首段读「推进 · 阶段完成」——数据一份，动词按段位渲染。
 */
export function noteText(note: StageNote, advanceLabel: string = DEFAULT_ADVANCE_LABEL): string {
  if (note.action === 'suspended' && note.from) return `因「${note.from}」回退退回待开始`
  if (note.action === 'advance') return `${advanceLabel} · 阶段完成`
  // 派结算只按来源加后缀：人工 / 缺 source 的旧记录仍是「派结算」，动作值与流水都不动
  if (note.action === 'settle' && note.source === SETTLE_SOURCE_AUTO) {
    return `${NOTE_LABEL.settle.text}${SETTLE_AUTO_SUFFIX}`
  }
  return NOTE_LABEL[note.action ?? '']?.text ?? note.action ?? ''
}

export function noteTone(note: StageNote): NoteTone {
  return NOTE_LABEL[note.action ?? '']?.tone ?? 'muted'
}

/**
 * 一条流水的身份文案：平台自己的标识渲染成「平台」，其余原样（页头设的自述名）。
 *
 * 为什么不改后端：`by` 里的 `platform` 是**名字**不是角色（自动派结算也照写它，来源另在
 * `notes.source`，§3.4），所以翻译成中文只在展示层做一次；空身份返回空串，调用方据此不渲染这一段。
 */
export function noteBy(note: StageNote): string {
  const by = (note.by ?? '').trim()
  if (by === '') return ''
  return by === PLATFORM_ACTOR ? '平台' : by
}

// —— 时间格式化 ————————————————————————————————————————————————
//
// 阶段 DTO 的时间字段是后端 `formatTime` 的原值（RFC3339）。设计里阶段条/时间线/结算副行
// 一律是「MM-DD HH:mm」，比 lib/labels 的 formatTime（dateStyle: medium）短一档；
// 格式化成 `Intl` 结果，解析失败时原样返回（脏数据不吞）。

const SHORT_TIME = new Intl.DateTimeFormat('zh-CN', {
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
})

export function stageTime(value?: string | null): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return SHORT_TIME.format(date).replace(/\//g, '-')
}

/** 时分（编排任务的派出时间只用时分：同一天内的相对时间） */
const CLOCK = new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })

export function stageClock(value?: string | null): string {
  if (!value) return '—'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : CLOCK.format(date)
}

/** 阶段头部的序号文案：`#2` */
export function stageOrdinal(stage: Pick<Stage, 'ordinal'>): string {
  return `#${stage.ordinal}`
}

/** 阶段全名文案：`#2 方案`（弹层标题、目标行、时间线归属都用这一种写法） */
export function stageTitle(stage: Pick<Stage, 'ordinal' | 'label'>): string {
  return `${stageOrdinal(stage)} ${stage.label}`
}

/**
 * 把 `issues[].stage`（可能写 key / 写 label / 写序号）解析成阶段 DTO。
 *
 * 解析不到返回 null：界面显示原值，不猜、不隐藏（结算 JSON 是人/agent 写的，脏值是已知情况）。
 */
export function resolveIssueStage(issues: Stage[], ref?: string): Stage | null {
  const key = (ref ?? '').trim()
  if (key === '') return null
  return (
    issues.find((stage) => stage.key === key) ??
    issues.find((stage) => stage.label === key) ??
    issues.find((stage) => String(stage.ordinal) === key) ??
    null
  )
}
