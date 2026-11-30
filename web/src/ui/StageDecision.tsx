// ui/StageDecision —— 推进 / 回退 / 结算的唯一落点 + 禁用原因（components.md §ui/StageDecision）
//
// 铁律（设计卡返工点 1）：决定区、桌面底栏、移动端底栏**只读同一份** stageActions。
// 本组件不自己算启用态，也不允许调用方传第二套 can*——调用方把 lib/stage.ts 的结果原样传进来，
// 因此同一屏不可能出现「决定区禁用、底栏可点」两个结论。
// 禁用一律带原因：按钮 title + aria-describedby 都指向下面那条 #decision-reason（role=note）。
// 只渲染有意义的动作：open = 推进 + 回退 + 结算；done = 只回退；pending = 不给动作按钮（G12 有意偏离，置灰是噪音）。
import { Button } from './Button'
import type { Stage } from '../api/types'
import { stageStatusLabel, stageTime, stageTitle, type StageActions } from '../lib/stage'
import { cx } from './internal'

export interface StageDecisionProps {
  stage: Stage
  actions: StageActions
  onAdvance: () => void
  onRollback: () => void
  onSettle: () => void
  /** 原因后面的出口链接：去结算（同页滚动到结算区，不发请求） */
  onGoSettle?: () => void
  /** 原因后面的出口链接：去处理未完成业务任务 */
  onGoTasks?: () => void
  className?: string
}

export function StageDecision({ stage, actions, onAdvance, onRollback, onSettle, onGoSettle, onGoTasks, className }: StageDecisionProps) {
  const status = stage.status
  const rolledBack = actions.display === 'rolled-back'
  const hint =
    status === 'open'
      ? '这一段做完了吗？往下走，还是回去改？'
      : rolledBack
        ? '这一段被上游回退让位。'
        : status === 'done'
          ? '这一段已完成，只读。'
          : '这一段还没开始。'

  let note = null
  if (status === 'done') {
    note = (
      <p className="ui-stage-decision__note" id="decision-reason" role="note">
        <span className="ui-stage-decision__mark">✓</span>
        <span>
          {'这一段已完成：' + (stage.decided_by || '未知') + ' 于 ' + stageTime(stage.done_at) + ' 推进。需要改就回退到这一段。'}
        </span>
      </p>
    )
  } else if (rolledBack) {
    note = (
      <p className="ui-stage-decision__note" id="decision-reason" role="note">
        <span className="ui-stage-decision__mark">!</span>
        <span>
          {'上游回退后这一段退回待开始：已经有 ' + stage.open_tasks + ' 个未完成业务任务，历史任务原样保留，但这一段的活暂时不会派单。'}
        </span>
      </p>
    )
  } else if (status === 'pending') {
    note = (
      <p className="ui-stage-decision__note" id="decision-reason" role="note">
        <span className="ui-stage-decision__mark">·</span>
        <span>上一段完成后平台会自动把它打开，并建一张编排任务（编排 agent 据此安排这一段的活）。</span>
      </p>
    )
  } else {
    const ok = actions.reasonTone === 'ok'
    note = (
      <p className={cx('ui-stage-decision__note', !ok && 'ui-stage-decision__note--warn')} id="decision-reason" role="note">
        <span className="ui-stage-decision__mark">{ok ? '✓' : '!'}</span>
        <span>
          {actions.reason}
          {actions.reasonAction === 'settle' && onGoSettle ? (
            <button type="button" className="ui-stage-decision__link" onClick={onGoSettle}>
              去结算
            </button>
          ) : null}
          {actions.reasonAction === 'tasks' && onGoTasks ? (
            <button type="button" className="ui-stage-decision__link" onClick={onGoTasks}>
              去处理任务
            </button>
          ) : null}
        </span>
      </p>
    )
  }

  const advanceTitle = actions.canAdvance ? undefined : actions.reason
  const rollbackTitle = actions.canRollback ? undefined : actions.reason

  return (
    <section className={cx('ui-stage-decision', className)} data-live={status === 'open' || undefined}>
      <p className="ui-stage-decision__hint">{hint}</p>
      <div className="ui-stage-decision__actions">
        {status === 'open' ? (
          <Button
            variant="primary"
            disabled={!actions.canAdvance}
            title={advanceTitle}
            aria-describedby={actions.canAdvance ? undefined : 'decision-reason'}
            onClick={onAdvance}
          >
            推进
          </Button>
        ) : null}
        {status === 'pending' ? null : (
          <Button
            variant="default"
            disabled={!actions.canRollback}
            title={rollbackTitle}
            aria-describedby={actions.canRollback ? undefined : 'decision-reason'}
            onClick={onRollback}
          >
            回退
          </Button>
        )}
        {status === 'open' && !actions.settled ? (
          <Button
            variant="ghost"
            disabled={!actions.canSettle}
            title={actions.canSettle ? undefined : actions.reason}
            aria-describedby={actions.canSettle ? undefined : 'decision-reason'}
            onClick={onSettle}
          >
            {actions.settling ? '结算进行中' : '结算'}
          </Button>
        ) : null}
      </div>
      {note}
      <p className="ui-stage-decision__status">{'阶段状态：' + stageStatusLabel(stage) + ' · ' + stageTitle(stage)}</p>
    </section>
  )
}
