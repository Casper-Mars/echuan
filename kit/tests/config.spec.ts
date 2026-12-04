/**
 * 配置归一化单测（验收项 4：不写任何配置时 6 项均取默认值）。
 */
import { describe, expect, it } from 'vitest'
import {
  DEFAULT_ACTOR,
  DEFAULT_BASE_URL,
  DEFAULT_CONFIG,
  DEFAULT_PRESET_BY_KIND,
  DEFAULT_REQUEST_TIMEOUT_MS,
  metadataByteLength,
  resolveConfig,
} from '../src/config.js'

describe('resolveConfig：默认值', () => {
  it('无配置时 6 项全部取默认值', () => {
    const resolved = resolveConfig()
    expect(resolved).toEqual(DEFAULT_CONFIG)
    expect(resolved.baseUrl).toBe('http://127.0.0.1:8720')
    expect(resolved.actor).toBe('agent:echuan')
    expect(resolved.requestTimeoutMs).toBe(35_000)
    // 默认不排除任何工具（全量 25 个）。
    expect(resolved.exclude).toEqual([])
    // 嵌套：worker.poll.enable / worker.name / worker.metadata
    expect(resolved.worker.poll.enable).toBe(false)
    // 未配置名称 = 未命名：空串（心跳仍上报 worker_name: ''）
    expect(resolved.worker.name).toBe('')
    expect(resolved.worker.metadata).toEqual({})
  })

  it('空对象与 null 等价于无配置', () => {
    expect(resolveConfig({})).toEqual(DEFAULT_CONFIG)
    expect(resolveConfig(null)).toEqual(DEFAULT_CONFIG)
  })

  it('默认值常量与 Schema 保持一致', () => {
    expect(DEFAULT_CONFIG.baseUrl).toBe(DEFAULT_BASE_URL)
    expect(DEFAULT_CONFIG.actor).toBe(DEFAULT_ACTOR)
    expect(DEFAULT_CONFIG.requestTimeoutMs).toBe(DEFAULT_REQUEST_TIMEOUT_MS)
    expect(DEFAULT_CONFIG.exclude).toEqual([])
    expect(DEFAULT_CONFIG.worker.name).toBe('')
  })
})

describe('resolveConfig：exclude 归一化', () => {
  it('null / 空数组 / 不配置三者等价', () => {
    expect(resolveConfig({ exclude: null }).exclude).toEqual([])
    expect(resolveConfig({ exclude: [] }).exclude).toEqual([])
    expect(resolveConfig({}).exclude).toEqual([])
    expect(resolveConfig({ exclude: [] })).toEqual(DEFAULT_CONFIG)
  })

  it('每项 trim，重复项去重且保留首次出现顺序', () => {
    expect(resolveConfig({
      exclude: ['  echuan_plan_submit ', 'echuan_work_claim', 'echuan_plan_submit'],
    }).exclude).toEqual(['echuan_plan_submit', 'echuan_work_claim'])
  })

  it('空白项抛 TypeError，不静默丢弃', () => {
    expect(() => resolveConfig({ exclude: ['echuan_work_claim', '  '] }))
      .toThrow(TypeError)
    expect(() => resolveConfig({ exclude: ['echuan_work_claim', '  '] }))
      .toThrow(/exclude 不能包含空白工具名/)
  })

  it('非法类型按 Schema 语义抛错', () => {
    // @ts-expect-error 故意传错类型：exclude 必须是字符串数组
    expect(() => resolveConfig({ exclude: 'echuan_work_claim' })).toThrow(TypeError)
    // @ts-expect-error 元素必须是字符串
    expect(() => resolveConfig({ exclude: [1] })).toThrow(TypeError)
  })

  it('不改变其他字段的默认值', () => {
    const resolved = resolveConfig({ exclude: ['echuan_project_create'] })
    expect(resolved.baseUrl).toBe(DEFAULT_BASE_URL)
    expect(resolved.actor).toBe(DEFAULT_ACTOR)
    expect(resolved.requestTimeoutMs).toBe(DEFAULT_REQUEST_TIMEOUT_MS)
    expect(resolved.worker.poll.enable).toBe(false)
    expect(resolved.worker.metadata).toEqual({})
  })
})

describe('resolveConfig：覆盖与归一化', () => {
  it('嵌套覆盖 worker.poll.enable 与 worker.metadata', () => {
    const metadata = { host: 'mac-01', tags: ['a', 'b'], nested: { ok: true }, n: 3 }
    const resolved = resolveConfig({
      baseUrl: 'https://echuan.example.com',
      actor: 'agent:echuan:worker-7',
      requestTimeoutMs: 5_000,
      worker: { poll: { enable: true }, metadata },
    })

    expect(resolved.baseUrl).toBe('https://echuan.example.com')
    expect(resolved.actor).toBe('agent:echuan:worker-7')
    expect(resolved.requestTimeoutMs).toBe(5_000)
    expect(resolved.worker.poll.enable).toBe(true)
    // metadata 原样保留：不改键、不改值形态
    expect(resolved.worker.metadata).toEqual(metadata)
  })

  it('只覆盖 metadata 时其余字段回落默认值', () => {
    const resolved = resolveConfig({ worker: { metadata: { region: 'cn' } } })
    expect(resolved.worker.metadata).toEqual({ region: 'cn' })
    expect(resolved.baseUrl).toBe(DEFAULT_BASE_URL)
    expect(resolved.actor).toBe(DEFAULT_ACTOR)
    expect(resolved.requestTimeoutMs).toBe(DEFAULT_REQUEST_TIMEOUT_MS)
    expect(resolved.worker.poll.enable).toBe(false)
  })

  it('baseUrl 去掉结尾斜杠，空白回落默认值', () => {
    expect(resolveConfig({ baseUrl: 'http://127.0.0.1:8720/' }).baseUrl).toBe('http://127.0.0.1:8720')
    expect(resolveConfig({ baseUrl: 'http://host:8720///' }).baseUrl).toBe('http://host:8720')
    expect(resolveConfig({ baseUrl: '   ' }).baseUrl).toBe(DEFAULT_BASE_URL)
  })

  it('S-02：actor 做 trim；trim 后为空回落默认值', () => {
    expect(resolveConfig({ actor: '  agent:echuan:worker-7  ' }).actor).toBe('agent:echuan:worker-7')
    expect(resolveConfig({ actor: '   ' }).actor).toBe(DEFAULT_ACTOR)
    expect(resolveConfig({ actor: '' }).actor).toBe(DEFAULT_ACTOR)
  })

  it('S-03：baseUrl 做 URL 形态校验，非法时抛可读错误', () => {
    expect(() => resolveConfig({ baseUrl: 'not a url' })).toThrow(/baseUrl 不是合法的 URL/)
    expect(() => resolveConfig({ baseUrl: 'http://' })).toThrow(/baseUrl 不是合法的 URL/)
    expect(() => resolveConfig({ baseUrl: 'ftp://host:21' })).toThrow(/只支持 http\/https/)
    expect(() => resolveConfig({ baseUrl: 'http://user:pw@host:8720' })).toThrow(/不能包含账号或密码/)
    expect(() => resolveConfig({ baseUrl: 'http://host:8720/?a=1' })).toThrow(/不能带查询串或片段/)
    expect(() => resolveConfig({ baseUrl: 'http://host:8720/#x' })).toThrow(/不能带查询串或片段/)

    expect(resolveConfig({ baseUrl: 'https://echuan.example.com/prefix/' }).baseUrl)
      .toBe('https://echuan.example.com/prefix')
  })

  it('非法类型按 Schema 语义抛错，不静默兜底', () => {
    // @ts-expect-error 故意传错类型：运行期应被 Schema 拒绝
    expect(() => resolveConfig({ requestTimeoutMs: 'abc' })).toThrow(TypeError)
  })
})

describe('resolveConfig：未知键', () => {
  it('worker 下的未知键不进入归一化结果', () => {
    const legacy = {
      worker: { legacyOption: '/Users/you/project/opc' },
    } as unknown as Parameters<typeof resolveConfig>[0]

    const resolved = resolveConfig(legacy)
    expect('legacyOption' in resolved.worker).toBe(false)
    expect(resolved.worker).toEqual(DEFAULT_CONFIG.worker)
    expect(resolved).toEqual(DEFAULT_CONFIG)
  })
})

describe('metadataByteLength', () => {
  it('按 UTF-8 计字节；空对象为 2 字节', () => {
    expect(metadataByteLength({})).toBe(2)
    expect(metadataByteLength({ a: 1 })).toBe(Buffer.byteLength('{"a":1}', 'utf8'))
    expect(metadataByteLength({ k: '驿传' })).toBe(Buffer.byteLength('{"k":"驿传"}', 'utf8'))
  })

  it('S-04：循环引用抛可读错误，不再静默返回 0', () => {
    const cyclic: Record<string, unknown> = {}
    cyclic.self = cyclic
    expect(() => metadataByteLength(cyclic)).toThrow(/无法序列化为 JSON/)
    expect(() => metadataByteLength(cyclic)).toThrow(/循环引用/)
  })

  it('S-04：BigInt 同样抛可读错误', () => {
    expect(() => metadataByteLength({ n: 1n })).toThrow(/无法序列化为 JSON/)
  })
})

describe('worker.kinds：映射键的派生值（不是配置项）', () => {
  it('缺省时等于 presetByKind 的键', () => {
    expect(resolveConfig({}).worker.kinds).toEqual(Object.keys(DEFAULT_PRESET_BY_KIND))
  })

  it('只配 presetByKind 就同时决定 kinds', () => {
    const resolved = resolveConfig({
      worker: { presetByKind: { ' design ': 'cto', dev: 'dev-leader' } },
    })
    expect(resolved.worker.kinds).toEqual(['design', 'dev'])
  })

  it('DEFAULT_CONFIG 里 kinds 取默认映射的键', () => {
    expect(DEFAULT_CONFIG.worker.kinds).toEqual(Object.keys(DEFAULT_PRESET_BY_KIND))
  })
})

describe('worker.presetByKind：角色路由在 worker 侧', () => {
  it('默认 V3 角色表（业务四个 + 平台类型两个）', () => {
    expect(resolveConfig({}).worker.presetByKind).toEqual({
      requirement: 'pm',
      design: 'cto',
      breakdown: 'cto',
      dev: 'dev-leader',
      orchestrate: 'orchestrator',
      settle: 'orchestrator',
    })
  })

  it('0.9.0：默认就声明两个平台类型的 kinds（编排 agent 是部署前提，缺了阶段会卡住）', () => {
    const resolved = resolveConfig({})
    expect(resolved.worker.kinds).toContain('orchestrate')
    expect(resolved.worker.kinds).toContain('settle')
    // kinds 是 presetByKind 的派生值：两条平台映射把 kinds 从 4 个扩到 6 个。
    expect(resolved.worker.kinds).toHaveLength(6)
    expect(resolved.worker.presetByKind['orchestrate']).toBe(resolved.worker.presetByKind['settle'])
  })

  it('可整体覆盖：新增 review → reviewer 不需要平台参与', () => {
    const resolved = resolveConfig({ worker: { presetByKind: { review: 'reviewer' } } })
    expect(resolved.worker.presetByKind).toEqual({ review: 'reviewer' })
    expect(resolved.worker.kinds).toEqual(['review'])
  })

  it('键值 trim；空 preset / 空键抛 TypeError', () => {
    expect(resolveConfig({ worker: { presetByKind: { ' dev ': ' dev-leader ' } } }).worker.presetByKind)
      .toEqual({ dev: 'dev-leader' })
    expect(() => resolveConfig({ worker: { presetByKind: { dev: '  ' } } })).toThrow(TypeError)
    expect(() => resolveConfig({ worker: { presetByKind: { ' ': 'cto' } } })).toThrow(TypeError)
  })

  it('空对象 = 不做映射：kinds 为空，会话回落 registry 默认', () => {
    const resolved = resolveConfig({ worker: { presetByKind: {} } })
    expect(resolved.worker.presetByKind).toEqual({})
    expect(resolved.worker.kinds).toEqual([])
  })
})

describe('worker.name：节点名称（ADR-0005 §1.5，启动校验 32 码点）', () => {
  it('不配置 / null 时是未命名（空串），不从 metadata 回落', () => {
    expect(resolveConfig({}).worker.name).toBe('')
    expect(resolveConfig({ worker: { name: null } }).worker.name).toBe('')
    // ADR-0005 §2：名称为空时不回落到 metadata 里的任何同名字段。
    expect(resolveConfig({ worker: { metadata: { name: 'from-metadata' } } }).worker.name).toBe('')
  })

  it('配了值就进结果：trim 首尾空白，其余字符原样保留（不折叠、不改写）', () => {
    expect(resolveConfig({ worker: { name: '  dev-node-7  ' } }).worker.name).toBe('dev-node-7')
    expect(resolveConfig({ worker: { name: 'Dev  Node  7' } }).worker.name).toBe('Dev  Node  7')
  })

  it('恰好 32 码点通过，33 个失败', () => {
    expect(resolveConfig({ worker: { name: 'a'.repeat(32) } }).worker.name).toBe('a'.repeat(32))
    expect(() => resolveConfig({ worker: { name: 'a'.repeat(33) } })).toThrow(TypeError)
  })

  it('40 个字符启动失败：报错点明 32 上限与收到的码点数，只回显前 32 码点', () => {
    const name40 = 'n'.repeat(40)
    let message = ''
    try {
      resolveConfig({ worker: { name: name40 } })
    } catch (err) {
      message = (err as Error).message
    }
    expect(message).toContain('worker.name')
    expect(message).toContain('32')
    expect(message).toContain('收到 40 个码点')
    expect(message).toContain('n'.repeat(32))
    // 整条名字不进 message：超长名字不该把日志刷屏。
    expect(message).not.toContain(name40)
    // 依旧是 TypeError（启动失败），不是静默截断后继续。
    expect(() => resolveConfig({ worker: { name: name40 } })).toThrow(TypeError)
  })

  it('上千码点的名字也只回显前 32 码点，报错长度有界', () => {
    const huge = '驿'.repeat(1000)
    let message = ''
    try {
      resolveConfig({ worker: { name: huge } })
    } catch (err) {
      message = (err as Error).message
    }
    expect(message).toContain('收到 1000 个码点')
    expect(message).toContain('驿'.repeat(32))
    expect(message.length).toBeLessThan(400)
  })

  it('按码点计数、不按 UTF-16 长度：32 个 emoji 通过，33 个失败', () => {
    const emoji32 = '🙂'.repeat(32)
    // 32 个码点 = 64 个 UTF-16 码元：用 String#length 会把合法名字误判超限。
    expect(emoji32).toHaveLength(64)
    expect(resolveConfig({ worker: { name: emoji32 } }).worker.name).toBe(emoji32)
    expect(() => resolveConfig({ worker: { name: '🙂'.repeat(33) } })).toThrow(/32/)
  })

  it('首尾空白先去掉再计数：34 个字符带两个前导空格仍通过', () => {
    const padded = '  ' + 'x'.repeat(32)
    expect(padded).toHaveLength(34)
    expect(resolveConfig({ worker: { name: padded } }).worker.name).toBe('x'.repeat(32))
  })

  it('纯空白等同空串：通过且按未命名处理', () => {
    expect(resolveConfig({ worker: { name: '   ' } }).worker.name).toBe('')
    expect(resolveConfig({ worker: { name: '\t\n ' } }).worker.name).toBe('')
  })

  it('非法类型按 Schema 语义抛错，不静默兜底', () => {
    // @ts-expect-error 故意传错类型：worker.name 必须是字符串
    expect(() => resolveConfig({ worker: { name: 42 } })).toThrow(TypeError)
  })
})
