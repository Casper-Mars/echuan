/**
 * 技能正文 `echuan-project-setup` 单测（回归保护：L2）。
 *
 * 这份正文是后续卡片与兼容探针依赖的唯一产物，内容回归需要长期可检索保护。
 * 断言按「结构 → 判据派生 → 禁止项 → 发布」四层落，覆盖范围如实写在下面：
 *
 * - **判据派生**：每段的判据关键词都限定在该段「怎么判断」小节内断言，且必须排在查询动作
 *   （`echuan_stage_list`）之后、并带上该段的派生信号。判据被搬出小节、或被挪到查询动作
 *   之前（即「只给名词、不查配置」），对应用例变红——这是上一轮漏检的根因所在。
 * - **禁止项只覆盖英文阶段名 / 类型名 key**（十个 key 见 `BANNED_KEYS`）：正文里中文的
 *   「需求 / 方案 / 设计 / 结算」是泛称，按裁定允许出现，本文件不对中文泛称做断言。
 * - **跨文指针只覆盖模式**（详见 / 参见 / 另见 / 见……技能|正文|文档），不禁汉字「见」：
 *   「意见」「可见」属正常措辞，禁字会把正文逼去绕口表述。正则、查找器与断言都来自
 *   `tests/helpers/independence.ts`，与 `skill-independence.spec.ts` 的高频双向检查**共用一份
 *   实现**——本文件不再自带第二份正则。
 * - 构建后逐字节一致那条断言依赖 `pnpm build` 已跑过，未构建时跳过而不是伪造通过。
 */
import { existsSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { ECHUAN_SKILL_NAME } from '../src/skill.js'
import { expectNoHit, findCrossRefs, finderOf } from './helpers/independence.js'

const here = path.dirname(fileURLToPath(import.meta.url))
const kitRoot = path.resolve(here, '..')
const srcAsset = path.join(kitRoot, 'src/assets/echuan-project-setup.md')
const builtAsset = path.join(kitRoot, 'lib/assets/echuan-project-setup.md')

const content = readFileSync(srcAsset, 'utf8')

/** 查询动作：每段「怎么判断」都必须从它起手。 */
const QUERY_TOOL = 'echuan_stage_list'

/** 查询动作的中文引导句：六段都以它开头，保证「先查再判断」的顺序。 */
const QUERY_LEAD = '动手前先查一次流程配置'

/**
 * 六个判断段。
 *
 * - `derivedPhrase`：该段从查询结果派生出判据的那句话，缺了它说明判据只是常识；
 * - `judgeKeywords`：判据关键词，只在「怎么判断」小节内断言，且必须排在查询动作之后；
 * - `consequence`：「判错会怎样」里必须出现的具体后果。
 */
const SECTIONS: ReadonlyArray<{
  heading: string
  derivedPhrase: string
  judgeKeywords: readonly string[]
  consequence: readonly string[]
}> = [
  {
    heading: '## 判断一：这件事要不要上平台',
    derivedPhrase: '没有任何一类能承载',
    judgeKeywords: ['要交付出去', '需要人验收', '不上平台'],
    consequence: ['看板被噪音占满'],
  },
  {
    heading: '## 判断二：建在哪儿',
    derivedPhrase: '先得知道这个部署有哪几段',
    judgeKeywords: ['有没有产品可挂', '一个项目只办一件事', 'echuan_product_list'],
    consequence: ['阶段边界失效'],
  },
  {
    heading: '## 判断三：从哪一段起建',
    derivedPhrase: '只能从这次查出来的阶段序列里挑',
    judgeKeywords: ['只有一句话', '产出方案正文的那一段', '素材类型', 'start_stage'],
    consequence: ['没有需求正文可依'],
  },
  {
    heading: '## 判断四：这一段要建哪几张卡',
    derivedPhrase: '就是这一段允许建的任务类型',
    judgeKeywords: ['本段白名单', '逐类问', '允许建'],
    consequence: ['该段的活无声消失'],
  },
  {
    heading: '## 判断五：卡谁跑、要不要预置',
    derivedPhrase: '确实落在你起步那一段的白名单里',
    judgeKeywords: ['预置了卡', '兜底', 'worker'],
    consequence: ['预置了半段', '兜底不再派', '没人接'],
  },
  {
    heading: '## 判断六：哪一步是人拍板',
    derivedPhrase: '这段查询只用来定位',
    judgeKeywords: ['停点', '不来自配置', '只由人产生', '人决定'],
    consequence: ['平台记录失真'],
  },
]

/** 取从某个 `## ` 标题到下一个 `## ` 标题之间的正文。 */
function section(heading: string): string {
  const start = content.indexOf(`\n${heading}\n`)
  expect(start, `缺段落：${heading}`).toBeGreaterThan(-1)
  const rest = content.slice(start + heading.length + 2)
  const end = rest.indexOf('\n## ')
  return end < 0 ? rest : rest.slice(0, end)
}

/** 取某段里某个 `### ` 小节的正文。 */
function subsection(body: string, title: string): string {
  const start = body.indexOf(`### ${title}`)
  expect(start, `缺小节：${title}`).toBeGreaterThan(-1)
  const rest = body.slice(start)
  const end = rest.indexOf('\n### ', 1)
  return end < 0 ? rest : rest.slice(0, end)
}

/**
 * 被禁的**英文**阶段名 / 类型名 key（中文泛称不在其中，见文件头覆盖范围）。
 *
 * 字面量用 `@` 拆开再拼：让本文件自身不出现完整关键词，避免「检索正文是否写死」的
 * 那条命令误命中测试文件。
 */
const BANNED_KEYS: readonly string[] = [
  'in@take',
  'solu@tion',
  'deliv@ery',
  'requi@rement',
  'de@sign',
  'break@down',
  'de@v',
  'uiux-de@sign',
  'orches@trate',
  'sett@le',
].map(token => token.replace('@', ''))


describe('正文结构（边界声明 / 六个判断段 / 一页速查）', () => {
  it('三段结构齐全，标题层级与顺序正确', () => {
    expect(content.startsWith('# 项目立项判断')).toBe(true)
    const headings = content.split('\n').filter(line => line.startsWith('## '))
    expect(headings).toEqual([
      '## 边界声明',
      '## 通用动作：查流程配置',
      ...SECTIONS.map(item => item.heading),
      '## 一页速查',
    ])
  })

  it('边界声明段讲清自足、不写死配置、只说平台事实、不替人下结论', () => {
    const body = section('## 边界声明')
    for (const word of ['自足', '不写死配置', '运行时查询结果', '不写角色分工', '结论不代替人']) {
      expect(body, `边界声明缺「${word}」`).toContain(word)
    }
  })

  it('六个判断段各含「怎么判断 / 判断完做什么 / 判错会怎样」三小节且顺序固定', () => {
    expect(content.match(/^### 怎么判断$/gm)?.length).toBe(SECTIONS.length)
    expect(content.match(/^### 判断完做什么$/gm)?.length).toBe(SECTIONS.length)
    expect(content.match(/^### 判错会怎样$/gm)?.length).toBe(SECTIONS.length)

    for (const { heading } of SECTIONS) {
      const body = section(heading)
      const judge = body.indexOf('### 怎么判断')
      const act = body.indexOf('### 判断完做什么')
      const miss = body.indexOf('### 判错会怎样')
      expect(judge, `${heading} 缺「怎么判断」`).toBeGreaterThan(-1)
      expect(act, `${heading} 缺「判断完做什么」`).toBeGreaterThan(judge)
      expect(miss, `${heading} 缺「判错会怎样」`).toBeGreaterThan(act)
      expect(subsection(body, '怎么判断').length).toBeGreaterThan(80)
      expect(subsection(body, '判断完做什么').length).toBeGreaterThan(40)
      expect(subsection(body, '判错会怎样').length).toBeGreaterThan(40)
    }
  })

  it('一页速查段覆盖六个判断，表头与六行齐全', () => {
    const body = section('## 一页速查')
    for (const word of ['| 判断 |', '先做的动作', '判据', '判错的样子']) {
      expect(body, `速查表缺「${word}」`).toContain(word)
    }
    const rows = body
      .split('\n')
      .filter(line => line.startsWith('| ') && !line.startsWith('| ---') && !line.startsWith('| 判断 |'))
    expect(rows.length).toBe(SECTIONS.length)
  })

  it('正文长度在 1500–12000 字符区间', () => {
    expect(content.length).toBeGreaterThanOrEqual(1500)
    expect(content.length).toBeLessThanOrEqual(12000)
  })
})

describe('判据由查询结果派生（不只给名词）', () => {
  it('通用动作段写清一次查询同时给出类型清单、阶段序列与每段白名单', () => {
    const body = section('## 通用动作：查流程配置')
    for (const word of [QUERY_TOOL, '任务类型清单', '阶段序列', '白名单', '按阶段的']) {
      expect(body, `通用动作段缺「${word}」`).toContain(word)
    }
  })

  it('六段的「怎么判断」都以查流程配置起手，判据关键词在同一小节内且排在查询动作之后', () => {
    for (const { heading, derivedPhrase, judgeKeywords } of SECTIONS) {
      const raw = subsection(section(heading), '怎么判断')
      // 去掉小节标题行，只看「怎么判断」的正文。
      const judge = raw.slice(raw.indexOf('\n') + 1).trimStart()

      // ① 先查再判断：查询动作必须是这一小节正文的第一句。
      expect(judge.startsWith(QUERY_LEAD), `${heading} 没以查询动作起手`).toBe(true)
      const queryAt = judge.indexOf(QUERY_TOOL)
      expect(queryAt, `${heading} 没给出查询工具名`).toBeGreaterThan(-1)

      // ② 判据由查询结果派生：该段的派生句必须出现（缺了说明判据只是常识）。
      expect(judge, `${heading} 缺「从查询结果派生」的句子：${derivedPhrase}`).toContain(derivedPhrase)

      // ③ 判据关键词必须留在「怎么判断」内，且在查询动作之后——判据被搬出小节或挪到
      //    查询之前（即「只给名词、不查配置」），这一条就会红。
      for (const word of judgeKeywords) {
        const at = judge.indexOf(word)
        expect(at, `${heading} 的判据「${word}」不在「怎么判断」小节内`).toBeGreaterThan(-1)
        expect(at, `${heading} 的判据「${word}」排在查询动作之前`).toBeGreaterThan(queryAt)
      }
    }
  })

  it('判断三的派生句给出回显字段名与取值口径（素材类型= / 白名单： / 素材 key）', () => {
    const judge = subsection(section('## 判断三：从哪一段起建'), '怎么判断')
    for (const word of ['素材类型=', '白名单：', '素材 key']) {
      expect(judge, `判断三的定位步骤缺「${word}」`).toContain(word)
    }
  })

  it('判断六只用这次查询能证明的事定停点，不写「停点位置随部署变」这类强断言', () => {
    const judge = subsection(section('## 判断六：哪一步是人拍板'), '怎么判断')
    expect(judge).toContain('最后阶段')
    expect(judge).toContain('后面还有没有段')
    expect(judge, '停点位置不能断言成随部署变化').not.toContain('不一定相同')
  })

  it('六段的「判错会怎样」给的是具体后果，不是术语', () => {
    for (const { heading, consequence } of SECTIONS) {
      const miss = subsection(section(heading), '判错会怎样')
      for (const word of consequence) {
        expect(miss, `${heading} 的「判错会怎样」缺「${word}」`).toContain(word)
      }
    }
  })
})

describe('不写死本部署的英文流程配置', () => {
  it('正文不出现任何英文阶段名 / 类型名 key（中文泛称不在此列）', () => {
    const lowered = content.toLowerCase()
    for (const key of BANNED_KEYS) {
      expect(lowered, `正文不该出现英文 key「${key}」`).not.toContain(key)
    }
  })

  it('不按序号指代流程位置，也不陈述阶段 / 类型总数', () => {
    expect(content).not.toMatch(/第\s*[一二三四五六七八九十0-9]+\s*段/)
    expect(content).not.toMatch(/共\s*[0-9一二三四五六七八九十]+\s*个\s*(阶段|类型)/)
    expect(content).not.toMatch(/[0-9一二三四五六七八九十]+\s*(个|类)\s*(阶段|类型)/)
  })
})

describe('自足：不出现跨文指针', () => {
  it('不提另一份正文或技能名，也不指向别的文档（实现共用 helpers/independence.ts）', () => {
    // 覆盖与 skill-independence.spec.ts 的高频双向检查**同一份实现**：正则、查找器、
    // 断言都从 helper import，任一处收紧或放宽两边同时生效，不会出现第二份实现静默失效。
    // 技能名也从 src/skill.ts 取，不在测试里再写字面量（改名后不会还在检查旧名）。
    expectNoHit({ label: 'echuan-project-setup.md', content }, finderOf(ECHUAN_SKILL_NAME), '旧技能名')
    expectNoHit({ label: 'echuan-project-setup.md', content }, findCrossRefs, '跨文指针')
  })
})

describe('随构建产物发布', () => {
  it('源码正文存在且非空', () => {
    expect(existsSync(srcAsset)).toBe(true)
    expect(readFileSync(srcAsset, 'utf8').length).toBeGreaterThan(0)
  })

  it('build 会把 .md 资源搬进 lib/（copy-assets 覆盖该扩展名）', () => {
    const pkg = JSON.parse(readFileSync(path.join(kitRoot, 'package.json'), 'utf8')) as {
      scripts: { build: string }
      files: string[]
    }
    expect(pkg.scripts.build).toContain('node scripts/copy-assets.mjs')
    expect(pkg.files).toContain('lib/**/*.md')

    const script = readFileSync(path.join(kitRoot, 'scripts/copy-assets.mjs'), 'utf8')
    expect(script).toContain("'.md'")
    expect(script).toContain('cpSync')
  })

  it.skipIf(!existsSync(builtAsset))('lib/assets 下的正文与源码逐字节一致', () => {
    expect(existsSync(builtAsset)).toBe(true)
    expect(readFileSync(builtAsset, 'utf8')).toBe(readFileSync(srcAsset, 'utf8'))
  })
})
