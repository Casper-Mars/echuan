// ui/StageTimeline —— 阶段动作流水（components.md §ui/StageTimeline）
//
// 数据：阶段 DTO 的 notes[]（§8.2 的 append-only 流水），一条 notes 一行，不做「任务事件」合并。
// `suspended` 条目直接读 notes.from 渲染「因「方案」回退退回待开始」——前端不做 ordinal → label 映射
// （设计卡返工点 4：写死「上游回退」与规格不符）。
// 空态「还没有动作记录」；加载中由面板给骨架，本组件不自己转圈。
// 可访问性：<ol> 语义；时间用 <time datetime>。
import type { StageNote } from '../api/types'
import { DEFAULT_ADVANCE_LABEL, noteBy, noteText, noteTone, stageTime, type StageAdvanceLabel } from '../lib/stage'
import { Chip } from './Chip'
import { cx } from './internal'

export interface StageTimelineProps {
  notes: StageNote[]
  /** 关联任务 chip 可点进任务详情（时间线只读，跳转不是决定） */
  onOpenTask?: (taskId: string) => void
  /** 推进类条目的动词（末段「完成」）；缺省「推进」，动词只影响展示，notes 数据不动 */
  advanceLabel?: StageAdvanceLabel
  className?: string
}

export function StageTimeline({
  notes,
  onOpenTask,
  advanceLabel = DEFAULT_ADVANCE_LABEL,
  className,
}: StageTimelineProps) {
  if (notes.length === 0) {
    return <p className={cx('ui-stage-timeline__empty', className)}>还没有动作记录</p>
  }
  return (
    <ol className={cx('ui-stage-timeline', className)}>
      {notes.map((note, index) => {
        const taskId = note.settle || note.task || ''
        const reason = note.action === 'rollback' ? (note.reason ? '理由：' + note.reason : '没有填理由') : ''
        const by = noteBy(note)
        const key = (note.at || 'at') + '|' + (note.action || 'action') + '|' + String(index)
        return (
          <li className="ui-stage-timeline__row" key={key} data-tone={noteTone(note)}>
            <time className="ui-stage-timeline__time" dateTime={note.at || undefined}>
              {stageTime(note.at)}
            </time>
            <span className="ui-stage-timeline__dot" aria-hidden="true" />
            <span className="ui-stage-timeline__body">
              <span className="ui-stage-timeline__action">{noteText(note, advanceLabel)}</span>
              {by ? <span className="ui-stage-timeline__by">{by}</span> : null}
              {reason ? <span className="ui-stage-timeline__note">{reason}</span> : null}
              {taskId ? (
                <Chip title={taskId} onClick={onOpenTask ? () => onOpenTask(taskId) : undefined}>
                  {taskId}
                </Chip>
              ) : null}
            </span>
          </li>
        )
      })}
    </ol>
  )
}
