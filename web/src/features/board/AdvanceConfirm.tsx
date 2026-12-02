// features/board/AdvanceConfirm —— 推进确认弹层（design/stage-ui-195/screens/advance-confirm.md）
//
// 目标：把「按下去会发生什么」说清楚再执行——本阶段完成、下一阶段开始、平台发一张编排任务。
// 六个状态（default / last / settle-required / open-cards / stale / identity-unset）是同一个浮层的
// 内容替换，不是六个弹层：服务端 409 的四个码各自落到它的行内提示，不降级成 toast。
// 身份不在这个弹层里填：页头一次性设定，这里只读显示「以 zhang 身份推进 · 改」（G7 定案）。
//
// 段位（issue #228 / PRD §4.2）：本组件**不自己判末段**——不看 nextStage 是否为 null，也不再
// 「有没有下一段」反推动词。段位与动词由 lib/stage.ts 的 stageActions 派生，经 StageDetailSheet
// 以 isLast / advanceLabel 两个 prop 传进来；凡指向这一次决定的动词（标题、主按钮、身份行、
// identity-unset 正文、settle_required / open_cards 两条 409 文案、非 2xx 的「…失败」标题）
// 一律读 advanceLabel，末段与唯一段是「完成」，中间段与首段逐字不变。
import { useEffect, useState } from 'react'
import { ApiError, api } from '../../api/client'
import type { Stage, Task } from '../../api/types'
import { stageTime, stageTitle, type StageAdvanceLabel } from '../../lib/stage'
import { Alert, Button, Chip, ConfirmModal, IdentityBadge } from '../../ui'

/** 服务端 409 的落点：四个码各有各的正文与主按钮 */
type GateError = '' | 'settle_required' | 'stage_has_open_cards' | 'stage_not_open' | 'other'

export interface AdvanceConfirmProps {
  opened: boolean
  stage: Stage
  /** 下一段（末段为 null：标题与正文不再据此判段位，只说「推进到哪」） */
  nextStage: Stage | null
  /** 是末段（含唯一段）：标题「完成最后一个阶段？」+ 正文沿用末段那句（来源 actions.isLast） */
  isLast: boolean
  /** 这次决定的动词：末段「完成」，其余「推进」（来源 actions.advanceLabel，唯一真源） */
  advanceLabel: StageAdvanceLabel
  /** 本阶段未完成的业务任务（open-cards 态列任务号，与 §7.8 同口径） */
  openTasks: Task[]
  /** 页头身份：空串 = 未设定 → identity-unset 态 */
  identity: string
  onClose: () => void
  onEditIdentity: () => void
  /** 去结算：关闭浮层并触发结算 */
  onGoSettle: () => void
  /** 刷新阶段：重新拉阶段数据（并发被抢后） */
  onRefreshStage: () => void
  /** 去处理未完成任务：关浮层并打开第一条任务 */
  onGoTasks: () => void
  /** 推进成功（页面据此刷新阶段条 / 切到下一段） */
  onAdvanced: (next: Stage | null, createdTaskId: string) => void
  /**
   * 撞上闸门 409 时回调：父层这时**重拉阶段与本阶段任务**。
   *
   * 为什么需要：open-cards 态要列的是「服务端认为还没完成的任务」，而浮层手里的 openTasks
   * 是打开时那一份；不重拉就可能出现「说还有 2 个、一个任务号都列不出来」。
   */
  onGateError?: (code: string) => void
}

export function AdvanceConfirm({
  opened,
  stage,
  nextStage,
  isLast,
  advanceLabel,
  openTasks,
  identity,
  onClose,
  onEditIdentity,
  onGoSettle,
  onRefreshStage,
  onGoTasks,
  onAdvanced,
  onGateError,
}: AdvanceConfirmProps) {
  const [submitting, setSubmitting] = useState(false)
  const [gate, setGate] = useState<GateError>('')
  const [detail, setDetail] = useState('')

  // 每次打开都回到干净态：上一次的 409 不该留在下一次打开的浮层里
  useEffect(() => {
    if (!opened) return
    setSubmitting(false)
    setGate('')
    setDetail('')
  }, [opened, stage.stage_id])

  const unset = identity.trim() === ''
  const nextTitle = nextStage ? stageTitle(nextStage) : ''
  const title = isLast ? '完成最后一个阶段？' : '推进到「' + nextTitle + '」？'

  const precheck = (
    <ul className="bp-precheck">
      <li>{'已结算' + (stage.settled_at ? '（' + stageTime(stage.settled_at) + '）' : '')}</li>
      <li>业务任务全部完成</li>
    </ul>
  )

  const submit = async () => {
    if (unset || submitting) return
    setSubmitting(true)
    setGate('')
    setDetail('')
    try {
      const result = await api.advanceStage({ stage_id: stage.stage_id, actor: identity.trim() })
      setSubmitting(false)
      onAdvanced(result.next_stage, result.created_task_id)
    } catch (cause) {
      setSubmitting(false)
      if (cause instanceof ApiError && cause.status === 409) {
        onGateError?.(cause.code)
        if (cause.code === 'settle_required') setGate('settle_required')
        else if (cause.code === 'stage_has_open_cards') setGate('stage_has_open_cards')
        else if (cause.code === 'stage_not_open') setGate('stage_not_open')
        else {
          setGate('other')
          setDetail(cause.message)
        }
        return
      }
      setGate('other')
      setDetail(cause instanceof Error ? cause.message : String(cause))
    }
  }

  const body = (() => {
    if (gate === 'settle_required') {
      return (
        <Alert tone="warning" title="这条阶段还没有结算结果（409 settle_required）">
          {'先结算再' + advanceLabel + '。' + advanceLabel + '不再带结算参数：结算结果必须在阶段上，界面不给绕行。'}
        </Alert>
      )
    }
    if (gate === 'stage_has_open_cards') {
      return (
        <div className="bp-advance__gate">
          <Alert tone="danger" title={'还有 ' + openTasks.length + ' 个未完成业务任务（409 stage_has_open_cards）'}>
            {'先处理完再' + advanceLabel + '。平台任务（编排 / 结算）不算在内。'}
          </Alert>
          <div className="bp-advance__ids">
            {openTasks.map((task) => (
              <Chip key={task.task_id} title={task.title} onClick={onGoTasks}>
                {task.task_id}
              </Chip>
            ))}
          </div>
        </div>
      )
    }
    if (gate === 'stage_not_open') {
      return (
        <Alert tone="warning" title="这个阶段已经不在进行中了（409 stage_not_open）">
          可能在另一个窗口被推进或回退过。刷新阶段后按最新状态再决定。
        </Alert>
      )
    }
    if (gate === 'other') {
      return (
        <Alert tone="danger" title={advanceLabel + '失败'}>
          {detail}
        </Alert>
      )
    }
    if (unset) {
      return (
        <div className="bp-advance__gate">
          <Alert tone="warning" title="还没有设定你是谁">
            {advanceLabel + '会把决定写进阶段流水（决定人自述字段）。先在页头设定身份，再' + advanceLabel + '。'}
          </Alert>
          {precheck}
        </div>
      )
    }
    return (
      <div className="bp-advance__gate">
        <Alert tone="info" title={isLast ? '这是最后一个阶段' : '下一段会自动开始'}>
          {isLast
            ? '完成后项目里没有进行中的阶段：新建任务前先关闭项目，或回退到某一段继续。关闭项目不会改阶段状态，重开时原样恢复。'
            : stageTitle(stage) +
              ' 将标为已完成。' +
              nextTitle +
              ' 变成进行中，平台给它建一张编排任务，编排 agent 会按白名单安排这一段的活。这一段的交接事项与问题清单会传给下一段，不用再抄一遍。'}
        </Alert>
        {precheck}
      </div>
    )
  })()

  const primary = (() => {
    if (gate === 'settle_required') {
      return { label: '去结算', variant: 'primary' as const, onClick: onGoSettle }
    }
    if (gate === 'stage_has_open_cards') {
      return { label: '去处理任务', variant: 'default' as const, onClick: onGoTasks }
    }
    if (gate === 'stage_not_open') {
      return { label: '刷新阶段', variant: 'primary' as const, onClick: onRefreshStage }
    }
    if (gate === 'other') {
      return { label: '重试', variant: 'primary' as const, onClick: submit }
    }
    if (unset) {
      return { label: '去设定身份', variant: 'primary' as const, onClick: onEditIdentity }
    }
    return { label: advanceLabel, variant: 'primary' as const, onClick: submit }
  })()

  return (
    <ConfirmModal
      className="bp-sheet-modal"
      opened={opened}
      title={title}
      size="sm"
      onConfirm={submit}
      onCancel={onClose}
      footer={
        <div className="ui-confirm-modal__actions">
          <Button variant="default" size="md" onClick={onClose} disabled={submitting}>
            取消
          </Button>
          <Button
            variant={primary.variant}
            size="md"
            loading={submitting}
            // 只有「提交中」禁用它：其余状态下这颗键就是出口（去结算 / 去处理任务 / 刷新阶段 /
            // 重试 / 去设定身份），禁用等于把态做成死路（收口返工 R1）。
            disabled={submitting}
            onClick={primary.onClick}
          >
            {primary.label}
          </Button>
        </div>
      }
    >
      <div className="bp-advance">
        {body}
        <IdentityBadge identity={identity} variant="line" verb={advanceLabel} onEdit={onEditIdentity} />
      </div>
    </ConfirmModal>
  )
}
