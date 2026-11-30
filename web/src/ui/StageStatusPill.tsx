// ui/StageStatusPill —— 阶段状态的唯一视觉表达（design/stage-ui-195/components.md §ui/StageStatusPill）
//
// 为什么不复用 ui/StatusPill：那是任务七态（待处理 / 待领取 / …），阶段只有四态
//（待开始 / 进行中 / 已完成 / 已退回），两者文案与色板都是不同口径；共用会把「阶段」和「任务」
// 说成同一个东西（方案 §3.2 vs §5）。
// 结构：圆点 + 文案。非交互：没有 hover / focus / disabled，状态是数据不是控件。
// 可访问性：文案本身即语义（不只靠颜色）；title 给「第 2 段 · 进行中」。
import { Badge } from '@mantine/core'
import type { Stage } from '../api/types'
import { stageDisplayStatus, stageStatusLabel, stageTone } from '../lib/stage'
import { cssVar } from '../theme/tokens'
import { cssVars, cx } from './internal'

export interface StageStatusPillProps {
  stage: Pick<Stage, 'status' | 'notes' | 'ordinal'>
  /** 覆盖文案（回退弹层里用「已完成 · 11-26 14:40」这类组合时传） */
  label?: string
  className?: string
}

export function StageStatusPill({ stage, label, className }: StageStatusPillProps) {
  const tone = stageTone(stage)
  const text = label ?? stageStatusLabel(stage)
  return (
    <Badge
      component="span"
      className={cx('ui-stage-pill', `ui-stage-pill--${tone}`, className)}
      data-stage-state={stageDisplayStatus(stage)}
      variant="light"
      color={tone}
      radius="pill"
      title={`第 ${stage.ordinal} 段 · ${text}`}
      leftSection={<span className="ui-stage-pill__dot" aria-hidden="true" />}
      style={cssVars({
        '--badge-height': cssVar('ui-pill-height'),
        '--badge-fz': cssVar('text-caption-size'),
        '--badge-padding-x': cssVar('space-3'),
        '--badge-radius': cssVar('radius-pill'),
      })}
    >
      {text}
    </Badge>
  )
}
