/**
 * 兼容探针清单与源码真源的一致性（CI 假绿防线）。
 *
 * 背景：`scripts/compat-probe.mjs` 里的 `EXPECTED_TOOLS` 是**独立声明**的清单——
 * 探针的意义就是拿一份不依赖编译产物的清单去核对真实 dsh 运行时，所以不允许改成
 * 「从 `src/tool-names.ts` 动态读」（那就变成自己核对自己）。独立声明的代价是**必须手工同步**：
 * 上一次新增 `echuan_product_update` / `echuan_product_delete` 时漏改探针，
 * 运行时探针只断言它自己那份过期列表，CI 于是拿 23 个工具当 25 个来验收。
 *
 * 本文件把这份同步关系钉在 `pnpm test` 里：
 * 1. `EXPECTED_TOOLS` 与 `TOOL_NAMES` 逐项、逐序一致（21 个 = 11 写 + 10 读）；
 * 2. 不一致时报告能指出**首个**不一致项（否则「漏了一项」只会看到一句无信息量的 not equal）；
 * 3. 探针文件保持独立声明，不出现对 `tool-names` 的 import；
 * 4. `EXPECTED_SKILLS` 与 `src/skill.ts` 的 `ECHUAN_SKILL_NAMES` 逐项、逐序一致
 *    （2 个技能 = `echuan-task-execution` + `echuan-project-setup`）。
 */
import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { ECHUAN_SKILL_NAMES } from '../src/skill.js'
import { TOOL_NAMES } from '../src/tool-names.js'

/** `scripts/compat-probe.mjs` 暴露给测试的两个清单（.mjs 无类型声明，这里手写契约）。 */
interface ProbeModule {
  readonly EXPECTED_TOOLS: readonly string[]
  readonly EXPECTED_SKILLS: readonly string[]
}

const probeUrl = new URL('../scripts/compat-probe.mjs', import.meta.url)

/**
 * 运行期动态导入探针文件。
 *
 * 不用静态 `import '...mjs'`：`scripts/` 不在 `tsconfig.test.json` 的 include 里、
 * 也没有 `.d.ts`，静态导入会让 `tsc -p tsconfig.test.json --noEmit` 报 TS7016。
 * 动态导入走真实 ESM 解析，拿到的就是探针文件本身（顶层无副作用，可安全导入）。
 */
async function loadProbe(): Promise<ProbeModule> {
  return (await import(probeUrl.href)) as ProbeModule
}

/**
 * 生成人可读的差异报告：**首个**不一致项优先，长度差异次之；完全一致时返回空串。
 *
 * 报告为空 ⇔ 逐项逐序相等（长度与每一项都比对过），所以调用方用一条 `toBe('')` 即覆盖全部。
 */
function describeMismatch(probeNames: readonly string[], sourceNames: readonly string[]): string {
  const shared = Math.min(probeNames.length, sourceNames.length)
  for (let index = 0; index < shared; index += 1) {
    const probeName = probeNames[index]
    const sourceName = sourceNames[index]
    if (probeName !== sourceName) {
      return `第 ${index + 1} 项不一致：探针=${probeName ?? '(缺)'} 源码=${sourceName ?? '(缺)'}`
    }
  }
  if (probeNames.length === sourceNames.length) return ''

  const extraProbe = probeNames.slice(shared)
  const extraSource = sourceNames.slice(shared)
  return `长度不一致：探针=${probeNames.length} 个，源码=${sourceNames.length} 个`
    + `；探针多出=${extraProbe.length > 0 ? extraProbe.join(', ') : '无'}`
    + `；源码多出=${extraSource.length > 0 ? extraSource.join(', ') : '无'}`
}

/**
 * 探针允许的 import 说明符前缀：Node 内建，与被探针的 dsh 运行时（探针本来就是核对它）。
 * 白名单之外的说明符一律算「探针去读源码」，包括相对路径（`../src/*`）与包内子路径。
 */
const ALLOWED_IMPORT_PREFIX = /^(?:node:|@deepseek-ai\/)/

/**
 * 抽出探针源码里所有 import 说明符：静态 `from '…'` 与动态 `import('…')` / `require('…')`。
 *
 * 只认紧随 `from` / `import(` / `require(` 的引号串，所以注释里出现的文件名不会被误抽。
 */
function importSpecifiers(source: string): string[] {
  const specifiers: string[] = []
  const pattern = /(?:from\s*|import\s*\(\s*|require\s*\(\s*)['"]([^'"]+)['"]/g
  for (const match of source.matchAll(pattern)) {
    const specifier = match[1]
    if (specifier !== undefined) specifiers.push(specifier)
  }
  return specifiers
}

describe('兼容探针清单与源码真源一致', () => {
  it('EXPECTED_TOOLS 与 TOOL_NAMES 逐项一致（21 个 = 11 写 + 10 读，顺序一致）', async () => {
    const { EXPECTED_TOOLS } = await loadProbe()
    const sourceNames = [...TOOL_NAMES]
    const mismatch = describeMismatch(EXPECTED_TOOLS, sourceNames)

    expect(sourceNames).toHaveLength(21)
    expect(
      mismatch,
      `scripts/compat-probe.mjs 的 EXPECTED_TOOLS 与 src/tool-names.ts 的 TOOL_NAMES 不一致：${mismatch}。`
        + '新增 / 改名 / 调序工具后，必须同步探针清单（两处都要改）。',
    ).toBe('')
  })

  it('探针保持独立声明：只允许 node:* / @deepseek-ai/* 的导入，不导入任何源码清单', () => {
    const source = readFileSync(probeUrl, 'utf8')

    // 探针的价值是用一份**不依赖编译产物**的清单去核对运行时；一旦从源码 import 清单
    //（`tool-names`、`skill.ts` 的 `ECHUAN_SKILL_NAMES`，或将来任何别的真源），
    // 就退化成「自己核对自己」，CI 永远绿。所以按说明符白名单拦，而不是只拦某个文件名：
    // 只拦 tool-names 时，第二份技能清单照样能被 import 进来而守卫全绿。
    const forbidden = importSpecifiers(source).filter(
      (specifier) => !ALLOWED_IMPORT_PREFIX.test(specifier),
    )
    expect(
      forbidden,
      'scripts/compat-probe.mjs 只允许 node:* 与 @deepseek-ai/* 的导入，'
        + `发现：${forbidden.join(', ') || '(无)'}。探针清单必须独立声明，不能从源码读。`,
    ).toEqual([])

    // 两处历史陷阱显式点名（静态 import 与动态 import() 两种绕过形式），
    // 失败时报告能直接指出是哪一类：工具清单与技能清单。
    expect(source).not.toMatch(/from\s+['"][^'"]*tool-names[^'"]*['"]/)
    expect(source).not.toMatch(/(?:import|require)\s*\(\s*[^)]*tool-names/)
    expect(source).not.toMatch(/from\s+['"][^'"]*(?:skill\.js|ECHUAN_SKILL_NAMES)[^'"]*['"]/)
    expect(source).not.toMatch(/(?:import|require)\s*\(\s*[^)]*(?:skill\.js|ECHUAN_SKILL_NAMES)/)
  })

  it('探针逐份取正文：不按序号取 EXPECTED_SKILLS，且对清单做遍历', () => {
    const source = readFileSync(probeUrl, 'utf8')

    // 只钉「名字清单与源码一致」钉不住**行为**：把探针里那份循环改回 `EXPECTED_SKILLS[0]`，
    // 名字比对仍然全绿，而「第二份正文坏了也不报」的路径就悄悄回来了。所以对取正文的写法下静态断言。
    expect(
      source,
      '探针不得按序号取技能清单（EXPECTED_SKILLS[0] 这类写法），否则第二份正文不会被校验',
    ).not.toMatch(/EXPECTED_SKILLS\s*\[\s*\d+\s*\]/)

    const loop = source.match(/for\s*\(\s*const\s+([A-Za-z_$][\w$]*)\s+of\s+EXPECTED_SKILLS\s*\)/)
    const loopVariable = loop?.[1]
    expect(loopVariable, '探针必须遍历 EXPECTED_SKILLS 逐个技能校验正文').toBeDefined()

    const getCall = `skills.get(${loopVariable})`
    const getIndex = source.indexOf(getCall)
    expect(getIndex, `探针必须在遍历里对每个技能名调 ${getCall} 取正文`).toBeGreaterThan(-1)

    // 取回来的正文要真被检查（非空判断），否则 skills.get 白调。
    expect(source.slice(getIndex, getIndex + 400)).toMatch(/content/)
  })

  it('不一致报告能指出首个不一致项（断言非空转自证）', () => {
    const source = ['alpha', 'beta', 'gamma']

    expect(describeMismatch(['alpha', 'beta', 'gamma'], source)).toBe('')
    expect(describeMismatch(['alpha', 'beta'], source)).toContain('长度不一致：探针=2 个，源码=3 个')
    expect(describeMismatch(['alpha', 'beta'], source)).toContain('源码多出=gamma')
    expect(describeMismatch(['alpha', 'gamma', 'beta'], source)).toBe(
      '第 2 项不一致：探针=gamma 源码=beta',
    )
    expect(describeMismatch(['alpha', 'beta', 'gamma', 'delta'], source)).toContain('探针多出=delta')
  })

  it('EXPECTED_SKILLS 非空且与 skill.ts 的两份技能名单逐项一致（顺序一致）', async () => {
    const { EXPECTED_SKILLS } = await loadProbe()
    const sourceNames = [...ECHUAN_SKILL_NAMES]
    const mismatch = describeMismatch(EXPECTED_SKILLS, sourceNames)

    // 「两份」这个事实也钉住：源码只剩一份时，逐项比对会因为长度不同而变红，
    // 但先断长度能让失败信息直接指出「技能数量变了」，不用去读差异报告。
    expect(sourceNames).toHaveLength(2)
    expect(EXPECTED_SKILLS.length).toBeGreaterThan(0)
    for (const name of EXPECTED_SKILLS) expect(name.trim()).not.toBe('')
    expect(
      mismatch,
      `scripts/compat-probe.mjs 的 EXPECTED_SKILLS 与 src/skill.ts 的 ECHUAN_SKILL_NAMES 不一致：${mismatch}。`
        + '新增 / 改名 / 调序技能后，必须同步探针清单（两处都要改）。',
    ).toBe('')
  })
})
