// ui/StageChip —— 阶段条上的一个阶段（design/stage-ui-195/components.md §ui/StageChip）
//
// 结构：#2（mono，caption）→ 方案（单行省略 + title）→ StageStatusPill →「3 未完成」→（done）完成时间。
// 变体（data-state）：pending / open / done / rolled-back。open 那条是**当前阶段**，也是唯一带
// aria-current="step" 的一条（方案 §3.2 不存 current_stage，高亮就是它）。
// 反例：chip 里放「推进」按钮——整条可点 + 内嵌按钮 = 误触；决定在面板里做。
import { UnstyledButton } from '@mantine/core'
import type { Stage } from '../api/types'
import { stageDisplayStatus, stageOrdinal, stageTime } from '../lib/stage'
import { StageStatusPill } from './StageStatusPill'
import { cx } from './internal'

export interface StageChipProps {
  stage: Stage
  onOpen: (stage: Stage) => void
  className?: string
}

export function StageChip({ stage, onOpen, className }: StageChipProps) {
  const state = stageDisplayStatus(stage)
  const open = stage.open_tasks
  const count = open > 0 ? `${open} 未完成` : ''
  const settling = Boolean(stage.settling_task_id) && !stage.settled_at
  const doneAt = stage.status === 'done' && stage.done_at ? stageTime(stage.done_at) : ''
  const aria = `第 ${stage.ordinal} 段，${stage.label}，${state === 'open' ? '进行中' : state === 'done' ? '已完成' : state === 'rolled-back' ? '已退回' : '待开始'}${open > 0 ? `，${open} 个未完成任务` : ''}`

  return (
    <UnstyledButton
      type="button"
      className={cx('ui-stage-chip', className)}
      data-state={state}
      aria-current={state === 'open' ? 'step' : undefined}
      aria-label={aria}
      onClick={() => onOpen(stage)}
    >
      <span className="ui-stage-chip__head">
        <span className="ui-stage-chip__ordinal">{stageOrdinal(stage)}</span>
        <span className="ui-stage-chip__label" title={stage.label}>
          {stage.label}
        </span>
        <StageStatusPill stage={stage} />
      </span>
      <span className="ui-stage-chip__meta">
        {settling ? <span className="ui-stage-chip__flag">结算中</span> : null}
        {count ? <span className="ui-stage-chip__count">{count}</span> : null}
        {doneAt ? <span className="ui-stage-chip__doneAt">{doneAt}</span> : null}
      </span>
    </UnstyledButton>
  )
}
