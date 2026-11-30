// features/board/RollbackDialog —— 回退弹层（design/stage-ui-195/screens/rollback-dialog.md）
//
// 四段：标题 → 目标选择（只列 done 阶段，单选列表不是下拉）→ 理由 → 影响提示 + 身份只读行。
// 四个状态：default / empty（没有 done 阶段）/ submitting（防重复）/ error（409 stage_not_done）。
// 身份取自页头（actor = 页头身份），弹层里不出现身份输入框（G7 定案）。
// 理由：卡片 AC 要求**必填**（方案 §7.6 只说 reason 可选，接口字段是 reason?）；
// 因此这里按卡片口径要求非空，后端仍接受空串——不满足时按钮禁用并给原因。
import { useEffect, useMemo, useState } from 'react'
import { ApiError, api } from '../../api/client'
import type { Stage } from '../../api/types'
import { rollbackTargetsOf, stageTitle } from '../../lib/stage'
import { Alert, Button, ConfirmModal, IdentityBadge, StageTargetList, TextArea } from '../../ui'

export interface RollbackDialogProps {
  opened: boolean
  /** 项目全部阶段（目标从这里筛 done；影响提示要用下游的 ordinal） */
  stages: Stage[]
  /** 发起回退的阶段（只用于标题里的上下文，回退的目标不一定是它） */
  fromStage: Stage | null
  identity: string
  onClose: () => void
  onEditIdentity: () => void
  /** 回退成功：页面刷新阶段条并打开目标阶段面板 */
  onRolledBack: (target: Stage, suspended: Stage[]) => void
}

export function RollbackDialog({ opened, stages, fromStage, identity, onClose, onEditIdentity, onRolledBack }: RollbackDialogProps) {
  const targets = useMemo(() => rollbackTargetsOf(stages), [stages])
  const [targetId, setTargetId] = useState<string | null>(null)
  const [reason, setReason] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')
  const [staleIds, setStaleIds] = useState<string[]>([])

  useEffect(() => {
    if (!opened) return
    // 预选第一条已完成阶段：设计 ref 的 default 态就是这样（配合必填理由，误提交不会一路点到底）
    setTargetId(rollbackTargetsOf(stages)[0]?.stage_id ?? null)
    setReason('')
    setSubmitting(false)
    setError('')
    setStaleIds([])
  }, [opened])

  const target = targets.find((stage) => stage.stage_id === targetId) ?? null
  const unset = identity.trim() === ''
  const reasons: string[] = []
  if (unset) reasons.push('先在页头设定身份')
  if (!target) reasons.push('先选一个阶段')
  if (reason.trim() === '') reasons.push('先写回退理由')
  const blocked = reasons.length > 0

  // 影响提示：目标重新开始 + 下游退回待开始；下游有未完成任务时给数字（口径同 §7.6）
  const downstream = useMemo(() => {
    if (!target) return [] as Stage[]
    return stages.filter((stage) => stage.ordinal > target.ordinal && stage.status !== 'pending')
  }, [stages, target])
  const downstreamTasks = downstream.reduce((sum, stage) => sum + stage.open_tasks, 0)
  const ownedIssues = (target?.issues ?? []).filter((issue) => {
    const ref = (issue.stage ?? '').trim()
    if (!target) return false
    return ref === target.key || ref === target.label || ref === String(target.ordinal)
  }).length

  const submit = async () => {
    if (blocked || submitting || !target) return
    setSubmitting(true)
    setError('')
    try {
      const result = await api.rollbackStage({
        target_stage_id: target.stage_id,
        actor: identity.trim(),
        reason: reason.trim(),
      })
      setSubmitting(false)
      onRolledBack(result.stage, result.suspended)
    } catch (cause) {
      setSubmitting(false)
      const conflict = cause instanceof ApiError && (cause.status === 409 || cause.status === 404)
      if (conflict) {
        setError(
          cause.code === 'stage_not_done'
            ? '目标阶段已经不是已完成了，可能刚被回退（409 stage_not_done）。刷新可回退阶段后再选一次。'
            : '目标阶段不可用了（' + (cause.code || String(cause.status)) + '）。刷新可回退阶段后再选一次。',
        )
        setStaleIds(targetId ? [targetId] : [])
        setTargetId(null)
        return
      }
      setError(cause instanceof Error ? cause.message : String(cause))
    }
  }

  const impact = (() => {
    if (targets.length === 0) {
      return (
        <Alert tone="warning" title="暂无可回退目标">
          回退只能退到「已完成」的阶段。这个项目还没有完成的阶段：先把进行中的这一段推进，或者等它完成。
        </Alert>
      )
    }
    if (!target) {
      return (
        <Alert tone="info" title="请选择要重新开始的阶段">
          目标阶段会重新变成进行中，它的下游一律退回待开始；已有任务保留原样，但暂停派单。
        </Alert>
      )
    }
    const suspendedText =
      downstream.length === 0
        ? '它没有下游阶段需要让位。'
        : '下游 ' + downstream.map((stage) => stageTitle(stage)).join('、') + ' 退回待开始。'
    const taskText =
      downstreamTasks > 0
        ? '这些阶段里现有 ' + downstreamTasks + ' 个未完成任务会保留原样，但暂停派单，等这一段重新开始后自动可领。'
        : ''
    const issueText = ownedIssues > 0 ? '结算里归属「' + target.label + '」的 ' + ownedIssues + ' 条问题会带进编排任务正文。' : ''
    return (
      <Alert tone="warning" title={'影响：' + stageTitle(target) + ' 将重新开始'}>
        {stageTitle(target) + ' 将重新开始（进行中）；' + suspendedText + taskText + issueText}
      </Alert>
    )
  })()

  return (
    <ConfirmModal
      className="bp-sheet-modal"
      opened={opened}
      title="回退到哪个阶段？"
      size="md"
      onConfirm={submit}
      onCancel={onClose}
      footer={
        <div className="ui-confirm-modal__actions">
          <Button variant="ghost" size="md" onClick={onClose} disabled={submitting}>
            取消
          </Button>
          <Button
            variant="danger"
            size="md"
            loading={submitting}
            disabled={submitting || blocked}
            title={blocked ? reasons.join(' · ') : undefined}
            onClick={submit}
          >
            {submitting ? '回退中…' : '回退'}
          </Button>
        </div>
      }
    >
      <div className="bp-rollback">
        {error ? (
          <Alert tone="danger" title="回退失败" actionLabel="刷新可回退阶段" onAction={() => setError('')}>
            {error}
          </Alert>
        ) : null}
        <div className="bp-rollback__field">
          <p className="bp-rollback__label">选目标阶段</p>
          <StageTargetList
            targets={targets}
            value={targetId}
            onChange={setTargetId}
            disabled={submitting}
            staleIds={staleIds}
          />
          <p className="bp-rollback__hint">只列已完成的阶段。目标阶段会重新变成进行中，它的下游一律退回待开始。</p>
        </div>
        <TextArea
          id="bp-rollback-reason"
          label="回退理由"
          value={reason}
          onChange={setReason}
          placeholder="例如：并发口径不一致，需要回到方案段重新定"
          description="理由必填：它会写进这张回退编排任务的正文，编排 agent 据此重新安排这一段。"
          disabled={submitting || targets.length === 0}
          minRows={2}
          maxRows={4}
          autoSize
        />
        <IdentityBadge identity={identity} variant="line" verb="回退" onEdit={onEditIdentity} />
        {impact}
        {fromStage ? (
          <p className="bp-rollback__hint">{'从「' + stageTitle(fromStage) + '」发起：回退不需要先结算，已有任务不会丢。'}</p>
        ) : null}
      </div>
    </ConfirmModal>
  )
}
