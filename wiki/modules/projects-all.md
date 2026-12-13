# 模块页：全局项目列表（一级入口「项目」）

`/projects` 是侧栏与移动 TabBar 里「项目」这个一级入口落地的屏（issue #289）。规格、状态矩阵与「不做」清单在
`design/screens/projects-all.md#状态矩阵`；本页只回答**改哪儿 / 别碰哪儿 / 为什么**，每条都指向已合入的代码。

## 改哪儿

- **入口与路由**。路由挂载点是 `web/src/App.tsx#ProjectsAllPage`；侧栏与 TabBar 的第 3 项在 `web/src/features/shell/nav.tsx#SIDEBAR_NAV`；路径 → 高亮在 `web/src/features/shell/nav.tsx#activeKeyOf`。
  这三处要一起改：静态段 /projects 必须排在 /projects/:projectId 之前，否则旧地址（hash 路由里的 /projects/项目号/tasks）会被新屏抢走；`activeKeyOf` 对 /projects 只判等、不判前缀——改成前缀匹配会让看板下钻一起跳到「项目」。
- **取数**。唯一取数口是 `web/src/features/projects-all/list-pages.ts#fetchPage`，落到 `web/src/api/client.ts#listProjectPage`；游标方向与「下一页起点」的语义在 `web/src/api/types.ts#next_after_id`。本屏不带 product_id（= 不按产品筛），status 只认 open / closed，`all` 表示不传（口径在 `web/src/features/projects-all/status-filter.ts#serverStatusOf`）。
- **分页与刷新重放**。纯逻辑在 `web/src/features/projects-all/list-pages.ts#replay` 与同文件的 `web/src/features/projects-all/list-pages.ts#appendPage`；页面的已加载进度（页数 / 行 / 游标 / 有没有更多）只存在一处 `web/src/features/projects-all/ProjectsAllPage.tsx#progressRef`，带当前筛选作代键，用来拒绝上一代的进度。定时刷新由 `web/src/hooks/useAutoRefresh.ts#useAutoRefresh` 的 scope（= 筛选值）驱动，间隔来自 `web/src/lib/refresh.ts#REFRESH_INTERVALS`。写后刷新不靠重放兜底：本页刚写过的那一行走 `web/src/features/projects-all/ProjectsAllPage.tsx#convergeWritten` 定点收敛。
- **行契约共用**。列构成与行内动作只有一份 `web/src/features/projects/project-columns.tsx#projectColumns`，产品下那个列表也用它；全局列表多传 `withProductChip` 与 `productNameOf`，把「所属产品」chip 打开。列宽、表格布局与空态分层**不在**这份契约里。
- **来源跟随**。从本屏进看板走 `web/src/features/shell/nav.tsx#boardPathFromList`，把来源与当时的筛选写进看板 URL 的 query（`from` / `fromStatus`）；看板据此判高亮与面包屑首段（`web/src/features/shell/nav.tsx#boardSourceOf`），面包屑「项目」的回程是 `web/src/features/shell/nav.tsx#projectsListPath`，带着当时的筛选回去。
- **观测**。列表错误条上的请求标识只走一条链：服务端错误体里的 request_id 由 `web/src/api/client.ts#requestId` 带出，展示口径唯一一份在 `web/src/lib/request-id.ts#requestIdOf`，页面取它的是 `web/src/features/projects-all/ProjectsAllPage.tsx#errorRequestId`。值从 hook **提交**的那笔异常派生，不从包装过的 load 里取——包装层看不到换代守卫，旧代晚到的收尾会把 id 写成另一次请求的。同屏「加载更多失败」与「关闭 / 重开失败」两条错误条**不带** id。

## 一段话：改这里会连带什么

列表这条链是「地址栏 → status-filter → fetchPage → replay → progressRef → viewOf → ui/DataTable」一根线，
改其中任何一处都要顺着它检查 `hasMore` / `nextAfterId` / `pages` 这三个量还成不成立：改 `web/src/features/projects-all/list-pages.ts#PAGE_SIZE` 会同时改变「满页 = 可能还有」的判据与 5 页上限实际覆盖的行数；改 `web/src/features/projects-all/status-filter.ts#DEFAULT_STATUS` 会同时改地址栏归一、请求参数与下拉选项三处；改 `web/src/features/projects/project-columns.tsx#projectColumns` 等于同时改两屏的行；改 `web/src/features/shell/nav.tsx#boardPathFromList` 的参数名要同时改看板里的读取端与面包屑回程。动手前先读 `web/src/features/projects-all/list-pages.ts#判定表` 那 10 条——这段逻辑连续三轮出过缺陷，表里每条反例都是已经发生过的缺陷。

## 别碰哪儿

- **后端接口契约与 `api/openapi.yaml#/v1/projects`**。GET /v1/projects 的参数集、`next_after_id` 的方向语义是 ADR-0002 之后的对外结论（见 [decisions](../decisions.md)），外部 agent 已在消费。前端为「刷新不缩回第一屏」要做的事全在本仓的 replay，不需要服务端配合；动它等于二次翻转：要么前端静默错序，要么外部消费端直接崩。
- **产品下项目列表的状态机与默认筛选**（`web/src/features/projects/ProjectsPage.tsx#statusOwner`）。那里默认仍是「全部状态」、换代键是 productId|status、筛选留在组件 state 不落 URL、也没有「加载更多」。两屏默认不同是需求结论 5 的刻意取值：把两页状态机合并，必然让其中一屏的默认值与记忆串到另一屏，并改动产品下那个列表已验收过的行为。
- **看板与任务页面**。看板挂载点与详情抽屉的嵌套关系在 `web/src/App.tsx#BoardWithDetail`；本屏进看板只经 boardPathFromList 多带两个 query 键，看板自己只增删自己那几个键。为「来源跟随」去改看板，会同时影响从产品下进来的那一路，还会让详情抽屉依赖的常驻看板上下文重新挂载。

## 为什么

**为什么筛选用 query 而不是路径段。** 地址栏是筛选的唯一真相：默认值与非法值都必须在刷新、分享后能复现，所以默认值也写进 URL、非法值归一后用 replace 纠正地址（`web/src/features/projects-all/status-filter.ts#statusSearchOf` 与同文件的 `web/src/features/projects-all/status-filter.ts#asStatusFilter`）。做成路径段（/projects/open）会把筛选提成路由层级：下钻段 /projects/:projectId 与它抢同一段，切筛选变成换路由而不是换 query，「刷新后仍停在同一筛选」还得再写一遍路径解析；query 方案下切筛选只是多一条历史记录，列表按新筛选重取，也不会串到产品下那个列表的记忆上。

**为什么刷新按已加载页重放，而不是重取第一页。** 用户点过「加载更多」后，刷新不能缩回第一屏、不能把滚动拉回顶部，这就要求重放按已加载页数逐页取（`web/src/features/projects-all/list-pages.ts#replay`），已加载的行就地更新；只取第一页会把已看到的第 2、3 页整段抹掉。代价是请求条数与页数同阶，因此封了 5 页上限（`web/src/features/projects-all/list-pages.ts#REPLAY_MAX_PAGES`）：超出上限的行与游标由锚点承接一起带过去，所以第 6 页之后「加载更多」仍然有效，只是那部分不参与刷新。这个上限是刻意取舍，不是缺陷；把它「修掉」等于取消上限，成对的是游标与尾巴要一起承接。

**为什么列定义共用、页面状态机不共用。** 列构成与行内动作是逐字一致的设计契约（两屏列相同、行内都是「打开看板 + 关闭 / 重开」、都要 stopPropagation），所以只有一份 `projectColumns`：改列只改一处，两页不会漂。状态机则相反——两页的换代键（筛选 vs productId|status）、默认筛选（进行中 vs 全部状态）、筛选是否落 URL、有没有「加载更多」与重放全都不同，共用一份状态机会把两套边界揉成一套，边界缺陷会同时污染两屏。

## 口径与代码一致

| 口径 | 值 | 落点 |
|---|---|---|
| 默认筛选 | 「进行中」（open）；产品下那个列表仍是「全部状态」 | `web/src/features/projects-all/status-filter.ts#DEFAULT_STATUS` |
| 每页条数 | 10 | `web/src/features/projects-all/list-pages.ts#PAGE_SIZE` |
| 定时刷新间隔 | 30 秒（5s × 6；失败指数退避、封顶 5 分钟） | `web/src/lib/refresh.ts#REFRESH_INTERVALS` |
| 一轮刷新重放上限 | 5 页 | `web/src/features/projects-all/list-pages.ts#REPLAY_MAX_PAGES` |
| 判「没有更多」 | 只看这一页取回 0 条：满页 = 可能还有，少于一页 / 0 条 = 到头；不拿「还有没有游标」当判据 | `web/src/features/projects-all/list-pages.ts#appendPage` |
| 产品名取不到 | chip 退化为产品编号（mono + title 兜全值），不空白、不报错、不阻塞列表 | `web/src/features/projects/project-columns.tsx#productLabelOf` |

重放路径上的同一判据长在 `web/src/features/projects-all/list-pages.ts#replay` 的结束条件里（短页 / 空页即到头），两条路径都只认「本页取回几条」，不认游标有无。

## 已知边界（不是缺陷）

- 刷新窗口是 5 页：第 6 页之后的行不参与自动刷新。本页自己写过的行由定点收敛兜住（关掉即从视图移除），别人写的行要等点「加载更多」或重进本屏才更新。
- 产品名映射只建一次、只覆盖 `web/src/features/projects-all/ProjectsAllPage.tsx#listProducts` 那一页（≤50 个产品），超出部分的行按上表退化为产品编号；要取全得给 api 加游标式的产品列表方法，那是契约变更。
- 空态分两层：首屏无数据（骨架 → 空态）与筛后为空（保留下拉，能切回「全部状态」，不给「清除筛选」按钮），实现在 `web/src/features/projects-all/ProjectsAllPage.tsx#ProjectsAllPage`。

## 与其他页的关系

ADR-0002「项目列表倒序 + 状态筛选下沉到 API」的结论只登记在 [decisions](../decisions.md)，本页不重复登记，只引用。产品下项目列表没有独立 wiki 页，改它时直接读 `web/src/features/projects/ProjectsPage.tsx#ProjectsPage`。
