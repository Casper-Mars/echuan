# 坑：仓库里还有一整套 v2 死代码

`main` 只装 v3 服务，但 v2 编排层仍留在仓仓库里：从 `./cmd/echuan` 扫出 **412 个不可达函数**，分布在 61 个文件（43 个文件全部不可达）。

## 死代码最集中的地方

| 文件 | 不可达/总函数 | 性质 |
|---|---|---|
| `internal/store/work_item.go` | 32/32 | v2 工作项存储 |
| `internal/api/projects.go` | 23/23 | v2 项目 handler |
| `internal/app/im_bridge.go` | 23/23 | v2 IM 桥 |
| `internal/app/work_item.go` | 22/22 | v2 工作项服务 |
| `internal/app/project.go` | 21/22 | v2 项目服务（1 个函数仍活） |
| `internal/store/project.go` | 16/16 | 但 `store.Project` 类型仍被活代码引用 |
| `internal/app/worker.go` | 16/16 | v2 worker |
| `internal/im/poller.go` | 14/14 | v2 IM 轮询 |

## 三个后果

1. **九态项目状态机已经不在了，任务状态机也别照着 `taskstate` 认**：`internal/domain/project.go` 里那套 `requirement_review → spec_draft → spec_review → tasks_draft` 已在 issue 278 里整体删除，现役项目只有 `open`/`closed`。任务状态迁移的执行点在 `internal/store/v3`：按当前 status 判定（条件更新 `WHERE id = ? AND status = ?` 或 `status IN (…)`，也有先读后判），判不过即 `ErrInvalidTransition`。`internal/domain/taskstate` 是规则副本、**当前没有调用点**，且与执行点不完全一致：`in_review → failed` 只在副本里成立（`FailTask` 的守卫只接受 pending/ready/in_progress），`in_progress → done`（免评审交付 / 结算任务）与 `in_progress → ready`（租约过期回收）只在 store/v3 里成立——这是已登记的缺口（见 issue 278），不是你新发现的。历史提交里还会看到九态机，别照抄。
2. **改错文件不报错**：v2 的 `internal/app/project.go`、`internal/store/work_item.go` 仍在编译范围内，改完照样 build，运行时不走。
3. **不能一把 `git rm`**：43 个全死文件里混着活代码在用的共享类型（`domain.Project`、`domain.Material`、IM 的 `CardStore`/`Messenger`/`DocProvider`/`CardRecord`）——死的是函数层、活的是类型层。

## 改代码前的自检

接手任何函数前先问：它被 `cmd/echuan` 的装配链调到了吗？调不到就当它不存在，别在它上面加功能。

> 重扫方法（纪要）：`GOPROXY=https://goproxy.cn,direct GOSUMDB=off go run golang.org/x/tools/cmd/deadcode@latest ./cmd/echuan`。`sum.golang.org` 在本地不可达，必须换 goproxy + `GOSUMDB=off`。