/**
 * 技能正文 `echuan-project-setup` 单测（回归保护：L2）。
 *
 * 这份正文是后续卡片与兼容探针依赖的唯一产物，内容回归需要长期可检索保护，
 * 因此断言按「结构 → 判据 → 禁止项」三层落到六个判断段上：
 *
 * 1. 结构：边界声明段、六个判断段、一页速查段齐全；每段含「怎么判断 / 判断完做什么 / 判错会怎样」三小节且顺序正确；
 * 2. 判据：每段先查一次流程配置（echuan_stage_list）再据此判断，判据句与判错后果可检索；
 * 3. 禁止项：不写死阶段名 / 类型名、不按序号指代流程位置、不陈述阶段或类型总数、不出现跨文指针；
 * 4. 发布：`pnpm build` 后 `lib/assets/echuan-project-setup.md` 与源码逐字节一致。
 */
import { existsSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const here = path.dirname(fileURLToPath(import.meta.url))
const kitRoot = path.resolve(here, '..')
const srcAsset = path.join(kitRoot, 'src/assets/echuan-project-setup.md')
const builtAsset = path.join(kitRoot, 'lib/assets/echuan-project-setup.md')

const content = readFileSync(srcAsset, 'utf8')

/** 六个判断段：标题与必须命中的判据关键词（能唯一定位到该段的判据句）。 */
const SECTIONS: ReadonlyArray<{
  heading: string
  judgeKeywords: readonly string[]
  consequence: readonly string[]
}> = [
  {
    heading: '## 判断一：这件事要不要上平台',
    judgeKeywords: ['要交付出去', '需要人验收', '不上平台'],
    consequence: ['看板被噪音占满'],
  },
  {
    heading: '## 判断二：建在哪儿',
    judgeKeywords: ['有没有产品可挂', '一个项目只办一件事', 'echuan_project_create'],
    consequence: ['阶段边界失效'],
  },
  {
    heading: '## 判断三：从哪一段起建',
    judgeKeywords: ['只有一句话', '产出方案正文的那一段', 'start_stage'],
    consequence: ['没有需求正文可依'],
  },
  {
    heading: '## 判断四：这一段要建哪几张卡',
    judgeKeywords: ['本段白名单', '逐类问', 'echuan_task_create'],
    consequence: ['该段的活无声消失'],
  },
  {
    heading: '## 判断五：卡谁跑、要不要预置',
    judgeKeywords: ['预置了卡', '兜底', 'tasks'],
    consequence: ['预置了半段', '兜底不再派', '没人接'],
  },
  {
    heading: '## 判断六：哪一步是人拍板',
    judgeKeywords: ['只由人产生', '验收', '人决定'],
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
 * 被禁的英文阶段名 / 类型名。
 *
 * 字面量用 `@` 拆开再拼：让本文件自身不出现完整关键词，避免「检索正文是否写死」的
 * 那条命令误命中测试文件（`grep -Fi` 只看正文，但测试文件跟着变红没有意义）。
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
      '## 判断一：这件事要不要上平台',
      '## 判断二：建在哪儿',
      '## 判断三：从哪一段起建',
      '## 判断四：这一段要建哪几张卡',
      '## 判断五：卡谁跑、要不要预置',
      '## 判断六：哪一步是人拍板',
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
      // 三小节都得有正文，不能只留标题。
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
    const rows = body.split('\n').filter(line => line.startsWith('| ') && !line.startsWith('| ---') && !line.startsWith('| 判断 |'))
    expect(rows.length).toBe(SECTIONS.length)
  })

  it('正文长度在 1500–12000 字符区间', () => {
    expect(content.length).toBeGreaterThanOrEqual(1500)
    expect(content.length).toBeLessThanOrEqual(12000)
  })
})

describe('判据是运行时动作，不是名词（每段先查流程配置）', () => {
  it('通用动作段写清一次查询同时给出类型清单、阶段序列与每段白名单', () => {
    const body = section('## 通用动作：查流程配置')
    for (const word of ['echuan_stage_list', '任务类型清单', '阶段序列', '白名单', '按阶段的']) {
      expect(body, `通用动作段缺「${word}」`).toContain(word)
    }
  })

  it('六个判断段都在「怎么判断」里先查一次流程配置，再据此判断', () => {
    for (const { heading } of SECTIONS) {
      const judge = subsection(section(heading), '怎么判断')
      expect(judge, `${heading} 没先查流程配置`).toContain('先查一次流程配置')
      expect(judge, `${heading} 没给出查询动作`).toContain('echuan_stage_list')
      // 动作在前、判据在后：先查再判断，而不是只给名词。
      expect(judge.indexOf('echuan_stage_list'), `${heading} 查询动作不在前半段`)
        .toBeLessThan(judge.length / 2)
    }
  })

  it('六个判断段的判据句与判错后果逐段可检索', () => {
    for (const { heading, judgeKeywords, consequence } of SECTIONS) {
      const body = section(heading)
      for (const word of judgeKeywords) {
        expect(body, `${heading} 判据缺「${word}」`).toContain(word)
      }
      const miss = subsection(body, '判错会怎样')
      for (const word of consequence) {
        expect(miss, `${heading} 的「判错会怎样」缺「${word}」`).toContain(word)
      }
    }
  })
})

describe('不写死本部署的流程配置', () => {
  it('不出现任何具体阶段名 / 任务类型名', () => {
    for (const key of BANNED_KEYS) {
      expect(content.toLowerCase(), `正文不该出现「${key}」`).not.toContain(key)
    }
  })

  it('不按序号指代流程位置，也不陈述阶段 / 类型总数', () => {
    expect(content).not.toMatch(/第\s*[一二三四五六七八九十0-9]+\s*段/)
    expect(content).not.toMatch(/共\s*[0-9一二三四五六七八九十]+\s*个\s*(阶段|类型)/)
    expect(content).not.toMatch(/[0-9一二三四五六七八九十]+\s*(个|类)\s*(阶段|类型)/)
  })
})

describe('自足：不出现跨文指针', () => {
  it('不提另一份正文或技能名', () => {
    expect(content).not.toContain(['echuan', 'task', 'execution'].join('-'))
    for (const word of ['详见', '参见', '见另一份']) {
      expect(content, `正文不该出现「${word}」`).not.toContain(word)
    }
    // 中文「见」只作为跨文指针使用，正文一律不出现（本文内部也不靠「见某段」导航）。
    expect(content).not.toContain('见')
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
