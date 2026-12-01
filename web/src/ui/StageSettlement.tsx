// ui/StageSettlement —— 一次结算的只读结果（components.md §ui/StageSettlement）
//
// 三个形态（同一块内容替换，不是三种组件）：
//   * 尚未结算：空态块（不是白板）+ 主按钮「结算」（仅 open 阶段）；
//   * 结算在跑：只说「结算任务 t_… 已派出，等 agent 交回」+ 派出时间；判定只看 settling_task_id，
//     不从 notes 反推（设计卡 G3）；
//   * 已结算：副行「zhang 于 11-26 14:02 结算 · 上次结算任务 t_…」（任务号读 last_settle_task_id，
//     G2）+ 交接事项 markdown（标题从 h3 起）+ 问题清单（每条带归属阶段）。
// **没有「审核结算 / 通过结算 / 驳回结算」**：结算任务交付即完成，人的决定只在推进/回退（§3.4）。
// 可点性来自 stageActions（与决定区、底栏共用一份）：结算区不自己再算一遍。
import { MarkdownViewer } from './MarkdownViewer'
import { EmptyState } from './EmptyState'
import { Button } from './Button'
import { Chip } from './Chip'
import type { Stage } from '../api/types'
import { resolveIssueStage, stageClock, stageStatusLabel, stageTime, stageTitle, type StageActions } from '../lib/stage'
import { cx } from './internal'

export interface StageSettlementProps {
  stage: Stage
  /** 阶段列表：issues[].stage → 归属阶段（key / label / 序号 三种写法都能解析，解析不到显示原值） */
  stages?: Stage[]
  /** 决定区/底栏共用的派生结果 */
  actions: StageActions
  /** 结算任务的派出时间（取该任务 create_time；没有任务对象时给空） */
  settlingSince?: string | null
  onSettle: () => void
  onResettle: () => void
  onOpenTask?: (taskId: string) => void
  /** 只读（done 阶段 / 任务详情的阶段记录页签）：不渲染任何按钮 */
  readonly?: boolean
  /** 409 settle_required 时高亮一次（prefers-reduced-motion 下不动） */
  highlight?: boolean
  className?: string
}

export function StageSettlement({
  stage,
  stages = [],
  actions,
  settlingSince,
  onSettle,
  onResettle,
  onOpenTask,
  readonly = false,
  highlight = false,
  className,
}: StageSettlementProps) {
  const settled = Boolean(stage.settled_at)
  const settling = actions.settling
  const issues = stage.issues ?? []
  const lastSettleTask = stage.last_settle_task_id || ''
  const settlingTask = stage.settling_task_id || ''
  // 空态主按钮只在 open 阶段出现；能不能点由 stageActions 的 canSettle 说（身份、结算在跑、
  // 阶段数据没读全都算在那一份里）——按钮显示了却点不动发不出，才是本次修的 bug。
  const emptyActionVisible = !readonly && stage.status === 'open'
  const resettleReason = !stage.status || stage.status !== 'open'
    ? '只有进行中的阶段能重新结算'
    : settling
      ? '这张结算还没交回：平台会复用同一张，不会重复派'
      : actions.reason

  const head = (
    <div className="ui-stage-settlement__head">
      <span className="ui-stage-settlement__title">结算结果</span>
      {readonly || !stage.status ? null : settled || settling ? (
        <Button
          variant="ghost"
          size="sm"
          disabled={!actions.canResettle}
          title={actions.canResettle ? undefined : resettleReason}
          aria-describedby={actions.canResettle ? undefined : 'decision-reason'}
          onClick={onResettle}
        >
          重新结算
        </Button>
      ) : null}
      {settled ? (
        <span className="ui-stage-settlement__sub">
          {(stage.settled_by || '未知') + ' 于 ' + stageTime(stage.settled_at) + ' 结算'}
          {' · 上次结算任务 '}
          {lastSettleTask ? (
            <Chip title={lastSettleTask} onClick={onOpenTask ? () => onOpenTask(lastSettleTask) : undefined}>
              {lastSettleTask}
            </Chip>
          ) : (
            <span className="ui-stage-settlement__muted">未记录</span>
          )}
        </span>
      ) : null}
    </div>
  )

  if (!settled) {
    return (
      <section className={cx('ui-stage-settlement', className)} data-state={settling ? 'settling' : 'empty'} data-highlight={highlight || undefined}>
        {head}
        {settling ? (
          <div className="ui-stage-settlement__running">
            <p className="ui-stage-settlement__line">
              {'结算任务 '}
              <Chip title={settlingTask} onClick={onOpenTask ? () => onOpenTask(settlingTask) : undefined}>
                {settlingTask}
              </Chip>
              {' 已派出，等编排 agent 交回结果 · 派出 '}
              {stageClock(settlingSince)}
            </p>
            <p className="ui-stage-settlement__line ui-stage-settlement__muted">
              这张任务交回之前不显示结算结果；它交付时平台会把交接事项与问题清单直接写进这条阶段。
            </p>
          </div>
        ) : (
          <EmptyState
            title="尚未结算"
            description="结算会派一张任务给编排 agent：它把这一段的交接事项与问题清单写回来，结果直接记在这条阶段上，不用你审批。"
            actionLabel={emptyActionVisible ? '结算' : undefined}
            actionDisabled={!actions.canSettle}
            actionTitle={actions.canSettle ? undefined : actions.reason}
            actionDescribedBy={actions.canSettle ? undefined : 'decision-reason'}
            onAction={emptyActionVisible ? onSettle : undefined}
          />
        )}
      </section>
    )
  }

  return (
    <section className={cx('ui-stage-settlement', className)} data-state="settled" data-highlight={highlight || undefined}>
      {head}
      <div className="ui-stage-settlement__handoff">
        <p className="ui-stage-settlement__label">交接事项</p>
        <MarkdownViewer source={stage.handoff_md} emptyLabel="这次结算没有留下交接事项" />
      </div>
      <div className="ui-stage-settlement__issues">
        <p className="ui-stage-settlement__label">
          {'问题清单'}
          <span className="ui-stage-settlement__count">{issues.length + ' 条 · 每条带归属阶段'}</span>
        </p>
        {issues.length === 0 ? (
          <p className="ui-stage-settlement__muted">这次结算没有提出待办问题</p>
        ) : (
          <ol className="ui-stage-settlement__list">
            {issues.map((issue, index) => {
              const owner = resolveIssueStage(stages, issue.stage)
              const ownerText = owner ? stageTitle(owner) : issue.stage || '未标注阶段'
              return (
                <li className="ui-stage-settlement__issue" key={index}>
                  <span className="ui-stage-settlement__index">{index + 1}</span>
                  <span className="ui-stage-settlement__issueBody">
                    <span className="ui-stage-settlement__owner">{'归属 ' + ownerText}</span>
                    <span className="ui-stage-settlement__detail">{issue.detail || '（没有填详情）'}</span>
                  </span>
                </li>
              )
            })}
          </ol>
        )}
      </div>
      <p className="ui-stage-settlement__muted ui-stage-settlement__state">
        {'阶段状态：' + stageStatusLabel(stage)}
      </p>
    </section>
  )
}
