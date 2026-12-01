// ui/StageTargetList —— 回退弹层里的目标选择（components.md §ui/StageTargetList）
//
// 单选列表而不是下拉：目标行要同时给出「已完成时间 + 是否已结算」，选错代价高（下游会退回待开始），
// 下拉把这三样都藏起来了。
// 状态：rest / hover（描边加深）/ focus-visible / disabled（提交中整列表只读）/ empty（没有 done 阶段）。
// 可访问性：radiogroup + radio 语义（Mantine Radio.Group + Radio.Card）。
import { Radio } from '@mantine/core'
import type { Stage } from '../api/types'
import { stageTime, stageTitle } from '../lib/stage'
import { cx } from './internal'

export interface StageTargetListProps {
  /** 可回退目标（只含 status === 'done' 的阶段，按 ordinal 升序） */
  targets: Stage[]
  /** 选中的目标 stage_id；null = 未选（默认不预选，避免误提交） */
  value: string | null
  onChange: (stageId: string) => void
  /** 提交中：整列表只读 */
  disabled?: boolean
  /** 已失效的目标（409 stage_not_done 之后标灰）：只做视觉提示，选中态由父层清掉 */
  staleIds?: string[]
  className?: string
}

export function StageTargetList({ targets, value, onChange, disabled = false, staleIds = [], className }: StageTargetListProps) {
  if (targets.length === 0) {
    return (
      <p className={cx('ui-stage-targets__empty', className)}>
        还没有已完成的阶段，暂时没有可以回退的目标。阶段完成之后才能回退。
      </p>
    )
  }
  return (
    <Radio.Group
      className={cx('ui-stage-targets', className)}
      value={value || ''}
      onChange={onChange}
      aria-label="选目标阶段"
    >
      {targets.map((stage) => {
        const stale = staleIds.includes(stage.stage_id)
        const meta = '已完成 ' + stageTime(stage.done_at) + (stage.decided_by ? ' · ' + stage.decided_by + ' 推进' : '')
        return (
          <Radio.Card
            className="ui-stage-targets__row"
            key={stage.stage_id}
            value={stage.stage_id}
            disabled={disabled || stale}
            data-stale={stale || undefined}
          >
            <Radio.Indicator />
            <span className="ui-stage-targets__main">
              <span className="ui-stage-targets__title">{stageTitle(stage)}</span>
              <span className="ui-stage-targets__meta">{meta}</span>
            </span>
            {stage.settled_at ? <span className="ui-stage-targets__flag">已结算</span> : null}
          </Radio.Card>
        )
      })}
    </Radio.Group>
  )
}
