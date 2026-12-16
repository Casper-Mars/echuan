/**
 * 平台 HTTP 客户端单测（任务-02）。
 *
 * 全部用假 fetch，不连真实平台。覆盖：
 * - 200 / 204 / 各类错误码的可读映射（保留 `code`）；
 * - 超时（含实际耗时）与网络失败；
 * - X-Actor、URL/query 编码、GET 不带 content-type；
 * - 恰好 22 个 V2 方法、与 openapi 一一对应（TOOL_OPERATIONS 共 23 条，含 V3 的 `getV3Flow`）；
 * - 不读 env / 不写盘 / 不缓存；
 * - D-01 metadata 预算前置拒绝。
 */
import { readFileSync, readdirSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import {
  DELETED_MESSAGE,
  NO_WORK_MESSAGE,
  TOOL_METHODS,
  TOOL_OPERATIONS,
  createClient,
  createRequestContext,
  requestRaw,
  type FetchLike,
} from '../src/client.js'
import { WORKER_METADATA_MAX_BYTES, resolveConfig } from '../src/config.js'
import {
  DEFAULT_RETRY_AFTER_MS,
  EchuanApiError,
  EchuanNetworkError,
  EchuanTimeoutError,
  EchuanValidationError,
  parseRetryAfter,
} from '../src/errors.js'

const here = path.dirname(fileURLToPath(import.meta.url))
const kitRoot = path.resolve(here, '..')

interface RecordedCall {
  url: string
  init: RequestInit
}

type Handler = (url: string, init: RequestInit) => Response | Promise<Response>

function createFetch(handler: Handler): { calls: RecordedCall[]; fetchImpl: FetchLike } {
  const calls: RecordedCall[] = []
  const fetchImpl: FetchLike = async (url, init = {}) => {
    calls.push({ url, init })
    return handler(url, init)
  }
  return { calls, fetchImpl }
}

function jsonResponse(
  body: unknown,
  status = 200,
  headers: Record<string, string> = {},
): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json', ...headers },
  })
}

function errorResponse(
  status: number,
  code: string,
  message: string,
  extra: { headers?: Record<string, string>; requestId?: string; details?: unknown[] } = {},
): Response {
  const payload: Record<string, unknown> = {
    code,
    message,
    details: extra.details ?? [],
    request_id: extra.requestId ?? `req-${code}`,
  }
  return jsonResponse(payload, status, extra.headers ?? {})
}

function headerOf(init: RequestInit, name: string): string | undefined {
  const headers = init.headers
  if (headers === undefined) return undefined
  if (headers instanceof Headers) return headers.get(name) ?? undefined
  if (Array.isArray(headers)) {
    const hit = headers.find(pair => pair[0]?.toLowerCase() === name.toLowerCase())
    return hit?.[1]
  }
  const record = headers as Record<string, string>
  const key = Object.keys(record).find(k => k.toLowerCase() === name.toLowerCase())
  return key === undefined ? undefined : record[key]}

function bodyOf(init: RequestInit): unknown {
  if (init.body === undefined || init.body === null) return undefined
  return JSON.parse(String(init.body))
}

async function catchApiError(promise: Promise<unknown>): Promise<EchuanApiError> {
  try {
    await promise
  } catch (err) {
    expect(err).toBeInstanceOf(EchuanApiError)
    return err as EchuanApiError
  }
  throw new Error('期望请求失败，但成功返回了')
}

const config = resolveConfig({
  baseUrl: 'http://platform.test:8720/',
  actor: 'agent:echuan:test',
  requestTimeoutMs: 50,
})

const claimBody = {
  dispatch: {
    protocol: 'v2',
    work_id: 'w_01M5Z4ABCDEF',
    kind: 'dev',
    inputs: [{ material_id: 'M_spec_1', kind: 2, version: 1 }],
    work_item: {
      project_id: 'APP-1',
      title: '实现登录接口',
      body_md: '# 工作项正文\n',
      attempt: 1,
      priority: 10,
    },
    lease: { lease_id: 'l_1', until: '2026-10-28T10:00:00Z', ttl_seconds: 90 },
    context: {
      spec_version: 1,
      spec_digest: 'sha256:abc',
      product: { id: 'APP', name: '示例', git_url: 'git@example.com:APP.git' },
    },
  },
}

describe('成功路径', () => {
  it('200：URL 正确、带 X-Actor 与 content-type，返回解析后的 data', async () => {
    const { calls, fetchImpl } = createFetch(() =>
      jsonResponse(claimBody, 200, { 'x-request-id': 'req-200' }),
    )
    const client = createClient(config, { fetchImpl })

    const result = await client.claimWorkItem({ worker_id: 'w_test' })

    expect(result.kind).toBe('ok')
    expect(calls).toHaveLength(1)
    const call = calls[0]!
    expect(call.url).toBe('http://platform.test:8720/v1/work-items/claim')
    expect(call.init.method).toBe('POST')
    expect(headerOf(call.init, 'X-Actor')).toBe('agent:echuan:test')
    expect(headerOf(call.init, 'content-type')).toBe('application/json')
    expect(bodyOf(call.init)).toEqual({ worker_id: 'w_test' })

    if (result.kind === 'ok') {
      expect(result.status).toBe(200)
      expect(result.data.dispatch.work_id).toBe('w_01M5Z4ABCDEF')
      expect(result.requestId).toBe('req-200')
    }
  })

  it('204：claimWorkItem 返回明确的「无活」结果，不抛异常', async () => {
    const { fetchImpl } = createFetch(() => jsonResponse(null, 204, { 'x-request-id': 'req-204' }))
    const client = createClient(config, { fetchImpl })

    const result = await client.claimWorkItem({ worker_id: 'w_test' })

    expect(result.kind).toBe('empty')
    if (result.kind !== 'empty') throw new Error('期望 204 返回 empty，但拿到了 200')
    expect(result.status).toBe(204)
    expect(result.message).toContain('无活')
    expect(result.message).toBe(NO_WORK_MESSAGE)
    expect(result.requestId).toBe('req-204')
  })

  it('204：任何 204 场景都走同一路径（getInbox 同样返回 empty）', async () => {
    const { fetchImpl } = createFetch(() => jsonResponse(null, 204))
    const client = createClient(config, { fetchImpl })

    const result = await client.getInbox()

    expect(result.kind).toBe('empty')
    if (result.kind !== 'empty') throw new Error('期望 204 返回 empty，但拿到了 200')
    expect(result.message).toBe(NO_WORK_MESSAGE)
  })
})

describe('错误映射：每种错误都给出可读中文与下一步，并保留 code', () => {
  const cases: Array<{
    status: number
    code: string
    message: string
    keyword: RegExp
    detailCheck?: boolean
  }> = [
    {
      status: 400,
      code: 'invalid_argument',
      message: 'id is empty',
      keyword: /参数/,
      detailCheck: true,
    },
    {
      status: 409,
      code: 'lease_lost',
      message: 'lease expired',
      keyword: /停止执行/,
    },
    {
      status: 409,
      code: 'conflict',
      message: 'worker "w_test" 未注册，请先发一次心跳',
      keyword: /心跳/,
    },
    {
      status: 409,
      code: 'conflict',
      message: 'worker "w_test" 已持卡（busy），同一时间只能持有一张卡',
      keyword: /已持卡/,
    },
    {
      status: 413,
      code: 'too_large',
      message: 'body too large',
      keyword: /缩小/,
    },
    {
      status: 422,
      code: 'material_required',
      message: 'report content is empty',
      keyword: /物料|报告/,
    },
    {
      status: 429,
      code: 'rate_limited',
      message: 'slow down',
      keyword: /退避/,
    },
    {
      status: 500,
      code: 'internal',
      message: 'boom',
      keyword: /稍后|重试/,
    },
  ]

  for (const item of cases) {
    it(`${item.status} ${item.code}`, async () => {
      const { fetchImpl } = createFetch(() =>
        errorResponse(item.status, item.code, item.message, {
          requestId: `req-${item.code}`,
          details: item.detailCheck ? [{ field: 'id', reason: 'empty' }] : [],
          headers: item.status === 429 ? { 'retry-after': '1' } : {},
        }),
      )
      const client = createClient(config, { fetchImpl })

      const err = await catchApiError(client.claimWorkItem({ worker_id: 'w_test' }))

      expect(err.code).toBe(item.code)
      expect(err.status).toBe(item.status)
      expect(err.platformMessage).toBe(item.message)
      expect(err.message).toContain(item.code)
      expect(err.message).toContain('下一步')
      expect(err.message).toMatch(item.keyword)
      expect(err.requestId).toBe(`req-${item.code}`)
      if (item.detailCheck) {
        expect(err.details).toEqual([{ field: 'id', reason: 'empty' }])
      } else {
        expect(err.details).toEqual([])
      }
    })
  }

  it('lease_lost 的下一步按卡在谁手里分两支，不再写 V2 工具名', async () => {
    const { fetchImpl } = createFetch(() =>
      errorResponse(409, 'lease_lost', 'lease expired', { requestId: 'req-ll' }),
    )
    const client = createClient(config, { fetchImpl })

    const err = await catchApiError(client.getInbox())

    expect(err.code).toBe('lease_lost')
    // 卡还在手里（in_progress）：重新领卡，工具名是现在的 echuan_task_claim。
    expect(err.message).toContain('重新 `echuan_task_claim` 领卡')
    // 卡已不在手里、状态 in_review：不带 lease_id 重交，不是重领卡（README 排障表同口径）。
    expect(err.message).toContain('按技能正文 §7 用 `echuan_task_report` **不带** `lease_id` 重交')
    expect(err.message).toContain('不消耗 attempt')
    expect(err.message).not.toContain('echuan_work_claim')
    expect(err.message).not.toContain('重新调用')
  })

  it('错误体缺失 code 时按状态兜底，不丢为 undefined', async () => {
    const { fetchImpl } = createFetch(() =>
      new Response('oops', { status: 500, headers: { 'content-type': 'text/plain' } }),
    )
    const client = createClient(config, { fetchImpl })

    const err = await catchApiError(client.getInbox())

    expect(err.code).toBe('internal')
    expect(err.message).toContain('平台返回 500 internal')
  })
})

describe('429：Retry-After 两种形态与保守默认值', () => {
  it('秒数形态 → retryAfterMs 毫秒', async () => {
    const { fetchImpl } = createFetch(() =>
      errorResponse(429, 'rate_limited', 'slow down', { headers: { 'retry-after': '3' } }),
    )
    const client = createClient(config, { fetchImpl })

    const err = await catchApiError(client.getInbox())

    expect(err.retryAfterMs).toBe(3_000)
    expect(err.message).toContain('3000ms')
    expect(err.message).toContain('不会自动重试')
  })

  it('HTTP-date 形态 → 按当前时间换算', async () => {
    const at = new Date(Date.now() + 3_000).toUTCString()
    const { fetchImpl } = createFetch(() =>
      errorResponse(429, 'rate_limited', 'slow down', { headers: { 'retry-after': at } }),
    )
    const client = createClient(config, { fetchImpl })

    const err = await catchApiError(client.getInbox())

    expect(err.retryAfterMs).toBeGreaterThan(1_000)
    expect(err.retryAfterMs).toBeLessThanOrEqual(3_000)
  })

  it('缺失 Retry-After → 保守默认值，并在 message 中说明', async () => {
    const { fetchImpl } = createFetch(() => errorResponse(429, 'rate_limited', 'slow down'))
    const client = createClient(config, { fetchImpl })

    const err = await catchApiError(client.getInbox())

    expect(err.retryAfterMs).toBe(DEFAULT_RETRY_AFTER_MS)
    expect(err.message).toContain('保守默认')
    expect(err.message).toContain(`${DEFAULT_RETRY_AFTER_MS}ms`)
  })

  it('parseRetryAfter 解析规则', () => {
    const now = Date.parse('2026-10-28T10:00:00Z')
    expect(parseRetryAfter('2', now)).toBe(2_000)
    expect(parseRetryAfter(new Date(now + 3_000).toUTCString(), now)).toBe(3_000)
    expect(parseRetryAfter(new Date(now - 3_000).toUTCString(), now)).toBe(0)
    expect(parseRetryAfter(null, now)).toBeUndefined()
    expect(parseRetryAfter('', now)).toBeUndefined()
    expect(parseRetryAfter('soon', now)).toBeUndefined()
  })
})

describe('超时与网络失败', () => {
  it('超时：消息含「超时」与实际耗时，不甩原始堆栈', async () => {
    const cfg = resolveConfig({
      baseUrl: 'http://platform.test:8720',
      requestTimeoutMs: 30,
    })
    const { fetchImpl } = createFetch((_url, init) =>
      new Promise<Response>((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => {
          const err = new Error('The operation was aborted')
          err.name = 'AbortError'
          reject(err)
        })
      }),
    )
    const client = createClient(cfg, { fetchImpl })

    try {
      await client.getInbox()
      throw new Error('期望超时，但请求成功了')
    } catch (err) {
      expect(err).toBeInstanceOf(EchuanTimeoutError)
      const timeout = err as EchuanTimeoutError
      expect(timeout.code).toBe('timeout')
      expect(timeout.timeoutMs).toBe(30)
      expect(timeout.elapsedMs).toBeGreaterThanOrEqual(0)
      expect(timeout.message).toContain('超时')
      expect(timeout.message).toContain(`${timeout.elapsedMs}ms`)
      expect(timeout.message).toContain('下一步')
      expect(timeout.message).not.toContain('AbortError')
    }
  })

  it('网络失败：转成可读句子，不携带 TypeError/堆栈', async () => {
    const { fetchImpl } = createFetch(() =>
      Promise.reject(new TypeError('fetch failed: ECONNREFUSED 127.0.0.1:8720')),
    )
    const client = createClient(config, { fetchImpl })

    try {
      await client.getInbox()
      throw new Error('期望网络失败，但请求成功了')
    } catch (err) {
      expect(err).toBeInstanceOf(EchuanNetworkError)
      const network = err as EchuanNetworkError
      expect(network.code).toBe('network_error')
      expect(network.message).toContain('网络请求失败')
      expect(network.message).toContain('检查 baseUrl')
      expect(network.message).toContain(`${network.elapsedMs}ms`)
      expect(network.message).not.toContain('ECONNREFUSED')
      expect(network.message).not.toContain('TypeError')
    }
  })
})

describe('URL 与请求头', () => {
  it('query 正确编码；数组按重复 key 展开；GET 不带 content-type', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ items: [] }))
    const client = createClient(config, { fetchImpl })

    await client.getInbox({ limit: 5 })
    await client.listWorkItems({ kind: ['requirement', 'design'], cursor: 'a b&c', project_id: 'APP-1' })
    await client.getMaterials({ id: 'M 1' })

    expect(calls).toHaveLength(3)

    const inbox = new URL(calls[0]!.url)
    expect(inbox.origin + inbox.pathname).toBe('http://platform.test:8720/v1/inbox')
    expect(inbox.searchParams.get('limit')).toBe('5')

    const tasks = new URL(calls[1]!.url)
    expect(tasks.origin + tasks.pathname).toBe('http://platform.test:8720/v1/work-items')
    expect(tasks.searchParams.getAll('kind')).toEqual(['requirement', 'design'])
    expect(tasks.searchParams.get('cursor')).toBe('a b&c')
    expect(tasks.searchParams.get('project_id')).toBe('APP-1')
    expect(calls[1]!.url).toContain('%26')

    const materials = new URL(calls[2]!.url)
    expect(materials.origin + materials.pathname).toBe('http://platform.test:8720/v1/materials')
    expect(materials.searchParams.get('id')).toBe('M 1')

    for (const call of calls) {
      expect(headerOf(call.init, 'X-Actor')).toBe('agent:echuan:test')
      expect(headerOf(call.init, 'content-type')).toBeUndefined()
      expect(call.init.method).toBe('GET')
    }
  })

  it('语义参数走 JSON body，标识走 query（reportWorkItem）', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ id: 'APP-1-T0001' }))
    const client = createClient(config, { fetchImpl })

    await client.reportWorkItem({ work_id: 'w_01M5Z4ABCDEF', material_id: 'M_report_1', lease_id: 'l_1' })

    const url = new URL(calls[0]!.url)
    expect(url.pathname).toBe('/v1/work-items/report')
    expect(url.searchParams.get('id')).toBeNull()
    expect(bodyOf(calls[0]!.init)).toEqual({
      work_id: 'w_01M5Z4ABCDEF',
      material_id: 'M_report_1',
      lease_id: 'l_1',
    })
    expect(headerOf(calls[0]!.init, 'content-type')).toBe('application/json')
  })

  it('breakdown report：plan 走 JSON body，material_id 可省略', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ id: 'APP-1-T0001' }))
    const client = createClient(config, { fetchImpl })

    const plan = {
      items: [
        { seq_no: 1, title: '实现登录', body_md: '# 实现登录\n', priority: 10 },
        { seq_no: 2, title: '登录测试', body_md: '# 登录测试\n', priority: 5, depends_on: [1] },
      ],
    }
    await client.reportWorkItem({ work_id: 'w_01M5Z4ABCDEF', lease_id: 'l_1', plan })

    expect(bodyOf(calls[0]!.init)).toEqual({
      work_id: 'w_01M5Z4ABCDEF',
      lease_id: 'l_1',
      plan,
    })
    expect(bodyOf(calls[0]!.init)).not.toHaveProperty('material_id')
  })

  it('reportWorkItem：summary_md 走 JSON body，不出现 material_id', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ id: 'APP-1-T0001' }))
    const client = createClient(config, { fetchImpl })

    await client.reportWorkItem({
      work_id: 'w_01M5Z4ABCDEF',
      summary_md: '# 改了什么\n- 实现登录\n',
      lease_id: 'l_1',
    })

    expect(bodyOf(calls[0]!.init)).toEqual({
      work_id: 'w_01M5Z4ABCDEF',
      summary_md: '# 改了什么\n- 实现登录\n',
      lease_id: 'l_1',
    })
    expect(bodyOf(calls[0]!.init)).not.toHaveProperty('material_id')
  })

  it('breakdown report：material_id 与 plan 都不传时本地拒绝、零请求', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({}))
    const client = createClient(config, { fetchImpl })

    await expect(client.reportWorkItem({
      work_id: 'w_01M5Z4ABCDEF',
      lease_id: 'l_1',
    })).rejects.toThrow(/material_id/)
    expect(calls).toHaveLength(0)
  })
})

describe('项目列表：product_id 写进请求 query（issue #133）', () => {
  it('listV3Projects 带 product_id / status / after_id / limit 时逐个落到 query', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ items: [] }))
    const client = createClient(config, { fetchImpl })

    await client.listV3Projects({ product_id: 'echuan', status: 'open', after_id: 42, limit: 5 })

    expect(calls).toHaveLength(1)
    const url = new URL(calls[0]!.url)
    expect(url.pathname).toBe('/v1/projects')
    expect(url.searchParams.get('product_id')).toBe('echuan')
    expect(url.searchParams.get('status')).toBe('open')
    expect(url.searchParams.get('after_id')).toBe('42')
    expect(url.searchParams.get('limit')).toBe('5')
  })

  it('listV3Projects 不带参数时 query 为空，不伪造 product_id', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ items: [] }))
    const client = createClient(config, { fetchImpl })

    await client.listV3Projects()

    expect(calls).toHaveLength(1)
    expect(new URL(calls[0]!.url).search).toBe('')
  })
})

describe('建项：requirement_md 必填且正文原样发送', () => {
  type CreateArgs = Parameters<ReturnType<typeof createClient>['createProject']>[0]

  it('缺 requirement_md / 纯空白：本地拒绝（点名 requirement_md）、零请求', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ project_id: 'APP-1' }))
    const client = createClient(config, { fetchImpl })

    // 故意绕过类型（老调用方仍按「可选」传参）：运行时必须被本地校验拦下。
    const missing = { product_id: 'APP', title: '新项目' } as unknown as CreateArgs
    const blank = { product_id: 'APP', title: '新项目', requirement_md: '   \n\t ' } as CreateArgs

    const missingErr = await client.createProject(missing).catch((err: unknown) => err)
    expect(missingErr).toBeInstanceOf(EchuanValidationError)
    expect((missingErr as EchuanValidationError).field).toBe('requirement_md')
    expect((missingErr as EchuanValidationError).message).toContain('requirement_md')

    await expect(client.createProject(blank)).rejects.toThrow(/requirement_md/)

    expect(calls).toHaveLength(0)
  })

  it('合法正文：body 含 requirement_md，且不 trim 原文', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ project_id: 'APP-1', status: 1 }))
    const client = createClient(config, { fetchImpl })

    const requirement_md = '\n\n# 需求正文\n\n- 第一条\n'
    await client.createProject({ product_id: 'APP', title: '新项目', requirement_md })

    expect(calls).toHaveLength(1)
    const url = new URL(calls[0]!.url)
    expect(url.pathname).toBe('/v1/projects')
    expect(bodyOf(calls[0]!.init)).toEqual({
      product_id: 'APP',
      title: '新项目',
      requirement_md,
    })
    expect(headerOf(calls[0]!.init, 'content-type')).toBe('application/json')
  })
})

describe('建项 V3：tasks 只在非空数组时进 body（issue #229）', () => {
  /** 请求体的原始字节：契约要求「不传 tasks 时与 tasks 出现之前逐字节一致」，只能按字符串比。 */
  const rawBody = (init: RequestInit): string => String(init.body)

  it('不传 / 空数组：body 与 tasks 出现之前逐字节一致，不多出 tasks 键', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ project_id: 'APP-1' }))
    const client = createClient(config, { fetchImpl })

    await client.createV3Project({ product_id: 'APP', name: '新项目' })
    await client.createV3Project({
      product_id: 'APP',
      name: '新项目',
      context_md: '# 上下文\n',
      start_stage: 'delivery',
    })
    // 契约：不传 / null / 空数组是同一件事——空数组不算「有任务」。
    await client.createV3Project({ product_id: 'APP', name: '新项目', tasks: [] })

    expect(calls).toHaveLength(3)
    for (const call of calls) expect(new URL(call.url).pathname).toBe('/v1/projects')
    // 键序 product_id → name →（context_md / start_stage：调用方给了才有），一个 tasks 都不多。
    expect(rawBody(calls[0]!.init)).toBe('{"product_id":"APP","name":"新项目"}')
    expect(rawBody(calls[1]!.init)).toBe(
      '{"product_id":"APP","name":"新项目","context_md":"# 上下文\\n","start_stage":"delivery"}',
    )
    expect(rawBody(calls[2]!.init)).toBe('{"product_id":"APP","name":"新项目"}')
  })

  it('非空 tasks：写进 body（排在 start_stage 之后），attachments 原样、不发明 sort_no', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ project_id: 'APP-1' }))
    const client = createClient(config, { fetchImpl })

    const tasks = [
      {
        task_id: 't_sol_design',
        kind: 'design',
        title: '出登录改造方案',
        priority: 1,
        attachments: [
          { material_id: 'AGRDMDRSXYCNSG3RH2C6QOV5DY', role: 'input' as const, sort_no: 0 },
          { material_id: 'AGRDMDRSXYCNSG3RH2C6QOV5DZ', role: 'input' as const },
        ],
      },
      { task_id: 't_sol_breakdown', kind: 'breakdown', title: '拆解登录接口任务', depends_on: ['t_sol_design'], max_attempts: 3 },
    ]

    await client.createV3Project({ product_id: 'APP', name: '登录改造', start_stage: 'solution', tasks })

    expect(calls).toHaveLength(1)
    const body = bodyOf(calls[0]!.init) as Record<string, unknown>
    expect(Object.keys(body)).toEqual(['product_id', 'name', 'start_stage', 'tasks'])
    expect(body.tasks).toStrictEqual(tasks)
    // 深比较之外再按字节核一次：缺省 sort_no 的附件不该被补出该键。
    expect(JSON.stringify(body.tasks)).toBe(JSON.stringify(tasks))
    const attachments = (body.tasks as Array<{ attachments: Array<Record<string, unknown>> }>)[0]!.attachments
    expect(Object.keys(attachments[1]!)).toEqual(['material_id', 'role'])
  })
})

describe('产品改/删：本地不拦参数，原样透传，由平台判定（决策 D2）', () => {
  it('updateProduct 带 product_id：不抛 EchuanValidationError，body 原样携带该键', async () => {
    const { calls, fetchImpl } = createFetch(() =>
      jsonResponse({ id: 'APP', product_id: 'APP', name: '新名字' }),
    )
    const client = createClient(config, { fetchImpl })

    // 决策 D2：客户端不做本地校验——带 product_id 也必须真的发出 PATCH，
    // 而不是在本地抛 EchuanValidationError（与仍本地拦的 updateProject 刻意不同）。
    const result = await client.updateProduct({
      id: 'APP',
      product_id: 'APP',
      name: '新名字',
      git_url: 'git@example.com:APP.git',
    }).catch((err: unknown) => {
      expect(err, '客户端不应在本地拦下 product_id').not.toBeInstanceOf(EchuanValidationError)
      throw err
    })

    expect(result.kind).toBe('ok')
    expect(calls).toHaveLength(1)
    expect(calls[0]!.init.method).toBe('PATCH')

    const url = new URL(calls[0]!.url)
    expect(url.pathname).toBe('/v1/products')
    expect(url.searchParams.get('id')).toBe('APP')
    expect(headerOf(calls[0]!.init, 'content-type')).toBe('application/json')

    const body = bodyOf(calls[0]!.init) as Record<string, unknown>
    // 原样透传：product_id 既没被丢弃，也没被改写。
    expect(Object.prototype.hasOwnProperty.call(body, 'product_id')).toBe(true)
    expect(body).toEqual({
      product_id: 'APP',
      name: '新名字',
      git_url: 'git@example.com:APP.git',
    })
  })

  it('updateProduct 带 product_id → 平台 400：转 EchuanApiError，带 code / details[].field / requestId', async () => {
    const { calls, fetchImpl } = createFetch(() =>
      errorResponse(400, 'invalid_argument', 'product "APP" patch rejected', {
        details: [{ field: 'product_id', reason: 'is immutable' }],
        requestId: 'req-immutable',
      }),
    )
    const client = createClient(config, { fetchImpl })

    const err = await catchApiError(client.updateProduct({ id: 'APP', product_id: 'NEW' }))

    // 平台错误不能被包成「本地校验失败」。
    expect(err).not.toBeInstanceOf(EchuanValidationError)
    expect(err.status).toBe(400)
    expect(err.code).toBe('invalid_argument')
    expect(err.details.map(detail => detail.field)).toEqual(['product_id'])
    expect(err.details[0]!.reason).toBe('is immutable')
    expect(err.requestId).toBe('req-immutable')

    // 只有一次请求：不自动重试。
    expect(calls).toHaveLength(1)
    expect(bodyOf(calls[0]!.init)).toEqual({ product_id: 'NEW' })
  })

  it('deleteProduct 204：返回确定的 DeletedResult（不是「无活」），不抛错、不重试', async () => {
    const { calls, fetchImpl } = createFetch(() =>
      jsonResponse(null, 204, { 'x-request-id': 'req-deleted' }),
    )
    const client = createClient(config, { fetchImpl })

    const result = await client.deleteProduct({ id: 'APP' })

    expect(result.kind).toBe('deleted')
    expect(result.status).toBe(204)
    expect(result.message).toBe(DELETED_MESSAGE)
    expect(result.message).toContain('已删除')
    // 与 claim 的 204「无活」刻意不同：删除成功是终态，不是 empty。
    expect((result.kind as string)).not.toBe('empty')
    expect(result.requestId).toBe('req-deleted')

    expect(calls).toHaveLength(1)
    expect(calls[0]!.init.method).toBe('DELETE')
    const url = new URL(calls[0]!.url)
    expect(url.pathname).toBe('/v1/products')
    expect(url.searchParams.get('id')).toBe('APP')
    // DELETE 不带 body。
    expect(calls[0]!.init.body).toBeUndefined()
  })

  it('deleteProduct 空 id：不本地拦截，仍发请求并由平台 400 回 details[].field=id', async () => {
    const { calls, fetchImpl } = createFetch(() =>
      errorResponse(400, 'invalid_argument', 'id is required', {
        details: [{ field: 'id', reason: 'is required' }],
        requestId: 'req-missing-id',
      }),
    )
    const client = createClient(config, { fetchImpl })

    const err = await catchApiError(client.deleteProduct({ id: '   ' }))

    expect(err).not.toBeInstanceOf(EchuanValidationError)
    expect(err.code).toBe('invalid_argument')
    expect(err.details[0]!.field).toBe('id')
    expect(err.requestId).toBe('req-missing-id')
    // 请求确实发出去了（本地没有拦空 id）。
    expect(calls).toHaveLength(1)
  })

  it('deleteProduct 409（仍有项目）：conflict 原样透出，不自动重试', async () => {
    const { calls, fetchImpl } = createFetch(() =>
      errorResponse(409, 'conflict', 'product "APP" still has 2 project(s)', {
        details: [],
        requestId: 'req-conflict',
      }),
    )
    const client = createClient(config, { fetchImpl })

    const err = await catchApiError(client.deleteProduct({ id: 'APP' }))

    expect(err.status).toBe(409)
    expect(err.code).toBe('conflict')
    expect(err.requestId).toBe('req-conflict')
    expect(calls).toHaveLength(1)
  })
})

describe('方法集合：恰好 22 个 V2 方法 + 23 条 operation，无审批类动作', () => {
  it('TOOL_METHODS 长度为 22，客户端对象键与之一致', () => {
    const client = createClient(config, { fetchImpl: createFetch(() => jsonResponse({})).fetchImpl })

    expect(TOOL_METHODS).toHaveLength(22)
    for (const method of TOOL_METHODS) {
      expect(typeof client[method]).toBe('function')
    }
    const v3Methods = [
      'createV3Project', 'closeV3Project', 'reopenV3Project', 'getV3Project', 'listV3Projects',
      'createV3Task', 'updateV3Task', 'getV3Task', 'listV3Tasks', 'claimV3Task',
      'renewV3Task', 'reportV3Task', 'createV3Material', 'attachV3', 'getV3Inbox',
      'getV3Flow', 'listV3Stages', 'listV3Events', 'listV3Decisions', 'listV3Workers',
    ]
    for (const method of v3Methods) {
      expect(typeof (client as unknown as Record<string, unknown>)[method]).toBe('function')
    }
  })

  it('TOOL_OPERATIONS 共 24 条，getV3Flow / listV3Stages 各登记一条', () => {
    expect(TOOL_OPERATIONS).toHaveLength(24)
    expect(TOOL_OPERATIONS).toContainEqual({
      tool: 'getV3Flow',
      method: 'GET',
      path: '/v1/flow',
      operationId: 'getFlow',
    })
    expect(TOOL_OPERATIONS).toContainEqual({
      tool: 'listV3Stages',
      method: 'GET',
      path: '/v1/stages',
      operationId: 'listStages',
    })
    // 新增方法没有把 V2 那 22 条挤掉或改道。
    expect(new Set(TOOL_OPERATIONS.map(op => op.tool)).size).toBe(24)
  })

  it('getV3Flow 无入参，打一次 GET /v1/flow', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ stages: [] }))
    const client = createClient(config, { fetchImpl })

    const result = await client.getV3Flow()

    expect(calls).toHaveLength(1)
    expect(calls[0]!.init.method).toBe('GET')
    expect(calls[0]!.url.endsWith('/v1/flow')).toBe(true)
    expect(result.kind).toBe('ok')
    // GET 不带 content-type（与其它读方法一致）。
    expect(calls[0]!.init.headers as Record<string, string>).not.toHaveProperty('content-type')
  })

  it('不包含 accept / decide / cancel / rework / approve / reject', () => {
    const names = TOOL_METHODS.map(name => name.toLowerCase())
    for (const forbidden of ['accept', 'decide', 'cancel', 'rework', 'approve', 'reject']) {
      expect(names.some(name => name.includes(forbidden))).toBe(false)
    }
  })
})

describe('V3 客户端：report 的 lease_id 按状态可选', () => {
  const taskBody = { task_id: 't_1', status: 'in_review' }

  it('不带 lease_id：请求体里没有 lease_id 键（不是空串占位）', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse(taskBody))
    const client = createClient(config, { fetchImpl })

    const result = await client.reportV3Task({ task_id: 't_1', material_id: 'm_1' })

    expect(result.kind).toBe('ok')
    expect(calls).toHaveLength(1)
    const body = bodyOf(calls[0]!.init) as Record<string, unknown>
    expect(body).toEqual({ task_id: 't_1', material_id: 'm_1' })
    expect(Object.keys(body)).not.toContain('lease_id')
  })

  it('空串 / 纯空白 lease_id 等同没带，照样不发该键', async () => {
    for (const blank of ['', '   ']) {
      const { calls, fetchImpl } = createFetch(() => jsonResponse(taskBody))
      const client = createClient(config, { fetchImpl })

      await client.reportV3Task({ task_id: 't_1', lease_id: blank, material_id: 'm_1' })

      const body = bodyOf(calls[0]!.init) as Record<string, unknown>
      expect(Object.keys(body)).not.toContain('lease_id')
    }
  })

  it('带 lease_id：请求体照旧含 lease_id（老调用向后兼容）', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse(taskBody))
    const client = createClient(config, { fetchImpl })

    await client.reportV3Task({ task_id: 't_1', lease_id: 'l_1', material_id: 'm_1' })

    expect(bodyOf(calls[0]!.init)).toEqual({ task_id: 't_1', lease_id: 'l_1', material_id: 'm_1' })
  })
})

describe('与 openapi.yaml 一一对应', () => {
  interface YamlOperation {
    method: string
    path: string
    operationId: string
  }

  /** 极简 YAML 结构扫描：只提取 `paths` 下的 method / path / operationId。 */
  function parseOperations(yaml: string): YamlOperation[] {
    const ops: YamlOperation[] = []
    let inPaths = false
    let currentPath = ''
    let currentMethod = ''

    for (const line of yaml.split('\n')) {
      if (/^paths:\s*$/.test(line)) {
        inPaths = true
        continue
      }
      if (!inPaths) continue
      if (/^\S/.test(line)) {
        inPaths = false
        continue
      }

      const pathMatch = /^ {2}(\/\S*):\s*$/.exec(line)
      if (pathMatch !== null) {
        currentPath = pathMatch[1]!
        currentMethod = ''
        continue
      }

      const methodMatch = /^ {4}(get|post|put|patch|delete|head|options):\s*$/.exec(line)
      if (methodMatch !== null) {
        currentMethod = methodMatch[1]!.toUpperCase()
        continue
      }

      const opMatch = /^ {6}operationId:\s*(\S+)\s*$/.exec(line)
      if (opMatch !== null && currentPath !== '' && currentMethod !== '') {
        ops.push({ method: currentMethod, path: currentPath, operationId: opMatch[1]! })
      }
    }
    return ops
  }

  it('V3 客户端路由在 yaml 中恰好各命中一次', () => {
    const yaml = readFileSync(path.resolve(kitRoot, '..', 'api', 'openapi.yaml'), 'utf8')
    const ops = parseOperations(yaml)
    expect(ops.length).toBeGreaterThan(8)

    const required: Array<[string, string, string]> = [
      ['GET', '/v1/projects', 'listOrGetProject'],
      ['POST', '/v1/projects', 'createProject'],
      ['GET', '/v1/tasks', 'listOrGetTask'],
      ['POST', '/v1/tasks', 'createTask'],
      ['POST', '/v1/tasks/claim', 'claimTask'],
      ['POST', '/v1/tasks/report', 'reportTask'],
      ['POST', '/v1/materials', 'createMaterial'],
    ]
    for (const [method, path, operationId] of required) {
      const hits = ops.filter(op => op.path === path && op.method === method)
      expect(hits, `  应命中一次`).toHaveLength(1)
      expect(hits[0]!.operationId).toBe(operationId)
    }
  })
})

describe('安全约束：无 env / 无磁盘 / 无缓存', () => {
  it('client.ts 不读 process.env、不写磁盘', () => {
    const source = readFileSync(path.resolve(kitRoot, 'src', 'client.ts'), 'utf8')
    expect(source).not.toContain('process.env')
    expect(source).not.toContain('node:fs')
    expect(source).not.toContain('writeFile')
  })

  it('src 下只有 client.ts 调用 fetch', () => {
    const srcDir = path.resolve(kitRoot, 'src')
    const files = listTsFiles(srcDir)
    const hits = files.filter(file =>
      readFileSync(file, 'utf8').split('\n').some(line => line.includes('fetch(')),
    )

    expect(hits.length).toBeGreaterThan(0)
    for (const file of hits) {
      expect(path.basename(file)).toBe('client.ts')
    }
  })

  it('两次相同请求会调用 fetch 两次（不缓存响应）', async () => {
    const { calls, fetchImpl } = createFetch(() =>
      jsonResponse({ items: [], count: 0, review_stale_hours: 72, generated_at: '2026-10-28T10:00:00Z' }),
    )
    const client = createClient(config, { fetchImpl })

    const first = await client.getInbox()
    const second = await client.getInbox()

    expect(calls).toHaveLength(2)
    expect(calls[0]!.url).toBe(calls[1]!.url)
    expect(first.kind).toBe('ok')
    expect(second.kind).toBe('ok')
    if (first.kind === 'ok' && second.kind === 'ok') {
      expect(first.data).not.toBe(second.data)
    }
  })
})

describe('D-01：worker.metadata 预算在本地前置拦截', () => {
  it('超过 8KiB 时直接拒绝，不发请求', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ ok: true }))
    const ctx = createRequestContext(config, { fetchImpl })
    const body = { metadata: { blob: 'x'.repeat(WORKER_METADATA_MAX_BYTES) } }

    let caught: unknown
    try {
      await requestRaw(ctx, { method: 'POST', path: '/v1/workers/heartbeat', body })
    } catch (err) {
      caught = err
    }

    expect(caught).toBeInstanceOf(EchuanValidationError)
    const err = caught as EchuanValidationError
    expect(err.code).toBe('too_large')
    expect(err.field).toBe('metadata')
    expect(err.message).toContain('metadata')
    expect(err.message).toContain('缩小')
    expect(calls).toHaveLength(0)
  })

  it('未超限时正常发送；循环引用 metadata 也前置拒绝', async () => {
    const { calls, fetchImpl } = createFetch(() => jsonResponse({ ok: true }))
    const ctx = createRequestContext(config, { fetchImpl })

    await requestRaw(ctx, {
      method: 'POST',
      path: '/v1/workers/heartbeat',
      body: { metadata: { host: 'mac-01' } },
    })
    expect(calls).toHaveLength(1)

    const cyclic: Record<string, unknown> = {}
    cyclic.self = cyclic

    let caught: unknown
    try {
      await requestRaw(ctx, {
        method: 'POST',
        path: '/v1/workers/heartbeat',
        body: { metadata: cyclic },
      })
    } catch (err) {
      caught = err
    }
    expect(caught).toBeInstanceOf(EchuanValidationError)
    expect((caught as EchuanValidationError).message).toContain('无法序列化为 JSON')
    expect(calls).toHaveLength(1)
  })
})

describe('心跳体：worker_name 恒在（ADR-0005 §1.1）', () => {
  const heartbeatConfig = resolveConfig({
    baseUrl: 'http://platform.test:8720',
    worker: { presetByKind: { dev: 'dev-leader' } },
  })

  it('未配置名称时也发 worker_name 键、值为空串；kinds / state / metadata 形状不变', async () => {
    const { calls, fetchImpl } = createFetch(() => new Response(null, { status: 204 }))
    const client = createClient(heartbeatConfig, { fetchImpl })

    await client.heartbeatV3({
      worker_id: 'w_01',
      state: 'idle',
      kinds: ['dev'],
      metadata: { host: 'mac-01' },
    })

    expect(calls).toHaveLength(1)
    expect(calls[0]!.url).toBe('http://platform.test:8720/v1/workers/heartbeat')
    expect(bodyOf(calls[0]!.init)).toEqual({
      worker_id: 'w_01',
      state: 'idle',
      kinds: ['dev'],
      worker_name: '',
      metadata: { host: 'mac-01' },
    })
    // 键必须在：旧平台严格解码时缺键与空串不是一回事。
    expect(Object.keys(bodyOf(calls[0]!.init) as Record<string, unknown>)).toContain('worker_name')
  })

  it('显式入参原样透传（配置 → 心跳体的接线由 pull-worker.spec.ts 覆盖）', async () => {
    const { calls, fetchImpl } = createFetch(() => new Response(null, { status: 204 }))
    const config = resolveConfig({
      baseUrl: 'http://platform.test:8720',
      worker: { name: 'dev-node-7' },
    })
    const client = createClient(config, { fetchImpl })

    await client.heartbeatV3({ worker_id: 'w_01', state: 'busy', kinds: ['dev'], worker_name: config.worker.name, metadata: {} })

    expect(bodyOf(calls[0]!.init)).toMatchObject({ worker_name: 'dev-node-7', state: 'busy' })
  })

  it('发送路径不做第二次校验、不截断：40 码点名字原样发出（校验只在配置解析）', async () => {
    const name40 = 'n'.repeat(40)
    const { calls, fetchImpl } = createFetch(() => new Response(null, { status: 204 }))
    const client = createClient(heartbeatConfig, { fetchImpl })

    await client.heartbeatV3({
      worker_id: 'w_01',
      state: 'idle',
      kinds: ['dev'],
      worker_name: name40,
      metadata: {},
    })

    expect(bodyOf(calls[0]!.init)).toMatchObject({ worker_name: name40 })
    // 反证单一校验点：同一个名字在配置解析处会被拒，心跳发送路径不会。
    expect(() => resolveConfig({ worker: { name: name40 } })).toThrow(/32/)
  })
})

function listTsFiles(dir: string): string[] {
  const out: string[] = []
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      out.push(...listTsFiles(full))
    } else if (entry.isFile() && entry.name.endsWith('.ts')) {
      out.push(full)
    }
  }
  return out
}
