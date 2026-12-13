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
// 两条容易写错的边界（返工 M1 / m2 就是它们）：
//   ① 重放有 5 页上限，但**加载没有上限**。超过上限的已加载行与它们的游标必须一起被承接：
//      只承接行、不承接游标，用户点「加载更多」就会拿第 5 页的游标重取已显示过的行。
//   ② 「有没有更多」只看本页取回几条（满页 = 可能还有，少于一页 / 0 条 = 到头）。
//      不能拿「去重后还剩几条」当判据——整页重复不是空页，按它判会把按钮误藏。
import { api } from '../../api/client'
import type { Project } from '../../api/types'
import { serverStatusOf } from './status-filter'
import type { StatusFilter } from './status-filter'

/** 每页条数（design「数据来源」：`limit=10`；refs 的分页截图也是 10 行一页）。 */
export const PAGE_SIZE = 10

/**
 * 一轮刷新最多重放几页。
 *
 * 为什么要封顶：自动刷新每 30s 一轮，页数越多单轮请求越多。封顶只限制**刷新读多少**，
 * 不限制**加载多少**——超出上限的已加载行由 `replay()` 原样承接，它们的游标也一起承接，
 * 所以「加载更多」在第 6 页之后仍然可用，见文件头 ①。
 */
export const REPLAY_MAX_PAGES = 5

/** 一页服务端结果（`ProjectPage`）经过本模块收敛后的样子。 */
export interface ListState {
  /** 这一份属于哪一代（= 筛选值）：页面据此判断"手上这份是不是当前筛选的"。 */
  key: StatusFilter
  items: Project[]
  /** 下一页的游标（0 = 没有可取的了）；**跟着已加载的最后一页走**，不是跟着重放上限走 */
  nextAfterId: number
  /** 还有下一页吗（分页区只在 true 时出现） */
  hasMore: boolean
  /** 已加载页数：下一轮刷新重放几页 */
  pages: number
}

/** 上一轮已加载的状态（页面用 ref 存着，重放时读）。只给 `replay` 用，不含 key。 */
export interface PreviousList {
  pages: number
  rows: Project[]
  nextAfterId: number
  hasMore: boolean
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
 * @param previous 上一轮已加载的状态（首屏 / 切筛选后为 undefined）——重放 `previous.pages` 页，
 *                 最多 `REPLAY_MAX_PAGES` 页；超出的行与**游标**整份承接
 *
 * 「有没有更多」的判据：最后一页取回 `PAGE_SIZE` 条 → 可能还有；少于一页或 0 条 → 到头。
 * 只看本页取回几条，不看游标、不看去重结果。
 */
export async function replay(status: StatusFilter, previous?: PreviousList): Promise<ListState> {
  const wanted = Math.max(1, previous?.pages ?? 1)
  const limit = Math.min(wanted, REPLAY_MAX_PAGES)

  let afterId = 0
  let items: Project[] = []
  let fetched = 0
  let hasMore = true
  /** 重放读到的最后一个游标（= 已取回内容的下一页起点） */
  let cursor = 0

  for (let page = 0; page < limit; page += 1) {
    const result = await fetchPage(status, afterId)
    fetched += 1
    cursor = result.nextAfterId
    if (result.items.length === 0) {
      hasMore = false
      break
    }
    items = items.concat(result.items)
    afterId = result.nextAfterId
    hasMore = result.items.length >= PAGE_SIZE
    if (!hasMore) break
    // 目标只有一页时不再往下取：首屏只发一条请求
    if (fetched >= wanted) break
  }

  /**
   * 超出重放上限的尾巴：**行与游标一起承接**（M1）。
   *
   * 只承接行不承接游标，会把第 5 页的游标留给「加载更多」——那正好是已经显示过的窗口，
   * 取回来整页重复、去重后为 0 条，按钮就被误判成到头并整块消失。
   * 按 `project_id` 选尾巴（m2）：重放期间有人新建项目会把前缀顶偏一行，
   * 按条数切会静默丢掉边界上的那一行；按"上一轮有、这一轮没取到"补，行数不会少。
   */
  const carried = wanted > fetched && previous !== undefined
  if (carried) {
    const seen = new Set(items.map((project) => project.project_id))
    items = items.concat(previous.rows.filter((project) => !seen.has(project.project_id)))
  }

  return {
    key: status,
    items,
    // 尾巴还在时，下一页的起点仍是上一轮那个游标（= 第 wanted 页之后）
    nextAfterId: carried ? previous.nextAfterId : cursor,
    hasMore: items.length === 0 ? false : carried ? previous.hasMore : hasMore,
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

/** 点「加载更多」时要对齐的几个量：从哪个游标取、追加到第几页、已有哪些行。 */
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
 * 「还有没有更多」只看本页取回几条（满页 = 可能还有；少于一页或 0 条 = 到头）。
 * **不看去重后剩几条**：整页重复是游标错了的信号，不是空页；按它判会把按钮误藏（M1）。
 * 去重只为渲染：上一轮刷新插入新项目会让游标窗口重叠一行，重复追加同一页是硬缺陷。
 */
export function appendPage(
  status: StatusFilter,
  target: MoreTarget,
  page: { items: Project[]; nextAfterId: number },
  rendered: readonly Project[],
): MoreState {
  const seen = new Set(rendered.map((project) => project.project_id))
  const fresh = page.items.filter((project) => !seen.has(project.project_id))
  return {
    key: status,
    fromPages: target.fromPages,
    rows: target.rows.concat(fresh),
    pages: target.pages + 1,
    nextAfterId: page.nextAfterId,
    hasMore: page.items.length >= PAGE_SIZE,
  }
}
