# 坑：不可达函数是常态，但「删不得」的那 24 条要认得出

**现状（实测）**：`go run golang.org/x/tools/cmd/deadcode@v0.54.0 ./cmd/echuan` 在 `557b114`（2026-12-11 实测，go1.26.11）
上扫出 **24 条不可达函数 / 8 个文件**。这 24 条不是「没清完的债」，是 issue #278 里逐条定性为**保留**的存量，
每条都有调用点证据（出处见下文「保留的判定去哪看」）。

v2 编排层早已不在仓库里：三片清理提交 `bf009d9`（api 路由与 handler）、`da8a0b9`（app 编排服务层）、
`fc14dca`（store 与 IM 轮询层），日期 2026-11-23。清理前那次扫描的 412 条不可达函数**已清**
（2026-11-23 三片清理 + 后续几张治理卡，存量归到今天这 24 条保留项）。412 只是历史数字，不是现状——
本页上一版把它当现状写，正是 issue #278 要修掉的那句「文档在说谎」。

## 现状：24 条 / 8 文件（实测 2026-12-11 @ 557b114）

| 文件 | 条数 | 不可达函数 | 为什么保留 |
|---|---|---|---|
| `internal/domain/enum/enum.go` | 14 | `ProjectStatuses` `TaskKinds` `PlatformTaskKinds` `TaskStatuses` `MaterialKinds` `AttachmentRoles` `Decisions` `Events` `WorkerStates` `SubjectKinds`，`ParseTaskKind` `ParseEvent` `ParseWorkerState`，`valuesOf` | 这 10 个 `Xxxs()` 里 9 个由 `internal/store/enum_contract_test.go` 逐条比对 Go 值集与 migrations 的 CHECK 约束；`PlatformTaskKinds` 不进那份契约（由 `internal/domain/enum/enum_test.go` 与 `internal/app/v3/helpers_test.go` 用），3 个 `Parse*` 也只由 `internal/domain/enum/enum_test.go` 的通用契约与用例用；`valuesOf` 是这 10 个的唯一实现 |
| `internal/platform/ulid.go` | 3 | `DecodeULIDMillis` `decodeULID` `millisFromBytes` | `internal/platform/ulid_test.go` 用它们断言 NewULID 的毫秒前缀与同毫秒下的严格递增 |
| `internal/store/v3/task.go` | 2 | `CreateTask` `ReportTask` | 测试夹具入口（生产侧走 `CreateTaskTx` / `ReportTaskWithOutput`） |
| `internal/api/router_v3.go` | 1 | `RoutesV3` | 契约测试的唯一入口：`internal/contract/v3_routes_test.go` 与 `internal/api/v3_api_test.go` 靠它枚举全部 method+path |
| `internal/app/v3/worker.go` | 1 | `WorkerService.WithClock` | `WorkerService` 唯一的时间注入缝（同包 `Service.WithClock` 是另一个类型上的），`internal/app/v3/worker_name_test.go` 与 `internal/app/v3/worker_test.go` 靠它 |
| `internal/material/material.go` | 1 | `Writer.Read` | `internal/material/material_test.go` 用它校验内容寻址去重与路径逃逸 |
| `internal/store/material.go` | 1 | `CountMaterialsBySHA` | `internal/material/material_test.go` 用它断言「同内容写两次 = 2 个版本共用 1 个对象」 |
| `internal/store/v3/attachment.go` | 1 | `ListTaskAttachments` | `internal/store/v3/project_task_test.go` 用它断言附件落到 attachments 且 `role=input` |

## 门禁在哪

- **死代码**：`make lint-deadcode` → `scripts/lint-deadcode.sh`，基线 `scripts/deadcode-baseline.txt`。
  扫描口径是 `deadcode@v0.54.0 ./cmd/echuan`（不用 `./...`：只被测试引用的包不进二进制，不该算死代码）。
  比较是**单向 + 多重集**：当前比基线多出一条（含同一条多出的一次）即 FAIL 并点名「文件:符号」；基线里有、
  当前已经没有的只当忽略（只降不升，清理后不必回头改基线）。输出里出现任何无法归一化的行（编译诊断、工具自身
  报错）一律 FAIL——不许 fail-open，「本次 0 条」也会被显式提示。
- **静态检查侧**：`make lint-staticcheck` → `scripts/lint-staticcheck.sh`（staticcheck v0.8.2，基线
  `scripts/staticcheck-baseline.txt`，当前 6 条保留项）。本地未安装或版本不符时显式「已跳过」且不失败；
  CI 用 `REQUIRE_TOOL=1` 强制真跑。
- **CI**：workflow `go ci`（`.github/workflows/go-ci.yml`）有**四道门禁**（build / vet / test / deadcode + staticcheck）：
  `go build ./...` → `go vet ./...` → `CGO_ENABLED=0 go test ./... -count=1` → 死代码门禁（`make lint-deadcode`）
  + 静态检查门禁（`make lint-staticcheck`）。workflow 里另有 checkout / setup-go / `go install staticcheck` 这类
  准备 step，它们不算门禁（按 job step 数会数出 6）。触发条件是**所有** pull_request 加 push 到 main。
- `make lint` = `go vet` + 上述两道门禁，本地一把跑完。

## 重扫（钉版本，别用 @latest）

```bash
# 在项目根执行。sum.golang.org 在本地不可达，必须换代理并关 GOSUMDB
GOPROXY=https://goproxy.cn,direct GOSUMDB=off \
  go run golang.org/x/tools/cmd/deadcode@v0.54.0 ./cmd/echuan
```

- 版本必须与 `scripts/lint-deadcode.sh` 里钉死的 `TOOL` 一致：换版本 = 换诊断集合 = 换基线，条数会变。
- 归一化成与基线同格式（丢行列号，只留「文件:符号」）：
  `| sed -n 's/^\([^:]*\):[0-9]\{1,\}:[0-9]\{1,\}: unreachable func: \(.\+\)$/\1:\2/p' | LC_ALL=C sort`
- 不想手算：`make lint-deadcode` 会打出「当前 N 条 / 基线 M 条」。

## 保留的判定去哪看

- **仓内落点**：本页上面那张表的「为什么保留」列，加 `scripts/deadcode-baseline.txt` 头部的三类归因注释。
- **更细的历史出处是 PR #285 的描述**：33 行结论表（保留 24 / 删除 9），每行带调用点 `文件:行` 与可复制复跑的
  `git grep`。注意 PR 描述可以被编辑、也 grep 不到，引用时以仓库内这两处为准。删掉的那 9 条同时带走了
  `Clock` / `RealClock` / `WorkerIDPrefix` / `WorkerIDLength` 四个只服务它们的导出声明。
- 理由分三类：① 测试的唯一入口（`RoutesV3`）；② 枚举值面契约断言的输入（`internal/store/enum_contract_test.go` 对 9 个
  `Xxxs()` 比对 Go 值集与 migrations 的 CHECK 约束，删了断言行会变少；`PlatformTaskKinds` 与 3 个 `Parse*` 走
  `internal/domain/enum/enum_test.go`）；③ 被别的包的用例当夹具 / 校验器（`WorkerService.WithClock`、`Writer.Read`、
  `CreateTask`、`ReportTask` …）。
- **下次契约测试重构时要重新定性的候选**：`ParseEvent` / `ParseWorkerState` 这类「挂在通用契约 parse 缝上」的条目——
  删它们不是丢断言，而是让通用契约对 parse 的强制性降为可选（这条结论只在 PR #285 描述的「未覆盖 / 残留」第 3 条里，
  仓库内暂无第二个落点）。

## 改代码前的自检

1. **「不可达」不是「可以删」**：动手前按**限定 vs 非限定**分开数调用点，别用 `grep -rn '<符号>('`——它是子串匹配，
   会把别的包里的同名方法也算进去（`Service.CreateTask` 就散在 `internal/app/v3` 的用例里）。反例就在上面：
   `CreateTask` 在测试里共 **43 处 / 11 个文件**，两段分开数：
   · `internal/store/v3` 包内**非限定** 40 处 / 9 文件 ——
     `git grep -cE '(^|[^.[:alnum:]_])CreateTask\(' -- 'internal/store/v3/*_test.go'`（逐文件打印计数，九个文件相加 = 40）；
   · `internal/api` 里的**限定** `storev3.CreateTask(` 3 处 / 2 文件 ——
     `git grep -c 'storev3.CreateTask(' -- 'internal/api/*_test.go'`（1 + 2）。
   app 层 `Service.CreateTask`（`svc.CreateTask(` / `taskService.CreateTask(`）是**另一个符号**，不计入；
   删掉这 43 处等于重写一票现役断言。
2. **往不可达函数上加功能 = 写死代码**：生产装配链（`cmd/echuan`）走不到它，你加的代码永远不执行；要么先把调用点接上，
   要么别动它。v2 那批「build 过得去、运行时不走」的文件已在 2026-11-23 的三片清理里删掉，今天没有可改错的 v2 文件。
3. **deadcode 门禁只报不可达函数**：它不看类型 / 字段 / 常量；staticcheck 的 U1000 会报未使用的常量与函数（基线里
   `seedProjectWithStages` / `workerColumns` 两条就是），但它按包内引用统计、不看从 `cmd/echuan` 出发的可达图。
   `internal/domain/project.go` 里的 `domain.Project`、
   `ProjectDetail`、`WorkItemStats` 目前除自身外没有任何引用，但 `domain.Material` 仍是现役（`internal/app/material.go`、
   `internal/api/materials.go` 在用），`internal/im/contract.go` 的 `CardStore` / `Messenger` / `DocProvider` /
   `CardRecord` 也被 `internal/im/v3.go` 用着——「v2 时代留下的类型」不等于死，删前先 grep。
4. **整包没人 import 的东西，门禁扫不到**：门禁从 `./cmd/echuan` 出发建可达图，进不了图的包不会被报。典型是
   `internal/domain/taskstate`——它只有包内测试引用、外部零 import，所以 `CanTransition` 那套规则副本不在 24 条里；
   它与执行点（`internal/store/v3`）的已知差异（`in_review → failed` / `in_progress → done` / `in_progress → ready`）在
   `AGENTS.md` 的 §5 不变式第 7 条与 `wiki/concepts/stage-gate.md#状态由服务端推导` 两处写全了，别因为「门禁没报」就当它是死代码。
