// ui/StageGroup —— 「按阶段」视图里的一段（components.md §ui/StageGroup）
//
// 结构：组头（#序号 + 阶段名 + 状态徽标 + 「N 个业务任务 · M 个编排过程」+ 打开阶段）
//       → 组体：业务任务按状态分组（两列栅格）+ 右侧（≥1280）/ 下方（<1280）独立的「编排过程」栏。
// 为什么单独一栏放平台任务：平台任务不参与阶段阻塞判定（§7.8）、不进 7 列看板，
// 混进业务任务清单会让人以为它们也挡着推进（design/screens/tasks.md「区分口径」三处一致）。
// 本组件是**纯展示**：不发请求、不做派生（分组顺序读 lib/stage 的 TASK_GROUP_ORDER），
// 数据与回调由 features/board/StagesView 传入。
import { Button } from './Button'
import { PlatformTaskRow } from './PlatformTaskRow'
import { SkeletonCard } from './SkeletonCard'
import { StageStatusPill } from './StageStatusPill'
import { TaskCard } from './TaskCard'
import { kindLabelOf } from '../lib/flow'
import { statusLabel } from '../lib/labels'
import { stageDisplayStatus, stageOrdinal, TASK_GROUP_ORDER } from '../lib/stage'
import type { Stage, Task } from '../api/types'
import { cx } from './internal'

export interface StageGroupProps {
  stage: Stage
  /** 本阶段的业务任务（组件内部按状态分组，顺序读 TASK_GROUP_ORDER） */
  business: Task[]
  /** 本阶段的平台任务（编排 / 结算）：只在这个栏里出现 */
  platform: Task[]
  loading?: boolean
  /** 打开阶段面板 */
  onOpenStage?: (stage: Stage) => void
  /** 打开任务详情（业务卡 / 平台任务行都走它） */
  onOpenTask?: (taskId: string) => void
  className?: string
}

export function StageGroup({
  stage,
  business,
  platform,
  loading = false,
  onOpenStage,
  onOpenTask,
  className,
}: StageGroupProps) {
  const display = stageDisplayStatus(stage)
  // 任务还没回来时不给 0（0 会被读成「这一段真的没有任务」，与骨架自相矛盾）
  const count = loading
    ? '— 个业务任务 · — 个编排过程'
    : business.length + ' 个业务任务 · ' + platform.length + ' 个编排过程'

  return (
    <section
      className={cx('ui-stage-group', className)}
      data-ui="stage-group"
      data-stage-state={display}
      data-stage-key={stage.key}
      aria-label={'阶段 ' + stageOrdinal(stage) + ' ' + stage.label}
    >
      <header className="ui-stage-group__head">
        <span className="ui-stage-group__ordinal">{stageOrdinal(stage)}</span>
        <span className="ui-stage-group__label">{stage.label}</span>
        <StageStatusPill stage={stage} />
        <span className="ui-stage-group__count" data-ui="stage-group-count">
          {count}
        </span>
        <span className="ui-stage-group__spacer" />
        <Button variant="default" size="sm" onClick={onOpenStage ? () => onOpenStage(stage) : undefined}>
          打开阶段
        </Button>
      </header>

      {display === 'pending' ? (
        <p className="ui-stage-group__note">{'这一段还没开始，任务暂不派单；历史任务仍然可读。'}</p>
      ) : null}

      <div className="ui-stage-group__body">
        <div className="ui-stage-group__biz" data-ui="stage-group-business">
          {loading ? (
            <>
              <SkeletonCard lines={2} />
              <SkeletonCard lines={2} />
            </>
          ) : business.length === 0 ? (
            <p className="ui-stage-group__empty">{'这一段还没有业务任务。'}</p>
          ) : (
            TASK_GROUP_ORDER.map((status) => {
              const items = business.filter((task) => task.status === status)
              if (items.length === 0) return null
              return (
                <div className="ui-stage-group__statusRow" key={status}>
                  <p className="ui-stage-group__statusHead">
                    {statusLabel(status)}
                    <span className="ui-stage-group__statusCount">{items.length}</span>
                  </p>
                  <div className="ui-stage-group__cards">
                    {items.map((task) => (
                      <TaskCard
                        key={task.task_id}
                        title={task.title}
                        taskId={task.task_id}
                        kind={task.kind}
                        kindLabel={kindLabelOf(task)}
                        status={task.status}
                        priority={task.priority}
                        attempts={task.attempt}
                        maxAttempts={task.max_attempts}
                        updatedAt={undefined}
                        ariaLabel={task.title + '（' + stage.label + ' · ' + statusLabel(task.status) + '）'}
                        onClick={() => onOpenTask?.(task.task_id)}
                      />
                    ))}
                  </div>
                </div>
              )
            })
          )}
        </div>

        <aside className="ui-stage-group__lane" data-ui="stage-group-lane">
          <p className="ui-stage-group__laneHead">
            {'编排过程'}
            <span className="ui-stage-group__laneHint">平台任务</span>
          </p>
          {loading ? (
            <SkeletonCard lines={1} />
          ) : platform.length === 0 ? (
            <p className="ui-stage-group__empty">{'这一段还没有平台任务。'}</p>
          ) : (
            <div className="ui-stage-group__platform">
              {platform.map((task) => (
                <PlatformTaskRow key={task.task_id} task={task} onOpen={onOpenTask} />
              ))}
            </div>
          )}
        </aside>
      </div>
    </section>
  )
}
