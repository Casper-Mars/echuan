// features/projects-all/list-pages —— 全局项目列表的分页状态与「按已加载页重放」（纯逻辑，无 React）
//
// 规格对照：
//   design/screens/projects-all.md「数据来源」—— GET /v1/projects：不带 product_id（= 不按产品筛），
//     status=open|closed（缺省 = 全部），游标翻页：limit=10，下一页用上一页回的 next_after_id 作 after_id；
//     顺序（创建时间倒序）与集合全由服务端决定，前端不排序。
//   design/screens/projects-all.md「交互」—— 「加载更多」请求期间不重复追加同一页；失败后按钮恢复可点；
//     切筛选 = 列表回到第一页重新取（已加载的页丢弃）。
//   design/screens/projects-all.md「自动刷新」—— 已点过「加载更多」时刷新不缩回第一屏、不把滚动位置拉回顶部，
//     按已加载页逐页重放、已加载的行就地更新；「这一页取回 0 条」才判定没有更多，不拿「还有没有游标」当判据
//     （后端对任何一页都会回一个 next_after_id）。
//   技术方案 v1.1 §3.2（5 页重放上限；超过 5 页的部分不参与刷新）—— 上限是刻意取舍，本文件不取消它。
//
// ── 判定表（10 条）───────────────────────────────────────────────────────
// 每行一个判据 + 一个反例。这段逻辑连续三轮出过缺陷，所以判据写在这里，不只在代码里。
// 每条判据在交付里都对应一个在隔离实例上跑过的具体场景（见 PR「边界判定表 + 逐条实测」）。
//
// | # | 判据 | 依据 | 反例（那样写会错在哪） |
// |---|------|------|------------------------|
// | 1 | 「有没有更多」只看本页取回几条：满页 = 可能还有；少于一页 / 0 条 = 到头 | 设计正文「0 条才判定没有更多」，满页不能证明到头 | 用「去重后剩几条」判：整页重复被当成空页，分页区整块消失（第一轮 M1） |
// | 2 | 重放的尾巴按锚点切：锚点 = 本轮取到的最后一行，尾巴 = 上一轮里排在锚点之后的行 | 服务端顺序是 id DESC 单调序，锚点之后的行本轮没有否定它们 | 按 project_id 并集承接：本轮结果里消失的行（已不匹配筛选）被补回尾部且永不消失（第二轮 M2） |
// | 3 | 本轮已到头（短页 / 空页）时，上一轮的尾巴整份作废，hasMore=false、nextAfterId=0 | 本轮服务端已给出全集：尾巴里的行要么已不匹配筛选、要么已不存在 | 到头仍沿用上一轮 hasMore=true：按钮常驻、旧行继续被补回 |
// | 4 | 本轮没走到边界时 hasMore 沿用上一轮结论，**但窗口位移即作废上一轮的到头结论**（本轮末行 ≠ 上一轮末行，或上一轮是空表而本轮有行） | 窗口位移意味着重放只覆盖了新窗口的前 wanted 页，上一轮的末行已被顶出窗口；只有本轮真的看到短页 / 空页才有权说到头 | 把「已到头」冻成不可撤销：新项目顶入一位后旧末行被顶出窗口，按钮不回来，那一行再也取不到（第三轮 M3） |
// | 5 | 本轮没到头、且触到 5 页重放上限时，hasMore / 游标沿用上一轮结论（尾巴是快照） | 本轮没走到边界，它没有资格否定上一轮的边界结论；尾巴与游标必须成对承接 | 触上限时把游标换成第 5 页游标：点「加载更多」重取已显示过的窗口、整页重复（第一轮 M1）。实际后果：超过 5 页的尾巴与游标本轮不更新，见判据 8 |
// | 6 | 空页不增加已加载页数 | 否则 wanted 恒大于实际取到的页数，每轮刷新都多打一条取空页的请求 | 第一轮 m6 |
// | 7 | 本页写成功的行由调用方定点收敛（api.getProject 一次），按代隔离、按 update_time 仲裁、多条并存 | 写之后这一行的新状态在这一刻是已知的，不必等重放覆盖到它；但重放可能已经带回更新的版本 | 单槽会丢前一次收敛；不比 update_time 会一直显示本页写入时的旧快照；不比代会把旧筛选的收敛作用到新筛选上（第二轮 m8） |
// | 8 | 尾巴是**快照**：超过 5 页的部分永不进刷新窗口（技术方案 §3.2 的刻意取舍，**本卡不修**） | 封顶就是"这轮不读它们"；读不读得到只取决于用户点「加载更多」或重进本屏 | 把它当缺陷去"修"，等于取消上限。可见边界：本页自己写的行由判据 7 收敛（关掉即移除）；别人写的行长期陈旧，出口是「点它做一次写」或切筛选 / 重进本页 |
// | 9 | 按条数切尾巴（slice(已取条数)） | —— | 新项目把前缀顶偏一行时静默丢一行（第一轮 m2），已由判据 2 取代 |
// | 10 | **已终止的追加层只活到下一轮重放**：它记的「到头」只代表它那次请求的时刻，重放换了一份就整层让位 | 空页按判据 6 不增页数，`pages` 永远追不上 `fromPages`，靠页数比较无法让它退休 | 让终止层永久激活：它把判据 4 算出的「位移、可能还有」吞掉，末行从视图消失且按钮不回来（第四轮 M4） |
//
// 为什么这段只能靠黑盒观察兜住：本段明确不引入前端测试框架（硬边界），本文件没有单测。
// 上面 10 条判据的可观察面都在「连点加载更多 + 等一轮刷新 + 关一行 + 顶入一个新项目」的时序里，
// 所以取证方式是隔离实例上数行数、看请求日志，而不是断言内部状态。
import { api } from '../../api/client'
import type { Project } from '../../api/types'
import { serverStatusOf } from './status-filter'
import type { StatusFilter } from './status-filter'

/** 每页条数（design「数据来源」：limit=10；refs 的分页截图也是 10 行一页）。 */
export const PAGE_SIZE = 10

/**
 * 一轮刷新最多重放几页（技术方案 §3.2 的刻意取舍）。
 *
 * 封顶只限制**刷新读多少**，不限制**加载多少**：超出上限的行与游标由 replay() 一起承接（判据 2 / 5），
 * 所以「加载更多」在第 6 页之后仍然有效。
 */
export const REPLAY_MAX_PAGES = 5

/** 一页服务端结果（ProjectPage）经过本模块收敛后的样子。 */
export interface ListState {
  /** 这一份属于哪一代（= 筛选值）：页面据此判断「手上这份是不是当前筛选的」。 */
  key: StatusFilter
  items: Project[]
  /** 下一页的游标（0 = 没有可取的了）；跟着已加载的最后一页走，不是跟着重放上限走 */
  nextAfterId: number
  /** 还有下一页吗（分页区只在 true 时出现） */
  hasMore: boolean
  /** 已加载页数：下一轮刷新重放几页。**只记真实取到内容的页数**（判据 6） */
  pages: number
  /**
   * 本轮**真的从服务端取回**的行（不含按锚点承接的尾巴）。
   *
   * 用来给写后收敛（判据 7）收口：这一行一旦重新出现在服务端这一轮的窗口里，
   * 就以服务端为准，本页记的快照（含「已不匹配所以去掉」）作废。承接来的尾巴不算数——
   * 它本来就是上一轮的快照，会把已关掉的行再带回来。
   */
  fetchedIds: string[]
}

/** 上一轮已加载的状态（页面用 ref 存着，重放时读）。只给 replay 用，不含 key。 */
export interface PreviousList {
  pages: number
  rows: Project[]
  nextAfterId: number
  hasMore: boolean
}

/**
 * 本页写成功的行（写后定点收敛，判据 7）。
 *
 * 一次性收敛多条（连续关两行也不会丢前一次），并按代隔离（返工 m8）：
 *   * rows 的 value 为 null = 这一行已不再匹配当前筛选（例如在「进行中」下关掉了它），渲染时去掉；
 *   * 非 null = 用服务端回来的最新行替换列表里那一行，**但只在它不旧于列表里那一行时**（比 update_time）；
 *   * key = 记下它属于哪一代；key 与当前代不符时整份忽略，旧筛选的收敛不会作用到新筛选上。
 */
export interface WrittenRows {
  key: StatusFilter
  rows: ReadonlyMap<string, Project | null>
}

/**
 * 「加载更多」追加的那几页（页面级的叠加层）。
 *
 * 与 ListState 分开的原因：ListState 是 useAutoRefresh 的响应（唯一真相是服务端那一轮重放），
 * 追加的页在下一轮刷新到达前只存在于本地；当重放结果已经覆盖到这些页（data.pages > fromPages）
 * 时本层自动让位，页面不会出现两份同样的行。
 */
export interface MoreState {
  key: StatusFilter
  /** 从 fromPages 之后开始追加的行 */
  fromPages: number
  rows: Project[]
  /** 追加到第几页（= 页面渲染用 pages） */
  pages: number
  nextAfterId: number
  hasMore: boolean
  /**
   * 造出这一层时手上那一份重放结果（按身份比较，不是按内容）。
   *
   * 只对**已终止**（取回 0 条 / 短页）的追加层有意义：那一层记的「到头」是它那次请求时刻的结论，
   * 一旦又跑过一轮重放（`source !== current`），真值就该交给本轮重放——否则它会把重放按
   * 判据 4 算出的「窗口位移、可能还有」永久遮蔽掉（返工 M4）。
   */
  source: ListState | null
}

/** 取一页；afterId 为 0 / undefined = 第一页。 */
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
 * 按「已加载页数」重放（刷新 / 写后补拉走这条路径）。判据见文件头的判定表 1–6。
 *
 * @param previous 上一轮已加载的进度（首屏 / 切筛选后为 undefined）——重放 previous.pages 页，
 *                 最多 REPLAY_MAX_PAGES 页；超出上限的行按锚点承接（判据 2）
 */
export async function replay(status: StatusFilter, previous?: PreviousList): Promise<ListState> {
  const wanted = Math.max(1, previous?.pages ?? 1)
  const limit = Math.min(wanted, REPLAY_MAX_PAGES)

  let afterId = 0
  let items: Project[] = []
  let fetched = 0
  /** 重放读到的最后一个游标（= 已取回内容的下一页起点） */
  let cursor = 0
  /** 本轮服务端是否已给出「到头」（短页或空页） */
  let ended = false

  for (let page = 0; page < limit; page += 1) {
    const result = await fetchPage(status, afterId)
    fetched += 1
    cursor = result.nextAfterId
    if (result.items.length === 0) {
      ended = true
      break
    }
    items = items.concat(result.items)
    afterId = result.nextAfterId
    if (result.items.length < PAGE_SIZE) {
      ended = true
      break
    }
    // 目标页数已取完（没走到边界，也没触上限）
    if (fetched >= wanted) break
  }

  // 判据 4：本轮已到头 ⇒ 本轮结果就是全集，上一轮的尾巴整份作废。
  // 这一步同时挡掉两种缺陷：已不匹配筛选的行被补回（M2）、到头后 hasMore 被上一轮的 true 覆盖。
  if (ended) {
    return {
      key: status,
      items,
      nextAfterId: 0,
      hasMore: false,
      pages: items.length === 0 ? 1 : Math.max(1, fetched),
      fetchedIds: items.map((project) => project.project_id),
    }
  }

  // 判据 4：本轮没走到边界（页都取满了、也没到头）⇒ 边界结论沿用上一轮，
  // **但窗口位移即作废上一轮的「到头」结论**：
  //   * 上一轮点到 0 条（hasMore=false、窗口 = P1..P20），这一轮有人新建了项目（新 id 最大、进窗口首位），
  //     重放两页拿回 N + P1..P19 —— 两页都满、服务端没说"还有"，可 P20 已经被顶出窗口；
  //   * 此时若继续沿用 false，按钮不回来，P20 在本会话内再也取不到（第三轮 M3）。
  // 判据的依据：满页只能证明「可能还有」；只有真的看到短页 / 空页的那一轮才有权断言到头。
  // 反方向的稳态由「末行 identity 相同」保证：窗口没动时结论照旧沿用，按钮不会自己回来。
  const capped = wanted > fetched && previous !== undefined
  if (!capped) {
    const lastId = items.length === 0 ? '' : items[items.length - 1].project_id
    const previousLastId = previous === undefined || previous.rows.length === 0 ? '' : previous.rows[previous.rows.length - 1].project_id
    const shifted =
      previous !== undefined && (previousLastId === '' ? items.length > 0 : lastId !== previousLastId)
    return {
      key: status,
      items,
      nextAfterId: cursor,
      hasMore: previous === undefined ? true : previous.hasMore || shifted,
      pages: Math.max(1, fetched),
      fetchedIds: items.map((project) => project.project_id),
    }
  }

  const anchorId = items.length === 0 ? '' : items[items.length - 1].project_id
  const anchorAt = anchorId === '' ? -1 : previous.rows.findIndex((project) => project.project_id === anchorId)
  // 判据 2：只承接「上一轮里排在锚点之后」的行。锚点找不到（换过筛选 / 数据大改）就不承接——
  // 宁可少显示（下一次「加载更多」会从游标重新取），也不把可能已不匹配的行补回来。
  const tail = anchorAt >= 0 ? previous.rows.slice(anchorAt + 1) : []

  return {
    key: status,
    items: items.concat(tail),
    // 承接成功时下一页从上一轮的游标继续（判据 5）；没承接就从本轮最后一个游标继续
    nextAfterId: tail.length > 0 ? previous.nextAfterId : cursor,
    hasMore: previous.hasMore,
    pages: wanted,
    // 尾巴不算「服务端这一轮说过的行」——它是上一轮的快照（判据 8）
    fetchedIds: items.map((project) => project.project_id),
  }
}

/** 页面渲染用的合并视图：ListState（服务端那一轮的真相）叠加追加页与写后收敛。 */
export interface ListView {
  rows: Project[]
  hasMore: boolean
  nextAfterId: number
  pages: number
}

export const EMPTY_VIEW: ListView = { rows: [], hasMore: false, nextAfterId: 0, pages: 1 }

/**
 * 追加层是否仍然有效。四条，缺一条就让位给本轮重放：
 *
 * 1. 代要对得上；
 * 2. 已终止（取回 0 条 / 短页）的层只在**造它的那一轮重放**上有效——重放换了一份就作废（返工 M4）。
 *    这一条不能靠 `pages` 比较兜住：空页按判据 6 不增页数，`pages` 永远追不上 `fromPages`，
 *    终止层会永久激活、把位移后的 `hasMore=true` 吞掉；
 * 3. 重放还没覆盖到追加的页（覆盖到了就以重放为准，避免两份同样的行）；
 * 4. 没终止的层照旧有效（它的游标/边界就是最新一次请求的结论）。
 */
function activeMore(current: ListState, more: MoreState | null): MoreState | null {
  if (more === null) return null
  if (more.key !== current.key) return null
  if (!more.hasMore && more.source !== null && more.source !== current) return null
  if (current.pages > more.fromPages) return null
  return more
}

/**
 * 判据 7：把「本页刚写成功的那几行」收敛进视图。
 *
 * 三条约束都在这里落地：
 *   * 代不符 → 整份忽略（旧筛选的收敛不能作用到新筛选上，m8①）；
 *   * value 为 null → 去掉那一行；
 *   * value 非 null → 就地替换，但只在它不旧于列表里那一行时（比 update_time，m8②）；
 *     顺序不动。
 */
function applyWritten(rows: Project[], written: WrittenRows | null, key: StatusFilter): Project[] {
  if (written === null || written.key !== key || written.rows.size === 0) return rows
  const next: Project[] = []
  for (const project of rows) {
    const entry = written.rows.get(project.project_id)
    if (entry === undefined) {
      next.push(project)
      continue
    }
    if (entry === null) continue
    next.push(isNotOlder(entry, project) ? entry : project)
  }
  return next
}

/** a 是否不旧于 b（ISO 文本时间可直接比较；任一方为空串时按「不知道」处理，不替换） */
function isNotOlder(a: Project, b: Project): boolean {
  if (a.update_time === '' || b.update_time === '') return false
  return a.update_time >= b.update_time
}

export function viewOf(current: ListState | undefined, more: MoreState | null, written: WrittenRows | null = null): ListView {
  if (current === undefined) return EMPTY_VIEW
  const active = activeMore(current, more)
  if (active === null) {
    return {
      rows: applyWritten(current.items, written, current.key),
      hasMore: current.hasMore,
      nextAfterId: current.nextAfterId,
      pages: current.pages,
    }
  }
  return {
    rows: applyWritten(current.items.concat(active.rows), written, current.key),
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
 * 把「加载更多」取回的一页并进追加层。判据 1 / 6。
 *
 * - 取回 0 条 = 到头：hasMore=false（分页区整块消失），**页数不增加**（判据 6）；
 * - 少于一页 = 到头；满页 = 可能还有；
 * - 去重只为渲染：上一轮刷新插入新项目会让游标窗口重叠一行，重复追加同一页是硬缺陷。
 */
export function appendPage(
  status: StatusFilter,
  target: MoreTarget,
  page: { items: Project[]; nextAfterId: number },
  rendered: readonly Project[],
  source: ListState,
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
    hasMore: !empty && page.items.length >= PAGE_SIZE,
    source,
  }
}
