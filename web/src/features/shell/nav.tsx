// features/shell/nav —— 一级导航定义（侧栏 4 项 + 移动 TabBar 4 项）与当前项判定
//
// 结构来源：design/components.md §ui/SidebarNav / §ui/TabBar（均为 4 项、不含「看板」；
// issue #289 之前是 3 项）：
//   侧栏（桌面/平板）：收件箱 / 产品 / 项目 / 执行节点 —— 底部一行版本备注。
//   移动 TabBar：收件箱 / 产品 / 项目 / 更多（「更多」把侧栏放不下的入口收进二级层，
//   见 design/components.md §ui/TabBar「图标 + 文字（必须都有文字）」）。
//   「项目」在两处都落在第 3 项（与底栏同源）。
//
// 看板不是一级入口（issue #102 §7.6 D5）：入口 = 产品 → 项目列表 → 打开看板，
// 或 项目 → 全局项目列表 → 打开看板；
// `#/` 仍直达上次项目看板（见 features/home/last-project.ts 的 boardPath）。
//
// 「跟随来源」（design/components.md §ui/SidebarNav，issue #289）：看板有两个来源——
// 全局项目列表（`#/projects`，导航项「项目」）与产品下项目列表（`#/products/:pid/projects`，
// 导航项「产品」）。高亮与面包屑首段都跟随**进入路径**：从本屏进看板时把来源写进看板 URL 的
// query（`?from=projects&fromStatus=<列表筛选>`），壳层据此判高亮与面包屑首段。
// 无来源可判（直接输 URL、旧书签、`#/` 记忆恢复）一律按「产品」兜底，与改动前行为一致。
//
// 图标为什么写在这里：ui/index.ts 只导出 21 个组件（scripts/ui-imports-check.mjs 会断言导出集合），
// 内联图标（ui/icons.tsx）不在导出面内，壳层不能从 ui 内部文件 import。故壳层自带同一套描边字形，
// 颜色一律 currentColor，跟随令牌文字色。已列入「未覆盖项」交 T11 收口（图标下沉到 ui 导出面）。
import type { ReactNode } from 'react'

interface GlyphProps {
  size?: number
}

const Glyph = ({ size = 18, children }: GlyphProps & { children: ReactNode }) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth={1.75}
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
    focusable="false"
  >
    {children}
  </svg>
)

/** 收件箱：托盘轮廓，对应「需要我处理的事」 */
export const InboxIcon = (props: GlyphProps) => (
  <Glyph {...props}>
    <path d="M4 13.5V6a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v7.5" />
    <path d="M4 13.5h4l1.5 2.5h5l1.5-2.5h4" />
    <path d="M4 13.5V18a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4.5" />
  </Glyph>
)

/** 产品：分层堆叠，对应产品 → 项目 → 工作项的下钻结构 */
export const ProductsIcon = (props: GlyphProps) => (
  <Glyph {...props}>
    <path d="M3 7.5 12 3l9 4.5-9 4.5-9-4.5Z" />
    <path d="M3 12l9 4.5 9-4.5" />
    <path d="M3 16.5 12 21l9-4.5" />
  </Glyph>
)

/** 项目：文件夹轮廓（路径照 design/components.md §ui/SidebarNav「「项目」项图标」的参照路径）。
 *  与「产品」的三层堆叠区分开，不复用堆叠形；18px 描边 / stroke-width 1.75 / currentColor 与上面三个同一套字形。 */
export const ProjectsIcon = (props: GlyphProps) => (
  <Glyph {...props}>
    <path d="M3 8.5A2.5 2.5 0 0 1 5.5 6h3.2a2 2 0 0 1 1.5.7L11.5 8h7A2.5 2.5 0 0 1 21 10.5v6A2.5 2.5 0 0 1 18.5 19h-13A2.5 2.5 0 0 1 3 16.5Z" />
  </Glyph>
)

/** 执行节点：芯片轮廓 */
export const WorkersIcon = (props: GlyphProps) => (
  <Glyph {...props}>
    <rect x="7" y="7" width="10" height="10" rx="2" />
    <path d="M9.5 3v4M14.5 3v4M9.5 17v4M14.5 17v4M3 9.5h4M3 14.5h4M17 9.5h4M17 14.5h4" />
  </Glyph>
)

/** 更多：三点省略（移动 TabBar 第 3 项） */
export const MoreIcon = (props: GlyphProps) => (
  <Glyph {...props}>
    <circle cx="5" cy="12" r="1.4" />
    <circle cx="12" cy="12" r="1.4" />
    <circle cx="19" cy="12" r="1.4" />
  </Glyph>
)

/** 刷新：环形箭头（顶栏手动刷新，见 design/refs 顶栏右上角「刷新」） */
export const RefreshIcon = (props: GlyphProps) => (
  <Glyph {...props}>
    <path d="M20 11a8 8 0 1 0-2.6 5.9" />
    <path d="M20 5v6h-6" />
  </Glyph>
)

export type NavKey = 'inbox' | 'products' | 'projects' | 'workers' | 'more'

export interface NavDescriptor {
  key: NavKey
  label: string
  icon: ReactNode
}

/** 侧栏（桌面 / 平板）四项，顺序与 design/components.md §ui/SidebarNav 一致 */
export const SIDEBAR_NAV: NavDescriptor[] = [
  { key: 'inbox', label: '收件箱', icon: <InboxIcon /> },
  { key: 'products', label: '产品', icon: <ProductsIcon /> },
  { key: 'projects', label: '项目', icon: <ProjectsIcon /> },
  { key: 'workers', label: '执行节点', icon: <WorkersIcon /> },
]

/** 移动 TabBar 四项：末项是「更多」（design/components.md §ui/TabBar）；
 *  「项目」进一级、不塞进「更多」（需求结论 1：塞进去等于把它降成二级）。 */
export const TAB_NAV: NavDescriptor[] = [
  { key: 'inbox', label: '收件箱', icon: <InboxIcon /> },
  { key: 'products', label: '产品', icon: <ProductsIcon /> },
  { key: 'projects', label: '项目', icon: <ProjectsIcon /> },
  { key: 'more', label: '更多', icon: <MoreIcon /> },
]

/** 「更多」二级层里的入口（侧栏有、TabBar 放不下） */
export const MORE_NAV: NavDescriptor[] = [
  { key: 'workers', label: '执行节点', icon: <WorkersIcon /> },
]

// ── 看板来源参数（「跟随来源」的载体）────────────────────────────────────
//
// 为什么放 URL query 而不是 sessionStorage：来源是**这次进入**的属性，跟着导航走才不会有
// 「上次从项目点进来、这次从产品点进去却仍高亮项目」的串味；顺带满足可分享与刷新不变。
// 看板自己只对 `kind` / `status` / `stage` / `view` 增删键（拷贝现有 params 后再改），
// 所以多带这两个键不影响看板筛选，也不需要改看板。
//
// 已知偏差（待设计侧统一，本卡不改）：技术方案 v1.1 §3.1 把列表筛选叫 `listStatus`，
// 这里用 `fromStatus`；两份设计契约（design/screens/projects-all.md 与 components.md §ui/SidebarNav）
// 都只规定「跟随来源」的行为、没有规定参数名，`design/` 也不在本卡可改范围。
// 参数名只是地址栏形态，改起来是一处常量 + 一处读取，等设计侧定名后一起改。

/** 来源参数名：`from=projects` 表示从全局项目列表进入看板 */
export const BOARD_FROM_KEY = 'from'
/** 来源值：全局项目列表（导航项「项目」） */
export const BOARD_FROM_LIST = 'projects'
/** 全局项目列表当时的筛选（回程链接与面包屑首段用它，保证「点回去仍停在已关闭」） */
export const BOARD_FROM_STATUS_KEY = 'fromStatus'

/** 全局项目列表 → 看板：带上来源与当时的筛选（高亮 / 面包屑首段 / 回程链接都读它）。 */
export function boardPathFromList(projectId: string, listStatus: string): string {
  const params = new URLSearchParams([
    [BOARD_FROM_KEY, BOARD_FROM_LIST],
    [BOARD_FROM_STATUS_KEY, listStatus],
  ])
  return `/projects/${projectId}/tasks?${params.toString()}`
}

/** 看板 URL 的来源判定：只有明确的 `from=projects` 才算「项目」来源，其余（含无参数）都按「产品」兜底。 */
export function boardSourceOf(search: string): { fromList: boolean; listStatus: string } {
  const params = new URLSearchParams(search)
  return {
    fromList: params.get(BOARD_FROM_KEY) === BOARD_FROM_LIST,
    listStatus: params.get(BOARD_FROM_STATUS_KEY) ?? '',
  }
}

/** 面包屑首段「项目」的回程地址：带上列表当时的筛选（无筛选信息时落回本屏缺省值，由页面归一）。 */
export function projectsListPath(listStatus: string): string {
  return listStatus === '' ? '/projects' : `/projects?status=${encodeURIComponent(listStatus)}`
}

/** 路径 → 高亮项。前缀匹配与旧侧栏一致；
 *  `/queue` 保留给旧书签，不在新导航里高亮。
 *
 *  `/projects`（全局项目列表）是**精确**命中新项「项目」：只判等不判前缀，
 *  否则 `/projects/<项目号>/tasks` 这类下钻会跟着跳到「项目」。
 *  下钻（看板 / 任务详情）按**跟随来源**判定：URL 带 `from=projects` → 「项目」，否则「产品」。
 *  `/projects?status=closed` 这类 query 不影响等值命中（pathname 里没有 query）。 */
export function activeKeyOf(pathname: string, search = ''): NavKey | '' {
  if (pathname === '/inbox' || pathname.startsWith('/inbox/')) return 'inbox'
  if (pathname === '/products' || pathname.startsWith('/products/')) return 'products'
  if (pathname === '/workers' || pathname.startsWith('/workers/')) return 'workers'
  if (pathname === '/projects') return 'projects'
  if (pathname.startsWith('/projects/')) return boardSourceOf(search).fromList ? 'projects' : 'products'
  return ''
}
