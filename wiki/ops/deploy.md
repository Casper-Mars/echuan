# 运维页：部署

交付形态只有一种：Docker 镜像 + 单二进制。

## 镜像与容器

- 三阶段构建；运行镜像里没有 go / node / pnpm。
- 非 root，UID/GID `10001`（`Dockerfile#USER 10001:10001`）；Linux 宿主挂载数据目录后要 `chown -R 10001:10001`。
- 容器内 `0.0.0.0:8720`，宿主只绑回环 `127.0.0.1:8721`（`docker-compose.yml#127.0.0.1`）。平台无鉴权，别开到公网。

## 配置

环境变量 `ECHUAN_*` > YAML > 默认值；只认 `.yaml` / `.yml`。启动即校验：时长必须为正、`worker_retention` 严格大于 `worker_ttl`、`flow` 子树对未知字段严格。

## 探针

`/healthz` 进程活；`/readyz` 库可写且迁移匹配（compose healthcheck 打的就是它）；`/version` 版本与 commit。

## 备份与恢复

- 备份只读、随时可跑：`scripts/backup.sh#VACUUM INTO` 取事务一致快照，再 rsync 素材与工作区。
- 恢复中断服务：`scripts/restore.sh#compose` down → 留当前副本 → 放回库与资料 → up → 等 `/readyz`（默认 90s）。只在回滚时用，先备份。

## 升级

备份 → `make docker-build` → `make docker-up` → 等 `/readyz` → 验 `/version`。迁移在启动时自动跑、只增不改；回滚靠恢复备份，不靠降级迁移。

`make docker-build` 收尾的 `docker builder prune` 与 `docker image prune` 是全局操作，见 [host-side-effects](../pitfalls/host-side-effects.md)。