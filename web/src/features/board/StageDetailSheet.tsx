// features/board/StageDetailSheet —— 阶段面板的数据容器（方案 §8.5 / §6.3）
//
// 职责：拉阶段（GET /v1/stages?id=）与本阶段任务（GET /v1/tasks?stage_id=）、把三个动作接到接口上、
// 把 409 映射成面板内联态；渲染交给 ui/StageDetailPanel（容器不碰样式与展示）。
// 派生只有一份：actions = lib/stage.ts 的 stageActions，传给面板后决定区与底栏共用（返工点 1）。
// 段位（issue #228）：isLast / advanceLabel 也来自这一份派生，随 props 传给推进弹层（seq4 接缝）；
// 末段「完成」成功后先回调 onStageCompleted（看板的一次性轻确认），再关面板。
// 轮询：面板打开期间 15s 一次（与看板同一节拍），结算在跑时同样靠它把结果拉上来。
import { useCallback, useEffect, useMemo, useState } from 'react'
import { ApiError, api } from '../../api/client'
import type { Stage, Task } from '../../api/types'
import { isPlatformKind, isUnfinishedTask, nextStageOf, stageActions } from '../../lib/stage'
import { Alert, StageDetailPanel } from '../../ui'
import { AdvanceConfirm } from './AdvanceConfirm'
import { RollbackDialog } from './RollbackDialog'

/** 面板内联提示：结算派出成功 / 已有结算在跑 / 服务端错误码落地，不用 toast（动作结果要停在那里） */
type Notice = { tone: 'info' | 'warning' | 'danger'; title: string; text: string } | null

export interface StageDetailSheetProps {
  projectId: string
  /** 面板当前阶段 id；空串 = 面板关闭 */
  stageId: string
  /** 看板已拉的阶段列表（问题清单归属映射；条目数**不是**阶段总数） */
  stages: Stage[]
  /**
   * 配置里的阶段总数 M（`GET /v1/stages` 的 `stage_total`）：面板头部「第 x / y 段」的分母。
   * 不能用 `stages.length`——从第 N 段起步的项目只有 M-N+1 行（issue #209 A-3）。
   */
  stageTotal: number
  identity: string
  onClose: () => void
  onEditIdentity: () => void
  /** 阶段数据变了（结算/推进/回退之后）：看板阶段条与看板列一起刷新 */
  onStagesChanged: () => void
  /** 切到另一条阶段（推进成功切到下一段 / 回退成功打开目标段） */
  onOpenStage: (stageId: string) => void
  onOpenTask: (taskId: string) => void
  onCreateTask: () => void
  /**
   * 末段「完成」成功（next_stage === null）：看板据此给一条一次性轻确认。
   * 只做接缝——载体与样式归看板（设计卡 R4 / 未决 1），面板自己不弹提示。
   */
  onStageCompleted?: () => void
}

const EMPTY_TASKS: Task[] = []

export function StageDetailSheet({
  projectId,
  stageId,
  stages,
  stageTotal,
  identity,
  onClose,
  onEditIdentity,
  onStagesChanged,
  onOpenStage,
  onOpenTask,
  onCreateTask,
  onStageCompleted,
}: StageDetailSheetProps) {
  const opened = stageId !== ''
  const [stage, setStage] = useState<Stage | null>(null)
  const [tasks, setTasks] = useState<Task[]>(EMPTY_TASKS)
  const [loading, setLoading] = useState(false)
  const [tasksLoading, setTasksLoading] = useState(false)
  const [error, setError] = useState('')
  const [tasksError, setTasksError] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [notice, setNotice] = useState<Notice>(null)
  const [advanceOpen, setAdvanceOpen] = useState(false)
  const [rollbackOpen, setRollbackOpen] = useState(false)
  const [highlightSettle, setHighlightSettle] = useState(false)
  const [highlightTaskId, setHighlightTaskId] = useState<string | undefined>(undefined)

  const reload = useCallback(async () => {
    if (stageId === '') return
    setTasksLoading(true)
    try {
      const [one, list] = await Promise.all([
        api.getStage(stageId),
        api.listTasks({ project_id: projectId, stage_id: stageId, limit: 300 }),
      ])
      setStage(one)
      setTasks(list.items ?? EMPTY_TASKS)
      setError('')
      setTasksError('')
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : String(cause)
      setError(message)
      setTasksError(message)
    } finally {
      setTasksLoading(false)
      setLoading(false)
    }
  }, [projectId, stageId])

  // 打开 / 换阶段：立即拉一次 + 15s 轮询（关闭时清定时器）
  useEffect(() => {
    if (stageId === '') return
    setLoading(true)
    setNotice(null)
    setHighlightTaskId(undefined)
    void reload()
    const timer = setInterval(() => {
      void reload()
    }, 15000)
    return () => clearInterval(timer)
  }, [stageId, reload])

  // 面板以**自己拉的那一条**为准（GET /v1/stages?id= 是刚拉的，看板那份最多滞后 15s）；
  // 只有详情还没到手时才回退到看板列表里那条，避免面板白屏。两份的 notes/issues 都在，
  // 「已退回」的派生照样成立——所以这里不需要把两份合并。
  const shown = useMemo(() => stage ?? stages.find((item) => item.stage_id === stageId) ?? null, [stages, stageId, stage])

  const openTasks = useMemo(
    () => tasks.filter((task) => !isPlatformKind(task.kind) && isUnfinishedTask(task)),
    [tasks],
  )

  // 段位（首段 / 末段）并进同一条派生（issue #228 §4 改动点 3）：决定区与底栏都只读这一份，
  // 入参就是面板已有的两个 prop——阶段行列表（取 ordinal）与配置总数 stage_total，成对传。
  const actions = stageActions(shown, {
    openTasks,
    settling: Boolean(shown?.settling_task_id) && !shown?.settled_at,
    dataError: error !== '',
    submitting,
    identity,
    stages,
    stageTotal,
  })

  const settlingTask = useMemo(
    () => tasks.find((task) => task.task_id === shown?.settling_task_id) ?? null,
    [tasks, shown?.settling_task_id],
  )

  const settleError = (cause: unknown) => {
    if (cause instanceof ApiError) {
      if (cause.code === 'stage_has_open_cards') {
        setNotice({ tone: 'warning', title: '这一段还有未完成业务任务（409 stage_has_open_cards）', text: '先处理完这些任务再结算；平台任务不算在内。' })
        return
      }
      if (cause.code === 'stage_not_open') {
        setNotice({ tone: 'warning', title: '这个阶段已经不在进行中了（409 stage_not_open）', text: '可能在另一个窗口被推进或回退过，刷新阶段后再决定。' })
        return
      }
    }
    setNotice({ tone: 'danger', title: '结算没派出去', text: cause instanceof Error ? cause.message : String(cause) })
  }

  const onSettle = useCallback(async () => {
    if (!shown || submitting) return
    // 身份是 actor 的唯一来源：为空时一个请求都不发。服务端会回 400 actor is required，
    // 而那条报错对用户没有下一步；这里直接指回页头身份入口。
    if (identity.trim() === '') {
      setNotice({
        tone: 'warning',
        title: '先设定身份，再结算',
        text: '结算会记在这个名字下：点页头的身份，填一个名字（1–64 个字符）后再点结算。',
      })
      return
    }
    setSubmitting(true)
    setNotice(null)
    try {
      const result = await api.settleStage({ stage_id: shown.stage_id, actor: identity.trim() })
      setNotice(
        result.reused
          ? { tone: 'info', title: '已有结算任务在跑', text: '结算任务 ' + result.settle_task_id + ' 还在跑：平台会复用同一张，不会重复派。' }
          : { tone: 'info', title: '结算任务已派出', text: '结算任务 ' + result.settle_task_id + ' 已派出：编排 agent 交回后，交接事项与问题清单会出现在这里。' },
      )
      await reload()
      onStagesChanged()
    } catch (cause) {
      settleError(cause)
    } finally {
      setSubmitting(false)
    }
  }, [identity, onStagesChanged, reload, shown, submitting])

  const nextStage = shown ? nextStageOf(stages, shown) : null

  return (
    <>
      <StageDetailPanel
        opened={opened}
        projectId={projectId}
        stage={shown}
        stages={stages}
        totalStages={stageTotal}
        loading={loading && shown === null}
        error={error}
        onRetry={() => {
          setError('')
          void reload()
          onStagesChanged()
        }}
        tasks={tasks}
        tasksLoading={tasksLoading && tasks.length === 0}
        tasksError={tasksError}
        actions={actions}
        settlingSince={settlingTask?.create_time ?? null}
        notice={
          notice ? (
            <Alert tone={notice.tone} title={notice.title}>
              {notice.text}
            </Alert>
          ) : null
        }
        highlightSettle={highlightSettle}
        highlightTaskId={highlightTaskId}
        onClose={onClose}
        onSettle={() => void onSettle()}
        onResettle={() => void onSettle()}
        onAdvance={() => setAdvanceOpen(true)}
        onRollback={() => setRollbackOpen(true)}
        onGoSettle={() => {
          setHighlightSettle(true)
          setTimeout(() => setHighlightSettle(false), 600)
        }}
        onGoTasks={() => {
          const first = openTasks[0]
          if (first) onOpenTask(first.task_id)
        }}
        onOpenTask={onOpenTask}
        onCreateTask={onCreateTask}
      />

      {shown ? (
        <AdvanceConfirm
          opened={advanceOpen}
          stage={shown}
          nextStage={nextStage}
          // 段位与动词只读那一份派生：弹层不自己判「有没有下一段」
          isLast={actions.isLast}
          advanceLabel={actions.advanceLabel}
          openTasks={openTasks}
          identity={identity}
          onClose={() => setAdvanceOpen(false)}
          onEditIdentity={onEditIdentity}
          onGoSettle={() => {
            setAdvanceOpen(false)
            void onSettle()
          }}
          onRefreshStage={() => {
            setAdvanceOpen(false)
            void reload()
            onStagesChanged()
          }}
          onGoTasks={() => {
            setAdvanceOpen(false)
            const first = openTasks[0]
            if (first) onOpenTask(first.task_id)
          }}
          onGateError={() => {
            // 409 之后重拉：open-cards 列的任务号、stale 的刷新都必须来自服务端最新那一份
            void reload()
            onStagesChanged()
          }}
          onAdvanced={(next, createdTaskId) => {
            setAdvanceOpen(false)
            setHighlightTaskId(createdTaskId)
            onStagesChanged()
            if (next) {
              onOpenStage(next.stage_id)
            } else {
              // 末段完成：先给看板一条一次性轻确认（「最后一段已完成」），再关面板。
              // 顺序有意——面板关闭会清掉自己那份视图，提示的归属是看板而不是面板。
              onStageCompleted?.()
              onClose()
            }
          }}
        />
      ) : null}

      <RollbackDialog
        opened={rollbackOpen}
        stages={stages}
        fromStage={shown}
        identity={identity}
        onClose={() => setRollbackOpen(false)}
        onEditIdentity={onEditIdentity}
        onRolledBack={(target, suspended) => {
          setRollbackOpen(false)
          setNotice({
            tone: 'info',
            title: '已回退到「' + target.label + '」',
            text: suspended.length === 0 ? '这个目标没有下游阶段需要让位。' : '下游 ' + suspended.length + ' 个阶段退回待开始，历史任务原样保留。',
          })
          onStagesChanged()
          onOpenStage(target.stage_id)
        }}
      />
    </>
  )
}
