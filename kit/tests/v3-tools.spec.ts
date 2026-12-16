import { describe, expect, it, vi } from 'vitest'
import { READ_TOOL_NAMES, createAllEchuanTools } from '../src/tools/index.js'
import { createClient } from '../src/client.js'
import { resolveConfig } from '../src/config.js'
import { EchuanApiError, EchuanClientError, EchuanNetworkError } from '../src/errors.js'
import type { EchuanToolOptions, WorkerIdentity } from '../src/tools/write.js'
import { renderTextValue } from '../src/tools/render.js'
import type { V3Project, V3Task } from '../src/v3-types.js'

const task: V3Task = {
  task_id: 't_1',
  project_id: 'APP-1',
  kind: 'dev',
  title: '实现接口',
  description_md: '描述',
  context_md: '上下文',
  priority: 0,
  status: 'ready',
  attempt: 0,
  max_attempts: 3,
  create_time: '2026-11-18T00:00:00.000Z',
  update_time: '2026-11-18T00:00:00.000Z',
}

function ok<T>(data: T) {
  return { kind: 'ok' as const, status: 200, data }
}

/** 递归检查是否出现值为 `undefined` 的键（dsh 会把这种结果判成非无损 JSON）。 */
function hasUndefinedKey(value: unknown): boolean {
  if (Array.isArray(value)) return value.some(hasUndefinedKey)
  if (value !== null && typeof value === 'object') {
    return Object.entries(value).some(([, item]) => item === undefined || hasUndefinedKey(item))
  }
  return false
}

function buildOptions(client: Record<string, any>, identity: WorkerIdentity = { workerId: 'w_1' }) {
  const options = { client: client as any, identity } as EchuanToolOptions
  const tools = createAllEchuanTools(options)
  return { options, tools, byName: new Map(tools.map(tool => [tool.name, tool])) }
}

describe('V3 工具清单', () => {
  it('恰好 21 个：11 写 + 10 读，旧 work_* 全部消失', () => {
    const { tools } = buildOptions({})
    expect(tools).toHaveLength(21)
    expect(tools.filter(tool => tool.name.startsWith('echuan_task_'))).toHaveLength(8)
    expect(tools.some(tool => tool.name.startsWith('echuan_work_'))).toBe(false)
    expect(tools.some(tool => tool.name === 'echuan_spec_create')).toBe(false)
    expect(tools.some(tool => tool.name === 'echuan_plan_submit')).toBe(false)
  })
})

describe('V3 写工具', () => {
  it('task_claim 使用心跳 worker id，空队列返回 no_work', async () => {
    const claimV3Task = vi
      .fn()
      .mockResolvedValueOnce(ok(task))
      .mockResolvedValueOnce({ kind: 'empty', status: 204, message: 'no work' })
    const { byName } = buildOptions({ claimV3Task })

    const claimed = await byName.get('echuan_task_claim')!.execute({ kind: 'dev' } as any, {} as any)
    expect(claimV3Task).toHaveBeenCalledWith({ worker_id: 'w_1', kind: 'dev' })
    expect(claimed).toMatchObject({ kind: 'claimed', task: { task_id: 't_1' } })

    const empty = await byName.get('echuan_task_claim')!.execute({ kind: 'dev' } as any, {} as any)
    expect(empty).toMatchObject({ kind: 'no_work' })
  })

  it('task_claim 在 worker.poll 开启时本地拒绝，零请求', async () => {
    const claimV3Task = vi.fn()
    const { byName } = buildOptions({ claimV3Task }, { workerId: 'w_1', pollEnabled: true })
    await expect(
      byName.get('echuan_task_claim')!.execute({ kind: 'dev' } as any, {} as any),
    ).rejects.toThrow(/poll/)
    expect(claimV3Task).not.toHaveBeenCalled()
  })

  it('task_claim 在 worker 未注册时本地拒绝', async () => {
    const { byName } = buildOptions({ claimV3Task: vi.fn() }, { workerId: undefined })
    await expect(
      byName.get('echuan_task_claim')!.execute({ kind: 'dev' } as any, {} as any),
    ).rejects.toThrow(/worker/)
  })

  it('task_report 传 material_id 时直接上报', async () => {
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const createV3Material = vi.fn()
    const { byName } = buildOptions({ reportV3Task, createV3Material })

    const result = await byName.get('echuan_task_report')!.execute(
      { task_id: 't_1', lease_id: 'l_1', material_id: 'm_1' } as any,
      {} as any,
    )
    expect(createV3Material).not.toHaveBeenCalled()
    expect(reportV3Task).toHaveBeenCalledWith({ task_id: 't_1', lease_id: 'l_1', material_id: 'm_1' })
    expect(result).toMatchObject({ kind: 'reported' })
  })

  it('task_report 不带 lease_id 且任务 in_review：按重交发出，且不带 lease_id 键', async () => {
    const getV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const createV3Material = vi.fn()
    const { byName } = buildOptions({ getV3Task, reportV3Task, createV3Material })

    const result = await byName.get('echuan_task_report')!.execute(
      { task_id: 't_1', material_id: 'm_1' } as any,
      {} as any,
    )

    expect(getV3Task).toHaveBeenCalledTimes(1)
    expect(createV3Material).not.toHaveBeenCalled()
    expect(reportV3Task).toHaveBeenCalledTimes(1)
    const sent = reportV3Task.mock.calls[0]![0] as Record<string, unknown>
    expect(sent).toEqual({ task_id: 't_1', material_id: 'm_1' })
    expect(Object.keys(sent)).not.toContain('lease_id')
    expect(result).toMatchObject({ kind: 'reported', resubmitted: true })
    const text = String((result as any).text)
    expect(text).toContain('审核中重交')
    // 重交回显的「下一步」必须与上面那行补充说明同口径（再补交继续不带 lease_id），
    // 不能再写「等待平台验收结论 / 不要再用旧 lease_id 重复提交」——那两句对重交是反义。
    expect(text).toContain('要再补交继续不带 `lease_id` 重交即可')
    expect(text).not.toContain('等待平台验收结论')
  })

  it.each(['in_progress', 'done', 'cancelled'])(
    'task_report 不带 lease_id 且任务 %s：本地校验拒绝、零报告请求',
    async status => {
      const getV3Task = vi.fn().mockResolvedValue(ok({ ...task, status }))
      const reportV3Task = vi.fn()
      const createV3Material = vi.fn()
      const { byName } = buildOptions({ getV3Task, reportV3Task, createV3Material })

      await expect(
        byName.get('echuan_task_report')!.execute(
          { task_id: 't_1', material_id: 'm_1' } as any,
          {} as any,
        ),
      ).rejects.toThrow(/在跑的卡必须带 lease_id 交付/)
      expect(reportV3Task).not.toHaveBeenCalled()
      expect(createV3Material).not.toHaveBeenCalled()
    },
  )

  it('task_report 不带 lease_id 且任务不存在：报 not_found、零报告请求', async () => {
    const getV3Task = vi.fn().mockResolvedValue({ kind: 'empty', status: 404, message: 'not found' })
    const reportV3Task = vi.fn()
    const { byName } = buildOptions({ getV3Task, reportV3Task })

    await expect(
      byName.get('echuan_task_report')!.execute(
        { task_id: 't_1', material_id: 'm_1' } as any,
        {} as any,
      ),
    ).rejects.toThrow(/任务不存在/)
    expect(reportV3Task).not.toHaveBeenCalled()
  })

  it('task_report 带 lease_id：行为不变，不额外查状态', async () => {
    const getV3Task = vi.fn()
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const { byName } = buildOptions({ getV3Task, reportV3Task })

    const result = await byName.get('echuan_task_report')!.execute(
      { task_id: 't_1', lease_id: 'l_1', material_id: 'm_1' } as any,
      {} as any,
    )

    expect(getV3Task).not.toHaveBeenCalled()
    expect(reportV3Task).toHaveBeenCalledWith({ task_id: 't_1', lease_id: 'l_1', material_id: 'm_1' })
    expect(result).toMatchObject({ kind: 'reported' })
    expect(result).not.toHaveProperty('resubmitted')
  })

  it('task_report 不带 lease_id + 注入 fetch：真实请求体没有 lease_id 键，返回按重交处理', async () => {
    const calls: Array<{ method: string; url: string; body: unknown }> = []
    const json = (body: unknown) => new Response(JSON.stringify(body), {
      status: 200,
      headers: { 'content-type': 'application/json' },
    })
    const fetchImpl = async (url: string, init: RequestInit = {}) => {
      calls.push({
        method: String(init.method ?? 'GET'),
        url,
        body: init.body === undefined ? undefined : JSON.parse(String(init.body)),
      })
      return json({ ...task, status: 'in_review' })
    }
    const client = createClient(
      resolveConfig({ baseUrl: 'http://platform.test:8720', actor: 'agent:echuan:test' }),
      { fetchImpl },
    )
    const { byName } = buildOptions(client as any)

    const result = await byName.get('echuan_task_report')!.execute(
      { task_id: 't_1', material_id: 'm_1' } as any,
      {} as any,
    )

    expect(calls.map(call => call.method + ' ' + call.url.split('?')[0])).toEqual([
      'GET http://platform.test:8720/v1/tasks',
      'POST http://platform.test:8720/v1/tasks/report',
    ])
    const reportCall = calls[1]!
    expect(reportCall.body).toEqual({ task_id: 't_1', material_id: 'm_1' })
    expect(Object.keys(reportCall.body as Record<string, unknown>)).not.toContain('lease_id')
    expect(result).toMatchObject({ kind: 'reported', resubmitted: true, task: { status: 'in_review' } })
    expect(String((result as any).text)).toContain('审核中重交')
  })

  it('task_report 的 lease_id 参数改为可选，参数面一条不少', () => {
    const { byName } = buildOptions({})
    const tool = byName.get('echuan_task_report')!
    const parameters = tool.parameters as {
      properties?: Record<string, { type?: string }>
      required?: string[]
    }
    expect(Object.keys(parameters.properties ?? {})).toEqual([
      'task_id', 'lease_id', 'material_id', 'summary_md', 'material_title', 'brief_md', 'brief_title',
    ])
    expect(parameters.properties?.lease_id?.type).toBe('string')
    expect(parameters.required).toEqual(['task_id'])
  })

  it('report 本地拒只写「未发报告请求」：状态查询那一次 GET 确实发过', async () => {
    const { byName } = buildOptions({})
    const description = byName.get('echuan_task_report')!.description
    expect(description).toContain('不再发报告请求')
    expect(description).not.toContain('不发任何请求')
    expect(description).not.toContain('零请求')

    const getV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_progress' }))
    const reportV3Task = vi.fn()
    const flagged = buildOptions({ getV3Task, reportV3Task })

    await expect(
      flagged.byName.get('echuan_task_report')!.execute(
        { task_id: 't_1', material_id: 'm_1' } as any,
        {} as any,
      ),
    ).rejects.toThrow(/未发报告请求/)
    expect(getV3Task).toHaveBeenCalledTimes(1)
    expect(reportV3Task).not.toHaveBeenCalled()
  })

  it('task_update 回显的下一步写清新口径：审核中可改，in_progress 与终态 409', async () => {
    const updateV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const { byName } = buildOptions({ updateV3Task })

    const { text } = await runAndRender(byName, 'echuan_task_update', { id: 't_1', title: '改后的标题' })

    expect(text).toContain('`pending` / `ready` / `in_review` 可改')
    expect(text).toContain('`in_progress` 与终态')
    expect(text).toContain('409')
    expect(text).not.toContain('已领取的任务平台不允许改')
    expect(text).not.toContain('需走返工')
  })

  it('task_update 文案改为 pending / ready / in_review 可改，参数面不变', () => {
    const { byName } = buildOptions({})
    const tool = byName.get('echuan_task_update')!
    expect(tool.description).toContain('pending / ready / in_review 可改')
    expect(tool.description).toContain('in_progress 与终态')
    expect(tool.description).not.toContain('未领取')
    const parameters = tool.parameters as { properties?: Record<string, unknown> }
    expect(Object.keys(parameters.properties ?? {})).toEqual(
      ['id', 'title', 'description_md', 'context_md', 'priority'],
    )
  })

  it('task_report 的返回值是无损 JSON：不含 undefined 键（dsh 会做 JSON 快照）', async () => {
    // 回归：没带简报时曾返回 `brief_error: undefined`，dsh 侧快照判非无损，
    // 整次调用被报成 invalid output（value is not lossless JSON），而交付其实已经成功。
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const { byName } = buildOptions({ reportV3Task, createV3Material: vi.fn(), getV3Task: vi.fn() })

    const result = await byName.get('echuan_task_report')!.execute(
      { task_id: 't_1', lease_id: 'l_1', material_id: 'm_1' } as any,
      {} as any,
    )

    expect(hasUndefinedKey(result)).toBe(false)
    expect(JSON.parse(JSON.stringify(result))).toStrictEqual(result)
  })

  it('task_report 传 summary_md 时先建 material，再上报', async () => {
    const getV3Task = vi.fn().mockResolvedValue(ok(task))
    const createV3Material = vi.fn().mockResolvedValue(
      ok({ material_id: 'm_new', kind: 'report', version: 1, title: '实现接口' }),
    )
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const { byName } = buildOptions({ getV3Task, createV3Material, reportV3Task })

    await byName.get('echuan_task_report')!.execute(
      { task_id: 't_1', lease_id: 'l_1', summary_md: '## 改了什么' } as any,
      {} as any,
    )
    expect(createV3Material).toHaveBeenCalledWith({
      kind: 'report',
      title: '实现接口',
      body_md: '## 改了什么',
    })
    expect(reportV3Task).toHaveBeenCalledWith({ task_id: 't_1', lease_id: 'l_1', material_id: 'm_new' })
  })

  it('task_report 带 brief_md 时创建 context 资料并挂到项目', async () => {
    const getV3Task = vi.fn().mockResolvedValue(ok(task))
    const createV3Material = vi.fn()
      .mockResolvedValueOnce(ok({ material_id: 'm_out', kind: 'report', version: 1, title: '实现接口' }))
      .mockResolvedValueOnce(ok({ material_id: 'm_brief', kind: 'context', version: 1, title: '实现接口 · 决策简报' }))
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const attachV3 = vi.fn().mockResolvedValue(
      ok({ id: 1, material_id: 2, role: 'input', sort_no: 0, create_time: 't' }),
    )
    const { byName } = buildOptions({ getV3Task, createV3Material, reportV3Task, attachV3 })

    const result = await byName.get('echuan_task_report')!.execute(
      { task_id: 't_1', lease_id: 'l_1', summary_md: '# 交付', brief_md: '## 结论\n做。' } as any,
      {} as any,
    )

    expect(createV3Material).toHaveBeenNthCalledWith(2, {
      kind: 'context',
      title: '实现接口 · 决策简报',
      body_md: '## 结论\n做。',
      source_material_id: 'm_out',
    })
    expect(attachV3).toHaveBeenCalledWith({
      task_id: 't_1',
      material_id: 'm_brief',
      role: 'output',
    })
    expect(result).toMatchObject({ kind: 'reported', brief_material_id: 'm_brief' })
    expect(String((result as any).text)).toContain('m_brief')
  })

  it('简报提交失败不回滚交付，只在回显里报错', async () => {
    const getV3Task = vi.fn().mockResolvedValue(ok(task))
    const createV3Material = vi.fn()
      .mockResolvedValueOnce(ok({ material_id: 'm_out', kind: 'report', version: 1, title: '实现接口' }))
      .mockRejectedValueOnce(new Error('registry down'))
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const attachV3 = vi.fn()
    const { byName } = buildOptions({ getV3Task, createV3Material, reportV3Task, attachV3 })

    const result = await byName.get('echuan_task_report')!.execute(
      { task_id: 't_1', lease_id: 'l_1', summary_md: '# 交付', brief_md: '## 结论\n做。' } as any,
      {} as any,
    )

    expect(reportV3Task).toHaveBeenCalled()
    expect(attachV3).not.toHaveBeenCalled()
    expect(result).toMatchObject({ kind: 'reported', brief_error: 'registry down' })
    expect(String((result as any).text)).toContain('registry down')
  })

  it('task_attach 校验 role 并调用 attach', async () => {
    const attachV3 = vi.fn().mockResolvedValue(
      ok({ id: 1, material_id: 2, role: 'output', sort_no: 0, create_time: 't' }),
    )
    const { byName } = buildOptions({ attachV3 })

    await byName.get('echuan_task_attach')!.execute(
      { task_id: 't_1', material_id: 'm_1', role: 'output' } as any,
      {} as any,
    )
    expect(attachV3).toHaveBeenCalledWith({
      project_id: undefined,
      task_id: 't_1',
      material_id: 'm_1',
      role: 'output',
      sort_no: undefined,
    })

    await expect(
      byName.get('echuan_task_attach')!.execute(
        { task_id: 't_1', material_id: 'm_1', role: 'nope' } as any,
        {} as any,
      ),
    ).rejects.toThrow(/role/)
  })

  it('project_close 透传 force；project_reopen 调 reopen', async () => {
    const closeV3Project = vi.fn().mockResolvedValue({ kind: 'empty', status: 204, message: 'closed' })
    const reopenV3Project = vi.fn().mockResolvedValue({ kind: 'empty', status: 204, message: 'reopened' })
    const { byName } = buildOptions({ closeV3Project, reopenV3Project })

    await byName.get('echuan_project_close')!.execute({ id: 'APP-1', force: true } as any, {} as any)
    expect(closeV3Project).toHaveBeenCalledWith({ id: 'APP-1', force: true })

    await byName.get('echuan_project_reopen')!.execute({ id: 'APP-1' } as any, {} as any)
    expect(reopenV3Project).toHaveBeenCalledWith({ id: 'APP-1' })
  })
})

/* ------------------------------------------------------------------ *
 * V3 工具面渲染：成功路径必须有可读文本（issue #65）
 *
 * 这一组断言是此前缺失的防线：`tests/v3-tools.spec.ts` 里 `grep -c render` 为 0，
 * 所以「execute 返回了契约 JSON、render 却渲染成空串」可以全绿地漏过去。
 * 每个用例都走 execute → output.render 的真实路径，断言最终喂给模型的那段文本。
 * ------------------------------------------------------------------ */

const project: V3Project = {
  project_id: 'ECHUAN-2',
  product_id: 'ECHUAN',
  seq_no: 2,
  name: '修复 kit V3 工具面渲染',
  context_md: '项目上下文：issue #65 根因证据与验收口径。',
  status: 'open',
  create_time: '2026-11-18T00:00:00.000Z',
  update_time: '2026-11-18T01:00:00.000Z',
}

const product = {
  product_id: 'ECHUAN',
  id: 'ECHUAN',
  name: '驿传',
  git_url: 'https://github.com/Casper-Mars/echuan',
  license: 'MIT',
  project_count: 2,
}

/* ------------------------------------------------------------------ *
 * echuan_product_update：改产品（issue #207）
 *
 * 决策 D2：参数校验全部交平台——id 不走 requireText（空 id 也照发，由平台 400 判定）；
 * body 只装调用方真的传了的键，`product_id` 不开放（平台会 400 is immutable）。
 * 本地只在两种「回包不可核对」时抛错：平台 204、回包缺 product_id。
 * ------------------------------------------------------------------ */

describe('echuan_product_update：改产品（issue #207）', () => {
  const updated = {
    ...product,
    description: '驿传平台',
    update_time: '2026-11-30T00:00:00.000Z',
  }

  it('参数 5 项、全部不 required、不开放 product_id', () => {
    const { byName } = buildOptions({})
    const tool = byName.get('echuan_product_update')!
    const parameters = tool.parameters as {
      properties?: Record<string, { type?: string; required?: boolean }>
    }

    expect(Object.keys(parameters.properties ?? {})).toEqual(['id', 'name', 'git_url', 'description', 'license'])
    for (const [key, schema] of Object.entries(parameters.properties ?? {})) {
      expect(schema.required, `参数 ${key} 不应被标成 required`).not.toBe(true)
    }
    expect(parameters.properties).not.toHaveProperty('product_id')
    expect(tool.description).toContain('product_id')
  })

  it('空 id 不本地拦：updateProduct 仍被调用 1 次（由平台 400 id is required 判定）', async () => {
    const updateProduct = vi.fn().mockResolvedValue(ok(updated))
    const { byName } = buildOptions({ updateProduct })

    const { value } = await runAndRender(byName, 'echuan_product_update', { id: '', name: '新名字' })

    expect(updateProduct).toHaveBeenCalledTimes(1)
    expect(updateProduct).toHaveBeenCalledWith({ id: '', name: '新名字' })
    expect(value).toMatchObject({ kind: 'product_updated' })
  })

  it('完全不传 id 也照发一次（id 落空串，不抛本地校验错）', async () => {
    const updateProduct = vi.fn().mockResolvedValue(ok(updated))
    const { byName } = buildOptions({ updateProduct })

    await runAndRender(byName, 'echuan_product_update', { name: '新名字' })

    expect(updateProduct).toHaveBeenCalledTimes(1)
    expect(updateProduct).toHaveBeenCalledWith({ id: '', name: '新名字' })
  })

  it('只发传入的键：没传的字段不进 body，硬塞 product_id 也不会外发', async () => {
    const updateProduct = vi.fn().mockResolvedValue(ok(updated))
    const { byName } = buildOptions({ updateProduct })

    await runAndRender(byName, 'echuan_product_update', {
      id: 'ECHUAN',
      license: 'Apache-2.0',
      product_id: 'HACK',
    })

    expect(updateProduct).toHaveBeenCalledTimes(1)
    // product_id 不在工具参数里：调用方硬塞也只会被忽略，不会进 PATCH body。
    expect(updateProduct).toHaveBeenCalledWith({ id: 'ECHUAN', license: 'Apache-2.0' })
  })

  it('成功：规范值含 product_id，文本回显编号 / 名称 / 仓库 / 许可 / 描述 / 项目数 / 更新时间', async () => {
    const updateProduct = vi.fn().mockResolvedValue(ok(updated))
    const { byName } = buildOptions({ updateProduct })

    const { value, text } = await runAndRender(byName, 'echuan_product_update', {
      id: 'ECHUAN',
      name: '驿传',
    })

    expect(value).toMatchObject({ kind: 'product_updated', product_id: 'ECHUAN' })
    expect(text.split('\n')[0]).toBe('✅ 产品已更新：ECHUAN')
    expect(text).toContain('- product_id：ECHUAN')
    expect(text).toContain('- 名称：驿传')
    expect(text).toContain('- 仓库：https://github.com/Casper-Mars/echuan')
    expect(text).toContain('- 许可：MIT')
    expect(text).toContain('- 描述：驿传平台')
    expect(text).toContain('- 项目数：2')
    expect(text).toContain('- 更新时间：2026-11-30T00:00:00.000Z')
  })

  it('回包缺字段时渲染「无」，无 project_count / update_time 时不写这两行', async () => {
    const updateProduct = vi.fn().mockResolvedValue(ok({ product_id: 'ECHUAN' }))
    const { byName } = buildOptions({ updateProduct })

    const { text } = await runAndRender(byName, 'echuan_product_update', { id: 'ECHUAN', name: 'x' })

    expect(text.split('\n')[0]).toBe('✅ 产品已更新：ECHUAN')
    expect(text).toContain('- 名称：无')
    expect(text).toContain('- 仓库：无')
    expect(text).toContain('- 许可：无')
    expect(text).toContain('- 描述：无')
    expect(text).not.toContain('- 项目数：')
    expect(text).not.toContain('- 更新时间：')
  })

  it('平台 204 → 本地报 unexpected_empty，不猜结果、不重试', async () => {
    const updateProduct = vi.fn().mockResolvedValue({ kind: 'empty', status: 204, message: 'no content' })
    const { byName } = buildOptions({ updateProduct })

    await expect(
      byName.get('echuan_product_update')!.execute({ id: 'ECHUAN', name: '新名字' } as any, {} as any),
    ).rejects.toThrow(/204/)
    expect(updateProduct).toHaveBeenCalledTimes(1)
  })

  it('回包缺 product_id → 本地报错，不返回无编号的规范值', async () => {
    const updateProduct = vi.fn().mockResolvedValue(ok({ name: '新名字' }))
    const { byName } = buildOptions({ updateProduct })

    await expect(
      byName.get('echuan_product_update')!.execute({ id: 'ECHUAN', name: '新名字' } as any, {} as any),
    ).rejects.toThrow(/product_id/)
  })

  it('平台 400（product_id is immutable）透传 code 与平台事实，只发一次请求', async () => {
    const updateProduct = vi.fn().mockRejectedValue(
      new EchuanApiError({
        code: 'invalid_argument',
        status: 400,
        message: '产品 ECHUAN 的修改被平台拒绝：product_id is immutable。',
        platformMessage: 'product "ECHUAN" patch rejected',
        hint: '下一步：product_id 不可改，改其他字段。',
        details: [{ field: 'product_id', reason: 'is immutable' }],
      }),
    )
    const { byName } = buildOptions({ updateProduct })

    await expect(
      byName.get('echuan_product_update')!.execute({ id: 'ECHUAN', name: '新名字' } as any, {} as any),
    ).rejects.toThrow(/is immutable/)
    expect(updateProduct).toHaveBeenCalledTimes(1)
  })
})

/** 走真实路径：execute 拿规范值，再用该工具的 `output.render` 渲染成模型可见文本。 */
async function runAndRender(
  byName: Map<string, any>,
  name: string,
  args: Record<string, unknown> = {},
): Promise<{ value: unknown; text: string }> {
  const tool = byName.get(name)
  expect(tool, `工具 ${name} 不存在`).toBeDefined()
  expect(typeof tool!.output?.render, `工具 ${name} 没有 render`).toBe('function')
  const value = await tool!.execute(args as any, {} as any)
  const blocks = tool!.output.render(args, value as any) as Array<{ type: string; text?: string }>
  const text = blocks
    .filter(block => block.type === 'text')
    .map(block => block.text ?? '')
    .join('\n')
  return { value, text }
}

describe('V3 读工具：成功即非空中文文本', () => {
  it('product_list 渲染条目数与每条 product_id / name / git_url', async () => {
    const listProducts = vi.fn().mockResolvedValue(ok({ items: [product] }))
    const { byName } = buildOptions({ listProducts })

    const { value, text } = await runAndRender(byName, 'echuan_product_list')

    expect(value).toMatchObject({ text: expect.any(String) })
    expect(text).not.toBe('')
    expect(text).toContain('产品共 1 个')
    expect(text).toContain('ECHUAN')
    expect(text).toContain('驿传')
    expect(text).toContain('https://github.com/Casper-Mars/echuan')
  })

  it('product_list 空集给明确中文提示，不是空串', async () => {
    const listProducts = vi.fn().mockResolvedValue(ok({ items: [] }))
    const { byName } = buildOptions({ listProducts })

    const { text } = await runAndRender(byName, 'echuan_product_list')
    expect(text).toContain('当前没有产品')
  })

  it('product_list 带 id（平台回单个详情）也能渲染', async () => {
    const listProducts = vi.fn().mockResolvedValue(ok(product))
    const { byName } = buildOptions({ listProducts })

    const { text } = await runAndRender(byName, 'echuan_product_list', { id: 'ECHUAN' })
    expect(text).toContain('产品共 1 个')
    expect(text).toContain('ECHUAN')
  })

  it('读工具成功输出只给数据：不注入「下一步」这类工作流建议', async () => {
    const listProducts = vi.fn().mockResolvedValue(ok({ items: [product] }))
    const listV3Projects = vi.fn().mockResolvedValue(ok({ items: [project] }))
    const listV3Tasks = vi.fn().mockResolvedValue(ok({ items: [task] }))
    const { byName } = buildOptions({ listProducts, listV3Projects, listV3Tasks })

    for (const name of ['echuan_product_list', 'echuan_project_list', 'echuan_task_list']) {
      const { text } = await runAndRender(byName, name)
      expect(text).not.toContain('下一步')
    }
  })

  it('project_list 渲染项目编号 / 名称 / 状态，空集有提示', async () => {
    const listV3Projects = vi
      .fn()
      .mockResolvedValueOnce(ok({ items: [project] }))
      .mockResolvedValueOnce(ok({ items: [] }))
    const { byName } = buildOptions({ listV3Projects })

    const { text } = await runAndRender(byName, 'echuan_project_list')
    expect(text).toContain('项目共 1 个')
    expect(text).toContain('ECHUAN-2')
    expect(text).toContain('修复 kit V3 工具面渲染')
    expect(text).toContain('进行中（open）')

    const { text: emptyText } = await runAndRender(byName, 'echuan_project_list')
    expect(emptyText).toContain('当前没有项目')
  })

  it('project_list schema 暴露 product_id，描述写明倒序与「更早一页」语义', () => {
    const { byName } = buildOptions({})
    const tool = byName.get('echuan_project_list')!

    const parameters = tool.parameters as { properties?: Record<string, { type?: string }> }
    expect(Object.keys(parameters.properties ?? {})).toEqual(
      expect.arrayContaining(['product_id', 'status', 'after_id', 'limit']),
    )
    expect(parameters.properties?.product_id?.type).toBe('string')

    expect(tool.description).toContain('倒序')
    expect(tool.description).toContain('更早一页')
    expect(tool.description).toContain('product_id')
  })

  it('project_list 把 product_id 透传给 listV3Projects（不传时不带该参数）', async () => {
    const listV3Projects = vi.fn().mockResolvedValue(ok({ items: [project] }))
    const { byName } = buildOptions({ listV3Projects })

    await runAndRender(byName, 'echuan_project_list', { product_id: 'echuan' })
    expect(listV3Projects.mock.calls[0]![0]).toMatchObject({ product_id: 'echuan' })

    await runAndRender(byName, 'echuan_project_list')
    expect(listV3Projects.mock.calls[1]![0]).not.toHaveProperty('product_id')
  })

  it('task_list 渲染任务编号 / 状态，空集有提示', async () => {
    const listV3Tasks = vi
      .fn()
      .mockResolvedValueOnce(ok({ items: [task, { ...task, task_id: 't_2', status: 'in_progress', lease_id: 'l_9' }] }))
      .mockResolvedValueOnce(ok({ items: [] }))
    const { byName } = buildOptions({ listV3Tasks })

    const { text } = await runAndRender(byName, 'echuan_task_list', { project_id: 'ECHUAN-2' })
    expect(text).toContain('任务共 2 个')
    expect(text).toContain('t_1')
    expect(text).toContain('待领取（ready）')
    expect(text).toContain('进行中（in_progress）')
    expect(text).toContain('lease_id=l_9')

    const { text: emptyText } = await runAndRender(byName, 'echuan_task_list', { project_id: 'ECHUAN-2' })
    expect(emptyText).toContain('当前没有任务')
  })

  it('inbox 渲染待办条目与状态，空集有提示', async () => {
    const getV3Inbox = vi
      .fn()
      .mockResolvedValueOnce(ok({ items: [{ ...task, status: 'in_review' }] }))
      .mockResolvedValueOnce(ok({ items: [] }))
    const { byName } = buildOptions({ getV3Inbox })

    const { text } = await runAndRender(byName, 'echuan_inbox')
    expect(text).toContain('待办共 1 条')
    expect(text).toContain('t_1')
    expect(text).toContain('待验收（in_review）')

    const { text: emptyText } = await runAndRender(byName, 'echuan_inbox')
    expect(emptyText).toContain('当前没有待处理项')
  })

  it('task_get 渲染正文与租约', async () => {
    const getV3Task = vi.fn().mockResolvedValue(ok({ ...task, lease_id: 'l_1', lease_until: '2026-11-18T02:00:00.000Z' }))
    const { byName } = buildOptions({ getV3Task })

    const { text } = await runAndRender(byName, 'echuan_task_get', { id: 't_1' })
    expect(text).toContain('任务 t_1：实现接口')
    expect(text).toContain('任务正文')
    expect(text).toContain('描述')
    expect(text).toContain('lease_id=l_1')
  })

  // 「先查状态再决定怎么交」的入口：审核中的卡已无租约，下一步必须指向不带 lease_id 的重交，
  // 否则 agent 会照着「需要 task_id + lease_id」去吃 409 lease_lost。
  it('task_get 的下一步按状态分流：in_review 指向无租约重交，in_progress 仍要 lease_id', async () => {
    const getV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review', lease_id: null, lease_until: null }))
    const { byName } = buildOptions({ getV3Task })

    const { text } = await runAndRender(byName, 'echuan_task_get', { id: 't_1' })
    expect(text).toContain('待验收（in_review）')
    expect(text).toContain('这张卡在审核中（已无租约），要补交就重交')
    expect(text).toContain('`echuan_task_report` **不带** `lease_id`')
    expect(text).toContain('不消耗 attempt')
    expect(text).not.toContain('需要 task_id + lease_id')

    const getV3TaskInProgress = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_progress', lease_id: 'l_1' }))
    const { byName: byName2 } = buildOptions({ getV3Task: getV3TaskInProgress })
    const { text: text2 } = await runAndRender(byName2, 'echuan_task_get', { id: 't_1' })
    expect(text2).toContain('进行中（in_progress）')
    expect(text2).toContain('下一步：交付用 `echuan_task_report`（需要 task_id + lease_id）')
    expect(text2).not.toContain('要补交就重交')

    // 其它状态按今天口径（不编造「无租约重交」的入口）。
    const getV3TaskReady = vi.fn().mockResolvedValue(ok({ ...task, status: 'ready' }))
    const { byName: byName3 } = buildOptions({ getV3Task: getV3TaskReady })
    const { text: text3 } = await runAndRender(byName3, 'echuan_task_get', { id: 't_1' })
    expect(text3).toContain('下一步：交付用 `echuan_task_report`（需要 task_id + lease_id）')
    expect(text3).toContain('同项目其它卡用 `echuan_task_list` 看。')
  })

  it('project_get 渲染项目上下文', async () => {
    const getV3Project = vi.fn().mockResolvedValue(ok(project))
    const { byName } = buildOptions({ getV3Project })

    const { text } = await runAndRender(byName, 'echuan_project_get', { id: 'ECHUAN-2' })
    expect(text).toContain('项目 ECHUAN-2：修复 kit V3 工具面渲染')
    expect(text).toContain('项目上下文')
    expect(text).toContain('issue #65 根因证据与验收口径')
  })

  it('material_get 渲染资料元信息与正文', async () => {
    const getMaterials = vi.fn().mockResolvedValue(ok({
      content: '# 交付说明\n\n已修复渲染。',
      contentType: 'text/markdown; charset=utf-8',
      etag: '"abc"',
      materialId: 'm_1',
      materialVersion: 3,
    }))
    const { byName } = buildOptions({ getMaterials })

    const { text } = await runAndRender(byName, 'echuan_material_get', { id: 'm_1' })
    expect(text).toContain('资料 m_1')
    expect(text).toContain('已修复渲染')
  })
})


/**
 * `GET /v1/flow` 的回包（配置 scheme 3，方案 §6.2：两段 kinds[] + stages[]）。
 *
 * 冗余字段是**故意**留的：渲染只取两段里该给模型的那几项，
 * `source` / `fingerprint` / 每条的 `material` 之外的配置细节一律不出现。
 */
const flow = {
  default: false,
  source: '/etc/echuan/echuan.yaml',
  scheme: 3,
  fingerprint: 'a1b2c3d4e5f6',
  kinds: [
    { id: 1, name: 'requirement', label: '需求', material: 'requirement', platform: false },
    { id: 2, name: 'design', label: '方案', material: 'design', platform: false },
    { id: 3, name: 'breakdown', label: '拆解', material: 'plan', platform: false },
    { id: 4, name: 'dev', label: '开发', material: 'report', platform: false },
    { id: 5, name: 'orchestrate', label: '编排', material: 'report', platform: true },
    { id: 6, name: 'settle', label: '结算', material: 'report', platform: true },
  ],
  stages: [
    { id: 1, name: 'requirement', label: '需求', closing: false, kinds: ['requirement'] },
    { id: 2, name: 'design', label: '方案', closing: false, kinds: ['design', 'breakdown'] },
    { id: 3, name: 'dev', label: '开发', closing: true, kinds: ['dev'] },
  ],
}

/** 阶段行（`GET /v1/stages`，方案 §6.3）：结算结果就记在这里。 */
const settledStage = {
  stage_id: 'ps_01ABC',
  key: 'requirement',
  label: '需求',
  ordinal: 1,
  status: 'open',
  kinds: [{ id: 1, name: 'requirement', label: '需求', material: 'requirement' }],
  handoff_md: '## 需求已定稿\n- 目标：把工作项协议接进 dsh',
  issues: [
    { stage: 'design', detail: '方案要交代 scheme 3 的兼容判定' },
    { stage: 'dev', detail: '缺一个阶段行的只读工具' },
  ],
  settled_at: '2026-11-30T02:00:00.000Z',
  settled_by: 'human:owner',
  decided_by: null,
  done_at: null,
  open_tasks: 2,
  done_tasks: 1,
  settling_task_id: null,
  last_settle_task_id: 't_settle1',
}

describe('echuan_stage_list：配置两段（类型目录 + 阶段序列）', () => {
  it('两段都渲染：kinds[] 标出平台类型，stages[] 给白名单与顺序', async () => {
    const getV3Flow = vi.fn().mockResolvedValue(ok(flow))
    const { byName } = buildOptions({ getV3Flow })

    const { value, text } = await runAndRender(byName, 'echuan_stage_list')

    // 无入参：一次调用、零参。
    expect(getV3Flow).toHaveBeenCalledTimes(1)
    expect(getV3Flow.mock.calls[0]).toEqual([])
    expect(value).toMatchObject({ text: expect.any(String) })

    const lines = text.split('\n')
    expect(lines[0]).toBe('任务类型（共 6 个；建任务只能填 platform=false 的 name）')
    expect(text).toContain('- [1] requirement｜label=需求｜素材类型=requirement')
    // 平台类型必须被标出来，否则模型会拿它去建任务。
    expect(text).toContain('- [5] orchestrate｜label=编排｜素材类型=report｜平台类型（不能手工建）')
    expect(text).toContain('- [6] settle｜label=结算｜素材类型=report｜平台类型（不能手工建）')

    expect(text).toContain('阶段（共 3 个；按此顺序执行，一个项目同时只有一个 open）')
    expect(text).toContain('- #1 requirement｜label=需求｜白名单：requirement')
    expect(text).toContain('- #2 design｜label=方案｜白名单：design, breakdown')
    expect(text).toContain('- #3 dev｜label=开发｜白名单：dev｜最后阶段')

    // 运维字段不进模型视野。
    expect(text).not.toContain('/etc/echuan/echuan.yaml')
    expect(text).not.toContain('a1b2c3d4e5f6')
  })

  it('label 与 name 相同时不重复输出（只写 name）', async () => {
    const getV3Flow = vi.fn().mockResolvedValue(ok({
      scheme: 3,
      kinds: [{ id: 4, name: 'dev', label: 'dev', material: 'report', platform: false }],
      stages: [{ id: 3, name: 'dev', label: 'dev', closing: true, kinds: ['dev'] }],
    }))
    const { byName } = buildOptions({ getV3Flow })

    const { text } = await runAndRender(byName, 'echuan_stage_list')
    expect(text).toContain('- [4] dev｜素材类型=report')
    expect(text).toContain('- #3 dev｜白名单：dev｜最后阶段')
    expect(text).not.toContain('label=dev')
  })

  it('白名单为空的阶段写「白名单：空」，不渲染空串', async () => {
    const getV3Flow = vi.fn().mockResolvedValue(ok({
      scheme: 3,
      kinds: [{ id: 1, name: 'requirement', label: '需求', material: 'requirement', platform: false }],
      stages: [{ id: 1, name: 'intake', label: '立项', closing: true, kinds: [] }],
    }))
    const { byName } = buildOptions({ getV3Flow })

    const { text } = await runAndRender(byName, 'echuan_stage_list')
    expect(text).toContain('- #1 intake｜label=立项｜白名单：空｜最后阶段')
  })

  // issue #221：平台侧 scheme 升到 4（PR #219 只加了任务类型级 skipReview，回包形状没变），
  // kit 曾按 scheme === 3 严格相等判定，把所有 echuan 工具打成 incompatible_platform。
  it('scheme=4 的真实回包（形状与 3 一致）→ 正常渲染两段，不抛错', async () => {
    const getV3Flow = vi.fn().mockResolvedValue(ok({ ...flow, scheme: 4 }))
    const { byName } = buildOptions({ getV3Flow })

    const { text } = await runAndRender(byName, 'echuan_stage_list')

    // 段一在首行：scheme 4 是已验证版本，不该在段一之前插提示行。
    expect(text.split('\n')[0]).toBe('任务类型（共 6 个；建任务只能填 platform=false 的 name）')
    expect(text).toContain('- [1] requirement｜label=需求｜素材类型=requirement')
    expect(text).toContain('- [5] orchestrate｜label=编排｜素材类型=report｜平台类型（不能手工建）')
    expect(text).toContain('阶段（共 3 个；按此顺序执行，一个项目同时只有一个 open）')
    expect(text).toContain('- #1 requirement｜label=需求｜白名单：requirement')
    expect(text).toContain('- #3 dev｜label=开发｜白名单：dev｜最后阶段')
    expect(text).not.toContain('高于本 kit 验证过')
  })

  it('scheme=5 的回包 → 按形状放行，输出带提示行且两段照常渲染', async () => {
    const getV3Flow = vi.fn().mockResolvedValue(ok({ ...flow, scheme: 5 }))
    const { byName } = buildOptions({ getV3Flow })

    const { text } = await runAndRender(byName, 'echuan_stage_list')

    // 提示要在段一之前，并说清 scheme 号与「没验证过、按形状放行」。
    const noticeIndex = text.indexOf('高于本 kit 验证过')
    expect(noticeIndex).toBeGreaterThan(-1)
    expect(noticeIndex).toBeLessThan(text.indexOf('任务类型（共 6 个'))
    expect(text).toContain('scheme=5')
    expect(text).toContain('按回包形状判定放行')
    expect(text).toContain('任务类型（共 6 个')
    expect(text).toContain('阶段（共 3 个')
  })

  it('无入参、在 READ_TOOL_NAMES 里，描述写明两段配置', () => {
    const { byName } = buildOptions({})
    const tool = byName.get('echuan_stage_list')!

    expect(Object.keys((tool.parameters as any).properties ?? {})).toEqual([])
    expect(tool.description).toContain('任务类型')
    expect(tool.description).toContain('阶段')
    expect(READ_TOOL_NAMES).toContain('echuan_stage_list')
  })

  it('平台 500 / 网络错误 / 非 JSON 都抛错，不回落成空清单', async () => {
    const failures = [
      new EchuanApiError({
        code: 'internal',
        status: 500,
        message: '平台返回 500：内部错误。',
        platformMessage: 'internal error',
        hint: '下一步：稍后重试。',
        details: [],
      }),
      new EchuanNetworkError(12),
      new EchuanClientError('invalid_response', '平台返回 200，但响应体不是合法 JSON（无 requestId）。'),
    ]

    for (const failure of failures) {
      const { byName } = buildOptions({ getV3Flow: vi.fn().mockRejectedValue(failure) })
      const tool = byName.get('echuan_stage_list')!
      await expect(tool.execute({} as any, {} as any)).rejects.toThrow(failure.message)
    }
  })
})

describe('echuan_stage_list：不兼容平台必须显式报错，不静默降级（0.9.0 起，方案 §10.2 R2）', () => {
  const cases: Array<[string, unknown]> = [
    ['scheme=2 的老回包（只有 stages[]，带 description）', {
      default: false,
      source: '/etc/echuan/echuan.yaml',
      scheme: 2,
      fingerprint: 'ffff',
      stages: [{ id: 1, name: 'requirement', label: '需求', description: '把需求写成验收标准' }],
    }],
    ['回包没有 scheme 字段', {
      stages: [{ id: 1, name: 'requirement', label: '需求', description: 'x' }],
    }],
    ['scheme=3 但缺 kinds[] 段', {
      scheme: 3,
      stages: [{ id: 1, name: 'requirement', label: '需求', closing: true, kinds: ['requirement'] }],
    }],
    ['scheme=3 但缺 stages[] 段', {
      scheme: 3,
      kinds: [{ id: 1, name: 'requirement', label: '需求', material: 'requirement', platform: false }],
    }],
    ['kinds[] 条目缺 platform 标记', {
      scheme: 3,
      kinds: [{ id: 1, name: 'requirement', label: '需求', material: 'requirement' }],
      stages: [{ id: 1, name: 'requirement', label: '需求', closing: true, kinds: ['requirement'] }],
    }],
    // 放行新 scheme 不等于放松形状校验：scheme 4 缺 kinds[] 条目字段照旧报错。
    ['scheme=4 但 kinds[] 条目缺 platform 标记', {
      scheme: 4,
      kinds: [{ id: 1, name: 'requirement', label: '需求', material: 'requirement' }],
      stages: [{ id: 1, name: 'requirement', label: '需求', closing: true, kinds: ['requirement'] }],
    }],
  ]

  for (const [label, payload] of cases) {
    it(`${label} → incompatible_platform 且不建会话`, async () => {
      const getV3Flow = vi.fn().mockResolvedValue(ok(payload))
      const { byName } = buildOptions({ getV3Flow })

      const tool = byName.get('echuan_stage_list')!
      await expect(tool.execute({} as any, {} as any)).rejects.toThrow(/incompatible_platform/)
      await expect(tool.execute({} as any, {} as any)).rejects.toThrow(/不兼容/)

      const message = await tool.execute({} as any, {} as any).then(
        () => '',
        (error: unknown) => (error as Error).message,
      )
      // 报错里必须给出可执行的下一步，而不是只说「形状不对」；且不再写死 kit 版本号。
      expect(message).toMatch(/scheme ≥ 3/)
      expect(message).not.toContain('kit 0.9.0')
      expect(getV3Flow).toHaveBeenCalled()
    })
  }

  it('scheme=3 但两段都是空数组 → 同样报错（空配置不是「能用的流程」）', async () => {
    const getV3Flow = vi.fn().mockResolvedValue(ok({ scheme: 3, kinds: [], stages: [] }))
    const { byName } = buildOptions({ getV3Flow })
    await expect(byName.get('echuan_stage_list')!.execute({} as any, {} as any))
      .rejects.toThrow(/incompatible_platform/)
  })
})

describe('echuan_project_stage_list：阶段行只读（结算结果在阶段上）', () => {
  it('按 project_id 列阶段：交接事项、问题清单、结算时间、结算在跑都渲染', async () => {
    const listV3Stages = vi.fn().mockResolvedValue(ok({ items: [settledStage, { ...settledStage, stage_id: 'ps_02DEF', key: 'design', label: '方案', ordinal: 2, status: 'pending', handoff_md: '', issues: [], settled_at: null, last_settle_task_id: null, settling_task_id: 't_settle2' }] }))
    const { byName } = buildOptions({ listV3Stages })

    const { value, text } = await runAndRender(byName, 'echuan_project_stage_list', { project_id: 'ECHUAN-1' })

    expect(listV3Stages).toHaveBeenCalledWith({ project_id: 'ECHUAN-1' })
    expect(value).toMatchObject({ text: expect.any(String) })
    expect(text).toContain('阶段共 2 个（结算结果记在阶段行上）')
    expect(text).toContain('- ps_01ABC｜#1｜需求｜key=requirement｜进行中（open）')
    expect(text).toContain('  - 任务：未完成 2 个／已完成 1 个')
    expect(text).toContain('  - 结算时间：2026-11-30T02:00:00.000Z（派出人 human:owner）')
    expect(text).toContain('  - 交接事项：')
    expect(text).toContain('需求已定稿')
    expect(text).toContain('  - 问题清单（2 条）：')
    expect(text).toContain('    - [design] 方案要交代 scheme 3 的兼容判定')
    expect(text).toContain('  - 上次结算任务：t_settle1')
    // 未结算的阶段说清楚，不让模型以为「没数据 = 出错」。
    expect(text).toContain('  - 结算：尚未结算（handoff_md 为空，推进按钮应置灰）')
    expect(text).toContain('  - 结算在跑：t_settle2（未终态，重新结算会复用它）')
  })

  it('按 id 取单个阶段（平台回裸对象，不是 {items}）', async () => {
    const listV3Stages = vi.fn().mockResolvedValue(ok(settledStage))
    const { byName } = buildOptions({ listV3Stages })

    const { text } = await runAndRender(byName, 'echuan_project_stage_list', { id: 'ps_01ABC' })
    expect(listV3Stages).toHaveBeenCalledWith({ id: 'ps_01ABC' })
    expect(text).toContain('阶段共 1 个')
  })

  it('id 与 project_id 都没给 → 本地拒绝，零请求', async () => {
    const listV3Stages = vi.fn()
    const { byName } = buildOptions({ listV3Stages })

    await expect(byName.get('echuan_project_stage_list')!.execute({} as any, {} as any))
      .rejects.toThrow(/id 与 project_id 必须给一个/)
    expect(listV3Stages).not.toHaveBeenCalled()
  })

  it('空清单给明确提示，不返回空串', async () => {
    const listV3Stages = vi.fn().mockResolvedValue(ok({ items: [] }))
    const { byName } = buildOptions({ listV3Stages })
    const { text } = await runAndRender(byName, 'echuan_project_stage_list', { project_id: 'ECHUAN-1' })
    expect(text).toBe('当前没有阶段行（0 个）。')
  })

  it('在 READ_TOOL_NAMES 里（只读，随 readonly 子路径发布）', () => {
    expect(READ_TOOL_NAMES).toContain('echuan_project_stage_list')
  })
})

describe('echuan_task_create：平台类型本地拒绝（0.9.0，方案 §4.3）', () => {
  for (const kind of ['orchestrate', 'settle', '编排', '结算', '5', '6']) {
    it(`kind=${kind} → platform_kind 且零请求`, async () => {
      const createV3Task = vi.fn()
      const { byName } = buildOptions({ createV3Task })

      await expect(
        byName.get('echuan_task_create')!.execute(
          { project_id: 'ECHUAN-1', kind, title: '试图手工建平台任务' } as any,
          {} as any,
        ),
      ).rejects.toThrow(/平台任务类型/)
      expect(createV3Task).not.toHaveBeenCalled()
    })
  }

  it('业务类型照常建卡（拒绝只针对两个平台类型）', async () => {
    const createV3Task = vi.fn().mockResolvedValue(ok({ ...task, task_id: 't_new' }))
    const { byName } = buildOptions({ createV3Task })

    await runAndRender(byName, 'echuan_task_create', { project_id: 'ECHUAN-1', kind: 'dev', title: '实现' })
    expect(createV3Task).toHaveBeenCalledTimes(1)
    expect(createV3Task.mock.calls[0]![0]).toMatchObject({ kind: 'dev' })
  })

  it('工具描述里说明哪些 name 不能建', () => {
    const { byName } = buildOptions({})
    const description = byName.get('echuan_task_create')!.description
    expect(description).toContain('orchestrate')
    expect(description).toContain('settle')
  })
})

describe('任务渲染带所属阶段与平台类型徽标（0.9.0，方案 §10.2）', () => {
  const stagedTask = {
    ...task,
    project_stage_id: 'ps_01ABC',
    stage_key: 'dev',
    stage_label: '开发',
  }

  it('任务详情：所属阶段三个字段 + 平台类型徽标', async () => {
    const getV3Task = vi.fn().mockResolvedValue(ok({ ...stagedTask, kind: 'settle', stage_key: 'requirement', stage_label: '需求' }))
    const { byName } = buildOptions({ getV3Task })

    const { text } = await runAndRender(byName, 'echuan_task_get', { id: 't_1' })
    expect(text).toContain('- 所属阶段：需求｜key=requirement｜ps_01ABC')
    expect(text).toContain('- 类别：settle（结算）｜平台类型（不能手工建）')
  })

  it('任务列表：每条带阶段与徽标；没有阶段字段的卡不编造', async () => {
    const listV3Tasks = vi.fn().mockResolvedValue(ok({
      items: [stagedTask, { ...task, task_id: 't_2', project_stage_id: null }],
    }))
    const { byName } = buildOptions({ listV3Tasks })

    const { text } = await runAndRender(byName, 'echuan_task_list', { project_id: 'ECHUAN-1' })
    const lines = text.split('\n')
    expect(lines[0]).toBe('任务共 2 个')
    expect(lines[1]).toContain('｜阶段：开发｜key=dev｜ps_01ABC｜')
    expect(lines[2]).not.toContain('｜阶段：')
  })
})

describe('V3 写工具：成功即带关键编号的确认文本', () => {
  it('claim 成功文本含 task_id 与 lease_id（issue #65 危害最高的一条）', async () => {
    const claimV3Task = vi.fn().mockResolvedValue(ok({
      ...task,
      status: 'in_progress',
      lease_id: 'l_01ABC',
      lease_until: '2026-11-18T02:00:00.000Z',
    }))
    const { byName } = buildOptions({ claimV3Task })

    const { value, text } = await runAndRender(byName, 'echuan_task_claim', { kind: 'dev' })
    expect(value).toMatchObject({ kind: 'claimed', task: { task_id: 't_1' } })
    expect(text).not.toBe('')
    expect(text).toContain('task_id：t_1')
    expect(text).toContain('lease_id：l_01ABC')
  })

  it('claim 按平台真实 envelope 回包（{ task, inputs }）取 task_id / lease_id', async () => {
    // 形状取自 internal/api/v3_handlers.go:486 v3ClaimResponse
    const envelope = {
      task: { ...task, status: 'in_progress', lease_id: 'l_env', lease_until: '2026-11-18T02:00:00.000Z' },
      project: { project_id: 'ECHUAN-2', name: '修复 #65', context_md: 'ctx' },
      product: { product_id: 'ECHUAN', name: '驿传', git_url: 'https://github.com/Casper-Mars/echuan' },
      inputs: [{ material_id: 'm_plan', title: '方案', kind: 'design', role: 'input' }],
      upstream: [],
      has_downstream_dev: false,
    }
    const claimV3Task = vi.fn().mockResolvedValue(ok(envelope))
    const { byName } = buildOptions({ claimV3Task })

    const { value, text } = await runAndRender(byName, 'echuan_task_claim', { kind: 'dev' })
    expect(value).toMatchObject({ kind: 'claimed', task: { task_id: 't_1', lease_id: 'l_env' } })
    expect(text).toContain('task_id：t_1')
    expect(text).toContain('lease_id：l_env')
    expect(text).toContain('material_id=m_plan')
  })

  it('claim 的 no_work 分支仍然可读', async () => {
    const claimV3Task = vi.fn().mockResolvedValue({ kind: 'empty', status: 204, message: 'no work' })
    const { byName } = buildOptions({ claimV3Task })

    const { text } = await runAndRender(byName, 'echuan_task_claim', { kind: 'dev' })
    expect(text).toContain('当前无活')
  })

  it('task_report 成功文本含 material_id 与任务编号', async () => {
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const { byName } = buildOptions({ reportV3Task, createV3Material: vi.fn() })

    const { text } = await runAndRender(byName, 'echuan_task_report', {
      task_id: 't_1',
      lease_id: 'l_1',
      material_id: 'm_1',
    })
    expect(text).not.toBe('')
    expect(text).toContain('task_id：t_1')
    expect(text).toContain('material_id：m_1')
    expect(text).toContain('待验收（in_review）')
  })

  // issue #221：免审类型（flow.kinds[].skipReview: true）交付时平台直接记 done，
  // 标题再写「转入待验收」就会和回包状态打架。
  it('task_report 在 status=done（免审类型）下不回显「待验收」', async () => {
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'done' }))
    const { byName } = buildOptions({ reportV3Task, createV3Material: vi.fn() })

    const { text } = await runAndRender(byName, 'echuan_task_report', {
      task_id: 't_1',
      lease_id: 'l_1',
      material_id: 'm_1',
    })
    expect(text).toContain('任务已完成（该类型免审，平台直接归档）')
    expect(text).toContain('已完成（done）')
    expect(text).toContain('skipReview')
    // 不能出现「待验收」这个待办语义：标题不回「转入待验收」，下一步也不让人等验收结论。
    // （下一步原文是「无需等待验收」，字面上含「待验收」三个字，所以按整句断言。）
    expect(text).not.toContain('任务转入待验收')
    expect(text).not.toContain('等待平台验收结论')
    expect(text).toContain('无需等待验收')
  })

  it('task_report 在 status=in_review 下保持「转入待验收」文案', async () => {
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...task, status: 'in_review' }))
    const { byName } = buildOptions({ reportV3Task, createV3Material: vi.fn() })

    const { text } = await runAndRender(byName, 'echuan_task_report', {
      task_id: 't_1',
      lease_id: 'l_1',
      material_id: 'm_1',
    })
    expect(text).toContain('报告已提交，任务转入待验收')
    expect(text).toContain('下一步：等待平台验收结论')
    expect(text).not.toContain('skipReview')
  })

  it('task_create 成功文本回显新任务编号', async () => {
    const createV3Task = vi.fn().mockResolvedValue(ok({ ...task, task_id: 't_new', project_id: 'ECHUAN-2' }))
    const { byName } = buildOptions({ createV3Task })

    const { text } = await runAndRender(byName, 'echuan_task_create', {
      project_id: 'ECHUAN-2',
      kind: 'dev',
      title: '实现接口',
    })
    expect(text).toContain('t_new')
    expect(text).toContain('ECHUAN-2')
  })

  it('product_create 成功文本回显 product_id 与仓库地址', async () => {
    const createProduct = vi.fn().mockResolvedValue(ok(product))
    const { byName } = buildOptions({ createProduct })

    const { text } = await runAndRender(byName, 'echuan_product_create', {
      product_id: 'ECHUAN',
      name: '驿传',
      git_url: 'https://github.com/Casper-Mars/echuan',
    })
    expect(text).toContain('product_id：ECHUAN')
    expect(text).toContain('https://github.com/Casper-Mars/echuan')
  })

  it('project_create / project_close / project_reopen 都有确认文本', async () => {
    const createV3Project = vi.fn().mockResolvedValue(ok(project))
    const closeV3Project = vi.fn().mockResolvedValue({ kind: 'empty', status: 204, message: 'closed' })
    const reopenV3Project = vi.fn().mockResolvedValue({ kind: 'empty', status: 204, message: 'reopened' })
    const { byName } = buildOptions({ createV3Project, closeV3Project, reopenV3Project })

    const created = await runAndRender(byName, 'echuan_project_create', { product_id: 'ECHUAN', name: '新项目' })
    expect(created.text).toContain('project_id：ECHUAN-2')

    const closed = await runAndRender(byName, 'echuan_project_close', { id: 'ECHUAN-2', force: false })
    expect(closed.text).toContain('项目已关闭：ECHUAN-2')

    const reopened = await runAndRender(byName, 'echuan_project_reopen', { id: 'ECHUAN-2' })
    expect(reopened.text).toContain('项目已重开：ECHUAN-2')
  })

  it('project_create 透传 start_stage（issue #209 A-1），缺省不发明字段', async () => {
    const createV3Project = vi.fn().mockResolvedValue(ok(project))
    const { byName } = buildOptions({ createV3Project })

    await runAndRender(byName, 'echuan_project_create', {
      product_id: 'ECHUAN',
      name: '中间起步',
      start_stage: 'delivery',
    })
    expect(createV3Project).toHaveBeenCalledWith({
      product_id: 'ECHUAN',
      name: '中间起步',
      context_md: undefined,
      start_stage: 'delivery',
    })

    // 不传就是 undefined：工具层不替调用方补一个 start_stage（语义是「从第一阶段起步」）。
    await runAndRender(byName, 'echuan_project_create', { product_id: 'ECHUAN', name: '全量' })
    expect(createV3Project).toHaveBeenLastCalledWith({
      product_id: 'ECHUAN',
      name: '全量',
      context_md: undefined,
      start_stage: undefined,
    })
  })

  it('project_create 的 tasks 是嵌套参数：schema 里能描述数组内对象、对象内数组', () => {
    const { byName } = buildOptions({})
    const parameters = byName.get('echuan_project_create')!.parameters as any

    expect(Object.keys(parameters.properties)).toEqual(
      ['product_id', 'name', 'context_md', 'start_stage', 'tasks'],
    )
    const tasks = parameters.properties.tasks
    expect(tasks.type).toBe('array')
    expect(tasks.required).not.toBe(true)
    expect(tasks.items.type).toBe('object')
    expect(Object.keys(tasks.items.properties)).toEqual([
      'kind', 'title', 'task_id', 'parent_task_id', 'description_md', 'context_md',
      'priority', 'max_attempts', 'depends_on', 'attachments',
    ])
    // kind / title 必填，其余可选；attachments 不是必填。
    expect(tasks.items.required).toEqual(['kind', 'title'])
    expect(tasks.items.properties.depends_on).toEqual({ type: 'array', items: { type: 'string' } })

    const attachments = tasks.items.properties.attachments
    expect(attachments.type).toBe('array')
    expect(attachments.items.type).toBe('object')
    expect(Object.keys(attachments.items.properties)).toEqual(['material_id', 'role', 'sort_no'])
    expect(attachments.items.required).toEqual(['material_id'])
  })

  it('project_create 透传 tasks：嵌套入参不被 schema 挡下，发出去的就是调用方给的', async () => {
    const createV3Project = vi.fn().mockResolvedValue(ok(project))
    const { byName } = buildOptions({ createV3Project })

    // 与 api/openapi.yaml 的例子同形：两个任务、两个附件（一个给 sort_no，一个不给）。
    const tasks = [
      {
        task_id: 't_sol_design',
        kind: 'design',
        title: '出登录改造方案',
        description_md: '写清接口约定与迁移步骤。',
        priority: 1,
        attachments: [
          { material_id: 'AGRDMDRSXYCNSG3RH2C6QOV5DY', role: 'input', sort_no: 0 },
          { material_id: 'AGRDMDRSXYCNSG3RH2C6QOV5DZ', role: 'input' },
        ],
      },
      {
        task_id: 't_sol_breakdown',
        kind: 'breakdown',
        title: '拆解登录接口任务',
        depends_on: ['t_sol_design'],
        max_attempts: 3,
      },
    ]

    await runAndRender(byName, 'echuan_project_create', {
      product_id: 'ECHUAN',
      name: '登录改造',
      start_stage: 'solution',
      tasks,
    })

    expect(createV3Project).toHaveBeenCalledTimes(1)
    const sent = createV3Project.mock.calls[0]![0]
    expect(sent).toStrictEqual({
      product_id: 'ECHUAN',
      name: '登录改造',
      context_md: undefined,
      start_stage: 'solution',
      tasks,
    })
    // 深比较之外再按字节核一次：工具层不改写调用方给的嵌套值。
    expect(JSON.stringify(sent.tasks)).toBe(JSON.stringify(tasks))
  })

  it('project_create 的 tasks 为空数组 / 不传：都不算「有任务」，落 undefined', async () => {
    const createV3Project = vi.fn().mockResolvedValue(ok(project))
    const { byName } = buildOptions({ createV3Project })

    await runAndRender(byName, 'echuan_project_create', {
      product_id: 'ECHUAN',
      name: '空任务',
      tasks: [],
    })
    expect(createV3Project).toHaveBeenLastCalledWith({
      product_id: 'ECHUAN',
      name: '空任务',
      context_md: undefined,
      start_stage: undefined,
      tasks: undefined,
    })

    await runAndRender(byName, 'echuan_project_create', { product_id: 'ECHUAN', name: '不传 tasks' })
    expect(createV3Project).toHaveBeenLastCalledWith({
      product_id: 'ECHUAN',
      name: '不传 tasks',
      context_md: undefined,
      start_stage: undefined,
      tasks: undefined,
    })
  })

  it('project_create 透传 attachments：material_id / role / sort_no 原样，缺省不发明 sort_no', async () => {
    const createV3Project = vi.fn().mockResolvedValue(ok(project))
    const { byName } = buildOptions({ createV3Project })

    const attachments = [
      { material_id: 'AGRDMDRSXYCNSG3RH2C6QOV5DY', role: 'output', sort_no: 7 },
      { material_id: 'AGRDMDRSXYCNSG3RH2C6QOV5DZ', role: 'input' },
    ]
    await runAndRender(byName, 'echuan_project_create', {
      product_id: 'ECHUAN',
      name: '带附件',
      tasks: [{ kind: 'design', title: '出方案', attachments }],
    })

    const sent = createV3Project.mock.calls[0]![0]
    expect(sent.tasks).toHaveLength(1)
    expect(sent.tasks[0]!.attachments).toStrictEqual(attachments)
    expect(JSON.stringify(sent.tasks[0]!.attachments)).toBe(JSON.stringify(attachments))
    // 只有 material_id / role 的那一项，发出去也只有这两个键。
    expect(Object.keys(sent.tasks[0]!.attachments[1]!)).toEqual(['material_id', 'role'])
  })

  it('task_update / task_attach / task_renew 都有确认文本', async () => {
    const updateV3Task = vi.fn().mockResolvedValue(ok({ ...task, title: '改后的标题' }))
    const attachV3 = vi.fn().mockResolvedValue(
      ok({ id: 7, material_id: 'm_1', role: 'output', sort_no: 0, create_time: 't' }),
    )
    const renewV3Task = vi.fn().mockResolvedValue(ok({ lease_id: 'l_new', lease_until: '2026-11-18T03:00:00.000Z' }))
    const { byName } = buildOptions({ updateV3Task, attachV3, renewV3Task })

    const updated = await runAndRender(byName, 'echuan_task_update', { id: 't_1', title: '改后的标题' })
    expect(updated.text).toContain('task_id：t_1')
    expect(updated.text).toContain('改后的标题')

    const attached = await runAndRender(byName, 'echuan_task_attach', {
      task_id: 't_1',
      material_id: 'm_1',
      role: 'output',
    })
    expect(attached.text).toContain('material_id：m_1')
    expect(attached.text).toContain('任务 t_1')

    const renewed = await runAndRender(byName, 'echuan_task_renew', { task_id: 't_1', lease_id: 'l_1' })
    expect(renewed.text).toContain('新 lease_id：l_new')
    expect(renewed.text).toContain('t_1')
  })
})

describe('V3 渲染兜底：任何情况都不返回空串', () => {
  it('renderTextValue 对非 { text } 值退化为缩进 JSON', () => {
    const cases: unknown[] = [
      undefined,
      null,
      '',
      {},
      [],
      { items: [] },
      { kind: 'claimed', task: { task_id: 't_1' } },
      0,
      false,
    ]
    for (const value of cases) {
      const blocks = renderTextValue(value)
      const text = blocks.map(block => block.text).join('')
      expect(text, `兜底渲染对 ${JSON.stringify(value)} 返回了空串`).not.toBe('')
    }
  })

  it('兜底文本明确说出「这是原始 JSON」而不是空着', () => {
    const text = renderTextValue({ items: [{ task_id: 't_1' }] })
      .map(block => block.text)
      .join('')
    expect(text).toContain('JSON')
    expect(text).toContain('t_1')
  })

  it('21 个工具的 render 对空/异常规范值都不返回空串', () => {
    const { tools } = buildOptions({})
    const values: unknown[] = [undefined, null, {}, { items: [] }, '']
    for (const tool of tools) {
      for (const value of values) {
        const blocks = tool.output!.render({}, value as any) as Array<{ type: string; text?: string }>
        const text = blocks
          .filter(block => block.type === 'text')
          .map(block => block.text ?? '')
          .join('\n')
        expect(text, `工具 ${tool.name} 对 ${JSON.stringify(value)} 渲染成空串`).not.toBe('')
      }
    }
  })
})


describe('环节 name：词汇由平台裁决（0.7.0，ADR-0003 D7″）', () => {
  it('task_claim 接受平台流程里新增的环节 name，不再有本地白名单', async () => {
    const safetyTask: V3Task = {
      ...task,
      kind: '安全评审',
      kind_id: 5,
      kind_label: '安全评审',
      material_kind: 'report',
    }
    const claimV3Task = vi.fn().mockResolvedValue(ok(safetyTask))
    const { byName } = buildOptions({ claimV3Task })

    const claimed = await byName.get('echuan_task_claim')!.execute({ kind: '  安全评审  ' } as any, {} as any)

    // trim 后原样交给平台：平台按配置把 name 映射成 id，kit 不做词表比对。
    expect(claimV3Task).toHaveBeenCalledWith({ worker_id: 'w_1', kind: '安全评审' })
    expect(claimed).toMatchObject({ kind: 'claimed', task: { task_id: 't_1', kind: '安全评审' } })
  })

  it('task_claim 对不认识的 name 不本地拦截：请求照发，平台 400 的可用清单透传', async () => {
    const claimV3Task = vi.fn().mockRejectedValue(
      new Error('[invalid_argument] kind "deploy" 不是流程配置里的环节（可用环节: requirement(需求), dev(开发)）'),
    )
    const { byName } = buildOptions({ claimV3Task })

    await expect(
      byName.get('echuan_task_claim')!.execute({ kind: 'deploy' } as any, {} as any),
    ).rejects.toThrow(/可用环节/)
    expect(claimV3Task).toHaveBeenCalledWith({ worker_id: 'w_1', kind: 'deploy' })
  })

  it('task_claim 只拦形态：空 name 与超 32 字符在本地拒绝，零请求', async () => {
    const claimV3Task = vi.fn()
    const { byName } = buildOptions({ claimV3Task })

    await expect(
      byName.get('echuan_task_claim')!.execute({ kind: '   ' } as any, {} as any),
    ).rejects.toThrow(/kind 不能为空/)
    await expect(
      byName.get('echuan_task_claim')!.execute({ kind: 'a'.repeat(33) } as any, {} as any),
    ).rejects.toThrow(/32/)
    expect(claimV3Task).not.toHaveBeenCalled()
  })

  it('32 个字符的 name 放行，按码点计数（中文也算 1 个）', async () => {
    const name = '安'.repeat(32)
    const claimV3Task = vi.fn().mockResolvedValue(ok({ ...task, kind: name }))
    const { byName } = buildOptions({ claimV3Task })

    await byName.get('echuan_task_claim')!.execute({ kind: name } as any, {} as any)
    expect(claimV3Task).toHaveBeenCalledWith({ worker_id: 'w_1', kind: name })
  })

  it('task_create / task_list 的 kind 走同一套放宽规则', async () => {
    const createV3Task = vi.fn().mockResolvedValue(ok({ ...task, kind: 'safety_review' }))
    const listV3Tasks = vi.fn().mockResolvedValue(ok({ items: [] }))
    const { byName } = buildOptions({ createV3Task, listV3Tasks })

    await byName.get('echuan_task_create')!.execute(
      { project_id: 'APP-1', kind: 'safety_review', title: '安全评审' } as any,
      {} as any,
    )
    expect(createV3Task).toHaveBeenCalledWith(expect.objectContaining({ kind: 'safety_review' }))

    await byName.get('echuan_task_list')!.execute({ kind: 'safety_review' } as any, {} as any)
    expect(listV3Tasks).toHaveBeenCalledWith(expect.objectContaining({ kind: 'safety_review' }))
  })
})

describe('上报素材类别取平台 material_kind，不按 kind 本地猜（0.7.0，ADR-0003 D7″）', () => {
  /** 跑一次 task_report(summary_md)，返回它建 material 时用的 kind。 */
  async function materialKindOf(taskDTO: V3Task): Promise<string> {
    const getV3Task = vi.fn().mockResolvedValue(ok(taskDTO))
    const createV3Material = vi.fn().mockResolvedValue(
      ok({ material_id: 'm_new', kind: 'x', version: 1, title: '交付' }),
    )
    const reportV3Task = vi.fn().mockResolvedValue(ok({ ...taskDTO, status: 'in_review' }))
    const { byName } = buildOptions({ getV3Task, createV3Material, reportV3Task })

    await byName.get('echuan_task_report')!.execute(
      { task_id: 't_1', lease_id: 'l_1', summary_md: '交付正文' } as any,
      {} as any,
    )
    expect(reportV3Task).toHaveBeenCalled()
    return createV3Material.mock.calls[0]![0].kind as string
  }

  it('环节声明 material: plan → 上报 plan（不再按 kind 猜）', async () => {
    expect(await materialKindOf({ ...task, kind: 'review', material_kind: 'plan' })).toBe('plan')
  })

  it('material: report 的环节与改造前一致（0.6.10 的 dev 也落 report）', async () => {
    expect(await materialKindOf({ ...task, kind: 'dev', material_kind: 'report' })).toBe('report')
  })

  it('内置三个资料环节与改造前的本地映射逐一相同', async () => {
    expect(await materialKindOf({ ...task, kind: 'requirement', material_kind: 'requirement' }))
      .toBe('requirement')
    expect(await materialKindOf({ ...task, kind: 'design', material_kind: 'design' })).toBe('design')
    expect(await materialKindOf({ ...task, kind: 'breakdown', material_kind: 'plan' })).toBe('plan')
  })

  it('旧平台不带 material_kind（回滚期）→ 回落 report', async () => {
    expect(await materialKindOf({ ...task, kind: 'dev' })).toBe('report')
  })

  it('历史卡的环节已从配置删掉（material_kind 空串）→ 回落 report', async () => {
    expect(await materialKindOf({
      ...task,
      kind: 'kind(9)',
      kind_id: 9,
      kind_label: 'kind(9)',
      material_kind: '',
    })).toBe('report')
  })
})
