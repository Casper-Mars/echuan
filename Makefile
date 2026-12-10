# echuan — 单二进制 Web 服务
#
# 常用目标：build / test / lint / web
#
# 注意：build 刻意不依赖 web，纯后端构建因此不需要 pnpm。发布二进制或镜像前
# 必须先执行 `make web`，把前端产物同步到 internal/web/dist（go:embed 的源），
# 否则二进制里仍是上一次提交的旧前端。
BINARY  := echuan
PKG     := github.com/Casper-Mars/echuan
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DOCKER_IMAGE ?= echuan:local
LDFLAGS := -s -w \
	-X $(PKG)/internal/platform.Version=$(VERSION) \
	-X $(PKG)/internal/platform.Commit=$(COMMIT)

.PHONY: all build test lint lint-deadcode lint-staticcheck lint-wiki fmt web contract e2e clean \
	docker-build docker-up docker-down docker-logs docker-size docker-clean

all: build

## build: 编译单文件二进制（CGO 关闭、去除路径与符号）；发布前先 make web
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/echuan
	@echo "built ./$(BINARY) ($(VERSION) @ $(COMMIT))"

## test: 全量单测（含竞态检测）
test:
	go test ./... -race

## lint: go vet + 死代码门禁 + 静态检查基线门禁；任一不过即非 0 退出（不用 || true 吞退出码）
lint:
	go vet ./...
	@bash scripts/lint-deadcode.sh
	@bash scripts/lint-staticcheck.sh

## lint-deadcode: 死代码门禁（deadcode@v0.54.0 从 ./cmd/echuan 扫，比对 scripts/deadcode-baseline.txt）
## 只降不升：当前输出里基线没有的条目 → 非 0 退出；基线里有、当前没有的条目 → 忽略
lint-deadcode:
	@bash scripts/lint-deadcode.sh

## lint-staticcheck: 静态检查基线门禁（staticcheck v0.8.2，比对 scripts/staticcheck-baseline.txt）
## 未安装或版本不符时显式「已跳过」且不失败；CI 固定装 v0.8.2，因此门禁在 CI 必然真跑
lint-staticcheck:
	@bash scripts/lint-staticcheck.sh

## contract: 接口契约校验（31 个 operation + 校验器自测）
contract:
	go test ./internal/contract -count=1

## lint-wiki: wiki 层自检（目录名小写 / 锚点存活 / index 双向一致）
lint-wiki:
	bash scripts/lint-wiki.sh

## e2e: Worker 全链路端到端验收（临时目录 + 随机端口，不污染既有数据）
e2e:
	bash scripts/e2e-worker.sh

## fmt: 格式化代码
fmt:
	gofmt -w .

## web: 构建前端并同步到 internal/web/dist（前端源码位于 web/）
## 构建前跑样式债门禁（web/scripts/style-debt.mjs）：未引用类名 ≥20% / 重复选择器 >0 /
##   顶层 :root ≠1 / 媒体查询内令牌覆写 >0 / 全局样式层 >300 行 / 断点不止 1 套 / 死类子系统非空 → 非 0 退出
## 构建内含体积门禁（web/scripts/check-size.mjs）：JS gzip 超 344,056 B 即非 0 退出，并打印 JS/CSS 的 raw 与 gzip
web:
	@if [ -f web/package.json ]; then \
		node web/scripts/style-debt.mjs && \
		node web/scripts/stage-actions-matrix.mjs && \
		pnpm --dir web build && rm -rf internal/web/dist && cp -r web/dist internal/web/dist && echo "前端产物已同步到 internal/web/dist"; \
	else \
		echo "web/ 缺少 package.json，保留 internal/web/dist 现有产物"; \
	fi

## clean: 清理构建产物
clean:
	rm -f $(BINARY)

## docker-build: 构建镜像；收尾自动清理 build cache 与本项目悬空镜像
docker-build:
	git pull
	ECHUAN_VERSION=$(VERSION) ECHUAN_COMMIT=$(COMMIT) docker compose build
	@sleep 1  # 等 BuildKit 写完缓存记录再清理，确保 build cache 归零
	@docker builder prune -f >/dev/null
	# Docker 不会删除仍被容器引用的镜像（例如其他项目的 mysql），因此可安全全量清理悬空镜像。
	@docker image prune -f >/dev/null
	@docker image inspect $(DOCKER_IMAGE) \
		--format 'image: {{index .RepoTags 0}} size={{.Size}} bytes id={{.Id}}'

## docker-up: 启动服务（不重新构建；需要新镜像先 make docker-build）
docker-up:
	docker compose up -d
	@docker compose ps

## docker-down: 停止并删除容器（数据目录保留）
docker-down:
	docker compose down

## docker-logs: 跟踪容器日志
docker-logs:
	docker compose logs -f --tail=100

## docker-size: 打印运行镜像体积
docker-size:
	@docker image inspect $(DOCKER_IMAGE) \
		--format '{{index .RepoTags 0}}: {{.Size}} bytes'

## docker-clean: 删除本项目容器/镜像并清理构建缓存（不删除宿主机数据）
docker-clean:
	-docker compose down --remove-orphans
	-docker image rm -f $(DOCKER_IMAGE)
	docker builder prune -f
	@docker image prune -f
