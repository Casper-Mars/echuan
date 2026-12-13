// features/projects/project-columns —— 项目行的列构成与行内操作契约（两页共用）
//
// 规格对照：
//   design/screens/projects.md「结构」—— 表格列 = 序号 · 项目 · 状态 · 更新时间 · 操作；
//     状态格是圆点 + 中文（design/components.md §ui/StatusPill：不只靠颜色表达）；
//     行内操作 =「打开看板」（default，行主操作）+「关闭 / 重开」（ghost：open → 关闭、closed → 重开）。
//   design/screens/projects.md「交互」—— 行内动作必须 stopPropagation：点按钮只执行按钮动作，不开只读抽屉。
//   design/screens/projects-all.md「列构成与列宽」—— 同一套列（序号 8% / 项目 38% / 状态 12% /
//     更新时间 16% / 操作 26%），项目格在项目名旁多一个「所属产品」chip（`withProductChip`）；
//     产品名取不到时 chip 退化为产品编号（mono + title 兜全值），不空白、不报错、不阻塞列表。
//   design/components.md §ui/DataTable、§ui/StatusPill、§ui/Button、§ui/Chip。
//
// 口径：
//   * 本文件只画列与行内按钮——导航、确认弹窗、写请求、写后刷新全部由页面持有（三枚 `actions` 回调），
//     所以「两页共用一份列」不牵动任何一页的状态机；
//   * 两页默认筛选不同（产品下「全部状态」/ 全局「进行中」，需求结论 5 的刻意取值），
//     故契约里不含筛选、不含数据源、不含空态：各页的默认值、换代键与空态分层留在页面；
//   * 类名沿用 projects.css 的 `.pj-*`（不另起一套）：两页吃同一份 CSS，列与格内容才可能逐项一致；
//   * 产品下那个列表不传 `withProductChip` → 项目格 DOM 与抽出前完全相同（不多一层空节点）；
//   * `withProductChip` 目前没有调用方（全局项目列表卡接入时才用），默认关闭不影响既有两屏之外的任何页面。
import type { Project } from '../../api/types'
import { Button, Chip, StatusPill } from '../../ui'
import type { DataTableColumn } from '../../ui'
import { formatProjectTime } from './ProjectDetailSheet'

/** 行内两枚动作的回调（动作本身由页面持有：导航 / 确认弹窗 / 写请求 / 写后刷新）。 */
export interface ProjectRowActions {
  /** 「打开看板」：导航到 `#/projects/:projectId/tasks` */
  onOpenBoard: (project: Project) => void
  /** 「关闭」（仅 open 行出现）：开确认弹窗，请求由页面发 */
  onClose: (project: Project) => void
  /** 「重开」（仅 closed 行出现）：开确认弹窗，请求由页面发 */
  onReopen: (project: Project) => void
}

export interface ProjectColumnsOptions {
  /** 行内动作回调 */
  actions: ProjectRowActions
  /** 项目格是否在项目名旁带「所属产品」chip（design/screens/projects-all.md）；缺省不带 */
  withProductChip?: boolean
  /** `product_id` → 产品名（仅 `withProductChip` 时用）；取不到 → chip 显示产品编号 */
  productNameOf?: (project: Project) => string | undefined
}

/**
 * 项目行的列构成（序号 · 项目 · 状态 · 更新时间 · 操作）。
 * 追加与 `ui/DataTable` 的列契约一致：`header` 是字符串时，移动端卡片行的 `data-label` 就是它。
 */
export function projectColumns({
  actions,
  withProductChip = false,
  productNameOf,
}: ProjectColumnsOptions): Array<DataTableColumn<Project>> {
  /** 所属产品文案：名字取不到（映射缺失 / 请求失败 / 产品已删）→ 产品编号，不空白 */
  const productLabelOf = (project: Project): string => {
    const name = productNameOf?.(project) ?? ''
    return name.trim() === '' ? project.product_id : name
  }

  return [
    {
      key: 'seq_no',
      header: '序号',
      // design/refs 的序号是弱化的「#1」：ui/DataTable 会给首列加粗，这里按 ref 压回去
      render: (project) => <span className="pj-seq">#{project.seq_no}</span>,
    },
    {
      key: 'name',
      header: '项目',
      render: (project) => (
        <div className="pj-name">
          {/* 全局项目列表多一个所属产品 chip：与项目名同一行（productLabel 已兜底成产品编号） */}
          {withProductChip ? (
            <span className="pj-name__line">
              <span className="pj-name__title">{project.name}</span>
              <Chip title={productLabelOf(project)} mono={productLabelOf(project) === project.product_id}>
                {productLabelOf(project)}
              </Chip>
            </span>
          ) : (
            <span className="pj-name__title">{project.name}</span>
          )}
          <span className="pj-name__id">{project.project_id}</span>
        </div>
      ),
    },
    {
      key: 'status',
      header: '状态',
      // 状态是数据不是控件：圆点 + 中文文案（design/components.md §ui/StatusPill 反例=只用颜色）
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
      render: (project) => <span className="pj-time">{formatProjectTime(project.update_time)}</span>,
    },
    {
      key: 'actions',
      header: '操作',
      // 不设 actions: true —— design/refs 移动端卡片里「操作」也带字段名（data-label）
      //
      // 入口位置（方案 §7.4 D3 选定 A）：关闭 / 重开**只**放在项目列表行操作列，看板页头不放
      // （AC5：同一屏主操作只出现一次）。两枚按钮的视觉权重：「打开看板」= default 描边（行主操作），
      // 「关闭 / 重开」= ghost（弱化，不抢主操作）。
      render: (project) => (
        // 「一次点击一个结果」（docs/tech §7.8-1）：行内按钮必须阻断冒泡，否则 tr 的 onRowClick
        // 会同时把抽屉打开——点行内任一动作都只做那一件事，不开抽屉。
        <div className="pj-row-actions">
          <Button
            variant="default"
            size="sm"
            onClick={(event) => {
              event.stopPropagation()
              actions.onOpenBoard(project)
            }}
          >
            打开看板
          </Button>
          {project.status === 'open' ? (
            <Button
              variant="ghost"
              size="sm"
              onClick={(event) => {
                event.stopPropagation()
                actions.onClose(project)
              }}
            >
              关闭
            </Button>
          ) : (
            <Button
              variant="ghost"
              size="sm"
              onClick={(event) => {
                event.stopPropagation()
                actions.onReopen(project)
              }}
            >
              重开
            </Button>
          )}
        </div>
      ),
    },
  ]
}
