// ui/PlatformTaskRow —— 「编排过程」栏里的一行平台任务（components.md §ui/PlatformTaskRow）
//
// 结构：PlatformTaskBadge → 标题（单行省略 + title）→ StatusPill → 时间 → task_id（mono，截断显示）。
// 反例：把平台任务塞进业务任务的分组列表——需求原文要求「单独一栏」。
// 可访问性：整行是 button，aria-label =「编排任务：<标题>，<状态>」。
import { UnstyledButton } from '@mantine/core'
import type { Task } from '../api/types'
import { statusLabel } from '../lib/labels'
import { stageClock } from '../lib/stage'
import { PlatformTaskBadge } from './PlatformTaskBadge'
import { StatusPill } from './StatusPill'
import { cx } from './internal'

export interface PlatformTaskRowProps {
  task: Task
  onOpen?: (taskId: string) => void
  /** 高亮这一行（刚被推进创建出来的编排任务） */
  highlighted?: boolean
  className?: string
}

export function PlatformTaskRow({ task, onOpen, highlighted = false, className }: PlatformTaskRowProps) {
  const platform = task.kind === 'settle' ? '结算' : '编排'
  return (
    <UnstyledButton
      type="button"
      className={cx('ui-platform-row', className)}
      data-highlighted={highlighted || undefined}
      aria-label={platform + '任务：' + task.title + '，' + statusLabel(task.status)}
      onClick={() => onOpen?.(task.task_id)}
    >
      <span className="ui-platform-row__line">
        <PlatformTaskBadge kind={task.kind} />
        <span className="ui-platform-row__title" title={task.title}>
          {task.title}
        </span>
      </span>
      <span className="ui-platform-row__meta">
        <StatusPill status={task.status} />
        <span className="ui-platform-row__id" title={task.task_id}>
          {task.task_id}
        </span>
        <span className="ui-platform-row__time">{stageClock(task.update_time)}</span>
      </span>
    </UnstyledButton>
  )
}
