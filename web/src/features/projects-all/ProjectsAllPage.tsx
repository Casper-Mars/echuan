// features/projects-all/ProjectsAllPage —— 全局项目列表（`#/projects`，issue #289 一级入口「项目」）
//
// 规格对照：
//   design/screens/projects-all.md   页头只有标题「项目」+「按状态筛选」下拉（默认「进行中」；不显示项目总数、
//                                    没有「新建项目」）；表格列 = 序号 · 项目（名 + 所属产品 chip + 编号）·
//                                    状态 · 更新时间 · 操作；分页区只在「还有下一页」时出现一个「加载更多」，
//                                    不显示页码、不显示「共 N 个 / 已加载 N 个」；七态
//                                    default / loading / error / filtered-empty / loading-more /
//                                    load-more-error / no-more；行点击 → 只读抽屉，行内动作 stopPropagation；
//                                    「关闭」409 → 二次确认（还有 N 个未完成任务…）→ force 重发；
//                                    「自动刷新」按已加载页重放、不缩回第一屏、不把滚动拉回顶部。
//   design/components.md             §ui/DataTable（首列加粗、<768 转卡片式行 + data-label）、§ui/StatusPill、
//                                    §ui/SelectField、§ui/Alert（错误条 + 重试）、§ui/EmptyState、§ui/SkeletonCard、
//                                    §ui/Button、§ui/Chip、§ui/ConfirmModal；§ui/SidebarNav「跟随来源」（看板的
//                                    高亮与面包屑首段跟随进入路径，本屏进看板带来源参数，见 features/shell/nav）。
//   技术方案 v1.1 §3.1（query 承载筛选）/ §3.2（按已加载页重放刷新）/ §3.3（列定义共用）/ §4（导航、路由、
//                                    全局列表页与来源跟随）；§8「观测」第 2 条（列表错误条带服务端 request_id，
//                                    用户报错后可按 id 去服务端访问日志对账；取不到时错误条回到原样）。
//
// 行契约：列构成与行内操作**不写在本文件**，来自 features/projects/project-columns（两页共用一份）；
//   本屏只提供三枚动作回调（打开看板 / 关闭 / 重开）与产品名映射，页面状态机（换代键 / 分页与重放 /
//   追加层 / 首屏两态 / 空态分层 / 抽屉反查 / 写后刷新）全部留在这里。
//
// 分层：只 import ui / api / hooks / lib 与 features 内既有件（错误条走 ui/Alert），不直接 import Mantine。
//   样式见 projects-all.css（只消费令牌；表格列宽与 table-layout 在本屏 CSS）。
//
// 不做（design「不做」）：搜索、按产品筛选、批量关闭 / 重开、页码翻页、本屏「新建项目」、总数 / 页码字段、
//   改产品下那个列表的默认筛选与分页行为、改看板与任务页面。
import { useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { api } from '../../api/client'
import type { Project } from '../../api/types'
import { useAutoRefresh } from '../../hooks/useAutoRefresh'
import { REFRESH_INTERVALS, describeError } from '../../lib/refresh'
import { Alert, Button, DataTable, EmptyState, SelectField, SkeletonCard } from '../../ui'
import { ProjectDetailSheet } from '../projects/ProjectDetailSheet'
import { projectColumns } from '../projects/project-columns'
import { ProjectWriteModal } from '../projects/ProjectWriteModal'
import type { WriteFlow } from '../projects/ProjectWriteModal'
import {
  httpDetail,
  isUnfinishedConflict,
  messageOf,
  toWriteError,
  unfinishedCountOf,
  writeErrorTitle,
} from '../projects/projectWrite'
import type { ProjectWriteError } from '../projects/projectWrite'
import { boardPathFromList } from '../shell/nav'
import {
  appendPage,
  fetchPage,
  moreTargetOf,
  replay,
  viewOf,
} from './list-pages'
import type { ListState, MoreState, PreviousList, WrittenRows } from './list-pages'
import { requestIdOf } from './request-id'
import { asStatusFilter, STATUS_FILTERS, statusSearchOf } from './status-filter'
import type { StatusFilter } from './status-filter'
import './projects-all.css'

/** 首屏骨架卡片数：design/screens/projects-all.md loading 态「表格位置 3 个骨架卡片」。 */
const SKELETON_CARDS = 3

/** 重拉中（换代键不匹配）表体骨架行数：与 ui/DataTable 的缺省加载行一致。 */
const SKELETON_ROWS = 3

/** 稳定的空映射（产品名未取到 / 取失败）：chip 退化为产品编号，列表照常显示、不报错。 */
const NO_PRODUCT_NAMES: ReadonlyMap<string, string> = new Map()

/** 上一轮已加载的进度 + 它属于哪一代（key 用来拒绝上一代的进度，见 progressRef）。 */
type Progress = PreviousList & { key: StatusFilter }

export function ProjectsAllPage() {
  const { pathname, search } = useLocation()
  const navigate = useNavigate()

  // 地址栏是筛选的唯一真相（方案 §3.1）：不从 localStorage 恢复、不与产品下那个列表共享记忆。
  const rawStatus = new URLSearchParams(search).get('status')
  const status = asStatusFilter(rawStatus)

  // 缺省值 / 非法值归一后**replace**进地址栏（不新增历史记录）：
  //   * 直接输 `#/projects` → `?status=open`（默认值也必须在 URL 里，A15 刷新才能复现）；
  //   * 手改成 `status=bogus` 再刷新 → 落回「进行中」且地址被纠正，不空白、不报错。
  useEffect(() => {
    if (rawStatus === status) return
    navigate(`${pathname}${statusSearchOf(search, status)}`, { replace: true })
  }, [rawStatus, status, pathname, search, navigate])

  /**
   * 「加载更多」追加的页（叠加层，契约见 list-pages.ts 的 MoreState）：
   * 与 `useAutoRefresh` 的响应分开——重放结果覆盖到这些页时本层自动让位，不出现两份同样的行。
   */
  const [more, setMore] = useState<MoreState | null>(null)
  /**
   * 本页刚写成功的行（写后定点收敛，判据 7）：按 project_id 存，连续写两行不会丢前一次；
   * value 为 null = 它已不匹配当前筛选，渲染时去掉。key = 属于哪一代，切筛选整份换掉。
   */
  const [written, setWritten] = useState<WrittenRows | null>(null)

  /**
   * 上一轮已加载的进度（页数 / 行 / 游标 / 有没有更多），只给 `load` 在请求时刻读。
   *
   * 带 `key` 且**只在 effect 里写**（返工 m4）：渲染期写 ref 在 StrictMode 双渲染 / 并发渲染下，
   * 被丢弃的那一次渲染也会落进去；而 `load` 必须拿到"已经提交给屏幕的那一版"。
   * `key` 不是死字段：切筛选后上一代的进度仍在 ref 里，请求要靠它认出"这份不是当前代的"并从头取。
   */
  // hasMore 初值是 true：还没取过数据时，不能替服务端断言「到头」（首屏会因为继承一个 false 而不显示按钮）
  const progressRef = useRef<Progress>({ key: status, pages: 1, rows: [], nextAfterId: 0, hasMore: true })

  /**
   * 这一轮失败原因里的服务端 `request_id`（运维对账用；取不到就是空串）。
   *
   * 为什么是 ref 而不是 state：`useAutoRefresh` 的 `load` 契约是「只取数、不得 setState」，
   * 而这份 id 只是同一个失败的附带信息——失败本身已由 hook 写进 `error` 并触发渲染，
   * 所以在这里同步记下、渲染时直接读就够，不额外制造一轮 state 更新。
   */
  const failureRequestIdRef = useRef('')

  const { data, error, refresh } = useAutoRefresh<ListState>({
    intervalMs: REFRESH_INTERVALS.projects,
    scope: status,
    // 刷新 = 按已加载页逐页重放（首屏 1 页；点过「加载更多」后 2 页…，重放上限 5 页）。
    // 超过上限的已加载行与它们的游标由 replay() 一起承接，所以第 6 页之后「加载更多」仍然有效。
    load: () => {
      // 只有「这一代已经渲染出行」才算有上一轮进度：首屏 / 切筛选后的首拉都从第一页开始，
      // 也不能把初始进度里的 hasMore 当成服务端的边界结论。
      const progress = progressRef.current
      const hasProgress = progress.key === status && progress.rows.length > 0
      return replay(status, hasProgress ? progress : undefined).then(
        (value) => {
          // 成功：上一次失败的标识立刻作废，不让旧 id 挂在新一轮上（失败时 hook 会清掉 error，
          // 这里先清是为了「先失败后成功」的中间帧读到空值也不会显示过期 id）
          failureRequestIdRef.current = ''
          return value
        },
        (err: unknown) => {
          // 先记 id 再抛出：hook 的失败分支随后写 error，那一帧渲染就能读到同一个值
          failureRequestIdRef.current = requestIdOf(err)
          throw err
        },
      )
    },
  })

  // 首屏两态：还没有任何一代数据时，loading = 无错误、error = 有错误。首屏两态下拉都不出现。
  const firstLoadLoading = data === undefined && error === ''
  const firstLoadError = data === undefined && error !== ''
  // 当前代：响应 key 与当前筛选不一致 ⇒ 这一代还在路上（重拉中），不用旧代数据充数。
  const current = data?.key === status ? data : undefined
  const view = viewOf(current, more, written)

  // 把"渲染出来的这一版"（含追加层）记进进度，供下一轮重放读取。
  // 只在这一代的数据到手后才写：重拉中（current === undefined）写进去会把 1 页的临时态当成已加载页数。
  useEffect(() => {
    if (current === undefined) return
    progressRef.current = {
      key: status,
      pages: view.pages,
      rows: view.rows,
      nextAfterId: view.nextAfterId,
      hasMore: view.hasMore,
    }
  }, [current, status, view.pages, view.rows, view.nextAfterId, view.hasMore])

  /** 切筛选 = 一次导航（方案 §3.1：多一条历史记录），地址栏先变、列表按新筛选重取。 */
  const selectStatus = (value: string | null) => {
    if (value === null || value === status) return
    navigate(`${pathname}${statusSearchOf(search, asStatusFilter(value))}`)
  }

  // ── 所属产品名（一次映射，不按行发请求）────────────────────────────────
  // 项目行只带 `product_id`（api/types.ts 的 Project 无产品名字段），产品名由 `GET /v1/products`
  // 建 `product_id → name` 映射得到。**一次请求、只建一次映射**，映射缺失（取失败 / 产品已删 /
  // 不在返回里）→ chip 显示产品编号，不空白、不报错、不阻塞列表（design「列构成」）。
  //
  // **已知边界：只映射一次请求取到的第一页（≤50 个产品）**。本接口有 `limit`（缺省 50）与 `cursor`，
  // 但 api 面本卡只允许新增 `listProjectPage`，没有游标式的产品列表方法，所以第 51 个及以后的产品不在这张
  // 映射里。可见表现（设计认可的合法态）：那些行的 chip 显示产品编号（mono + title 兜全值），
  // 列表照常显示、不报错、不阻塞，也不为它们补发请求。真要取全得给 api 加一个 `listProductsPage`——
  // 那是 api 契约变更，不在本卡范围。
  const [productNames, setProductNames] = useState<ReadonlyMap<string, string>>(NO_PRODUCT_NAMES)
  useEffect(() => {
    let alive = true
    api.listProducts().then(
      (list) => {
        if (!alive) return
        const map = new Map<string, string>()
        for (const product of list.items) {
          if (product.name.trim() !== '') map.set(product.product_id, product.name)
        }
        setProductNames(map)
      },
      // 取不到就保持空映射：chip 用产品编号兜底，不在本屏弹错误条（这不是列表数据源）
      () => {
        if (alive) setProductNames(NO_PRODUCT_NAMES)
      },
    )
    return () => {
      alive = false
    }
  }, [])

  /**
   * 收敛条目的收口（判据 7）：这一行一旦重新出现在**本轮真的从服务端取回**的窗口里，
   * 就以服务端为准，本页记的快照（含「已不匹配所以去掉」）作废。
   * 只看 fetchedIds、不看承接来的尾巴——尾巴是上一轮的快照，会把已关掉的行再带回来。
   */
  useEffect(() => {
    if (written === null || current === undefined || written.key !== current.key) return
    const seen = new Set(current.fetchedIds)
    let stale = false
    for (const projectId of written.rows.keys()) {
      if (seen.has(projectId)) {
        stale = true
        break
      }
    }
    if (!stale) return
    const rows = new Map(written.rows)
    for (const projectId of [...rows.keys()]) {
      if (seen.has(projectId)) rows.delete(projectId)
    }
    setWritten({ key: written.key, rows })
  }, [current, written])

  // ── 加载更多 ──────────────────────────────────────────────────────────
  const [loadingMore, setLoadingMore] = useState(false)
  const [moreError, setMoreError] = useState('')

  /**
   * 取下一页并追加。判据与去重都在 list-pages 的 `appendPage`：
   * 本页取回满页 = 可能还有；少于一页或 0 条 = 到头（0 条时分页区整块消失）。
   * 判据只看本页取回几条，不看去重后剩几条——整页重复是游标错了，不该被当成空页把按钮藏掉（返工 M1）。
   * 请求期间按钮「加载中…」并禁用、同一页不会被追加两次；失败只让本区出现错误条，已加载的行不动。
   */
  const loadMore = () => {
    if (loadingMore || current === undefined || !view.hasMore) return
    const target = moreTargetOf(current, more)
    if (target.afterId === 0) return
    setLoadingMore(true)
    setMoreError('')
    fetchPage(status, target.afterId).then(
      (page) => {
        setLoadingMore(false)
        setMore(appendPage(status, target, page, view.rows, current))
      },
      (err: unknown) => {
        setLoadingMore(false)
        // 错误条文案与 design 一致：「加载更多失败：<原因>（GET /v1/projects）」+「重试」，按钮仍可再点
        setMoreError(describeError(err))
      },
    )
  }

  // ── 只读抽屉 ─────────────────────────────────────────────────────────
  // 打开状态只存 id（不复制行对象）：每次渲染按 id 从**当前视图**反查，刷新 / 写后重放后抽屉内容
  // 跟着当前行走；行不在当前视图（被筛掉 / 被关闭 / 刷新掉）→ 反查为 undefined → 抽屉自动关闭。
  const [detailId, setDetailId] = useState<string | null>(null)
  const detailProject =
    detailId === null ? undefined : view.rows.find((project) => project.project_id === detailId)
  const detailProductLabel =
    detailProject === undefined ? undefined : productNames.get(detailProject.product_id)

  /**
   * 切筛选 = 列表回到第一页重新取（已加载的页丢弃，design「交互」最后一条）。
   *
   * 三样按代的状态一起复位（返工 m3）：「加载更多」的追加层、这一区自己的错误条、开着的只读抽屉。
   * 少复位哪一样都会把上一代的界面残留带进新筛选——新筛选下挂着上一条「加载更多失败」，
   * 或者关掉抽屉切走再切回来抽屉自己又开。
   */
  useEffect(() => {
    setMore(null)
    setMoreError('')
    setDetailId(null)
    setWritten(null)
  }, [status])

  /**
   * 抽屉的反查失败要清零（返工 m3 的后半条）：只是"这一帧查不到"还不够，
   * 若不把 id 清掉，切走再切回同一筛选时抽屉会凭旧 id 自己重开。
   * 重拉中（current === undefined）时 view.rows 为空，这里同样清零——那一帧本就没有可显示的行。
   */
  useEffect(() => {
    if (detailId === null) return
    if (view.rows.some((project) => project.project_id === detailId)) return
    setDetailId(null)
  }, [detailId, view.rows])

  // ── 关闭 / 重开（design/flows.md F5，与产品下列表同一套口径）─────────────
  const [flow, setFlow] = useState<WriteFlow | null>(null)
  const [busy, setBusy] = useState(false)
  const [writeError, setWriteError] = useState<ProjectWriteError | null>(null)

  /**
   * 写后定点收敛（判据 7）：自己刚写过的那一行，新状态是已知的，不必等重放覆盖到它。
   *
   * 只补一次 GET /v1/projects?id=（既有方法，不是新接口）：
   *   * 回来的状态仍匹配当前筛选（例如在「全部状态」下关掉）→ 用它就地替换那一行（顺序不动）；
   *   * 不匹配了（例如在「进行中」下关掉）→ 从视图里去掉，不再以旧状态留在列表里；
   *   * 取不到 → 不动，交给下一轮重放（前缀内的行由锚点承接判据 2 处理）。
   * 为什么必须有这一步：重放只覆盖前 5 页，刚关掉的行若排在第 6 页之后，重放根本碰不到它。
   */
  // 当前筛选的最新值，只给「写后收敛」的异步回调判代（effect 同步，不在渲染期写 ref）
  const statusRef = useRef(status)
  useEffect(() => {
    statusRef.current = status
  }, [status])

  const convergeWritten = (projectId: string) => {
    const generation = status
    api.getProject(projectId).then(
      (fresh) => {
        const matches =
          generation === 'all' || (generation === 'open' ? fresh.status === 'open' : fresh.status === 'closed')
        setWritten((previous) => {
          // 写回来的这几十毫秒里用户可能已经切了筛选：只并进同一代，不跨代污染（m8①）
          if (generation !== statusRef.current) return previous
          const rows = new Map(previous !== null && previous.key === generation ? previous.rows : [])
          rows.set(projectId, matches ? fresh : null)
          return { key: generation, rows }
        })
      },
      () => undefined,
    )
  }

  /**
   * 关闭项目：先发不带 force 的请求（方案 §7.5 D4 选定 A，不做预检）。
   * - 成功 → 关弹窗 + `refresh('write')`（重放已加载页，行状态就地更新）；
   * - 409 且 message 能确认「有未完成任务」→ 同一个弹窗切第二态（不写数据、不刷列表）；
   * - 其它错误 → 关弹窗 + 错误条（可重试）。
   */
  const attemptClose = (project: Project, force: boolean) => {
    setBusy(true)
    setWriteError(null)
    api.closeProject(project.project_id, force).then(
      () => {
        setBusy(false)
        setFlow(null)
        convergeWritten(project.project_id)
        refresh('write')
      },
      (err: unknown) => {
        setBusy(false)
        if (!force && isUnfinishedConflict(err)) {
          setFlow({
            kind: 'close',
            project,
            stage: { phase: 'force', unfinished: unfinishedCountOf(messageOf(err)), detail: httpDetail(err) },
          })
          return
        }
        setFlow(null)
        setWriteError(toWriteError('close', project, err))
      },
    )
  }

  /** 重开项目：一次确认、一次请求；成功后同样 `refresh('write')`（不复活已取消任务）。 */
  const attemptReopen = (project: Project) => {
    setBusy(true)
    setWriteError(null)
    api.reopenProject(project.project_id).then(
      () => {
        setBusy(false)
        setFlow(null)
        convergeWritten(project.project_id)
        refresh('write')
      },
      (err: unknown) => {
        setBusy(false)
        setFlow(null)
        setWriteError(toWriteError('reopen', project, err))
      },
    )
  }

  /** 弹窗确认：第一态发不带 force 的关闭；第二态才以 force=1 重发 */
  const confirmWrite = () => {
    if (flow === null) return
    if (flow.kind === 'reopen') {
      attemptReopen(flow.project)
      return
    }
    attemptClose(flow.project, flow.stage.phase === 'force')
  }

  /** 错误条「重试」：按原动作重发（关闭永远从「不带 force」开始，重新走一次二次确认，不盲 force） */
  const retryWrite = () => {
    if (writeError === null) return
    if (writeError.kind === 'reopen') attemptReopen(writeError.project)
    else attemptClose(writeError.project, false)
  }

  // 行契约来自本屏与产品下列表共用的那一份（features/projects/project-columns）：
  // 这里只注入三枚动作与产品名映射；「打开看板」带来源参数，看板的高亮与面包屑首段跟随来源。
  const columns = projectColumns({
    actions: {
      onOpenBoard: (project) => navigate(boardPathFromList(project.project_id, status)),
      onClose: (project) => setFlow({ kind: 'close', project, stage: { phase: 'confirm' } }),
      onReopen: (project) => setFlow({ kind: 'reopen', project }),
    },
    withProductChip: true,
    productNameOf: (project) => productNames.get(project.product_id),
  })

  // 列表错误条里的请求标识：与上面这次失败同源（ref 在失败回调里同步写入），空串 = 不渲染这一段。
  const errorRequestId = failureRequestIdRef.current

  return (
    <section className="pa-page">
      <header className="pa-head">
        <h1 className="pa-title">项目</h1>
        {/* 页头只有标题与下拉：不报项目总数（接口不返回总数）、没有「新建项目」。 */}
        {firstLoadLoading || firstLoadError ? null : (
          <div className="pa-actions">
            <SelectField
              className="pa-filter"
              label="按状态筛选"
              data={STATUS_FILTERS}
              value={status}
              onChange={selectStatus}
            />
          </div>
        )}
      </header>

      {/* 关闭 / 重开失败（方案 §9.1）：标题与说明中文，服务端原文只进 detail；列表保留上次数据；
          「重试」按原动作重发（关闭仍从不带 force 开始）。 */}
      {writeError === null ? null : (
        <Alert tone="danger" actionLabel="重试" onAction={retryWrite} actionLoading={busy}>
          {writeErrorTitle(writeError.kind)}：{writeError.detail}
        </Alert>
      )}

      {/* 列表失败：首屏失败只有错误条（正文不出现表体 / 空态）；已拿到过数据后失败则保留上一次结果 + 错误条。
          「重试」按当前筛选重发（走 manual，不受自动刷新开关影响）。 */}
      {error === '' ? null : (
        <Alert tone="danger" actionLabel="重试" onAction={() => refresh()}>
          {error}（GET /v1/projects）
          {/* 服务端 request_id（方案 §8「观测」第 2 条）：用户报错后按它去服务端访问日志逐字符对账。
              它不是设计稿里的视觉元素，所以只作主文案之后的一处弱化行内文本（mono + muted），
              不改错误条版式；取不到时整段不渲染，错误条与改动前完全一样。 */}
          {errorRequestId === '' ? null : <span className="pa-request-id">请求标识 {errorRequestId}</span>}
        </Alert>
      )}

      {/* 表体四分支：首屏 error → 只有错误条；首屏 loading → 3 个 SkeletonCard；
          重拉中（换代键不匹配）→ 表体骨架行、下拉保留；否则按当前视图渲染（空态见下）。 */}
      {firstLoadError ? null : firstLoadLoading ? (
        <div className="pa-card pa-card--skeleton">
          {Array.from({ length: SKELETON_CARDS }, (_, index) => (
            <SkeletonCard key={index} lines={2} />
          ))}
        </div>
      ) : current === undefined ? (
        <div className="pa-card">
          <DataTable
            ariaLabel="项目列表"
            columns={columns}
            rows={EMPTY_ROWS}
            getRowKey={(project) => project.project_id}
            loading
            loadingRows={SKELETON_ROWS}
          />
        </div>
      ) : view.rows.length === 0 ? (
        // 筛后为空：下拉仍在、能切回「全部状态」；不给「清除筛选」按钮（设计「不做」）；
        // 也没有分页区（一页就空了）。
        <EmptyState title="没有符合筛选条件的项目" />
      ) : (
        // 表格卡片与分页区同在一个列容器里：两者间距是 space.2（design 几何表「『加载更多』距表格
        // space.2」），不是页面级的 space.5 段间距——分页区属于表格的一部分，不是独立段落。
        <div className="pa-body">
          <div className="pa-card">
            <DataTable
              ariaLabel="项目列表"
              columns={columns}
              rows={view.rows}
              getRowKey={(project) => project.project_id}
              // 行内其它位置 → 只读抽屉；行内按钮已 stopPropagation（行契约里），点它们不开抽屉
              onRowClick={(project) => setDetailId(project.project_id)}
            />
          </div>

          {/* 分页区：只在「还有下一页」时出现（一个居中按钮）。
              不显示页码、不显示「共 N 个 / 已加载 N 个」。已无更多时整块消失（连「没有更多了」都不写）。 */}
          {view.hasMore ? (
            <div className="pa-more" data-busy={loadingMore || undefined} aria-busy={loadingMore || undefined}>
              {/* 加载更多失败：已加载的行不消失；错误条在按钮上方，带「重试」，按钮仍可再点 */}
              {moreError === '' ? null : (
                <Alert tone="danger" actionLabel="重试" onAction={loadMore} actionLoading={loadingMore}>
                  加载更多失败：{moreError}（GET /v1/projects）
                </Alert>
              )}
              <div className="pa-more__actions">
                <Button
                  className="pa-more__button"
                  variant="default"
                  size="md"
                  disabled={loadingMore}
                  onClick={loadMore}
                >
                  {loadingMore ? '加载中…' : '加载更多'}
                </Button>
              </div>
            </div>
          ) : null}
        </div>
      )}

      {/* 只读详情抽屉：字段取当前行（0 请求），资料区按需拉取（与产品下同一份组件）。
          产品名映射有值就带上（卡片要求的可选 productLabel），映射缺失时抽屉与产品下完全一致。 */}
      <ProjectDetailSheet
        project={detailProject}
        productLabel={detailProductLabel}
        onClose={() => setDetailId(null)}
      />

      {/* 关闭 / 重开确认：同一个 ConfirmModal 承接「第一态 → 409 第二态」 */}
      <ProjectWriteModal flow={flow} busy={busy} onConfirm={confirmWrite} onCancel={() => setFlow(null)} />
    </section>
  )
}

/** 稳定的空数组：避免每渲染新建引用，也避免把空态误判成 loading。 */
const EMPTY_ROWS: Project[] = []
