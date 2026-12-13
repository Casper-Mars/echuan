// features/projects/project-columns —— 项目行的列构成与行内操作契约（两页共用）
//
// 规格对照：
//   design/screens/projects.md「结构」—— 表格列 = 序号 · 项目 · 状态 · 更新时间 · 操作；
//     状态格是圆点 + 中文（design/components.md §ui/StatusPill：不只靠颜色表达）；
//     行内操作 =「打开看板」（default，行主操作）+「关闭 / 重开」（ghost：open → 关闭、closed → 重开）。
//   design/screens/projects.md「交互」—— 行内动作必须 stopPropagation：点按钮只执行按钮动作，不开只读抽屉。
//   design/screens/projects-all.md「列构成」—— 同一套列（序号 · 项目 · 状态 · 更新时间 · 操作，项目列
//     多一个「所属产品」chip）；产品名取不到时 chip 退化为产品编号（mono + title 兜全值），不空白、不报错。
//   design/components.md §ui/DataTable、§ui/StatusPill、§ui/Button、§ui/Chip。
//
// 边界（本件**不定**的事）：
//   * 列宽（projects-all 的 8% / 38% / 12% / 16% / 26%）与 `table-layout: fixed` 属于**消费页的表格容器
//     与其 CSS**，不是本契约的一部分：`DataTableColumn` 只有 key / header / render / align / actions，
//     没有宽度字段，本件也不写列宽规则；
//   * 数据源、筛选默认值、空态分层、换代键、写请求与写后刷新都在各页：本件只画列与行内按钮，
//     动作由调用方以三枚回调注入（导航 / 确认弹窗 / 请求 / 刷新各页自己持有）；
//   * `.pj-*` 类名沿用 projects.css，本件自己 import 那份样式（见文件末尾）：接入页漏 import 也不会丢样式。
//
// 调用方（issue #289）：产品下项目列表 `features/projects/ProjectsPage`（`withProductChip` 缺省关闭）与
// 全局项目列表 `features/projects-all/ProjectsAllPage`（`withProductChip: true` + `productNameOf`）。
//
// chip 形态的**前置条件**：项目列的长名截断（本件里 `.pj-name--product .pj-name__title` 的
// text-overflow）只在表格是 `table-layout: fixed` 时有确定列宽可用——那是消费页表格容器与其 CSS 的事，
// 全局项目列表已按 design/screens/projects-all.md「列构成与列宽」落到 projects-all.css；产品下列表
// 不带 chip、也不需要固定布局。
import type { Project } from '../../api/types'
import { Button, Chip, StatusPill } from '../../ui'
import type { DataTableColumn } from '../../ui'
import { formatProjectTime } from './ProjectDetailSheet'
// 行的列 / 格 / 行内按钮的样式都在这里（import 幂等：页面也 import 同一份，打包只留一份）
import './projects.css'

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
 * 列契约与 `ui/DataTable` 一致：`header` 是字符串时，移动端卡片行的 `data-label` 就是它。
 */
export function projectColumns({
  actions,
  withProductChip = false,
  productNameOf,
}: ProjectColumnsOptions): Array<DataTableColumn<Project>> {
  /**
   * 所属产品文案：名字取不到（映射缺失 / 请求失败 / 产品已删）→ 产品编号，不空白。
   * 每行**只取一次**：本函数的结果同时决定 chip 文案与 mono 与否，不能各调一次（三次取值可能不同源）。
   */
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
      render: (project) => {
        // chip 形态的根节点多一个修饰类：`.pj-name` 在 <768 会转成行内排布（产品下列表「名 + 编号同一行」），
        // chip 形态必须保持「名 + chip」/「编号」两行，行高不能随项目名长短变化（projects-all.md「窄屏卡片式行」）。
        if (!withProductChip) {
          return (
            <div className="pj-name">
              <span className="pj-name__title">{project.name}</span>
              <span className="pj-name__id">{project.project_id}</span>
            </div>
          )
        }
        const productLabel = productLabelOf(project)
        return (
          <div className="pj-name pj-name--product">
            <span className="pj-name__line">
              <span className="pj-name__title">{project.name}</span>
              <Chip
                className="pj-name__product"
                title={productLabel}
                mono={productLabel === project.product_id}
              >
                {productLabel}
              </Chip>
            </span>
            <span className="pj-name__id">{project.project_id}</span>
          </div>
        )
      },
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
