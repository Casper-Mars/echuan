// ui/StageDetailPanel —— 某一条阶段的详情面板（components.md §ui/StageDetailPanel）
//
// 人在这一个面板里把三件事做完：看结算结果、决定往下走还是回去改、看谁在什么时候动过这一段。
// 承载：ui/DetailSheet（右侧抽屉 760 / 移动全屏 + 底部固定操作条）。
// 分层：本组件是**容器**，不自己发请求——数据与回调都由 features/board/StageDetailSheet 传入。
// 底栏与决定区共用同一份 actions（返工点 1）：底栏的回退渲染开关、推进类动词、禁用态、title、
// aria-describedby 全都读它，本地不判段位也不判状态（issue #228 AC16）。
// 反例：面板里出现「审核结算」（结算不审批）；面板里做阶段切换下拉（切换靠阶段条）。
import type { ReactNode } from 'react'
import { Alert } from './Alert'
import { Button } from './Button'
import { DetailSheet } from './DetailSheet'
import { EmptyState } from './EmptyState'
import { PlatformTaskRow } from './PlatformTaskRow'
import { SkeletonCard } from './SkeletonCard'
import { StageDecision } from './StageDecision'
import { StageSettlement } from './StageSettlement'
import { StageStatusPill } from './StageStatusPill'
import { StageTimeline } from './StageTimeline'
import { statusLabel } from '../lib/labels'
import { isPlatformKind, stageOrdinal, TASK_GROUP_ORDER, type StageActions } from '../lib/stage'
import type { Stage, Task } from '../api/types'
import { cx } from './internal'

export interface StageDetailPanelProps {
  opened: boolean
  projectId: string
  stage: Stage | null
  /**
   * 配置里的阶段总数 M（头部「第 2 / 3 段」的分母）：由容器传 `stage_total`，
   * 不是阶段列表的条目数——从第 N 段起步的项目只有 M-N+1 条（issue #209 A-3）。
   */
  totalStages: number
  /** 阶段列表（问题清单的归属映射；缺省就只显示原值） */
  stages?: Stage[]
  /** 阶段数据加载中（头保留，正文骨架） */
  loading?: boolean
  /** 阶段数据读失败：顶部错误条 + 动作全禁用（共用一个原因） */
  error?: string
  onRetry?: () => void
  /** 本阶段任务（业务 + 平台混在一个数组里，按 kind 分流） */
  tasks: Task[]
  tasksLoading?: boolean
  tasksError?: string
  /** 决定区/底栏共用的派生 */
  actions: StageActions
  /** 结算任务的派出时间（取该任务 create_time） */
  settlingSince?: string | null
  /** 行内提示（结算已派出 / 409 的落地文案），不降级成 toast */
  notice?: ReactNode
  /** 409 settle_required 时结算区高亮一次 */
  highlightSettle?: boolean
  /** 刚被推进创建出来的编排任务（任务栏里高亮这一行） */
  highlightTaskId?: string
  onClose: () => void
  onSettle: () => void
  onResettle: () => void
  onAdvance: () => void
  onRollback: () => void
  onGoSettle?: () => void
  onGoTasks?: () => void
  onOpenTask?: (taskId: string) => void
  onCreateTask?: () => void
  className?: string
}

export function StageDetailPanel({
  opened,
  projectId,
  stage,
  totalStages,
  stages = [],
  loading = false,
  error = '',
  onRetry,
  tasks,
  tasksLoading = false,
  tasksError = '',
  actions,
  settlingSince,
  notice,
  highlightSettle = false,
  highlightTaskId,
  onClose,
  onSettle,
  onResettle,
  onAdvance,
  onRollback,
  onGoSettle,
  onGoTasks,
  onOpenTask,
  onCreateTask,
  className,
}: StageDetailPanelProps) {
  const ordinal = stage ? stage.ordinal : 0
  const status = stage ? stage.status : 'pending'
  const business = tasks.filter((task) => !isPlatformKind(task.kind))
  const platform = tasks.filter((task) => isPlatformKind(task.kind))

  const title = (
    <span className="ui-stage-panel__head">
      {stage ? <span className="ui-stage-panel__ordinal">{stageOrdinal(stage)}</span> : null}
      {/* 首帧还没有阶段名：不要先写一个「阶段」占位再被替换（那会读成「阶段 阶段加载中…」） */}
      <span className="ui-stage-panel__label">{stage ? stage.label : ''}</span>
      {stage ? <StageStatusPill stage={stage} /> : null}
      {/* 首帧阶段还没到手：「第 0 / 0 段」是假信息，与阶段条同口径给「阶段加载中…」（收口返工 R2） */}
      <span className="ui-stage-panel__note" data-ui="stage-panel-note">
        {stage && totalStages > 0 ? '第 ' + ordinal + ' / ' + totalStages + ' 段 · ' + projectId : '阶段加载中…'}
      </span>
    </span>
  )

  // 底栏的结算按钮有两个语义（派结算 / 重新结算），可点性分别取 canSettle / canResettle：
  // 只看 canSettle 会让「已结算 + 身份未设定」重新可点，点下去就是一个空 actor 请求。
  const settleEnabled = actions.settled ? actions.canResettle : actions.canSettle

  // 两颗动作按钮（回退 / 推进·完成）与决定区共用同一份派生（issue #228 AC16）：
  // 回退是否渲染读 actions.showRollback（不渲染 ≠ 置灰），推进类动词读 actions.advanceLabel，
  // 可点性与禁用原因读 canRollback / canAdvance / reason。
  // 这里不许出现任何本地的段位或状态判断（ordinal / stage_total / segment / status === 'done'）——
  // 一旦本地再判一次，同一屏就会出现「决定区禁用、底栏可点」两个结论（设计卡返工点 1）。
  // 结算入口（上一颗）沿用现状：它的语义、可点性与位置都不在本卡范围内。

  const footer = (
    <div className="ui-stage-panel__footer">
      <Button variant="ghost" size="md" onClick={onClose}>
        关闭
      </Button>
      <span className="ui-stage-panel__spacer" />
      {status === 'open' ? (
        <Button
          variant="ghost"
          size="md"
          className="ui-stage-panel__footSettle"
          disabled={!settleEnabled}
          title={settleEnabled ? undefined : actions.reason}
          describedBy={settleEnabled ? undefined : 'decision-reason'}
          onClick={actions.settled ? onResettle : onSettle}
        >
          {actions.settling ? '结算进行中' : actions.settled ? '重新结算' : '结算'}
        </Button>
      ) : null}
      {actions.showRollback ? (
        <Button
          variant="default"
          size="md"
          disabled={!actions.canRollback}
          title={actions.canRollback ? undefined : actions.reason}
          describedBy={actions.canRollback ? undefined : 'decision-reason'}
          onClick={onRollback}
        >
          回退
        </Button>
      ) : null}
      {actions.isOpen ? (
        <Button
          variant="primary"
          size="md"
          disabled={!actions.canAdvance}
          title={actions.canAdvance ? undefined : actions.reason}
          describedBy={actions.canAdvance ? undefined : 'decision-reason'}
          onClick={onAdvance}
        >
          {actions.advanceLabel}
        </Button>
      ) : null}
    </div>
  )

  const body = loading ? (
    <div className="ui-stage-panel__body" aria-busy="true">
      <SkeletonCard lines={3} />
      <SkeletonCard lines={4} />
      <SkeletonCard lines={2} />
    </div>
  ) : (
    <div className="ui-stage-panel__body">
      {error ? (
        <Alert tone="danger" title="阶段加载失败" actionLabel="重试" onAction={onRetry}>
          阶段数据没读全：动作暂时全部禁用，先重试。看板与阶段条保留上次数据。
        </Alert>
      ) : null}
      {notice ? <div className="ui-stage-panel__notice">{notice}</div> : null}
      {stage ? (
        <StageSettlement
          stage={stage}
          stages={stages}
          actions={actions}
          settlingSince={settlingSince}
          onSettle={onSettle}
          onResettle={onResettle}
          onOpenTask={onOpenTask}
          highlight={highlightSettle}
        />
      ) : null}
      {stage ? (
        <StageDecision
          stage={stage}
          actions={actions}
          onAdvance={onAdvance}
          onRollback={onRollback}
          onGoSettle={onGoSettle}
          onGoTasks={onGoTasks}
        />
      ) : null}
      <section className="ui-stage-panel__section">
        <div className="ui-stage-panel__sectionHead">
          <span className="ui-stage-panel__sectionTitle">时间线</span>
          <span className="ui-stage-panel__sectionCount">阶段动作流水</span>
        </div>
        {/* 时间线的动词与决定区/底栏同源（同一份 actions.advanceLabel，issue #228 AC13）：末段那条 advance 记录读
            「完成 · 阶段完成」，中间段与首段仍是「推进 · 阶段完成」；notes 里的动作值不动，本组件不在这判段位。 */}
        <StageTimeline
          notes={stage?.notes ?? []}
          onOpenTask={onOpenTask}
          advanceLabel={actions.advanceLabel}
        />
      </section>
      <section className="ui-stage-panel__section">
        <div className="ui-stage-panel__sectionHead">
          <span className="ui-stage-panel__sectionTitle">本阶段任务</span>
          <span className="ui-stage-panel__sectionCount">
            {business.length + ' 个业务任务 · ' + platform.length + ' 个平台任务'}
          </span>
          <span className="ui-stage-panel__spacer" />
          <Button
            variant="default"
            size="sm"
            disabled={status !== 'open'}
            title={status === 'open' ? undefined : '只有进行中的阶段能新建任务'}
            onClick={onCreateTask}
          >
            新建任务
          </Button>
        </div>
        {tasksError ? (
          <Alert tone="danger" title="本阶段任务加载失败" actionLabel="重试" onAction={onRetry}>
            {tasksError}
          </Alert>
        ) : null}
        {tasksLoading ? (
          <SkeletonCard lines={3} />
        ) : business.length === 0 ? (
          <p className="ui-stage-panel__muted">
            这一段还没有业务任务。编排 agent 会在阶段开始时安排，也可以自己新建。
          </p>
        ) : (
          TASK_GROUP_ORDER.map((groupStatus) => {
            const items = business.filter((task) => task.status === groupStatus)
            if (items.length === 0) return null
            return (
              <div className="ui-stage-panel__group" key={groupStatus}>
                <p className="ui-stage-panel__groupHead">
                  {statusLabel(groupStatus)}
                  <span className="ui-stage-panel__groupCount">{items.length}</span>
                </p>
                <ul className="ui-stage-panel__taskList">
                  {items.map((task) => (
                    <li key={task.task_id}>
                      <button type="button" className="ui-stage-panel__task" onClick={() => onOpenTask?.(task.task_id)}>
                        <span className="ui-stage-panel__taskTitle" title={task.title}>
                          {task.title}
                        </span>
                        <span className="ui-stage-panel__taskId">{task.task_id}</span>
                      </button>
                    </li>
                  ))}
                </ul>
              </div>
            )
          })
        )}
        <div className="ui-stage-panel__lane">
          <div className="ui-stage-panel__sectionHead">
            <span className="ui-stage-panel__sectionTitle">编排过程</span>
            <span className="ui-stage-panel__sectionCount">平台任务由平台创建，不混进业务任务清单，也不阻塞阶段推进</span>
          </div>
          {platform.length === 0 ? (
            <p className="ui-stage-panel__muted">这一段还没有平台任务</p>
          ) : (
            <div className="ui-stage-panel__platform">
              {platform.map((task) => (
                <PlatformTaskRow
                  key={task.task_id}
                  task={task}
                  onOpen={onOpenTask}
                  highlighted={highlightTaskId === task.task_id}
                />
              ))}
            </div>
          )}
        </div>
      </section>
      {!stage && !loading ? (
        <EmptyState title="没有读到这条阶段" description="它可能刚被别的窗口回退或推进掉了。刷新一次阶段条再看。" actionLabel="重试" onAction={onRetry} />
      ) : null}
    </div>
  )

  return (
    <DetailSheet
      // 阶段面板比任务详情宽一档（760）：要容纳 markdown 交接事项与问题清单两列信息
      width="wide"
      className={cx('ui-stage-panel', className)}
      opened={opened}
      title={title}
      onClose={onClose}
      closeLabel="关闭阶段面板"
      footer={footer}
    >
      {body}
    </DetailSheet>
  )
}
