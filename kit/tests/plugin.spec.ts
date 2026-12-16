/**
 * 插件入口单测：host 服务、效果生命周期、preset 工具子路径。
 *
 * 结构性证明：
 * - host `apply` 在全局层注册全量 21 个工具（先注册工具、再 provide `echuan` 服务，
 *   同一个同步续体），并注册 2 份技能；不访问 http / llm 等其他服务；
 * - preset 子路径（leader / requester / readonly）注入 `tools` + `echuan`：在 preset
 *   作用域内先 `ctx.tools.restrict({ deny })`（deny = 全量 21 − exclude − 本档名单，只隐藏不在本档的
 *   echuan 工具；allow 会连 preset 自己挂的 bash/fs 等祖先工具一起掩掉），再注册白名单工具，
 *   两者同一个 effect 一并注销；顶层（非 preset 作用域）挂载要报错指向 preset；
 * - 默认配置（poll=false）下零定时器；心跳 / metadata 守卫保持原行为。
 */
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Context } from '@deepseek-ai/cordis'
import { apply, inject, metadataByteLength, name } from '../src/index.js'
import { READ_TOOL_NAMES, REQUESTER_TOOL_NAMES, TOOL_NAMES, WRITE_TOOL_NAMES } from '../src/tool-names.js'
import { FIRST_HEARTBEAT_DELAY_MS } from '../src/worker-shared.js'
import { apply as applyLeader } from '../src/tools/leader.js'
import { apply as applyRequester } from '../src/tools/requester.js'
import { apply as applyReadonly } from '../src/tools/readonly.js'

const here = path.dirname(fileURLToPath(import.meta.url))
const kitRoot = path.resolve(here, '..')

type FakeScope = 'global' | 'preset' | 'agent'

interface FakeToolEntry {
  name: string
}

interface FakeRestriction {
  allow?: readonly string[]
  deny?: readonly string[]
}

interface FakeLayerState {
  tools: FakeToolEntry[]
  restrictions: FakeRestriction[]
}

interface FakeRegistry {
  global: FakeLayerState
  scoped: Map<Exclude<FakeScope, 'global'>, FakeLayerState>
  services: Map<string, unknown>
  provideSnapshots: Array<{ name: string; registrationsAtProvide: number }>
  skillRegistrations: string[]
  /** 某视角能看到的工具名，与真 dsh-tools 的 `view()` 同构（见下）。 */
  visibleNames(scope: FakeScope): string[]
}

/** 视角的 scope 链（最远祖先在前，自己最后；global 不在链里，与真 ScopedLayers.chainLayers 一致）。 */
const FAKE_CHAINS: Record<Exclude<FakeScope, 'global'>, Array<Exclude<FakeScope, 'global'>>> = {
  preset: ['preset'],
  agent: ['preset', 'agent'],
}

function layerState(registry: FakeRegistry, scope: Exclude<FakeScope, 'global'>): FakeLayerState {
  let layer = registry.scoped.get(scope)
  if (layer === undefined) {
    layer = { tools: [], restrictions: [] }
    registry.scoped.set(scope, layer)
  }
  return layer
}

function layerFor(registry: FakeRegistry, scope: FakeScope): FakeLayerState {
  return scope === 'global' ? registry.global : layerState(registry, scope)
}

function restrictionAdmits(filter: FakeRestriction, name: string): boolean {
  return (filter.allow === undefined || filter.allow.includes(name))
    && (filter.deny === undefined || !filter.deny.includes(name))
}

function createFakeRegistry(): FakeRegistry {
  const registry: FakeRegistry = {
    global: { tools: [], restrictions: [] },
    scoped: new Map(),
    services: new Map(),
    provideSnapshots: [],
    skillRegistrations: [],
    /**
     * 忠实于真 dsh-tools `view(scope)`（0.2.2-rc.5 lib/index.js:478-506）：
     * - inherited = global 层 + 链上**除自己那层**之外的祖先层；
     * - 过滤条件是 `chain.every(layer => layer.admits(name))` —— 链上**每一层**（含自己那层的
     *   restriction，也含祖先层的 restriction）都参与，祖先层注册的工具同样被过滤；
     * - 自己那层的注册不过滤（own.tools 在过滤之后并入）。
     * 所以「预设层注册的工具」在 preset 自己视角豁免、在 agent 视角（preset 是祖先）会被
     * preset 层的 restriction 过滤 —— 这正是 allow 掩码会误伤 preset 自身工具的原因。
     */
    visibleNames(scope) {
      if (scope === 'global') return registry.global.tools.map(entry => entry.name)
      const chain = FAKE_CHAINS[scope]
      const inherited = new Map<string, true>()
      for (const entry of registry.global.tools) inherited.set(entry.name, true)
      for (const link of chain) {
        if (link === scope) continue
        for (const entry of layerState(registry, link).tools) inherited.set(entry.name, true)
      }
      const visible = new Set<string>()
      for (const name of inherited.keys()) {
        if (chain.every(link => layerState(registry, link).restrictions.every(filter => restrictionAdmits(filter, name)))) {
          visible.add(name)
        }
      }
      for (const entry of layerState(registry, scope).tools) visible.add(entry.name)
      return [...visible]
    },
  }
  return registry
}

interface FakeContext {
  ctx: Context
  scope: FakeScope
  registry: FakeRegistry
  labels: string[]
  disposeAll(): void
  forbiddenAccess: string[]
  agentAccess: string[]
  /** 本层注册的工具名（global 视角就是宿主层；preset / agent 视角是本层）。 */
  registrations: string[]
  /** 本层登记的 restriction。 */
  restrictions: FakeRestriction[]
  provideSnapshots: Array<{ name: string; registrationsAtProvide: number }>
  skillRegistrations: string[]
  services: Map<string, unknown>
}

/**
 * 按 scope 建假上下文：`global` 模拟宿主 / profile 顶层（restrict 在这里抛
 * `requires a scoped context`），`preset` 模拟 preset 的 plugins 作用域，`agent` 模拟
 * 该 preset 下的 agent 视角。同一 registry 的多个上下文共享层与 service 表。
 */
function createFakeContext(options: { scope?: FakeScope; registry?: FakeRegistry } = {}): FakeContext {
  const scope = options.scope ?? 'global'
  const registry = options.registry ?? createFakeRegistry()
  const ownLayer = layerFor(registry, scope)
  const labels: string[] = []
  const disposers: Array<() => void> = []
  const forbiddenAccess: string[] = []
  const agentAccess: string[] = []

  const base = {
    effect(execute: () => (() => void) | void, label?: string) {
      labels.push(label ?? '')
      const cleanup = execute()
      if (typeof cleanup === 'function') disposers.push(cleanup)
      return { dispose: async () => {} }
    },
    provide(name: string, value: unknown) {
      registry.provideSnapshots.push({ name, registrationsAtProvide: registry.global.tools.length })
      registry.services.set(name, value)
    },
    tools: {
      register(tool: { name: string }) {
        const entry = { name: tool.name }
        ownLayer.tools.push(entry)
        return () => {
          const index = ownLayer.tools.indexOf(entry)
          if (index >= 0) ownLayer.tools.splice(index, 1)
        }
      },
      restrict(filter: FakeRestriction) {
        if (scope === 'global') {
          throw new Error(
            'tools.restrict() requires a scoped context (agent.ctx): a context-global restriction '
              + 'would mask every agent — deny the tool for the intended agent instead',
          )
        }
        if (filter.allow === undefined && filter.deny === undefined) {
          throw new Error('tools.restrict({}) is a no-op: pass `allow` and/or `deny`')
        }
        // 与真 dsh-tools 一致：allow / deny 里每个名字都必须是**已存在的继承工具**
        // （global + 祖先层，不含本层自己的注册）。被 exclude 裁掉的工具不在 global 层，
        // 写进 deny 会被判 unknown —— 这条校验把「deny 与 exclude 对齐」钉在单测里。
        const restrictable = new Set(registry.global.tools.map(entry => entry.name))
        for (const link of FAKE_CHAINS[scope]) {
          if (link === scope) continue
          for (const entry of layerState(registry, link).tools) restrictable.add(entry.name)
        }
        const unknown = [...filter.allow ?? [], ...filter.deny ?? []].filter(name => !restrictable.has(name))
        if (unknown.length > 0) {
          throw new Error(`tools.restrict() names unknown global tool${unknown.length > 1 ? 's' : ''} `
            + `${unknown.map(name => `"${name}"`).join(', ')}; known global tools: ${[...restrictable].sort().join(', ')}`)
        }
        ownLayer.restrictions.push(filter)
        return () => {
          const index = ownLayer.restrictions.indexOf(filter)
          if (index >= 0) ownLayer.restrictions.splice(index, 1)
        }
      },
    },
    skills: {
      register(skill: { name: string }) {
        registry.skillRegistrations.push(skill.name)
        return () => {
          const index = registry.skillRegistrations.indexOf(skill.name)
          if (index >= 0) registry.skillRegistrations.splice(index, 1)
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
      if (typeof key === 'string' && registry.services.has(key)) return registry.services.get(key)
      return Reflect.get(target, key, receiver)
    },
  }) as unknown as Context

  return {
    ctx,
    scope,
    registry,
    labels,
    forbiddenAccess,
    agentAccess,
    get registrations(): string[] {
      return ownLayer.tools.map(entry => entry.name)
    },
    get restrictions(): FakeRestriction[] {
      return ownLayer.restrictions
    },
    get provideSnapshots() {
      return registry.provideSnapshots
    },
    get skillRegistrations(): string[] {
      return registry.skillRegistrations
    },
    get services() {
      return registry.services
    },
    disposeAll() {
      for (const disposer of [...disposers].reverse()) disposer()
    },
  }
}

async function waitForService(fake: FakeContext): Promise<void> {
  await vi.waitFor(() => {
    expect(fake.registry.services.has('echuan')).toBe(true)
  })
}

/** 在给定 context 的作用域层里直接注册一个假工具（模拟 preset 自己挂的插件，如 bash）。 */
function registerScopedTool(fake: FakeContext, toolName: string): () => void {
  const tools = (fake.ctx as unknown as { tools: { register: (tool: { name: string }) => () => void } }).tools
  return tools.register({ name: toolName })
}

/** 建一套 global（宿主）+ preset 假上下文，共享同一 registry。 */
async function hostAndPreset(): Promise<{ host: FakeContext; preset: FakeContext }> {
  const host = createFakeContext({ scope: 'global' })
  apply(host.ctx, undefined)
  await waitForService(host)
  const preset = createFakeContext({ scope: 'preset', registry: host.registry })
  return { host, preset }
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
  it('leader 在 preset 层注册 21 个（11 写 + 10 读），deny 为空不收窄，dispose 后一并注销', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const { host, preset } = await hostAndPreset()
    applyLeader(preset.ctx)

    expect(preset.registrations).toEqual([...TOOL_NAMES])
    // leader 即全量：deny 为空；仍调用一次 restrict，顶层误挂时也能拿到同一份「挂进 preset」报错
    expect(preset.restrictions).toEqual([{ deny: [] }])
    expect(host.registry.visibleNames('agent')).toEqual([...TOOL_NAMES])

    preset.disposeAll()
    expect(preset.registrations).toEqual([])
    expect(preset.restrictions).toEqual([])
    expect(host.registry.visibleNames('agent')).toEqual([...TOOL_NAMES])
  })

  it('requester 注册 17 个、deny 恰为其余 4 个：agent 视角看不到 claim/renew/product_create/product_update', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const { host, preset } = await hostAndPreset()
    applyRequester(preset.ctx)

    expect(preset.registrations).toHaveLength(17)
    expect([...preset.registrations].sort()).toEqual([...REQUESTER_TOOL_NAMES].sort())
    const deny = preset.restrictions[0]?.deny ?? []
    expect([...deny].sort()).toEqual([
      'echuan_product_create',
      'echuan_product_update',
      'echuan_task_claim',
      'echuan_task_renew',
    ])

    const visible = host.registry.visibleNames('agent')
    expect(visible.filter(name => name.startsWith('echuan_'))).toHaveLength(17)
    for (const name of ['echuan_task_claim', 'echuan_task_renew', 'echuan_product_create', 'echuan_product_update']) {
      expect(visible).not.toContain(name)
    }
    expect(visible).toContain('echuan_worker_info')
  })

  it('readonly 注册 10 个、deny 为其余 11 个写工具；agent 视角里 preset 自己挂的非 echuan 工具（bash）仍在', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const { host, preset } = await hostAndPreset()
    // 模拟 preset 自己挂的插件（bash 工具）注册在 preset 层（与宿主全局层不同层）
    const removeBash = registerScopedTool(preset, 'bash')
    expect(preset.registrations).toEqual(['bash'])

    applyReadonly(preset.ctx)

    expect(preset.registrations).toContain('bash')
    expect(preset.registrations.filter(name => name !== 'bash')).toEqual([...READ_TOOL_NAMES])
    const deny = preset.restrictions[0]?.deny ?? []
    expect(deny).toHaveLength(11)
    expect([...deny].sort()).toEqual([...WRITE_TOOL_NAMES].sort())
    for (const name of READ_TOOL_NAMES) expect(deny).not.toContain(name)

    // 关键断言（评审复现的 allow 掩码问题）：agent 的父 scope 就是 preset 层，
    // preset 自己挂的工具是「祖先层工具」——allow 会把它一起掩掉，deny 不会。
    const visible = host.registry.visibleNames('agent')
    expect(visible).toContain('bash')
    const visibleEchuan = visible.filter(name => name.startsWith('echuan_'))
    expect(visibleEchuan).toHaveLength(10)
    expect([...visibleEchuan].sort()).toEqual([...READ_TOOL_NAMES].sort())
    const readNames = new Set<string>(READ_TOOL_NAMES)
    for (const name of TOOL_NAMES) {
      if (readNames.has(name)) expect(visible).toContain(name)
      else expect(visible).not.toContain(name)
    }

    // dispose：档位的 restriction 与注册一并撤销 → 宿主 21 个 echuan 回到 agent 视角；bash 是 preset 层的独立注册，不受影响
    preset.disposeAll()
    const after = host.registry.visibleNames('agent')
    expect(preset.restrictions).toEqual([])
    expect(after).toContain('bash')
    expect(after.filter(name => name.startsWith('echuan_'))).toHaveLength(21)
    removeBash()
  })

  it('host exclude 会传递到子路径：leader 注册 18 个，agent 视角 18 个', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const host = createFakeContext({ scope: 'global' })
    // 新增的 `echuan_stage_list` 也走同一套 `exclude`：裁掉后 leader 是 21 - 3 = 18。
    apply(host.ctx, {
      exclude: ['echuan_project_create', 'echuan_task_create', 'echuan_stage_list'],
    })
    await waitForService(host)
    expect(host.registrations).toHaveLength(18)
    const preset = createFakeContext({ scope: 'preset', registry: host.registry })

    applyLeader(preset.ctx)
    expect(preset.registrations).toHaveLength(18)
    expect(preset.registrations).not.toContain('echuan_project_create')
    expect(preset.registrations).not.toContain('echuan_task_create')
    expect(preset.registrations).not.toContain('echuan_stage_list')
    // leader 是全量：被 exclude 裁掉的本来就不在全局层，deny 为空即可
    expect(preset.restrictions).toEqual([{ deny: [] }])
    const visible = host.registry.visibleNames('agent')
    expect(visible.filter(name => name.startsWith('echuan_'))).toHaveLength(18)
  })

  it('host exclude 与档位叠加：被 exclude 裁掉的名字不进 deny（否则 restrict 判 unknown），readonly 视角只剩 9 个', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const host = createFakeContext({ scope: 'global' })
    apply(host.ctx, {
      exclude: ['echuan_project_create', 'echuan_task_create', 'echuan_stage_list'],
    })
    await waitForService(host)
    const preset = createFakeContext({ scope: 'preset', registry: host.registry })

    applyReadonly(preset.ctx)
    const deny = preset.restrictions[0]?.deny ?? []
    // 11 个写工具 − 被排除的 2 个写工具 = 9；被排除的 3 个名字一个都不在 deny 里
    expect(deny).toHaveLength(9)
    for (const name of ['echuan_project_create', 'echuan_task_create', 'echuan_stage_list']) {
      expect(deny).not.toContain(name)
    }
    const scoped = [...preset.registrations]
    expect(scoped).toHaveLength(9)
    expect(scoped).not.toContain('echuan_stage_list')
    expect([...scoped].sort()).toEqual([...READ_TOOL_NAMES].filter(name => name !== 'echuan_stage_list').sort())

    const visible = host.registry.visibleNames('agent')
    expect(visible.filter(name => name.startsWith('echuan_'))).toHaveLength(9)
    expect(visible).not.toContain('echuan_stage_list')
  })

  it('exclude 写满 21 个：宿主注册 0 个、档位注册 0 个、agent 视角 0 个 echuan，技能仍在', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const host = createFakeContext({ scope: 'global' })
    apply(host.ctx, { exclude: [...TOOL_NAMES] })
    await waitForService(host)
    expect(host.registrations).toEqual([])
    expect(host.skillRegistrations).toEqual(['echuan-task-execution', 'echuan-project-setup'])
    const preset = createFakeContext({ scope: 'preset', registry: host.registry })

    applyReadonly(preset.ctx)
    expect(preset.registrations).toEqual([])
    expect(preset.restrictions).toEqual([{ deny: [] }])
    expect(host.registry.visibleNames('agent').filter(name => name.startsWith('echuan_'))).toEqual([])
  })

  it('顶层（profile 级、非 preset 作用域）挂 tools/readonly：抛可执行报错，文案指向把 tools/* 挂进 preset', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    // 顶层 = global scope：restrict 在这里抛 requires a scoped context
    const fake = createFakeContext()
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

  it('顶层挂 tools/leader（deny 为空）同样报错指向 preset，而不是撞同名', async () => {
    vi.spyOn(console, 'log').mockImplementation(() => {})
    const fake = createFakeContext()
    apply(fake.ctx, undefined)
    await waitForService(fake)

    expect(() => applyLeader(fake.ctx)).toThrow(/挂进 preset/)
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
    // 这份没有注册任何工具（仍是宿主的 21 个）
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