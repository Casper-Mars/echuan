// lib/flow —— 流程快照（任务类型目录 + 阶段序列）：显示名、白名单与「新建任务能选什么」
//
// 背景（tech design flow-stage-refactor-195 §6.2 / §7.2）：配置 v3 把两件事拆开——
//   * `kinds[]`   业务任务类型目录（+ 两个平台内置类型 `platform: true`）；
//   * `stages[]`  阶段序列，每个阶段带一份 `kinds` 白名单。
// 前端因此不再持有 `requirement|design|breakdown|dev` 的写死联合与中文映射：
//   * **徽标/详情显示名** = 任务 DTO 的 `kind_label`（后端按配置的 label，未配置则回退 name），
//     所以「只配 name 不配 label」的类型显示 name 原值，不会空白；
//   * **类型清单** = `kinds[]`（value=name，显示=label），加类型只需改配置 + 重启后端；
//   * **能建什么** = 当前 open 阶段的 `kinds` 白名单 ∩ `kinds[]` 的业务类型：
//     平台类型不在任何阶段的白名单里，所以不需要在界面上写「编排/结算不可选」的解释。
//   * 兜底 = 本地 4 个默认 name→中文映射：只在 `/v1/flow` 不可达、或旧后端窗口缺 `kind_label`
//     时用；默认流程的 name 恒为这 4 个，所以正常部署命中不到它。
import { useCallback, useEffect, useState } from 'react'
import { api } from '../api/client'
import type { Flow, FlowKind, FlowStage, Task } from '../api/types'

/**
 * 默认流程的 4 个业务类型 name → 中文显示名（§5「GET /v1/flow 失败 → 回退本地 4 个映射」）。
 *
 * 这是**兜底**不是真相：配置里改过的 label、新增的类型都以接口值为准。
 */
export const FALLBACK_KIND_LABEL: Record<string, string> = {
  requirement: '需求',
  design: '方案',
  breakdown: '拆解',
  dev: '开发',
}

/**
 * 任务徽标的显示文案：`kind_label` 优先（后端保证非空 = label 或 name），
 * 缺失/空白时回退默认 4 个映射，再退化到 name 原值——任何一档都不返回空串。
 */
export function kindLabelOf(task: Pick<Task, 'kind'> & Partial<Pick<Task, 'kind_label'>>): string {
  const given = (task.kind_label ?? '').trim()
  if (given !== '') return given
  return FALLBACK_KIND_LABEL[task.kind] ?? task.kind
}

/** 阶段（或任务类型）的显示名：label 优先（后端已保证「未配置 = name」，这里再兜一次空白） */
export function stageLabel(stage: Pick<FlowStage, 'label' | 'name'>): string {
  const given = (stage.label ?? '').trim()
  return given !== '' ? given : stage.name
}

/** 业务类型（`platform: false`）：下拉、筛选项、白名单交叉都只在业务类型里选 */
export function businessKinds(kinds: readonly FlowKind[] | undefined): FlowKind[] {
  return (kinds ?? []).filter((kind) => !kind.platform)
}

/**
 * 某阶段的白名单（`stages[].kinds`）交叉出的可选业务类型。
 *
 * 顺序按 `kinds[]` 的配置序，不按白名单书写序：类型目录是全局顺序，阶段只是挑子集；
 * 阶段为空 / 白名单缺失时返回空数组（界面据此走「这一段没有可建的任务类型」的空态，
 * 而不是把所有类型都放出来——放出来必然撞 409 `kind_not_in_stage`）。
 */
export function stageKindsOf(
  stage: Pick<FlowStage, 'kinds'> | null | undefined,
  kinds: readonly FlowKind[] | undefined,
): FlowKind[] {
  const allowed = new Set(stage?.kinds ?? [])
  if (allowed.size === 0) return []
  return businessKinds(kinds).filter((kind) => allowed.has(kind.name))
}

/** `useFlow` 的返回值；`loading: false` 且 `error` 非空 = `GET /v1/flow` 不可达 */
export interface FlowState {
  /** 业务任务类型目录（已过滤平台类型）：筛选与「新建任务」下拉的数据源 */
  kinds: FlowKind[]
  /** 阶段定义序列（含每个阶段的 kinds 白名单） */
  stages: FlowStage[]
  loading: boolean
  /** 非空 = `GET /v1/flow` 失败；界面据此禁用「创建」并提示「无法获取类型清单」 */
  error: string
  reload: () => void
}

// 一次成功的结果在页面间共享：流程只在后端重启时才变，进/出看板不必重拉。
// 失败**不缓存**：下次挂载（或用户点「重试」）会重新请求。
let cached: Flow | null = null
let inflight: Promise<Flow> | null = null

function loadFlow(): Promise<Flow> {
  if (cached !== null) return Promise.resolve(cached)
  if (inflight === null) {
    inflight = api.getFlow().then(
      (flow) => {
        cached = flow
        inflight = null
        return flow
      },
      (error: unknown) => {
        inflight = null
        throw error
      },
    )
  }
  return inflight
}

/** 清掉缓存并重拉（`重新读取类型`：配置在别人那儿刚改过） */
function clearFlowCache() {
  cached = null
  inflight = null
}

export function useFlow(): FlowState {
  const [kinds, setKinds] = useState<FlowKind[]>(() => businessKinds(cached?.kinds))
  const [stages, setStages] = useState<FlowStage[]>(() => cached?.stages ?? [])
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(cached === null)
  const [nonce, setNonce] = useState(0)

  useEffect(() => {
    let alive = true
    setLoading(true)
    loadFlow().then(
      (flow) => {
        if (!alive) return
        setKinds(businessKinds(flow.kinds))
        setStages(flow.stages ?? [])
        setError('')
        setLoading(false)
      },
      (cause: unknown) => {
        if (!alive) return
        setKinds([])
        setStages([])
        setError(cause instanceof Error ? cause.message : String(cause))
        setLoading(false)
      },
    )
    return () => {
      alive = false
    }
  }, [nonce])

  const reload = useCallback(() => {
    clearFlowCache()
    setNonce((value) => value + 1)
  }, [])

  return { kinds, stages, loading, error, reload }
}
