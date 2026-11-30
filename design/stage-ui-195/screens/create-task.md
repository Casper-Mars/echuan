# 屏：create-task（新建任务弹层 · 类型白名单）

> 出处：技术方案 §7.2「建业务任务：白名单 + 归属」+ §6.6 错误码 `no_open_stage` / `kind_not_in_stage` / `platform_kind`。
> 承载：改动 `web/src/features/board/CreateTaskSheet.tsx`（类型下拉的数据源与空态）。

> 主题：**暗色 = 默认与验收基准**（`refs/<screen>__<viewport>__dark__<state>.png`），亮色 `__light__` 为对照；两套都在 `refs/`（`check.mjs` 按亮色命名校验存在性）。

## 目标

新建任务时，**只能**看到当前进行中阶段白名单里的业务类型；平台类型（编排 / 结算）既不可选也不出现；没有进行中阶段时不给一个「点了必然 409」的表单。

## 结构

弹层（`ui/ContentModal` 底座，宽 `min(560px,100vw)`），自上而下：

1. 标题「新建任务」+ 副行「归属：`#2 方案`（进行中）」——归属阶段是**显示**，不是选择项（由后端按当前 open 阶段落，§7.2）。
2. `任务类型`（`ui/SelectField`）：选项 = 该阶段白名单里的业务类型（`label` 显示、`name` 作值）；副行说明「这一段可以建：方案 / 拆解」（来自该阶段 `kinds[]`）。
3. `标题`（`ui/TextField`，必填）、`优先级`（沿用现有字段）、`任务说明`（`ui/TextArea`，markdown）。
4. 底部：`取消`（ghost）……`创建`（primary，标题为空或类型未选时禁用）。

> 截图口径：`default` 里类型下拉是**展开态**，为了让人一眼看到「只有方案 / 拆解」这两项，mock 里按文档流排开；实现用 Mantine `Select` 的浮层（覆盖下方字段），内容与选项一致，几何以 `components.md` 的 `ui/SelectField` 为准。

## 平台类型不可见的口径

`GET /v1/flow` 的 `kinds[]` 同时返回业务类型与平台类型（`platform: true`）。下拉的选项**只取白名单交叉后的结果**：`kinds.filter(k => stage.kinds.includes(k.name))`——平台类型不在任何阶段的 `kinds[]` 里，所以天然过滤掉；**不需要也不要在界面上写「编排/结算不可选」的解释**（它们不是选项，解释只会让人以为能选）。`platform` 字段仍要读，用于兜底断言（例如 `platform === true` 的项永不出现在下拉里）。

## 使用 token

`surface.canvas` `surface.raised` `surface.overlay` `border.subtle` `border.default` `action.primary` `feedback.danger` `text.primary` `text.muted` `space.2~5` `radius.8/12` `shadow.e3` `focus.ring`

## 组件

`ui/ContentModal`（既有）、`ui/SelectField`、`ui/TextField`、`ui/TextArea`、`ui/Button`、`ui/Alert`、`ui/EmptyState`（`ui/EmptyState` 用于 `no-open-stage` 态）。

## 断点

| 断点 | 形态 |
|---|---|
| ≥1280 / 768–1279 | 居中浮层 560，最大高度 80vh 内部滚动 |
| <768 | 底部 sheet，字段整宽，`创建` 整宽 44 高 |

## 状态矩阵

| 状态 | 内容 | 截图 |
|---|---|---|
| `default` | `#2 方案` 进行中；类型下拉展开态显示「方案 / 拆解」两项（**没有编排、没有结算**）；标题已填、`创建` 可用 | refs/create-task__{desktop,tablet,mobile}__dark__default.png |
| `no-open-stage` | 末段已完成（无 open 阶段）：表单不渲染，换成空态「没有进行中的阶段」+ 说明「新建任务必须挂在一个进行中的阶段上。项目已经走完全部阶段：关闭项目，或回退到某一段再继续。」+ `关闭项目`（primary） | refs/create-task__{desktop,tablet,mobile}__dark__no-open-stage.png |
| `loading` | `GET /v1/flow` 未回来：类型下拉禁用 + 文案「正在读取这一段的类型白名单」；`创建` 禁用；标题/优先级/说明可填 | refs/create-task__{desktop,tablet,mobile}__dark__loading.png |
| `error` | 提交撞 409 `kind_not_in_stage`（配置在别人那儿刚改过）：`ui/Alert` tone=danger「「拆解」不在进行中的阶段「方案」的白名单里，可选：方案。」+ `重新读取类型`；表单内容保留不丢 | refs/create-task__{desktop,tablet,mobile}__dark__error.png |

## 交互

1. 入口：看板页头 `新建任务`、阶段面板任务区 `新建任务`、阶段任务清单页头 `新建任务`（三处同一弹层）。
2. 提交 `POST /v1/tasks {project_id, kind, title, priority, description_md}`；201 后关闭弹层、看板刷新、toast「任务已创建（归属 `#2 方案`）」。
3. 409 `no_open_stage`（并发被抢：别的窗口刚好推进/关闭项目）→ 弹层直接切成 `no-open-stage` 态（不是 toast）。
4. 409 `kind_not_in_stage` → `error` 态，列可用类型。
5. 400 `platform_kind`（理论不可达；例如旧前端残留）→ 行内错误条「编排 / 结算任务只能由平台创建」。
6. 项目 `closed`：页头与入口已禁用；若仍触发 → 行内错误条「项目已关闭，请先重开」（既有 F5 口径）。

## 数据来源

`GET /v1/stages?project_id=`（找 `status === 'open'` 的那条，取 `kinds[]` 白名单）+ `GET /v1/flow`（`kinds[]` 的 `label` 与 `platform` 标记）。**没有 open 阶段时下拉不启用**——不是「允许提交再报错」。

## 不做

- 不做「任务类型管理 / 阶段类型配置」界面（本期不做）。
- 不做「选阶段」下拉：任务归属阶段由平台按当前 open 阶段决定（§7.2），让人选会破坏白名单语义。
- 不在这个弹层里建平台任务（按钮级不存在；接口层面 `platform_kind` 400）。
