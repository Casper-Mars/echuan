/**
 * 两份技能正文的**独立性检查**（回归保护 + 逻辑边界：L2）。
 *
 * 覆盖方案 §6.2 的三条独立检查，其中前两条是自动断言，第三条按方案原文只做格式校验与红线
 * smoke check：
 *
 * 1. **双向不互指**（§6.2 第 1 条）——自动断言。新正文不得出现旧技能名，旧正文也不得出现
 *    新技能名；只查一份等于没查。
 * 2. **自足性**（§6.2 第 2 条）——自动断言。两份正文都不得出现跨文指针，命中要能定位到
 *    「哪一份、哪一行」。正则与查找函数**只有一份实现**（helpers/independence.ts），
 *    skill-project-setup.spec.ts 共用它。
 *
 *    这里比方案原文查得宽一点：§6.2.2 只要求**新正文**自足，本文件也查旧正文。理由不是
 *    「只查一份等于没查」（那句是第 1 条互指论证），而是——旧正文已冻结、检查成本为零，而两份
 *    并列注册后读者读到哪一份在先并不确定，旧正文里出现跨文指针同样会挂空引用。放宽或删掉这条
 *    不会让任何既有判据变绿，所以保留。
 * 3. **重叠上限**（§6.2 第 3 条）——**上限判定不写成断言**：方案原文把它定为人工评审动作。
 *    但下面两块仍**随 vitest run 跑**，只是它们不裁定「是否超上限」：① 台账格式校验（每行归属
 *    必须落在允许清单三项或「清单外·方案授权」，清单外的行必须写出 §5 出处，字段非空）；
 *    ② 整张规则表复制的**红线 smoke check**（表头比对，只能拦整表搬运；整段非表格的规则复制
 *    仍归人判）。台账是供人验收读的记录。
 *
 * ## 口径与授权（写在文件里，不只在 PR 里）
 *
 * - **允许清单**就是方案 §6.2.3 括注的三类：任务类型谁建 / 状态谁改 / 白名单从哪查。
 * - 台账里 D3 / D4 / D6 属「清单外·方案 §5 判据本体授权」：分别是「worker 声明决定谁能领」
 *   （§5 用词边界）、「预置即取消该段开局兜底」（§5 段 5 判据本体）、「一个项目一次交付」
 *   （§5 段 2 判据本体）。本卡不可删——旧正文一字不改，重复的另一侧删不掉；删新正文这一侧
 *   等于拿掉该段的判据本体，卡片禁止用「压重复数」换掉判据。
 * - **两种口径的差别**：按方案括注的**类别**计，台账只用到 2 类（白名单从哪查 / 状态谁改），
 *   **未超上限**；按卡片原先「一条事实算一条」的**条数**口径计是 7 条，超过 3 条。本文件不替
 *   人裁定，两种口径都摆在这里，结论见 PR 评审记录。
 * - 计数口径：中文泛称（需求 / 方案 / 设计 / 结算）不计；同一事实在一份正文里说多遍只计一条。
 *
 * ## 可证伪
 *
 * 变异副本用例（系统临时目录，不碰交付树）调的是**同一个 expectNoHit**：真文件断言与副本红证据
 * 走同一条代码路径，不存在「只在副本上生效的另一套逻辑」。
 */
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { afterAll, describe, expect, it } from 'vitest'
import { ECHUAN_PROJECT_SETUP_SKILL_NAME, ECHUAN_SKILL_NAME } from '../src/skill.js'
import {
  NON_POINTER_PREFIX,
  crossRefPattern,
  expectNoHit,
  findCrossRefs,
  finderOf,
  formatHits,
  type TextAsset,
} from './helpers/independence.js'

const here = path.dirname(fileURLToPath(import.meta.url))
const kitRoot = path.resolve(here, '..')

/** 一份正文：文件名（断言里的「哪一份」）、相对路径、对应技能名、全文。 */
interface Asset extends TextAsset {
  /** 相对 kit 根目录的路径。 */
  readonly rel: string
  /** 这份正文对应的技能名（查「另一份是否点了这个名字」用）。 */
  readonly skillName: string
}

/**
 * 技能名从 src/skill.ts 取，不在测试里再写字面量：改名时这里自动跟着走，
 * 不会出现「检查的还是旧名」这种静默失效。
 */
const OLD_ASSET: Asset = {
  label: 'echuan-task-execution.md',
  rel: 'src/assets/echuan-task-execution.md',
  skillName: ECHUAN_SKILL_NAME,
  content: readFileSync(path.join(kitRoot, 'src/assets/echuan-task-execution.md'), 'utf8'),
}

const NEW_ASSET: Asset = {
  label: 'echuan-project-setup.md',
  rel: 'src/assets/echuan-project-setup.md',
  skillName: ECHUAN_PROJECT_SETUP_SKILL_NAME,
  content: readFileSync(path.join(kitRoot, 'src/assets/echuan-project-setup.md'), 'utf8'),
}

/** 两份正文：任一方向的检查都要在**两份**上各跑一次，只查一份记为不合格。 */
const ASSETS: readonly Asset[] = [OLD_ASSET, NEW_ASSET]

/** 临时副本目录，收尾时清掉。 */
const tempDirs: string[] = []

afterAll(() => {
  for (const dir of tempDirs) rmSync(dir, { recursive: true, force: true })
})

/**
 * 造一份**变异副本**：正文末尾追加一行，写进系统临时目录（不碰交付树），返回副本与注入行号。
 *
 * 末尾追加必须先 trimEnd：原正文本身以换行结尾，直接拼「换行 + 注入」会多出一行空行，
 * 行号会差 1（上一轮就是这么红的）。
 */
function mutantAsset(base: Asset, line: string): { asset: TextAsset; line: number } {
  const dir = mkdtempSync(path.join(tmpdir(), 'echuan-independence-'))
  tempDirs.push(dir)
  const content = base.content.trimEnd() + '\n' + line + '\n'
  const file = path.join(dir, base.label)
  writeFileSync(file, content, 'utf8')
  return {
    asset: { label: base.label, content: readFileSync(file, 'utf8') },
    line: base.content.trimEnd().split('\n').length + 1,
  }
}

/** 跑一个断言并取回它的失败消息（用来证明断言真的会抛，而不是恒绿）。 */
function thrownMessage(run: () => void): string {
  try {
    run()
  } catch (error) {
    return error instanceof Error ? error.message : String(error)
  }
  return ''
}

describe('双向不互指（方案 §6.2 第 1 条）', () => {
  it('两份正文都真的从磁盘读到了内容，且不是同一份文件', () => {
    // 不再写 existsSync：两份正文在模块顶层就 readFileSync 过了，文件缺失会是**收集期** ENOENT，
    // 用例体里的存在性断言永远走得到不到失败分支（上一版留了一条到不了的断言）。
    for (const asset of ASSETS) {
      expect(asset.content.length, asset.label + ' 读成空了').toBeGreaterThan(1500)
    }
    expect(OLD_ASSET.rel).not.toBe(NEW_ASSET.rel)
    expect(OLD_ASSET.content).not.toBe(NEW_ASSET.content)
  })

  it('新正文不出现旧技能名', () => {
    expectNoHit(NEW_ASSET, finderOf(OLD_ASSET.skillName), '旧技能名「' + OLD_ASSET.skillName + '」')
  })

  it('旧正文不出现新技能名', () => {
    expectNoHit(OLD_ASSET, finderOf(NEW_ASSET.skillName), '新技能名「' + NEW_ASSET.skillName + '」')
  })

  it('两份各查一次：逐份过一遍两个方向，任一份点了对方都要红', () => {
    for (const asset of ASSETS) {
      const other = asset === NEW_ASSET ? OLD_ASSET : NEW_ASSET
      expectNoHit(asset, finderOf(other.skillName), '「' + other.skillName + '」')
    }
  })
})

describe('自足性：两份正文都不出现跨文指针（方案 §6.2 第 2 条）', () => {
  it('新正文没有跨文指针', () => {
    expectNoHit(NEW_ASSET, findCrossRefs, '跨文指针')
  })

  it('旧正文没有跨文指针', () => {
    expectNoHit(OLD_ASSET, findCrossRefs, '跨文指针')
  })

  it('正则不误伤正常措辞，也不放过真指针（两条边界都钉住）', () => {
    // 放行：这三个都是构词里的「见」，不是跨文指针。
    const notPointers = ['按驳回意见改正文', '可见正文第 3 段', '这份意见文档先留着']
    for (const sample of notPointers) {
      expect(findCrossRefs(sample), '把正常措辞判成了跨文指针：' + sample).toEqual([])
    }
    // 拦下：显式指针词与语境式指针都要命中。
    const pointers = ['详见另一份技能正文', '参见正文第 4 节', '另见：另一份文档', '见另一份', '具体见正文第 3 段']
    for (const sample of pointers) {
      expect(findCrossRefs(sample).length, '漏掉了真跨文指针：' + sample).toBeGreaterThan(0)
    }
  })

  it('每次查找都拿新正则：共享一份带 /g 的正则会 fail-open', () => {
    // ① 带 /g 的正则有 lastIndex 状态：被 .test 推走之后，matchAll 从非零偏移起步，
    //    第一条命中被跳过——这就是「共享可变正则」的静默 fail-open。
    const poisoned = crossRefPattern()
    expect(poisoned.test('详见另一份技能正文')).toBe(true)
    expect([...'详见另一份技能正文'.matchAll(poisoned)]).toEqual([])
    // ② 工厂每次给新实例，findCrossRefs 只用自己的实例：同一段文本照常从第 1 行起命中。
    expect(crossRefPattern()).not.toBe(crossRefPattern())
    expect(findCrossRefs('详见另一份技能正文。\n详见另一份技能正文。').map(hit => hit.line)).toEqual([1, 2])
  })

  it('前字表只放单个汉字：混入正则元字符会静默变成区间或取反，这里拦住', () => {
    for (const char of NON_POINTER_PREFIX) {
      expect(char, '前字表里出现了非汉字字符（会污染字符类）：' + char).toMatch(/^[\u4e00-\u9fff]$/)
    }
    expect(NON_POINTER_PREFIX).not.toMatch(/[-^\]\\[(){}|?*+.\s]/)
  })

  it('命中定位精确到份与行（不是只报「有跨文指针」）', () => {
    const sample = ['# 示例', '', '详见另一份技能正文。', '另见：另一份文档'].join('\n')
    expect(formatHits('示例.md', findCrossRefs(sample))).toEqual(['示例.md:3: 详见', '示例.md:4: 另见'])
  })
})

describe('可证伪：变异副本上跑的是同一个断言函数', () => {
  it('新正文副本注入跨文指针 → expectNoHit 抛错并定位到份与行', () => {
    const mutant = mutantAsset(NEW_ASSET, '（变异副本）详见另一份技能正文的 §3。')
    const message = thrownMessage(() => expectNoHit(mutant.asset, findCrossRefs, '跨文指针'))
    expect(message, '注入后断言没有抛错（说明该断言恒绿）').toContain(
      NEW_ASSET.label + ':' + String(mutant.line) + ': 详见',
    )
    // 真文件那条断言仍然成立：变红来自注入，不是断言本身恒红。
    expectNoHit(NEW_ASSET, findCrossRefs, '跨文指针')
  })

  it('旧正文副本注入新技能名 → expectNoHit 抛错并定位到份与行', () => {
    const mutant = mutantAsset(OLD_ASSET, '（变异副本）' + NEW_ASSET.skillName + ' 有更细的写法。')
    const message = thrownMessage(() => expectNoHit(mutant.asset, finderOf(NEW_ASSET.skillName), '新技能名'))
    expect(message, '注入后断言没有抛错（说明该断言恒绿）').toContain(
      OLD_ASSET.label + ':' + String(mutant.line) + ': ' + NEW_ASSET.skillName,
    )
    expectNoHit(OLD_ASSET, finderOf(NEW_ASSET.skillName), '新技能名')
  })

  it('旧正文副本注入跨文指针 → expectNoHit 抛错（AC2 双向都有红证据）', () => {
    const mutant = mutantAsset(OLD_ASSET, '（变异副本）参见正文第 4 节的写法。')
    const message = thrownMessage(() => expectNoHit(mutant.asset, findCrossRefs, '跨文指针'))
    expect(message, '注入后断言没有抛错（说明该断言恒绿）').toContain(
      OLD_ASSET.label + ':' + String(mutant.line) + ': 参见',
    )
    expectNoHit(OLD_ASSET, findCrossRefs, '跨文指针')
  })
})

/** 方案 §6.2.3 括注的允许清单：只有这三类平台事实可以两份都写。 */
const ALLOWLIST = ['任务类型谁建', '状态谁改', '白名单从哪查'] as const

type Allowlist = (typeof ALLOWLIST)[number]

/** 清单外但由方案要求写的那些：必须逐条给出 §5 出处。 */
const OFFLIST = '清单外·方案授权'

/** 一条「平台事实级重复」的记账（**记录**，不参与文案锚定断言）。 */
interface DuplicateFact {
  /** 事实编号，人读台账时用。 */
  readonly id: string
  /** 这条事实讲的是什么（计数粒度就是这一行）。 */
  readonly fact: string
  /** 归属：允许清单三项之一，或「清单外·方案授权」。 */
  readonly owner: Allowlist | typeof OFFLIST
  /** 授权出处：允许清单项本身，或方案原文的小节号 + 原话。 */
  readonly source: string
  /** 人读的落点（新正文 / 旧正文行号），不参与断言。 */
  readonly where: string
}

/**
 * 逐段对照的台账（AC4 的结论表，人验收时读这张）。
 *
 * 上限是否超、要不要删减，按方案 §6.2.3 属**人工评审动作**；这里只保证台账格式自洽：
 * 每行有归属、有出处、有落点，清单外的行必须给出 §5 授权。
 */
const DUPLICATE_FACTS: readonly DuplicateFact[] = [
  {
    id: 'D1',
    fact: '查流程配置一次拿到任务类型清单 + 阶段序列，白名单按阶段给出（echuan_stage_list / GET /v1/flow）',
    owner: '白名单从哪查',
    source: '方案 §6.2.3 允许清单第 3 项；§6.1 重叠事实「阶段白名单」',
    where: '新正文 27、31（39/63/82/105/126/152 同句复述，只计一条）；旧正文 41',
  },
  {
    id: 'D2',
    fact: '建卡类型必须落在本段白名单里，越界平台拒绝（旧正文写 409 kind_not_in_stage）',
    owner: '白名单从哪查',
    source: '方案 §6.2.3 允许清单第 3 项（白名单规则的效力面）；§6.1 重叠事实「阶段白名单」',
    where: '新正文 126（112）；旧正文 32、43、167',
  },
  {
    id: 'D3',
    fact: '卡由声明了该类任务的 worker 领走（谁声明谁领，不是角色分工）',
    owner: OFFLIST,
    source: '方案 §5「用词边界」：第 5 段只写平台事实（卡由声明了该类型的 worker 被派发；建卡的人不自己领）',
    where: '新正文 138（131）；旧正文 23、48',
  },
  {
    id: 'D4',
    fact: '阶段进入时平台会自动派一张开局编排卡；建项目时预置了卡，该段就不再派这张兜底卡',
    owner: OFFLIST,
    source: '方案 §5 段 5 判据本体：预置即取消该段的开局编排兜底（只对建项目时物化的那一段成立）',
    where: '新正文 130、178；旧正文 48',
  },
  {
    id: 'D5',
    fact: '验收、阶段推进、阶段结算结论只由人产生，agent 不代办',
    owner: '状态谁改',
    source: '方案 §6.2.3 允许清单第 2 项；§6.1 重叠事实「状态只由平台产生」；§5 段 6 判据本体',
    where: '新正文 156、179（14）；旧正文 44、§9 门禁红线',
  },
  {
    id: 'D6',
    fact: '一个项目 = 一次交付（多件事不挤进一个项目）',
    owner: OFFLIST,
    source: '方案 §5 段 2 判据本体：一个项目只办一件事（口径：一次交付、一次验收、一个终点）',
    where: '新正文 68、175；旧正文 29',
  },
  {
    id: 'D7',
    fact: '当前阶段就是 status=open 的那一段（阶段行由平台物化，用 echuan_project_stage_list 查）',
    owner: '状态谁改',
    source: '方案 §6.1 重叠事实「状态只由平台产生」；新正文只在判断二「判断完做什么」里用它核对阶段行',
    where: '新正文 72；旧正文 31、42',
  },
]

describe('重叠上限台账（方案 §6.2 第 3 条：判定归人，格式归测试）', () => {
  it('台账格式：编号唯一、字段非空、归属只可能是允许清单三项或「清单外·方案授权」', () => {
    const ids = DUPLICATE_FACTS.map(row => row.id)
    expect(new Set(ids).size, '台账编号重复：' + ids.join(',')).toBe(DUPLICATE_FACTS.length)
    for (const row of DUPLICATE_FACTS) {
      for (const [field, value] of [
        ['id', row.id],
        ['fact', row.fact],
        ['source', row.source],
        ['where', row.where],
      ] as const) {
        expect(value.trim(), row.id + ' 的 ' + field + ' 为空').not.toBe('')
      }
      expect([...ALLOWLIST, OFFLIST] as readonly string[], row.id + ' 的归属不在允许清单里').toContain(row.owner)
    }
  })

  it('清单外的每一条都写得出方案 §5 的授权出处', () => {
    const offlist = DUPLICATE_FACTS.filter(row => row.owner === OFFLIST)
    expect(offlist.length, '台账里没有清单外条目时这条检查是空转').toBeGreaterThan(0)
    for (const row of offlist) {
      expect(row.source, row.id + ' 属清单外但没有 §5 授权出处').toContain('§5')
    }
  })

  // 上限是否超、要不要删减——按方案 §6.2.3 属人工评审动作，测试不裁定，也不写 todo 占位
  // （todo 会被读成「有一条没跑」，反而像门禁缺口）。
})

/** 旧正文的三张规则表表头（整表搬运是红线）。 */
const OLD_TABLE_HEADS = [
  '| kind | 交付物 | 说明 |',
  '| 类别 | 例子 | 谁建 | 能手工建吗 | 终态 |',
  '| 场景 | 动作 |',
]

/** 新正文一页速查的表头。 */
const NEW_TABLE_HEAD = '| 判断 | 先做的动作 | 判据 | 判错的样子 |'

describe('红线 smoke check：整张规则表不许搬家', () => {
  it('旧正文三张表的表头不出现在新正文（且各自确实在旧正文里，避免空转）', () => {
    for (const head of OLD_TABLE_HEADS) {
      expect(OLD_ASSET.content.includes(head), '旧正文自身应含这张表：' + head).toBe(true)
      expect(NEW_ASSET.content.includes(head), '新正文复制了旧正文的规则表：' + head).toBe(false)
    }
  })

  it('反向也成立：新正文的速查表没有被搬进旧正文', () => {
    expect(NEW_ASSET.content.includes(NEW_TABLE_HEAD), '新正文自身应含速查表').toBe(true)
    expect(OLD_ASSET.content.includes(NEW_TABLE_HEAD)).toBe(false)
  })
})
