// features/projects-all/ProjectsAllPage —— 全局项目列表首屏（`#/projects`，issue #289 一级入口「项目」）
//
// 规格对照：
//   design/screens/projects-all.md   页头只有标题「项目」+ 「按状态筛选」下拉（默认「进行中」；
//                                    不显示项目总数、没有「新建项目」）；表格按接口顺序（创建时间倒序）；
//                                    状态矩阵里的 default / loading / error / filtered-empty 四态本卡覆盖；
//                                    面包屑只有一个当前段「项目」；筛选写进地址栏。
//   design/components.md             §ui/DataTable（首列加粗、<768 转卡片式行 + data-label）、
//                                    §ui/StatusPill（圆点 + 文案，不只靠颜色）、§ui/SelectField、
//                                    §ui/Alert（错误条 + 重试）、§ui/EmptyState（虚线框空态）、§ui/SkeletonCard。
//   技术方案 v1.1 §3.1（query 承载筛选）/ §4（导航项、路由、全局列表页的落点）/ §6（进入与异常流程）。
//
// 本卡范围（拆解计划 v2 第 1 条）只到「入口可用 + 地址形态 + 首屏可信列表」：
//   做 —— 四项导航的「项目」项、`/projects` 路由、跨产品首屏列表、状态筛选写地址栏、四态。
//   不做 —— 分页与「加载更多」、自动刷新重放、所属产品列、行内操作与只读抽屉、来源跟随的面包屑
//           （都在同段第 3 条卡）；不改后端与接口契约；不改产品下那个列表的默认筛选与行为。
//
// 分层：只 import ui / api / hooks / lib / features（壳层 ErrorBar 不直接用，错误条走 ui/Alert）
// 与另一屏已有的时间格式定义（`formatProjectTime`，与产品下项目列表同一份，避免第三份格式化函数）。
import { useEffect } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { api } from '../../api/client'
import type { Project } from '../../api/types'
import { useAutoRefresh } from '../../hooks/useAutoRefresh'
import { REFRESH_INTERVALS } from '../../lib/refresh'
import { Alert, DataTable, EmptyState, SelectField, SkeletonCard, StatusPill } from '../../ui'
import type { DataTableColumn } from '../../ui'
import { formatProjectTime } from '../projects/ProjectDetailSheet'
import {
  asStatusFilter,
  serverStatusOf,
  STATUS_FILTERS,
  statusSearchOf,
} from './status-filter'
import type { StatusFilter } from './status-filter'
import './projects-all.css'

/** 首屏骨架卡片数：design/screens/projects-all.md loading 态「表格位置 3 个骨架卡片」。 */
const SKELETON_CARDS = 3

/** 重拉中（换代键不匹配）表体骨架行数：与 ui/DataTable 的缺省加载行一致。 */
const SKELETON_ROWS = 3

/** 稳定的空数组：避免每渲染新建引用，也避免把空态误判成 loading。 */
const EMPTY_PROJECTS: Project[] = []

/**
 * 一代响应：`key` = 这一代的筛选值，`items` = 这一代的列表。
 *
 * 为什么要带 key：`useAutoRefresh` 换代（切筛选）时不清空上一份 `data`，只在新响应到达时整体替换；
 * 若直接渲染 `data`，切到「已关闭」后会有几帧仍显示「进行中」的行（两个筛选的行混在一起）。
 * 用响应自带的 key 判断「手上这份属于哪一代」，未到的一代按重拉中处理（骨架行）。
 */
interface ProjectsGeneration {
  key: StatusFilter
  items: Project[]
}

/**
 * 列构成：序号 · 项目 · 状态 · 更新时间（design/screens/projects-all.md「列构成与列宽」）。
 *
 * 本卡不含「所属产品 chip」与「操作」列（都在同段第 3 条卡）：这里只保证首屏行里有
 * 项目名、项目编号、状态、更新时间。序号是行数据自带的 `seq_no`（产品内序号），
 * 与设计契约一致地弱化显示；前端不排序，顺序由接口决定（创建时间倒序）。
 */
const columns: Array<DataTableColumn<Project>> = [
  {
    key: 'seq_no',
    header: '序号',
    render: (project) => <span className="pa-seq">#{project.seq_no}</span>,
  },
  {
    key: 'name',
    header: '项目',
    render: (project) => (
      <div className="pa-name">
        <span className="pa-name__title">{project.name}</span>
        <span className="pa-name__id">{project.project_id}</span>
      </div>
    ),
  },
  {
    key: 'status',
    header: '状态',
    // 状态是数据不是控件：圆点 + 中文文案（§ui/StatusPill 反例 = 只用颜色）
    render: (project) =>
      project.status === 'open' ? (
        <StatusPill status="in_progress" label="进行中" />
      ) : (
        <StatusPill status="cancelled" label="已关闭" />
      ),
  },
  {
    key: 'update_time',
    header: '更新时间',
    render: (project) => <span className="pa-time">{formatProjectTime(project.update_time)}</span>,
  },
]

export function ProjectsAllPage() {
  const { pathname, search } = useLocation()
  const navigate = useNavigate()

  // 地址栏是筛选的唯一真相（方案 §3.1）：不从 localStorage 恢复、不与产品下那个列表共享记忆。
  const rawStatus = new URLSearchParams(search).get('status')
  const status = asStatusFilter(rawStatus)

  // 缺省值 / 非法值归一后**replace**进地址栏（不新增历史记录）：
  //   * 直接输 `#/projects` → `?status=open`（默认值也必须在 URL 里，A15 刷新才能复现）；
  //   * 手改成 `status=bogus` 再刷新 → 落回「进行中」且地址被纠正，不空白、不报错。
  // 归一后的值与当前地址一致时 effect 什么都不做（收敛，不会来回改写）。
  useEffect(() => {
    if (rawStatus === status) return
    navigate(`${pathname}${statusSearchOf(search, status)}`, { replace: true })
  }, [rawStatus, status, pathname, search, navigate])

  const { data, error, refresh } = useAutoRefresh<ProjectsGeneration>({
    intervalMs: REFRESH_INTERVALS.projects,
    scope: status,
    load: () =>
      api
        .listAllProjects(serverStatusOf(status))
        .then((list) => ({ key: status, items: list.items })),
  })

  // 首屏两态：还没有任何一代数据时，loading = 无错误、error = 有错误。
  // 首屏两态下拉都不出现（design 状态矩阵 loading / error 行）。
  const firstLoadLoading = data === undefined && error === ''
  const firstLoadError = data === undefined && error !== ''
  // 当前代：响应 key 与当前筛选不一致 ⇒ 这一代还在路上（重拉中），不用旧代数据充数。
  const current = data?.key === status ? data.items : undefined

  /** 切筛选 = 一次导航（方案 §3.1：多一条历史记录），地址栏先变、列表按新筛选重取。 */
  const selectStatus = (value: string | null) => {
    if (value === null || value === status) return
    navigate(`${pathname}${statusSearchOf(search, asStatusFilter(value))}`)
  }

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

      {/* 列表失败：首屏失败只有错误条（正文不出现表体 / 空态）；已拿到过数据后失败则保留上一次结果 + 错误条。
          「重试」按当前筛选重发（refresh 走 manual，不受自动刷新开关影响）。 */}
      {error === '' ? null : (
        <Alert tone="danger" actionLabel="重试" onAction={() => refresh()}>
          {error}（GET /v1/projects）
        </Alert>
      )}

      {/* 表体四分支：首屏 error → 只有错误条；首屏 loading → 3 个 SkeletonCard；
          重拉中（换代键不匹配）→ 表体骨架行、下拉保留；否则按当前代渲染（空态见下）。 */}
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
            rows={EMPTY_PROJECTS}
            getRowKey={(project) => project.project_id}
            loading
            loadingRows={SKELETON_ROWS}
          />
        </div>
      ) : current.length === 0 ? (
        // 筛后为空（含「一个进行中项目都没有」的 A8 场景）：下拉仍在、能切回「全部状态」；
        // 不给「清除筛选」按钮（设计「不做」）。
        <EmptyState title="没有符合筛选条件的项目" />
      ) : (
        <div className="pa-card">
          {/* 本卡不做行点击抽屉与行内操作（同段第 3 条卡），所以这里没有 onRowClick。 */}
          <DataTable
            ariaLabel="项目列表"
            columns={columns}
            rows={current}
            getRowKey={(project) => project.project_id}
          />
        </div>
      )}
    </section>
  )
}
