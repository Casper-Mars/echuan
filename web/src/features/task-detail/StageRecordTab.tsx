// features/task-detail/StageRecordTab —— 任务详情的「阶段记录」页签（只读）
//
// 出处：design/stage-ui-195/screens/task-detail.md「结构 4」+ 交互 1.1：
//   身份行（#2 方案 + 状态徽标 + settled_at / settled_by）→ 结算结果（ui/StageSettlement 只读档）
//   → 时间线（ui/StageTimeline）→「决定在阶段上做」的说明 + 打开阶段。
// **纯只读**：没有任何写操作按钮——推进 / 回退 / 结算都是阶段上的决定（方案 §3.4），
// 这里只有一处跳转（打开阶段面板），保证「同一次结算」在面板与本页签读到的是同一份阶段 DTO。
//
// 数据：`GET /v1/stages?project_id=`（一次拿到本项目全部阶段：既取本条，也供问题清单的归属映射），
// 结算任务号读阶段 DTO 的 `last_settle_task_id`（派生字段），结算在跑读 `settling_task_id`。
import { useCallback, useEffect, useMemo, useState } from 'react'
import { api } from '../../api/client'
import type { Stage } from '../../api/types'
import { stageActions, stageTime, stageTitle } from '../../lib/stage'
import { Alert, SkeletonCard, StageSettlement, StageStatusPill, StageTimeline } from '../../ui'

export interface StageRecordTabProps {
  projectId: string
  /** 任务所属阶段业务号（`task.project_stage_id`）；空串 = 这条任务没有阶段（页签不渲染） */
  projectStageId: string
  /** 时间线里的任务 chip 可点进任务详情 */
  onOpenTask: (taskId: string) => void
}

export function StageRecordTab({ projectId, projectStageId, onOpenTask }: StageRecordTabProps) {
  const [stages, setStages] = useState<Stage[]>([])
  // 配置里的阶段总数 M（`GET /v1/stages` 的 `stage_total`）：与阶段列表**成对**喂给 stageActions，
  // 只传其一（或隔一次刷新才传）会让段位判错——列表最大 ordinal 对不上 M 时派生会把末段当中间段。
  const [stageTotal, setStageTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const result = await api.listStages(projectId)
      setStages(result.items ?? [])
      setStageTotal(result.stage_total ?? 0)
      setError('')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause))
    } finally {
      setLoading(false)
    }
  }, [projectId])

  useEffect(() => {
    void load()
  }, [load])

  const stage = useMemo(
    () => stages.find((item) => item.stage_id === projectStageId) ?? null,
    [stages, projectStageId],
  )

  // 只读派生：与阶段面板同源（同一份 stageActions），入参也成对——本项目阶段列表 + 配置总数
  // stage_total。段位算得出来，末段的 advanceLabel 才是「完成」，时间线那条 advance 记录才与面板逐字一致。
  // 本页签仍然只读：这份派生只被时间线与 StageSettlement 的只读档读走，不产生任何写入口。
  const actions = useMemo(
    () =>
      stageActions(stage, {
        openTasks: [],
        settling: Boolean(stage?.settling_task_id) && !stage?.settled_at,
        stages,
        stageTotal,
      }),
    [stage, stages, stageTotal],
  )

  if (loading && stage === null) {
    return (
      <div className="fx-detail__stageRecord" data-ui="stage-record" aria-busy="true">
        <SkeletonCard lines={2} />
        <SkeletonCard lines={4} />
      </div>
    )
  }

  if (error !== '' && stage === null) {
    return (
      <div className="fx-detail__stageRecord" data-ui="stage-record">
        <Alert tone="danger" title="阶段记录加载失败" actionLabel="重试" onAction={() => void load()}>
          {'取不到这条阶段（GET /v1/stages）：任务与附件不受影响，重试一次再看。' + '（' + error + '）'}
        </Alert>
      </div>
    )
  }

  if (stage === null) {
    return (
      <div className="fx-detail__stageRecord" data-ui="stage-record">
        <Alert tone="warning" title="没有读到这条阶段" actionLabel="重试" onAction={() => void load()}>
          这条任务挂的阶段可能刚被别的窗口回退或推进掉了：刷新一次阶段条再看。
        </Alert>
      </div>
    )
  }

  return (
    <div className="fx-detail__stageRecord" data-ui="stage-record">
      {/* 身份行：阶段 + 状态 + 结算时间 / 结算人（design/refs 的三格） */}
      <section className="fx-detail__card fx-detail__stageHead" data-ui="stage-record-head" aria-label="所属阶段">
        <dl className="fx-detail__meta-grid">
          <div className="fx-detail__meta-cell">
            <dt className="fx-detail__meta-label">阶段</dt>
            <dd className="fx-detail__meta-value">
              <span className="fx-detail__stageName">{stageTitle(stage)}</span>
              <StageStatusPill stage={stage} />
            </dd>
          </div>
          <div className="fx-detail__meta-cell">
            <dt className="fx-detail__meta-label">结算时间</dt>
            <dd className="fx-detail__meta-value fx-detail__mono">{stageTime(stage.settled_at)}</dd>
          </div>
          <div className="fx-detail__meta-cell">
            <dt className="fx-detail__meta-label">结算人</dt>
            <dd className="fx-detail__meta-value">{stage.settled_by || '—'}</dd>
          </div>
        </dl>
      </section>

      {error === '' ? null : (
        <Alert tone="warning" title="阶段记录刷新失败" actionLabel="重试" onAction={() => void load()}>
          {'下面显示的是上一次成功取到的阶段数据。' + '（' + error + '）'}
        </Alert>
      )}

      <StageSettlement
        className="fx-detail__stageRecordSettlement"
        stage={stage}
        stages={stages}
        actions={actions}
        onSettle={() => undefined}
        onResettle={() => undefined}
        onOpenTask={onOpenTask}
        readonly
      />

      <section className="fx-detail__section" data-ui="stage-record-timeline">
        <header className="fx-detail__section-head">
          <h3 className="fx-detail__section-title">时间线</h3>
          <span className="fx-detail__section-hint">阶段动作流水</span>
        </header>
        <StageTimeline notes={stage.notes ?? []} onOpenTask={onOpenTask} advanceLabel={actions.advanceLabel} />
      </section>

      {/* 说明句与出口：出口（打开阶段）在底部操作条上，见 TaskDetailRoute 的 footer */}
      <p className="fx-detail__stageNote" data-ui="stage-record-note">
        {'推进 / 回退 / 结算都是「阶段」上的决定，在阶段面板里做。'}
      </p>
    </div>
  )
}
