/**
 * 独立性检查的**共享实现**：跨文指针正则、命中定位、「无命中」断言。
 *
 * 只有一份实现：skill-independence.spec.ts（两份正文、双向）与 skill-project-setup.spec.ts
 * （新正文自足性）都 import 这里。放在 helper 里是因为任一处单独放宽都会让另一处静默失效——
 * 两份 spec 各自持有一份正则的第二份实现，正是上一轮评审点出的问题。
 *
 * 跨文指针模式（方案 §6.2 第 2 条原文）：详见 / 参见 / 另见 / 见另一份 / 见…技能|正文|文档。
 */
import { expect } from 'vitest'

/** 一处命中：行号（1 起）与命中片段。 */
export interface Hit {
  /** 行号，1 起。 */
  readonly line: number
  /** 命中片段。 */
  readonly text: string
}

/** 一份可被检查的正文（只要求 label 与全文，便于用变异副本替换真文件）。 */
export interface TextAsset {
  /** 文件名：断言消息里的「是哪一份」。 */
  readonly label: string
  /** 正文全文。 */
  readonly content: string
}

/** 命中查找器：给定全文，返回全部命中。 */
export type Finder = (content: string) => Hit[]

/**
 * 「见」前面出现这些字时属于构词而不是指针动作：
 * 意见 / 可见 / 偏见 / 遇见 / 罕见 / 少见 / 常见 / 听见 / 看见 / 碰见 / 显见 / 易见 /
 * 一见 / 瞥见 / 梦见 / 窥见 / 多见 / 再见 / 不见 / 没见 / 只见 / 所见。
 *
 * 没有这层排除时，「按驳回意见改正文」「可见正文第 3 段」会被误判成跨文指针（上一轮评审复现）。
 * 反过来说，只要前字不在这张表里，「具体见正文第 3 段」这类真指针照样会被拦下。
 *
 * **硬约束：这张表只许放单个汉字**，不许出现 `-` `]` `^` 反斜杠这类正则元字符——它会被原样
 * 拼进字符类，混进元字符会静默变成区间或取反，真指针就被误放行。该约束由
 * skill-independence.spec.ts 的「前字表只放单个汉字」用例守着（逐字符断言）。
 */
export const NON_POINTER_PREFIX = '意可偏遇罕少常听看碰显易一瞥梦窥多再不没只见所'

/**
 * 造一个跨文指针正则：前三类是显式指针词，最后一类是「见 + 技能/正文/文档」的语境式指针。
 *
 * **每次返回新实例，且不把可变正则导出给外部**：带 `/g` 的正则带 lastIndex 状态，一旦共享，
 * 某处写一次 `.test(...)` 就会把 lastIndex 推走，之后别处的 `matchAll` 会从非零偏移起步、
 * 跳过早期命中——静默 fail-open，正是本轮在消灭的那类问题。
 */
export function crossRefPattern(): RegExp {
  return new RegExp(
    '详见|参见|另见|见另一份|(?<![' + NON_POINTER_PREFIX + '])见[^。\\n]{0,10}(?:技能|正文|文档)',
    'g',
  )
}

/** 逐行扫描，把行号一起交给回调。 */
function forEachLine(content: string, visit: (text: string, line: number) => void): void {
  content.split('\n').forEach((text, index) => visit(text, index + 1))
}

/** 找跨文指针：逐行扫，命中带上行号。 */
export function findCrossRefs(content: string): Hit[] {
  // 只用本次调用新建的实例：不受任何外部 .test/.exec 留下的 lastIndex 影响。
  const pattern = crossRefPattern()
  const hits: Hit[] = []
  forEachLine(content, (text, line) => {
    for (const match of text.matchAll(pattern)) hits.push({ line, text: match[0] })
  })
  return hits
}

/** 找一个固定串的全部出现位置，带上行号。 */
export function findText(content: string, needle: string): Hit[] {
  const hits: Hit[] = []
  forEachLine(content, (text, line) => {
    let at = text.indexOf(needle)
    while (at >= 0) {
      hits.push({ line, text: needle })
      at = text.indexOf(needle, at + Math.max(needle.length, 1))
    }
  })
  return hits
}

/** 造一个「查某个固定串」的查找器（技能名互指检查用）。 */
export function finderOf(needle: string): Finder {
  return content => findText(content, needle)
}

/** 把命中定位成「哪一份 : 哪一行 : 命中了什么」，直接进断言消息。 */
export function formatHits(label: string, hits: readonly Hit[]): string[] {
  return hits.map(hit => label + ':' + String(hit.line) + ': ' + hit.text)
}

/**
 * 断言「没有命中」，失败时列出**哪一份、哪一行**。
 *
 * 变异副本用例调的是**同一个函数**：这样「真文件断言」与「副本红证据」走同一条代码路径，
 * 不存在「只在副本上生效的另一套逻辑」。
 */
export function expectNoHit(asset: TextAsset, finder: Finder, what: string): void {
  const hits = formatHits(asset.label, finder(asset.content))
  // 命中明细进**断言消息**而不是只进期望值：vitest 会把较长的数组折叠成 Array(1)，
  // 只写在期望值里时，「哪一份、哪一行」在失败输出里就看不见了。
  const detail = hits.length > 0 ? '：' + hits.join('；') : ''
  expect(hits, asset.label + ' 出现' + what + detail).toEqual([])
}
