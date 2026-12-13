// features/projects-all/list-pages —— 全局项目列表的分页状态与"按已加载页重放"（纯逻辑，无 React）
//
// 规格对照：
//   design/screens/projects-all.md「数据来源」—— `GET /v1/projects`：不带 `product_id`（= 不按产品筛），
//     `status=open|closed`（缺省 = 全部），游标翻页：`limit=10`，下一页用上一页回的 `next_after_id`
//     作 `after_id`；顺序（创建时间倒序）与集合全由服务端决定，前端不排序。
//   design/screens/projects-all.md「交互」—— 「加载更多」请求期间不重复追加同一页；失败后按钮恢复可点；
//     切筛选 = 列表回到第一页重新取（已加载的页丢弃）。
//   design/screens/projects-all.md「自动刷新」—— 已点过「加载更多」时刷新**不缩回第一屏、不把滚动位置
//     拉回顶部**，按已加载页逐页重放、已加载的行就地更新；「这一页取回 0 条」才判定没有更多，
//     不拿「还有没有游标」当判据（后端对任何一页都会回一个 `next_after_id`）。
//
// 为什么单独成文件：页面里只剩"渲染 + 交互状态"，翻页/重放的判据（页大小、上限、有没有更多、
// 重放后的尾巴怎么承接）都在这一处，读代码的人不必在 JSX 里拼凑。
import { api } from '../../api/client'
import type { Project } from '../../api/types'
import { serverStatusOf } from './status-filter'
import type { StatusFilter } from './status-filter'

/** 每页条数（design「数据来源」：`limit=10`；refs 的分页截图也是 10 行一页）。 */
export const PAGE_SIZE = 10

/**
 * 一轮刷新最多重放几页（卡片的「上限 5 页」）。
 *
 * 为什么要封顶：自动刷新每 30s 一轮，页数越多单轮请求越多；超过上限的已加载行**不丢**——
 * 见 `replay()` 的「尾巴原样承接」，用户看到的第一屏与滚动位置都不变。
 */
export const REPLAY_MAX_PAGES = 5

/** 一页服务端结果（`ProjectPage`）经过本模块收敛后的样子。 */
export interface ListState {
  /** 这一份属于哪一代（= 筛选值）：页面据此判断"手上这份是不是当前筛选的"。 */
  key: StatusFilter
  items: Project[]
  /** 下一页的游标（0 = 没有可取的了） */
  nextAfterId: number
  /** 还有下一页吗（分页区只在 true 时出现） */
  hasMore: boolean
  /** 已加载页数：下一轮刷新重放几页 */
  pages: number
}

/**
 * 「加载更多」追加的那几页（页面级的叠加层）。
 *
 * 与 `ListState` 分开的原因：`ListState` 是 `useAutoRefresh` 的响应（唯一真相是服务端那一轮重放），
 * 追加的页在下一轮刷新到达前只存在于本地；当重放结果已经覆盖到这些页（`data.pages > fromPages`）
 * 时本层自动让位，页面不会出现两份同样的行。
 */
export interface MoreState {
  key: StatusFilter
  /** 从 `fromPages` 之后开始追加的行 */
  fromPages: number
  rows: Project[]
  /** 追加到第几页（= 页面渲染用 `pages`） */
  pages: number
  nextAfterId: number
  hasMore: boolean
}

/** 取一页；`afterId` 为 0 / undefined = 第一页。 */
export function fetchPage(status: StatusFilter, afterId: number): Promise<{ items: Project[]; nextAfterId: number }> {
  return api
    .listProjectPage({
      status: serverStatusOf(status),
      limit: PAGE_SIZE,
      afterId: afterId === 0 ? undefined : afterId,
    })
    .then((page) => ({ items: page.items, nextAfterId: page.next_after_id }))
}

/**
 * 按「已加载页数」重放（刷新 / 写后补拉走这条路径）。
 *
 * @param targetPages 上一轮已加载的页数（首屏 = 1）——重放这么多页，最多 `REPLAY_MAX_PAGES` 页
 * @param previousRows 上一轮渲染出来的行；只在页数超过重放上限时用到，用来把超出部分原样承接
 *
 * 「有没有更多」的判据：最后一页取回 `PAGE_SIZE` 条 → 可能还有；少于 `PAGE_SIZE` 条 → 到头
 * （少于满页就是最后一页），取回 0 条同样到头。**不看游标是否存在**。
 */
export async function replay(
  status: StatusFilter,
  targetPages: number,
  previousRows: readonly Project[],
): Promise<ListState> {
  const wanted = Math.max(1, targetPages)
  const limit = Math.min(wanted, REPLAY_MAX_PAGES)

  let afterId = 0
  let items: Project[] = []
  let fetched = 0
  let hasMore = true

  for (let page = 0; page < limit; page += 1) {
    const result = await fetchPage(status, afterId)
    fetched += 1
    if (result.items.length === 0) {
      hasMore = false
      break
    }
    items = items.concat(result.items)
    afterId = result.nextAfterId
    hasMore = result.items.length >= PAGE_SIZE
    if (!hasMore) break
    // 首页（目标只有一页）不再往下取：首屏只发一条请求
    if (fetched >= wanted) break
  }

  // 超出重放上限的尾巴：原样承接（不缩回第一屏、不丢行、不把滚动拉回顶部）。
  // 页序是服务端定的 `id DESC`，重放覆盖的就是最前面那几页，所以"按条数切尾"是稳定的；
  // 按 project_id 再去一次重，兜住"重放期间有人新建项目把前缀顶偏一行"的窗口。
  if (wanted > fetched) {
    const seen = new Set(items.map((project) => project.project_id))
    const tail = previousRows
      .slice(items.length)
      .filter((project) => !seen.has(project.project_id))
    items = items.concat(tail)
  }

  return {
    key: status,
    items,
    nextAfterId: afterId,
    // 尾巴还在时仍可能有更多：沿用最后一页"是否满页"的结论（满页 = true）
    hasMore: items.length > 0 && hasMore,
    // 未取到内容（筛后为空 / 第一页就空了）时页数归 1，别让下一轮从空表重放多页
    pages: items.length === 0 ? 1 : Math.max(fetched, wanted),
  }
}

/** 页面渲染用的合并视图：`ListState`（服务端那一轮的真相）叠加未覆盖的追加页。 */
export interface ListView {
  rows: Project[]
  hasMore: boolean
  nextAfterId: number
  pages: number
}

export const EMPTY_VIEW: ListView = { rows: [], hasMore: false, nextAfterId: 0, pages: 1 }

/** 追加层是否仍然有效：同一代、且重放结果还没覆盖到追加的页。 */
function activeMore(current: ListState, more: MoreState | null): MoreState | null {
  if (more === null) return null
  if (more.key !== current.key) return null
  if (current.pages > more.fromPages) return null
  return more
}

export function viewOf(current: ListState | undefined, more: MoreState | null): ListView {
  if (current === undefined) return EMPTY_VIEW
  const active = activeMore(current, more)
  if (active === null) {
    return { rows: current.items, hasMore: current.hasMore, nextAfterId: current.nextAfterId, pages: current.pages }
  }
  return {
    rows: current.items.concat(active.rows),
    hasMore: active.hasMore,
    nextAfterId: active.nextAfterId,
    pages: active.pages,
  }
}

/** 点「加载更多」时要对齐的三个量：从哪个游标取、追加到第几页、已有哪些行。 */
export interface MoreTarget {
  afterId: number
  fromPages: number
  rows: Project[]
  pages: number
}

export function moreTargetOf(current: ListState, more: MoreState | null): MoreTarget {
  const active = activeMore(current, more)
  if (active === null) {
    return { afterId: current.nextAfterId, fromPages: current.pages, rows: [], pages: current.pages }
  }
  return { afterId: active.nextAfterId, fromPages: active.fromPages, rows: active.rows, pages: active.pages }
}

/**
 * 把「加载更多」取回的一页并进追加层。
 *
 * - 取回 0 条 = 没有更多：`hasMore=false`，分页区整块消失（没有按钮，也没有「没有更多了」文案）；
 * - 满页 = 可能还有；少于一页 = 到头；
 * - 按 `project_id` 去重：上一轮刷新插入新项目会让游标窗口重叠一行，重复追加同一页是硬缺陷。
 */
export function appendPage(
  status: StatusFilter,
  target: MoreTarget,
  page: { items: Project[]; nextAfterId: number },
  rendered: readonly Project[],
): MoreState {
  const seen = new Set(rendered.map((project) => project.project_id))
  const fresh = page.items.filter((project) => !seen.has(project.project_id))
  const empty = page.items.length === 0
  return {
    key: status,
    fromPages: target.fromPages,
    rows: target.rows.concat(fresh),
    pages: empty ? target.pages : target.pages + 1,
    nextAfterId: page.nextAfterId,
    hasMore: empty ? false : fresh.length > 0 && page.items.length >= PAGE_SIZE,
  }
}
