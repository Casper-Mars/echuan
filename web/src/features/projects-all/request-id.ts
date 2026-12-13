// features/projects-all/request-id —— 从失败原因里取服务端 request_id（只有本屏消费）
//
// 分工：`api/client` 的 ApiError 只负责把错误体里的 `request_id` **原样**带出来；
// 「这个值能不能贴到错误条上」是展示口径，收在这一处，别的页面不消费它（它们的错误条外观不变）。
import { ApiError } from '../../api/client'

/** 能贴进错误条的最大长度：正常值是 32 位 hex（`internal/platform` 的 NewRequestID），
 *  超长的值不显示——错误条里多出来的长串只会把主文案挤掉。 */
const MAX_LEN = 128

/**
 * 失败原因里可展示的请求标识；取不到就返回空串，调用方按「整段不渲染」处理。
 *
 * 这几种输入都返回空串（也就是错误条回到原样）：旧后端窗口（错误体没有 request_id）、
 * 非 JSON 错误体（`request()` 在 `JSON.parse` 就抛了，根本不是 ApiError）、空串、纯空白、
 * 超长串、以及带空白的值（空白会把一个标识拆成两段，复制粘贴对账最容易错的地方）。
 *
 * 不写死「32 位 hex」这一种形状：中间件对入站 `X-Request-Id` 是原样沿用的
 * （`internal/api/middleware.go`），硬编码形状会让那些值无法对账。
 */
export function requestIdOf(err: unknown): string {
  if (!(err instanceof ApiError)) return ''
  const id = err.requestId.trim()
  if (id === '' || id.length > MAX_LEN) return ''
  if (/\s/.test(id)) return ''
  return id
}
