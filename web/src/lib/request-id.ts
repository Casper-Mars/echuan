// lib/request-id —— 从失败原因里取服务端 request_id（展示口径，本仓唯一一份）
//
// 分工：`api/client` 的 ApiError 只把错误体里的 `request_id` 原样带出来；
// 「这个值能不能贴到界面上」是展示口径，收在这一处，与 `lib/refresh.ts` 的 `describeError` 并列
// （`lib → api` 的方向与既有 `lib/refresh.ts` 一致）。
//
// 复用：别的屏要显示请求标识时**从这里 import**，不要把判定抄成第二份（本仓不落两份展示规则）。
//
// 覆盖范围（issue #289 观测卡）：只有全局项目列表 `#/projects` 的**列表取数**错误条显示它，
// 见 `features/projects-all/ProjectsAllPage.tsx`。同屏的「加载更多失败」与「关闭 / 重开失败」
// 两条错误条**不带** id：前者是另一条取数路径（list-pages 的 fetchPage），后者要经
// `features/projects/projectWrite` 的 toWriteError 才带得出来——两者都不在本卡范围。
import { ApiError } from '../api/client'

/**
 * 失败原因里可展示的请求标识；取不到就返回空串，调用方按「整段不渲染」处理。
 *
 * 返回空串的输入：非 ApiError（非 JSON 错误体在 `request()` 的 `JSON.parse` 就抛了，根本不是
 * ApiError）、空串、以及任何**不是可见 ASCII** 的值。最后一条是安全边界：入站 `X-Request-Id`
 * 会被中间件 trim 后原样沿用、原样写进错误体，也就是说这个字段客户端可控；控制字符、零宽字符
 * （`\u200b`）与双向控制符（`\u202e`、`\u2066-\u2069`）能把一个标识在屏幕上伪装成别的东西，
 * 复制粘贴去 grep 也对不上日志。
 *
 * 只放行可见 ASCII（`\x21-\x7e`，1–128 字符）：平台生成的 32 位 hex、uuid、`req-xxx` 都能过；
 * 不写死「32 位 hex」这一种形状的原意保留——入站自定义 id 也要能拿去对账。
 */
export function requestIdOf(err: unknown): string {
  if (!(err instanceof ApiError)) return ''
  const id = err.requestId.trim()
  if (!/^[\x21-\x7e]{1,128}$/.test(id)) return ''
  return id
}
