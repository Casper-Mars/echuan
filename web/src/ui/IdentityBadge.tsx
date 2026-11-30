// ui/IdentityBadge —— 自述身份的唯一表达（design/stage-ui-195/components.md §ui/IdentityBadge）
//
// 两种形态：
//   * variant="chip"（页头）：圆点 + 「身份」+ 名字；整块可点，点开改。
//   * variant="line"（弹层只读行）：圆点 + 「以 zhang 身份推进」+ 「改」
//     （未设定时是「身份未设定：这会让推进不可用」+「去页头设定」）。
//
// 为什么不复用 ui/Chip / KindBadge / StatusPill：那三者分别是只读 mono 标识、任务类型、状态，
// 都不承载「可点开改 + 未设定态 + 与 actor 校验绑定」这一个语义。
// 可访问性：chip 是 button + aria-label；line 整行是 <p>，只有「改」是可聚焦控件
//（弹层里不该把只读信息做成第二个输入入口）。
import { UnstyledButton } from '@mantine/core'
import { cx } from './internal'

export interface IdentityBadgeProps {
  /** 当前身份（空串 = 未设定） */
  identity: string
  /**
   * chip = 页头入口（可点开改）；line = 弹层只读行（带「改 / 去页头设定」）
   */
  variant?: 'chip' | 'line'
  /** line 形态的动词：推进 / 回退 */
  verb?: string
  /** 点「改」/ chip 本体：打开身份入口 */
  onEdit?: () => void
  className?: string
}

export function IdentityBadge({ identity, variant = 'chip', verb = '推进', onEdit, className }: IdentityBadgeProps) {
  const name = identity.trim()
  const unset = name === ''

  if (variant === 'line') {
    return (
      <div className={cx('ui-identity', 'ui-identity--line', className)} data-state={unset ? 'unset' : 'set'}>
        <span className="ui-identity__dot" aria-hidden="true" />
        <p className="ui-identity__line">
          {unset ? (
            <>身份未设定：这会让{verb}不可用</>
          ) : (
            <>
              以 <strong>{name}</strong> 身份{verb}
            </>
          )}
        </p>
        <button type="button" className="ui-identity__link" onClick={onEdit}>
          {unset ? '去页头设定' : '改'}
        </button>
      </div>
    )
  }

  return (
    <UnstyledButton
      type="button"
      className={cx('ui-identity', 'ui-identity--chip', className)}
      data-state={unset ? 'unset' : 'set'}
      onClick={onEdit}
      aria-label={unset ? '身份未设定，点开设定' : `当前身份 ${name}，点开可改`}
      title="这个自述名只写进阶段流水，不做鉴权；点开可改"
    >
      <span className="ui-identity__dot" aria-hidden="true" />
      <span className="ui-identity__label">身份</span>
      <span className="ui-identity__name">{unset ? '未设定' : name}</span>
    </UnstyledButton>
  )
}
