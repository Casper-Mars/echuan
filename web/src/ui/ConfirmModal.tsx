// ui/ConfirmModal —— 破坏性动作的二次确认（删除任务、驳回评审），design/components.md §ui/ConfirmModal
//
// 底层用 @mantine/core 自带 Modal（不引 @mantine/modals）。
// 状态：rest / hover（确认按钮加深）/ focus-visible（打开时焦点落在取消键）/ disabled / loading（确认中遮罩不可关闭）。
// 可访问性：role="dialog" + aria-modal，Esc 关闭，焦点陷阱（均由 Mantine Modal 提供）。
import type { ReactNode } from 'react'
import { Modal } from '@mantine/core'
import { cssVar, zIndex } from '../theme/tokens'
import { Button } from './Button'
import { cssProps, cx } from './internal'

export interface ConfirmModalProps {
  opened: boolean
  /** 标题：后果一句话 */
  title: string
  /** 影响面：哪个对象、能不能恢复 */
  impact?: ReactNode
  children?: ReactNode
  confirmLabel?: string
  cancelLabel?: string
  /** 确认按钮变体：destroy 用 danger，普通动作用 primary */
  tone?: 'primary' | 'danger'
  /** 提交中：确认键 loading、遮罩不可关闭 */
  loading?: boolean
  /**
   * 自定义底栏：整套替换「取消 + 确认」。
   *
   * 阶段的两个弹层要用它——推进确认在 409 时的主按钮是「去结算 / 刷新阶段 / 去设定身份」，
   * 回退弹层要「取消 + 回退」但正文是表单（目标列表 + 理由），都不是「一句话确认」。
   * 不传时行为与原来完全一致。
   */
  footer?: ReactNode
  /** 弹层宽度档位：sm = 480（推进确认）/ md = 默认（回退弹层 560 走 md 的 max-width） */
  size?: 'sm' | 'md'
  /**
   * 层级，默认 z.dialog。只有「浮层里再开一个浮层」时才需要抬高：
   * 身份入口从推进确认里点开（R1），两个 Modal 同层级会按 DOM 顺序叠，后者可能被盖住。
   */
  zIndex?: number
  onConfirm: () => void
  onCancel: () => void
  className?: string
}

export function ConfirmModal({
  opened,
  title,
  impact,
  children,
  confirmLabel = '确认',
  cancelLabel = '取消',
  tone = 'danger',
  loading = false,
  footer,
  size = 'sm',
  zIndex: layer = zIndex.dialog,
  onConfirm,
  onCancel,
  className,
}: ConfirmModalProps) {
  return (
    <Modal
      className={cx('ui-confirm-modal', className)}
      opened={opened}
      onClose={onCancel}
      title={title}
      centered
      radius="lg"
      size={size}
      closeOnClickOutside={!loading}
      closeOnEscape={!loading}
      withCloseButton={!loading}
      closeButtonProps={{ 'aria-label': cancelLabel }}
      overlayProps={{ backgroundOpacity: 0.6, blur: 2 }}
      zIndex={layer}
      // 移动端底部 sheet 的抓手：inner/content 各给一个稳定类名（不依赖 Mantine 内部类名，
      // 库升级改了 mantine-Modal-* 也不会把这个布局带塌）。桌面形态完全不变。
      classNames={{ inner: 'ui-confirm-modal__inner', content: 'ui-confirm-modal__content' }}
      styles={{
        content: cssProps({
          '--modal-border-radius': cssVar('radius-16'),
          backgroundColor: cssVar('surface-canvas'),
          boxShadow: cssVar('shadow-e3'),
          border: `${cssVar('border-width')} solid ${cssVar('border-subtle')}`,
        }),
        title: cssProps({ fontSize: cssVar('text-h3-size'), fontWeight: cssVar('text-h3-weight') }),
      }}
    >
      <div className="ui-confirm-modal__body">
        {impact ? <div className="ui-confirm-modal__impact">{impact}</div> : null}
        {children}
        {footer ?? (
          <div className="ui-confirm-modal__actions">
            <Button variant="default" size="md" autoFocus={!loading} onClick={onCancel}>
              {cancelLabel}
            </Button>
            <Button
              variant={tone === 'danger' ? 'danger' : 'primary'}
              size="md"
              loading={loading}
              disabled={loading}
              onClick={onConfirm}
            >
              {confirmLabel}
            </Button>
          </div>
        )}
      </div>
    </Modal>
  )
}
