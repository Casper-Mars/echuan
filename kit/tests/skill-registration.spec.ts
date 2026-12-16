/**
 * 两份技能**并列注册**单测（回归保护：L2）。
 *
 * 覆盖验收项：
 * 1. 第二份技能 `echuan-project-setup` 的元信息与注册对象与旧那份同形
 *    （`source: 'runtime'`、模型侧与用户侧都开放调用、正文非空）；
 * 2. 聚合注册函数按固定顺序（旧技能在前、新技能在后）注册两份、只返回一个注销器；
 *    注销**逆序**执行、每份恰好一次、第二次调用不再调 disposer 也不抛错（幂等靠 disposer
 *    调用序列观测，不看注册表——假 ctx 的 dispose 自己就幂等，观测不出来）；
 * 3. 某个 disposer 抛错不阻断其余；第二份注册失败时回滚第一份，且保留**原始注册错误**；
 * 4. 插件启动/卸载只用一个 `echuan.skill()` effect：日志两行「已注册技能」、两行「已注销技能」，
 *    两个技能名各出现一次；注册抛错时只 warn 不抛、不留半份注册（既有行为保留）；
 * 5. `pnpm build` 后 `lib/assets/` 下两份正文都在、与 `src/assets/` 逐字节一致，且从编译产物加载的
 *    正文非空（未构建时该条跳过，而不是伪造通过）；
 * 6. 描述的可发现性下限：三类场景词（动作 / 判断 / 触发）各有落点（动作类须在**肯定语境**里，
 *    否定小句「还没建项目」不算）、首句是场景式开场且与旧技能描述的首句结构不撞车（定义式
 *    只认「品牌名 + 短标签 + 冒号」，冒号前含场景主语的整句场景不算定义式）、不以派单为前提、
 *    长度在限内。判据是词类与结构，不是某一句文案。
 *
 * 为什么值得长期回归：注册与注销是装包后的可见契约——少注册一份，模型侧就少一条路由；
 * 注销漏一份，HMR 重载 / profile 停用后注册表里会留下幽灵技能。两者都不会在别处报错。
 */
import { existsSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Context } from '@deepseek-ai/cordis'
import type { SkillRegistration, SkillSummary } from '@deepseek-ai/dsh-skill'
import { apply } from '../src/index.js'
import {
  ECHUAN_PROJECT_SETUP_SKILL_DESCRIPTION,
  ECHUAN_PROJECT_SETUP_SKILL_NAME,
  ECHUAN_PROJECT_SETUP_SKILL_WHEN_TO_USE,
  ECHUAN_SKILL_DESCRIPTION,
  ECHUAN_SKILL_NAME,
  ECHUAN_SKILL_NAMES,
  createEchuanProjectSetupSkillRegistration,
  createEchuanSkillRegistration,
  loadEchuanProjectSetupGuide,
  registerEchuanSkills,
} from '../src/skill.js'

const here = path.dirname(fileURLToPath(import.meta.url))
const kitRoot = path.resolve(here, '..')
const builtModule = path.join(kitRoot, 'lib/skill.js')
const builtSetupAsset = path.join(kitRoot, 'lib/assets/echuan-project-setup.md')
const builtTaskAsset = path.join(kitRoot, 'lib/assets/echuan-task-execution.md')

/** 一类场景词：候选词 + 该类是否要求「肯定语境」。 */
interface SceneWordClass {
  /** 候选词：同类里换同义词不影响判据。 */
  readonly words: readonly string[]
  /**
   * 要求命中出现在**肯定语境**：否定小句里的词不算落点。
   *
   * 动作类必须开这一项——「还没建项目也没铺卡」只说明这件事还没发生，不能顶替
   * 「把一件事立项 / 铺卡」这类肯定动作；否则删掉给出动作的整句，用例仍会绿。
   */
  readonly requireAffirmative?: boolean
}

/**
 * 描述可发现性的三类场景词（判词类，不钉句子）。
 *
 * 卡片判据：模型在「用户直接丢来一件事、还没建项目也没铺卡」时也要能判断该不该加载。
 * 每类给几个同义说法，改文案时换词不换类不会红；把某一类整体删掉（例如只留判断词）
 * 对应用例必红——这正是本组用例存在的理由。
 */
const SCENE_WORDS: Readonly<Record<'action' | 'judge' | 'trigger', SceneWordClass>> = {
  /** 动作类：真要平台上动手做的事（要求肯定语境）。 */
  action: {
    words: ['建项目', '开项目', '立项', '铺卡', '铺任务', '建卡', '拆阶段'],
    requireAffirmative: true,
  },
  /** 判断类：动手前要回答的问题。 */
  judge: { words: ['要不要上平台', '该不该上平台', '从哪一段起', '哪几张卡'] },
  /** 触发类：「派单之前」那半个场景——用户直接给来的一件事。 */
  trigger: { words: ['用户直接', '一个 issue', '一句需求', '交给平台', '丢来一件事', '手上只有'] },
}

/** 文本命中了哪些候选词（断言消息要能直接看出「差的是哪一类」）。 */
function hits(text: string, words: readonly string[]): string[] {
  return words.filter(word => text.includes(word))
}

/** 分句切分：判断否定只看词所在的那一小句（括号、顿号、破折号都算分句边界）。 */
const CLAUSE_SPLIT = /[，。；！？：:、（）()—–\-\s]/

/** 否定词：出现在候选词之前，就把这一句的命中判成否定语境。 */
const NEGATION_BEFORE = /还没|没有|不必|不用|不是|不能|不|没|未|别/

/**
 * 只算**肯定语境**的命中：词前没有否定词的分句才计一次。
 *
 * 「还没建项目也没铺卡」里的「建项目」不算落点——它说的是没做。删掉给出肯定动作的
 * 那句话之后，动作类就应当没有命中（这是上一轮被评审复现的假绿）。
 */
function affirmativeHits(text: string, words: readonly string[]): string[] {
  const clauses = text.split(CLAUSE_SPLIT).filter(clause => clause.length > 0)
  return words.filter(word =>
    clauses.some(clause => {
      const at = clause.indexOf(word)
      return at >= 0 && !NEGATION_BEFORE.test(clause.slice(0, at))
    }),
  )
}

/** 首句：取第一个句末标点之前的部分。 */
function firstSentence(text: string): string {
  const end = text.search(/[。！？]/)
  return (end >= 0 ? text.slice(0, end) : text).trim()
}

/** 场景式开场：首句带场景主语或引导词（用户 / 有人 / 当 / 手上 …）。 */
const SCENE_LEAD = /用户|有人|当|如果|若|遇到|面对|手上|手里|接到|丢来|抛来/

/**
 * 定义式开场：「品牌名 + 短标签 + 全角冒号」，即旧技能描述「驿传（echuan）工作项协议：…」的形状。
 *
 * 两条同时满足才算定义式：
 *   ① 首句冒号前的部分 ≤24 个字符、且不含顿号逗号分号——即一个「短标签」；
 *   ② 这个标签里没有场景主语 / 引导词（用户 / 有人 / 当 / 遇到 …）。
 *
 * ② 是必需的：`用户直接丢来一件事：先判断要不要上平台…` 冒号前是一个**完整场景**，不是
 * 名词标签，只按长度判会把它误判成定义式（上一轮评审复现的假红）。反过来，旧描述与
 * 「驿传（echuan）项目立项判断：…」冒号前都是纯标签，两条都满足，仍判定义式。
 */
const LABEL_LEAD = /^([^，、；。！？：]{1,24})：/

function isLabelLead(sentence: string): boolean {
  const tag = LABEL_LEAD.exec(sentence)?.[1]
  if (!tag) return false
  return !SCENE_LEAD.test(tag)
}

/**
 * 「以上游动作作为加载前提」的说法（禁的是前提，不是「派单」这个平台事实本身）。
 *
 * 覆盖的是「等到派单之后再说」这类措辞：把它写进描述，等于又回到「派单之前没人管」的老问题。
 */
const UPSTREAM_PRECONDITION = /收到派单|接到派单|拿到派单|等到派单|有了派单|派单之后|派单后/
/** 固定顺序：旧技能在前、新技能在后（与探针清单、README 口径一致）。 */
const EXPECTED_ORDER = ['echuan-task-execution', 'echuan-project-setup']

/**
 * 构造只提供 `skills` 的假上下文；`register` 语义与真实注册表一致（返回注销器）。
 *
 * `disposed` 记录**每次 disposer 被真正调用**的技能名与顺序：注销顺序、注销次数与幂等性
 * 都靠它观测。只看 `names`（注册表内容）是观测不到幂等的——假 ctx 自己的 dispose 恰好
 * 也幂等，实现里删掉重入守卫会照样绿。
 *
 * @param options.failOn 第几次 `register` 调用抛错（验证回滚），缺省不抛。
 * @param options.throwOnDisposeOf 指定技能的 disposer 抛错（验证逐个 try 不互相阻断）。
 */
function createSkillContext(options: {
  failOn?: number
  throwOnDisposeOf?: string
} = {}): { ctx: Context; names: string[]; disposed: string[] } {
  const names: string[] = []
  const disposed: string[] = []
  let calls = 0
  const skills = {
    register(skill: SkillRegistration): () => void {
      calls += 1
      if (options.failOn !== undefined && calls === options.failOn) throw new Error('register 拒绝')
      names.push(skill.name)
      return () => {
        disposed.push(skill.name)
        if (options.throwOnDisposeOf === skill.name) throw new Error('dispose 拒绝')
        const index = names.indexOf(skill.name)
        if (index >= 0) names.splice(index, 1)
      }
    },
    async list(): Promise<SkillSummary[]> {
      return names.map(name => ({
        name,
        description: '',
        source: 'runtime' as const,
        provider: 'runtime',
        invocation: { modelInvocable: true, userInvocable: true },
      }))
    },
  }
  return { ctx: { skills } as unknown as Context, names, disposed }
}

/**
 * 插件 `apply` 需要的最小上下文：effect / provide / skills / agents / logger。
 *
 * @param failOn 第几次 `skills.register` 调用抛错（用于验证「注册失败只 warn 不抛」），缺省不抛。
 */
function createPluginContext(failOn?: number): {
  ctx: Context
  labels: string[]
  registered: string[]
  services: Map<string, unknown>
  disposeAll(): void
} {
  const labels: string[] = []
  const disposers: Array<() => void> = []
  const registered: string[] = []
  const services = new Map<string, unknown>()

  let skillCalls = 0
  const base = {
    effect(execute: () => (() => void) | void, label?: string) {
      labels.push(label ?? '')
      const cleanup = execute()
      if (typeof cleanup === 'function') disposers.push(cleanup)
      return { dispose: async () => {} }
    },
    provide(name: string, value: unknown) {
      services.set(name, value)
    },
    tools: {
      // host 在全局层注册 21 个工具（本文件只关心技能 effect，工具注册用最小假实现）
      register(_tool: { name: string }) {
        return () => {}
      },
    },
    skills: {
      register(skill: { name: string }) {
        skillCalls += 1
        if (failOn !== undefined && skillCalls === failOn) throw new Error('register 拒绝')
        registered.push(skill.name)
        return () => {
          const index = registered.indexOf(skill.name)
          if (index >= 0) registered.splice(index, 1)
        }
      },
    },
    agents: { roots: () => [], get: () => undefined },
    logger: { info: () => {}, warn: () => {}, debug: () => {}, error: () => {} },
  }

  return {
    ctx: base as unknown as Context,
    labels,
    registered,
    services,
    disposeAll() {
      for (const disposer of [...disposers].reverse()) disposer()
    },
  }
}

function logLines(spy: { mock: { calls: unknown[][] } }): string[] {
  return spy.mock.calls.map(call => String(call[0]))
}

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('第二份技能元信息', () => {
  it('技能名精确为 echuan-project-setup（kebab-case），且排在旧技能之后', () => {
    expect(ECHUAN_PROJECT_SETUP_SKILL_NAME).toBe('echuan-project-setup')
    expect(ECHUAN_PROJECT_SETUP_SKILL_NAME).toMatch(/^[a-z0-9]+(?:-[a-z0-9]+)*$/)
    expect(createEchuanProjectSetupSkillRegistration().name).toBe('echuan-project-setup')
    expect([...ECHUAN_SKILL_NAMES]).toEqual(EXPECTED_ORDER)
  })

  it('description / whenToUse 非空，description ≤500 字符且含加载动作词', () => {
    const reg = createEchuanProjectSetupSkillRegistration()
    expect(reg.description.trim().length).toBeGreaterThan(0)
    expect(reg.whenToUse?.trim().length ?? 0).toBeGreaterThan(0)
    expect(reg.description.length).toBeLessThanOrEqual(500)
    expect(ECHUAN_PROJECT_SETUP_SKILL_DESCRIPTION.length).toBeLessThanOrEqual(500)
    expect(ECHUAN_PROJECT_SETUP_SKILL_WHEN_TO_USE.trim().length).toBeGreaterThan(0)
    expect(reg.description).toContain('echuan')
    // 描述要给出「何时加载」这个动作，而不是只报技能名。具体措辞（含措辞判据）归 dev-4，
    // 本卡只断动作词存在，避免把后续卡的文案自由度提前钉死在这里。
    expect(reg.description).toContain('加载')
  })

  it('注册对象与旧那份同形：runtime 来源、模型与用户均可调用、正文非空', () => {
    const reg = createEchuanProjectSetupSkillRegistration()
    const old = createEchuanSkillRegistration()
    expect(reg.source).toBe('runtime')
    expect(reg.invocation).toEqual({ modelInvocable: true, userInvocable: true })
    expect(reg.invocation).toEqual(old.invocation)
    expect(reg.source).toBe(old.source)
    expect(reg.content.length).toBeGreaterThan(0)
    expect(loadEchuanProjectSetupGuide().length).toBeGreaterThan(0)
    expect(reg.content).toBe(loadEchuanProjectSetupGuide())
    // 12000 不是自造阈值：出处是方案 §4.2 的正文长度区间 1500–12000（与旧技能同口径）。
    expect(reg.content.length).toBeLessThanOrEqual(12000)
  })
})

describe('描述可发现性（三类场景词 / 首句结构 / 长度）', () => {
  const description = ECHUAN_PROJECT_SETUP_SKILL_DESCRIPTION
  const whenToUse = ECHUAN_PROJECT_SETUP_SKILL_WHEN_TO_USE

  it('描述命中三类场景词：动作类 / 判断类 / 触发类各至少一个（动作类要肯定语境）', () => {
    for (const [kind, spec] of Object.entries(SCENE_WORDS)) {
      const matched = spec.requireAffirmative
        ? affirmativeHits(description, spec.words)
        : hits(description, spec.words)
      expect(matched, '描述缺「' + kind + '」类词面，候选词：' + spec.words.join(' / '))
        .not.toEqual([])
    }
  })

  it('路由提示也给出触发场景（说清「什么时候」），不只是列一串判断问题', () => {
    const triggerWords = SCENE_WORDS.trigger.words
    expect(hits(whenToUse, triggerWords), '路由提示缺触发类词面：' + triggerWords.join(' / '))
      .not.toEqual([])
  })

  it('描述与路由提示都不以上游派单为前提，也不点名另一份技能', () => {
    for (const [label, text] of [['描述', description], ['路由提示', whenToUse]] as const) {
      expect(text, label + '把上游派单写成加载前提').not.toMatch(UPSTREAM_PRECONDITION)
      expect(text, label + '点到了另一份技能名').not.toContain(ECHUAN_SKILL_NAME)
    }
  })

  it('首句是场景式开场，与旧技能描述的首句结构不撞车', () => {
    const oldFirst = firstSentence(ECHUAN_SKILL_DESCRIPTION)
    const newFirst = firstSentence(description)

    // ① 场景式开场：首句带场景主语 / 引导词，模型才可能在「还没建项目」时想到这份技能。
    expect(SCENE_LEAD.test(newFirst), '首句没有场景主语：「' + newFirst + '」').toBe(true)
    // ② 不是定义式开场：品牌名 + 短标签 + 冒号 那种形状留给旧描述，别撞车。
    expect(isLabelLead(newFirst), '首句是定义式开场，与旧描述同构：「' + newFirst + '」').toBe(false)
    // ③ 结构必须与旧描述不同：两边都用（或都不用）定义式即视为撞车。
    expect(isLabelLead(newFirst), '新旧两份描述的首句结构撞车').not.toBe(isLabelLead(oldFirst))
  })

  it('描述与路由提示各自 ≤500 字符，正文长度落在 1500–12000 字符', () => {
    expect(description.length, '描述 ' + description.length + ' 字符').toBeLessThanOrEqual(500)
    expect(whenToUse.length, '路由提示 ' + whenToUse.length + ' 字符').toBeLessThanOrEqual(500)
    const content = loadEchuanProjectSetupGuide()
    expect(content.length, '正文 ' + content.length + ' 字符').toBeGreaterThanOrEqual(1500)
    expect(content.length, '正文 ' + content.length + ' 字符').toBeLessThanOrEqual(12000)
  })
})

describe('聚合注册 / 注销生命周期', () => {
  it('按固定顺序注册两份，只返回一个注销器；注销后清单为空', async () => {
    const { ctx, names } = createSkillContext()
    const spy = vi.spyOn(ctx.skills, 'register')

    const dispose = registerEchuanSkills(ctx)

    expect(spy).toHaveBeenCalledTimes(2)
    expect(spy.mock.calls.map(call => call[0].name)).toEqual(EXPECTED_ORDER)
    expect(names).toEqual(EXPECTED_ORDER)
    expect((await ctx.skills.list()).map(skill => skill.name)).toEqual(EXPECTED_ORDER)
    expect(typeof dispose).toBe('function')

    dispose()
    expect(names).toEqual([])
    expect(await ctx.skills.list()).toEqual([])
  })

  it('注销逆序、每份只调一次；第二次调用不再调 disposer，也不抛错', () => {
    const { ctx, names, disposed } = createSkillContext()
    const dispose = registerEchuanSkills(ctx)

    expect(disposed).toEqual([])

    dispose()
    // ① 逆序：新技能先注销、旧技能后注销（与注册顺序相反）。
    expect(disposed).toEqual([...EXPECTED_ORDER].reverse())
    // ② 一轮注销后 disposer 调用次数 == 技能数（每份恰好一次）。
    expect(disposed).toHaveLength(EXPECTED_ORDER.length)
    expect(names).toEqual([])

    // ③ 幂等：第二次调用不增加任何 disposer 调用，也不抛错。
    expect(() => dispose()).not.toThrow()
    expect(disposed).toHaveLength(EXPECTED_ORDER.length)
  })

  it('某个 disposer 抛错不阻断其余 disposer，注销错误仍可见', () => {
    const { ctx, disposed } = createSkillContext({ throwOnDisposeOf: 'echuan-task-execution' })
    const dispose = registerEchuanSkills(ctx)

    // 旧技能的 disposer 抛错，新技能的仍被调用到（逐个 try，不互相阻断）。
    expect(() => dispose()).toThrow('dispose 拒绝')
    expect(disposed).toEqual([...EXPECTED_ORDER].reverse())
  })

  it('第二份注册失败时回滚第一份，不留残影', () => {
    const { ctx, names, disposed } = createSkillContext({ failOn: 2 })

    expect(() => registerEchuanSkills(ctx)).toThrow('register 拒绝')
    expect(names).toEqual([])
    expect(disposed).toEqual(['echuan-task-execution'])
  })

  it('回滚时某个 disposer 抛错，不覆盖原始注册错误', () => {
    const { ctx, disposed } = createSkillContext({
      failOn: 2,
      throwOnDisposeOf: 'echuan-task-execution',
    })

    // 抛出来的必须是原始注册错误，而不是回滚阶段 disposer 的错误。
    expect(() => registerEchuanSkills(ctx)).toThrow('register 拒绝')
    expect(disposed).toEqual(['echuan-task-execution'])
  })
})

describe('插件启动只用一个 echuan.skill() effect', () => {
  it('启动打印两行「已注册技能」、卸载打印两行「已注销技能」，两个名字各出现一次', async () => {
    const spy = vi.spyOn(console, 'log').mockImplementation(() => {})
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    const fake = createPluginContext()
    apply(fake.ctx, undefined)
    await vi.waitFor(() => { expect(fake.services.has('echuan')).toBe(true) })

    // 不为第二份技能另开 effect：仍然只有 service / skill / runtime 三个，skill 只有一处。
    expect(fake.labels).toEqual(['echuan.service()', 'echuan.skill()', 'echuan.runtime()'])
    expect(fake.registered).toEqual(EXPECTED_ORDER)

    const registeredLines = logLines(spy).filter(line => line.includes('已注册技能'))
    expect(registeredLines).toHaveLength(2)
    expect(registeredLines[0]).toContain('echuan-task-execution')
    expect(registeredLines[1]).toContain('echuan-project-setup')
    for (const skillName of EXPECTED_ORDER) {
      expect(registeredLines.filter(line => line.includes(skillName))).toHaveLength(1)
    }

    fake.disposeAll()

    expect(fake.registered).toEqual([])
    const disposedLines = logLines(spy).filter(line => line.includes('已注销技能'))
    expect(disposedLines).toHaveLength(2)
    expect(disposedLines[0]).toContain('echuan-task-execution')
    expect(disposedLines[1]).toContain('echuan-project-setup')
    for (const skillName of EXPECTED_ORDER) {
      expect(disposedLines.filter(line => line.includes(skillName))).toHaveLength(1)
    }
  })

  it('注册失败只 warn 不抛（既有行为保留），且不留下半份注册与已注册日志', async () => {
    const logSpy = vi.spyOn(console, 'log').mockImplementation(() => {})
    const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const fake = createPluginContext(2)

    expect(() => apply(fake.ctx, undefined)).not.toThrow()
    await vi.waitFor(() => { expect(fake.services.has('echuan')).toBe(true) })

    const warns = warnSpy.mock.calls.map(call => String(call[0]))
    expect(warns.some(line => line.includes('技能注册失败'))).toBe(true)
    // 第二份失败 → 第一份已被聚合注册函数回滚，注册表为空、也不打印「已注册技能」。
    expect(fake.registered).toEqual([])
    expect(logLines(logSpy).filter(line => line.includes('已注册技能'))).toEqual([])
  })
})

describe('随构建产物发布', () => {
  it('源码两份正文都在且非空', () => {
    for (const rel of ['src/assets/echuan-task-execution.md', 'src/assets/echuan-project-setup.md']) {
      const asset = path.join(kitRoot, rel)
      expect(existsSync(asset), `缺资源：${rel}`).toBe(true)
      expect(readFileSync(asset, 'utf8').length).toBeGreaterThan(0)
    }
  })

  it.skipIf(!existsSync(builtModule))(
    'build 后 lib/assets 下两份正文都在，且新技能正文加载函数返回非空',
    async () => {
      const built = await import(pathToFileURL(builtModule).href) as typeof import('../src/skill.js')
      expect(existsSync(builtTaskAsset)).toBe(true)
      expect(existsSync(builtSetupAsset)).toBe(true)
      expect(built.loadEchuanProjectSetupGuide().length).toBeGreaterThan(0)
      expect(built.loadEchuanSkillGuide().length).toBeGreaterThan(0)
      expect(built.createEchuanProjectSetupSkillRegistration().content)
        .toBe(readFileSync(builtSetupAsset, 'utf8'))
      // 构建产物与源码逐字节一致：搬 .md 那一步漏一份、或改了源码没重建，这里就红。
      for (const [srcRel, builtAsset] of [
        ['src/assets/echuan-task-execution.md', builtTaskAsset],
        ['src/assets/echuan-project-setup.md', builtSetupAsset],
      ] as const) {
        expect(readFileSync(builtAsset, 'utf8'), '构建产物与源码不一致：' + srcRel)
          .toBe(readFileSync(path.join(kitRoot, srcRel), 'utf8'))
      }
    },
  )
})
