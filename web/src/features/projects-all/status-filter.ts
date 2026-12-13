// features/projects-all/status-filter —— 全局项目列表的筛选口径（纯函数，无副作用）
//
// 口径来源：
//   design/screens/projects-all.md「结构」（筛选控件 `ui/SelectField`，label「按状态筛选」，
//     选项「全部状态 / 进行中 / 已关闭」，**默认「进行中」**；产品下那个列表的默认仍是「全部状态」，
//     两处默认不同是需求结论 5 的刻意取值）；
//   design/screens/projects-all.md「筛选与地址栏」（`status=open|closed|all` 写进地址栏，
//     默认值也写进去，刷新 / 分享停在同一个筛选；不与产品下那个列表共享记忆）；
//   技术方案 v1.1 §3.1（query 承载筛选：非法值归一成 `open` 并纠正 URL，不发给后端）。
//
// 为什么单独成文件：这三件事（URL 口径 / 服务端口径 / 选项文案）各有唯一一处定义，
// 页面只负责把它们接到请求与控件上；纯函数也方便逐条核对「切筛选写地址栏」的行为。

/** 筛选值：`all` = 全部状态（服务端不传 `status`） */
export type StatusFilter = 'all' | 'open' | 'closed'

/** 缺省筛选：进入本屏先看「进行中」（设计契约「默认『进行中』」） */
export const DEFAULT_STATUS: StatusFilter = 'open'

/** 下拉选项与顺序（设计契约逐字：「全部状态 / 进行中 / 已关闭」） */
export const STATUS_FILTERS: Array<{ value: StatusFilter; label: string }> = [
  { value: 'all', label: '全部状态' },
  { value: 'open', label: '进行中' },
  { value: 'closed', label: '已关闭' },
]

/**
 * 地址栏的 `status` → 筛选值。
 * 缺省（没有这个键）、空串、以及任何非法值（`bogus`）一律落回缺省「进行中」——
 * 页面据此「落回进行中并把地址纠正」，不出现空白页、也不把非法值发给服务端（A15）。
 */
export function asStatusFilter(raw: string | null | undefined): StatusFilter {
  return raw === 'all' || raw === 'open' || raw === 'closed' ? raw : DEFAULT_STATUS
}

/** 服务端口径：只认 `open` / `closed`；`all` 表示不传 `status`（= 全部状态）。 */
export function serverStatusOf(status: StatusFilter): 'open' | 'closed' | undefined {
  return status === 'all' ? undefined : status
}

/**
 * 把归一后的筛选写回 query 串：保留其它键，只覆盖 `status`（缺省也写进去）。
 * 默认值与非法值都用它 + `replace` 纠正地址——A15「刷新后仍停在同一筛选」靠地址栏复现。
 */
export function statusSearchOf(search: string, status: StatusFilter): string {
  const params = new URLSearchParams(search)
  params.set('status', status)
  return `?${params.toString()}`
}
