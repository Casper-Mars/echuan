# 坑：本机副作用

三件都能造成不可逆损害，且都不在代码里。

## 默认端口与数据目录可能是线上

本机 `8720` / `8721` 常被已部署容器占用，`~/.echuan` 可能装着线上数据。开发必须两个变量一起给：

```bash
DEV_DIR=$(mktemp -d)
ECHUAN_LISTEN=127.0.0.1:18720 ECHUAN_DATA_DIR=$DEV_DIR ./echuan
```

`web/vite.config.ts#8721` 把 `/v1`、`/healthz`、`/readyz`、`/version` 的 proxy 硬编码到 `127.0.0.1:8721`，**不跟随**上面的 18720。

## docker prune 是全局操作

`make docker-build`（`Makefile#docker-build`）收尾执行 `docker builder prune -f` 与 `docker image prune -f`，会清掉本机其他项目的构建缓存与悬空镜像。

## 备份只读，恢复断服

`scripts/backup.sh#VACUUM INTO` 只读；`scripts/restore.sh` 会 `compose down`，只在回滚时用，且先备份。