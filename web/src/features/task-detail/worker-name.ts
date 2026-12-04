// features/task-detail/worker-name —— 节点名称在租约条上的显示文本（方案 §4.1，唯一实现处）
//
// 接口如实透传 workers.worker_name（接口层不折叠、不截断、不 trim，见
// internal/api/v3_handlers.go 的出参注释），所以「能看」的形态由展示层算一次：
//   1) 折叠（foldWorkerName）：换行 / 回车 / 制表符（含连续多个）一律折成一个空格，
//      再去掉首尾空白；折完是空串就是未命名（AC3 / AC8）；
//   2) 截断（truncateWorkerName）：按码点计，超过 32 个取前 32 个再加单字符省略号 U+2026。
//
// 顺序不能反：先折叠后截断——换行符也占一个码点，反过来会少显示一个字。
// 两个导出分开是有意的：Chip 的悬停提示要用「折叠后、未截断」的全名（折叠让 tooltip 不被
// 换行撑成多行，不截断让人还能看到剩下的部分），直接拿显示文本当 title 会把名字永久砍掉。
//
// 上限与 kit 的 WORKER_NAME_MAX（kit/src/config.ts，启动期校验）同值不同仓：
// 各自定义并互相点名，避免看起来像共享常量却其实是两处维护。

/** 名称最多显示多少个码点（= 截断后保留的前缀长度，省略号不在内） */
export const WORKER_NAME_DISPLAY_MAX = 32

/** 折叠成单行文本；空串 / 纯空白 / null / undefined → null（调用方据此不渲染名称标记）。 */
export function foldWorkerName(raw?: string | null): string | null {
  if (!raw) return null
  const folded = raw.replace(/[\r\n\t]+/g, ' ').trim()
  return folded === '' ? null : folded
}

/** 按码点截断（[...str] 而非 length：代理对与 emoji 不会被切成半个）；不超长原样返回。 */
export function truncateWorkerName(folded: string): string {
  const points = [...folded]
  return points.length > WORKER_NAME_DISPLAY_MAX
    ? points.slice(0, WORKER_NAME_DISPLAY_MAX).join('') + '…'
    : folded
}

/** 租约条上显示的名称：先折叠、再截断；未命名返回 null。 */
export function displayWorkerName(raw?: string | null): string | null {
  const folded = foldWorkerName(raw)
  return folded === null ? null : truncateWorkerName(folded)
}
