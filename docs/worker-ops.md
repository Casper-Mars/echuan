# Worker 运维手册

面向部署与值班：说明 Worker 注册表相关配置、注册/心跳/领卡流程、常见错误码，以及如何判断一个 Worker 是在线、离线还是已经被清理。

相关实现：`internal/app/v3/worker.go`（注册与注册表用例）、`internal/store/v3/worker.go`（占用指针的绑定/归还/清理）、`internal/store/v3/task.go`（claim / 续租 / 报告 / 验收）、`internal/api/v3_handlers.go`（HTTP 层）、`cmd/echuan/main.go`（30s 维护循环）、`api/openapi.yaml`（契约）。

---

## 1. 配置项

配置来源优先级：**环境变量 `ECHUAN_*` > YAML 文件 > 内置默认值**。格式只支持 YAML（`.yaml`/`.yml`）；样例见 `configs/echuan.yaml`。

| 键 | 环境变量 | 默认值 | 含义 | 调参注意 |
|---|---|---|---|---|
| `listen` | `ECHUAN_LISTEN` | `127.0.0.1:8720` | HTTP 监听地址 | 容器内需 `0.0.0.0:8720`；本机默认只绑回环 |
| `data_dir` | `ECHUAN_DATA_DIR` | `~/.echuan` | SQLite、objects 等运行数据根目录 | 备份/迁移要整目录一起 |
| `read_pool_size` | `ECHUAN_READ_POOL_SIZE` | `4` | SQLite 读连接池大小（写池固定 1） | 读多时上调，写不会因此并行 |
| `lease_ttl` | `ECHUAN_LEASE_TTL` | `90s` | 任务租约有效期 | claim 与续租都按这个值写 `lease_until = now + lease_ttl`（`cmd/echuan/main.go` 的 `newTaskService` 显式接线 `WithLeaseTTL(cfg.LeaseTTL)`）；`GET /v1/workers?id=` 发布的 `lease_ttl_seconds` 与 claim 的实际租期同源，改配置后两处一起变 |
| `max_attempts` | `ECHUAN_MAX_ATTEMPTS` | `3` | 单任务最大尝试次数 | 建卡时写入，业务任务、平台任务（编排 / 结算）都一样；改配置不影响存量任务 |
| `poll_timeout` | `ECHUAN_POLL_TIMEOUT` | `25s` | 保留配置项 | V3 的 `POST /v1/tasks/claim` 是一次查询、没有长轮询，当前不消费 |
| `review_stale_hours` | `ECHUAN_REVIEW_STALE_HOURS` | `72` | 保留配置项 | `GET /v1/inbox` 只取 `ready` / `in_review`，当前不消费 |
| `worker_ttl` | `ECHUAN_WORKER_TTL` | `45s` | 最后一次心跳后多久算离线（presence 窗口） | 服务端唯一的过期判据：`GET /v1/workers` 每项与 `GET /v1/workers?id=` 的 `presence` 都由 `last_seen + worker_ttl` 推导（`active` / `offline`），客户端不得再用自己的阈值猜；必须严格小于 `worker_retention` |
| `heartbeat_interval` | `ECHUAN_HEARTBEAT_INTERVAL` | `15s` | 服务端建议的心跳间隔 | 由 `GET /v1/workers?id=` 的 `heartbeat_interval_ms` 发布（列表不带该字段）；心跳本身是 204 空体，不回这个值，Worker 侧按自己的配置/兜底常量发心跳 |
| `worker_metadata_max_bytes` | `ECHUAN_WORKER_METADATA_MAX_BYTES` | `8192` | metadata 上限 | 当前 V3 心跳未做大小校验（超限不会 413），配置值只参与校验；列表项也返回 metadata，所以超限值会被整页原样带出（`limit=100` 时按节点数 × 实际体积算响应大小） |
| `worker_retention` | `ECHUAN_WORKER_RETENTION` | `1h` | 离线且不持卡的 Worker 行保留多久后被删除 | **必须严格大于 `worker_ttl`**，否则进程拒绝启动；判定基于 `last_seen`（不是「进入 offline 之后又过了多久」） |
| `material_max_bytes` | `ECHUAN_MATERIAL_MAX_BYTES` | `20971520` | 单个物料最大字节数（20 MiB） | 超限 413 `too_large`（`POST /v1/materials`） |
| `log_level` | `ECHUAN_LOG_LEVEL` | `info` | `debug/info/warn/error` | 排查注册/派卡问题时用 `debug` |

配置校验：所有时长必须为正；`worker_retention` 必须严格大于 `worker_ttl`，否则进程启动失败；`log_level` 只接受四个枚举值；配置文件里的未知键被忽略（老二进制遇到新配置不会崩）。

> `worker_retention` 的判定基于 `last_seen`，所以把它设得比 `worker_ttl` 还小没有意义（会在 Worker 还显示活跃时就被删）。压测/验收需要缩短保留期时，至少要满足 `worker_retention > worker_ttl`（例如 `worker_ttl=45s`、`worker_retention=46s`）。

---

## 2. 注册、心跳与领卡

### 2.1 注册（心跳即注册）

`POST /v1/workers/heartbeat`，`worker_id` **必填且由客户端生成**（服务端不再生成、也不下发 id）：

```bash
curl -sS -X POST http://127.0.0.1:8721/v1/workers/heartbeat \
  -H 'Content-Type: application/json' \
  -H 'X-Actor: agent:worker' \
  -d '{"worker_id":"w_build_01","worker_name":"build-01",
       "kinds":["requirement","design","breakdown","dev"],
       "metadata":{"host":"build-01","os":"linux","agent_version":"0.6.0"}}'
```

响应 **204 No Content（空响应体）**：

- 没有 `worker` 对象、没有 `commands`：注册与续命的结果只能靠 `GET /v1/workers` 复核；
- `worker_id` 是自己写的字符串（建议 `w_` 前缀 + 稳定标识），必须自行持久化；同一个 id 重复心跳就是 upsert，不会报错；
- `kinds` 每次心跳**整体替换**（允许为空数组）；不传 `kinds` 等于把能力清单清空，之后真的领不到卡；
- `metadata` 同样是整体替换：不传会被写成 `{}`，不是在旧文档上合并；
- `worker_name`（可选）是节点名称，独立字段、不进 `metadata`；同样是**整体替换**，省略等于空串（= 清空名称）。
  语义、边界与落地方式见 §2.6；
- 请求体里的 `state` 字段在 V3 被忽略：占用事实只由 `current_task_id` 表达（见 2.2）。

### 2.2 心跳做什么、不做什么

心跳只做两件事：把注册行 upsert 进 `workers`（刷新 `last_seen`）、整体替换 `kinds` / `metadata`。

- **不派卡**、不改 `state`、不动 `current_task_id` / `current_lease_id`；
- 占用（谁持哪张卡）只由 claim / 报告 / 取消 / 失败 / 项目关闭改写；
- 所以「心跳还在但卡没了」不是心跳干的，要去查 4.2 的清理规则或 2.4 的取消路径；
- 反过来，持卡的 Worker 继续心跳既不会丢卡，也不会换租约——续租只有 `POST /v1/tasks/lease` 一条路。

### 2.3 领卡（claim）

```bash
curl -sS -X POST http://127.0.0.1:8721/v1/tasks/claim \
  -H 'Content-Type: application/json' \
  -d '{"worker_id":"w_build_01","kind":"dev"}'
```

派卡规则（`internal/store/v3/task.go` 的 `ClaimTask`）：kind 匹配、`status=ready`、所属项目 `open`、依赖全部 `done`，按 `priority DESC, id ASC` 取第一条。

| 结果 | 含义 |
|---|---|
| `200` + 派单信封 | 卡转 `in_progress`（`attempt+1`、写 `lease_id`/`lease_until`/`worker_id`），Worker 行转 `busy` 并绑定指针 |
| `204`（空体） | 当前没有可领的卡：队列空、kind 不匹配、项目已关闭、或依赖还没结清（不是错误，按退避重试） |
| `409` `conflict`，message 含「未注册」 | `worker_id` 不在注册表里（从未心跳，或已过保留期被清理）：先 `POST /v1/workers/heartbeat` 再 claim |
| `409` `conflict`，message 含「已持卡」 | 该 Worker 还持着一张 `in_progress` 的卡（一个 Worker 同时只持一张）：先 `POST /v1/tasks/report` 结清，或等租约过期被回收后再 claim；队列空时仍然只是 `204` |

派单信封字段：

```json
{
  "task":   {"task_id": "t_...", "status": "in_progress", "attempt": 1, "lease_id": "l_...", "lease_until": "...", "worker_id": "w_build_01"},
  "project": {"project_id": "APP-1", "name": "...", "context_md": "..."},
  "product": {"product_id": "APP", "name": "...", "git_url": "..."},
  "inputs":  [{"material_id": "...", "title": "...", "kind": "requirement", "role": "input"}],
  "upstream": [{"task_id": "t_upstream", "material_id": "...", "title": "..."}],
  "has_downstream_dev": false
}
```

- `inputs` 是挂在这张卡上的输入附件，`upstream` 是依赖卡及其已验收交付物；
- 一个 Worker 同时只持一张卡（`ux_tasks_worker_lease` 唯一索引）：先报告结清，再领下一张；
- claim 先校验注册表：没心跳过的 `worker_id` 是 `409 conflict`（message 含「未注册」），不会拿到卡，所以**先注册再领卡**；已持卡的 Worker 再 claim（且队列里有卡）同样是 `409`，message 含「已持卡」。

### 2.4 续租、报告、验收与取消

| 动作 | 端点 | 结果 |
|---|---|---|
| 续租 | `POST /v1/tasks/lease` `{task_id,lease_id}` | `200 {task_id,lease_id,lease_until}`：`lease_id` 不变，只延长到期时间；lease 不匹配/已释放 → `409`，message 含 `lease lost` |
| 报告 | `POST /v1/tasks/report` `{task_id,lease_id,material_id}` | `200`：卡转 `in_review`，释放租约与 `worker_id`，Worker 回 `idle` 并归还指针；`material_id` 必须是已存在的物料（先 `POST /v1/materials`） |
| 验收 | `POST /v1/tasks/decide` `{task_id,decision,decided_by,reason?,material_id?}` | `200`：`approve` → 这张卡 `done`，**不再派生任何下游任务**（0.9.0 起：下一阶段干什么由编排 agent 在阶段进入时决定，见 §2.5）；`reject` → `ready`，**必须带 `reason`**（缺 reason 是 `400`），同时写一条 `gate_decisions` |
| 取消 | `POST /v1/projects/close?id=<项目>&force=1` | `204`：项目内 `pending`/`ready`/`in_progress`/`in_review` 的卡批量转 `cancelled`，**当场归还持卡 Worker 的指针**（不必等 sweep） |

取消/失败的现状（本构建）：**没有单任务的取消 / 失败路由**。`DELETE /v1/tasks?id=` 只允许 `pending`/`ready`（硬删），对 `in_progress`/`in_review` 是 `409`。要停掉一张在跑的卡，只能 `POST /v1/projects/close?force=1` 把整个项目关闭并批量取消。

### 2.5 编排 agent 与阶段推进（0.9.0 起）

阶段闸门把两个时机从「人手工拆卡」变成「专用任务类型」，领它们的是**编排 agent**：一个声明了
`kinds: ["orchestrate","settle"]` 的 worker。平台不判断谁是最高层，只按 kind 派单。

| 类型 | 触发 | 谁建 | 谁领 | 终态 |
|---|---|---|---|---|
| `orchestrate`（编排，id 5） | 阶段进入（项目起步 / 上一阶段完成 / 回退） | **只有平台** | 编排 agent | 人 `decide` |
| `settle`（结算， id 6） | 人在阶段上点「结算」 | **只有平台** | 编排 agent | 交付即 `done`（不审批） |

两条不变式：

- 平台类型不进任何阶段的白名单，也**不能手工建**——`POST /v1/tasks` 传 `orchestrate`/`settle` 是
  `400 platform_kind`；kit 0.9.0 在本地就拒（`platform_kind`，零请求）。
- 派单隔离：worker 只领自己**心跳声明过**的 kind。没声明 `orchestrate` 的 worker 去 claim 它，
  平台答 `204`（当作无活，不是 403）——所以「起了一个 worker 却没声明平台类型」的表现是
  「阶段一直停在 ready 的编排任务上」，不是报错。

**结算→落阶段的路径**（`POST /v1/stages/settle` → `POST /v1/tasks/report`）：

```
人点结算 → 平台建 settle 任务 → 编排 agent 交 JSON 正文
   {"handoff_md":"…","issues":[{"stage":"<阶段 key/label/序号>","detail":"…"}]}
   → 平台在 report 事务里解析 → 写阶段行 handoff_md / issues_json / settled_at / settled_by
   → 结算任务 done（不进 in_review、不写 gate_decisions）
   → 人打开阶段页看交接事项与问题清单，决定推进或回退
```

- `handoff_md` 缺失、JSON 结构非法、`issues[].stage` 解析不到本项目任一阶段 → `409 settle_invalid`，
  消息里列出可选阶段；此时**任务仍是 `in_progress`、租约还在**，编排 agent 改好正文用同一个
  `lease_id` 重交即可（不用重新领任务）。
- 结算**不改阶段状态**：阶段仍是 `open`，直到人在 Web 上点推进（`POST /v1/stages/advance`）或回退
  （`POST /v1/stages/rollback`）。这两个动作只有人能点，agent 侧没有对应工具，也没有鉴权（自述
  `actor` 只用于记录）。
- 本阶段还有未完成的**业务**任务时派结算会 `409 stage_has_open_cards`（平台任务不算）；
  已有未终态的结算任务时再派是 `200` + 同一张（幂等），已 `done` 的不会被复用——「重新结算」
  就是再派一张新的，新结果交付时覆盖阶段行。

#### `orchestrator worker missing` 的判定与处置

现象：某个阶段变 `open` 之后，看板上该阶段只有一张 `ready` 的编排任务，长时间没人领；阶段再也
不会自己往前走。

判定（两条都要看）：

1. `GET /v1/workers` 里没有任何 worker 的 `kinds` 同时包含 `orchestrate` 与 `settle`（都声明才两头不卡）；
2. 下面「对账 SQL C」里 `kind=5/6` 的 `ready` 计数只增不减。

处置：

- 起一个声明 `kinds: ["orchestrate","settle"]` 的 worker；kit 侧就是
  `worker.presetByKind` 里带 `orchestrate` 与 `settle` 两条（0.9.0 的默认表已经带了，值指向
  `orchestrator`，部署时改成 Host 上最高层 agent 的 preset id）。
- **不要**手工建平台任务绕过去（平台 400 `platform_kind`，kit 也本地拒）。
- 急用可以先人工建业务任务兜底（阶段白名单内的 kind），把这一段的活推进；编排任务仍在等它的
  持有者，不阻塞业务任务派发。
- 方案 §8.3 要求进程在「没有任何 worker 声明 `orchestrate`/`settle`」时打一条启动 WARN
  `orchestrator worker missing`；该行**尚未在当前二进制里落地**（本卡只改 kit 与文档，不动平台代码），
  所以现在请以上面两条判定为准，别等日志。

#### 对账 SQL（阶段层）

```bash
sqlite3 "${ECHUAN_DATA_DIR:-$HOME/.echuan}/state.db" '<SQL>'
```

状态码：task `status` 1=pending 2=ready 3=in_progress 4=in_review 5=done 6=failed 7=cancelled；
stage `status` 1=pending 2=open 3=done；project `status` 1=open 2=closed；kind 1–4 是业务类型，
5=orchestrate、6=settle。

```sql
-- A. 一个项目同时只能有一个 open 阶段（唯一索引应已保证；出现 >1 行就是 bug）
SELECT project_id, COUNT(*) FROM project_stages WHERE status = 2 GROUP BY project_id HAVING COUNT(*) > 1;

-- B. 当前阶段还有未完成的业务任务（推进前应清零；平台任务不算）
SELECT ps.project_id, ps.ordinal, COUNT(*)
  FROM tasks t JOIN project_stages ps ON ps.id = t.project_stage_id
 WHERE ps.status = 2 AND t.kind NOT IN (5,6) AND t.status IN (1,2,3,4)
 GROUP BY ps.project_id, ps.ordinal;

-- C. 平台任务积压（编排 agent 在忙什么；ready 只增不减 = 没人领）
SELECT kind, status, COUNT(*) FROM tasks WHERE kind IN (5,6) GROUP BY kind, status;

-- D. 阶段动作分布（结算 / 推进 / 回退各做了多少次）
SELECT n.value->>'action' AS action, COUNT(*)
  FROM project_stages ps, json_each(ps.notes_json) n
 WHERE n.value->>'action' IN ('settle','advance','rollback') GROUP BY 1;

-- E. 阶段状态分布 + 「已结算未推进」的滞留阶段
SELECT status, COUNT(*) FROM project_stages GROUP BY 1;
SELECT project_id, stage_key, settled_at FROM project_stages
 WHERE status = 2 AND settled_at IS NOT NULL;

-- F. 结算是否真的落库（抽查最近完成的阶段）
SELECT stage_key, status, decided_by, done_at, substr(handoff_md,1,40) AS handoff_head, issues_json
  FROM project_stages ORDER BY id DESC LIMIT 20;

-- G. 守卫：无阶段任务应为 0；某项目的阶段分布
SELECT COUNT(*) FROM tasks WHERE project_stage_id IS NULL;
SELECT ordinal, status, COUNT(*) FROM project_stages WHERE project_id = ? GROUP BY 1,2;
```

> 阶段动作同时写 `notes_json`（append-only 流水：谁、何时、做了什么、建了哪张任务）。方案 §8.3 里
> `stage entered` / `stage settling` / `stage settled` / `stage advanced` / `stage rolled back` 那几条
> 结构化日志同样尚未在当前二进制落地；排查阶段问题请以 `notes_json`（查询 D）与阶段行为准。

### 2.6 名称口径（`worker_name`）

**是什么**：节点给自己起的**人类可读短名**，随每次心跳作为独立字段上报，落在 `workers.worker_name` 一列
（`migrations/0005_worker_name.sql`：`TEXT NOT NULL DEFAULT ''`，只加列、不回填、不建索引）。它只回答一个问题：
「这活是哪台机器干的」——节点列表 / 详情里的 `worker_name` 是存储值，任务卡上的 `worker_name` 是每次读卡时
从注册表实时 join 出来的同一个值（口径见 `api/openapi.yaml` 的 `GET /v1/tasks`）。

**不是什么**：

- **不是身份**。身份是 `worker_id`（客户端生成、必须自行持久化、平台按它派单与对账）；名称随时可改、可以两台重复
  （平台**不加唯一约束、也不校验**），拿名称当键去 join / 去重会串行。
- **不是 `metadata` 里的 `name`**。`metadata` 是自由 JSON 文档，平台**任何读取路径都不读它**——不解析、不按名寻址、
  也不做「metadata 里没名称就回退读 name」这种兜底。历史客户端在 `metadata` 里写过的 `{"name": …}` 升级后原样留在文档里，
  但它**不会**变成名称，别指望平台去捞。
- **不是可空列**。「未命名」只有一种表示：**空串**。消费方分支一次就够，不用处理 NULL。任务卡上「空串」与「键不出现」
  是两件事：空串 = 持卡节点没命名；键不出现 = 这张卡当前没有持卡者，或者持卡节点的注册行被**带外删除**了
  （手工 `DELETE` / 数据恢复）。`worker_retention` **不会**造成这个状态：清理条件是
  `current_task_id IS NULL`，持卡行永远不会被保留期删掉。

**服务端做什么、不做什么**（`internal/app/v3/worker.go` 的 `Heartbeat` 与 `internal/api/v3_handlers.go`）：

| 环节 | 服务端行为 |
|---|---|
| 长度 | **不校验也不拒绝**：不检查长度（超长照收、不截断、不报错）；空串或省略同样收（204）——那是**清空**，不是 400 |
| 空白 | 写入前**只 trim 一次前后空白**（`strings.TrimSpace`）；内部空格、换行原样保留，**不折叠** |
| 整体替换 | 与 `kinds` / `metadata` 同语义：每次心跳整体覆盖，不做合并 |
| 读取 | 原样搬运存储值：接口层不截断、不折叠、不 trim |

**回退方向 = 名称被清空**：`worker_name` 是普通 `string`（不是指针），「省略」与「空串」等价，而心跳是整体替换——
把某台 host 的 kit 回退到不传这个字段的老版本，它下一轮心跳就会把那台机器的名称清成未命名，**平台不报错**，
只在 `GET /v1/workers` 里悄悄变空。要回退就想清楚这一步，或者接受名称丢失。

**32 码点只在客户端配置层校验**：上限属于 kit 的 `worker.name`（`kit/src/config.ts` 的
`WORKER_NAME_MAX_CODE_POINTS`，启动期 `normalizeWorkerName`）——先 trim 再按**码点**计数，超限**抛 `TypeError` 让配置
解析失败**，不静默截断。服务端没有这条规则（§2.6 上表），所以「kit 拒了一个超长名」和「平台拒了同名」是两件事，
别拿平台回 204 当「名字合法」的证据。

**展示折叠与截断只在前端做一次**：服务端给的是存储原值（可能带换行、可能很长），控制台
（`web/src/features/task-detail/worker-name.ts`，名称显示的唯一实现处）按固定顺序做两件事：

1. 折叠：`\r` / `\n` / `\t`（含连续多个）一律折成一个空格，再去掉首尾空白；折完是空串就是未命名，不渲染名称标记；
2. 截断：按**码点**计，超过 32 个取前 32 个再加单字符省略号 `…`。

顺序不能反（换行也占码点，先截断会少显示一个字）；悬停提示用的是**折叠后、未截断**的全名，所以被 `…` 砍掉的部分
还能看到。**中间层（脚本 / SDK / 网关）不要再截一次**，否则复制出去的名字与库里对不上。本节只定口径，不描述像素，
也不代表界面已验收。

---

## 3. 常见错误码

所有错误响应统一为 `{"code":"...","message":"...","details":[],"request_id":"..."}`，并带 `X-Request-Id`。

| HTTP | `code` | 出现场景 | 处理 |
|---|---|---|---|
| 400 | `invalid_argument` | 请求体字段缺失/类型错/未知字段（严格解码）；枚举非法（`kind`/`status`/`role`/`decision`）；驳回不带 `reason`；心跳缺 `worker_id`；`GET /v1/workers?id=` 的 `id` 为空/纯空白（`details[0].field=id`） | 修正请求；不要重试同一 body |
| 400 | `platform_kind` | 手工建平台任务：`POST /v1/tasks` 的 `kind` 是 `orchestrate` / `settle`（含中文 `编排` / `结算` 与 `"5"` / `"6"`） | 平台类型只由平台在阶段转移时创建；改成本阶段白名单里的业务类型（见 §2.5） |
| 409 | `settle_invalid` | 结算正文不是合法 JSON、缺 `handoff_md`、`issues[]` 结构非法、或 `issues[].stage` 解析不到本项目任一阶段 | 按消息里的说明改正文，用**同一个 `lease_id`** 重交（任务仍是 `in_progress`，别重新领） |
| 409 | `settle_required` / `settle_no_review` | 推进时阶段上还没有结算结果 / 对结算任务调了通用 `decide` | 先派结算并让编排 agent 交结果；结算任务交付即 `done`，不走评审 |
| 409 | `review_not_required` | 对**免审类型**（`flow.kinds[].skipReview: true`，出厂配置里的编排）的卡调了 `decide`——approve / reject 都一样，带不带 `reason` 都一样 | 这张卡不需要审核：它的类型交付即完结。要改结果让对方重交一次；换 decision 或换前端重试都还是这个码（判定顺序：先类型、后 status） |
| 409 | `stage_not_open` / `stage_not_done` / `stage_has_open_cards` / `no_open_stage` / `kind_not_in_stage` | 阶段状态不允许该动作（重复点、并发被抢、回退目标不是 `done`）、本阶段还有未完成业务任务、没有 open 阶段就建任务、kind 不在当前阶段白名单 | 重新读 `GET /v1/stages?project_id=` 与阶段白名单再决定；不要原样重试 |
| 404 | `not_found` | 产品/项目/任务/物料不存在；`GET /v1/workers?id=` 的 id 不在册（从未注册或已被保留期清理）；**未注册的 `/v1` 路径**（V3 已删除的旧路由也走这里） | 查询语义用 404；路径写错就改路径 |
| 409 | `conflict` | 状态冲突：`invalid task transition`（如硬删在跑的卡）、`lease lost`（续租/报告时租约过期或 lease_id 不匹配）、`unfinished`（未结清的项目关闭没带 force）、项目已关闭、claim 时 worker 未注册（message 含「未注册」）或已持卡（message 含「已持卡」） | 重新读取状态再决定；租约丢失就重新领卡，旧结果不能再提交；未注册就先发心跳 |
| 413 | `too_large` | 物料超过 `material_max_bytes` | 缩小物料；不要重试原 body |
| 204 | — | claim 无卡可领；心跳 / 关闭 / 重开 / 删除成功 | 都不是错误 |

补充：

- V3 的 claim / 租约类 409 仍用 `code=conflict`，**具体原因看 `message`**（`lease lost` / `invalid task transition` / `unfinished` / 「未注册」/「已持卡」）。claim 的两种 409 都是 `conflict`：心跳是 upsert（没有「未知 worker」错误路径），在册校验与「一个 Worker 只持一张卡」约束因此都折算成同一种码，客户端按 message 文案区分处置。
- 阶段闸门（§2.5）的 409 **有各自的 code**（`settle_invalid` / `settle_required` / `settle_no_review` / `review_not_required` / `stage_not_open` / `stage_not_done` / `stage_has_open_cards` / `no_open_stage` / `kind_not_in_stage`），按 code 处置即可，不必解析 message。
- 心跳本身只回 204 或 400，**永远不返回 409**。

---

## 4. 观察 Worker 状态

### 4.1 API

**列表**（按 `last_seen` 倒序，无分页游标；`limit` 缺省 100）：

```bash
curl -sS 'http://127.0.0.1:8721/v1/workers?limit=200'
```

```json
{"items":[{"worker_id":"w_holder","worker_name":"build-01","kinds":["dev"],"state":"busy",
           "current_task_id":1,
           "current_work_item_id":"t_01M86JKRMV8YJ56VV89SB481VN",
           "current_lease_id":"l_01M86JKRN3QQRNVQGTEW6CDWFC",
           "last_seen":"2026-11-24T10:46:18.531Z","presence":"active",
           "metadata":{"host":"race-box"}}]}
```

**详情**（`?id=` 存在即走详情：裸对象，不再包 `items`）：

```bash
curl -sS --get --data-urlencode 'id=w_holder' 'http://127.0.0.1:8721/v1/workers'
```

```json
{"worker_id":"w_holder","worker_name":"build-01","kinds":["dev"],"state":"busy",
 "current_task_id":1,"current_work_item_id":"t_01M86JKRMV8YJ56VV89SB481VN",
 "current_lease_id":"l_01M86JKRN3QQRNVQGTEW6CDWFC",
 "last_seen":"2026-11-24T10:46:18.531Z","presence":"active",
 "first_seen":"2026-11-24T10:46:18.523Z","heartbeat_interval_ms":15000,
 "lease_ttl_seconds":90,"metadata":{"host":"race-box"}}
```

字段判读（列表 8–10 个键：空闲行省略 `current_task_id` / `current_lease_id`；详情固定 13 个键，详情 ⊇ 列表）：

| 字段 | 列表 | 详情 | 含义 |
|---|---|---|---|
| `worker_id` | ✓ | ✓ | 客户端生成并持久化的注册 id |
| `worker_name` | ✓ | ✓ | 最近一次心跳上报的节点名称。**键恒在**：未命名给空串（不是缺键，也不是 `null`）；接口层原样返回——不截断、不折叠、不 trim（唯一一次清洗是心跳写入前的 trim）。名称是什么 / 不是什么、回退方向与展示口径见 §2.6 |
| `kinds` | ✓ | ✓ | 最近一次心跳声明的能力清单（按 kind 数值序；不传 `kinds` 等于清空） |
| `state` | ✓ | ✓ | `idle` / `busy`；V3 里由占用推导（claim 置 busy，报告/取消/失败/关闭置 idle），不是心跳里的声明值 |
| `current_task_id` | 持卡时出现 | 总是出现 | 任务内部行 id，历史字段；空闲时为 `null` |
| `current_work_item_id` | ✓ | ✓ | 真正的占用指针，业务标识 `t_...`；空闲时是**显式 `null`** |
| `current_lease_id` | 持卡时出现 | 总是出现 | 当前租约；空闲时为 `null` |
| `last_seen` | ✓ | ✓ | 最近一次成功心跳（UTC，毫秒定宽） |
| `presence` | ✓ | ✓ | 服务端推导的在线态：`active` / `offline`（见下） |
| `first_seen` | — | ✓ | 首次注册时间 |
| `heartbeat_interval_ms` | — | ✓ | 服务端建议的心跳间隔（与 `heartbeat_interval` 同源，缺省 15000） |
| `lease_ttl_seconds` | — | ✓ | claim 实际写入的租约时长（与 `lease_ttl` 同源，缺省 90） |
| `metadata` | ✓ | ✓ | 最近一次心跳上报的 metadata（整体替换，不合并；心跳没报过给 `{}`，不是缺键；脏行退化为 `{}`）。列表与详情同源，同一行同一时刻**逐字节相同**；库里合法但非对象的 JSON（数组 / 字符串 / 数字）原样透传，所以别把它当成一定是对象 |

`presence` 口径：

- 只由服务端推导：`now - last_seen > worker_ttl`（缺省 45s）→ `offline`，否则 `active`；不可解析的 `last_seen` 一律 `offline`；
- 同一次响应内只取一次时钟，同一 `last_seen` 不会落在 TTL 两侧；同一行在列表与详情里得到同一个值；
- 调用方（控制台、脚本、SDK）**不得**再用 `last_seen` 自己算过期——服务端字段缺失或取值非法时按「不是 offline」处理，不要兜底推导。

详情错误路径（`?id=` 这个键**存在**即走进详情，值空不回落成列表）：

| 请求 | 结果 |
|---|---|
| `GET /v1/workers?id=<在册 id>` | `200` + 裸详情对象 |
| `GET /v1/workers?id=` / `?id=%20%20`（空串、纯空白） | `400 invalid_argument`，`details[0].field == "id"` |
| `GET /v1/workers?id=<从未注册 / 已被保留期清理>` | `404 not_found` |
| `GET /v1/workers`（不带 `id`） | `200` + `{"items":[...]}` |

判断某行是否还在，用列表里是否出现这个 `worker_id`（`presence=offline` 只代表心跳过期，不代表行已被删，见 4.2）。

### 4.2 清理规则

后台 `Reclaimer` 每 **30s** 扫一轮（进程启动时先扫一次），同一轮按固定顺序做三件事：

1. **回收过期租约**：`in_progress` 且 `lease_until` 已过期的卡放回 `ready`（尝试次数用尽则 `failed`），并清掉持卡 Worker 的指针；
2. **释放悬空指针**：`current_task_id` 指向的卡已不在 `in_progress`（被取消、失败，或行被硬删）时清空指针——`last_seen` 不动，让该行照常按保留期退休；
3. **按保留期删行**：`current_task_id IS NULL` 且 `last_seen < now - worker_retention` 的 Worker 行连同 `worker_kinds` 一起删除。

因此：

- 持卡 Worker 即使离线也不会被删（`current_task_id` 是唯一的占用记录，先等租约回收 / 报告 / 取消 / 关闭归还指针）；
- 取消、失败、项目 force 关闭在事务里**当场**归还指针，不依赖 sweep；
- 无卡离线 Worker 在保留期到点后的下一轮 sweep 被删除；删除后列表不再含该行；
- 指向已被硬删任务、或指向非 `in_progress` 卡的指针由第 2 步收敛，不会永久残留。

时间线示例（验收脚本用的参数：`worker_ttl=45s`、`worker_retention=46s`、sweep 30s）：最后一次心跳后约 **60s** 该行从列表消失（保留期到点 + 最多一轮 sweep）。

### 4.3 UI

Web 控制台侧栏 **worker**（路由 `#/workers`）展示注册表：页头「N 个忙碌 · M 个空闲 · K 个心跳过期」、节点、状态、当前任务、心跳、元数据、操作。元数据列的数据来自同一次列表响应里的 `metadata`（不额外发请求、不逐行调详情）；该列为空的条件与展示形态见 `design/screens/workers.md`。页面数据来自 `GET /v1/workers`，与 API 同源；**过期只认响应里的 `presence`**：

- `presence=offline`：整行淡底 + 红色心跳徽标 + 「心跳过期」，并计入页头「K 个心跳过期」（忙碌/空闲计数不含过期行）；
- `presence=active`：正常行；
- `presence` 缺失或取值非法：不淡底、不给红徽标、不计数——前端不再有 `last_seen + 阈值` 的客户端兜底。

心跳列显示的相对时长（如 `4m12s 前`）只是文案，不参与过期判定。

### 4.4 SQL 巡检

派卡只看三件事：卡是 `ready`、项目 `open`、依赖全部 `done`。所以「看板有卡、claim 却 204」最常见的原因只有两类：卡还在 `pending`（依赖没结清），或项目已 `closed`。下面两条 SQL 直接粘进 `sqlite3 state.db` 即可（数据目录见 `docs/deploy.md` §3.1）：

```bash
sqlite3 "${ECHUAN_DATA_DIR:-$HOME/.echuan}/state.db" '<SQL>'
```

状态码：task `status` 1=pending 2=ready 3=in_progress 4=in_review 5=done 6=failed 7=cancelled；project `status` 1=open 2=closed；`kind` 1=requirement 2=design 3=breakdown 4=dev。

**SQL A：停在 pending（依赖未结清）的卡**

```sql
SELECT t.task_id, p.project_id, t.kind, t.title
  FROM tasks t JOIN projects p ON p.id = t.project_id
 WHERE t.status = 1
 ORDER BY p.project_id, t.id;
```

用途：这些卡任何 claim 都看不到。逐条看它的依赖什么时候结清——正常路径是把上游卡推进到 `done`。

**SQL B：已 ready 但依赖还没 done 的卡**

```sql
SELECT t.task_id, p.project_id, dep.task_id AS waiting_on, dep.status AS waiting_status
  FROM tasks t
  JOIN projects p ON p.id = t.project_id
  JOIN task_deps d ON d.task_id = t.id
  JOIN tasks dep ON dep.id = d.depends_on_task_id
 WHERE t.status = 2 AND dep.status <> 5
 ORDER BY p.project_id, t.id;
```

用途：`waiting_on` / `waiting_status` 指出在等哪张卡、它到哪一步了。这是审批后的正常中间态，不是故障。

处理：推进 `waiting_on`（派发 / 报告 / 验收），不要手工改下游卡的状态；B 为空而 claim 仍 204 时，再看项目状态（`closed` 不派卡）和注册表的 `current_work_item_id`（是否还持有旧卡）。

---

## 5. 验收脚本

```bash
bash scripts/e2e-worker.sh   # 或 make e2e
```

- 每次新建临时目录（`TMPDIR`，默认 `/tmp`）+ 随机高位端口 + 独立 YAML 配置，不触碰 `~/.echuan` 或仓库内数据；空数据目录启动会自动跑迁移并生成 `state.db`；
- **脚本已按阶段模型（0.9.0）重写，覆盖成立**：9 步、每步恰好一条 `PASS 【<步骤号> <段名>】`，结尾按「九步 × 恰好一条」自查（缺一条 / 多一条 / 漏打 PASS 行都非 0 退出），实测 `PASS` 行数 = 9。六段：两 worker / 编排任务 / 结算 / 推进 / 回退 / 既有断言。
- 逐条覆盖：
  1. 临时环境：空数据目录一键启动（自动迁移）、`/healthz` `/readyz` `/version`；`/v1/flow` 按 scheme 3 给出 `kinds[]`（平台类型带 `platform:true`）与 `stages[]` 两段；
  2. 产品与项目：建项**物化阶段行**（首个 `open`、其余 `pending`）并且**只建一张平台编排任务**——建项不再是「不建卡」，而是「只建平台卡、不建业务卡」；未注册 `/v1` 路径 404、参数错误 400；
  3. **两 worker**：业务 worker（4 个业务 kind）与编排 worker（`orchestrate` / `settle`）分别注册；未注册的 claim 409；**未声明 kind 的 claim 一律 204**（派单隔离）；
  4. **编排任务**：业务 worker 领 `orchestrate` → `204` 且卡仍 `ready` 无属主；声明了的领到 → 报告 → 人验收；平台类型不可手工建（`400 platform_kind`）；
  5. **结算**：业务卡闭环（报告 → 驳回 → attempt 递增 → 验收）；有未完成业务卡时结算 `409 stage_has_open_cards`；派结算 201 / 重派 200 复用同一张；交非法 JSON 或非法阶段归属 `409 settle_invalid` 且任务仍 `in_progress`、租约还在、可重交；合法 JSON 落在阶段行（`handoff_md` / `issues` / `settled_at`）；结算不进评审（`decide` → `409 settle_no_review`、不写 `gate_decisions`）；
  6. **推进**：未结算 `409 settle_required`；推进成功 → 本阶段 `done`、下一阶段 `open` 并新建编排任务；重复推进 `409 stage_not_open`；末阶段 `next_stage=null`；无 open 阶段建卡 `409 no_open_stage`；每个阶段的白名单各自生效；
  7. **回退**：目标 `done` → `open`、下游到过的 → `pending`、新建回退编排任务（正文带理由与目标阶段的问题清单）、历史卡不变；重复回退与非 `done` 目标 `409 stage_not_done`；
  8. 既有断言 · 租约与派单：显式续租 `lease_until` 递增且 `lease_id` 不变、错误 lease `409 lease lost`、持卡心跳不归还占用、`GET /v1/workers?id=` 的 `lease_ttl_seconds` 与配置同源；未注册 409；持卡时再 claim `409`「已持卡」且排队卡未被改动；依赖未满足领不到、满足后领到；
  9. 既有断言 · 重启、关闭与保留期：重启后注册表 / 任务 / 阶段行仍在；未结清项目关闭 `409 unfinished`、`force` 关闭当场取消持卡卡并**归还指针**；无卡 worker 在册；保留期前不删、超过 `worker_retention` 且一轮 sweep 后两行都从注册表消失，并核对服务日志里的 `pruned stale workers`。
- **未覆盖（脚本侧已知缺口，按层归属）**：
  - 列表 `presence` 推导与 `GET /v1/workers?id=` 的 `404` 语义尚未进脚本，对应位置仍以 `TODO(issue #165)` 标注（服务端契约已落地，见 §4.1；详情其余字段由 `internal/api/v3_worker_detail_test.go` 覆盖）；
  - 「只派 open 阶段的任务」不在脚本里硬造：状态机不允许构造「open 阶段带着 `ready` 业务卡被推进或回退」的可观测组合，该过滤由 `internal/store/v3` 的派单用例覆盖；
  - 结算 / 推进的事务注入失败回滚由 Go 侧单测注入，脚本写不了从 HTTP 面注入的用例。
- 任一步失败会打印步骤名、HTTP 状态码、响应体、临时目录和服务日志尾部，便于定位；
- 完整跑一轮约 70s（其中约 60s 用于等保留期 + 一轮 sweep）；
- 依赖 `bash` / `go` / `jq` / `curl`；随机端口的占用检测用 bash 的 `/dev/tcp`（镜像里的 `lsof` 是 busybox 兼容层，`-iTCP/-sTCP` 过滤参数无效，会恒判「占用」）。

脚本把 `worker_retention` 设为 `46s`（而不是更小的值），原因见第 1 节：保留期从 `last_seen` 起算，必须大于 `worker_ttl` 才能先观察到「离线仍在册」、再观察到清理。

---

## 6. 发布说明：行为变化（worker 注册表契约收敛）

本节是本次发版面向 Worker 运维与集成方的**已上线行为变化**（服务端已合入，控制台与工具包已同步）。
所有条目都能用 §4.1 的 curl 复现，无需看实现。

### R1 · 45–90s 没心跳的节点由「在线」变成「过期」

- **以前**：`GET /v1/workers` 不返回在线态，谁会过期由调用方各算一套（控制台按 `last_seen` + 固定 90s 阈值）。
- **现在**：列表每一项与 `GET /v1/workers?id=` 都返回服务端推导的 `presence`（`active` / `offline`），判据是
  `now - last_seen > worker_ttl`（缺省 45s，严格大于：恰好 45s 仍算 `active`）。所以最后一次成功心跳**超过 45s**
  该节点就报 `offline`，控制台整行淡底 + 红色「心跳过期」徽标并计入页头「K 个心跳过期」。
- **影响面**：任何按「90s 才算过期」写的看板/告警/脚本，现在会**更早**看到过期（45s–90s 区间由「在线」翻成「过期」）；
  这不是节点掉线，而是口径统一到服务端的 `worker_ttl`。
- **处置**：要调整窗口，改 `worker_ttl`（必须严格小于 `worker_retention`），不要在前端/脚本里另设阈值；
  只认 `presence`，不要再用 `last_seen` 自己算。`presence=offline` 不等于行已删除（删除仍按 `worker_retention`，见 §4.2）。
- **可复现**：心跳一次后等待，`GET /v1/workers?id=<id>` 的 `presence` 在 `worker_ttl` 前后由 `active` 翻 `offline`。

### R2 · claim 对未注册的 `worker_id` 新增 409，恢复动作 = 先发一次心跳

- **以前**：`POST /v1/tasks/claim` 只看队列，`worker_id` 写错/被清理也能一直拿到 204「无活」。
- **现在**：领卡前先查注册表，`worker_id` 未注册（从未心跳，或已过 `worker_retention` 被清理）直接
  `409 conflict`，message 为 `worker "<id>" 未注册，请先发一次心跳`；队列空时同样是 409（不是 204）。
- **恢复动作**：`POST /v1/workers/heartbeat`（心跳即注册，204 空体）→ 再 `POST /v1/tasks/claim`。
  工具包插件在每轮心跳里自动重注册，所以宿主侧只需等下一轮心跳成功（首轮延迟 5s），不要并发硬重试 claim。
- **影响面**：绕过心跳直接调 claim 的脚本/巡检/压测会从「拿不到卡」变成「409」；把 409 当 500 重试的调用方会做无用功。
- **可复现**：`curl -X POST -d '{"worker_id":"w_ghost","kind":"dev"}' .../v1/tasks/claim` → 409「未注册」；
  同一 id 先 `heartbeat` 再 claim → 200（队列里有卡）或 204（队列空）。
- **关联**：一个 Worker 同时只持一张卡，已持卡再 claim 同样是 `409 conflict`（message 含「已持卡」），恢复动作是
  先上报交付或等租约过期。

---

## 7. A2 名称落地清单（跨仓：三台 host 各写一次）

平台侧已经能收、能存、能返回名称（契约见 `api/openapi.yaml`，实现见 §2.6），但**平台不知道谁叫什么**：名字由每台
host 上的 agent 插件（`@casper-mars/dsh-echuan`，下称 kit）在心跳里上报。所以「节点有名字」的完成标志是：
三台 host 都写了 `worker.name`、都重启过一次、覆盖率读数是 `3 / 3`。

本节只出**清单**：不在本仓改任何跨仓代码或配置。

### 7.1 三件事的版本与顺序（顺序写死，倒过来做会白干）

1. **平台先升**（本仓）：服务端能收 `worker_name`、落到 `workers.worker_name`、并在 `GET /v1/workers` 与
   `GET /v1/tasks` 返回它。**平台没升而 host 先换新 kit** 的代价很大：请求体是严格解码的，未知键 `worker_name` 是 **400**，
   而新 kit **每次心跳恒发**这个键 —— 表现就是心跳全线 400、节点从注册表掉线、之后 claim 409「未注册」。
2. **kit 到位**：`@casper-mars/dsh-echuan` 侧已经合入 `worker.name`（`kit/src/config.ts`：启动期 trim + 32 码点校验，
   心跳恒发 `worker_name`，未命名发空串），随下一个 kit 版本发布。**判据是 host 上实际装的副本，不是本仓源码**：
   `~/.dsh/profiles/<profile>/node_modules/@casper-mars/dsh-echuan/package.json` 的版本 + 它的 `lib/` 里有没有这个键。
   老版本没有该键时，写进配置是无效写入（能否被 schema 拒取决于那一版，别依赖它报错）。
3. **各 host 写配置**：把该 host 的 kit 依赖升级到含该键的版本 → 在**你现有 echuan 条目所在的那层 patch** 里写 `worker.name` → 重启 → 按 §7.3 验。

两处 pin 点（每台 host 各有一份，都在 host 上，不在本仓）：

| 东西 | 位置 | 形态 |
|---|---|---|
| kit 版本 | `~/.dsh/profiles/<profile>/package.json` 的 `dependencies["@casper-mars/dsh-echuan"]` | **精确版本**：插件管理器用 `saveExact` 写入，形如 `<含该键的版本>`（三段数字，不带 `^` / `~` 前缀）；同目录 `pnpm-lock.yaml` 是实际安装的副本 |
| 名称 | patch 层里 `- id: echuan` 条目的 `config.worker.name`，两层都合法：**profile 级** `~/.dsh/profiles/<profile>/cordis.patch.yml`（kit/README.md 教的写法）或 **home 级** `~/.dsh/cordis.patch.yml`（在 profile 层之后应用，压过它） | 非空字符串，见 §7.2 |

> ⚠️ 两条一起看，配错就在这里：
>
> 1. **patch 条目是 tweak 层：替换该条目的整份 `config`，不是深合并**，所以要把**要保留的字段一起重述**，漏掉的回落 kit 默认值；
> 2. **层级照抄 kit 的 schema**（`kit/src/config.ts`，完整例子见 `kit/README.md` 的配置段）：
>    顶层是 `baseUrl` / `actor` / `requestTimeoutMs` / `exclude` / `worker`；`worker` 下面才是
>    `name` / `presetByKind` / `poll.enable` / `sessionKey` / `metadata`。**把 `presetByKind` 写在 `config:` 顶层是未知键**，
>    后果正是「加了个名字，结果 preset 路由被清回默认表」。
>
> 还有一层容易漏：**同一个 id 的条目在哪一层，就在哪一层写**。profile 级写过 `- id: echuan` 的 `config`，home 级再写一份会
> **整份替换**掉它（反之亦然）——不要在两层各写半份，否则你重述的那半份会被另一层盖掉。你现有 echuan 条目在哪一层就写哪一层。

### 7.2 三台 host：键与值形态

键是同一个，值每台不同（各写自己的）：

| host | 配置位置 | 键 | 值形态 |
|---|---|---|---|
| host-a | profile 级 `~/.dsh/profiles/<profile>/cordis.patch.yml`，或 home 级 `~/.dsh/cordis.patch.yml`（**写在你现有 echuan 条目的那一层**，见 §7.1 的 ⚠️） | `- id: echuan` → `config.worker.name` | 这台 host 的稳定短名（示例 `host-a`） |
| host-b | 同上 | 同上 | 同上（示例 `host-b`） |
| host-c | 同上 | 同上 | 同上（示例 `host-c`） |

`host-a` / `host-b` / `host-c` 是占位：真实主机名不进这份手册，也不进平台（名称是人给的短名，不是机器名堆栈）。

每台 host 的形状（示例以 host-a 为例）：

```yaml
# <现有 echuan 条目所在的那一层>/cordis.patch.yml —— 每台 host 一份，只有 name 不同
- id: echuan
  config:
    # ── 顶层（config 直属）：这几个都是 kit schema 的顶层键 ──
    baseUrl: http://127.0.0.1:8721   # 平台地址；端口以你启动用的配置 listen 为准（样例 8721；不写 listen 才回落 8720）
    actor: agent:echuan
    requestTimeoutMs: 35000
    exclude: []                      # 不注册的工具名：顶层，不在 worker 下
    # ── worker 下：名称与角色路由都在这一层 ──
    worker:
      name: host-a                   # ← 本卡要加的就是这一行
      poll:
        enable: true
      presetByKind:                  # ← 重述现有配置：patch 替换整份 config，漏了会回落默认表
        requirement: pm              # 下面是 kit 的默认表；这台 host 改过哪些就照它的现配置抄
        design: cto
        breakdown: cto
        dev: dev-leader
        orchestrate: orchestrator
        settle: orchestrator
      # sessionKey / metadata 也在 worker 下，按这台 host 的现配置抄
      # 键即本 worker 声明的类型 name（心跳上报的 kinds），不单独配置 kinds
```

值形态四条（都是约定，平台一条都不校验）：

- **非空字符串**：空串 = 未命名，等于没配；
- **不带前后空白**：服务端会 trim 一次，但别依赖（日志/对账里会多一层「看着不一样」）；
- **≤32 码点**：kit 启动期校验（trim 后按码点计），超了**启动失败**、不截断（平台侧不拦，也没有第二道长度校验）；
- **同集群内唯一**：平台不加唯一约束，两台重名**不报错**，覆盖率里两条都算「已命名」——重名只有人看得出来。

### 7.3 每台 host 写完怎么验（三条都过才算成）

下面所有命令都从 `$ECHUAN_URL` 取地址，**端口以你启动时用的配置文件里的 `listen` 为准**：

- **标准 compose 部署**：宿主 `127.0.0.1:8721` → 容器内 `127.0.0.1:8720`
  （`docker-compose.yml` 的 `127.0.0.1:${ECHUAN_PORT:-8721}:8720`，见 `docs/deploy.md` §1），从宿主看就是 `:8721`；
- **裸机直接跑二进制**：看 `-config` 那份 YAML。仓库样例 `configs/echuan.yaml` 写的是 `listen: "127.0.0.1:8721"`，
  README 正是用它启动的，所以多半也是 `:8721`；只有**不写** `listen` 时才回落到内置默认 `127.0.0.1:8720`
  （本手册 §1 表格「默认值」列）。拿不准就直接看配置：`grep -n '^listen:' <你的配置文件>`。

> **环境变量会压过 YAML**（§1 的优先级：`ECHUAN_*` > YAML > 内置默认）：如果启动环境里设了 `ECHUAN_LISTEN`，
> 上面 `grep` 看到的 `listen` 就不是生效值。先自查 `echo $ECHUAN_LISTEN`（空 = 没设），有值就以它为准。

```bash
ECHUAN_URL=http://127.0.0.1:8721     # compose 宿主端口，也等于 configs/echuan.yaml 里的 listen
# ECHUAN_URL=http://127.0.0.1:8720   # 仅当你的配置文件没写 listen（回落到内置默认 8720）时才用它
```

1. **patch 真的被读到了**：进程启动 stderr 里没有「patch 指定的条目不存在」之类的警告。id 拼错**不会**让启动失败，
   只在 stderr 打一行，然后照常启动、名称照常为空——这是最容易误判成「配置生效了」的情况。反过来，如果启不来，
   先看 `worker.name` 是不是超了 32 码点（kit 抛 `TypeError`，文案里回显前 32 码点）；
2. **平台侧读到了名字**（先确认这个 `worker_id` 是这台 host 的，`worker_id` 由客户端生成，不要猜）：
   ```bash
   curl -sS --get --data-urlencode 'id=w_<host>' "$ECHUAN_URL/v1/workers" | jq -r '.worker_name'
   ```
   期望输出 = 配置里写的那串名字；
3. **覆盖率涨了**：跑 §7.4 第一条命令，「已命名」比改之前多一。

> 名字只在下一次心跳**成功**之后出现（kit 首轮心跳约 5s 起）。刚改完看不到名字，先确认心跳打成功了，再怀疑配置。

### 7.4 覆盖率怎么读（已命名 host 数 / 总数）

「覆盖率」= 当前注册表里**有名字的行数 / 总行数**。命令里的 `$ECHUAN_URL` 就是 §7.3 定的那个变量
（compose 宿主端口与 `configs/echuan.yaml` 的 `listen` 都是 `:8721`）。两个口径，挑一个：

**A. 走接口**（推荐；不碰数据目录，离线行也照数）

```bash
curl -sS "$ECHUAN_URL/v1/workers?limit=200" \
  | jq -r '.items | "已命名 \(([.[]|select(.worker_name!="")]|length)) / 总数 \(length)"'
```

逐行看谁还空着（`(未命名)` 的就是 §7.2 还没写或没生效的那台）：

```bash
curl -sS "$ECHUAN_URL/v1/workers?limit=200" \
  | jq -r '.items[] | "\(.worker_id)\t\(if .worker_name=="" then "(未命名)" else .worker_name end)\t\(.presence)"'
```

只看在线行（滚动期用它，离线行会让分母虚高）：

```bash
curl -sS "$ECHUAN_URL/v1/workers?limit=200" \
  | jq -r '.items | [.[]|select(.presence=="active")] as $on
           | "已命名 \([$on[]|select(.worker_name!="")]|length) / 在线总数 \($on|length)"'
```

**B. 读库**（巡检脚本 / 平台没起时用；`sqlite3` 已在运维镜像里）

先把数据目录指到你**实际用的那个**：compose 部署是 `docs/deploy.md` 的 `$HOME/echuan-v2-data`
（**不是**内置默认 `$HOME/.echuan`），裸机是你配置里 `data_dir` 的值。不先 export 就会让 `sqlite3` 在错的位置
新建一个空库，然后报 `no such table: workers`——看着像表丢了，其实读错目录了。

```bash
# export ECHUAN_DATA_DIR=$HOME/echuan-v2-data    # ← 先改成你实际的数据目录（裸机看配置里的 data_dir）
sqlite3 "${ECHUAN_DATA_DIR:-$HOME/.echuan}/state.db" \
  "SELECT COALESCE(SUM(worker_name <> ''),0) || ' / ' || COUNT(*) FROM workers;"
```

三个口径提醒，读数字前先看：

- **分母是当前注册表的行数**，不是历史 host 数：离线且不持卡的节点过了 `worker_retention` 会被删（§4.2），
  一台长期不心跳的 host 会让分母变小、覆盖率虚高——所以有「只看在线行」那条；
- **列表一页缺省 100 行**（`limit` 缺省 100）：host 多于 100 台时 A 的三个读数只数一页，调大 `limit` 或用 B；
- **分母含重名行**：两台同名各算一行，平台不做唯一约束；
- **B 只适合停机态**：平台在运行时，外部 `sqlite3` 读同一个 WAL 库可能拿到旧快照（实测出现过接口一百多行、库里只有
  几行的偏差），要实时口径就用 A；B 的数字与 A 差得多时，先确认是不是这个原因，别急着判定数据丢了。

### 7.5 已知缺口

- **界面未验收**：控制台侧的名称显示已落地（`web/src/features/task-detail/worker-name.ts`，折叠 + 32 码点截断 +
  `…`，悬停给折叠后全名），但本手册只定口径、不描述像素，也不构成「界面已验证」的结论；
- **存量行不回填**：迁移只加列（`migrations/0005_worker_name.sql`，`NOT NULL DEFAULT ''`，不回填、不建索引），
  历史 host 不写配置就一直是空串——这也是为什么覆盖率基线里有名字的只有新写配置的那几台；
- **重名无告警**：名称没有唯一约束，也没有「两台同名」的提示；要发现重复只能人看 §7.4 的逐行清单。
