# 运维页：部署

交付形态只有一种：Docker 镜像 + 单二进制。

## 镜像与容器

- 三阶段构建；运行镜像里没有 go / node / pnpm。
- 非 root，UID/GID `10001`（`Dockerfile#USER 10001:10001`）；Linux 宿主挂载数据目录后要 `chown -R 10001:10001`。
- 容器内 `0.0.0.0:8720`，宿主只绑回环 `127.0.0.1:8721`（`docker-compose.yml#127.0.0.1`）。平台无鉴权，别开到公网。

## 构建源（国内默认已加速）

四个下载源都能用 build-arg 覆盖，默认值已指向国内镜像：

| 依赖 | Dockerfile ARG | `.env` 变量 | 默认 |
|---|---|---|---|
| npm / pnpm | `NPM_REGISTRY` | `DOCKER_BUILD_NPM_REGISTRY` | `registry.npmmirror.com` |
| apk | `APK_MIRROR` | `DOCKER_BUILD_APK_MIRROR` | `mirrors.aliyun.com` |
| Go module | `GOPROXY` | `DOCKER_BUILD_GOPROXY` | `goproxy.cn` 优先 |
| 基础镜像 | `IMAGE_MIRROR` | `DOCKER_BUILD_IMAGE_MIRROR` | 空（走 daemon 的 registry-mirrors） |

三个坑：pnpm 11 不读 `npm_config_registry` 环境变量，必须显式 `--registry`；apk 源改写后若还残留官方域名会**直接失败**而不是回落；`IMAGE_MIRROR` 留空是故意的——带域名后 daemon 的镜像加速器就不参与了。

## 配置

环境变量 `ECHUAN_*` > YAML > 默认值；只认 `.yaml` / `.yml`。启动即校验：时长必须为正、`worker_retention` 严格大于 `worker_ttl`、`flow` 子树对未知字段严格。

## 探针

`/healthz` 进程活；`/readyz` 库可写且迁移匹配（compose healthcheck 打的就是它）；`/version` 版本与 commit。

## 备份与恢复

- 备份只读、随时可跑：`scripts/backup.sh#VACUUM INTO` 取事务一致快照，再 rsync 素材与工作区。
- 恢复中断服务：`scripts/restore.sh#compose` down → 留当前副本 → 放回库与资料 → up → 等 `/readyz`（默认 90s）。
- 恢复的坑见 [rollback-195](rollback-195.md)：只 `cp` 快照不删 `-wal` 会得到「`/readyz` 200 但空库」。

## 升级

备份 → `make docker-build` → `make docker-up` → 等 `/readyz` → 验 `/version`。迁移在启动时自动跑、只增不改；回滚靠恢复备份，不靠降级迁移。

`make docker-build` 收尾的 `docker builder prune` 与 `docker image prune` 是全局操作，见 [host-side-effects](../pitfalls/host-side-effects.md)。

## 排障

| 现象 | 先看 |
|---|---|
| connection refused | `docker compose ps`、端口占用（`lsof -nP -iTCP:8721 -sTCP:LISTEN`） |
| `/healthz` 200 但 `/readyz` 503 | 看 `checks` 字段：`db` 失败多为权限/磁盘，`migration` 失败是镜像与数据目录版本不一致 |
| 容器启动即退 | 数据目录不可写、`state.db` 损坏、端口冲突、配置语法错 |
| `database is locked` | 有没有两个实例共用同一数据目录；写池恒为 1 |
| 磁盘涨 | `du -sh <data_dir>/*`；`objects/` 内容寻址、只增不减，清前先确认无引用 |
| 时区不对 | 镜像带 `tzdata`，用 `TZ` 控制；API 时间字段恒为 RFC3339 UTC |

```bash
docker exec echuan sh -c 'ls -ld /data; df -h /data'
docker exec echuan sqlite3 /data/state.db 'PRAGMA integrity_check;'
```

> 仓库里**没有**当前 API 的上线 curl 手册。旧的那份（建产品→写需求→提交方案→任务批次→完成项目）是 v2 接口，`/v1/projects/specs`、`/v1/projects/submit`、`/v1/projects/complete`、`/v1/projects/package` 都已不存在，照抄会 404。要上线就按 `api/openapi.yaml` 与 [worker](../ops/worker.md) 的契约自己写。