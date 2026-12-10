# 坑：仓库里还有一整套 v2 死代码

`main` 只装 v3 服务，但 v2 编排层仍留在仓库里：从 `./cmd/echuan` 扫出 412 个不可达函数，分布在 61 个文件（清单见 `docs/tech/v2-dead-code-2026-11-23.md#死代码最集中的文件`）。

## 三个具体后果

1. **看到九态项目状态机会误判**。`internal/domain/project.go` 里那套 `requirement_review → spec_draft → spec_review → tasks_draft` 是 v2 的；现役项目只有 `open`/`closed`，阶段三态由 `internal/domain/taskstate` 之外的索引与 app 层约束。
2. **改错文件不会报错**。v2 的 `internal/app/project.go`、`internal/store/work_item.go` 仍在编译范围内，改完照样能 build，但运行时不走那条路。判断方法：从 `cmd/echuan` 顺着 `NewRouter` 的接线找，能连上的才是活代码。
3. **不能一把 `git rm`**。43 个全死文件里混着活代码在用的共享类型（`domain.Project`、`domain.Material`、IM 的 `CardStore`/`Messenger`/`DocProvider`/`CardRecord`），直接删会编译失败——死的是函数层、活的是类型层。

## 改代码前的自检

接手任何函数前先问：它被 `cmd/echuan` 的装配链调到了吗？调不到就当它不存在，别在它上面加功能。