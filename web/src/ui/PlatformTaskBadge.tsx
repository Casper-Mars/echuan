// ui/PlatformTaskBadge —— 平台任务（编排 / 结算）的类别徽标（components.md §ui/PlatformTaskBadge）
//
// 为什么要单独一个徽标：业务任务的类型徽标说的是「这段活是什么类型」，平台任务说的是
// 「这件事是平台自己派给自己的活」（编排 / 结算）。它们必须一眼分得开——平台任务不进看板列、
// 不参与阶段推进的阻塞判定（§7.8），用 KindBadge 假装成业务类型就会混淆这两件事。
// 变体：orchestrate → 「编排」，settle → 「结算」；两色相同（平台任务是一个类别，不是两种状态）。
import { Badge } from '@mantine/core'
import { cssVar } from '../theme/tokens'
import { cssVars, cx } from './internal'

export type PlatformKind = 'orchestrate' | 'settle'

const LABEL: Record<PlatformKind, string> = {
  orchestrate: '编排',
  settle: '结算',
}

export interface PlatformTaskBadgeProps {
  kind: PlatformKind | string
  className?: string
}

export function PlatformTaskBadge({ kind, className }: PlatformTaskBadgeProps) {
  const platform: PlatformKind = kind === 'settle' ? 'settle' : 'orchestrate'
  return (
    <Badge
      component="span"
      className={cx('ui-platform-badge', className)}
      data-platform-kind={platform}
      variant="outline"
      color="info"
      radius="sm"
      title={'平台任务：' + LABEL[platform]}
      leftSection={<span className="ui-platform-badge__icon" aria-hidden="true" />}
      style={cssVars({
        '--badge-height': cssVar('ui-pill-height'),
        '--badge-fz': cssVar('text-caption-size'),
        '--badge-padding-x': cssVar('space-2'),
        '--badge-radius': cssVar('radius-4'),
      })}
    >
      {LABEL[platform]}
    </Badge>
  )
}
