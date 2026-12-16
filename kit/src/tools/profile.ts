import type { Context } from '@deepseek-ai/cordis'
import type { EchuanService } from '../service.js'
import { registerEchuanToolNames } from './index.js'

/** `ctx.tools.restrict(filter)` 的入参形状（本地结构断言，不随 devDependencies 的 dsh 版本走）。 */
interface ToolRestrictFilter {
  allow?: readonly string[]
  deny?: readonly string[]
}

/** `ctx.tools` 的最小结构：kit 的 devDependencies 停在旧版 dsh，不做类型级依赖。 */
interface ToolRestrictCapable {
  register: (tool: unknown) => () => void
  restrict?: (filter: ToolRestrictFilter) => () => void
}

/**
 * preset 档位工具面：preset 作用域内的**可选收窄**。
 *
 * 宿主已在全局层注册全量 21 个 echuan 工具；档位挂在某个 preset 的 `plugins` 里时：
 * 1. 先 `ctx.tools.restrict({ allow })` 把全局层里**不在本档名单**的宿主工具在这个 preset
 *    作用域内隐藏——同名的以档位为准只是遮蔽（不同名的会被全局层继承），只遮蔽不收窄时
 *    `tools/readonly` 的 preset 会看到 10 个档位 + 11 个宿主遗留 = 21 个；
 * 2. 再在 preset 作用域内注册本档名单（同名注册覆盖全局定义）。
 * 两步挂在**同一个** effect 上，fiber 卸载时一并注销。
 *
 * `allow` 必须与 `exclude` 对齐：取「档位名单 ∩ 未排除的名字」，由 host 服务上的
 * `exclude` 现算——被 exclude 裁掉的工具不会进全局层，写进 allow 会被 restrict 判成 unknown。
 *
 * `tools.restrict()` 要求调用方是**有作用域的上下文**（preset 作用域）；挂在 profile 顶层
 * 时它抛 `requires a scoped context`，这里换成可执行的报错（把子路径挂进 preset），
 * 不允许静默退化成「看到 21 个」。
 */
export function applyEchuanToolProfile(ctx: Context, profile: string, names: readonly string[]): void {
  const service = (ctx as unknown as { echuan?: EchuanService }).echuan
  if (service === undefined) throw new Error('dsh-echuan host service 未就绪；检查 inject/echuan 服务')
  const tools = (ctx as unknown as { tools?: ToolRestrictCapable }).tools
  const restrict = tools?.restrict
  if (tools === undefined || typeof restrict !== 'function') {
    throw new Error(
      `dsh-echuan 的档位子路径 tools/${profile} 依赖 \`ctx.tools.restrict()\`，当前 tools 服务不支持它：`
        + '请升级 dsh 到 engines.dsh 声明的版本（>=0.2.1-rc.2），或改用 profile 配置的 exclude 裁剪工具。',
    )
  }

  const excluded = new Set(service.options.exclude ?? [])
  const allow = names.filter(name => !excluded.has(name))

  ctx.effect(() => {
    let disposeRestrict: () => void
    try {
      disposeRestrict = restrict.call(tools, { allow })
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err)
      if (/requires a scoped context/.test(message)) {
        throw new Error(
          `dsh-echuan 的档位子路径 tools/${profile} 只能挂在 preset 的 plugins 里，不能挂在 profile 顶层：`
            + '宿主已全局注册 21 个 echuan 工具，档位只在 preset 作用域内收窄。'
            + `请把 tools/${profile} 挂进 preset——把这一行从 profile 顶层移到目标 preset 的 plugins 下`
            + '（见 README「按 agent 裁剪工具（exclude）」）。'
            + `（原错误：${message}）`,
        )
      }
      throw err
    }
    const disposeTools = registerEchuanToolNames(ctx, service.options, names)
    return () => {
      disposeTools()
      disposeRestrict()
    }
  }, `echuan.tools.${profile}`)
}
