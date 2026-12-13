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
// 本卡（issue #289 入口卡）只让 `/projects` 精确命中新项；`#/projects/*` 下钻的「跟随来源」高亮
// 属同段的列表屏卡，这里维持旧口径（下钻仍高亮父域「产品」）。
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

/** 路径 → 高亮项。前缀匹配与旧侧栏一致；`/projects/*` 下钻高亮父域「产品」；
 *  `/queue` 保留给旧书签，不在新导航里高亮。
 *
 *  `/projects`（全局项目列表）是**精确**命中新项「项目」：只判等不判前缀，
 *  否则 `/projects/<项目号>/tasks` 这类下钻会跟着跳到「项目」，
 *  而本卡的下钻高亮维持旧口径（仍按「产品」；跟随来源是列表屏卡的范围）。
 *  query 不参与判定（调用方只传 pathname），`/projects?status=closed` 因此仍命中「项目」。 */
export function activeKeyOf(pathname: string): NavKey | '' {
  if (pathname === '/inbox' || pathname.startsWith('/inbox/')) return 'inbox'
  if (pathname === '/products' || pathname.startsWith('/products/')) return 'products'
  if (pathname === '/workers' || pathname.startsWith('/workers/')) return 'workers'
  if (pathname === '/projects') return 'projects'
  if (pathname.startsWith('/projects/')) return 'products'
  return ''
}
