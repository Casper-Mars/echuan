# 运维页：回滚（以 0004 阶段层切换为例）

这一版（迁移 0004 / 配置 v3 / kit 0.9.0）的回滚是**镜像 + 库快照 + 配置三者一起退**，少退一样都起不来。

## 三步

```bash
docker compose stop echuan
# 1) 镜像：用事前留的 tag（推荐），或在旧 commit 上重建
#    .env 里把 ECHUAN_IMAGE 改成 echuan:pre-195 → docker compose up -d
# 2) 库：恢复升级前快照
scripts/restore.sh "$HOME/echuan-v2-backups/echuan-<升级前时间>"
# 3) 配置：退掉 configs/echuan.yaml 与 configs/echuan.container.yaml 两处
docker compose up -d && curl -fsS 127.0.0.1:8721/readyz
```

## 手工恢复的 WAL 陷阱（最容易翻车的地方）

非优雅停机（kill / OOM / 断电）后，没 checkpoint 的页只存在 `state.db-wal` 里，主库 `state.db` 可能只有 4 KB。此时只 `cp` 快照覆盖主库、把旧 `-wal` 留在原地，SQLite 下次打开会用旧日志覆盖刚恢复的内容——结果是**静默空库**：

- `cp` 后 `state.db` 与快照 sha256 完全一致，文件层面看不出问题；
- `/readyz` 返回 **200**，`checks.db` / `checks.migration` 都 ok；
- 但 `projects` / `project_stages` / `tasks` 全是 0。

所以顺序不能省：**先删三个伴生文件，再放快照**。

```bash
DATA=~/echuan-v2-data; BK=$HOME/echuan-v2-backups/echuan-<时间>
rm -f "$DATA/state.db" "$DATA/state.db-wal" "$DATA/state.db-shm" "$DATA/state.db-journal"
cp "$BK/state.db" "$DATA/state.db"
rsync -a --delete "$BK/objects/" "$DATA/objects/"   # 没有 rsync 就 rm -rf + cp -a
ls -l "$DATA" | grep state   # 期望只有 state.db，没有 -wal/-shm/-journal
```

`scripts/restore.sh#compose` 本身是对的（它会先 mv 走整个数据目录、最后删伴生文件）；上面是它不可用时的等价路径。

**回滚成功的判据不是 `/readyz` 200**，是行数：

```bash
sqlite3 "$DATA/state.db" "SELECT (SELECT COUNT(*) FROM projects)||'/'||(SELECT COUNT(*) FROM project_stages)||'/'||(SELECT COUNT(*) FROM tasks);"
```

## 组合矩阵

| 组合 | 结果 |
|---|---|
| 新镜像 + v2 配置 | 起不来：R13/R14 直接拒绝，退出码 1 |
| 旧镜像 + 新库（v4） | 起不来：schema 版本守卫（`schema version 4 is newer than ... 3`），**不是**老文档写的 `no such column` |
| 旧镜像 + 旧库快照 + v2 配置 | 目标态，能起 |

## 不可回滚判据

1. 清库那一刻起旧数据不可恢复——除非事前打了快照。**这是唯一的不可逆点。**
2. 0004 提交后结构层不能原地降级：旧二进制在新库上连启动都过不去。
3. 所以：**清库前没拿到合格快照 = 这一版没有回滚路径**，此时唯一正确的动作是停下补备份。