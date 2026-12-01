// ui/EmptyState —— 空列表 / 空附件 / 空队列，design/components.md §ui/EmptyState
//
// 结构：标题 → 一句说明（为什么空 + 下一步）→ 主操作（虚线描边容器）。
// 状态：块本身仅 rest（不适用 loading / invalid）；主操作可以按调用方的门控禁用并给原因
//   （阶段结算空态用它：身份未设定时按钮在位但不可点，说明与控制区同源）。
// 可访问性：标题用 <p> + 视觉层级，不用装饰性插图（平台不存二进制资产）。
import type { ReactNode } from 'react'
import { Stack, Text } from '@mantine/core'
import { cssVar } from '../theme/tokens'
import { Button, type ButtonVariant } from './Button'
import { cssVars, cx } from './internal'

export interface EmptyStateProps {
  title: string
  /** 为什么空 + 下一步 */
  description?: string
  /** 主操作（如「新建任务」）；不传则只展示说明 */
  actionLabel?: string
  onAction?: () => void
  actionVariant?: ButtonVariant
  /** 主操作暂不可用：按钮仍在位，置灰（原因见 actionTitle 与页面里的原因行） */
  actionDisabled?: boolean
  /** 禁用原因（悬停提示）；可点时不传 */
  actionTitle?: string
  /** 指向页面里禁用原因那一段的 id（读屏用）；可点时不传 */
  actionDescribedBy?: string
  /** 错误态：标题换成错误文案时用 tone="danger" 给容器加语义描边 */
  tone?: 'neutral' | 'danger'
  /** 附加内容（如错误详情 / 兜底链接） */
  children?: ReactNode
  className?: string
}

export function EmptyState({
  title,
  description,
  actionLabel,
  onAction,
  actionVariant = 'primary',
  actionDisabled = false,
  actionTitle,
  actionDescribedBy,
  tone = 'neutral',
  children,
  className,
}: EmptyStateProps) {
  // 块内节奏按 ref（issue #89 A4）：标题 / 说明 / 操作之间 gap = space-4(12)。
  // ref 的 .empty 是 gap 8 + 标题 <p> 自带上下 margin；Mantine Text 清掉了 margin，这里补进 gap。
  return (
    <Stack
      className={cx('ui-empty-state', className)}
      data-tone={tone}
      align="center"
      justify="center"
      gap={cssVar('space-4')}
      style={cssVars({ '--empty-state-radius': cssVar('radius-12') })}
    >
      <Text component="p" className="ui-empty-state__title">
        {title}
      </Text>
      {description ? (
        <Text component="p" className="ui-empty-state__description">
          {description}
        </Text>
      ) : null}
      {children}
      {actionLabel && onAction ? (
        <Button
          variant={actionVariant}
          size="md"
          disabled={actionDisabled}
          title={actionTitle}
          describedBy={actionDescribedBy}
          onClick={onAction}
        >
          {actionLabel}
        </Button>
      ) : null}
    </Stack>
  )
}
