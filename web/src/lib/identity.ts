// lib/identity —— 页头自述身份（方案 §6.5 / 设计卡 G7 定案）
//
// 口径：
//   * 身份是**自述名**，不是鉴权：它只写进阶段流水（`notes[].by`）与结算 / 推进 / 回退的
//     `actor` 字段；服务端只校验「非空、≤64 字符、不以 agent: 开头」，不认人。
//   * 没有「未设置就不能用」这个前置：没人填过就用**系统默认身份**（DEFAULT_IDENTITY），
//     所以三个阶段动作开箱可用——要求用户先设一个名字，等于把一次点击变成一次配置
//     （issue #208 的触发路径之一）。
//   * 页头可改（localStorage 记忆，跨会话保留），弹层里**只读**显示「以 X 身份推进 · 改」；
//     清空即回到系统默认身份，不会退化成空 actor。
//   * 校验函数给身份入口用：校验不通过不允许保存，入口标红一行说明；非法值不会被当成 actor 发出去。
import { useSyncExternalStore } from 'react'

/** localStorage 键：存用户改过的名字；没有这一项 = 用系统默认身份 */
export const IDENTITY_KEY = 'echuan.identity'

/**
 * 系统默认身份。
 *
 * 为什么要有默认值：阶段动作的 `actor` 在服务端是非空校验（§6.5 的 `validateActor`），
 * 前端若留一个「未设置」状态，就是把一个必填字段甩给用户，而它并不参与鉴权——
 * 换成固定默认名，流水里照样能看到「谁在这个平台动过这一段」，用户不必为此做一次配置。
 */
export const DEFAULT_IDENTITY = 'operator'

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
  if (typeof window === 'undefined') return DEFAULT_IDENTITY
  try {
    const raw = window.localStorage.getItem(IDENTITY_KEY)
    if (raw === null) return DEFAULT_IDENTITY
    const checked = checkIdentity(raw)
    // 存进去的值被外部改坏（手改 localStorage / 旧版本残留）时回到默认身份，
    // 而不是把非法值当成 actor 发出去。
    return checked.ok ? checked.value : DEFAULT_IDENTITY
  } catch {
    // 隐私模式下 localStorage 会抛：本次会话用默认身份，页面照常可用
    return DEFAULT_IDENTITY
  }
}

/** 当前身份（永远非空：没存过就是 DEFAULT_IDENTITY）。用 `useIdentity`，不要直接读。 */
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
 * 保存身份；传空串 = 清除用户改过的名字（回到系统默认身份）。
 *
 * 只接受通过校验的值：调用方先 `checkIdentity` 把原因显示出来，这里再兜一次，
 * 避免非法值绕过入口写进 localStorage（那就成了「界面看着能用但请求里带着脏 actor」）。
 */
export function saveIdentity(raw: string): IdentityCheck {
  const value = raw.trim()
  if (value === '') {
    try {
      window.localStorage.removeItem(IDENTITY_KEY)
    } catch {
      // 存不了也要更新内存态：本次会话内照样回到默认身份
    }
    cached = DEFAULT_IDENTITY
    emit()
    return { ok: true, value: DEFAULT_IDENTITY }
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

/** 订阅当前身份（页面层与 ui 组件都从这里取，不各自读 localStorage；服务端快照同默认值） */
export function useIdentity(): string {
  return useSyncExternalStore(subscribeIdentity, currentIdentity, () => DEFAULT_IDENTITY)
}
