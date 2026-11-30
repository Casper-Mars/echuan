// features/board/CreateTaskSheet —— 「新建任务」弹层（类型白名单，design/stage-ui-195/screens/create-task.md）
//
// 四条口径（规格 §「关键规则」+ 状态矩阵四态）：
//   1. **类型下拉 = 当前 open 阶段的白名单**（`stages[].kinds` ∩ `flow.kinds[]` 的业务类型）：
//      平台类型（编排 / 结算）不在任何阶段的白名单里，天然不会被列出来，界面也不写「不可选」的解释；
//   2. **没有 open 阶段就不给表单**：换成空态「没有进行中的阶段」+ 关闭项目出口——不是「允许提交再报错」；
//   3. **白名单读取中**（`GET /v1/flow` 或 `GET /v1/stages` 未回来）：下拉禁用 + 「正在读取这一段的类型白名单」，
//      「创建」同时禁用；标题 / 优先级 / 说明照常可填；
//   4. **409 `kind_not_in_stage`** 落到行内错误条（列出可用类型 + 重新读取类型），表单内容保留；
//      409 `no_open_stage`（并发被抢）直接把弹层切成 `no-open-stage` 态，不是 toast。
//
// 归属阶段是**显示**不是选择项（方案 §7.2：由后端按当前 open 阶段落），所以这里是一个只读字段。
// 分层：只用 ui/ 组件与 api/client；不直接 import Mantine（design/components.md 红线，验收靠 grep）。
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { api, ApiError } from '../../api/client'
import type { FlowKind, FlowStage, Stage } from '../../api/types'
import { stageKindsOf } from '../../lib/flow'
import { stageTitle } from '../../lib/stage'
import { Alert, Button, ContentModal, EmptyState, SelectField, TextArea, TextField } from '../../ui'
import type { SelectOption } from '../../ui'

/** 行内错误条：只承载「这一屏要停在那里给人看」的失败，不降级成 toast */
interface FormError {
  title: string
  text: ReactNode
  /** `reload` = 给出「重新读取类型」（配置在别人那儿刚改过） */
  action?: 'reload'
}

export interface CreateTaskSheetProps {
  opened: boolean
  projectId: string
  /** 弹层里显示「归属：…」的那一条进行中阶段；null = 没有进行中的阶段（no-open-stage 态） */
  openStage: Stage | null
  /** 阶段序列（后端阶段行）：找 open 阶段的 kinds 白名单 + 显示阶段名 */
  stages: Stage[]
  /** 阶段数据还在读（白名单未知） */
  stagesLoading: boolean
  /** 阶段数据读失败：白名单不可信，禁用「创建」并给重试 */
  stagesError: string
  /** 业务类型目录（`GET /v1/flow` 的 kinds[]，已过滤平台类型） */
  kinds: FlowKind[]
  /** 阶段定义序列（`GET /v1/flow` 的 stages[]，含白名单） */
  flowStages: FlowStage[]
  flowLoading: boolean
  flowError: string
  /** 重新读取类型清单（flow）与阶段（白名单） */
  onReload: () => void
  onClose: () => void
  /** 创建成功：调用方负责 refresh('write') 与关闭 */
  onCreated: () => void
  /** no-open-stage 态的出口：关闭项目（沿用既有 F5 二次确认） */
  onCloseProject: () => void
}

/** 默认优先级：与看板既有默认一致（P50），用户可改 */
const DEFAULT_PRIORITY = 50

export function CreateTaskSheet({
  opened,
  projectId,
  openStage,
  stages,
  stagesLoading,
  stagesError,
  kinds,
  flowStages,
  flowLoading,
  flowError,
  onReload,
  onClose,
  onCreated,
  onCloseProject,
}: CreateTaskSheetProps) {
  const [kind, setKind] = useState('')
  const [title, setTitle] = useState('')
  const [priority, setPriority] = useState(String(DEFAULT_PRIORITY))
  const [description, setDescription] = useState('')
  const [error, setError] = useState<FormError | null>(null)
  const [busy, setBusy] = useState(false)
  /** 409 `no_open_stage`：并发被抢（别的窗口刚好推进/关闭项目）→ 弹层就地切成空态 */
  const [noOpenStageRaced, setNoOpenStageRaced] = useState(false)
  // 同一 JS tick 内连点两次时 busy 还没落地（React 批处理），只有 ref 是同步可读的
  const submittingRef = useRef(false)

  // 当前 open 阶段对应到流程配置里的阶段定义（白名单在配置侧）：key 是唯一对齐口径
  const flowStage = openStage === null ? null : (flowStages.find((item) => item.name === openStage.key) ?? null)
  const allowed = stageKindsOf(flowStage, kinds)
  const options: SelectOption[] = allowed.map((item) => ({ value: item.name, label: item.label }))
  const allowedLabel = allowed.map((item) => item.label).join(' / ')
  const whitelistLoading = flowLoading || stagesLoading
  const whitelistKnown = !whitelistLoading && flowError === '' && stagesError === ''
  const noOpenStage = noOpenStageRaced || (stages.length > 0 && openStage === null && !stagesLoading)

  // 每次重新打开都是干净表单：残留的标题 / 错误不影响下一次创建（列表与阶段保持实时）
  useEffect(() => {
    if (!opened) return
    setTitle('')
    setDescription('')
    setPriority(String(DEFAULT_PRIORITY))
    setError(null)
    setBusy(false)
    setNoOpenStageRaced(false)
    submittingRef.current = false
  }, [opened])

  // 默认类型跟随白名单：当前选择不在白名单里（刚切换阶段 / 配置改过）就落到第一项
  useEffect(() => {
    if (!opened) return
    setKind((prev) => (options.some((option) => option.value === prev) ? prev : (options[0]?.value ?? '')))
    // options 每次渲染都是新数组，用拼串做依赖避免无谓重建
  }, [opened, allowed.map((item) => item.name).join('\u0000')]) // eslint-disable-line react-hooks/exhaustive-deps

  const submit = async () => {
    if (submittingRef.current || title.trim() === '' || kind === '' || noOpenStage) return
    submittingRef.current = true
    setBusy(true)
    setError(null)
    try {
      await api.createTask({
        project_id: projectId,
        kind,
        title: title.trim(),
        description_md: description,
        priority: Number.parseInt(priority, 10) || DEFAULT_PRIORITY,
      })
      onCreated()
    } catch (cause) {
      setError(toFormError(cause))
      if (cause instanceof ApiError && cause.code === 'no_open_stage') setNoOpenStageRaced(true)
    } finally {
      submittingRef.current = false
      setBusy(false)
    }
  }

  /**
   * 失败按**码**落文案（`api/client` 已从 body 取 code），不解析服务端中文 message：
   * 后端改文案不会让这几条退化成「创建失败」。
   */
  function toFormError(cause: unknown): FormError {
    const code = cause instanceof ApiError ? cause.code : ''
    const detail = cause instanceof Error ? cause.message : String(cause)
    if (code === 'kind_not_in_stage') {
      const kindText = kinds.find((item) => item.name === kind)?.label ?? kind
      const stageText = openStage ? openStage.label : '当前阶段'
      // 本机这份白名单里还有这个类型（配置在别处刚改过）：不列「可选」，否则会写出
      // 「「方案」不在白名单里，可选：方案 / 拆解」这种自相矛盾的句子；直接请人重新读取。
      const stale = allowed.some((item) => item.name === kind)
      return {
        title: '这个类型不在当前阶段的白名单里',
        text: stale
          ? '「' + kindText + '」不在进行中的阶段「' + stageText + '」的白名单里：配置在别处刚改过，重新读取类型后再选。（409 kind_not_in_stage）'
          : '「' + kindText + '」不在进行中的阶段「' + stageText + '」的白名单里，可选：' + (allowedLabel || '无') + '。（409 kind_not_in_stage）',
        action: 'reload',
      }
    }
    if (code === 'platform_kind') {
      return {
        title: '平台任务不能手工创建',
        text: '编排 / 结算任务只能由平台创建：换一个业务类型再提交。（400 platform_kind）',
      }
    }
    if (code === 'no_open_stage') {
      return {
        title: '没有进行中的阶段',
        text: '别的窗口刚推进或关闭了这个项目：新建任务必须挂在一个进行中的阶段上。（409 no_open_stage）',
      }
    }
    return {
      title: '创建失败',
      text: '任务没有提交成功，上一步填写的内容还在，可以直接重试。' + (detail === '' ? '' : '（' + detail + '）'),
    }
  }

  const formReady = whitelistKnown && !noOpenStage && options.length > 0
  const canSubmit = formReady && title.trim() !== '' && kind !== '' && !busy

  const titleNode = (
    <span className="bp-create__head">
      <span className="bp-create__title">新建任务</span>
      <span className="bp-create__belong" data-ui="create-task-belong">
        {/* 没有进行中的阶段（含「并发被抢」切进来的那一瞬）时不许再写旧阶段名：
            同一屏里「归属：#2 方案」与「没有进行中的阶段」会自相矛盾（design ref 该态是「归属：没有进行中的阶段」）。 */}
        {'归属：' + (noOpenStage || openStage === null ? '没有进行中的阶段' : stageTitle(openStage) + '（进行中）')}
      </span>
    </span>
  )

  const footer = (
    <div className="bp-sheet-actions">
      <Button variant="default" size="md" disabled={busy} onClick={onClose}>
        取消
      </Button>
      <Button size="md" loading={busy} disabled={!canSubmit} onClick={submit}>
        创建
      </Button>
    </div>
  )

  return (
    <ContentModal
      opened={opened}
      size="form"
      title={titleNode}
      onClose={busy ? () => undefined : onClose}
      closeLabel="关闭新建任务"
      footer={footer}
    >
      {noOpenStage ? (
        <EmptyState
          className="bp-create__empty"
          title="没有进行中的阶段"
          description="新建任务必须挂在一个进行中的阶段上。项目已经走完全部阶段：关闭项目，或回退到某一段再继续。"
          actionLabel="关闭项目"
          onAction={onCloseProject}
        />
      ) : (
        <div className="bp-form">
          {error === null ? null : (
            <Alert
              tone="danger"
              title={error.title}
              actionLabel={error.action === 'reload' ? '重新读取类型' : undefined}
              onAction={error.action === 'reload' ? onReload : undefined}
              actionLoading={error.action === 'reload' ? whitelistLoading : undefined}
            >
              {error.text}
            </Alert>
          )}
          {flowError !== '' || stagesError !== '' ? (
            <Alert tone="warning" title="类型白名单没读到" actionLabel="重试" onAction={onReload} actionLoading={whitelistLoading}>
              {'类型来自流程配置与当前阶段（GET /v1/flow + GET /v1/stages），当前取不到，暂时不能新建任务；已有任务不受影响。'}
            </Alert>
          ) : null}
          {whitelistLoading ? (
            <p className="bp-create__hint" data-ui="create-task-whitelist-loading">
              {(openStage ? stageTitle(openStage) + ' · ' : '') + '白名单读取中'}
            </p>
          ) : null}
          <SelectField
            id="bp-create-kind"
            label="任务类型"
            data={options}
            value={kind === '' ? null : kind}
            disabled={!formReady}
            placeholder={whitelistLoading ? '正在读取这一段的类型白名单' : '这一段没有可建的任务类型'}
            description={
              openStage === null || whitelistLoading
                ? undefined
                : '只列当前进行中阶段「' + openStage.label + '」白名单里的任务类型：' + (allowedLabel || '无（检查 flow 配置）') + '。'
            }
            onChange={(value) => setKind(value ?? '')}
          />
          <TextField
            id="bp-create-title"
            label="标题"
            required
            autoFocus
            value={title}
            onChange={setTitle}
            placeholder="一句话说明要做什么"
          />
          <div className="bp-create__row">
            <TextField id="bp-create-priority" label="优先级" value={priority} onChange={setPriority} mono />
            <TextField
              id="bp-create-stage"
              label="归属阶段"
              value={openStage ? stageTitle(openStage) + '（进行中）' : '—'}
              onChange={() => undefined}
              disabled
            />
          </div>
          <TextArea
            id="bp-create-description"
            label="任务说明（markdown，可选）"
            minRows={5}
            value={description}
            onChange={setDescription}
          />
        </div>
      )}
    </ContentModal>
  )
}
