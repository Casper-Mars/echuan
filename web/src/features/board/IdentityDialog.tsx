// features/board/IdentityDialog —— 页头身份入口的弹层（方案 §6.5 / 设计卡 G7、F11）
//
// 为什么只在这里填：身份是自述名，一次性设定后写进阶段流水；推进/回退弹层里**只读**显示
// 「以 zhang 身份推进 · 改」，把「一键推进」保住。弹层里出现输入框就意味着每次动作都要填一遍。
// 校验与保存都在 lib/identity（1–64 字符、trim 后非空、不以 agent: 开头）：本文件只负责显示原因。
import { useEffect, useState } from 'react'
import { Button, ConfirmModal, TextField } from '../../ui'
import { DEFAULT_IDENTITY, saveIdentity } from '../../lib/identity'
import { zIndex } from '../../theme/tokens'

export interface IdentityDialogProps {
  opened: boolean
  /** 当前身份（打开时作为初始值）
   */
  identity: string
  onClose: () => void
}

export function IdentityDialog({ opened, identity, onClose }: IdentityDialogProps) {
  const [value, setValue] = useState(identity)
  const [error, setError] = useState('')

  // 每次打开都从当前身份重新填：上次没保存的输入不该悄悄留下来
  useEffect(() => {
    if (!opened) return
    setValue(identity)
    setError('')
  }, [opened, identity])

  const onSave = () => {
    const result = saveIdentity(value)
    if (!result.ok) {
      setError(result.reason)
      return
    }
    onClose()
  }

  return (
    <ConfirmModal
      opened={opened}
      // 从推进确认里点「去设定身份」时它要盖在那个浮层之上（同层级会被 DOM 顺序压住）
      zIndex={zIndex.dialog + 10}
      title="设定身份"
      confirmLabel="保存"
      cancelLabel="取消"
      tone="primary"
      onConfirm={onSave}
      onCancel={onClose}
    >
      <div className="bp-identity">
        <TextField
          id="bp-identity-input"
          label="你是谁（自述）"
          value={value}
          onChange={(next) => {
            setValue(next)
            setError('')
          }}
          placeholder="例如：zhang"
          error={error}
          description="推进 / 回退 / 结算会记在这个名字下。平台不做鉴权：它只是一个自述字段，1–64 个字符，不能以 agent: 开头。"
        />
        <p className="bp-identity__hint">
          {'不需要设置也能用：没填过时用系统默认身份 ' + DEFAULT_IDENTITY + '。清空并保存 = 回到这个默认值。'}
        </p>
        <div className="bp-identity__actions">
          <Button
            variant="ghost"
            size="sm"
            onClick={() => {
              const cleared = saveIdentity('')
              if (cleared.ok) onClose()
            }}
          >
            清除身份
          </Button>
        </div>
      </div>
    </ConfirmModal>
  )
}
