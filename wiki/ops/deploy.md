# 运维页：部署与日常

**交付形态只有一个：Docker 镜像 + 单二进制。** 没有 systemd、没有裸跑二进制上线的路子。

## 镜像与容器（对着改之前先看这三行）

- 三阶段构建：前端（node）→ Go 编译（`go:embed` 打进二进制）→ 最小运行镜像；运行镜像里**没有** go / node / pnpm，只有二进制、时区、CA 和 `sqlite3` CLI。
- 非 root 运行，UID/GID 固定 `10001`（`Dockerfile#USER 10001:10001`）。Linux 宿主挂载数据目录后必须 `chown -R 10001:10001`，否则写库失败。
- 容器内监听 `0.0.0.0:8720`，宿主端口默认只绑回环：`127.0.0.1:8721`（`docker-compose.yml#127.0.0.1`）。别把端口开到公网——平台没有鉴权，`X-Actor` 只是身份声明。

## 配置

优先级：**环境变量 `ECHUAN_*` > YAML > 内置默认值**。只认 `.yaml`/`.yml`，传 `.toml` 直接报错。容器里 `configs/echuan.container.yaml` 只读挂到 `/etc/echuan/echuan.yaml`。

启动即校验：所有时长必须为正；`worker_retention` 必须**严格大于** `worker_ttl`，否则进程拒绝启动；`flow` 子树对未知字段严格（R1–R17）。

## 健康检查与验收

- `/healthz`：进程活着。
- `/readyz`：库可写 + 迁移版本匹配。**它就是 compose healthcheck 打的那个探针**，重启/恢复后要等它 200 才算好。
- `/version`：版本与 commit（构建时 `-ldflags` 注入）。

## 备份与恢复

- 备份只读、可随时跑：`scripts/backup.sh#VACUUM INTO` 用 SQLite 的 `VACUUM INTO` 在只读连接上取事务一致快照，再 rsync 素材与工作区；产物在 `$ECHUAN_BACKUP_ROOT/echuan-<时间戳>/`，同秒并发自动加后缀、上限 99 份。
- 恢复会**中断服务**：`scripts/restore.sh#compose` 先 `compose down`，保留当前数据副本，再放回库与资料，最后 `up -d` 并轮询 `/readyz` 最多 90s。只在确认回滚时执行，执行前先跑一次备份。

## 升级

顺序固定：备份 → `make docker-build` → `make docker-up` → 等 `/readyz` → 验 `/version`。迁移是启动时自动跑的，只增不改，回滚靠恢复备份而不是降级迁移。

## 两个全局副作用（不是本项目能收的）

`Makefile#docker-build` 收尾会执行 `docker builder prune -f` 与 `docker image prune -f`——两者都是**全机器**范围，会清掉本机其他项目的构建缓存与悬空镜像。见 [host-side-effects](../pitfalls/host-side-effects.md)。

## 权威在哪

首次部署、国内网络加速、冷热缓存耗时、curl 上线全流程这些逐条步骤在 `docs/deploy.md`（961 行）；ACR 镜像仓库接入在 `docs/deploy-acr.md`。本页只给顺序、判据和坑，不复制步骤。