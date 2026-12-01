// ui/StageBar —— 看板页头的阶段条（design/stage-ui-195/screens/stage-bar.md）
//
// 结构：移动端上方的「第 N / M 段 · <label>」指示器 → 横向滚动条（N 个 StageChip + N-1 个 → 连接符）
//       指示器的分母是**配置里的阶段总数 M**（`GET /v1/stages` 的 `stage_total`），不是条目数：
//       从第 N 段起步的项目只有 M-N+1 条，用条目数当分母会显示「第 2 / 2 段」「第 3 / 1 段」
//       这种与阶段身份不符、甚至 x > y 的数（issue #209 A-3）。
//       → 尾部的提示条（由页面传入：末段完成时是「全部阶段已完成 + 关闭项目」）。
// 状态：default / loading（3 个骨架 chip）/ error（位置换成错误条，**不整块消失**，避免下方看板跳动）
//       / empty（返回 0 条时给一行说明 + 刷新，理论上不会发生：阶段在项目创建时物化 §7.1）。
// 可访问性：容器 role="group" aria-label="阶段"；←/→ 在 chip 之间移动焦点并滚入视口。
// 反例：做成下拉选择器（那会变成「当前阶段选择器」，与「不存 current_stage」冲突）。
import { useCallback, useRef } from 'react'
import type { KeyboardEvent, ReactNode } from 'react'
import type { Stage } from '../api/types'
import { openStageOf, sortedStages, stageTitle } from '../lib/stage'
import { Alert } from './Alert'
import { EmptyState } from './EmptyState'
import { StageChip } from './StageChip'
import { cx } from './internal'

export interface StageBarProps {
  stages: Stage[]
  /**
   * 配置里的阶段总数 M（`stage_total`）：指示器「第 x / y 段」的分母。
   * 不能用 `stages.length`——中间起步的项目只有 M-N+1 条（issue #209 A-3）。
   * 0 / 缺省时回落到条目数，只为首帧（响应未到）不显示「第 x / 0 段」。
   */
  stageTotal: number
  /** 阶段列表未回来（首拉）：3 个骨架 chip，页头与看板列照常 */
  loading?: boolean
  /** GET /v1/stages 失败：位置换成错误条 + 重试，保留上次数据 */
  error?: string
  onRetry?: () => void
  onOpenStage: (stage: Stage) => void
  /** 尾部提示条（末段完成 / 项目已关闭），由页面给：它带动作（关闭项目） */
  notice?: ReactNode
  className?: string
}

export function StageBar({
  stages,
  stageTotal,
  loading = false,
  error = '',
  onRetry,
  onOpenStage,
  notice,
  className,
}: StageBarProps) {
  const list = sortedStages(stages)
  const open = openStageOf(list)
  // 分母取配置阶段总数；没有进行中的阶段（末段已完成 / 项目已关闭）时按 M 显示，
  // 不能让 x 落到 list.length 上——那正是「第 3 / 1 段」的来源。
  const total = stageTotal > 0 ? stageTotal : list.length
  const index = open ? open.ordinal : total
  const scroller = useRef<HTMLDivElement | null>(null)

  // ←/→ 在 chip 之间移动焦点：条是横向滚动的，键盘用户不该只能 Tab 逐个穿过整条。
  const onKeyDown = useCallback((event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
    const buttons = Array.from(scroller.current?.querySelectorAll<HTMLButtonElement>('.ui-stage-chip') ?? [])
    if (buttons.length === 0) return
    const current = buttons.findIndex((button) => button === document.activeElement)
    if (current < 0) return
    const step = event.key === 'ArrowRight' ? 1 : -1
    const next = buttons[Math.min(buttons.length - 1, Math.max(0, current + step))]
    if (!next || next === buttons[current]) return
    event.preventDefault()
    next.focus()
    next.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [])

  if (error !== '') {
    return (
      <div className={cx('ui-stage-bar', 'ui-stage-bar--error', className)} data-ui="stage-bar" data-state="error">
        <Alert
          tone="danger"
          title="阶段加载失败：保留上次数据（GET /v1/stages）"
          actionLabel="重试"
          onAction={onRetry}
        >
          阶段条、阶段面板与推进/回退都依赖这一份数据；看板列与任务照常可读。
        </Alert>
        {notice}
      </div>
    )
  }

  if (!loading && list.length === 0) {
    return (
      <div className={cx('ui-stage-bar', className)} data-ui="stage-bar" data-state="empty">
        <EmptyState
          title="这个项目没有阶段记录"
          description="阶段在项目创建时按流程配置物化（GET /v1/stages）。没读到就先刷新一次。"
          actionLabel="刷新"
          actionVariant="default"
          onAction={onRetry}
        />
      </div>
    )
  }

  return (
    <div className={cx('ui-stage-bar', className)} data-ui="stage-bar" data-state={loading ? 'loading' : 'default'}>
      {/* loading 首帧阶段数还是 0：「第 0 / 0 段」是假信息，改成一句加载提示（M7） */}
      <p className="ui-stage-bar__indicator" data-ui="stage-indicator">
        {loading ? '阶段加载中…' : `第 ${index} / ${total} 段 · ${open ? open.label : '没有进行中的阶段'}`}
      </p>
      <div className="ui-stage-bar__row">
        <div
          className="ui-stage-bar__scroll"
          role="group"
          aria-label="阶段"
          tabIndex={-1}
          ref={scroller}
          onKeyDown={onKeyDown}
        >
          {loading
            ? [0, 1, 2].map((key) => (
                <div className="ui-stage-bar__skeleton" key={key} aria-hidden="true">
                  <span className="ui-stage-bar__skeletonLine" />
                  <span className="ui-stage-bar__skeletonLine ui-stage-bar__skeletonLine--short" />
                </div>
              ))
            : list.map((stage, position) => (
                <span className="ui-stage-bar__cell" key={stage.stage_id}>
                  {position > 0 ? (
                    <span className="ui-stage-bar__arrow" aria-hidden="true">
                      →
                    </span>
                  ) : null}
                  <StageChip stage={stage} onOpen={onOpenStage} />
                </span>
              ))}
        </div>
        {notice ? <div className="ui-stage-bar__notice">{notice}</div> : null}
      </div>
      {loading ? null : (
        <p className="ui-stage-bar__sr" aria-live="polite">
          {open ? `当前阶段：${stageTitle(open)}` : '当前没有进行中的阶段'}
        </p>
      )}
    </div>
  )
}
