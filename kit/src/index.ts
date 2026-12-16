/**
 * dsh-echuan 插件入口（Cordis 4 函数式插件）。
 *
 * 职责边界（技术方案 v0.6 §1）：
 * - 声明插件标识 `name` 与依赖服务 `inject`；
 * - 在 `apply(ctx, config)` 里解析配置（baseUrl / actor / 超时 / exclude / worker）、落加载日志；
 * - host **在全局层注册全量 21 个工具**（11 写 + 10 读；`exclude` 先裁掉的名字不进全局层），
 *   并在**同一个同步续体**里先注册工具、再 `provide` `echuan` 服务；preset 子路径
 *   `tools/leader`（21 个）、`tools/requester`（17 个）与 `tools/readonly`（10 个只读）
 *   只是 preset 作用域内的**可选收窄**（同名以档位为准 + `ctx.tools.restrict({ deny })` 只隐藏
 *   不在本档的 echuan 工具，preset 自己挂的 bash / fs 等不受影响；语义与理由见 tools/profile.ts）；
 *   工具只调平台契约、不提供审批/驳回/取消动作；
 * - 静态并列注册 2 个技能——`echuan-task-execution`（派单开工 / 读上下文 / 汇报 / 续租 /
 *   门禁禁区）与 `echuan-project-setup`（项目立项判断：要不要上平台 / 建在哪儿 / 建哪几张卡 /
 *   哪一步由人拍板），固定旧技能在前、新技能在后，注册与注销都挤在同一个 effect 内，
 *   随插件 fiber 一并注销；
 * - `worker.poll.enable=false`（默认）时**零请求、零定时器**，心跳循环完全不创建；
 * - `worker.kinds` 为空时（平台心跳要求非空）只 warn 一条并**不启动心跳循环**；
 * - `worker.metadata` 序列化后超过 8KiB 时只 warn 一条并**不启动心跳循环**（R-02），
 *   避免每轮都被平台拒（413）而永久刷屏；
 * - 启用时把 worker 心跳循环挂到 `ctx.effect`，由它定时心跳、上报 kinds/state，
 *   并把 dispatch 直接投给本进程第一个 root agent（一个 worker 一个 agent）。
 *
 * worker_id 只有一个内存来源：心跳循环的 `workerId`。工具层通过 getter 读同一个值，
 * 不缓存副本、不读磁盘；循环未注册（poll=false / kinds 为空）时 `echuan_work_claim` 本地拒绝、零请求。
 *
 * 依赖方向：kit 只依赖平台 HTTP 契约，不 import 任何 Go 代码。
 *
 * 加载策略：入口模块只静态引入 `./config.js`（schemastery，Schema 必须同步可见）、
 * `./runtime.js`（零依赖的日志/定时器类型）与 `./tool-names.js`（纯常量 + 校验，
 * 不依赖 dsh-tools）。`exclude` 在 `apply` 早期**同步**校验：工具名拼错时插件激活
 * 直接失败，而不是等到惰性 import 后只打一条 warning。`./client.js`、`./pull-worker.js`
 * （后者带 `@deepseek-ai/dsh-llm`）与 `./tools/index.js`（带 `@deepseek-ai/dsh-tools`）
 * 都在 `apply` 内**惰性 import**，避免拖慢 `--help` 这类快速退出场景下的插件激活。
 */
import type { Context } from '@deepseek-ai/cordis'
import type { Agent } from '@deepseek-ai/dsh-agent'
import {
  Config,
  WORKER_METADATA_MAX_BYTES,
  metadataByteLength,
  resolveConfig,
  type ConfigInput,
} from './config.js'
import type { PullWorkerLoop } from './pull-worker.js'
import type { Logger } from './runtime.js'
import { TOOL_NAMES, validateExclude } from './tool-names.js'
import { ECHUAN_SERVICE, type EchuanService } from './service.js'
import { ECHUAN_SKILL_NAMES, registerEchuanSkills } from './skill.js'
import type { WorkerInfoDeps } from './tools/worker-info.js'

export {
  Config,
  DEFAULT_ACTOR,
  DEFAULT_BASE_URL,
  DEFAULT_CONFIG,
  DEFAULT_REQUEST_TIMEOUT_MS,
  WORKER_METADATA_MAX_BYTES,
  metadataByteLength,
  resolveConfig,
} from './config.js'
export type { ConfigInput, ResolvedConfig } from './config.js'
export { READ_TOOL_NAMES, TOOL_NAMES, WRITE_TOOL_NAMES, validateExclude } from './tool-names.js'
export { DEFAULT_POLL_INTERVAL_MS, createEchuanRuntime } from './runtime.js'
export type { EchuanRuntime, EchuanRuntimeOptions, Logger, TimerApi } from './runtime.js'
export { DEFAULT_PRESET_BY_KIND } from './config.js'
export type { PresetByKind } from './config.js'
export {
  ECHUAN_PROJECT_SETUP_SKILL_DESCRIPTION,
  ECHUAN_PROJECT_SETUP_SKILL_NAME,
  ECHUAN_PROJECT_SETUP_SKILL_WHEN_TO_USE,
  ECHUAN_SKILL_DESCRIPTION,
  ECHUAN_SKILL_NAME,
  ECHUAN_SKILL_NAMES,
  ECHUAN_SKILL_WHEN_TO_USE,
  createEchuanProjectSetupSkillRegistration,
  createEchuanSkillRegistration,
  loadEchuanProjectSetupGuide,
  loadEchuanSkillGuide,
  registerEchuanSkill,
  registerEchuanSkills,
} from './skill.js'

/** Cordis 函数式插件标识（同时是 patch 行里的 `id`）。 */
export const name = 'echuan'

/**
 * 依赖服务。
 *
 * - `tools`：宿主层注册全量 21 个 echuan 工具（preset 三档也在它上面收窄）；
 * - `skills`：技能注册表，注册 2 份技能指南；
 * - `agents`：本进程的 agent 注册表。派单按 `project_id` ensureSession 后投给
 *   该会话的 agent；会话 id 为 `<project>--<preset>`（分隔符是
 *   `session.ts` 的 `SESSION_ID_SEPARATOR`——宿主 per-record 存储要求键无 `:`），
 *   cwd 取会话数最多的 workspace。
 *
 * 三者由 `@deepseek-ai/dsh-base` 提供；缺任一则本插件保持未激活，而不是抛错。
 */
export const inject: string[] = ['skills', 'agents', 'tools']

/** 加载日志前缀，验收要求。 */
const TAG = '[dsh-echuan]'

/**
 * 安装驿传接入插件。
 *
 * @param ctx Cordis 上下文（fiber），所有资源都必须挂在它上面
 * @param config 宿主按 {@link Config} 校验后的配置；单测可传 `undefined`
 */
export function apply(ctx: Context, config?: ConfigInput): void {
  const resolved = resolveConfig(config)

  // `exclude` 在这里**同步**校验：未知工具名 / 空白项直接抛 TypeError，让插件激活
  // 失败（0 工具、0 心跳），而不是等惰性 import 后只 warn 一条、把「少注册了工具」
  // 藏到运行期。校验只依赖纯常量模块，不加载 dsh-tools。
  const exclude = validateExclude(resolved.exclude)
  // 日志双写：`console.log` 保证在 `--help` 等日志服务尚未接管的场景也能被观测到，
  // `ctx.logger` 用于进入宿主日志管线（结构化、可落盘）。与 dsh-cron 的做法一致。
  const log = (message: string): void => {
    console.log(message)
    try {
      ctx.logger?.info(message)
    } catch {
      // 日志服务缺失/异常不影响插件装载：console 已输出，继续。
    }
  }

  // 告警单独出口：保留 warn 级别给宿主，同时保证测试/终端可见。
  const warn = (message: string): void => {
    console.warn(message)
    try {
      ctx.logger?.warn?.(message)
    } catch {
      // 同上。
    }
  }

  log(
    `${TAG} 插件加载 name=${name} inject=[${inject.join(', ')}] `
      + `baseUrl=${resolved.baseUrl} actor=${resolved.actor} `
      + `timeout=${resolved.requestTimeoutMs}ms poll=${resolved.worker.poll.enable} `
      + `kinds=[${resolved.worker.kinds.join(',')}] `
      + `presets=[${formatPresetByKind(resolved.worker.presetByKind)}]`,
  )

  // R-02：超限在这里判一次，超限就完全不启动循环（零请求、零定时器）。
  let metadataOverLimit = false
  try {
    const metadataBytes = metadataByteLength(resolved.worker.metadata)
    metadataOverLimit = metadataBytes > WORKER_METADATA_MAX_BYTES
    if (metadataOverLimit) {
      warn(
        `${TAG} 警告：worker.metadata 序列化后 ${metadataBytes}B，`
          + `超过平台约定的 ${WORKER_METADATA_MAX_BYTES}B 上限，不启动心跳循环`
          + '（否则每轮注册都会被拒）；请缩小 metadata 或保持 worker.poll.enable=false',
      )
    }
  } catch (err) {
    // S-04：metadata 不可序列化（循环引用 / BigInt）时只告警，不让插件装载失败。
    warn(`${TAG} 警告：${messageOf(err)}`)
  }

  // 平台心跳要求 kinds 非空：空声明发出去只会每轮 400，开启轮询时先 warn 一条。
  if (resolved.worker.poll.enable && resolved.worker.kinds.length === 0) {
    warn(
      `${TAG} 警告：worker.presetByKind 为空，不启动心跳循环；`
        + '请配置至少一个 kind → preset 映射，或保持 worker.poll.enable=false',
    )
  }

  // worker_id 的**唯一内存来源**：心跳循环。工具层通过这个 getter 读同一个值，
  // 不自留副本、不读磁盘；循环尚未创建时（poll=false）自然是 undefined。
  let loop: PullWorkerLoop | undefined

  // `echuan_worker_info` 的只读依赖：全部惰性（`loop` 与 `ctx.agents` 都在调用时读），
  // 工具本身零 HTTP，不参与心跳与派单。
  const workerInfo: WorkerInfoDeps = {
    pollEnabled: resolved.worker.poll.enable,
    kinds: resolved.worker.kinds,
    workerId: () => loop?.workerId,
    inflight: () => loop?.inflight ?? [],
    get agents() {
      const agents = (ctx as unknown as {
        agents?: { roots(): { id?: string; status?: string }[] }
      }).agents
      return agents === undefined
        ? undefined
        : { roots: () => agents.roots() }
    },
  }

  // host 注册全量工具并 provide 共享服务。**注册顺序是硬约束**：必须在同一个同步续体里
  // 先 registerEchuanTools（全局层 21 个，exclude 已剔除的名字除外）、再 provide `echuan`；
  // 两者之间不得 await。preset 三档 inject ['tools','echuan']，只在 echuan 就绪后 apply，
  // 那时全局名单一定已建好，`ctx.tools.restrict({ deny })` 才不会把 deny 里的名字判成 unknown。
  // 三档在 preset 内怎么收窄（为什么用 deny 不用 allow）见 tools/profile.ts。
  ctx.effect(() => {
    let disposed = false
    let disposeTools: (() => void) | undefined
    let disposeService: (() => void) | undefined
    void Promise.all([import('./client.js'), import('./tools/index.js')])
      .then(([clientModule, toolsModule]) => {
        if (disposed) return
        const client = clientModule.createClient(resolved)
        const service: EchuanService = {
          options: {
            client,
            identity: {
              pollEnabled: resolved.worker.poll.enable,
              get workerId() {
                return loop?.workerId
              },
              notifyReported(workId: string) {
                loop?.notifyReported(workId)
              },
            },
            workerInfo,
            exclude,
          },
          log,
          warn,
        }
        // 同一同步续体：先注册 21 个工具（exclude 已在 options 里生效），再 provide echuan 服务。
        disposeTools = toolsModule.registerEchuanTools(ctx, service.options)
        disposeService = (ctx as unknown as { provide: (name: string, value: unknown) => () => void })
          .provide(ECHUAN_SERVICE, service)
        log(
          `${TAG} host 服务就绪；已注册 ${TOOL_NAMES.length - exclude.length} 个工具`
            + '（preset 三档为可选收窄）',
        )
      })
      .catch((err: unknown) => warn(`${TAG} host 服务启动失败：${messageOf(err)}`))
    return () => {
      disposed = true
      const offService = disposeService
      const offTools = disposeTools
      disposeService = undefined
      disposeTools = undefined
      // 后注册的先注销：工具先于 echuan 服务撤掉（服务在时工具面已完整，反之会留半截）。
      offTools?.()
      offService?.()
    }
  }, 'echuan.service()')

  // 技能注册：正文是随构建产物发布的同步小文件（`lib/assets/*.md`），
  // 不需要惰性 import，也不会拖慢 `--help` 快路径。
  //
  // 两份技能（`echuan-task-execution` 与 `echuan-project-setup`）在**这一个** effect 内
  // 按 `ECHUAN_SKILL_NAMES` 的固定顺序并列注册，共用同一个注销器；不为第二份另开 effect，
  // 保证启动/卸载日志成对、且 fiber 卸载（含 HMR 重载、profile 停用）时两份一起注销。
  ctx.effect(() => {
    let disposeSkills: (() => void) | undefined
    try {
      disposeSkills = registerEchuanSkills(ctx)
      for (const skillName of ECHUAN_SKILL_NAMES) {
        log(`${TAG} 已注册技能 ${skillName}（source=runtime）`)
      }
    } catch (err) {
      warn(`${TAG} 技能注册失败：${messageOf(err)}`)
      return () => {}
    }

    return () => {
      const off = disposeSkills
      disposeSkills = undefined
      if (!off) return
      off()
      for (const skillName of ECHUAN_SKILL_NAMES) {
        log(`${TAG} 已注销技能 ${skillName}`)
      }
    }
  }, 'echuan.skill()')

  // 所有运行期资源（worker 心跳定时器）都挂在同一个 effect 上：
  // fiber dispose（含 HMR 重载、profile 停用）时按逆序清理。
  ctx.effect(() => {
    let disposed = false

    if (!resolved.worker.poll.enable) {
      // 默认关闭：不加载客户端、不建定时器、不发请求。
      log(`${TAG} worker.poll.enable=false，未创建心跳定时器`)
      return () => {}
    }

    if (metadataOverLimit) {
      // R-02：metadata 超限时不加载客户端、不建定时器、不发请求（warn 已在 apply 打过）。
      log(`${TAG} worker.metadata 超过 ${WORKER_METADATA_MAX_BYTES}B，未创建心跳定时器`)
      return () => {}
    }

    if (resolved.worker.kinds.length === 0) {
      // 平台心跳要求 kinds 非空：warn 已在 apply 打过，这里不加载客户端、不建定时器。
      log(`${TAG} worker.kinds 为空，未创建心跳定时器`)
      return () => {}
    }

    // 惰性加载：只有真正启用轮询时才引入 fetch 客户端与 worker 循环，
    // 保证 `--help` 快路径不加载 HTTP / dsh-llm 依赖。
    void (async () => {
      try {
        const [clientModule, pullModule, sessionModule] = await Promise.all([
          import('./client.js'),
          import('./pull-worker.js'),
          import('./session.js'),
        ])
        if (disposed) return

        const client = clientModule.createClient(resolved)
        const ensureProjectSession = sessionModule.createSessionEnsurer(ctx, {
          warn: message => warn(message),
          info: message => log(message),
        })
        const nextLoop = pullModule.createPullWorkerLoop({
          config: resolved,
          client,
          // 兼容回退：仅在 ensureSession 未提供时才使用。
          agents: { roots: () => ctx.agents.roots() },
          // 项目级会话：sessionId = `<project>--<preset>`（分隔符见 session.ts 的
          // SESSION_ID_SEPARATOR；`:` 会被宿主 per-record 存储拒绝），
          // cwd 取会话数最多的 workspace。
          // 服务每次调用时惰性读取，避免插件加载早期服务未就绪。
          ensureSession: async (projectId, presetId) => (await ensureProjectSession(
            resolved.worker.sessionKey === 'project'
              ? projectId
              : sessionModule.composeSessionId(projectId, presetId ?? 'default'),
            presetId,
          ))?.agent as Agent | undefined,
          logger: toRuntimeLogger(log, warn),
        })
        loop = nextLoop

        if (disposed) {
          nextLoop.dispose('plugin dispose')
          return
        }
        nextLoop.start()
      } catch (err) {
        warn(`${TAG} 心跳启动失败：${messageOf(err)}`)
      }
    })()

    return () => {
      disposed = true
      const active = loop
      loop = undefined
      active?.dispose('plugin dispose')
    }
  }, 'echuan.runtime()')
}

/** 把生效的 kind → preset 映射压成一行日志，补上平台那边看不到的中央可见性。 */
function formatPresetByKind(presetByKind: Readonly<Record<string, string>>): string {
  const entries = Object.entries(presetByKind)
  if (entries.length === 0) return '未配置（回落 registry 默认 preset）'
  return entries.map(([kind, preset]) => `${kind}→${preset}`).join(',')
}

/** 把插件的两个日志出口适配成 worker 循环要求的 `Logger`。 */
function toRuntimeLogger(
  info: (message: string) => void,
  warn: (message: string) => void,
): Logger {
  return { info, warn }
}

function messageOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}
