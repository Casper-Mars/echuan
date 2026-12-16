import type { Context } from '@deepseek-ai/cordis'
import type { EchuanService } from '../service.js'
import { TOOL_NAMES } from '../tool-names.js'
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
 * 1. 先 `ctx.tools.restrict({ deny })` 把**不在本档的 echuan 工具**在 preset 作用域内隐藏；
 * 2. 再在 preset 作用域内注册本档名单（同名注册覆盖全局定义）。
 * 两步挂在**同一个** effect 上，fiber 卸载时一并注销。
 *
 * **为什么用 deny 而不是 allow**：`restrict()` 的作用集合是 viewing scope **继承到的全部工具**
 * （global 层 + 整条祖先 scope 层），不是「只有 echuan 工具」——`view()` 会先把 chain 上除本层
 * 之外的每层 tools 并进 inherited，再用 `layers.every(layer => layer.admits(name))` 过滤，
 * 而 `ToolLayer.admits` 对 allow 之外的名字一律 false。preset 自己挂的插件（bash / fs / jobs /
 * skill / todo / subagent…）就注册在 preset 层，agent 的 scope 父级正是 preset 层
 * （preset registry 的 `bindScopeParent(key, generation.key)`），所以 allow 掩码会把这些祖先
 * 工具一起藏掉（实测 agent 视角只剩 echuan 工具）。deny 只命中点名的 echuan 名字，不碰
 * preset 自身工具。
 *
 * **deny 的构成**：`全量 21 个 − exclude − 本档名单`。restrict 会校验 deny 里每个名字都是
 * 已存在的全局工具（`view(scope).restrictableNames`），所以被 `exclude` 裁掉（不进全局层）
 * 的名字不能写进 deny。deny 为空（本档就是全量，如 leader 且无 exclude）时仍调用一次
 * `restrict({ deny: [] })`：不改变可见面，但能在 profile 顶层误挂时照样拿到「挂进 preset」的报错。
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
  const tier = new Set(names)
  const deny = TOOL_NAMES.filter(name => !excluded.has(name) && !tier.has(name))

  ctx.effect(() => {
    let disposeRestrict: () => void
    try {
      disposeRestrict = restrict.call(tools, { deny })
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
