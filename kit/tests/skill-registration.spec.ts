/**
 * 两份技能**并列注册**单测（回归保护：L2）。
 *
 * 覆盖验收项：
 * 1. 第二份技能 `echuan-project-setup` 的元信息与注册对象与旧那份同形
 *    （`source: 'runtime'`、模型侧与用户侧都开放调用、正文非空）；
 * 2. 聚合注册函数按固定顺序（旧技能在前、新技能在后）注册两份、只返回一个注销器，
 *    注销后注册表清空，重复注销无副作用；
 * 3. 第二份注册失败时回滚第一份，不留残影；
 * 4. 插件启动/卸载只用一个 `echuan.skill()` effect：日志两行「已注册技能」、两行「已注销技能」，
 *    两个技能名各出现一次；注册抛错时只 warn 不抛、不留半份注册（既有行为保留）；
 * 5. `pnpm build` 后 `lib/assets/` 下两份正文都在，且从编译产物加载的正文非空
 *    （未构建时该条跳过，而不是伪造通过）。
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

/** 固定顺序：旧技能在前、新技能在后（与探针清单、README 口径一致）。 */
const EXPECTED_ORDER = ['echuan-task-execution', 'echuan-project-setup']

/**
 * 构造只提供 `skills` 的假上下文；`register` 语义与真实注册表一致（返回注销器）。
 *
 * @param failOn 第几次 `register` 调用抛错（用于验证回滚），缺省不抛。
 */
function createSkillContext(failOn?: number): { ctx: Context; names: string[] } {
  const names: string[] = []
  let calls = 0
  const skills = {
    register(skill: SkillRegistration): () => void {
      calls += 1
      if (failOn !== undefined && calls === failOn) throw new Error('register 拒绝')
      names.push(skill.name)
      return () => {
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
  return { ctx: { skills } as unknown as Context, names }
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

  it('description / whenToUse 非空，description ≤500 字符且不以「收到派单」为前提', () => {
    const reg = createEchuanProjectSetupSkillRegistration()
    expect(reg.description.trim().length).toBeGreaterThan(0)
    expect(reg.whenToUse?.trim().length ?? 0).toBeGreaterThan(0)
    expect(reg.description.length).toBeLessThanOrEqual(500)
    expect(ECHUAN_PROJECT_SETUP_SKILL_DESCRIPTION.length).toBeLessThanOrEqual(500)
    expect(ECHUAN_PROJECT_SETUP_SKILL_WHEN_TO_USE.trim().length).toBeGreaterThan(0)
    // 描述写「何时加载」，不依赖上游派单动作（措辞精修属后续卡，这里只钉这条前提）。
    expect(reg.description).not.toContain('收到派单')
    expect(reg.description).toContain('echuan')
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
    expect(reg.content.length).toBeLessThanOrEqual(12000)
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

  it('注销器重复调用无副作用', () => {
    const { ctx, names } = createSkillContext()
    const dispose = registerEchuanSkills(ctx)

    dispose()
    expect(() => dispose()).not.toThrow()
    expect(names).toEqual([])
  })

  it('第二份注册失败时回滚第一份，不留残影', () => {
    const { ctx, names } = createSkillContext(2)

    expect(() => registerEchuanSkills(ctx)).toThrow('register 拒绝')
    expect(names).toEqual([])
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
    },
  )
})
