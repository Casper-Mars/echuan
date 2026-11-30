# 上线切换 runbook：阶段层（issue #195）

> **本文只出清单，不执行切换。** 目标是把「阶段实体 + 编排 agent」这一版（迁移 0004 / 配置 v3 /
> kit 0.9.0）从当前线上版本切过去，并且把「能不能退、怎么退」写死。
>
> 口径来源：`docs/tech/flow-stage-refactor-195.md` §9（部署/回滚/兼容）、§8.3–8.4（日志与对账 SQL）、
> §10.2（风险 R1/R2）；`docs/worker-ops.md` §2.5（编排 agent 与阶段推进）；`migrations/0004_stage_layer.sql`；
> `configs/echuan.yaml` / `configs/echuan.container.yaml`；`scripts/backup.sh` / `scripts/restore.sh`。

## 0. 怎么读这份清单

每条步骤都带标注，只有两种：

- **【已本地验证】** 在验证环境里真跑过：给出命令 + 退出码 + 关键输出行；
- **【待上线执行】** 只能在部署宿主上做：给出这一步为什么本地验不了。

验证环境（2026-11-30）：分支 `task/t_01M8N30QX4Q1TXM1RH4W7G65WX`，基线 `origin/feature/echuan-3`
@ `e96565a0c3c6`；Go 1.27.4（`go.mod` 要求 1.26.1）；一律 **临时数据目录 + 随机高位端口**，
不碰任何既有库/容器。本机**没有部署态**：没有 sqlite3 CLI，没有升级前的旧镜像（旧二进制只能从
`main` 现场构建），也没有 dsh Host 侧的 preset。因此涉及 compose / 容器 / 真实数据目录 / Host
preset 的动作一律**待上线执行**。

## 1. 切换前必须确认的六件事

| # | 事实 | 后果（写死，不要现场再论证） |
|---|---|---|
| 1 | **清库是必须的一步**，不是可选 | 新 schema 下旧任务 `project_stage_id` 全为 NULL，不参与任何阶段、也永远领不到（claim 要求所属阶段 open）。留着只会让看板出现僵尸任务（方案 §4.5 / §9.2） |
| 2 | **迁移 0004 没有 down SQL** | `tasks.kind_parallel` 被 DROP、`ux_tasks_open_per_kind` 被删列索引，删列不可逆；「就地降级」这条路不存在（`migrations/0004_stage_layer.sql:18`、`migrations/README.md:28`） |
| 3 | **没有快照就没有回滚** | 清库那一刻旧数据就没了；回滚凭据只有步骤 2 的库快照一条（方案 §9.3 / §9.4） |
| 4 | **kit 必须先升**（0.8.0 → 0.9.0） | kit 0.8.0 打新平台是**静默**错的：它把阶段名当任务类型名渲染，不报错、不崩，只是显示错；窗口期 ≤ 1 个工作日（方案 §10.2 R2） |
| 5 | **必须有一个声明 `orchestrate` + `settle` 的 worker** | 缺了它，阶段进入后只有一张 ready 的编排任务，阶段永远不往前（方案 §10.2 R1，本方案唯一单点） |
| 6 | `presetByKind` 里的 `orchestrator` **是占位**，上线前必须换成真实 preset id | 解析不到 preset 时 kit 只 warn 一条、跳过本轮，表现为「编排任务一直没人领」——同样是静默的 |

## 2. 步骤 0：准备（构建 + 给现网镜像留 tag）

```bash
cd <repo>
# 1) 先给正在跑的镜像留一个可回退的 tag（构建新镜像前做，否则新 tag 会覆盖 echuan:local）
docker tag echuan:local echuan:pre-195

# 2) 构建新版本（VERSION 来自 git describe，务必构建在切换的那个 commit 上）
make docker-build
docker tag echuan:local echuan:195-$(git rev-parse --short HEAD)
docker images | grep echuan
```

**【待上线执行】**：需要 Docker daemon 上的现网镜像与真实构建缓存；本机不构建发布镜像（也不该
在验证环境里产生 `echuan:*` tag）。

## 3. 步骤 1：停机

```bash
docker compose stop echuan
docker compose ps          # 期望：echuan 已不在运行列表
```

**【待上线执行】**：会停掉现网实例（有短暂不可用窗口），本地不执行。

## 4. 步骤 2：备份在前（唯一回滚凭据）

```bash
cd <repo>
# 注意：backup.sh 的 ECHUAN_CONTAINER_NAME 默认是 echuan-v2（backup.sh:59），而 compose 里容器名默认是 echuan
# （docker-compose.yml: container_name: ${ECHUAN_CONTAINER_NAME:-echuan}），宿主机没有 sqlite3 时
# 回退路径靠它找容器，所以必须显式传。
ECHUAN_DATA_DIR=~/echuan-v2-data ECHUAN_CONTAINER_NAME=echuan scripts/backup.sh
echo "backup exit=$?"

# 产物核对：目录 + manifest + 快照校验和
ls -l "$HOME/echuan-v2-backups" | tail -3
cat "$HOME/echuan-v2-backups/echuan-<YYYYmmdd-HHMMSS>/manifest.txt"
```

期望：退出码 0；输出里有 `integrity_check = ok`；`manifest.txt` 里 `state_db_sha256`、
`state_db_bytes`、`objects_files` 非空；末行 `BACKUP_DIR=...`。

- **【待上线执行：脚本本体】** 本机没有 sqlite3 CLI，也没有 compose 起的 `echuan-v2` 容器；
  唯一在跑的容器叫 `echuan`（现网实例）——用它跑脚本会往真实部署的 `/data` 写临时快照文件，
  属于碰既有库，按约束不做。实测前置条件闸门是有效的：
  `ECHUAN_DATA_DIR=<临时目录> bash scripts/backup.sh` → **退出码 1**，输出
  `[backup] ERROR: 宿主机没有 sqlite3，且容器 echuan-v2 未运行；无法生成快照`。
  额外观察：这条错误路径会**留下一个空的备份目录**（`fail()` 不触发清理，只有 ERR trap 才清），
  上线时看到空目录要先删掉再重跑，别把它当成一次成功备份。
- **【已本地验证：快照机制】** `VACUUM INTO`（只读连接）+ `PRAGMA integrity_check` 的组合在
  临时库上可用：`snap <src> <dst>` → 退出码 0，输出 `integrity_check = ok`；快照内的
  `projects` / `project_stages` 行数与源库一致（1/1）——即快照是事务一致的完整副本。
  （这一步用一次性小程序复刻 `backup.sh` 的快照动作，脚本本身仍未在部署态跑过。）

## 5. 步骤 3：清库

```bash
docker compose stop echuan                     # 确保进程已停，SQLite 不会被并发打开
ls -l ~/echuan-v2-data/                        # 期望：state.db / state.db-wal / state.db-shm / objects/ / tmp/
# 非优雅停机会留下 -wal/-shm（见 9.3）：三个一起删，别只删 state.db 把旧日志留在目录里
rm -f ~/echuan-v2-data/state.db ~/echuan-v2-data/state.db-wal ~/echuan-v2-data/state.db-shm
# 目录里若还有 state.db-journal（回滚日志模式残留）也一并删：rm -f ~/echuan-v2-data/state.db-journal

# objects/ 是可选项：库清空后素材元数据没了，对象文件成为孤儿（方案 §10.5）
# 只在确认不要旧素材时执行：
# rm -rf ~/echuan-v2-data/objects/*

ls ~/echuan-v2-data/                           # 期望：state.db / -wal / -shm 都不存在
```

- **`scripts/reset-data.sh` 在仓库里不存在**：`ls scripts/` 只有 `backup.sh` / `e2e-worker.sh` /
  `restore.sh`。方案 §4.5 / §9.2 / §10.5 三处提到的 reset 脚本没有落地，**删 `state.db` 是唯一
  可用路径**（要连 objects 一起清就手工删，见上）。
  【已本地验证：`ls scripts` → 退出码 0，输出三支脚本，无 reset-data.sh】
- **0004 无 down SQL 的含义**：这一版对 `tasks` 是 `ALTER TABLE ADD COLUMN project_stage_id` +
  `DROP INDEX ux_tasks_open_per_kind` + `ALTER TABLE tasks DROP COLUMN kind_parallel`。
  删列不可逆，文件里写死「回滚 = 回到旧镜像 + 升级前的库快照」。
  【已本地验证：`grep -rn 'down SQL' migrations/` → 退出码 0，命中 `0004_stage_layer.sql:18`
  「回滚：**不写 down SQL**」与 `migrations/README.md:28`】
- **无快照即不可回滚**（不可逆点，写死）：清库前必须确认步骤 2 的 `BACKUP_DIR` 存在、`state.db`
  快照非空、`integrity_check = ok`；任何一条不成立就**停在这里**，不要清库。
- **【已本地验证：清库后的库形状】** 删 `state.db` → 重启 → 迁移从零跑完：
  `PRAGMA user_version` = `4`；`projects` = 0，`project_stages` = 0，`tasks` = 0；
  `GET /v1/flow` 仍 `scheme=3`；启动日志按 1→4 依次 `migration applied`，收尾
  `{"msg":"database ready","schema_version":4}`。

## 6. 步骤 4：配置 v3 检查点

切换前逐项对一遍（`configs/echuan.yaml` 给宿主直跑，`configs/echuan.container.yaml` 是被 compose
只读挂进 `/etc/echuan/echuan.yaml` 的那份——**两份都要改**，只改一份会出现「宿主对、容器错」）：

| 检查点 | 判据 | 依据 |
|---|---|---|
| 两个数组都在 | `flow.kinds[]` 与 `flow.stages[]` 非空 | R1 |
| 类型 id | 业务类型 id 正整数、唯一、**不得用 5/6**（5=orchestrate、6=settle 是平台保留） | R2 |
| 类型名 | `name` 1–32 字符、kinds 内唯一，不得叫 `orchestrate`/`settle`；声明 id 1–4 必须沿用内置名 | R3 / R6 |
| 阶段白名单 | `stages[].kinds` 非空、只写业务 kind name、**一个类型只能属于一个阶段**、每个类型至少被一个阶段引用 | R9 / R10 / R11 |
| 收尾阶段 | `closing: true` 至多一个且排在最后 | R12 |
| 未知字段 | `flow` 段只认 `kinds`、`stages`；子项未知字段直接拒绝 | R13 / R14 |
| v2 残留 | `derive` / `open_cards` / `title` / `task` / `flow.auto` / `flow.default_description` 全部删掉 | R13 / R14 |
| kit 侧 preset | `presetByKind` 里 `orchestrate` / `settle` 两条的值改成 Host 上真实存在的最高层 preset id | `kit/src/config.ts:51-52`、`kit/README.md:103` |

- **【已本地验证：v2 配置必然启动失败】** 把带 `derive` 的 v2 配置喂给新二进制 → **退出码 1**，报错原文：
  `echuan: <path>/v2.yaml:6: flow.stages[1].derive: 该字段在配置 v3 中已删除 (R13)。配置 v3 把「任务类型」与
  「阶段」拆成两个数组：…（对照说明见 docs/tech/flow-config-v3-195.md）`；且失败发生在迁移之前
  （`data_dir` 里没有生成 `state.db`）——配置错误不会留下半个库。
- **【已本地验证：`orchestrator` 是占位】** `grep -n "orchestrate: 'orchestrator'" kit/src/config.ts` →
  退出码 0，命中 `kit/src/config.ts:51`（`:50` 是上面那行注释，值在 `:51`/`:52`）；`kit/README.md:103` 写明「本仓库默认表写的是 `orchestrator`，
  那是占位语义：部署时改成真实存在的 preset id」，且 `kit/src/config.ts:42-43` 说明解析不到的 preset
  「只 warn 一条、本轮跳过」——所以**没改的后果是静默的**。
- **【待上线执行：preset 替换本身】** 需要一个真实存在的 dsh Host preset id；本机没有部署态 Host，
  也没有 `orchestrator` 之外的 preset 可指。
- 配置生效自检（起服后立刻做，见步骤 6 第 3 条）：`GET /v1/flow` 返回 `scheme=3`、`kinds[]` 里
  `orchestrate`/`settle` 带 `platform: true`、`stages[]` 数量与顺序等于配置文件。

## 7. 步骤 5：启动顺序（先 kit 再平台，worker 早于平台）

```text
1. 升 kit 0.9.0（Host 侧换包）           ← 先做
2. 改 presetByKind 两条 → 真实 preset id  ← 先做（否则编排任务没人领）
3. 起编排 agent 的 worker（kinds 含 orchestrate + settle，心跳 204）
4. 起新平台镜像（空库上跑 0004）
5. 首次冒烟（步骤 6）
```

```bash
# 3) 编排 worker 心跳（worker_id 客户端生成并持久化；204 空体，注册结果只能回查）
curl -sS -o /dev/null -w 'heartbeat -> %{http_code}\n' -X POST http://127.0.0.1:8721/v1/workers/heartbeat \
  -H 'Content-Type: application/json' -H 'X-Actor: agent:orchestrator' \
  -d '{"worker_id":"w_orch_01","kinds":["orchestrate","settle"]}'

# 4) 起平台
docker compose up -d
curl -fsS http://127.0.0.1:8721/readyz
```

为什么顺序不能反：kit 0.8.0 + 新平台是**静默**错（阶段名被当任务类型名渲染），窗口期 ≤1 工作日；
反过来 kit 0.9.0 + 旧平台是安全的（只读降级，缺 kinds 时渲染降级），所以「先 kit」不会把自己卡死。

- **【已本地验证：心跳与 kinds 语义】** `POST /v1/workers/heartbeat` 带
  `{"kinds":["orchestrate","settle"]}` → **204**（空体）；随后 `GET /v1/workers` 里该行的
  `kinds` 为 `["orchestrate","settle"]`（按数值序返回）。
- **【待上线执行】**：需要真实 Host（kit 0.9.0 包 + 真实 preset id）与部署态 worker；本机无 dsh Host 侧。
  日志侧的 `orchestrator worker missing` 也**不能用来判定**（见 §11 缺口 1），必须用
  `GET /v1/workers` 的 kinds + 对账 SQL C。

## 8. 步骤 6：冒烟（逐条给命令与期望）

统一约定：`BASE=http://127.0.0.1:8721`；写操作用的 `X-Actor` 不能以 `agent:` 开头（本清单用 `smoke`）。

### 6.1 全链路脚本

```bash
make e2e                    # = bash scripts/e2e-worker.sh
echo "exit=$?"
```

期望：**退出码 0**，输出九段 `PASS 【n/9 …】`，结尾 `全部 9 步通过（PASS 行数 9 = 9 步，六段自查见上）`。
脚本自己起临时目录 + 随机端口 + 空库，不碰 `~/.echuan`；一轮约 1 分 40 秒（含等保留期 46s + 一轮 sweep）。
**【已本地验证】**：退出码 0，九步 PASS（步骤名：临时环境 / 建项与阶段行 / 两 worker / 编排任务 / 结算 /
推进 / 回退 / 既有断言 · 租约与派单 / 既有断言 · 重启、关闭与保留期）。

### 6.2 存活与版本

```bash
curl -fsS "$BASE/readyz";  echo
curl -fsS "$BASE/healthz"; echo
curl -fsS "$BASE/version"; echo
```

期望：
`{"status":"ok","checks":{"db":"ok","migration":"ok"},"request_id":"…"}` / `{"status":"ok"}` /
`{"version":"…","commit":"…","go_version":"…"}`，三条都 200。
**【已本地验证】**：三条 200，body 与上述形状一致（`/readyz` 的 `checks.migration` 必须是 `ok`，
它是「镜像版本与库版本一致」的唯一现成判据）。

### 6.3 `/v1/flow`：`scheme=3` + 两段结构

```bash
curl -sS "$BASE/v1/flow" | jq -c '{
  scheme, fingerprint,
  top_keys: (keys|join(",")),
  platform: [.kinds[]|select(.platform)|.name],
  biz:      [.kinds[]|select(.platform|not)|.name],
  stages:   [.stages[]|{name, closing, kinds}]}'
```

期望（与 `configs/echuan.yaml` 的三段划分对齐）：
```json
{"scheme":3,"fingerprint":"e9bc8666ccbc","top_keys":"default,fingerprint,kinds,scheme,source,stages",
 "platform":["orchestrate","settle"],"biz":["requirement","design","breakdown","dev"],
 "stages":[{"name":"intake","closing":false,"kinds":["requirement"]},
           {"name":"solution","closing":false,"kinds":["design","breakdown"]},
           {"name":"delivery","closing":true,"kinds":["dev"]}]}
```
判据：`scheme` = 3；顶层只有 `default/fingerprint/kinds/scheme/source/stages`（**没有一个 `flow.stages[]`
混任务类型的老形状**）；`kinds` 里平台类型带 `platform: true` 且 id 是 5/6；`stages[].kinds` 只含业务 name。
**【已本地验证】**：上述字段逐条比对通过（脚本断言 8 条，全 PASS；`fingerprint` 随配置而变，
不要把它当固定值，用「与上一次同一配置是否一致」判断）。

### 6.4 建项目 → 阶段行（首条 open）+ 首张编排任务

```bash
curl -sS -X POST "$BASE/v1/products" -H 'Content-Type: application/json' -H 'X-Actor: smoke' \
  -d '{"product_id":"SMOKE1","name":"冒烟产品","git_url":"https://example.com/smoke.git"}' \
  -o /dev/null -w 'products -> %{http_code}\n'

curl -sS -X POST "$BASE/v1/projects" -H 'Content-Type: application/json' -H 'X-Actor: smoke' \
  -d '{"product_id":"SMOKE1","name":"冒烟项目","context_md":"# 背景\n\n冒烟。\n"}'
echo

curl -sS "$BASE/v1/stages?project_id=SMOKE1-1" | jq -c '[.items|sort_by(.ordinal)[]|{ordinal,key,status}]'
curl -sS "$BASE/v1/tasks?project_id=SMOKE1-1"  | jq -c '[.items[]|{kind,kind_id,status,project_stage_id}]'
```

期望：
- 建产品 201，建项目 201，`project_id` 形如 `SMOKE1-1`；
- 阶段行 **3 条**，`status` 依次 `open/pending/pending`，`key` 依次 `intake/solution/delivery`；
- 项目内任务**恰好 1 张**，`kind=orchestrate`、`kind_id=5`、`status=ready`、`project_stage_id` 指向首阶段
  （正文里带「第 1/3 阶段」与本阶段白名单）。

**【已本地验证】**：以上全部命中（阶段行 3 条 open/pending/pending；任务 1 张 orchestrate/ready；
白名单外的 `kind=design` 建卡 → **409 `kind_not_in_stage`**）。

### 6.5 派单隔离：编排 worker 能领，业务 worker 领不到

```bash
# 业务 worker（只声明 4 个业务类型）
curl -sS -o /dev/null -w 'biz hb -> %{http_code}\n' -X POST "$BASE/v1/workers/heartbeat" \
  -H 'Content-Type: application/json' \
  -d '{"worker_id":"w_smoke_biz","kinds":["requirement","design","breakdown","dev"]}'

# 编排 worker
curl -sS -o /dev/null -w 'orch hb -> %{http_code}\n' -X POST "$BASE/v1/workers/heartbeat" \
  -H 'Content-Type: application/json' \
  -d '{"worker_id":"w_smoke_orch","kinds":["orchestrate","settle"]}'

# 业务 worker 去领编排卡：期望 204（无活，不是 403）
curl -sS -o /dev/null -w 'biz claim orchestrate -> %{http_code}\n' -X POST "$BASE/v1/tasks/claim" \
  -H 'Content-Type: application/json' -d '{"worker_id":"w_smoke_biz","kind":"orchestrate"}'

# 编排 worker 去领：期望 200，信封 .task.kind=orchestrate
curl -sS -X POST "$BASE/v1/tasks/claim" -H 'Content-Type: application/json' \
  -d '{"worker_id":"w_smoke_orch","kind":"orchestrate"}' | jq -c '.task|{task_id,kind,kind_id,status,project_stage_id}'
```

期望：心跳两条 204；业务 worker claim `orchestrate` = **204**（且被拒后卡仍是 `ready`、无 `worker_id`）；
编排 worker claim = **200**，`.task.kind=orchestrate`、`kind_id=5`、`status=in_progress`。
**【已本地验证】**：204 / ready 未动 / 200 三个断言全部命中；`settle` 同构（业务 worker 204、编排 worker 200）。

### 6.6 结算 → 推进（阶段闸门闭环）

```bash
# 人点结算：期望 201，返回 settle_task_id，reused=false
curl -sS -X POST "$BASE/v1/stages/settle" -H 'Content-Type: application/json' -H 'X-Actor: smoke' \
  -d '{"stage_id":"<首阶段 stage_id>","actor":"smoke"}' | jq -c '{settle_task_id,reused}'

# 编排 worker 领结算卡并按协议交 JSON（handoff_md + issues[].stage）
#   POST /v1/tasks/report {task_id,lease_id,material_id}，material_id 指向 body_md 为
#   {"handoff_md":"…","issues":[{"stage":"立项","detail":"…"}]} 的 report 物料
curl -sS "$BASE/v1/stages?project_id=SMOKE1-1" | jq -c '[.items|sort_by(.ordinal)[]][0]
  |{status,settled_at,handoff_md,issues:[.issues[]|.stage]}'

# 人点推进：期望 200，.stage.status=done、.next_stage.status=open、.created_task_id 非空
curl -sS -X POST "$BASE/v1/stages/advance" -H 'Content-Type: application/json' -H 'X-Actor: smoke' \
  -d '{"stage_id":"<首阶段 stage_id>","actor":"smoke"}' \
  | jq -c '{stage:.stage.status,next:.next_stage.status,created_task_id}'

curl -sS "$BASE/v1/stages?project_id=SMOKE1-1" | jq -c '[.items|sort_by(.ordinal)[]|.status]'
```

期望链路：派结算 201 → 结算卡交付后 `status=done`（**不进 in_review、不写 gate_decisions**）→ 阶段行出现
`settled_at` 与 `handoff_md`、`issues`（`issues[].stage` 从 label「立项」解析成 key `intake`）→
**阶段仍是 open**（结算不改状态）→ 推进后 `done/open/pending`，下一阶段恰好 1 张新的 `orchestrate` 卡。
跨阶段详情直接查库（见 6.7 的 SQL）。
**【已本地验证】**：201/`reused=false` → 交付 200 → `settled_at=2026-11-30T07:24:26.589Z`、
`handoff_md=立项段已完`、`issues[0].stage=intake`、阶段仍 `open` → advance 200、`done/open/pending`、
新编排卡 `t_01M8NNEEQA7KJVMSZTHNYAC1WG`。

### 6.7 库侧核对（迁移形状 + 对账 SQL C）

```bash
DB="${ECHUAN_DATA_DIR:-$HOME/echuan-v2-data}/state.db"
sqlite3 "$DB" 'PRAGMA user_version;'                       # 期望 4
sqlite3 "$DB" "SELECT name FROM sqlite_master WHERE type='index'
                 AND name IN ('ux_project_stages_open','ix_tasks_stage','ux_tasks_open_per_kind');"
                                                            # 期望前两个在，ux_tasks_open_per_kind 不在
sqlite3 "$DB" "SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name='kind_parallel';"   # 期望 0
sqlite3 "$DB" "SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name='project_stage_id';" # 期望 1
sqlite3 "$DB" 'SELECT COUNT(*) FROM tasks WHERE project_stage_id IS NULL;'                    # 期望 0

# 对账 SQL C（平台任务积压；ready 只增不减 = 没人领，即编排 agent 缺失/未声明 kinds）
sqlite3 "$DB" 'SELECT kind, status, COUNT(*) FROM tasks WHERE kind IN (5,6) GROUP BY kind, status;'
```

状态码速查：task `1=pending 2=ready 3=in_progress 4=in_review 5=done 6=failed 7=cancelled`；
stage `1=pending 2=open 3=done`；kind `1–4` 业务、`5=orchestrate 6=settle`（`docs/worker-ops.md` §2.5）。
**【已本地验证】**：`user_version=4`；`ix_tasks_stage`、`ux_project_stages_open` 在、
`ux_tasks_open_per_kind` 已删；`kind_parallel` 列 0 行、`project_stage_id` 列 1 行；无阶段任务 0 条；
SQL C 输出（本项目当时的真实输出，可直接对照形状）：
```text
5|2|1     ← 一张 ready 的编排卡（下一阶段还没被人领）
5|5|1     ← 首阶段编排卡已交付并验收
6|5|1     ← 首阶段结算卡已交付（done）
```
（本机没有 sqlite3 CLI，等价结果由一次性只读查询小程序取得：`PRAGMA`/索引/列/计数/SQL C 的输出逐条如上。）

### 6.8 编排 worker 是否在册（缺口替代判定）

```bash
curl -sS "$BASE/v1/workers" | jq -c '[.items[]|{id:.worker_id,kinds,presence}]'
curl -sS "$BASE/v1/workers" | jq '[.items[]|select(.kinds|index("orchestrate"))]|length'   # 期望 ≥1
curl -sS "$BASE/v1/workers" | jq '[.items[]|select(.kinds|index("settle"))]|length'        # 期望 ≥1
```

期望：至少一个 worker 的 `kinds` **同时**含 `orchestrate` 与 `settle`（两个都要，缺一个就一头卡住）。
**【已本地验证】**：两个计数均为 1，`kinds` 分别为 `["orchestrate","settle"]` 与
`["requirement","design","breakdown","dev"]`。

## 9. 步骤 7：回滚（镜像 + 库快照 + 配置，三者一起退）

```bash
cd <repo>
# 0) 停服
docker compose stop echuan

# 1) 镜像回退：用步骤 0 保留的 tag（最省事），或回到上一版 commit 重建
#    方式 A（推荐，秒级）：
#      在 .env 里把 ECHUAN_IMAGE 改成 echuan:pre-195，然后
docker compose up -d
#    方式 B（保留 tag 已被清掉时）：在旧 commit 上重建
git checkout <上一版 commit>
make docker-build && docker tag echuan:local echuan:rollback-195
git checkout -            # 回到当前分支，别把工作区留在 detached HEAD

# 2) 库回退：恢复升级前快照（唯一凭据）
#    restore.sh 主路径是「mv 走整个数据目录 → 放回快照 → 最后 rm 掉 state.db-wal/-shm/-journal」
#    （scripts/restore.sh:117-128），所以它本身是对的；
docker compose stop echuan
scripts/restore.sh "$HOME/echuan-v2-backups/echuan-<升级前时间>"

#    手工等价路径（restore.sh 不可用时）——库的三个伴生文件 + journal 先一起删，再放快照，顺序不能省：
DATA=~/echuan-v2-data
BK="$HOME/echuan-v2-backups/echuan-<升级前时间>"
rm -f "$DATA/state.db" "$DATA/state.db-wal" "$DATA/state.db-shm" "$DATA/state.db-journal"
cp "$BK/state.db" "$DATA/state.db"
# objects/：有 rsync 就用 rsync（= restore.sh 的做法）；宿主没有 rsync 就用 cp -a 等价替代
if command -v rsync >/dev/null 2>&1; then
  rsync -a --delete "$BK/objects/" "$DATA/objects/"
else
  rm -rf "$DATA/objects" && mkdir -p "$DATA/objects" && cp -a "$BK/objects/." "$DATA/objects/"
fi
ls -l "$DATA" | grep state        # 期望：只有 state.db，没有 -wal/-shm/-journal

# 3) 配置回退：换回 v2 那份 YAML（两份都要回：宿主 + 容器挂载的那份）
git revert --no-edit <配置 v3 的提交>       # 配置是单独提交时用 revert，保留审计痕迹
#    或直接还原备份的 configs/echuan.yaml 与 configs/echuan.container.yaml

# 4) 起服并**自验**——只看 /readyz 200 不算回滚成功（它能 200 而库是空的，见 9.3）
docker compose up -d
curl -fsS http://127.0.0.1:8721/readyz; echo
sqlite3 "${ECHUAN_DATA_DIR:-$HOME/echuan-v2-data}/state.db" \
  "SELECT (SELECT COUNT(*) FROM projects)||'/'||(SELECT COUNT(*) FROM project_stages)||'/'||(SELECT COUNT(*) FROM tasks);"
curl -sS http://127.0.0.1:8721/v1/projects | jq '.items|length'
```

#### 为什么手工恢复必须先删 `state.db-wal` / `state.db-shm`

SQLite 的 WAL 是**数据的一部分**，不是附属垃圾：最后一次 checkpoint 之后写入的页只存在于
`state.db-wal` 里。非优雅停机（容器被 kill / OOM / 断电 / `docker kill`）时 WAL 没被合并回主库，
于是目录里会同时留下三个文件，**而 `state.db` 主文件可能只有 4 KB**。

此时只 `cp` 快照覆盖 `state.db`，旧 `-wal` 还在原处：下一次打开时 SQLite 会按「主库 + 日志」的
方式恢复，用那套旧日志的页去覆盖刚恢复的主库内容。结果是最坏的一种失败——**静默的空库**：

- `cp` 之后的 `state.db` 与快照 sha256 **完全一致**（文件层面看不出问题）；
- `/readyz` 返回 **200**，`checks.db` / `checks.migration` 都是 `ok`；
- 但 `projects` / `project_stages` / `tasks` 全是 0，`GET /v1/projects` 空列表。

所以：**回滚成功与否只看数据，不看 /readyz。** 自验至少要有下面任一条非空（最好两条都看）：

1. 三张表行数与备份前记录的一致（上面第 4 步的 `SELECT … projects/project_stages/tasks`）；
2. `GET /v1/projects` 返回非空，且随便挑一个项目 `GET /v1/stages?project_id=` 有阶段行。

`state.db-journal` 也一并删（第 2 步的 `rm` 已经带上它）。它只在**回滚日志模式**
（`journal_mode=DELETE` 等）下产生，本服务实测是 WAL 模式（`PRAGMA journal_mode` → `wal`），
所以正常情况下目录里根本不会有它——**命中概率极低，但仍应删**：残留的热日志与新库同样是致命的，
会让 SQLite 拿旧内容回滚到刚恢复的主库上。`scripts/restore.sh:128` 删的正是这三个伴生文件的全集
（`-wal` / `-shm` / `-journal`），手工路径照它对齐。

#### 宿主需要自备 `rsync`（缺了用 `cp -a` 等价替代）

`scripts/restore.sh:131/135` 与 `scripts/backup.sh:174`（`objects/`、`workspaces/` 两侧）都调 `rsync`；
**精简镜像里不一定有它**（本验证容器：`command -v rsync` → 退出码 1，不存在，Tester 是用 `cp -a` 等价替代才跑通的）。
别在切换窗口里才发现命令不在，所以：

- 切之前先 `command -v rsync` 确认；没有就装（`apk add rsync` / `apt-get install -y rsync`），
  或全程用上面的 `cp -a` 分支；
- 语义差异要记住：`rsync -a --delete` 会**删掉目标目录里多出来的文件**，而 `cp -a "$BK/objects/." "$DATA/objects/"`
  是**叠加**、不删多余文件。所以用 `cp -a` 替代时，先 `rm -rf` 再重建目标目录（上面脚本里就是这么写的），
  否则回滚后的 `objects/` 会混进升级后产生的孤儿对象。

### 9.1 组合矩阵（谁能起、谁起不来）

| 组合 | 结果 | 证据 |
|---|---|---|
| 新镜像 + v2 配置 | **起不来**：R13/R14 拒绝 | 【已本地验证】退出码 1，报 `flow.stages[1].derive: 该字段在配置 v3 中已删除 (R13)`；且没生成 `state.db` |
| 旧镜像 + 新库（v4 结构） | **起不来**：schema 版本守卫 | 【已本地验证】用 `main`@`a7048b8` 构建的旧二进制打 v4 库 → 退出码 1，报 `database schema version 4 is newer than the binary's latest migration 3`。**注意**：方案 §9.3 预期的是 `no such column: kind_parallel`，实测先被版本守卫拦下——结论不变（必须连库一起退），但排障时别按老文案找错误 |
| 旧镜像 + 旧库快照 + v2 配置 | 能起（目标态） | 【待上线执行】缺两样：升级前的**旧镜像**（本机只能从旧 commit 现场构建，不是发布物）+ 升级前的**旧库快照**（本机没有任何升级前的真实库）。本地只验证了这条路径的机制与前提：快照 `integrity_check = ok`、覆盖时先删 `-wal/-shm`、重启后行数回到 1/3/1（见 9.3） |
| 旧镜像 + v3 配置 | **起不来**：R13/R14 | 【待上线执行】缺的是**旧镜像**这一件；校验逻辑本身已用「新镜像 + v2 配置」实测退出码 1（同一套 R13/R14 代码），但那不能替代旧镜像自己的启动实测 |

### 9.2 不可回滚判据（写死）

1. **清库那一刻起，旧数据不可恢复**——除非步骤 2 打了快照。这是唯一的不可逆点；
2. **0004 一旦提交，结构层不可原地降级**：`kind_parallel` 已删、`ux_tasks_open_per_kind` 已删，
   旧二进制在本库上连启动都过不去（版本守卫，见 9.1）；
3. **空库重建之后，业务上的「回滚」只剩「回到快照重来」**，没有第三个选项（方案 §9.4）。
4. 因此：**清库前没拿到合格快照 = 这一版没有回滚路径**，此时唯一正确的动作是停下、补备份。

### 9.3 回滚演练（快照恢复机制，含 WAL 陷阱）

演练链：非优雅停机造数据（留 `-wal/-shm`）→ 打快照 → 清库 → 新版本在空库上启动并再次
非优雅停机（又留一套 `-wal/-shm`）→ 分两种覆盖方式跑一遍。

**【已本地验证：错的那一步】**（只 `cp` 快照，不删 `-wal/-shm`）：

```text
非优雅停机后目录：  state.db 4 KB + state.db-shm 32 KB + state.db-wal 333 KB
快照：integrity_check = ok，行数 1/3/1（projects/project_stages/tasks）
cp 后 sha256：state.db == 快照（文件层面完全一致）
起服：/readyz -> 200，checks.db/migration 都 ok
实际行数：0/0/0，GET /v1/projects -> 0 条      ← 静默空库，回滚失败但看不出失败
```

**【已本地验证：修正后】**（`rm -f state.db state.db-wal state.db-shm` 再 `cp` 快照）：

```text
rm 后目录：只剩 objects/ tmp/（没有 state 相关文件）
cp exit=0；起服 /readyz -> 200
实际行数：1/3/1
GET /v1/projects -> 1 条
GET /v1/stages?project_id=RB2-1 -> ["open","pending","pending"]
```

补充两条实测结论：

- 非优雅停机后主库可能只有 4 KB（数据都在 `-wal` 里）——所以**「`state.db` 存在且非空」不能当作
  「快照可用 / 库已恢复」的判据**；看行数。
- 清库时只删 `state.db` 而把旧 `-wal/-shm` 留在目录里，实测仍能正常起空库（0/0/0、
  `schema_version=4`，SQLite 把对不上号的日志丢掉）——但**不要依赖这个行为**，步骤 3 与上面的
  手工回滚一律三个文件一起删。

**【待上线执行】**：容器层（`restore.sh` 走 compose down/up、`chown -R 10001`）与真实数据目录
（`~/echuan-v2-data`）上的同一条路径，本机没有部署态，不能跑。

## 10. 上线后的第一个小时看什么

| 观察点 | 命令 | 异常信号 |
|---|---|---|
| 编排任务积压 | SQL C（6.7） | `kind=5 status=2` 只增不减 → 编排 worker 没在跑/没声明 kinds |
| 阶段是否卡在「已结算未推进」 | `SELECT project_id, stage_key, settled_at FROM project_stages WHERE status = 2 AND settled_at IS NOT NULL;` | 有行且 `settled_at` 停在很久以前 → 人在等决定，不是故障 |
| 串行不变量 | `SELECT project_id, COUNT(*) FROM project_stages WHERE status = 2 GROUP BY project_id HAVING COUNT(*) > 1;` | 有行 = bug，不是配置问题 |
| 无阶段任务 | `SELECT COUNT(*) FROM tasks WHERE project_stage_id IS NULL;` | 非 0 = 存量数据没清干净（步骤 3 没做） |
| 阶段动作流水 | `SELECT n.value->>'action' AS action, COUNT(*) FROM project_stages ps, json_each(ps.notes_json) n GROUP BY 1;` | 结构化日志缺失时，这是唯一的时间线（见 §11） |

## 11. 已知缺口与替代判定（写清楚哪条是缺口、哪条是没做）

| # | 缺口 | 事实 | 替代判定 |
|---|---|---|---|
| 1 | 启动 WARN **`orchestrator worker missing` 尚未在二进制里落地** | 方案 §8.3 与 §10.2 R1 都把它当唯一单点告警；`grep -rn 'orchestrator worker missing' --include=*.go .` **无命中**（退出码 1）；`docs/worker-ops.md` §2.5 也写明「该行尚未在当前二进制里落地」。**这是缺口，不是没做**：判定流程、处置步骤、kit 侧两条 preset 都已写好，缺的只是这行日志 | **两条一起看**：① `GET /v1/workers` 里没有任何 worker 的 `kinds` 同时含 `orchestrate` 与 `settle`（6.8）；② 对账 SQL C 里 `kind IN (5,6)` 的 `ready` 计数只增不减（6.7）。两条都成立 = 编排 agent 缺席 |
| 2 | 启动日志 `stage rows ready` 与 `stage entered/settling/settled/advanced/rolled back` 结构化日志同样未落地 | `grep -rn '"stage rows ready"' --include=*.go .` **无命中**；`docs/worker-ops.md` 末尾已声明「排查阶段问题以 `notes_json` 与阶段行为准」 | 用阶段行的 `settled_at`/`decided_by`/`done_at`/`notes_json` + 对账 SQL D/E/F 判定 |
| 3 | `scripts/reset-data.sh` **不存在** | 方案 §4.5 / §9.2 / §10.5 三处引用它；仓库 `scripts/` 只有 backup / e2e-worker / restore | 手工删库，**与步骤 3 一字不差**：`rm -f <data_dir>/state.db <data_dir>/state.db-wal <data_dir>/state.db-shm`（目录里若还有 `state.db-journal` 一并删；`objects/` 按需删）。只删 `state.db` 会把旧 WAL 留在原地——那正是 9.3 里「空库」的成因 |
| 4 | `scripts/backup.sh` 的默认容器名是 `echuan-v2`，compose 起的容器默认叫 `echuan` | `backup.sh:59` `CONTAINER="${ECHUAN_CONTAINER_NAME:-echuan-v2}"`（`:15` 只是说明该变量的注释行）vs `docker-compose.yml` `container_name: ${ECHUAN_CONTAINER_NAME:-echuan}` | 调用时显式传 `ECHUAN_CONTAINER_NAME=echuan`（步骤 2 已写在命令里），否则宿主机无 sqlite3 时会误报「容器未运行」 |
| 5 | `docs/worker-ops.md` §5 仍把 `make e2e` 描述成「v2 断言、当前为红」 | 实测本分支 `make e2e` **退出码 0、九步全 PASS**（脚本已阶段化）；该段文字过期 | 以本文 6.1 为准；文档修订另开卡（本卡只出 runbook，不改既有文档口径） |
| 6 | `docs/deploy.md` §7「升级流程」仍是 v2 口径 | 里面的 `/v1/work-items/review`、`blocked`/`queued` 语义在 V3 已删除（未注册的 `/v1` 路径统一 404） | 本版切换按本文执行，不要照 deploy.md §7 的升级段操作 |

## 12. 逐条证据账（本卡验收项 ↔ 证据）

| 验收项 | 标注 | 证据（命令 → 退出码 / 关键输出） |
|---|---|---|
| 清库：备份在前 | 已本地验证（机制）／待上线执行（脚本本体） | `snap <src> <dst>` → 0，`integrity_check = ok`；快照内 projects/stages 与源库一致。脚本本体见 §11 缺口 4 与步骤 2 的说明 |
| 清库：删 state.db 的具体命令 | 已本地验证 | `rm -f <data>/state.db <data>/state.db-wal <data>/state.db-shm` → 重启 `user_version=4`、`projects=0`、`project_stages=0`、`tasks=0`、`/v1/flow scheme=3`；另测「只删 state.db、留旧 -wal」也能起空库（0/0/0），但清单不依赖该行为 |
| 清库：无 reset 脚本 | 已本地验证 | `ls scripts` → 0（只有 backup.sh / e2e-worker.sh / restore.sh） |
| 清库：0004 无 down SQL 的含义 | 已本地验证 | `grep -rn 'down SQL' migrations/` → 0（`0004_stage_layer.sql:18`、`README.md:28`） |
| 清库：无快照即不可回滚 | 已写死 | 见 §1 第 3 条、§9.2 第 1/4 条；机制侧证据见 9.3（`snap` → 0、`integrity_check = ok`） |
| 清库：旧数据不再存在（不是迁移、是清空） | 已写死 | 见 §1 第 1 条、步骤 3 的「清库后库形状」（`projects/project_stages/tasks` 全 0）与 §13 残余风险；方案 §10.5：`echuan-2` 及旧任务/评审/素材元数据全部消失，要留就升级前在旧平台导出 |
| 启动顺序：先 kit 再平台 | 待上线执行 | 需要 Host 侧 kit 0.9.0 + 真实 preset；本地只验证了心跳/kinds 语义（`POST /v1/workers/heartbeat` → 204） |
| 启动顺序：v3 配置检查点（kinds/stages + R1–R17） | 已本地验证 | 新二进制 + v2 配置 → **1**（`derive … 已删除 (R13)`）；`/v1/flow` → `scheme=3`、平台类型 `orchestrate,settle`、阶段 `intake,solution,delivery` |
| 启动顺序：`presetByKind` 的 `orchestrator` 是占位 | 已本地验证（占位事实）／待上线执行（替换） | `grep -n "orchestrator" kit/src/config.ts` → 0（`:51`、`:52`）；`kit/README.md:103` 写明占位语义 |
| 冒烟：`make e2e` | 已本地验证 | `make e2e` → **0**，`全部 9 步通过（PASS 行数 9 = 9 步）` |
| 冒烟：`/v1/flow` 的 `scheme=3` 与两段结构 | 已本地验证 | `GET /v1/flow` → 200，顶层键 `default,fingerprint,kinds,scheme,source,stages`（8 条断言全 PASS） |
| 冒烟：建项目出阶段行（首条 open）+ 首张编排任务 | 已本地验证 | `GET /v1/stages?project_id=…` → `open/pending/pending`；`GET /v1/tasks?project_id=…` → 1 张 `orchestrate`/`ready` 挂首阶段 |
| 冒烟：编排 worker 能领、业务 worker 领不到 | 已本地验证 | 业务 claim `orchestrate` → **204**（卡仍 ready 无属主）；编排 claim → **200**；`settle` 同构 |
| 冒烟：结算 → 推进 | 已本地验证 | settle → 201；交付 200 → 阶段行 `settled_at`/`handoff_md`/`issues[0].stage=intake`、阶段仍 open；advance → 200、`done/open/pending`、新编排卡生成 |
| 冒烟：`/readyz` | 已本地验证 | `GET /readyz` → 200 `{"status":"ok","checks":{"db":"ok","migration":"ok"}}` |
| 回滚：三者一起退 + 具体写法 | 部分已本地验证／待上线执行 | `git revert` / 镜像 tag / `restore.sh` 见步骤 7；实测矩阵见 9.1（两条「起不来」已实测，两条「旧镜像」待上线） |
| 回滚：手工路径必须先删 `-wal/-shm`，且回滚成功看行数不看 `/readyz` | 已本地验证（失败与修正两条路径都跑过） | 只 `cp` 快照 → `/readyz` **200** 但行数 **0/0/0**、`/v1/projects` 0 条（`state.db` 的 sha256 与快照一致）；`rm -f state.db state.db-wal state.db-shm` 后 `cp` → 行数 **1/3/1**、`/v1/projects` 1 条、阶段 `["open","pending","pending"]`。见 9.3 |
| 回滚：哪些情况不可回滚 | 已写死 | §9.2 四条 |
| 缺口：`orchestrator worker missing` 未落地 → 替代判定 | 已本地验证 | `grep -rn 'orchestrator worker missing' --include=*.go .` → **1**（无命中）；替代判定 `GET /v1/workers` kinds 计数 1/1 + SQL C 输出形状 |

## 13. 未覆盖项与残余风险

**未覆盖（本文写清了、但没在本地跑过）**

- compose 停机/起服的真实耗时与不可用窗口（本机不碰现网实例）；
- 发布镜像的构建与推送（`docs/deploy-acr.md` 流程未在本卡改动范围）；
- Host 侧 kit 0.9.0 升级、`presetByKind` 改成真实 preset 后的派单落地（需要 dsh Host 配合）；
- `scripts/backup.sh` / `scripts/restore.sh` 在部署态容器里的完整跑通（本机无 sqlite3，且现网容器不能被写）；
- 并发推进 / 并发结算的线上压测（Go 侧单测覆盖，HTTP 面无法构造）。

**残余风险**

- 编排 agent 是唯一单点：它缺席时阶段会静默停住，而**判定只能靠 `GET /v1/workers` + SQL C**（缺口 1）；
- kit 0.8.0 与平台同窗口的静默渲染错，窗口期必须压到 ≤1 个工作日；
- 无鉴权：任何能访问 API 的人都能结算/推进/回退（方案 §10.2 R3），上公网前必须先做账号体系；
- 清库即丢历史：`echuan-2` 等旧项目及其任务、评审、素材元数据全部消失（方案 §10.5）。
