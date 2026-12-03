// features/workers/metadata —— 元数据列的取值与排布（`design/screens/workers.md`「元数据列」§2–§4）
//
// 数据是「最近一次心跳上报的 metadata 原文」：服务端整体替换存原始 JSON，列表按原样透传
// （`GET /v1/workers` 每项都有 `metadata`，与详情逐字节相同）。因此这里面对的是任意 JSON：
// 对象、数组、字符串、数字、null 都可能来，脏行是 `{}`。
//
// 本模块只做纯计算（无 React、无 IO）：给同一个输入永远得到同一格内容，键序不随上报顺序抖动。
// 落成三条可判定规则：
//   * 空值 → 调用方渲染单个 `—`（本模块返回 null，不自己造占位文案）；
//   * 排序 → host → os → agent_version 优先，其余按字典序（小写比较，同键回落到原串）§2；
//   * 超长 → 键 ≤16 码点、值 ≤24 码点，超出保留前 N−1 个码点并以 `…` 结尾；整格最多 6 行，
//           第 7 个键起折成末行末尾的 `+N`（N = 未显示的键数，N = 0 时该文本不出现）§4。

/** 优先键序（§2）：这三个键固定在最前，其余按字典序兜底。比较时用键的小写形态。 */
const PRIORITY_KEYS = ['host', 'os', 'agent_version']

/** 整格行数上限（§4）：超出部分折成最后一行的 `+N`。 */
const MAX_LINES = 6

/** 键 / 值的码点上限（§4）：超长时保留前 N−1 个码点再接 `…`。 */
const KEY_MAX = 16
const VALUE_MAX = 24

/** 单元格里的一行：键值都已经过截断，直接可渲染。 */
export interface MetadataLine {
  key: string
  value: string
}

/**
 * 一格的渲染模型。
 *
 * `more` 是末行尾部 `+N` 的 N（未显示的键数）：0 表示没有省略，调用方不渲染 `+N`。
 * `+N` 是静态文本，不是按钮、不进 tab 序（§4「查看全部」本期不给）。
 */
export interface MetadataCell {
  lines: MetadataLine[]
  more: number
}

/**
 * metadata → 单元格模型；没有可读条目时返回 null（调用方渲染单个 `—`）。
 *
 * 返回 null 的六种情况与规格 §3 一致：字段缺失 / null / 空对象 `{}` / 非对象（数组、字符串、数字）/
 * 所有键都是空串或只有空白。
 */
export function metadataCell(metadata: unknown): MetadataCell | null {
  const entries = metadataEntries(metadata)
  if (entries.length === 0) return null
  const lines = entries.slice(0, MAX_LINES)
  return { lines, more: entries.length - lines.length }
}

/**
 * 排序后的键值行（未截断行数）。
 *
 * 只接受「普通对象」：数组 / 字符串 / 数字 / null 一律视为没有可读元数据——那几种值读不出键名，
 * 展示成半截 JSON 只会让人误以为是数据错误。
 */
function metadataEntries(metadata: unknown): MetadataLine[] {
  if (metadata === null || typeof metadata !== 'object' || Array.isArray(metadata)) return []
  const record = metadata as Record<string, unknown>
  return Object.keys(record)
    // 空键 / 纯空白键读不出键名（`": v"`），丢弃该条，其余键照常（§4）
    .filter((key) => key.trim() !== '')
    .sort(compareKeys)
    .map((key) => ({ key: clip(key, KEY_MAX), value: clip(valueText(record[key]), VALUE_MAX) }))
}

/** 键序：优先键按 host → os → agent_version，其余按字典序；仅大小写不同时按原串定序。 */
function compareKeys(a: string, b: string): number {
  const byRank = keyRank(a) - keyRank(b)
  if (byRank !== 0) return byRank
  const lowerA = a.toLowerCase()
  const lowerB = b.toLowerCase()
  if (lowerA !== lowerB) return lowerA < lowerB ? -1 : 1
  if (a === b) return 0
  return a < b ? -1 : 1
}

/** 优先键的位次；不在优先表里的键统一排在其后（返回 PRIORITY_KEYS.length）。 */
function keyRank(key: string): number {
  const index = PRIORITY_KEYS.indexOf(key.toLowerCase())
  return index === -1 ? PRIORITY_KEYS.length : index
}

/**
 * 值 → 一行文本（§4「值不是字符串」那几行）：
 * 字符串折空白、null 显示 `null`、数字 / 布尔走 `String()`、对象 / 数组走紧凑 JSON。
 */
function valueText(value: unknown): string {
  if (typeof value === 'string') {
    // 换行与连续空白折成单个空格，首尾去空白：多行值不许把单元格撑成三行
    return value.replace(/\s+/g, ' ').trim()
  }
  if (value === null) return 'null'
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  // 对象 / 数组：紧凑 JSON（`{"count":2}`），不带缩进、不换行
  return JSON.stringify(value) ?? ''
}

/**
 * 按 Unicode 码点截断（§4「单个值 > 24 个字符（按 Unicode 码点计）」）：
 * 超出上限时保留前 max−1 个码点再接 `…`，长度正好等于 max。
 */
function clip(text: string, max: number): string {
  const chars = Array.from(text)
  return chars.length <= max ? text : `${chars.slice(0, max - 1).join('')}…`
}
