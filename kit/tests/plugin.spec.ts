/**
 * 插件入口单测：host 服务、效果生命周期、preset 工具子路径。
 *
 * 结构性证明：
 * - host `apply` 在全局层注册全量 21 个工具（先注册工具、再 provide `echuan` 服务，
 *   同一个同步续体），并注册 2 份技能；不访问 http / llm 等其他服务；
 * - preset 子路径（leader / requester / readonly）注入 `tools` + `echuan`：在 preset
 *   作用域内先 `ctx.tools.restrict({ allow })`（allow = 档位名单 ∩ 未排除），再注册白名单工具，
 *   两者同一个 effect 一并注销；顶层（非 preset 作用域）挂载要报错指向 preset；
 * - 默认配置（poll=false）下零定时器；心跳 / metadata 守卫保持原行为。
 */
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Context } from '@deepseek-ai/cordis'
import { apply, inject, metadataByteLength, name } from '../src/index.js'
import { READ_TOOL_NAMES, REQUESTER_TOOL_NAMES, TOOL_NAMES } from '../src/tool-names.js'
import { FIRST_HEARTBEAT_DELAY_MS } from '../src/worker-shared.js'
import { apply as applyLeader } from '../src/tools/leader.js'
import { apply as applyRequester } from '../src/tools/requester.js'
import { apply as applyReadonly } from '../src/tools/readonly.js'

const here = path.dirname(fileURLToPath(import.meta.url))
const kitRoot = path.resolve(here, '..')

interface FakeContext {
  ctx: Context
  labels: string[]
  disposeAll(): void
  forbiddenAccess: string[]
  agentAccess: string[]
  registrations: string[]
  restrictions: FakeRestriction[]
  provideSnapshots: Array<{ name: string; registrationsAtProvide: number }>
  skillRegistrations: string[]
  services: Map<string, unknown>
}

interface FakeRestriction {
  allow?: readonly string[]
  deny?: readonly string[]
}

/**
 * `scoped: false` 模拟「挂在 profile 顶层」的上下文：真实 dsh-tools 的
 * `restrict()` 在这种上下文中抛 `requires a scoped context`。默认按 preset 作用域建。
 */
function createFakeContext(options: { scoped?: boolean } = {}): FakeContext {
  const scoped = options.scoped ?? true
  const labels: string[] = []
  const disposers: Array<() => void> = []
  const forbiddenAccess: string[] = []
  const agentAccess: string[] = []
  // 每条注册记录独立对象：宿主与 preset 作用域会注册同名工具（同名以档位为准），
  // 注销时按记录对象精确删除，不能用 name 的 indexOf 误删宿主那条。
  const toolEntries: Array<{ name: string }> = []
  const restrictions: FakeRestriction[] = []
  const provideSnapshots: Array<{ name: string; registrationsAtProvide: number }> = []
  const skillRegistrations: string[] = []
  const services = new Map<string, unknown>()

  const base = {
    effect(execute: () => (() => void) | void, label?: string) {
      labels.push(label ?? '')
      const cleanup = execute()
      if (typeof cleanup === 'function') disposers.push(cleanup)
      return { dispose: async () => {} }
    },
    provide(name: string, value: unknown) {
      provideSnapshots.push({ name, registrationsAtProvide: toolEntries.length })
      services.set(name, value)
    },
    tools: {
      register(tool: { name: string }) {
        const entry = { name: tool.name }
        toolEntries.push(entry)
        return () => {
          const index = toolEntries.indexOf(entry)
          if (index >= 0) toolEntries.splice(index, 1)
        }
      },
      restrict(filter: FakeRestriction) {
        if (!scoped) {
          throw new Error(
            'tools.restrict() requires a scoped context (agent.ctx): a context-global restriction '
              + 'would mask every agent — deny the tool for the intended agent instead',
          )
        }
        if (filter.allow === undefined && filter.deny === undefined) {
          throw new Error('tools.restrict({}) is a no-op: pass `allow` and/or `deny`')
        }
        // 与真实 dsh-tools 一致：allow 里的每个名字都必须是**已存在的全局工具**。
        // fake 把 register 到的时间点视作全局层，所以 restrict 必须发生在档位注册之前、
        // 且 allow 不能含被 exclude 裁掉（不在全局层）的名字。
        const known = new Set(toolEntries.map(entry => entry.name))
        const unknown = (filter.allow ?? []).filter(name => !known.has(name))
        if (unknown.length > 0) {
          throw new Error(`tools.restrict() names unknown inherited tool${unknown.length > 1 ? 's' : ''} `
            + `${unknown.map(name => `"${name}"`).join(', ')}; known inherited tools: ${[...known].sort().join(', ')}`)
        }
        restrictions.push(filter)
        return () => {
          const index = restrictions.indexOf(filter)
          if (index >= 0) restrictions.splice(index, 1)
        }
      },
    },
    skills: {
      register(skill: { name: string }) {
        skillRegistrations.push(skill.name)
        return () => {
          const index = skillRegistrations.indexOf(skill.name)
          if (index >= 0) skillRegistrations.splice(index, 1)
        }
      },
    },
    agents: {
      roots: () => {
        agentAccess.push('agents')
        return []
      },
      get: () => undefined,
    },
    logger: {
      info: () => {},
      warn: () => {},
      debug: () => {},
      error: () => {},
    },
  }

  const FORBIDDEN_SERVICES = new Set(['llm', 'models', 'sessions', 'http', 'server'])
  const ctx = new Proxy(base, {
    get(target, key, receiver) {
      if (typeof key === 'string' && FORBIDDEN_SERVICES.has(key)) {
        forbiddenAccess.push(key)
        throw new Error(`本插件不应访问 ctx.${key}`)
      }
      if (key === 'agents') agentAccess.push('agents')
      if (typeof key === 'string' && services.has(key)) return services.get(key)
      return Reflect.get(target, key, receiver)
    },
  }) as unknown as Context

  return {
    ctx,
    labels,
    forbiddenAccess,
    agentAccess,
    get registrations(): string[] {
      return toolEntries.map(entry => entry.name)
    },
    restrictions,
    provideSnapshots,
    skillRegistrations,
    services,
    disposeAll() {
      for (const disposer of [...disposers].reverse()) disposer()
    },
  }
}

async function waitForService(fake: FakeContext): Promise<void> {
  await vi.waitFor(() => {
    expect(fake.services.has('echuan')).toBe(true)
  })
}

function logLines(spy: { mock: { calls: unknown[][] } }): string[] {
  return spy.mock.calls.map(call => String(call[0]))
}

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('插件标识', () => {
  it('id 为 echuan，host 依赖 skills/agents/tools', () => {
    expect(name).toBe('echuan')
    expect(inject).toEqual(['skills', 'agents', 'tools'])
  })

  it('patch 行与入口声明一致（id / name / inject）', () => {
    const patch = readFileSync(path.join(kitRoot, 'cordis.patch.yml'), 'utf8')
    expect(patch).toContain('- insert:')
    expect(patch).toContain('id: echuan')
    expect(patch).toContain("name: '@casper-mars/dsh-echuan'")
    expect(patch).toContain("inject: ['skills', 'agents', 'tools']")
  })

  it('package.json 声明 dsh.bundle.patch 且指向存在的 patch 文件', () => {
    const pkg = JSON.parse(readFileSync(path.join(kitRoot, 'package.json'), 'utf8')) as {
      name: string
      type: string
      main: string
      dsh: { bundle: { patch: string } }
    }
    expect(pkg.type).toBe('module')
    expect(pkg.dsh.bundle.patch).toBe('./cordis.patch.yml')
    expect(() => readFileSync(path.join(kitRoot, pkg.dsh.bundle.patch), 'utf8')).not.toThrow()
  })
})

describe('apply：host 加载与生命周期', () => {
  it('打印加载日志并含关键字段', async () => {
    const spy = vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    apply(fake.ctx, undefined)

    const lines = logLines(spy)
    const loaded = lines.find(line => line.startsWith('[dsh-echuan]'))
    expect(loaded).toBeDefined()
    expect(loaded).toContain('name=echuan')
    expect(loaded).toContain('inject=[skills, agents, tools]')
    expect(loaded).toContain('baseUrl=http://127.0.0.1:8720')
    expect(loaded).toContain('actor=agent:echuan')
    expect(loaded).toContain('poll=false')

    await waitForService(fake)
  })

  it('注册 service + skill + runtime 三个 effect，host 在全局层注册 21 个工具', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    apply(fake.ctx, undefined)

    expect(fake.labels).toEqual(['echuan.service()', 'echuan.skill()', 'echuan.runtime()'])
    expect(fake.forbiddenAccess).toEqual([])
    expect(fake.agentAccess).toEqual([])

    await waitForService(fake)
    expect(fake.registrations).toEqual([...TOOL_NAMES])
    expect(fake.registrations).toHaveLength(21)
    const lines = logLines(vi.mocked(console.log))
    expect(lines.some(line => line.includes('host 服务就绪'))).toBe(true)
    expect(lines.some(line => line.includes('已注册 21 个工具'))).toBe(true)

    fake.disposeAll()
    expect(fake.registrations).toEqual([])
  })

  it('同一个同步续体里先注册 21 个工具、再 provide echuan 服务（preset 的 restrict 才不会判 unknown）', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    apply(fake.ctx, undefined)
    await waitForService(fake)

    const provided = fake.provideSnapshots.filter(item => item.name === 'echuan')
    expect(provided).toHaveLength(1)
    expect(provided[0]?.registrationsAtProvide).toBe(21)
    expect(fake.registrations).toEqual([...TOOL_NAMES])
  })

  it('同步并列注册两份技能，dispose 后两份一起注销', async () => {
    const spy = vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    apply(fake.ctx, undefined)
    await waitForService(fake)

    expect(fake.skillRegistrations).toEqual(['echuan-task-execution', 'echuan-project-setup'])
    expect(logLines(spy).some(line => line.includes('已注册技能 echuan-task-execution'))).toBe(true)

    fake.disposeAll()
    expect(fake.skillRegistrations).toEqual([])
    expect(logLines(spy).some(line => line.includes('已注销技能 echuan-task-execution'))).toBe(true)
  })

  it('默认配置（poll=false）下零定时器', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const setIntervalSpy = vi.spyOn(globalThis, 'setInterval')
    const fake = createFakeContext()
    apply(fake.ctx, undefined)
    expect(setIntervalSpy).not.toHaveBeenCalled()
    await waitForService(fake)
  })

  it('poll=true 时启动心跳循环（首轮延迟 5s），disposer 清除定时器且重复清理无副作用', async () => {
    const fetchSpy = vi.fn(async () => { throw new Error('offline') })
    vi.stubGlobal('fetch', fetchSpy)
    const spy = vi.spyOn(console, 'log').mockImplementation(() => {})
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    const setSpy = vi.spyOn(globalThis, 'setTimeout')
    const clearSpy = vi.spyOn(globalThis, 'clearTimeout')
    const fake = createFakeContext()
    const firstBeatHandle = (): unknown => setSpy.mock.calls
      .map((call, index) => ({ ms: call[1], value: setSpy.mock.results[index]?.value }))
      .find(entry => entry.ms === FIRST_HEARTBEAT_DELAY_MS)?.value

    apply(fake.ctx, { worker: { poll: { enable: true }, presetByKind: { dev: 'dev-leader' } } })
    await waitForService(fake)
    await vi.waitFor(() => { expect(firstBeatHandle()).toBeDefined() })
    expect(fetchSpy).not.toHaveBeenCalled()
    expect(fake.agentAccess).toEqual([])

    const handle = firstBeatHandle()
    fake.disposeAll()
    expect(clearSpy.mock.calls.some(([cleared]) => cleared === handle)).toBe(true)
    const afterDispose = spy.mock.calls.length
    expect(logLines(spy).some(line => line.includes('心跳已停止'))).toBe(true)
    fake.disposeAll()
    expect(spy.mock.calls.length).toBe(afterDispose)
  })
})

describe('exclude 校验', () => {
  it('未知工具名同步抛 TypeError，不留 effect', () => {
    const fake = createFakeContext()
    expect(() => apply(fake.ctx, { exclude: ['echuan_work_claim'] })).toThrow(TypeError)
    expect(() => apply(fake.ctx, { exclude: ['echuan_task_createt'] }))
      .toThrow(/echuan_task_createt/)
    expect(fake.labels).toEqual([])
  })

  it('空白项同步抛 TypeError', () => {
    const fake = createFakeContext()
    expect(() => apply(fake.ctx, { exclude: ['  '] })).toThrow(/exclude 不能包含空白工具名/)
  })
})

describe('preset 档位子路径（preset 作用域内收窄）', () => {
  it('leader 注册 21 个（11 写 + 10 读）并 restrict 收窄到同一名单，dispose 后两者一并注销', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    apply(fake.ctx, undefined)
    await waitForService(fake)
    const hostCount = fake.registrations.length

    applyLeader(fake.ctx)
    expect(fake.registrations.slice(hostCount)).toEqual([...TOOL_NAMES])
    expect(fake.restrictions).toEqual([{ allow: [...TOOL_NAMES] }])
    fake.disposeAll()
    expect(fake.registrations).toEqual([])
    expect(fake.restrictions).toEqual([])
  })

  it('requester 注册 17 个并 restrict allow=17 个：10 读 + 7 写，不含 claim/renew/product_create/product_update', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    apply(fake.ctx, undefined)
    await waitForService(fake)
    const hostCount = fake.registrations.length

    applyRequester(fake.ctx)
    const scoped = fake.registrations.slice(hostCount)
    expect(scoped).toHaveLength(17)
    expect([...scoped].sort()).toEqual([...REQUESTER_TOOL_NAMES].sort())
    expect(fake.restrictions).toHaveLength(1)
    expect([...(fake.restrictions[0]?.allow ?? [])].sort()).toEqual([...REQUESTER_TOOL_NAMES].sort())
    for (const name of [
      'echuan_task_claim',
      'echuan_task_renew',
      'echuan_product_create',
      'echuan_product_update',
    ]) {
      expect(scoped).not.toContain(name)
      expect(fake.restrictions[0]?.allow ?? []).not.toContain(name)
    }
  })

  it('readonly 只注册 10 个读工具、restrict allow=10 个（其余 11 个宿主工具在该 preset 隐藏）', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    apply(fake.ctx, undefined)
    await waitForService(fake)
    const hostCount = fake.registrations.length

    applyReadonly(fake.ctx)
    const scoped = fake.registrations.slice(hostCount)
    expect(scoped).toHaveLength(10)
    expect(scoped).toEqual([...READ_TOOL_NAMES])
    expect(scoped).toContain('echuan_stage_list')
    expect(scoped).toContain('echuan_project_stage_list')
    expect(scoped).not.toContain('echuan_task_report')
    // 只遮蔽不 restrict 时，挂 readonly 的 preset 会看到 10 + 11 = 21 个：allow 必须只要这 10 个。
    expect(fake.restrictions).toEqual([{ allow: [...READ_TOOL_NAMES] }])
    expect(fake.restrictions[0]?.allow).toHaveLength(10)
  })

  it('host exclude 会传递到子路径：注册与 restrict 的 allow 都去掉被排除的名字', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    // 新增的 `echuan_stage_list` 也走同一套 `exclude`：裁掉后 leader 是 21 - 3 = 18。
    apply(fake.ctx, {
      exclude: ['echuan_project_create', 'echuan_task_create', 'echuan_stage_list'],
    })
    await waitForService(fake)
    expect(fake.registrations).toHaveLength(18)
    const hostCount = fake.registrations.length

    applyLeader(fake.ctx)
    const scoped = fake.registrations.slice(hostCount)
    expect(scoped).toHaveLength(18)
    expect(scoped).not.toContain('echuan_project_create')
    expect(scoped).not.toContain('echuan_task_create')
    expect(scoped).not.toContain('echuan_stage_list')
    // 被 exclude 裁掉的工具不在全局层：写进 allow 会被 restrict 判 unknown。
    expect(fake.restrictions).toHaveLength(1)
    const allow = fake.restrictions[0]?.allow ?? []
    expect(allow).toHaveLength(18)
    expect(allow).not.toContain('echuan_project_create')
    expect(allow).not.toContain('echuan_task_create')
    expect(allow).not.toContain('echuan_stage_list')
  })

  it('exclude 写满 21 个：宿主注册 0 个工具，挂 leader 的 preset restrict allow=[]（0 个工具），技能仍在', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    apply(fake.ctx, { exclude: [...TOOL_NAMES] })
    await waitForService(fake)
    expect(fake.registrations).toEqual([])
    expect(fake.skillRegistrations).toEqual(['echuan-task-execution', 'echuan-project-setup'])

    applyLeader(fake.ctx)
    expect(fake.registrations).toEqual([])
    expect(fake.restrictions).toEqual([{ allow: [] }])
  })

  it('顶层（profile 级、非 preset 作用域）挂 tools/readonly：抛可执行报错，文案指向把 tools/* 挂进 preset', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext({ scoped: false })
    apply(fake.ctx, undefined)
    await waitForService(fake)

    let thrown: unknown
    try {
      applyReadonly(fake.ctx)
    } catch (err) {
      thrown = err
    }
    expect(thrown).toBeInstanceOf(Error)
    const message = thrown instanceof Error ? thrown.message : ''
    expect(message).toContain('tools/readonly')
    expect(message).toContain('挂进 preset')
    expect(message).toContain('profile 顶层')
    // 不许静默退化成 21 个工具：顶层这份不注册任何工具、不留 restriction。
    expect(fake.registrations).toHaveLength(21)
    expect(fake.restrictions).toEqual([])
  })

  it('dsh-tools 不支持 restrict() 时抛可执行报错（不静默退化成 21 个）', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    apply(fake.ctx, undefined)
    await waitForService(fake)
    const restrictCapable = (fake.ctx as unknown as { tools: { restrict?: unknown } }).tools
    const original = restrictCapable.restrict
    restrictCapable.restrict = undefined

    expect(() => applyReadonly(fake.ctx)).toThrow(/tools\.restrict\(\)/)
    restrictCapable.restrict = original
    // 顶层这份没有注册任何 scope 层工具（仍是宿主的 21 个）
    expect(fake.registrations).toHaveLength(21)
  })
})

describe('apply：R-02 metadata 超限不启动心跳循环', () => {
  it('poll=true 但 metadata 超 8KiB：零请求、零定时器，warn 含实际字节数与上限', async () => {
    const fetchSpy = vi.fn(async () => { throw new Error('超限时不应发心跳') })
    vi.stubGlobal('fetch', fetchSpy)
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const setSpy = vi.spyOn(globalThis, 'setTimeout')
    const fake = createFakeContext()
    const metadata = { blob: 'x'.repeat(9_000) }
    const bytes = metadataByteLength(metadata)

    apply(fake.ctx, { worker: { poll: { enable: true }, presetByKind: { dev: 'dev-leader' }, metadata } })
    await waitForService(fake)
    await new Promise<void>(resolve => { setTimeout(resolve, 20) })

    expect(fetchSpy).not.toHaveBeenCalled()
    expect(setSpy.mock.calls.some(([, ms]) => ms === 15_000)).toBe(false)
    expect(fake.agentAccess).toEqual([])
    const warns = warnSpy.mock.calls.map(call => String(call[0]))
    const limitWarn = warns.find(line => line.includes('不启动心跳循环'))
    expect(limitWarn).toBeDefined()
    expect(limitWarn).toContain(`${bytes}B`)
    expect(limitWarn).toContain('8192B')
    fake.disposeAll()
  })
})
