/**
 * 技能（SKILL）注册 —— `echuan-task-execution` 的**唯一注册出口**。
 *
 * 职责：
 *   1. 读取随构建产物发布的技能正文（`./assets/echuan-task-execution.md`）；
 *   2. 组装为运行时技能贡献（`SkillRegistration`）；
 *   3. 经 `ctx.skills.register()` 注册到当前上下文作用域，并返回注销器。
 *
 * 正文来源：`src/assets/echuan-task-execution.md`（纯指令、无副作用）。
 *   `.md` 不属于 TS 编译产物，`tsc` 不搬运；由 `scripts/copy-assets.mjs` 在
 *   `pnpm build` 时复制到 `lib/assets/echuan-task-execution.md`，使源码态
 *   （`src/skill.ts` → `src/assets/...`）与编译态（`lib/skill.js` → `lib/assets/...`）
 *   的相对路径一致，因此本文件在 vitest 与运行时均可加载同一份正文。
 *
 * 依赖：调用方（`index.ts`）需 `inject` 含 `'skills'`，保证 `ctx.skills` 就绪；
 *   `@deepseek-ai/dsh-skill` 仅用于类型（编译期擦除，无运行时裸包导入）。
 *
 * 注册生命周期：`ctx.skills.register()` 返回的注销器由调用方经 `ctx.effect` 管理，
 *   插件 fiber 卸载（含 HMR 重载、profile 停用）时随插件一并注销该技能。
 */
import { readFileSync } from 'node:fs'
import type { Context } from '@deepseek-ai/cordis'
import type { SkillRegistration } from '@deepseek-ai/dsh-skill'

/** 技能标识符（kebab-case，满足 `^[a-z0-9]+(?:-[a-z0-9]+)*$`）。 */
export const ECHUAN_SKILL_NAME = 'echuan-task-execution'

/**
 * 面向模型的路由描述（供技能目录展示，长度须 ≤500 字符）。
 *
 * 说清「何时该加载」比复述正文更有用：正文在加载后才进入上下文。
 */
export const ECHUAN_SKILL_DESCRIPTION =
  '驿传（echuan）工作项协议：kind 与交付物形态、状态流转、租约归属与续租规则、'
  + 'echuan_task_report 的四段式报告契约、门禁红线，以及 204 / 400 / 409 等平台响应的处理。'
  + '收到 echuan 工作项派单、需要核对平台规则或提交报告时加载。'

/** 补充路由提示（模型侧/用户侧路由参考）。 */
export const ECHUAN_SKILL_WHEN_TO_USE =
  '收到驿传工作项派单、需要确认交付物形态 / 租约归属 / 报告四段式，'
  + '或处理 204、400、409 等平台响应时。'

/**
 * 技能正文在运行时的绝对路径。
 *
 * 相对本模块（编译产物 `lib/skill.js`，源码 `src/skill.ts`）解析
 * `./assets/echuan-task-execution.md`，两种形态下均指向同名相对目录。
 */
const GUIDE_URL = new URL('./assets/echuan-task-execution.md', import.meta.url)

/**
 * 读取技能正文（Markdown）。
 *
 * @returns 技能正文。
 * @throws {Error} 正文缺失或不可读（属构建/打包缺陷，应显式暴露）。
 */
export function loadEchuanSkillGuide(): string {
  return readFileSync(GUIDE_URL, 'utf8')
}

/**
 * 组装运行时技能注册对象（无副作用，便于单测断言）。
 *
 * `source: 'runtime'` 表示运行时贡献；`invocation` 同时开放模型侧与用户侧，
 * 使技能既能被模型按描述自动加载，也能被用户显式调用。
 */
export function createEchuanSkillRegistration(): SkillRegistration {
  return {
    name: ECHUAN_SKILL_NAME,
    description: ECHUAN_SKILL_DESCRIPTION,
    whenToUse: ECHUAN_SKILL_WHEN_TO_USE,
    source: 'runtime',
    content: loadEchuanSkillGuide(),
    invocation: { modelInvocable: true, userInvocable: true },
  }
}

/**
 * 将 `echuan-task-execution` 技能注册到当前上下文（唯一注册出口）。
 *
 * @param ctx 插件上下文（需 `inject` 含 `'skills'`，`ctx.skills` 就绪）。
 * @returns 注销器：由调用方绑定到 `ctx.effect`，插件卸载时注销该技能。
 */
export function registerEchuanSkill(ctx: Context): () => void {
  return ctx.skills.register(createEchuanSkillRegistration())
}

/* ------------------------------------------------------------------------- *
 * 第二份技能：`echuan-project-setup`（与旧技能并列注册，不改旧出口）
 *
 * 分工：旧技能讲「拿到工作项之后怎么跑」（工作项协议、租约、报告契约）；
 * 本技能讲「一件事要不要上平台、怎么建卡、哪一步由人拍板」（项目立项判断）。
 * 两份正文各自自足，互不引用。
 *
 * 与旧导出的关系：`registerEchuanSkill` 仍是旧技能**单独**注册的出口，签名与行为
 * 都不变（既有单测与探针继续用它）；插件启动改走文件末尾的聚合入口
 * `registerEchuanSkills`，在同一 effect 内按固定顺序并列注册两份、返回一个注销器。
 *
 * 正文来源：`src/assets/echuan-project-setup.md`，与旧技能同一条搬运链路
 * （`scripts/copy-assets.mjs` → `lib/assets/echuan-project-setup.md`），因此源码态
 * （`src/skill.ts`）与编译态（`lib/skill.js`）都能读到同一份正文。
 * ------------------------------------------------------------------------- */

/** 第二份技能的标识符（kebab-case，满足 `^[a-z0-9]+(?:-[a-z0-9]+)*$`）。 */
export const ECHUAN_PROJECT_SETUP_SKILL_NAME = 'echuan-project-setup'

/**
 * 第二份技能面向模型的路由描述（长度须 ≤500 字符）。
 *
 * 写「什么时候该看」而不是「派单来了怎么办」：本技能的使用前提是手里有活要判断
 * 怎么落到平台上，不依赖任何上游派单动作。
 */
export const ECHUAN_PROJECT_SETUP_SKILL_DESCRIPTION =
  '驿传（echuan）项目立项判断：要不要上平台、建在哪儿、从哪一段起建、'
  + '这一段建哪几张卡、卡谁跑、哪一步必须由人拍板。六段判断各给先做的动作、判据与判错后果。'
  + '手里有活要在平台上办下去、或需要决定怎么建卡与排布时加载。'

/** 第二份技能的补充路由提示（模型侧/用户侧路由参考）。 */
export const ECHUAN_PROJECT_SETUP_SKILL_WHEN_TO_USE =
  '要判断一件事该不该上平台、建在哪个项目的哪一段、这一段该建哪几张卡、'
  + '卡由谁跑、以及哪一步必须由人拍板时。'

/** 第二份技能正文在运行时的绝对路径（解析规则同 {@link GUIDE_URL}）。 */
const PROJECT_SETUP_GUIDE_URL = new URL('./assets/echuan-project-setup.md', import.meta.url)

/**
 * 读取第二份技能正文（Markdown）。
 *
 * @returns 技能正文。
 * @throws {Error} 正文缺失或不可读（属构建/打包缺陷，应显式暴露）。
 */
export function loadEchuanProjectSetupGuide(): string {
  return readFileSync(PROJECT_SETUP_GUIDE_URL, 'utf8')
}

/**
 * 组装第二份技能的运行时注册对象（无副作用，便于单测断言）。
 *
 * 与旧那份同形：`source: 'runtime'`，模型侧与用户侧都开放调用。
 */
export function createEchuanProjectSetupSkillRegistration(): SkillRegistration {
  return {
    name: ECHUAN_PROJECT_SETUP_SKILL_NAME,
    description: ECHUAN_PROJECT_SETUP_SKILL_DESCRIPTION,
    whenToUse: ECHUAN_PROJECT_SETUP_SKILL_WHEN_TO_USE,
    source: 'runtime',
    content: loadEchuanProjectSetupGuide(),
    invocation: { modelInvocable: true, userInvocable: true },
  }
}

/** 一份技能的「名字 → 注册工厂」登记项。 */
interface EchuanSkillEntry {
  readonly name: string
  readonly create: () => SkillRegistration
}

/**
 * 每份技能「名字 → 注册工厂」的唯一登记处（旧技能在前、新技能在后）。
 *
 * 顺序与工厂只在这一个数组里出现：聚合注册遍历它，{@link ECHUAN_SKILL_NAMES} 由它派生，
 * 插件启动 / 卸载日志打印的也是派生出来的名单。加第三份技能时只加一行，
 * 不会出现「日志先报喜、实际没注册」。
 */
const ECHUAN_SKILL_ENTRIES: readonly EchuanSkillEntry[] = [
  { name: ECHUAN_SKILL_NAME, create: createEchuanSkillRegistration },
  { name: ECHUAN_PROJECT_SETUP_SKILL_NAME, create: createEchuanProjectSetupSkillRegistration },
]

/**
 * 所有技能的注册顺序（旧技能在前、新技能在后）。
 *
 * 由 {@link ECHUAN_SKILL_ENTRIES} **派生**，不另写一份名单：聚合注册、插件启动/卸载日志、
 * 后续探针清单与 README 口径都以它为准——顺序与工厂同源，改登记处一处即全局一致。
 */
export const ECHUAN_SKILL_NAMES: readonly string[] = ECHUAN_SKILL_ENTRIES.map(entry => entry.name)

/**
 * 逆序逐个注销；单个 disposer 抛错**不阻断**其余 disposer，全部跑完后再抛第一个错误
 * （保持「注销错误可见」的旧行为，同时避免半注销残留）。
 */
function disposeEach(disposers: readonly (() => void)[]): void {
  let firstError: unknown
  let failed = false
  for (const dispose of [...disposers].reverse()) {
    try {
      dispose()
    } catch (err) {
      if (!failed) {
        failed = true
        firstError = err
      }
    }
  }
  if (failed) throw firstError
}

/**
 * 回滚专用：逆序逐个注销且**吞掉**注销错误，保证抛给调用方的仍是原始注册错误。
 */
function disposeEachQuietly(disposers: readonly (() => void)[]): void {
  for (const dispose of [...disposers].reverse()) {
    try {
      dispose()
    } catch {
      // 回滚阶段不让注销错误盖住原始注册错误。
    }
  }
}

/**
 * 把所有登记在 {@link ECHUAN_SKILL_ENTRIES} 里的技能按顺序一起注册到当前上下文。
 *
 * 任一步失败会把已注册的那几份回滚后再抛出（保留**原始注册错误**），避免
 * 「第二份报错、第一份留在注册表里」的泄漏；调用方（`index.ts`）沿用既有行为：
 * 捕获后只 warn，不抛出。
 *
 * @param ctx 插件上下文（需 `inject` 含 `'skills'`，`ctx.skills` 就绪）。
 * @returns 注销器（幂等）：一次调用按逆序注销每一份，由调用方绑定到同一个 `ctx.effect`。
 */
export function registerEchuanSkills(ctx: Context): () => void {
  const disposers: Array<() => void> = []
  try {
    for (const entry of ECHUAN_SKILL_ENTRIES) {
      disposers.push(ctx.skills.register(entry.create()))
    }
  } catch (err) {
    disposeEachQuietly(disposers)
    throw err
  }

  let disposed = false
  return () => {
    if (disposed) return
    disposed = true
    disposeEach(disposers)
  }
}
