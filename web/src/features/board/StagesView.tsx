// features/board/StagesView —— 看板页的「按阶段」渲染分支（design/stage-ui-195/screens/tasks.md）
//
// 定位（G10 定案）：**同一路由的渲染分支**（`?view=stages`），不新增路由 / 导航项 / 页面组件。
// 默认仍是 7 列看板；切到按阶段只是换一块正文，页头（项目名、视图切换、筛选、新建任务）与
// 阶段条一概不动，筛选（类型 / 状态）对两个视图同源生效。
//
// 数据：`GET /v1/stages?project_id=`（页头已拉，这里透传）+ **按阶段** `GET /v1/tasks?stage_id=`
// 逐段拉（G5：不再「全量 300 条拉回前端分组」）。`open_tasks` 由阶段 DTO 给，前端不重算。
// 平台任务与业务任务在每一段里分成两栏（`ui/StageGroup` 内部负责），混排会让人以为它们也挡着推进。
import { useMemo } from 'react'
import { api } from '../../api/client'
import type { Stage, Task } from '../../api/types'
import { useAutoRefresh } from '../../hooks/useAutoRefresh'
import { isPlatformKind } from '../../lib/stage'
import { REFRESH_INTERVALS } from '../../lib/refresh'
import { EmptyState, SkeletonCard, StageGroup } from '../../ui'
import { ErrorBar } from '../shell/ErrorBar'

/** 每段最多拉多少条：与看板同限（300）；阶段内任务不会到百级，这里只是兜底上限 */
const STAGE_TASK_LIMIT = 300

export interface StagesViewFilters {
  kind: string
  status: string
}

export interface StagesViewProps {
  projectId: string
  stages: Stage[]
  /** 阶段数据还在读（骨架） */
  stagesLoading: boolean
  /** 页头筛选（类型 / 状态），与 7 列看板共用 */
  filters: StagesViewFilters
  /** 「新建任务」是否被禁用（项目已关闭 / 没有 open 阶段），与页头按钮同一份判断 */
  createDisabled: boolean
  onCreateTask: () => void
  onOpenStage: (stage: Stage) => void
  onOpenTask: (taskId: string) => void
}

const EMPTY_TASKS: Task[] = []

export function StagesView({
  projectId,
  stages,
  stagesLoading,
  filters,
  createDisabled,
  onCreateTask,
  onOpenStage,
  onOpenTask,
}: StagesViewProps) {
  const stageKey = stages.map((stage) => stage.stage_id).join('\u0000')

  // 一次刷新 = 逐段并发拉，再收口成「阶段 id → 任务列表」；单飞与失败保留上次数据由 hook 保证。
  // 返回值带上「这份结果是哪一套阶段算出来的」（key）：阶段行还没到手时的一次空拉
  // 不能当成「这个项目没有业务任务」，否则首帧会闪一次假空态（实拍抓到）。
  const { data, error, refresh } = useAutoRefresh({
    intervalMs: REFRESH_INTERVALS.tasks,
    scope: projectId + '|' + filters.kind + '|' + filters.status + '|' + stageKey,
    load: async () => {
      const ids = stageKey === '' ? [] : stageKey.split('\u0000')
      const lists = await Promise.all(
        ids.map((stageId) =>
          api.listTasks({
            project_id: projectId,
            stage_id: stageId,
            kind: filters.kind || undefined,
            status: (filters.status || undefined) as Task['status'] | undefined,
            limit: STAGE_TASK_LIMIT,
          }),
        ),
      )
      const map: Record<string, Task[]> = {}
      ids.forEach((stageId, index) => {
        map[stageId] = lists[index]?.items ?? EMPTY_TASKS
      })
      return { key: stageKey, map }
    },
  })

  // 只认「与当前阶段集合同源」的那一份结果；阶段变了但新结果还没回来的那一小段按加载中处理
  const ready = data !== undefined && data.key === stageKey
  const byStage = ready ? data.map : {}

  const { businessTotal, platformTotal } = useMemo(() => {
    let business = 0
    let platform = 0
    for (const list of Object.values(byStage)) {
      for (const task of list) {
        if (isPlatformKind(task.kind)) platform += 1
        else business += 1
      }
    }
    return { businessTotal: business, platformTotal: platform }
  }, [byStage])

  const noStages = stages.length === 0 && !stagesLoading
  // 加载中 = 阶段行还没到手，或还没拿到与当前阶段集合同源的任务（错误态另算，见 error 分支）
  const loading = !noStages && (stagesLoading || !ready)
  // 全局空态：读到了、但一段业务任务都没有（项目刚建：只有编排任务在跑）
  const empty = !loading && ready && businessTotal === 0

  if (empty) {
    return (
      <div className="bp-stages" data-ui="stages-view" data-stages-state="empty">
        <p className="bp-stages__bar" data-ui="stages-bar">
          {stages.length + ' 段 · 0 个业务任务 · ' + platformTotal + ' 个平台任务'}
          <span className="bp-stages__hint">{'平台任务单独成栏，不混进业务任务清单'}</span>
        </p>
        <EmptyState
          className="bp-stages__empty"
          title="还没有业务任务"
          description="这一段的编排任务在跑：编排 agent 会按白名单安排任务，你也可以直接新建。"
          actionLabel={createDisabled ? undefined : '新建任务'}
          onAction={createDisabled ? undefined : onCreateTask}
        />
      </div>
    )
  }

  return (
    <div className="bp-stages" data-ui="stages-view" data-stages-state={error !== '' && ready ? 'error' : loading ? 'loading' : 'default'}>
      <p className="bp-stages__bar" data-ui="stages-bar" data-stages-loading={loading || undefined}>
        {stages.length + ' 段 · ' + (loading ? '— 个业务任务' : businessTotal + ' 个业务任务') + ' · ' + (loading ? '— 个平台任务' : platformTotal + ' 个平台任务')}
        <span className="bp-stages__hint">{'平台任务单独成栏，不混进业务任务清单'}</span>
      </p>

      {error === '' ? null : (
        <ErrorBar
          className="bp-stages__error"
          title={ready ? '任务加载失败：保留上次数据' : '任务加载失败'}
          message={
            ready
              ? '当前显示的是上一次成功取到的任务，阶段条与分组头照常可用。'
              : '还没有取到任何任务，重试一次；自动刷新也会继续重试。'
          }
          detail={error + '（GET /v1/tasks?stage_id=）'}
          retryLabel="重试"
          onRetry={() => refresh()}
        />
      )}

      {stagesLoading && !loading ? (
        <div className="bp-stages__skeleton" aria-busy="true">
          <SkeletonCard lines={2} />
        </div>
      ) : null}

      {stages.map((stage) => {
        const list = byStage[stage.stage_id] ?? EMPTY_TASKS
        return (
          <StageGroup
            key={stage.stage_id}
            stage={stage}
            business={list.filter((task) => !isPlatformKind(task.kind))}
            platform={list.filter((task) => isPlatformKind(task.kind))}
            loading={loading}
            onOpenStage={onOpenStage}
            onOpenTask={onOpenTask}
          />
        )
      })}

      {noStages ? (
        <EmptyState
          title="没有读到阶段"
          description="这个项目还没有阶段行：刷新一次阶段条再看，或回项目列表确认项目状态。"
          actionLabel="重试"
          onAction={() => refresh()}
        />
      ) : null}
    </div>
  )
}

/** 视图切换的入口（页头 Segmented 用）：写进 URL，刷新 / 分享后保持 */
export const VIEW_OPTIONS = [
  { value: 'board', label: '看板' },
  { value: 'stages', label: '按阶段' },
]

/** 未知 view 值一律按默认 7 列看板渲染（脏 URL 不做半截渲染）。导出给 BoardPage 判定 */
export function normalizeView(raw: string | null): 'board' | 'stages' {
  return raw === 'stages' ? 'stages' : 'board'
}
