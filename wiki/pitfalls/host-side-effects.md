# 坑：本机副作用（端口、数据目录、docker prune）

这三样都能造成不可逆损害，而且都不在代码里，只写在 AGENTS.md 和 Makefile 注释里。

## 1. 默认端口和数据目录可能是线上

本机 `8720` / `8721` 常被已部署的 `echuan` / `echuan-v2` 容器占用；默认数据目录 `~/.echuan` 可能装着线上数据。直接 `./echuan` 的结果可能是「起不来」，也可能是更糟的**读写线上库**。

开发一律两个变量一起给才是完全隔离：

```bash
DEV_DIR=$(mktemp -d)
ECHUAN_LISTEN=127.0.0.1:18720 ECHUAN_DATA_DIR=$DEV_DIR ./echuan
```

前端热更新还有个硬编码：`web/vite.config.ts#8721` 把 `/v1`、`/healthz`、`/readyz`、`/version` 的 proxy 指向 `127.0.0.1:8721`，**不会跟随**上面的 18720。要么让后端跑在 8721，要么临时改 proxy。

## 2. docker prune 是全局操作

`make docker-build`（锚点：`Makefile#docker-build`）收尾会执行 `docker builder prune -f` 与 `docker image prune -f`——两者都是**全机器**范围，会清掉本机其他项目的构建缓存与悬空镜像。这是既定取舍（AGENTS.md §10 写了理由），但动手前要知道。

## 3. 备份只读，恢复会断服

`scripts/backup.sh#VACUUM INTO` 是只读的，随时可跑。`scripts/restore.sh` 相反：它先 `compose down`，再放回库与资料，最后 `up -d` 并等 `/readyz`——**只在确认要回滚时执行**，且执行前先跑一次 backup 留住当前状态。