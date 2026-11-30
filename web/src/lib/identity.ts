// lib/identity —— 页头自述身份（方案 §6.5 / 设计卡 G7 定案）
//
// 口径：
//   * 身份是**人填的自述名**，不是鉴权：它只写进阶段流水（`notes[].by`）与推进/回退的
//     `actor` 字段；服务端只校验「非空、≤64 字符、不以 agent: 开头」，不认人。
//   * 一次性在页头设定（localStorage 记忆），弹层里**只读**显示「以 X 身份推进 · 改」——
//     每次动作用一个必填框去问，会把「一键推进」变成一件事。
//   * 为空时所有阶段动作禁用并给原因（`lib/stage.ts` 的 `stageActions`），因此这里同时
//     提供校验函数给身份入口用：校验不通过不允许保存，入口标红一行说明。
import { useSyncExternalStore } from 'react'

/** localStorage 键：换机器/清缓存后回到未设定态，界面上所有阶段动作随之禁用（不静默用旧名） */
export const IDENTITY_KEY = 'echuan.identity'

/** 长度上限，与后端 validateActor 同一口径（§6.5） */
export const IDENTITY_MAX = 64

/** 平台身份的保留前缀：人是自述名，不能假装成 agent（否则审计里分不清谁做的决定） */
const RESERVED_PREFIX = 'agent:'

export type IdentityCheck = { ok: true; value: string } | { ok: false; reason: string }

/**
 * 校验并归一（trim）一个身份值。
 *
 * 空串 / 全空白 → 「还没有填写」；超长 / 保留前缀各给一句原因——三句话都直接显示在
 * 身份入口下方，所以这里返回的是**给人看的中文**，不是错误码。
 */
export function checkIdentity(raw: string): IdentityCheck {
  const value = raw.trim()
  if (value === '') return { ok: false, reason: `身份不能为空（1–${IDENTITY_MAX} 个字符）` }
  if ([...value].length > IDENTITY_MAX) return { ok: false, reason: `身份最多 ${IDENTITY_MAX} 个字符，现在 ${[...value].length} 个` }
  if (value.toLowerCase().startsWith(RESERVED_PREFIX)) {
    return { ok: false, reason: `身份不能以 ${RESERVED_PREFIX} 开头：那是平台 agent 的保留前缀` }
  }
  return { ok: true, value }
}

// —— 极简外部 store：页头、阶段面板、两个弹层读同一份身份，改一处处处同步 ——————
const listeners = new Set<() => void>()
let cached: string | null = null

function read(): string {
  if (typeof window === 'undefined') return ''
  try {
    const raw = window.localStorage.getItem(IDENTITY_KEY)
    if (raw === null) return ''
    const checked = checkIdentity(raw)
    // 存进去的值被外部改坏（手改 localStorage / 旧版本残留）时按未设定处理，
    // 而不是把非法值当成 actor 发出去。
    return checked.ok ? checked.value : ''
  } catch {
    // 隐私模式下 localStorage 会抛：身份退化成「本次会话未设定」，动作禁用但不崩页面
    return ''
  }
}

/** 当前身份（未设定 = 空串）。页面与组件用 `useIdentity` / `subscribeIdentity`，不要直接读。 */
export function currentIdentity(): string {
  if (cached === null) cached = read()
  return cached
}

export function subscribeIdentity(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

function emit() {
  for (const listener of listeners) listener()
}

/**
 * 保存身份；传空串 = 清除（回到未设定态）。
 *
 * 只接受通过校验的值：调用方先 `checkIdentity` 把原因显示出来，这里再兜一次，
 * 避免非法值绕过入口写进 localStorage（那就成了「界面禁用但请求里带着脏 actor」）。
 */
export function saveIdentity(raw: string): IdentityCheck {
  const value = raw.trim()
  if (value === '') {
    try {
      window.localStorage.removeItem(IDENTITY_KEY)
    } catch {
      // 存不了也要更新内存态：本次会话内身份仍然生效
    }
    cached = ''
    emit()
    return { ok: true, value: '' }
  }
  const checked = checkIdentity(value)
  if (!checked.ok) return checked
  try {
    window.localStorage.setItem(IDENTITY_KEY, checked.value)
  } catch {
    // 同上：写不进去也不阻断本次会话
  }
  cached = checked.value
  emit()
  return checked
}

/** 订阅当前身份（页面层与 ui 组件都从这里取，不各自读 localStorage） */
export function useIdentity(): string {
  return useSyncExternalStore(subscribeIdentity, currentIdentity, () => '')
}
