# echuan 部署与运维手册

本文档覆盖 echuan 的 Docker 化部署：构建、首次上线、配置、日志、备份恢复、升级与排障。
所有命令在仓库根目录执行。

---

## 1. 架构与目录布局

```
 浏览器 / Worker / curl
        │
        │ 127.0.0.1:8721（仅本机）
        ▼
┌────────────────────────── 宿主机 ──────────────────────────┐
│                                                            │
│  ~/echuan-v2-data/  ◄── bind mount ──┐                     │
│    ├── state.db                   │                        │
│    ├── objects/<sha[:2]>/<sha>    │                        │
│    └── workspaces/<task>/         │                        │
│                                   │                        │
│  configs/echuan.container.yaml ──┼── 只读挂载             │
│                                   ▼                        │
│                        ┌──────────────────────────────┐    │
│                        │ docker 容器 echuan-v2         │    │
│                        │ uid/gid 10001                │    │
│                        │ /usr/local/bin/echuan        │    │
│                        │ /data（bind mount）           │    │
│                        │ /etc/echuan/echuan.yaml (ro) │    │
│                        │ 0.0.0.0:8720                 │    │
│                        └──────────────────────────────┘    │
└────────────────────────────────────────────────────────────┘
```

设计要点：

- **单进程单二进制**：前端构建产物通过 `go:embed` 打进 Go 二进制，运行镜像没有 Node/Go 工具链。
- **数据全部外置**：SQLite、素材对象、任务工作区都落在宿主机目录，删容器 / 换镜像不丢数据。
- **只监听本机**：compose 端口映射为 `127.0.0.1:8721:8720`；对外服务请在前面放反向代理（Nginx/Caddy）。
- **非 root**：容器以 UID/GID `10001` 运行。
- **无 systemd / launchd**：容器由 Docker 的 `restart: unless-stopped` 托管；仓库不再提供服务文件。

数据目录内容：

| 路径 | 内容 | 是否可重建 |
|------|------|-----------|
| `state.db` | 产品、项目、任务、材料元数据、租约 | 否，必须备份 |
| `objects/<sha[:2]>/<sha>` | 需求/方案/报告等素材的原始字节（内容寻址） | 否，必须备份 |
| `workspaces/<task-id>/` | Worker 的任务工作区 | 可由任务重新生成，默认一并备份 |
| `state.db-wal` / `state.db-shm` | SQLite 运行期文件 | 会自动重建 |

---

## 2. 前置条件

- Docker 24+（含 Compose v2）。验证：`docker compose version`
- 可用端口 `8721`（宿主侧；容器内仍为 8720，可用 `.env` 的 `ECHUAN_PORT` 覆盖）
- 备份/恢复脚本依赖：`bash`、`rsync`、`curl`、`sqlite3`（macOS 自带；宿主机没有时备份脚本会回退到容器内 `sqlite3`）
- 首次构建需要访问 Docker Hub、npm registry、Go module proxy（国内网络建议先看第 3.5 节）

---

## 3. 首次部署

### 3.1 准备数据目录

默认使用 `$HOME/echuan-v2-data`。自定义时：

```bash
cp .env.example .env
# 编辑 .env，取消注释并设置 ECHUAN_DATA_DIR=/绝对路径/echuan-v2-data

# 当前 shell 也要读到同一份配置，否则下面（以及 chown）会退回默认目录：
set -a; [ -f .env ] && . ./.env; set +a
echo "ECHUAN_DATA_DIR=${ECHUAN_DATA_DIR:-$HOME/echuan-v2-data}"   # 确认路径
mkdir -p "${ECHUAN_DATA_DIR:-$HOME/echuan-v2-data}"
```

> `set -a` 让 `. ./.env` 里的变量自动 `export`，这样 `mkdir`、`chown`、`docker compose`
> 和 `scripts/*.sh` 看到的是同一个目录。已经 `export ECHUAN_DATA_DIR=...` 时可跳过 sourcing。

**属主说明（已实测）**：

- **macOS + Docker Desktop（VirtioFS）**：不需要 `chown`。实测宿主机目录属主为 `501:20`、权限 `700` 时，容器内 UID 10001 仍可创建/写入文件；容器内看到的属主被映射为 `10001:10001`，宿主机侧文件仍归当前用户。**以普通用户执行 `chown 10001:10001` 会失败（macOS 不允许非 root 改属主），也不需要执行。**
- **Linux 宿主机**：需要让数据目录属主与容器用户一致：

  ```bash
  sudo chown -R 10001:10001 "${ECHUAN_DATA_DIR:-$HOME/echuan-v2-data}"
  ```

  或者修改 `.env`：`ECHUAN_UID=$(id -u)`、`ECHUAN_GID=$(id -g)`，让容器以数据目录属主运行。
- **替代方案**：若宿主机文件系统无法满足属主要求（如 NFS root squash），可把 compose 的 `/data` 改为 named volume：

  ```yaml
  volumes:
    - echuan-v2-data:/data
  volumes:
    echuan-v2-data:
  ```

  named volume 首次创建时会继承镜像内 `/data` 的 `10001:10001` 属主。代价是数据不再直接暴露在宿主机目录，备份需改为 `docker run --rm -v ...` 方式。

### 3.2 构建并启动

```bash
make docker-build     # 构建镜像，收尾自动清理 build cache / 悬空镜像（全局操作，见 3.4）
make docker-up        # docker compose up -d
```

等价命令：

```bash
docker compose build
docker compose up -d
```

首次启动会自动创建 `state.db` 并执行迁移。

### 3.3 验证

```bash
curl -fsS http://127.0.0.1:8721/healthz    # {"status":"ok"}
curl -fsS http://127.0.0.1:8721/readyz     # {"status":"ok","checks":{"db":"ok","migration":"ok"},...}
curl -fsS http://127.0.0.1:8721/version
docker inspect -f '{{.State.Status}} {{.Config.User}}' echuan
docker exec echuan-v2 id                      # uid=10001 gid=10001
```

`docker compose ps` 的 `STATUS` 应显示 `Up (healthy)`。

> **代理环境说明**：Docker Desktop 会把 `~/.docker/config.json` 里的 `proxies` 注入**每个容器**
> （`HTTP_PROXY/HTTPS_PROXY/ALL_PROXY` 及小写变体，本机还会自动附带一份含 `127.0.0.1` 的 `NO_PROXY`）。
> busybox 的 `wget` 会读 `http_proxy` 并把 `127.0.0.1` 的请求也发给代理，且**完全不认 `NO_PROXY`**，
> 结果代理返回 `502 Bad Gateway`，探针连败直到 `FailingStreak` 超限，容器长期显示 `unhealthy`——
> 而应用本身是好的。镜像 `HEALTHCHECK` 与 compose `healthcheck.test` 都已改为在执行前用
> `env -u` 剥离六个代理变量，正常情况下不会再复现。
>
> 若**仍然**看到 `unhealthy`，按下面顺序自查（不要先怀疑应用）：
>
> ```bash
> docker inspect echuan-v2 --format '{{json .State.Health.Log}}' | jq '.[-1]'   # 探针的真实报错
> docker exec echuan-v2 sh -c 'wget -q -O /dev/null http://127.0.0.1:8720/readyz; echo $?'  # 带代理（应为 1/502）
> docker exec echuan-v2 sh -c 'env -u http_proxy -u https_proxy -u all_proxy \
>   -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY wget -q -O /dev/null http://127.0.0.1:8720/readyz; echo $?'  # 剥离后（应为 0）
> ```
>
> 剥离后仍失败，才是应用/数据目录/迁移的问题（看 `/readyz` 的 `checks` 与容器日志）。
> 另外若宿主用第三方工具以非标准变量名注入代理、或有别的 compose override 覆盖了 `healthcheck`，
> 也可能绕过上面的处理；以 `docker inspect` 里的 `Config.Healthcheck` 为准。

### 3.4 构建清理

`make docker-build` 在构建成功后自动执行：

```bash
docker builder prune -f    # 清空 BuildKit 构建缓存
docker image prune -f      # 清空悬空镜像（Docker 会保留仍被容器引用的镜像）
```

> ⚠️ 这两条都是**全局**操作，影响同一台机器上的**所有**项目，不只 echuan：
> - `docker builder prune -f` 清空的是整个 Docker daemon 的 BuildKit 缓存，其他项目的构建缓存一并消失；
> - `docker image prune -f` 删除所有项目的悬空镜像（仍被容器引用的镜像会被保留，所以正在跑的服务不受影响）。
>
> 因此**日常开发不要跑 `make docker-build`**，用 `docker compose build`（保留缓存）即可；
> 只有发版/交付需要“干净体积/干净缓存”时再执行。构建缓存被清后下一次构建会明显变慢（Go module、npm 包需重新下载）。

构建期 Go module 默认走 `goproxy.cn`（`go.sum` 仍校验完整性），可用 `.env` 的 `DOCKER_BUILD_GOPROXY` 覆盖。

### 3.5 国内网络构建（依赖源加速）

镜像构建会从四个地方下载：基础镜像（Docker Hub）、npm 包、apk 包、Go module。
默认值已经指向国内镜像，无需任何配置即可加速；全部源都可以用 build-arg 覆盖。

| 依赖 | Dockerfile ARG | `.env` 变量 | 默认值 |
|------|----------------|-------------|--------|
| npm / pnpm registry | `NPM_REGISTRY` | `DOCKER_BUILD_NPM_REGISTRY` | `https://registry.npmmirror.com` |
| apk 包 | `APK_MIRROR` | `DOCKER_BUILD_APK_MIRROR` | `mirrors.aliyun.com` |
| Go module | `GOPROXY` | `DOCKER_BUILD_GOPROXY` | `https://goproxy.cn,https://proxy.golang.org,direct` |
| 基础镜像 | `IMAGE_MIRROR` | `DOCKER_BUILD_IMAGE_MIRROR` | 空（Docker Hub 官方） |

实现要点：

- `NPM_REGISTRY` 作用于 `npm install -g pnpm`（`--registry`）、写入 `/root/.npmrc`
  （`npm config set registry` 写入），并作为 `pnpm install --registry` 的显式参数。
  实测 pnpm 11 不再读 `npm_config_registry` 环境变量，所以不能只靠 `ENV`。
- `APK_MIRROR` 在 `apk add` 之前用 `sed` 改写 `/etc/apk/repositories`；改写后仍残留
  `dl-cdn.alpinelinux.org` 会直接报错中止构建，不会静默回落到慢源。
- `IMAGE_MIRROR` 是仓库前缀，镜像名变为 `<前缀><镜像名>`。默认留空是有意为之：
  镜像名不带域名时才能命中 Docker daemon 的 `registry-mirrors` 加速器；显式带域名后加速器不再参与。
- pnpm store、go module、go build 三处使用 BuildKit cache mount，重复构建不会重新下载/编译。

常用组合：

```bash
# 日常：直接用 compose 构建（保留构建缓存，默认已经是国内镜像）
docker compose build

# 发版/交付：make 目标会在构建后清空 build cache（下一次回到冷启动）
make docker-build

# 显式指定
DOCKER_BUILD_NPM_REGISTRY=https://registry.npmmirror.com \
DOCKER_BUILD_APK_MIRROR=mirrors.tuna.tsinghua.edu.cn \
docker compose build

# 基础镜像也换镜像站（注意 library/ 前缀）
docker build --build-arg IMAGE_MIRROR=dockerproxy.net/library/ -t echuan-v2:local .
```

**切回官方源**（排查“是不是镜像站导致的问题”时用）：

> ⚠️ **前提：该组合需要国际网络，或已给构建配好代理。**
> 国内直连 `registry.npmjs.org` 实测约 30–45s 后连接被重置（busybox wget 报 `connection closed prematurely`，退出码 1）——这只能说明“官方源在这里不通”，
> 不能证明镜像站有问题，反而会让排查变量变多。没有国际网络时不要整组切。
>
> 整组切换前先确认代理链路真的通（返回 0 再继续）：
>
> ```bash
> docker run --rm alpine:3.20 sh -c \
>   'wget -T 20 -q -O /dev/null https://registry.npmjs.org/pnpm; echo "exit=$?"'
> ```
>
> **只想验证“故障与某个镜像站无关”时，更可行的是单变量替换**：一次只动一项，其余保持默认。
>
> ```bash
> # 例 1：只把 apk 源切回官方源（apk 包小、官方源在国内通常还能通）
> docker build --build-arg APK_MIRROR= -t echuan-v2:local .
>
> # 例 2：只换 apk 镜像站（阿里云 → 清华），验证是不是某一家镜像站的问题
> docker build --build-arg APK_MIRROR=mirrors.tuna.tsinghua.edu.cn -t echuan-v2:local .
>
> # 例 3：只换 Go 代理，验证 goproxy.cn 是否异常
> docker build --build-arg GOPROXY=https://goproxy.io,direct -t echuan-v2:local .
> ```
>
> 有国际网络/代理时，才用下面的整组切换：

```bash
docker build \
  --build-arg NPM_REGISTRY=https://registry.npmjs.org \
  --build-arg APK_MIRROR= \
  --build-arg GOPROXY=https://proxy.golang.org,direct \
  --build-arg IMAGE_MIRROR= \
  -t echuan-v2:local .
```

或写进 `.env`（compose 会自动透传）：

```ini
DOCKER_BUILD_NPM_REGISTRY=https://registry.npmjs.org
DOCKER_BUILD_APK_MIRROR=
DOCKER_BUILD_GOPROXY=https://proxy.golang.org,direct
DOCKER_BUILD_IMAGE_MIRROR=
```

> `APK_MIRROR` 传空即保持基础镜像自带的 `dl-cdn.alpinelinux.org`。
> 国内的 tuna（`mirrors.tuna.tsinghua.edu.cn`）可替换 `mirrors.aliyun.com`。
> 注意：`make docker-build` 构建成功后会 `docker builder prune -f`，这是**全局**操作，
> 会清掉同机所有项目的构建缓存，下一次构建回到冷启动速度。只是本机重跑、想保留缓存时请直接 `docker compose build`。

### 3.6 构建耗时与「冷/热」缓存

`--no-cache` 与 `docker builder prune` 不是一回事，别混用：

| 操作 | 效果 |
|------|------|
| `--no-cache` / 改 `--build-arg` | **只让层失效重跑**；pnpm store / `go mod` / `go build` 三处 **cache mount 仍然命中** |
| `docker builder prune -f` | 连 cache mount 一起清空，但**全局生效**（同机其他项目遭殃） |

实测参考（macOS arm64 / Docker 27.4，本仓库）：

| 场景 | 耗时 | 说明 |
|------|------|------|
| 全缓存命中（仅改 `VERSION`/`COMMIT`） | 数秒 | 只重跑 COPY / build 层 |
| `--no-cache`（cache mount 仍在） | **约 26s** | 属**半冷**：`go mod download` 仅 1.8s，因为 modcache 是热的 |
| 真冷启动（空 pnpm store + 空 modcache + 空 go-build） | 明显更久 | 需重新下载全部 npm 包与 Go module，通常是分钟级 |

> 所以「`--no-cache` 只花了 26s」并不代表冷启动很快，**它压根没清 cache mount**。

需要测**真冷启动**又不想影响同机其他项目时，用一个独立的 buildx builder（它有自己的缓存存储，
删掉它不影响默认 daemon 的缓存）：

```bash
docker buildx create --name echuan-cold --driver docker-container --use
docker buildx build -t echuan-v2:cold --load .     # 这个 builder 首次构建 ≈ 真冷启动
docker buildx rm echuan-cold                    # 只清掉这个 builder 的缓存
```

> 不要为了「测冷启动」去跑 `docker builder prune -f`——它清的是全局缓存，会影响同机其他项目。

---

## 4. 配置

容器读取只读挂载的 `/etc/echuan/echuan.yaml`（`configs/echuan.container.yaml`）。
优先级：**环境变量 `ECHUAN_*` > YAML > 内置默认值**。格式只支持 YAML（`.yaml`/`.yml`）；旧的 TOML 配置已不再解析。
配置非法（含 `flow` 段的 R1–R17 启动校验）时容器起不来，`docker logs` 里会有 `<路径>:<行号>: <原因>`。
任务流程（`flow.stages`）与校验规则见 `docs/decisions/ADR-0003-workflow-config-stage-model.md`。

| 键 | 容器值 | 说明 |
|----|--------|------|
| `listen` | `0.0.0.0:8720` | 容器内必须监听 0.0.0.0 |
| `data_dir` | `/data` | 由 compose bind mount 到宿主机 |
| `read_pool_size` | `4` | SQLite 读连接池 |
| `lease_ttl` | `90s` | 任务租约有效期 |
| `max_attempts` | `3` | 单任务最大尝试次数 |
| `poll_timeout` | `25s` | claim 长轮询超时 |
| `review_stale_hours` | `72` | 评审 stale 阈值 |
| `material_max_bytes` | `20971520` | 单素材上限（20 MiB） |
| `stage_auto_settle` | `true` | 阶段自动派结算总开关（issue #250；见 §11） |
| `web_base_url` | 空 | 对外 Web 基地址；空则相关链接降级为文字指引 |
| `log_level` | `info` | `debug/info/warn/error` |

常用环境变量覆盖（写入 `.env` 后 `docker compose up -d` 生效）：

```bash
ECHUAN_LOG_LEVEL=debug              # 覆盖日志级别
ECHUAN_DATA_DIR=$HOME/echuan-v2-data   # 宿主路径；容器内始终是 /data（不要写 /data/...）
ECHUAN_PORT=8721
COMPOSE_PROJECT_NAME=echuan-v2       # 默认 echuan-v2（compose 顶层 name），脚本会按它加 -p；已有部署不要中途改，否则 compose 会当成另一个项目
```

> 修改 `configs/echuan.container.yaml` 后需要重启容器：`docker compose restart echuan-v2`。

---

## 5. 日志

- 应用日志输出到 **stdout**，由 Docker `json-file` 驱动落盘。
- 轮转：`max-size: 10m`、`max-file: 3`（最多约 30 MB）。
- 每条访问日志为一行 JSON，字段：

  `ts`、`level`、`msg`、`request_id`、`actor`、`method`、`path`、`status`、`duration_ms`，业务路由额外带 `subject`（产品/项目/任务 ID）。

查看：

```bash
docker compose logs -f --tail=100
docker logs echuan --since 10m
docker inspect echuan-v2 --format '{{json .HostConfig.LogConfig}}'
```

启动 banner 会打印 `version / commit / listen / data_dir / log_level`，可用来确认配置是否生效。
启动 banner 另有一行 `settlement switch loaded`：`stage_auto_settle` 的实际值与 `web_base_url_configured`（只报有没有配置，不打印地址）。
自动派结算的另一类结构化日志（`msg=stage_settle`）见 §11.2。

---

## 6. 备份与恢复

脚本会自动读取仓库根目录的 `.env`（与 compose 使用同一份配置）；命令行显式导出的环境变量优先。

### 6.1 备份

```bash
scripts/backup.sh
# 或指定数据目录
ECHUAN_DATA_DIR=~/echuan-v2-data scripts/backup.sh
```

行为：

1. `sqlite3 "VACUUM INTO"` 在只读连接上生成 **事务一致** 的 `state.db` 快照（服务运行中可备份）；
2. `PRAGMA integrity_check` 校验快照；
3. `rsync -a` 复制 `objects/`；
4. 默认同时复制 `workspaces/`（`ECHUAN_BACKUP_WORKSPACES=0` 可排除）；
5. 生成 `manifest.txt`（时间、版本、SHA256、文件数）。

产物：`$ECHUAN_BACKUP_ROOT/echuan-YYYYmmdd-HHMMSS/`，默认根目录 `$HOME/echuan-v2-backups`。

同一秒内重复执行（cron 与手工撞车、脚本被连跑）不会互相踩踏：若同名目录已存在，
自动改用 `-2`、`-3` … 后缀（最多 99 份），**绝不覆盖或删除已有备份**，输出里会打印实际目录。
并发执行也各自产出独立备份（自动 `-N` 后缀，上限 99），不会有进程因撞名而失败。
失败时只清理本次运行创建的目录（完整性校验失败除外：产物会保留并打印路径供排查）。

建议用 cron 每日执行，并保留至少 7 份：

```cron
15 3 * * * cd /path/to/echuan && ECHUAN_DATA_DIR=$HOME/echuan-v2-data scripts/backup.sh >> $HOME/echuan-v2-backups/backup.log 2>&1
```

### 6.2 恢复

```bash
scripts/restore.sh --latest
# 或指定备份
scripts/restore.sh "$HOME/echuan-v2-backups/echuan-20261027-140000"
```

流程：校验备份 → `docker compose down` → 把当前数据移动到 `<data>.pre-restore-<时间>`（可人工回滚）→ 放回 `state.db` + `objects/` + `workspaces/` → `docker compose up -d` → 轮询 `/readyz` 直到 200。

注意：

- 脚本会先 `--env-file <repo>/.env`；若设置了 `COMPOSE_PROJECT_NAME`（`.env` 或 `export`），
  会再传 `-p <名称>`；两者都未设置时与 `docker compose -f docker-compose.yml` 默认行为一致。
  **从仓库以外的目录执行、或机器上有多个 compose 项目时，建议在 `.env` 里显式写 `COMPOSE_PROJECT_NAME`。**
- 恢复会把数据回退到备份点，**备份之后产生的数据会丢失**（原数据目录保留为 `.pre-restore-*`）。
- 恢复前建议再跑一次 `scripts/backup.sh`。
- 脚本 `set -euo pipefail`，任一步失败都会非零退出并打印最近容器日志。

---

## 7. 升级流程

**升级前：先查一遍停在「待评审」的 dev 卡。** 新版本「审批通过即全量转待开发」，只对审批那一刻的项目生效；升级前遗留的 `blocked` 卡不会自己转队列。升级前先备份，再用下面的 SQL 记录现场（可直接粘进 `sqlite3`）：

```sql
SELECT w.work_id, w.project_id, w.title
  FROM work_items w JOIN projects p ON p.id = w.project_id
 WHERE w.kind = 'dev' AND w.state = 'blocked'
 ORDER BY w.project_id, w.seq_no;
```

```bash
# 数据目录按实际部署路径替换（见 3.1），再把上面的 SQL 粘进去
sqlite3 "${ECHUAN_DATA_DIR:-$HOME/echuan-v2-data}/state.db"
```

有行就把这些卡所属的项目记下来（SQL 输出的是内部数字 id；先用 `SELECT project_id FROM projects WHERE id = <数字 id>;` 换成业务编号，或直接在 GUI 工作项看板按项目名找到），升级后按「升级后」一节重批一次；构建镜像前建议先给当前镜像打个保留 tag（见下方回滚），用错版本时不必重新构建。

```bash
# 1. 拉取/切换代码后重新构建（版本号来自 git describe）
#    注意：make docker-build 收尾的 builder/image prune 是全局操作，见 3.4
make docker-build

# 2. 先备份
scripts/backup.sh

# 3. 滚动重启（单实例，短暂不可用）
docker compose up -d

# 4. 验证
curl -fsS http://127.0.0.1:8721/readyz
curl -fsS http://127.0.0.1:8721/version
```

**升级后：旧 blocked 卡人工重批。** 新版本不会补转过存量卡：批次评审只在有人点审批时发生。对升级前 SQL 命中的每个项目，在 GUI 工作项看板点一次「全部通过」（6→6：该项目 6 张仍停在 `blocked` 的卡一次全部转成 6 张 `queued`，一张不落；等价 `POST /v1/work-items/review` 带 `{"project_id":"<项目业务编号>","decision":"approve"}`）。

```bash
curl -fsS -X POST http://127.0.0.1:8721/v1/work-items/review \
  -H 'Content-Type: application/json' -H 'X-Actor: pm' \
  -d '{"project_id":"APP-1","decision":"approve"}' \
  | jq '.queued_work_items, .ready_work_items'
```

- `queued_work_items` 是本次从 `blocked` 转入 `queued` 的张数（上例 6 张即 6→6）；`ready_work_items` 是其中依赖**已全部验收**、当前即可被 claim 的张数，恒 `ready ≤ queued`。
- 返回 409 `has no blocked work item to approve` 表示这批早已放行，不用再点。
- 重批后再查 SQL A，结果应为空；仍卡在 `queued` 却没派发的卡看 `docs/worker-ops.md` §4.4（SQL B：依赖未验收）。
- 验收单卡不会再放行下游卡：依赖未验收的 `queued` 卡 `blocked_by` 非空，要等上游验收完才会被派发。

回滚：

```bash
# 镜像回滚（如果旧镜像仍在）
docker tag echuan-v2:local echuan-v2:rollback
# 重新构建上一个 commit 后 up -d

# 数据回滚
scripts/restore.sh "$HOME/echuan-v2-backups/echuan-<升级前时间>"
```

数据库迁移只向前执行；跨版本回滚镜像前请先确认迁移兼容性，最稳妥的方式是同时恢复升级前的备份。

---

## 8. 排障

| 现象 | 排查 |
|------|------|
| `curl: connection refused` | `docker compose ps`、`docker compose logs --tail=100`；确认端口未被占用：`lsof -nP -iTCP:8721 -sTCP:LISTEN` |
| `/healthz` 200、`/readyz` 503 | 看 `checks` 字段与日志：`db` 失败多为权限/磁盘；`migration` 失败为 schema 版本不匹配，通常是镜像与数据目录版本不一致 |
| 容器启动即退出 | `docker compose logs echuan`；常见原因：数据目录不可写、`state.db` 损坏、端口冲突、配置语法错误 |
| `database is locked` | 确认没有多个实例共用同一数据目录；SQLite 写池固定为 1，正常不会出现 |
| 磁盘增长 | `du -sh ~/echuan-v2-data/*`；`objects/` 为内容寻址、只增不减，清理需先确认无材料引用 |
| 时区不对 | 镜像已装 `tzdata`，通过 `.env` 的 `TZ` 控制；API 时间字段始终是 RFC3339 UTC |

常用诊断命令：

```bash
docker compose ps
docker inspect echuan-v2 --format 'restart={{.HostConfig.RestartPolicy.Name}} user={{.Config.User}}'
docker exec echuan-v2 id
docker exec echuan-v2 sh -c 'ls -ld /data; df -h /data'
docker exec echuan-v2 sqlite3 /data/state.db 'PRAGMA integrity_check;'
docker stats --no-stream echuan
```

---

## 9. 首次上线手册（curl 全流程）

以下命令在宿主机执行，依赖 `curl`、`jq`。把 `BASE` 换成实际地址。

> 解析 JSON 时统一用 `printf '%s\n' "$VAR" | jq ...`，**不要用 `echo "$VAR" | jq`**：
> zsh / POSIX sh 的 `echo` 会解释参数里的 `\n`（`body_md`/`summary_md` 常带 `\n`），
> 把一条 JSON 拆成多行，jq 报 control characters 错误，变量取值就变空了。

```bash
BASE=http://127.0.0.1:8721
JSON='Content-Type: application/json'
```

### 9.1 建产品

```bash
curl -fsS -X POST "$BASE/v1/products" \
  -H "$JSON" -H 'X-Actor: pm' \
  -d '{"product_id":"APP","name":"驿传","git_url":"git@example.com:APP.git"}' | jq
```

### 9.2 建项目并写需求（需求作为第一份材料）

```bash
curl -fsS -X POST "$BASE/v1/projects" \
  -H "$JSON" -H 'X-Actor: pm' \
  -d '{
        "product_id":"APP",
        "title":"登录页改版",
        "requirement_md":"# 需求\n\n- 登录页支持验证码\n- 保留原有账号密码登录\n"
      }' | jq
```

`requirement_md` **必填**：缺失或纯空白直接返回 400 `invalid_argument`（`details[].field=requirement_md`，消息 `is required`），不会先建出一个没有需求的项目。

返回中 `project_id` 为 `APP-1`（产品内自增）。项目创建即进入需求评审（`status` 为 `1` = `requirement_review`），版本 `1`，`requirement.material_id` 非空（正文已作为需求 v1 落地），`work_item_total` 为 `0`——**不再产生需求阶段工作项**，也**无需**再调 `/v1/projects/submit`。

改写需求正文（仅历史草稿项目与需求驳回返工场景需要；新建项目已经带齐需求，不用先调它）：

```bash
curl -fsS -X POST "$BASE/v1/projects/requirement?id=APP-1" \
  -H "$JSON" -H 'X-Actor: pm' \
  -d '{"body_md":"# 需求 v2\n\n- 验证码 60 秒倒计时\n"}' | jq
```

项目详情（`GET /v1/projects?id=`）只返回资料元信息，不返回正文；读需求正文用 `material_id` 走资料接口：

```bash
REQ_MATERIAL=$(curl -fsS "$BASE/v1/projects?id=APP-1" | jq -r '.requirement.material_id')
curl -fsS "$BASE/v1/materials?id=$REQ_MATERIAL"
```

方案同理：取 `.spec.material_id`（最后提交的单份方案）再请求 `/v1/materials`；全部方案当前版走 `GET /v1/projects/package?id=`。详情响应与需求长度无关，可以直接轮询。

### 9.3 提交需求评审（仅历史草稿项目 / 驳回返工）

新建项目已经在需求评审，**无需**调本接口：直接对当前版本调 `/v1/projects/decide` 即可（见下）。对新建项目调 `submit` 只会得到 409 `invalid_state`。

在需求阶段，`POST /v1/projects/submit` 只在两种场景需要（方案 / 任务拆分草稿的提交评审同样走这个接口，见 9.4）：

- **历史草稿项目**（`requirement_draft`，状态 `0`）：需求文档已存在，但还没进需求评审；
- **需求驳回返工后**：需求评审被驳回（`requirement_review` → `requirement_draft`）时，平台会在同一事务里补一张 `queued` 的需求返工卡（`kind=requirement`、`priority=990`）；改写需求正文后用它回到评审。

```bash
# 仅适用于上面两种场景；新建项目不要执行这一句
curl -fsS -X POST "$BASE/v1/projects/submit?id=APP-1" \
  -H 'X-Actor: pm' | jq '.status_name'    # requirement_review
```

需求评审通过后项目进入 `spec_draft`：

```bash
REQ_VER=$(curl -fsS "$BASE/v1/projects?id=APP-1" | jq -r '.version')
curl -fsS -X POST "$BASE/v1/projects/decide?id=APP-1" \
  -H "$JSON" -H 'X-Actor: pm' -H "If-Match: $REQ_VER" \
  -d '{"decision":"approve"}' | jq '.status_name'    # spec_draft
```

### 9.4 提交技术方案

```bash
SPEC=$(curl -fsS -X POST "$BASE/v1/projects/specs?id=APP-1" \
  -H "$JSON" -H 'X-Actor: agent:cto' \
  -d '{"body_md":"# 方案\n\n1. 新增验证码组件\n2. 增加接口限流\n"}')
printf '%s\n' "$SPEC" | jq
SPEC_VER=$(printf '%s\n' "$SPEC" | jq -r '.project_version')
```

方案写好后提交评审：

```bash
curl -fsS -X POST "$BASE/v1/projects/submit?id=APP-1" \
  -H 'X-Actor: pm' | jq '.status_name'    # spec_review
```

### 9.5 方案通过 → 进入任务拆分

```bash
curl -fsS -X POST "$BASE/v1/projects/decide?id=APP-1" \
  -H "$JSON" -H 'X-Actor: pm' -H "If-Match: $SPEC_VER" \
  -d '{"decision":"approve"}' | jq '.status_name'    # tasks_draft
```

### 9.6 批量添加任务卡

```bash
PLAN=$(curl -fsS -X POST "$BASE/v1/projects/plans?id=APP-1" \
  -H "$JSON" -H 'X-Actor: agent:cto' \
  -d '{"tasks":[
        {"title":"实现验证码登录","body_md":"# 实现\n\n- 前后端联调\n","priority":10},
        {"title":"回归验证","body_md":"# 验证\n\n- 跑全量测试\n","priority":5,"depends_on":[1]}
      ]}')
printf '%s\n' "$PLAN" | jq
PLAN_VER=$(printf '%s\n' "$PLAN" | jq -r '.project_version')
```

`depends_on` 使用清单内的序号（从 1 开始）。

### 9.7 任务批次通过 → 进入待完成

```bash
curl -fsS -X POST "$BASE/v1/tasks/review?project_id=APP-1" \
  -H "$JSON" -H 'X-Actor: pm' \
  -d '{"decision":"approve"}' | jq '.status_name, .ready_tasks'    # pending_done, N
```

任务自动变为 `ready`，等待 Worker 领取。

### 9.8 领取任务

```bash
CLAIM=$(curl -fsS -X POST "$BASE/v1/tasks/claim" \
  -H "$JSON" -H 'X-Actor: agent:worker' \
  -d '{"product":"APP"}')
printf '%s\n' "$CLAIM" | jq
TASK_ID=$(printf '%s\n' "$CLAIM" | jq -r '.task.id')
LEASE_ID=$(printf '%s\n' "$CLAIM" | jq -r '.lease.lease_id')
```

无任务时返回 `204`（空响应体）。

### 9.9 提交报告

```bash
REPORT=$(curl -fsS -X POST "$BASE/v1/tasks/report?id=$TASK_ID" \
  -H "$JSON" -H 'X-Actor: agent:worker' \
  -d "{\"lease_id\":\"$LEASE_ID\",\"summary_md\":\"# 完成\n\n- 已实现并自测\n\"}")
printf '%s\n' "$REPORT" | jq '.status_name, .version'
TASK_VER=$(printf '%s\n' "$REPORT" | jq -r '.version')
```

### 9.10 验收任务

```bash
curl -fsS -X POST "$BASE/v1/tasks/decide?id=$TASK_ID" \
  -H "$JSON" -H 'X-Actor: pm' -H "If-Match: $TASK_VER" \
  -d '{"decision":"accept"}' | jq '.status_name'    # done
```

### 9.11 人工完成项目

重复 9.8–9.10 处理剩余任务。最后一张卡结清（验收或放弃）后，项目**停在 `pending_done`**，
不会自行收工；`completed` 只由人工调用完成接口写入，项目级验收因此是一次显式动作。

```bash
# 1. 读当前项目：结清后停在 pending_done；If-Match 要用的版本取自这里的 .version
PROJECT=$(curl -fsS "$BASE/v1/projects?id=APP-1")
printf '%s\n' "$PROJECT" | jq -r '.status_name'                    # pending_done
PROJECT_VER=$(printf '%s\n' "$PROJECT" | jq -r '.version')

# 2. 人工完成：If-Match 必填（取自 GET /v1/projects?id=<id> 的 .version），X-Actor 不能是 agent:*
curl -fsS -X POST "$BASE/v1/projects/complete?id=APP-1" \
  -H "$JSON" -H 'X-Actor: human:pm' -H "If-Match: $PROJECT_VER" \
  | jq '.status_name, .version, .last_actor'                       # completed, <VER+1>, human:pm
```

失败语义：缺 `If-Match` 或格式非法 → `400 invalid_version`；版本过期 → `409 invalid_version`；
项目不处于 `pending_done` 或仍有未结清工作项 → `409 invalid_state`（message 带未结清数量）；
`X-Actor: agent:*` → `403 agent_forbidden`。项目一旦 `completed` 即终态，不再接受新工作项。

### 9.12 查看整体状态

```bash
curl -fsS "$BASE/v1/inbox" | jq
curl -fsS "$BASE/v1/projects?product_id=APP" | jq
curl -fsS "$BASE/v1/tasks?project_id=APP-1" | jq
```

---

## 10. 镜像基线

<!-- IMAGE_BASELINE_START -->
构建环境：macOS arm64 / Docker 27.4 / BuildKit v0.17.3，`echuan-v2:local` 镜像：

| 项 | 数值 |
|----|------|
| 镜像体积 | **23.7 MB**（23,680,349 bytes） |
| 基础层 alpine:3.20 | 8.82 MB |
| apk（ca-certificates + tzdata + sqlite） | 3.65 MB |
| echuan 二进制 | 11.2 MB（11,206,818 bytes，`-s -w`） |
| 构建上下文 | 约 1.2 MB（`.dockerignore` 排除 node_modules/.git/data/dist） |

```
$ make docker-size
echuan-v2:local: 23680349 bytes
```
<!-- IMAGE_BASELINE_END -->

体积组成（层大小）：alpine 基础层 8.82 MB + apk 运行时依赖 3.65 MB + Go 单二进制 11.2 MB。
运行镜像内**不含** go / node / pnpm：

```bash
$ docker run --rm echuan-v2:local sh -c 'command -v go; command -v node; command -v pnpm'
# 无输出
```

回归方式：

```bash
make docker-size
docker image inspect echuan-v2:local --format '{{.Size}} bytes'
```

若体积明显上涨，检查是否误把构建工具链或前端 `node_modules` 带进运行镜像：

```bash
docker run --rm echuan-v2:local sh -c 'command -v go; command -v node; command -v pnpm'   # 应为空
```

---

## 11. 阶段自动结算（issue #250）

一个阶段的业务任务全部收尾之后，平台在**同一笔写事务**里自动派出该阶段的结算卡，并在阶段时间线上记一条带 `source=auto` 的 `settle` 条目。口径见 PRD v0.2（issue #250）与技术方案 v0.1 §3.1 / §3.4；本节只写值班要看的东西：开关与止损、日志字段、自动触发率查询、已知局限。

### 11.1 开关与止损

| 键 | 环境变量 | 默认 | 说明 |
|---|---|---|---|
| `stage_auto_settle` | `ECHUAN_STAGE_AUTO_SETTLE` | `true` | 自动派结算总开关；关掉后不自动派结算，人工按钮与其余行为一律不变 |

- 关闭方式：YAML 写 `stage_auto_settle: false`，或设环境变量 `ECHUAN_STAGE_AUTO_SETTLE=false`，然后**重启进程**（配置只在启动时读取一次）。
- 关掉之后消失的只有一件事：任务进入终态（验收通过 / 免审交付）时不再自动派结算。人工「派结算 / 重派结算」按钮、推进 / 回退 / 末段完成、审核卡、结算交付与阶段行写入全部照旧。
- **这是派生出错时的唯一止血动作**。派生路径跑在验收 / 免审交付的写事务内，它报错时整笔写入回滚（任务停在 `in_review`，阶段没有结算卡）。此时关开关并重启，同一个请求立刻恢复正常。
- 自动派失败在 HTTP 上是独立错误码 `auto_settle_failed`（500），与普通验收失败可分：看到它说明该关开关，而不是让客户端重试。
- 开关只管「以后不再自动」：不回收已派出的结算卡，也不撤销阶段行上已有的结算结果。

### 11.2 日志字段清单

自动派结算的日志统一 `msg=stage_settle`，一行对应一次决策（stdout 的结构化 JSON）：

| 字段 | 出现时机 | 含义 |
|---|---|---|
| `event` | 必有 | `auto-dispatch`（新派出）／`auto-skip`（按判据跳过或复用）／`dispatch-failed`（派生自身报错） |
| `stage_id` | 判定进入某阶段之后 | 阶段业务编号（`ps_...`） |
| `project` | 同上 | 项目业务编号（`p_...`） |
| `settle_task` | dispatch 与 skip 里的复用 | 结算卡业务编号（新卡或复用的那张） |
| `source` | 三种事件都有 | 恒为 `auto`（人工派出的日志不看这个字段） |
| `reason` | 仅 `auto-skip` | 未派出的那一条判据，取值见下表 |
| `task` | 仅 `dispatch-failed` | 触发这次派生的业务卡编号 |
| `error` | 仅 `dispatch-failed` | 派生返回的错误原文 |

`auto-skip` 的 `reason` 取值（PRD §4.1 六条里能说「不」的那几条）：

| reason | 含义 | 值班该做什么 |
|---|---|---|
| `project is closed` | 项目已关闭 | 正常 |
| `stage is not open` | 该阶段不是当前阶段 | 正常 |
| `stage already settled` | 阶段已有结算结果 | 想再算一次就在 Web 上点「重派结算」 |
| `stage never had a business card` | 阶段只有编排卡，没有业务任务 | 正常（PRD §2.1 第 2 条） |
| `stage still has unfinished business cards` | 还有未完成的业务卡（等待 / 可领取 / 处理中 / 待审核） | 正常：等最后一张收尾 |
| `settlement already running` | 已有未结束的结算卡，复用不新建 | 正常 |

> 还有两条判据发生在拿到阶段之前，**不写日志行**：收尾的是平台卡（编排 / 结算），或卡属于阶段层之前的历史数据（`tasks.project_stage_id` 为空）。没有阶段可指的行只会稀释有判据信息的行，这两类情况看卡片类型就能判断。

排查「为什么没自动派」的顺序：先看这一行日志（有 `reason` 就是判据不满足，不是缺陷）→ 没有日志再看开关（启动 banner 的 `settlement switch loaded`）→ 都不是再查 `dispatch-failed`。

### 11.3 自动触发率（可直接执行）

分子：观察窗口内**被自动派出过结算**的阶段数；分母：观察窗口内**实际派出过结算**的阶段数（人工 + 自动）。两者都按阶段去重——同一阶段多次触发只计一次。

```bash
# 数据文件默认在 <data_dir>/state.db（容器内 /data/state.db）
sqlite3 /data/state.db <<'SQL'
-- 窗口起点：按需替换成 UTC ISO8601（下面两处都要改）
-- since = '2026-12-01T00:00:00.000Z'

-- 分子：窗口内被自动派出过结算的阶段数
SELECT COUNT(DISTINCT ps.id) AS auto_stages
  FROM project_stages ps, json_each(ps.notes_json) n
 WHERE json_extract(n.value, '$.action') = 'settle'
   AND json_extract(n.value, '$.source') = 'auto'
   AND json_extract(n.value, '$.at') >= '2026-12-01T00:00:00.000Z';

-- 分母：窗口内实际派出过结算的阶段数（人工 + 自动，按阶段去重）
SELECT COUNT(DISTINCT ps.id) AS all_stages
  FROM project_stages ps, json_each(ps.notes_json) n
 WHERE json_extract(n.value, '$.action') = 'settle'
   AND json_extract(n.value, '$.at') >= '2026-12-01T00:00:00.000Z';
SQL
```

自动触发率 = 分子 ÷ 分母。两条 SQL 依赖 SQLite 的 JSON 函数（`json_each` / `json_extract`）：仓库里 `internal/api/v3_auto_settle_api_test.go` 的 `TestAutoSettleMetricsSQL` 跑的就是这两条，构建不支持 JSON 函数时该测试先红。

**口径局限（别把它当精确值）**：

- 分母覆盖的是「**实际派出过结算**的阶段」，不是严格意义的「满足六条的阶段」。条件满足但没派出（开关关闭、派生缺陷）的阶段不进分母 → 自动率可能**虚高**；关开关的时间窗要和数字对账。
- 条件满足后由人补派的阶段进分母、计为人工 → 自动率偏低，这是设计意图（与「人手补」对照），不是缺陷。
- 功能上线前的旧 `settle` 条目没有 `source`，读侧视为人工：只进分母、不进分子，偏差方向是**低估**自动率，安全。
- 没有数据迁移、没有回填：旧记录不补 `source`，也不会被改写。

### 11.4 已知边界

- **不回溯**：打开开关不会给历史阶段补派结算，进程启动也没有扫描逻辑（关开开关 + 重启不产生新卡）。
- 同一阶段同时只有一张未结束的结算卡：批量验收（多张同批进入终态）只产生一张——同批里除最后一张外都是「还有未完成业务卡」被跳过，建卡之后再出现的终态事件才走复用。
- 不自动推进 / 不自动收尾末段 / 不自动关项目；末段结算完仍要人点「完成」。
- 失败与取消的任务不阻塞结算（沿用平台今天的行为，本期不新增判定）。
- 结算卡没人领取、结算交付反复失败都没有新告警：这类阶段停在「结算中」，看板可见，靠人兜。

---

## 12. 结算完成 IM 通知（issue #250 §3.3）

结算交付事务**提交之后**，平台把一条**七行纯文本**消息发到 `im.allowed_chat_ids[0]`（与审核卡同一个会话）。它不是卡片：没有按钮、没有卡片 JSON，首行固定是「驿传｜阶段结算完成」，与审核卡（交互卡片、有通过 / 打回按钮）在形态与文字上都不同。口径见技术方案 v0.1 §3.3 / §3.5 / §9 / §10。

### 12.1 触发、投递与止损

| 项 | 值 |
|---|---|
| 触发点 | 结算交付（`POST /v1/tasks/report` 交付结算卡）**事务提交成功后**；不在事务里，也不在派生路径里 |
| 投递形态 | 进程内有界队列（容量 64）+ 单消费者 goroutine + 单条 5 s 超时 |
| 失败 | 只记日志：**不重试、不回填、不影响结算落库与任务状态** |
| 队列满 / 进程关闭 | 丢弃该条并记 warn（`reason=queue full` / `shutdown`） |
| 发到哪个会话 | `im.allowed_chat_ids[0]`（多群配置只发第一个，不新增分发与配置项） |
| 受哪个开关影响 | `im.enabled=false` 时不发（debug 日志 `notify-skip`）；`stage_auto_settle=false` 时也不发（§3.2：关掉开关时「自动派结算」与「结算完成通知」一起消失） |
| **不受什么影响** | **不读 `quiet_hours`**：通知路径上没有任何时钟判断，23:30 交付与 09:00 交付走同一条路径（AC9）。**不要在通知路径上加免打扰判断**——加了这条验收就红 |

七行取值与兜底（§3.3 字段表）：

| 行 | 内容 | 取不到时 |
|---|---|---|
| 1 | `驿传｜阶段结算完成` | 常量 |
| 2 | `项目：<项目名称>` | 名称空则写项目业务编号（如 `APP-1`） |
| 3 | `阶段：第 N 段（共 M 段）· <阶段显示名>` | 分母缺失只写「第 N 段」；显示名缺失只写段位 |
| 4 | `结算：已交付 · <平台本地时间> · 来源：自动派出 / 人工派出` | 时间取阶段行 `settled_at`（交付时间就是落库时间）；来源取该阶段时间线最后一条 `settle` 条目的 `source`，旧记录无该字段即人工 |
| 5 | `任务：完成 X 张，取消 Y 张`（只数业务卡，0 也写） | — |
| 6 | `遗留问题：K 条`（结算 `issues` 数组长度，0 写「0 条」） | — |
| 7 | 配了 `web_base_url`：`下一步：去 Web 打开这个项目，决定推进还是回退（最后一段是完成）：<base>/#/projects/<项目编号>`（可点链接）；没配：同一句话但落点是纯文字「去 Web 打开项目 <编号>」 | 见 §12.7 U1 |

### 12.2 日志字段清单

通知相关日志同样是 `msg=stage_settle` 的结构化行：

| event | 级别 | 何时 | 关键字段 |
|---|---|---|---|
| `notify-sent` | INFO | 发送成功 | `stage_id`、`project`、`message_id` |
| `notify-failed` | WARN | 发送失败 / 超时（**不重试**） | `stage_id`、`project`、`error` |
| `notify-dropped` | WARN | 队列满、关闭时未及消费、组装失败 | `stage_id`、`project`、`reason`（`queue full` / `shutdown` / `assemble failed`），组装失败另带 `error` |
| `notify-skip` | DEBUG | 没有通知通道（IM 关）或开关关 | `stage_id`、`project`、`reason`（`im disabled` / `stage_auto_settle is off`） |

排查「结算交付了但群里没消息」的顺序：`notify-failed`（发不出去：凭据 / 网络）→ `notify-dropped`（队列满或进程正在关）→ `notify-skip`（IM 关 / 开关关）→ 都没有则看 `im.enabled` 与 `allowed_chat_ids` 是否为空。

> `notify-skip` 是 **DEBUG** 级：默认 `log_level: info` 下**看不到这一行**。要么把 `log_level` 临时调到 `debug` 再重启，要么用等价的可观察事实判断——「该阶段行 `settled_at` 已写入、任务已 done（结算照常落库）」且**没有任何 `notify-sent` / `notify-failed` / `notify-dropped` 行**，就是「通知被跳过」而不是「发了但失败」。

### 12.3 两条指标 SQL（可直接执行）

**指标一·自动触发率** = 分子 ÷ 分母（窗口内按阶段去重）：

```bash
sqlite3 -readonly /data/state.db <<'SQL'
-- 窗口起点：按需替换成 UTC ISO8601（下面两处都要改）
-- since = '2026-12-01T00:00:00.000Z'

-- 分子：窗口内被自动派出过结算的阶段数
SELECT COUNT(DISTINCT ps.id) AS auto_stages
  FROM project_stages ps, json_each(ps.notes_json) n
 WHERE json_extract(n.value, '$.action') = 'settle'
   AND json_extract(n.value, '$.source') = 'auto'
   AND json_extract(n.value, '$.at') >= '2026-12-01T00:00:00.000Z';

-- 分母：窗口内实际派出过结算的阶段数（人工 + 自动，按阶段去重）
SELECT COUNT(DISTINCT ps.id) AS all_stages
  FROM project_stages ps, json_each(ps.notes_json) n
 WHERE json_extract(n.value, '$.action') = 'settle'
   AND json_extract(n.value, '$.at') >= '2026-12-01T00:00:00.000Z';
SQL
```

**指标二·通知覆盖率** = 发送成功条数 ÷ 结算交付条数。分母可查库，分子只在日志里（本期不引入指标系统）：

```bash
# 分母：窗口内已交付的结算（阶段行上的结算结果）
sqlite3 -readonly /data/state.db <<'SQL'
SELECT COUNT(*) AS settled_stages
  FROM project_stages
 WHERE settled_at IS NOT NULL AND settled_at <> ''
   AND settled_at >= '2026-12-01T00:00:00.000Z';
SQL

# 分子：发送成功条数（按 stage_id 去重；日志是 stdout 的结构化 JSON）
grep '"event":"notify-sent"' <进程日志> | \
  sed -n 's/.*"stage_id":"\([^"]*\)".*/\1/p' | sort -u | wc -l
```

**为什么通知覆盖率是下界**：分母是「窗口内交付过结算的阶段数」，它没有排除两类**本来就不该发**的结算——① 交付时 `im.enabled=false`（没有通知通道）② 交付时 `stage_auto_settle=false`（开关关掉时通知一起消失）。这两类进了分母却不可能出现在分子里，所以比值只会偏低，是真实应发覆盖率的**下界**；要变成等值，得先按日志里的 `notify-skip` 原因把它们从分母里剔掉（本期不做，随 U2 一起复核）。另有一类方向不同的偏差：发送失败（`notify-failed`）会压低分子，那属于真丢消息，不该被排除。

### 12.4 部署、灰度与回退

- 无新依赖、无 DDL、无迁移：纯文本消息走已有的飞书 SDK。
- 灰度：先在测试环境打开 `stage_auto_settle` 跑通 AC1–AC13（§12.6 记录），再上生产；生产首次开启前必须完成 §12.5 的止血演练。
- 回退：`stage_auto_settle: false`（或 `ECHUAN_STAGE_AUTO_SETTLE=false`）→ 重启。消失的是「自动派结算」与「结算完成通知」两件事，人工按钮、审核卡、推进 / 回退 / 结算交付全部照旧。

### 12.5 止血演练记录（2026-12-03，本阶段门禁）

环境：临时库 `/workspace/.verify/t_01M8X1T1GBBNGZQEDX2AJJQ2FW/data/state.db`，二进制由本分支 `go build ./cmd/echuan` 产出，监听 `127.0.0.1:18801`，配置 `im.enabled=true` + 假凭据（环境无可用测试群），未触碰 live 实例 `echuan:8720`。

| 步骤 | 命令 / 动作 | 实际观察 |
|---|---|---|
| 1 注入故障 | `sqlite3 state.db` 把当前 open 阶段的 `notes_json` 改成 `{not json`（模拟派生路径自身报错，做法同 t_01M8X1T1GB2M20AVHS9SX5GGRY 第 9 条） | 更新成功，该阶段时间线不可解析 |
| 2 复现连坐 | `POST /v1/tasks/decide`（approve 该阶段最后一张业务卡） | **500 `auto_settle_failed`**，message 是 `v3: automatic settlement dispatch failed: v3: decode notes of stage 2: invalid character 'n' looking for beginning of object key string`；日志一行 `{"event":"dispatch-failed","task":"t_01M8X6FENZVXSB8EFKT461HMQZ","source":"auto"}`；任务仍 `in_review`、阶段仍 `open`（整笔回滚） |
| 3 止血 | 改 `stage_auto_settle: false` → 重启（`kill -TERM` + 起进程） | 启动行 `{"msg":"settlement switch loaded","stage_auto_settle":false,"web_base_url_configured":false}` |
| 4 验证恢复 | 同一个 `POST /v1/tasks/decide` | **200**，卡变 `done`，该阶段结算卡数 = 0，日志无 `dispatch-failed` |
| 5 还原 | 把演练改坏的时间线恢复成原值 `[{"action":"opened",...}]`，开关改回 `true` 重启 | 启动行 `stage_auto_settle:true`；随后该阶段正常自动派出 1 张结算卡 |

耗时：注入故障（05:37:05.63 观察到 500）→ 关开关重启 → 同一请求恢复 200（05:37:12.76），**操作链路约 7.1 s**；其中进程停机到新进程就绪约 0.02 s，其余是执行脚本的周转。结论：关开关是秒级可用的断路器，验收立刻恢复。

### 12.6 本阶段上线门禁：AC1–13 逐条记录（2026-12-03）

证据形态两种，逐条注明：**进程级**＝真实二进制 + 真实 HTTP 接口 + 临时库（`/workspace/.verify/t_01M8X1T1GBBNGZQEDX2AJJQ2FW/`，日志 `run-*.log`）；**用例级**＝仓库既有 `go test` 入口（真实 sqlite + 真实路由；通知的「发送」用注入 sender，文本即群消息正文）。真实飞书群实发需测试应用凭据，本环境没有 → 见 §12.7。

| AC | 判定动作 | 实际观察 |
|---|---|---|
| 1 最后一张之外不派 | 进程级：两张业务卡，先验收通过一张 | 该阶段未结束结算卡 = 0，`settle` 时间线条目 = 0 |
| 2 最后一张自动派、只一张 | 进程级：再验收通过第二张 | 未结束结算卡 = 1，`settle` 条目 1 条且 `source=auto`；日志 `{"event":"auto-dispatch","settle_task":"t_01M8X6D10C21…"}` |
| 3 人工点派结算复用 | 用例级 `TestAutoSettleDispatchesOnTheLastCard`（真实路由） | 点「派结算」返回同一张卡的 `task_id`，卡数仍为 1（PASS） |
| 4 开关关闭时人工可派 | 进程级（§12.5 第 3–4 步）+ 用例级 `TestAutoSettleSwitchOffOverHTTP` | 开关关后同一验收请求 200、不派结算卡；人工按钮仍能派出（PASS） |
| 5 0 业务任务不派 | 用例级 `TestAutoSettleSkipsAStageWithOnlyPlatformCards` | 只有编排卡的阶段验收后无结算卡（PASS）；另见 §12.5 第 4 步「恢复后该阶段结算卡 0 张」 |
| 6 已结算后不自动重派 | 进程级：结算已交付后，同阶段再建一张业务卡并验收通过 | 未结束结算卡 = 0（不重派）；想重算只能点「重派结算」 |
| 7 通知七行、无按钮 | 用例级 `TestSettleNotificationOverHTTP`（日志原文见下） | 1 条消息、7 行、正文无 `{` 也无 `interactive`；未配基地址时第 7 行为纯文字指引 |
| 8 遗留 0 条 | 用例级 `TestSettleNotificationEmptyIssuesOverHTTP` | 第 6 行 `遗留问题：0 条`（PASS） |
| 9 23:30 也当场发 | 用例级 `TestSettleNoticeAt2330IsSent`（注入时钟 23:30）+ `TestRenderSettleNoticeIgnoresQuietHours` | 通知照发（1 次发送、`notify-sent`），第 4 行时间 = 23:30；23:30 与 09:30 的正文除时间戳外逐行相同。**环境不允许改系统时钟（U5），故用注入时钟**；实现上通知路径不读 `quiet_hours`，所以这是构造性满足 |
| 10 IM 关、自动结算开 | 进程级（`im.enabled=false` 重启）：验收通过该阶段最后一张业务卡，再交付结算 | 结算卡**照常自动派出**（1 张，`auto-dispatch`）；日志 `{"event":"notify-skip","reason":"im disabled"}`，`notify-sent/failed/dropped` 各 0 |
| 11 末段通知照发、不自动完成 | 用例级 `TestSettleNotificationOnTheLastStageOverHTTP`（closing 阶段） | 通知发出（PASS）；阶段仍 `open`、`done_at = null`、项目仍 `open`，仍需人点「完成」 |
| 12 重启不补派 | 进程级：开关开 + 重启（同库） | 重启日志 `auto-dispatch` 0 次、`notify-*` 0 行；任务与阶段状态与重启前一致 |
| 13 关再开不产生第二张 | 进程级：关开关重启（该阶段结算卡 0）→ 开开关重启 → 再发生一次终态事件 | 关→开之间没有补派；该阶段结算卡总数 1（新终态事件那一张），没有第二张 |

AC7 用例级日志原文（`go test ./internal/api/ -run TestSettleNotificationOverHTTP -v` 的 `t.Logf`）：

```text
驿传｜阶段结算完成
项目：通知项目
阶段：第 1 段（共 3 段）· 立项
结算：已交付 · 2026-12-03 05:34 · 来源：自动派出
任务：完成 2 张，取消 0 张
遗留问题：2 条
下一步：去 Web 打开项目 APP-1，决定推进还是回退（最后一段是完成）
```

两条指标在本次门禁库上的实测值（窗口 `since=2026-12-01`）：

| 指标 | 分子 | 分母 | 值 |
|---|---|---|---|
| 自动触发率 | `auto_stages = 2` | `all_stages = 2` | 100%（该库两次结算都是自动派出，无人工补派） |
| 通知覆盖率 | `notify-sent = 0` | `settled_stages = 2` | 0%（本环境假凭据发不出去：1 次 `notify-failed`、1 次 `notify-skip im disabled`；换到注入 sender 的用例级，同一批 4 条交付对应 4 条 `notify-sent` = 100%）。这正是 §12.3 说的下界：分母没排除「IM 关」与「发送失败」两类 |

### 12.7 未覆盖项与未决结论

- **未覆盖**：真实飞书群实发。本环境 `im.enabled=false`、`app_id/app_secret` 空、`allowed_chat_ids` 空，没有可用测试群。因此「群里看到的样子」只能等凭据到位后人工复核一次（AC1 / AC5 的隔离性已用假凭据与注入 sender 覆盖）。
- **U1（PM / OWNER 定）**：未配 `web_base_url` 的环境里，AC7「通知须含 Web 入口」按**纯文字指引**判定（第 7 行仍给出「去 Web 打开项目 <编号>」），配置后按可点链接判定。本阶段按前者验收，不自行改 AC。
- **U5（OWNER / 运维定）**：验收环境是否允许改系统时钟。本阶段不依赖它：AC9 用注入时钟的单测覆盖，实现上也没有任何时钟判断。
- **JSON 函数实测**：本仓库 SQLite 构建支持 `json_each` / `json_extract`（§12.3 两条 SQL 在真实库上跑出上述数字；仓库内 `TestAutoSettleMetricsSQL` 与本次门禁都通过）。上一张卡的结论「可用、未退化」本次未被打翻。
