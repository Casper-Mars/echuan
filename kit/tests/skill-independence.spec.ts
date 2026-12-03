/**
 * 两份技能正文的**独立性检查**（回归保护 + 逻辑边界：L2）。
 *
 * 落的是方案 §6.2 的三条独立检查，判据全部对着真实正文跑，任一条越界即红：
 *
 * 1. **双向不互指**（§6.2 第 1 条）：新正文不得出现旧技能名，**旧正文也不得出现新技能名**。
 *    只查一份等于没查——两份是并列注册的独立资产，任一份点出对方名号，卸载 / 改名 / 裁剪
 *    时另一边就出现悬挂引用。
 * 2. **自足性**（§6.2 第 2 条）：两份正文都不得出现跨文指针（详见 / 参见 / 另见 / 见另一份 /
 *    见……技能|正文|文档）。命中要能定位到**是哪一份、哪一行**，否则改的人不知道去哪补。
 * 3. **重叠上限**（§6.2 第 3 条）：平台事实级重复逐条记账（一条事实算一条，同一事实在一份里
 *    说多遍仍算一条），每条给出归属——要么落在允许清单（任务类型谁建 / 状态谁改 / 白名单从哪查），
 *    要么写出方案原文的授权出处。整张表 / 整段规则复制是红线，用表头比对单独拦一次。
 *
 * 为什么值得长期回归：这些都是「删掉一句话才会复现」的约束——互指与跨文指针不会在任何运行期
 * 路径上报错，重复记账也会在后续编辑里悄悄失衡。所以断言之外还带一组**临时副本注入**用例
 * （写进系统临时目录，不碰交付树），证明这些断言真的会因注入而变红，而不是恒绿。
 */
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { afterAll, describe, expect, it } from 'vitest'

const here = path.dirname(fileURLToPath(import.meta.url))
const kitRoot = path.resolve(here, '..')

/**
 * 两份正文的登记表：本文件所有断言都从这张表取文件。
 *
 * 技能名按 token 拼出来：让本文件自身不出现完整技能名，避免「检索正文是否互指」的
 * 命令行 grep 误命中测试文件（与 skill-project-setup.spec.ts 同口径）。
 */
const TASK_SKILL_NAME = ['echuan', 'task', 'execution'].join('-')
const SETUP_SKILL_NAME = ['echuan', 'project', 'setup'].join('-')

interface Asset {
  /** 文件名：断言失败信息里的「是哪一份」。 */
  readonly label: string
  /** 相对 kit 根目录的路径。 */
  readonly rel: string
  /** 这份正文对应的技能名（用来查「另一份是否点了这个名字」）。 */
  readonly skillName: string
  /** 正文全文。 */
  readonly content: string
}

const TASK_ASSET: Asset = {
  label: 'echuan-task-execution.md',
  rel: 'src/assets/echuan-task-execution.md',
  skillName: TASK_SKILL_NAME,
  content: readFileSync(path.join(kitRoot, 'src/assets/echuan-task-execution.md'), 'utf8'),
}

const SETUP_ASSET: Asset = {
  label: 'echuan-project-setup.md',
  rel: 'src/assets/echuan-project-setup.md',
  skillName: SETUP_SKILL_NAME,
  content: readFileSync(path.join(kitRoot, 'src/assets/echuan-project-setup.md'), 'utf8'),
}

/** 新正文（本轮新增的那份），旧正文（首卡定稿、本卡一字不改的那份）。 */
const NEW_ASSET = SETUP_ASSET
const OLD_ASSET = TASK_ASSET

/** 两份正文，成对出现：单向检查在这张表上跑就会漏掉一份，所以断言两个方向各写一次。 */
const ASSETS: readonly Asset[] = [OLD_ASSET, NEW_ASSET]

/** 一处命中：行号（1 起）与命中片段。 */
interface Hit {
  readonly line: number
  readonly text: string
}

/** 跨文指针模式（方案 §6.2 第 2 条原文：详见 / 参见 / 见另一份 / 另一份技能，外加「见…技能|正文|文档」）。 */
const CROSS_REF = /详见|参见|另见|见另一份|见[^。\n]{0,10}(?:技能|正文|文档)/g

function forEachLine(content: string, visit: (text: string, line: number) => void): void {
  content.split('\n').forEach((text, index) => visit(text, index + 1))
}

/** 找跨文指针：逐行扫，命中带上行号。 */
function findCrossRefs(content: string): Hit[] {
  const hits: Hit[] = []
  forEachLine(content, (text, line) => {
    for (const match of text.matchAll(CROSS_REF)) hits.push({ line, text: match[0] })
  })
  return hits
}

/** 找一个固定串（技能名）的全部出现位置，带上行号。 */
function findName(content: string, name: string): Hit[] {
  const hits: Hit[] = []
  forEachLine(content, (text, line) => {
    let at = text.indexOf(name)
    while (at >= 0) {
      hits.push({ line, text: name })
      at = text.indexOf(name, at + Math.max(name.length, 1))
    }
  })
  return hits
}

/** 把命中定位成「哪一份 : 哪一行 : 命中了什么」，直接进断言消息。 */
function locate(label: string, hits: readonly Hit[]): string[] {
  return hits.map(hit => label + ':' + String(hit.line) + ': ' + hit.text)
}

/** 断言「没有命中」，失败时列出份与行。 */
function expectNone(label: string, hits: readonly Hit[], what: string): void {
  expect(locate(label, hits), label + ' 出现' + what).toEqual([])
}

/**
 * 在正文末尾追加一行，并算清这一行落在第几行。
 *
 * 末尾追加必须先 trimEnd：原正文本身以换行结尾，直接拼「换行 + 注入」会多出一行空行，
 * 断言算出的行号就会比真实行号小 1（上一轮就是这么红的）。
 */
function injectLine(content: string, line: string): { content: string; line: number } {
  const injected = content.trimEnd() + '\n' + line + '\n'
  // 注入行 = 原正文行数 + 1；原正文行数 = trimEnd 后按换行切出来的条数。
  return { content: injected, line: content.trimEnd().split('\n').length + 1 }
}

/** 临时副本目录，收尾时清掉。 */
const tempDirs: string[] = []

/**
 * 把一份**临时副本**写到系统临时目录（不进交付树），返回副本路径。
 *
 * 用途只有一个：证明断言会因注入而变红。卡片要求「只在临时副本里改」——旧正文是首卡定稿，
 * 任何一次为了验证而动的笔都属于越界，所以红线用例一律走副本。
 */
function writeTempCopy(label: string, content: string): string {
  const dir = mkdtempSync(path.join(tmpdir(), 'echuan-independence-'))
  tempDirs.push(dir)
  const file = path.join(dir, label)
  writeFileSync(file, content, 'utf8')
  return file
}

afterAll(() => {
  for (const dir of tempDirs) rmSync(dir, { recursive: true, force: true })
})

describe('双向不互指（方案 §6.2 第 1 条）', () => {
  it('登记表里恰好是两份正文，且都真的从磁盘读到了内容', () => {
    expect(ASSETS.map(asset => asset.label)).toEqual([TASK_ASSET.label, SETUP_ASSET.label])
    for (const asset of ASSETS) {
      expect(existsSync(path.join(kitRoot, asset.rel)), '缺正文：' + asset.rel).toBe(true)
      expect(asset.content.length, asset.label + ' 读成空了').toBeGreaterThan(1500)
    }
  })

  it('新正文不出现旧技能名', () => {
    expectNone(
      NEW_ASSET.label,
      findName(NEW_ASSET.content, OLD_ASSET.skillName),
      '旧技能名「' + OLD_ASSET.skillName + '」',
    )
  })

  it('旧正文不出现新技能名', () => {
    expectNone(
      OLD_ASSET.label,
      findName(OLD_ASSET.content, NEW_ASSET.skillName),
      '新技能名「' + NEW_ASSET.skillName + '」',
    )
  })

  it('两份各查一次：逐份过一遍两个方向，任一份点了对方都要红', () => {
    for (const asset of ASSETS) {
      const other = asset === NEW_ASSET ? OLD_ASSET : NEW_ASSET
      expectNone(asset.label, findName(asset.content, other.skillName), '「' + other.skillName + '」')
    }
  })
})

describe('自足性：两份正文都不出现跨文指针（方案 §6.2 第 2 条）', () => {
  it('新正文没有跨文指针', () => {
    expectNone(NEW_ASSET.label, findCrossRefs(NEW_ASSET.content), '跨文指针')
  })

  it('旧正文没有跨文指针', () => {
    expectNone(OLD_ASSET.label, findCrossRefs(OLD_ASSET.content), '跨文指针')
  })

  it('命中定位精确到份与行（不是只报「有跨文指针」）', () => {
    const sample = ['# 示例', '', '详见另一份技能正文。', '另见：另一份文档'].join('\n')
    expect(locate('示例.md', findCrossRefs(sample))).toEqual([
      '示例.md:3: 详见',
      '示例.md:4: 另见',
    ])
  })
})

describe('可证伪：注入临时副本后断言会变红', () => {
  it('新正文副本里塞一句跨文指针 → 自足性断言命中到份与行', () => {
    const injected = injectLine(NEW_ASSET.content, '（临时注入）详见另一份技能正文的 §3。')
    const copy = writeTempCopy(NEW_ASSET.label, injected.content)
    const hits = findCrossRefs(readFileSync(copy, 'utf8'))
    expect(locate(path.basename(copy), hits)).toEqual([path.basename(copy) + ':' + String(injected.line) + ': 详见'])
    expect(hits).toHaveLength(1)
    // 未注入的原件仍然干净：证明变红来自注入，不是断言本身恒红。
    expect(findCrossRefs(NEW_ASSET.content)).toEqual([])
  })

  it('旧正文副本里塞一句新技能名 → 双向不互指断言命中到份与行', () => {
    const injected = injectLine(OLD_ASSET.content, '（临时注入）' + NEW_ASSET.skillName + ' 有更细的写法。')
    const copy = writeTempCopy(OLD_ASSET.label, injected.content)
    const hits = findName(readFileSync(copy, 'utf8'), NEW_ASSET.skillName)
    expect(locate(path.basename(copy), hits)).toEqual([
      path.basename(copy) + ':' + String(injected.line) + ': ' + NEW_ASSET.skillName,
    ])
    expect(hits).toHaveLength(1)
    expect(findName(OLD_ASSET.content, NEW_ASSET.skillName)).toEqual([])
  })

  it('旧正文副本里塞一句跨文指针 → 自足性断言同样命中（AC2 双向都成立）', () => {
    const injected = injectLine(OLD_ASSET.content, '（临时注入）参见正文第 4 节的写法。')
    const copy = writeTempCopy(OLD_ASSET.label, injected.content)
    const hits = findCrossRefs(readFileSync(copy, 'utf8'))
    expect(locate(path.basename(copy), hits)).toEqual([path.basename(copy) + ':' + String(injected.line) + ': 参见'])
    expect(hits).toHaveLength(1)
    expect(findCrossRefs(OLD_ASSET.content)).toEqual([])
  })
})

/** 方案 §6.2 第 3 条的允许清单：只有这三类平台事实可以两份都写。 */
const ALLOWLIST = ['任务类型谁建', '状态谁改', '白名单从哪查'] as const

type Allowlist = (typeof ALLOWLIST)[number]

/** 一条「平台事实级重复」的记账：一条事实一行，同一事实在一份里说多遍仍算一条。 */
interface DuplicateFact {
  /** 事实编号，进断言消息用。 */
  readonly id: string
  /** 这条事实讲的是什么（计数粒度就是这一行）。 */
  readonly fact: string
  /** 归属：允许清单三项之一，或「清单外·方案授权」。 */
  readonly owner: Allowlist | '清单外·方案授权'
  /** 授权出处：允许清单项本身，或方案原文的小节号 + 原话。 */
  readonly source: string
  /** 新正文里的落点锚（任一命中即算这条事实在新正文里出现）。 */
  readonly inNew: readonly string[]
  /** 旧正文里的落点锚。 */
  readonly inOld: readonly string[]
}

/**
 * 逐段对照的台账（本卡 AC4 的结论表，人验收时读的就是这张）。
 *
 * 判定口径：
 * - 只算**平台事实级**重复（平台怎么派卡、白名单在哪、状态谁定这类），不把「需求 / 方案 /
 *   设计 / 结算」这类中文泛称算进来——它们指产物或动作，不是平台规则；
 * - 方案 §5 明令新正文必须写的判据本体（预置即取消开局兜底、一个项目只办一件事）与
 *   §5「用词边界」点名要写的平台事实（worker 声明决定谁能领），单独列「清单外·方案授权」；
 * - 规则表式段落（整张表、整段规则复制）不记账，直接判不合格——见下面的表头比对用例。
 */
const DUPLICATE_FACTS: readonly DuplicateFact[] = [
  {
    id: 'D1',
    fact: '查流程配置一次拿到任务类型清单 + 阶段序列，白名单按阶段给出（echuan_stage_list / GET /v1/flow）',
    owner: '白名单从哪查',
    source: '方案 §6.2.3 允许清单第 3 项；§6.1 重叠事实「阶段白名单」',
    inNew: ['每一段自带本段白名单', '白名单是**按阶段的**'],
    inOld: ['查白名单与阶段顺序用'],
  },
  {
    id: 'D2',
    fact: '建卡类型必须落在本段白名单里，越界平台拒绝（旧正文写 409 kind_not_in_stage）',
    owner: '白名单从哪查',
    source: '方案 §6.2.3 允许清单第 3 项（白名单规则的效力面）；§6.1 重叠事实「阶段白名单」',
    inNew: ['不在就是白建，平台会拒'],
    inOld: ['kind_not_in_stage'],
  },
  {
    id: 'D3',
    fact: '卡由声明了该类任务的 worker 领走（谁声明谁领，不是角色分工）',
    owner: '清单外·方案授权',
    source: '方案 §5「用词边界」：第 5 段只写平台事实（卡由声明了该类型的 worker 被派发；建卡的人不自己领）',
    inNew: ['卡由声明了该类任务的 worker 领走'],
    inOld: ['worker 心跳声明的'],
  },
  {
    id: 'D4',
    fact: '阶段进入时平台会自动派一张开局编排卡；建项目时预置了卡，该段就不再派这张兜底卡',
    owner: '清单外·方案授权',
    source: '方案 §5 段 5 判据本体：预置即取消该段的开局编排兜底（只对建项目时物化的那一段成立）',
    inNew: ['不再为该段的开局自动派'],
    inOld: ['阶段进入时'],
  },
  {
    id: 'D5',
    fact: '验收、阶段推进、阶段结算结论只由人产生，agent 不代办',
    owner: '状态谁改',
    source: '方案 §6.2.3 允许清单第 2 项；§6.1 重叠事实「状态只由平台产生」；§5 段 6 判据本体',
    inNew: ['只由人产生'],
    inOld: ['人的决定'],
  },
  {
    id: 'D6',
    fact: '一个项目 = 一次交付（多件事不挤进一个项目）',
    owner: '清单外·方案授权',
    source: '方案 §5 段 2 判据本体：一个项目只办一件事（口径：一次交付、一次验收、一个终点）',
    inNew: ['一个项目只办一件事'],
    inOld: ['一个项目=一次交付'],
  },
  {
    id: 'D7',
    fact: '当前阶段就是 status=open 的那一段（阶段行由平台物化，用 echuan_project_stage_list 查）',
    owner: '状态谁改',
    source: '方案 §6.1 重叠事实「状态只由平台产生」；新正文只在判断二「判断完做什么」里用它核对阶段行',
    inNew: ['status 为 open 的是哪一段'],
    inOld: ['status=open'],
  },
]

/** 台账里的锚在正文里有没有落点。 */
function anchorsPresent(asset: Asset, anchors: readonly string[]): boolean {
  return anchors.some(anchor => asset.content.includes(anchor))
}

describe('重叠上限：平台事实级重复逐条记账（方案 §6.2 第 3 条）', () => {
  it('允许清单就是方案定的三项，不多不少', () => {
    expect([...ALLOWLIST]).toEqual(['任务类型谁建', '状态谁改', '白名单从哪查'])
  })

  it('每条重复事实在两份正文里都确有落点（台账不写虚构条目）', () => {
    for (const row of DUPLICATE_FACTS) {
      expect(anchorsPresent(NEW_ASSET, row.inNew), row.id + ' 在新正文里没找到落点').toBe(true)
      expect(anchorsPresent(OLD_ASSET, row.inOld), row.id + ' 在旧正文里没找到落点').toBe(true)
    }
  })

  it('清单外的每一条都写得出方案原文的授权出处', () => {
    for (const row of DUPLICATE_FACTS) {
      if (row.owner === '清单外·方案授权') {
        expect(row.source, row.id + ' 缺授权出处').toMatch(/^方案 §/)
      } else {
        expect(ALLOWLIST as readonly string[]).toContain(row.owner)
        expect(row.source.trim().length).toBeGreaterThan(0)
      }
    }
  })

  it('没有整张规则表被复制：旧正文三张表的表头都不在新正文里', () => {
    const oldTableHeads = [
      '| kind | 交付物 | 说明 |',
      '| 类别 | 例子 | 谁建 | 能手工建吗 | 终态 |',
      '| 场景 | 动作 |',
    ]
    for (const head of oldTableHeads) {
      expect(NEW_ASSET.content.includes(head), '新正文复制了旧正文的规则表：' + head).toBe(false)
      expect(OLD_ASSET.content.includes(head), '旧正文自身应含这张表：' + head).toBe(true)
    }
  })

  it('反向也成立：新正文的速查表没有被搬进旧正文', () => {
    const newTableHead = '| 判断 | 先做的动作 | 判据 | 判错的样子 |'
    expect(OLD_ASSET.content.includes(newTableHead)).toBe(false)
    expect(NEW_ASSET.content.includes(newTableHead)).toBe(true)
  })
})
