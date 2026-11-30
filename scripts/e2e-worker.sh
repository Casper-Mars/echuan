#!/usr/bin/env bash
#
# scripts/e2e-worker.sh — 平台 V3 阶段模型全链路验收（workers + kinds + stages）
#
# 覆盖（契约见 api/openapi.yaml、docs/worker-ops.md 与
# docs/tech/flow-stage-refactor-195.md §6 / §7 / §10.1）：
#   1  临时目录 / v3 YAML / 随机端口 / 空数据目录一键启动（全新库自动迁移）；
#      /v1/flow 按 scheme 3 给出 kinds[]（平台类型带 platform:true）与 stages[] 两段
#   2  产品 / 项目容器：建项物化阶段行（首个阶段 open、其余 pending）并只建一张
#      平台编排任务 —— 建项不再是「不建卡」，而是「只建平台卡、不建业务卡」
#   3  【两 worker】业务 worker（4 个业务 kind）与编排 worker（orchestrate/settle）
#      分别注册；未注册的 claim 409；未声明 kind 的 claim 一律 204（派单隔离）
#   4  【编排任务】业务 worker 领 orchestrate → 204 且卡仍 ready 无属主；声明了的
#      领到 → 报告 → 人验收；平台类型不可手工建（400 platform_kind）
#   5  【结算】业务卡闭环（报告 → 驳回 → attempt 递增 → 验收）；有未完成业务卡时
#      结算 409 stage_has_open_cards；派结算 201 / 重派 200 复用；交非法 JSON 或
#      非法阶段归属 409 settle_invalid 且任务仍 in_progress、租约还在、可重交；
#      合法 JSON 落在阶段行（handoff_md / issues / settled_at）；结算不进评审
#      （decide 409 settle_no_review、不写 gate_decisions）
#   6  【推进】未结算 409 settle_required；推进成功 → 本阶段 done、下一阶段 open 并
#      新建编排任务；重复推进 409 stage_not_open；末阶段 next_stage=null；无 open
#      阶段建卡 409 no_open_stage；每个阶段的白名单各自生效
#   7  【回退】目标 done → open、下游到过的 → pending、新建回退编排任务（正文带理由
#      与目标阶段的问题清单）、历史卡不变；重复回退与非 done 目标 409 stage_not_done
#   8  【既有断言】显式续租 lease_until 递增且 lease_id 不变、错误 lease 409
#      lease lost、持卡心跳不归还占用、详情 lease_ttl_seconds 与配置同源；未注册
#      409；持卡 busy 409 且排队卡未被改动；依赖未满足领不到、满足后领到
#   9  【既有断言】重启后注册表 / 任务 / 阶段行仍在；未结清项目关闭 409 unfinished、
#      force 关闭当场取消持卡卡并归还指针；无卡 worker 在册；保留期前不删、超过
#      worker_retention 且一轮 sweep 后两行都从注册表消失
#
# 每步恰好一条断言行，打印成 "PASS  【<步骤号> <段名>】…"（例如 "【8/9 既有断言】"），
# 六段（两 worker / 编排任务 / 结算 / 推进 / 回退 / 既有断言）各有一到两条 —— 「既有
# 断言」跨 8/9 与 9/9 两步，靠步骤号区分。结尾按「九步 × 恰好一条」逐条核对（缺一条、
# 多一条都非 0 退出），并核对 PASS 行数 == 步数，结束语只报实际条数。
#
# 未覆盖（不属于本脚本，留给对应层的用例）：
#   - 列表 presence 推导与 GET /v1/workers?id= 的 404 语义（issue #165 遗留 TODO）；
#   - 「只派 open 阶段的任务」由 internal/store/v3 的派单过滤用例覆盖：状态机不允许
#     构造「open 阶段带着 ready 业务卡被推进或回退」的可观测组合，脚本不硬造；
#   - 结算 / 推进的事务注入失败回滚（Go 侧单测注入，写不了从 HTTP 面注入的用例）。
#
# 依赖：bash 3.2+ / go / jq / curl
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
STEP="startup"

TMP_DIR=""
CONFIG=""
LOG=""
PID=""
CLEANED=0
PORT=""
BASE=""

HTTP_CODE=""
HTTP_BODY=""
STAGES_BODY="{}"

# 人工动作的自述身份（§6.5：actor 是人填的，1–64 字符、不许 agent: 前缀）。
ACTOR="e2e-human"
DECIDER="e2e"

# 与 write_config 写进 YAML 的值保持一致；第 9 步的等待窗口按这几个常量算。
# lease_ttl 已接线到任务服务（claim / 续租都按它写 lease_until）：本脚本断言
# 「详情端点发布的 lease_ttl_seconds 等于配置值」与「续租后 lease_until 递增」，
# 但不解析时间戳硬算租期长度——镜像里的 date 未必支持 -d 解析毫秒定宽 UTC 串，
# 硬算会把断言变成平台相关的。
LEASE_TTL_SECONDS=90
WORKER_TTL_SECONDS=45
WORKER_RETENTION_SECONDS=46
# 服务端维护循环的固定周期（cmd/echuan/main.go: maintenanceInterval）。
SWEEP_INTERVAL_SECONDS=30
# 保留期到点后最多再等两轮 sweep，留 30s 余量让失败信息停在超时而不是竞态上。
PRUNE_TIMEOUT_SECONDS=$((WORKER_RETENTION_SECONDS + 2 * SWEEP_INTERVAL_SECONDS + 30))

# 每步恰好一条「本步断言行」，登记键 = 步骤号 + 标签（例如 "3/9 两 worker"）。
# 键里带步骤号是必需的：「既有断言」跨 8/9 与 9/9 两步，只按段名查会让其中一步
# 静默丢失（Tester 注入验证抓到的口子）。结尾按 EXPECTED_PASS 逐条核对「恰好
# 一次」，并核对 PASS 行数等于步数。
PASS_LOG=""
PASS_COUNT=0
STEP_NUM=""

say()  { printf '%s\n' "$*"; }
# step 记下步骤标题，并把步骤号（"3/9 两 worker" → "3/9"）留给 assert_pass 登记键用。
step() {
  STEP="$1"
  STEP_NUM="$(printf '%s\n' "$1" | cut -d' ' -f 1)"
  say ""
  say "== $1 =="
}

# assert_pass 打一条本步的断言行：$1 = 标签（段名或步骤名），其余 = 断言正文。
assert_pass() {
  local label="$1"
  shift
  local key="$STEP_NUM $label"
  PASS_COUNT=$((PASS_COUNT + 1))
  PASS_LOG="$PASS_LOG"$'\n'"$key"
  printf 'PASS  【%s】%s\n' "$key" "$*"
}

fail() {
  printf 'FAIL  [%s] %s\n' "$STEP" "$1" >&2
  [ -n "${TMP_DIR:-}" ] && printf '      临时目录: %s\n' "$TMP_DIR" >&2
  [ -n "$HTTP_CODE" ] && printf '      status: %s\n' "$HTTP_CODE" >&2
  [ -n "$HTTP_BODY" ] && printf '      body:   %s\n' "$HTTP_BODY" >&2
  if [ -n "$LOG" ] && [ -f "$LOG" ]; then
    printf '\n---- 服务日志（最后 40 行）----\n' >&2
    tail -40 "$LOG" >&2 || true
  fi
  exit 1
}

cleanup() {
  local code="${1:-0}"
  if [ "${CLEANED:-0}" != "1" ]; then
    stop_server 2>/dev/null || true
    if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ] && [ "$code" -ne 0 ]; then
      printf '\n---- 失败现场：保留临时目录 %s ----\n' "$TMP_DIR" >&2
    fi
    if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ] && [ "$code" -eq 0 ]; then
      rm -rf "$TMP_DIR"
    fi
  fi
}
trap 'cleanup $?' EXIT

# http_request 发一次请求，把响应体写进 HTTP_BODY、状态码写进 HTTP_CODE。
# 连不上时状态码记 000，交给调用方的 require_code 统一报错。
http_request() {
  local method="$1" path="$2"
  shift 2
  local raw
  if ! raw=$(curl -sS --max-time 15 -X "$method" "$BASE$path" \
      -H 'Content-Type: application/json' \
      -H 'X-Actor: e2e' \
      "$@" \
      -w $'\n%{http_code}' 2>&1); then
    HTTP_CODE="000"
    HTTP_BODY="$raw"
    return 0
  fi
  HTTP_CODE="${raw##*$'\n'}"
  HTTP_BODY="${raw%$'\n'*}"
}

# http_post 发 POST（第二个参数是 JSON 请求体），http_get / http_delete 只带路径。
http_post() {
  local path="$1" body="${2-}"
  if [ "$#" -ge 2 ]; then shift 2; else shift; fi
  http_request POST "$path" -d "$body" "$@"
}
http_get()    { http_request GET "$@"; }
http_delete() { http_request DELETE "$@"; }

require_code() {
  local want="$1" label="$2"
  if [[ "$HTTP_CODE" != "$want" ]]; then
    fail "$label：期望 HTTP $want，实际 $HTTP_CODE"
  fi
}

# require_body 断言响应体包含某个片段（错误码、规则名等）。
require_body() {
  local want="$1" label="$2"
  if [[ "$HTTP_BODY" != *"$want"* ]]; then
    fail "$label：响应体应包含 $want"
  fi
}

# require_empty 断言空响应体（204 端点不带 body）。
require_empty() {
  local label="$1"
  if [[ -n "$HTTP_BODY" ]]; then
    fail "$label：204 响应体应为空"
  fi
}

# jqr 用 jq 表达式从上次响应体取标量。
jqr() { printf '%s' "$HTTP_BODY" | jq -r "$@"; }

# require_jq 断言上次响应体里某个 jq 表达式的值（字符串比较；缺键时 jq -r 给 null）。
require_jq() {
  local expr="$1" want="$2" label="$3" got
  got="$(jqr "$expr")"
  if [[ "$got" != "$want" ]]; then
    fail "$label：期望 $expr = $want，实际 $got"
  fi
}

# get_task 把一张卡的详情拉进 HTTP_BODY。
get_task() { http_get "/v1/tasks?id=$1"; }

# require_worker_count 断言注册表里某个 worker 的行数。
require_worker_count() {
  local wid="$1" want="$2" label="$3" got
  got="$(jqr --arg w "$wid" '[.items[]|select(.worker_id==$w)]|length')"
  if [[ "$got" != "$want" ]]; then
    fail "$label：期望 $wid 有 $want 行，实际 $got"
  fi
}

# require_worker_field 断言注册表里某个 worker 的字段值（null 字段回 "null"）。
require_worker_field() {
  local wid="$1" field="$2" want="$3" label="$4" got
  got="$(jqr --arg w "$wid" --arg f "$field" '.items[]|select(.worker_id==$w)|(.[$f] // "null")')"
  if [[ "$got" != "$want" ]]; then
    fail "$label：期望 $wid 的 $field = $want，实际 $got"
  fi
}

# refresh_stages 重新拉一次阶段行，缓存到 STAGES_BODY（后续断言都读这一份快照）。
refresh_stages() {
  http_get "/v1/stages?project_id=$PROJECT_ID"
  require_code 200 "读取阶段行"
  STAGES_BODY="$HTTP_BODY"
}

# sjqr 用 jq 表达式读阶段行快照。
sjqr() { printf '%s' "$STAGES_BODY" | jq -r "$@"; }

# require_stage_jq 断言阶段行快照里某个 jq 表达式的值。
require_stage_jq() {
  local expr="$1" want="$2" label="$3" got
  got="$(sjqr "$expr")"
  if [[ "$got" != "$want" ]]; then
    fail "$label：期望 $expr = $want，实际 $got"
  fi
}

# stage_id_of 取 ordinal=$1 的阶段行 stage_id。
stage_id_of() {
  printf '%s' "$STAGES_BODY" | jq -r --argjson n "$1" '.items[]|select(.ordinal==$n)|.stage_id'
}

# heartbeat_worker 注册 / 刷新一个 worker（kinds 是 JSON 数组字符串），断言 204 空体。
heartbeat_worker() {
  local wid="$1" kinds="$2" label="$3"
  http_post "/v1/workers/heartbeat" \
    "$(jq -nc --arg w "$wid" --argjson k "$kinds" '{worker_id:$w,kinds:$k}')"
  require_code 204 "$label"
  require_empty "$label"
}

# create_material 建一份物料（断言 201），material_id 放进 MATERIAL_ID。
# 结果走变量而不是 stdout：HTTP_BODY 属于当前 shell，helper 之后的 require_jq
# 要读的正是这次请求的响应体，命令替换会把它留在子 shell 里。
MATERIAL_ID=""
create_material() {
  local kind="$1" title="$2" body="$3" label="$4"
  http_post "/v1/materials" "$(jq -nc --arg k "$kind" --arg t "$title" --arg b "$body" \
    '{kind:$k,title:$t,body_md:$b}')"
  require_code 201 "$label"
  MATERIAL_ID="$(jqr '.material_id')"
}

# claim_card 领一张卡（断言 200），卡号与租约放进 CLAIMED_TASK / CLAIMED_LEASE。
CLAIMED_TASK=""
CLAIMED_LEASE=""
claim_card() {
  local wid="$1" kind="$2" label="$3"
  http_post "/v1/tasks/claim" \
    "$(jq -nc --arg w "$wid" --arg k "$kind" '{worker_id:$w,kind:$k}')"
  require_code 200 "$label"
  CLAIMED_TASK="$(jqr '.task.task_id')"
  CLAIMED_LEASE="$(jqr '.task.lease_id')"
}

# report_card_expect 交一份物料并断言指定状态码：结算的非法交付是 409 settle_invalid，
# 其余交付是 200，所以状态码由调用方给。
report_card_expect() {
  local tid="$1" lid="$2" mid="$3" want="$4" label="$5"
  http_post "/v1/tasks/report" \
    "$(jq -nc --arg t "$tid" --arg l "$lid" --arg m "$mid" '{task_id:$t,lease_id:$l,material_id:$m}')"
  require_code "$want" "$label"
}

# report_card 交一份物料（断言 200，卡转 in_review）。
report_card() {
  report_card_expect "$1" "$2" "$3" 200 "$4"
}

# approve_card 验收一张卡（断言 200 且 done）。
approve_card() {
  local tid="$1" mid="$2" label="$3"
  http_post "/v1/tasks/decide" \
    "$(jq -nc --arg t "$tid" --arg m "$mid" --arg d "$DECIDER" \
      '{task_id:$t,decision:"approve",material_id:$m,decided_by:$d}')"
  require_code 200 "$label"
  require_jq '.status' 'done' "$label 后状态"
}

# finish_business_card 走完一张业务卡：claim → 报告 → 验收，卡号放进 FINISHED_TASK。
FINISHED_TASK=""
finish_business_card() {
  local wid="$1" kind="$2" title="$3" body="$4" label="$5"
  local tid lid mid
  claim_card "$wid" "$kind" "claim $label"
  tid="$CLAIMED_TASK"
  lid="$CLAIMED_LEASE"
  create_material report "$title" "$body" "创建 $label 的交付物料"
  mid="$MATERIAL_ID"
  report_card "$tid" "$lid" "$mid" "提交 $label"
  approve_card "$tid" "$mid" "验收 $label"
  FINISHED_TASK="$tid"
}

# advance_stage 推进一个阶段（调用方另行断言状态码）。
advance_stage() {
  local stage="$1"
  http_post "/v1/stages/advance" \
    "$(jq -nc --arg s "$stage" --arg a "$ACTOR" '{stage_id:$s,actor:$a}')"
}

# --- 端口与启动 -------------------------------------------------------------

# port_in_use 用 bash 的 /dev/tcp 探一下有没有进程在监听。
# 不用 lsof：该镜像里的 lsof 是 busybox 兼容层，忽略 -iTCP/-sTCP 过滤参数、
# 恒返回 0，会让「端口空闲」永远判定为占用。
port_in_use() {
  if (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; then
    exec 3<&- 3>&- 2>/dev/null || true
    return 0
  fi
  return 1
}

write_config() {
  cat >"$CONFIG" <<EOF
# e2e-worker.sh 生成的临时配置（每次运行都是新目录）；格式只支持 YAML
listen: "127.0.0.1:$PORT"
data_dir: "$TMP_DIR/data"
read_pool_size: 4
lease_ttl: "${LEASE_TTL_SECONDS}s"
max_attempts: 3
poll_timeout: "2s"
review_stale_hours: 72
material_max_bytes: 20971520
worker_ttl: "${WORKER_TTL_SECONDS}s"
heartbeat_interval: "15s"
worker_metadata_max_bytes: 8192
# 保留期必须严格大于 worker_ttl（配置校验），第 9 步才能在「先不删」之后
# 再观察到清理。46s 让离线判定的窗口和清理窗口几乎重合，等待时间最短。
worker_retention: "${WORKER_RETENTION_SECONDS}s"
log_level: "info"
# 配置契约 v3（tech design §5.1）：flow.kinds[] 是业务任务类型目录，flow.stages[]
# 是阶段序列（数组顺序 = 执行顺序，kinds 是该阶段的白名单，一个类型只属于一个
# 阶段）。两个平台类型 orchestrate(5) / settle(6) 内置、不写进配置；v2 的 derive /
# open_cards / title / task / flow.auto 一律不出现（写了启动即被 R 规则拒绝）。
# 阶段 label 刻意与任务类型 label 不同名，免掉 R16 的「阶段与类型同名」告警，
# 让「日志里除既有 WARN 外没有异常」这件事能被稳妥判读。
flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design, label: 方案, material: design }
    - { id: 3, name: breakdown, label: 拆解, material: plan }
    - { id: 4, name: dev, label: 开发, material: report }
  stages:
    - { id: 1, name: intake, label: 立项, kinds: [requirement] }
    - { id: 2, name: solution, label: 方案段, kinds: [design, breakdown] }
    - { id: 3, name: delivery, label: 实施, kinds: [dev], closing: true }
EOF
}

# start_server 选一个空闲高位端口起服务，等到 /readyz 可用。
# 端口被别的进程占用时二进制会自己退出（kill -0 失败），换端口重试。
start_server() {
  local attempt
  for attempt in 1 2 3 4 5 6 7 8; do
    PORT=$((20000 + RANDOM % 30000))
    if port_in_use "$PORT"; then
      continue
    fi
    write_config
    BASE="http://127.0.0.1:$PORT"
    "$BIN" -config "$CONFIG" >>"$LOG" 2>&1 &
    PID=$!
    local i
    for i in $(seq 1 100); do
      if ! kill -0 "$PID" 2>/dev/null; then
        break
      fi
      if curl -fsS --max-time 1 "$BASE/readyz" >/dev/null 2>&1; then
        return 0
      fi
      sleep 0.1
    done
    kill "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
    PID=""
    say "端口 $PORT 启动失败，换一个端口重试（第 $attempt 次）" >&2
  done
  fail "连续 8 次都无法启动服务（端口冲突或二进制启动失败）"
}

stop_server() {
  [[ -n "$PID" ]] || return 0
  kill "$PID" 2>/dev/null || true
  local i
  for i in $(seq 1 50); do
    kill -0 "$PID" 2>/dev/null || break
    sleep 0.1
  done
  if kill -0 "$PID" 2>/dev/null; then
    kill -9 "$PID" 2>/dev/null || true
  fi
  wait "$PID" 2>/dev/null || true
  PID=""
}

# --- 1. 临时环境 ------------------------------------------------------------

step "1/9 临时环境"
TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/echuan-e2e.XXXXXX")"
CONFIG="$TMP_DIR/echuan.yaml"
LOG="$TMP_DIR/echuan.log"
mkdir -p "$TMP_DIR/data"
say "临时目录: $TMP_DIR"
[[ ! -f "$TMP_DIR/data/state.db" ]] || fail "启动前数据目录不应已有 state.db"

BIN="$TMP_DIR/echuan"
( cd "$ROOT" && go build -o "$BIN" ./cmd/echuan ) || fail "go build 失败"
say "二进制: $BIN"

start_server
say "监听: $BASE"
[[ -f "$TMP_DIR/data/state.db" ]] || fail "全新数据目录启动后未生成 state.db（迁移未执行）"
http_get "/healthz"
require_code 200 "/healthz"
require_jq '.status' 'ok' "/healthz status"
http_get "/readyz"
require_code 200 "/readyz"
http_get "/version"
require_code 200 "/version"
[[ -n "$(jqr '.version')" ]] || fail "/version 缺少 version 字段"

# /v1/flow 只回 scheme 3 的两段：kinds[]（平台类型带 platform:true）与 stages[]。
http_get "/v1/flow"
require_code 200 "读取 flow"
require_jq '.scheme' '3' "flow 指纹方案"
require_jq '.default' 'false' "配置文件带 flow 段时 default 应为 false"
require_jq '.source' "$CONFIG" "flow source"
require_jq '[.kinds[]|select(.platform)|.name]|join(",")' 'orchestrate,settle' "flow 里的平台类型"
require_jq '[.kinds[]|select(.platform|not)|.name]|join(",")' 'requirement,design,breakdown,dev' "flow 里的业务类型"
require_jq '[.stages[].name]|join(",")' 'intake,solution,delivery' "flow 的阶段序列（数组顺序 = 执行顺序）"
require_jq '[.stages[].kinds|join("+")]|join(",")' 'requirement,design+breakdown,dev' "flow 的阶段白名单"
require_jq '[.stages[]|select(.closing)|.name]|join(",")' 'delivery' "closing 只落在最后一个阶段"
assert_pass "临时环境" "空数据目录一键启动成功（state.db 自动创建、/readyz 正常）；/v1/flow 按 scheme 3 给出 4 个业务类型 + 2 个平台类型与 3 个阶段"

# --- 2. 产品 / 项目容器与阶段行 ----------------------------------------------

step "2/9 产品与项目"
PRODUCT_ID="E2E$RANDOM"
http_post "/v1/products" "$(jq -nc \
  --arg id "$PRODUCT_ID" \
  '{product_id:$id,name:"E2E 验收产品",git_url:"https://example.com/e2e.git",description:"e2e-worker.sh"}')"
require_code 201 "创建产品"
require_jq '.product_id' "$PRODUCT_ID" "创建产品响应 product_id"
say "产品: $PRODUCT_ID"

http_post "/v1/projects" "$(jq -nc \
  --arg pid "$PRODUCT_ID" \
  '{product_id:$pid,name:"E2E 验收项目",context_md:"# 背景\n\nWorker 全链路验收。\n"}')"
require_code 201 "创建项目"
PROJECT_ID="$(jqr '.project_id')"
[[ "$PROJECT_ID" == "$PRODUCT_ID-1" ]] || fail "项目 id 应形如 <product_id>-1，实际 $PROJECT_ID"
require_jq '.status' 'open' "新建项目 status"
[[ "$(jqr '.context_md')" == *"Worker 全链路验收"* ]] || fail "建项响应未回显 context_md"
say "项目: $PROJECT_ID (status=open)"

http_get "/v1/projects?id=$PROJECT_ID"
require_code 200 "读取项目"
require_jq '.project_id' "$PROJECT_ID" "项目详情 project_id"

http_get "/v1/projects?product_id=$PRODUCT_ID"
require_code 200 "按产品过滤项目"
require_jq '.items|length' '1' "按产品过滤项目条数"

# §7.1：建项在同一个事务里物化阶段行，并把首个阶段设成 open、其余 pending。
refresh_stages
require_stage_jq '.items|length' '3' "建项后阶段行条数"
require_stage_jq '[.items|sort_by(.ordinal)[]|.key]|join(",")' 'intake,solution,delivery' "阶段行 key 序列"
require_stage_jq '[.items|sort_by(.ordinal)[]|.ordinal]|join(",")' '1,2,3' "阶段行 ordinal 序列"
require_stage_jq '[.items|sort_by(.ordinal)[]|.status]|join("/")' 'open/pending/pending' "建项后阶段状态"
require_stage_jq '[.items|sort_by(.ordinal)[]][0].kinds|map(.name)|join(",")' 'requirement' "首个阶段白名单快照"
require_stage_jq '[.items|sort_by(.ordinal)[]][0].open_tasks' '0' "首个阶段未完成业务卡数"
require_stage_jq '[.items|sort_by(.ordinal)[]][0].settled_at // "null"' 'null' "新阶段没有结算结果"
S1="$(stage_id_of 1)"

# §7.1 step 3：建项只建一张平台编排卡，不建任何业务卡。
http_get "/v1/tasks?project_id=$PROJECT_ID"
require_code 200 "列出项目任务"
require_jq '.items|length' '1' "建项后项目内任务条数（只应有 1 张编排卡）"
require_jq '.items[0].kind' 'orchestrate' "建项后唯一卡的类型"
require_jq '.items[0].kind_id' '5' "编排卡的 kind_id"
require_jq '.items[0].kind_label' '编排' "编排卡的 kind_label"
require_jq '.items[0].status' 'ready' "编排卡初始状态"
require_jq '.items[0].project_stage_id' "$S1" "编排卡挂在首个阶段"
ORCH1="$(jqr '.items[0].task_id')"
ORCH1_BODY="$(jqr '.items[0].description_md')"
[[ "$ORCH1_BODY" == *"第 1/3 阶段"* ]] || fail "编排卡正文应标明阶段序号（第 1/3 阶段）"
[[ "$ORCH1_BODY" == *"需求(requirement)"* ]] || fail "编排卡正文应给出本阶段白名单"
[[ "$ORCH1_BODY" == *"本阶段现有任务"* ]] || fail "编排卡正文应列出本阶段现有任务"
say "建项物化 3 个阶段（open/pending/pending），并只建一张编排卡 $ORCH1"

# 旧 v2 工作项路由已删除：任何未注册的 /v1 路径都由 fallback 答 404 not_found。
http_get "/v1/retired-v2-path"
require_code 404 "未注册的 /v1 路径"
require_body "not_found" "未注册的 /v1 路径应返回 not_found"

# 请求体字段错误走统一 400（严格解码，未知字段也不放过）。
http_post "/v1/projects" '{"name":"缺少 product_id"}'
require_code 400 "缺少 product_id 的建项"
require_body "invalid_argument" "建项参数错误应返回 invalid_argument"
assert_pass "建项与阶段行" "建产品 / 项目成功；建项物化阶段行（open/pending/pending）且只建一张编排卡、不建业务卡；未注册 /v1 路径 404；参数错误 400"

# --- 3. 两 worker -----------------------------------------------------------

step "3/9 两 worker"
W_BIZ="w_e2e_biz_$(date -u +%s)_$RANDOM"
W_ORCH="w_e2e_orch_$(date -u +%s)_$RANDOM"
heartbeat_worker "$W_BIZ" '["requirement","design","breakdown","dev"]' "业务 worker 首次心跳"
heartbeat_worker "$W_ORCH" '["orchestrate","settle"]' "编排 worker 首次心跳"
say "业务 worker: $W_BIZ（4 个业务类型）／编排 worker: $W_ORCH（orchestrate + settle）"

http_get "/v1/workers"
require_code 200 "读取注册表"
require_worker_count "$W_BIZ" '1' "业务 worker 在册"
require_worker_count "$W_ORCH" '1' "编排 worker 在册"
require_worker_field "$W_BIZ" state 'idle' "业务 worker 未持卡时状态"
require_worker_field "$W_ORCH" state 'idle' "编排 worker 未持卡时状态"
BIZ_KINDS="$(jqr --arg w "$W_BIZ" -c '.items[]|select(.worker_id==$w)|.kinds')"
[[ "$BIZ_KINDS" == '["requirement","design","breakdown","dev"]' ]] \
  || fail "业务 worker kinds 应按数值序返回，实际 $BIZ_KINDS"
ORCH_KINDS="$(jqr --arg w "$W_ORCH" -c '.items[]|select(.worker_id==$w)|.kinds')"
[[ "$ORCH_KINDS" == '["orchestrate","settle"]' ]] \
  || fail "编排 worker kinds 应为 orchestrate/settle，实际 $ORCH_KINDS"
# 未持卡时契约要求显式 null（前端契约 string|null），而不是缺键。
[[ "$(jqr --arg w "$W_ORCH" 'first(.items[]|select(.worker_id==$w))|has("current_work_item_id")')" == "true" ]] \
  || fail "worker 对象缺少 current_work_item_id 键"
require_worker_field "$W_ORCH" current_work_item_id 'null' "编排 worker 未持卡时指针"
require_worker_field "$W_BIZ" current_work_item_id 'null' "业务 worker 未持卡时指针"
require_worker_field "$W_ORCH" current_task_id 'null' "未持卡时不应回传 current_task_id"

# 重复心跳只刷新 last_seen（V3 心跳不派卡、不改占用）。
FIRST_SEEN="$(jqr --arg w "$W_BIZ" '.items[]|select(.worker_id==$w)|.last_seen')"
sleep 0.2
heartbeat_worker "$W_BIZ" '["requirement","design","breakdown","dev"]' "业务 worker 重复心跳"
http_get "/v1/workers"
require_code 200 "重复心跳后读取注册表"
LAST_SEEN="$(jqr --arg w "$W_BIZ" '.items[]|select(.worker_id==$w)|.last_seen')"
[[ ! "$LAST_SEEN" < "$FIRST_SEEN" ]] || fail "心跳后 last_seen 不应倒退：$FIRST_SEEN -> $LAST_SEEN"
say "last_seen: $FIRST_SEEN -> $LAST_SEEN"

# 未注册的 worker claim 是 409（恢复手段是发一次心跳，不是重试）。
http_post "/v1/tasks/claim" '{"worker_id":"w_e2e_never_registered","kind":"requirement"}'
require_code 409 "未注册 worker claim"
require_body "conflict" "未注册 worker claim 应返回 409 conflict"
require_body "未注册" "未注册 worker claim 的 message 应提示先发心跳"

# 派单隔离（§10.1）：没声明的类型，队列里就算有卡也只回 204。
http_post "/v1/tasks/claim" "$(jq -nc --arg w "$W_BIZ" '{worker_id:$w,kind:"orchestrate"}')"
require_code 204 "业务 worker claim orchestrate"
require_empty "业务 worker claim orchestrate"
http_post "/v1/tasks/claim" "$(jq -nc --arg w "$W_ORCH" '{worker_id:$w,kind:"requirement"}')"
require_code 204 "编排 worker claim requirement"
require_empty "编排 worker claim requirement"
assert_pass "两 worker" "业务 worker（4 个业务 kind）与编排 worker（orchestrate/settle）各自注册成功；未注册 claim 409；未声明类型的 claim 一律 204（编排卡仍在队列里）"

# --- 4. 编排任务 ------------------------------------------------------------

step "4/9 编排任务"
# 先确认业务 worker 领不到编排卡，而且这张卡没有被任何人动过。
http_post "/v1/tasks/claim" "$(jq -nc --arg w "$W_BIZ" '{worker_id:$w,kind:"orchestrate"}')"
require_code 204 "业务 worker 再次 claim orchestrate"
get_task "$ORCH1"
require_code 200 "被拒领后读取编排卡"
require_jq '.status' 'ready' "被拒领后编排卡状态"
require_jq '.worker_id // "null"' 'null' "被拒领后编排卡不应有属主"

# 声明了 orchestrate 的 worker 才领到这张卡。
http_post "/v1/tasks/claim" "$(jq -nc --arg w "$W_ORCH" '{worker_id:$w,kind:"orchestrate"}')"
require_code 200 "编排 worker claim orchestrate"
require_jq '.task.task_id' "$ORCH1" "claim 到的编排卡"
require_jq '.task.status' 'in_progress' "编排卡 claim 后状态"
require_jq '.task.attempt' '1' "首次 claim 后 attempt"
require_jq '.task.max_attempts' '3' "max_attempts 取自配置"
require_jq '.task.kind' 'orchestrate' "编排卡 kind"
require_jq '.task.kind_id' '5' "编排卡 kind_id"
require_jq '.task.project_stage_id' "$S1" "编排卡所属阶段"
require_jq '.project.project_id' "$PROJECT_ID" "信封 project.project_id"
[[ "$(jqr '.project.context_md')" == *"Worker 全链路验收"* ]] || fail "信封未带项目背景 context_md"
require_jq '.product.product_id' "$PRODUCT_ID" "信封 product.product_id"
require_jq '.product.git_url' 'https://example.com/e2e.git' "信封 product.git_url"
require_jq '.inputs|length' '0' "编排卡不应有输入物料"
require_jq '.upstream|length' '0' "编排卡不应有上游卡"
[[ "$(jqr 'has("has_downstream_dev")')" == "true" ]] || fail "信封缺少 has_downstream_dev 字段"
ORCH1_LEASE="$(jqr '.task.lease_id')"
[[ "$ORCH1_LEASE" == l_* ]] || fail "lease_id 应以 l_ 开头，实际 $ORCH1_LEASE"
[[ "$(jqr '.task.lease_until')" == *Z ]] || fail "lease_until 应为毫秒定宽 UTC 时间戳"

http_get "/v1/workers"
require_code 200 "持卡后读取注册表"
require_worker_field "$W_ORCH" state 'busy' "编排 worker 持卡后状态"
require_worker_field "$W_ORCH" current_work_item_id "$ORCH1" "编排 worker 持卡后指针"

# 平台类型只由平台创建（§6.6）：手工建 orchestrate / settle 一律 400 platform_kind。
for platform_kind in orchestrate settle; do
  http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" --arg k "$platform_kind" \
    '{project_id:$pid,kind:$k,title:"手工平台卡"}')"
  require_code 400 "手工建 $platform_kind 卡"
  require_body "platform_kind" "手工建 $platform_kind 卡应返回 platform_kind"
done

# 编排 agent 交一份说明，人 decide 结束它（§7.7：编排任务的终态是评审）。
create_material report "阶段编排说明" \
"# 编排说明

本阶段只建一张需求卡。" "创建编排说明物料"
ORCH1_MATERIAL="$MATERIAL_ID"
report_card "$ORCH1" "$ORCH1_LEASE" "$ORCH1_MATERIAL" "提交编排说明"
require_jq '.status' 'in_review' "编排卡报告后状态"
approve_card "$ORCH1" "$ORCH1_MATERIAL" "验收编排任务"
say "编排卡 $ORCH1：claim → 交说明 → 人验收（done）"
assert_pass "编排任务" "建项生成的编排卡 claim 隔离成立（业务 worker 204、编排 worker 领到）；平台类型不可手工建（400 platform_kind）；编排卡交说明后由人 decide 收口"

# --- 5. 结算 ----------------------------------------------------------------

step "5/9 结算"
# 编排 agent 的活：在首个阶段建一张需求卡（§7.2 业务卡挂 open 阶段）。
http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" \
  '{project_id:$pid,kind:"requirement",title:"需求：Worker 全链路验收",description_md:"# 需求\n\n覆盖阶段闸门。\n",priority:10}')"
require_code 201 "建需求卡"
R1="$(jqr '.task_id')"
require_jq '.status' 'ready' "需求卡初始状态"
require_jq '.attempt' '0' "新卡 attempt"
require_jq '.project_stage_id' "$S1" "需求卡所属阶段"
require_jq '.stage_key' 'intake' "需求卡 stage_key"
require_jq '.material_kind' 'requirement' "需求卡的 material_kind"
require_jq '.priority' '10' "需求卡回显请求里的 priority"
get_task "$R1"
require_code 200 "读取新建的需求卡"
require_jq '.parent_task_id // "null"' 'null' "手工建的首张卡没有上游卡"

# 白名单（§7.2 step 3）：首个阶段只收 requirement，别的类型 409 并列出可用类型。
http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" \
  '{project_id:$pid,kind:"design",title:"立项阶段不该有方案卡"}')"
require_code 409 "建不在白名单里的卡"
require_body "kind_not_in_stage" "白名单外的类型应返回 kind_not_in_stage"
require_body "需求(requirement)" "kind_not_in_stage 的 message 应列出本阶段可用类型"

claim_card "$W_BIZ" requirement "业务 worker claim 需求卡"
R1_LEASE="$CLAIMED_LEASE"
require_jq '.task.status' 'in_progress' "需求卡 claim 后状态"
require_jq '.task.attempt' '1' "首次 claim 后 attempt"
require_jq '.task.worker_id' "$W_BIZ" "需求卡 claim 后 worker_id"
require_jq '.inputs|length' '0' "首张业务卡不应有输入物料"
require_jq '.upstream|length' '0' "首张业务卡不应有上游卡"
http_get "/v1/workers"
require_code 200 "业务 worker 持卡后读取注册表"
require_worker_field "$W_BIZ" state 'busy' "业务 worker 持卡后状态"
require_worker_field "$W_BIZ" current_work_item_id "$R1" "业务 worker 持卡后指针"

# 有未完成的业务卡 → 结算 409，并把挡路的卡号写进 message（§7.4 step 5）。
http_post "/v1/stages/settle" "$(jq -nc --arg s "$S1" --arg a "$ACTOR" '{stage_id:$s,actor:$a}')"
require_code 409 "有未完成业务卡时派结算"
require_body "stage_has_open_cards" "业务卡未完成时应返回 stage_has_open_cards"
require_body "$R1" "stage_has_open_cards 的 message 应点名挡路的卡"

# 业务卡闭环：报告 → 驳回（缺 reason 400）→ 重新领取（attempt 递增）→ 验收。
create_material requirement "需求正文 v1" "# 需求

Worker 全链路验收 v1。" "创建需求物料 v1"
R1_V1="$MATERIAL_ID"
require_jq '.kind' 'requirement' "物料 kind"
require_jq '.version' '1' "首个物料的 version"
report_card "$R1" "$R1_LEASE" "$R1_V1" "提交需求报告 v1"
require_jq '.status' 'in_review' "报告后状态"
require_jq '.lease_id // "null"' 'null' "报告后应释放 lease_id"
require_jq '.worker_id // "null"' 'null' "报告后应释放 worker_id"
http_get "/v1/workers"
require_code 200 "报告后读取注册表"
require_worker_field "$W_BIZ" state 'idle' "报告后业务 worker 状态"
require_worker_field "$W_BIZ" current_work_item_id 'null' "报告后业务 worker 指针"
http_get "/v1/tasks/attachments?task_id=$R1"
require_code 200 "读取任务附件"
require_jq '.items|length' '1' "报告后附件条数"
require_jq '.items[0].material_id' "$R1_V1" "附件 material_id"
require_jq '.items[0].role' 'output' "报告写入的附件 role"

http_post "/v1/tasks/decide" "$(jq -nc --arg t "$R1" --arg d "$DECIDER" \
  '{task_id:$t,decision:"reject",decided_by:$d}')"
require_code 400 "无 reason 的驳回"
require_body "invalid_argument" "无 reason 的驳回应返回 invalid_argument"
http_post "/v1/tasks/decide" "$(jq -nc --arg t "$R1" --arg d "$DECIDER" \
  '{task_id:$t,decision:"reject",decided_by:$d,reason:"需求缺少验收标准"}')"
require_code 200 "驳回需求卡"
require_jq '.status' 'ready' "驳回后状态"
require_jq '.reason' '需求缺少验收标准' "驳回原因落在卡上"
http_get "/v1/decisions?task_id=$R1"
require_code 200 "读取评审决策"
require_jq '.items|length' '1' "评审决策条数"
require_jq '.items[0].decision' 'reject' "决策记录"
require_jq '.items[0].gate' 'requirement' "决策 gate"

claim_card "$W_BIZ" requirement "重新领取需求卡"
R1_LEASE="$CLAIMED_LEASE"
require_jq '.task.attempt' '2' "重新领取后 attempt"
create_material requirement "需求正文 v2" "# 需求

补上验收标准。" "创建需求物料 v2"
R1_V2="$MATERIAL_ID"
report_card "$R1" "$R1_LEASE" "$R1_V2" "提交需求报告 v2"
approve_card "$R1" "$R1_V2" "验收需求卡"
require_jq '.reason // "null"' 'null' "验收通过后驳回原因应被清空"
say "需求卡 $R1：驳回后重新领取 attempt=2，v2 验收通过"

# 派结算卡：201 新建，重复派 200 复用同一张（§6.7）。
http_post "/v1/stages/settle" "$(jq -nc --arg s "$S1" --arg a "$ACTOR" '{stage_id:$s,actor:$a}')"
require_code 201 "派结算卡"
C1S="$(jqr '.settle_task_id')"
[[ -n "$C1S" && "$C1S" != "null" ]] || fail "派结算卡未返回 settle_task_id"
require_jq '.reused' 'false' "首次派结算 reused"
http_post "/v1/stages/settle" "$(jq -nc --arg s "$S1" --arg a "$ACTOR" '{stage_id:$s,actor:$a}')"
require_code 200 "重复派结算卡"
require_jq '.settle_task_id' "$C1S" "重复派结算应复用同一张卡"
require_jq '.reused' 'true' "重复派结算 reused"
refresh_stages
require_stage_jq '[.items|sort_by(.ordinal)[]][0].settling_task_id' "$C1S" "结算在跑时阶段行上的 settling_task_id"

# 结算卡只给声明了 settle 的 worker：业务 worker 204。
http_post "/v1/tasks/claim" "$(jq -nc --arg w "$W_BIZ" '{worker_id:$w,kind:"settle"}')"
require_code 204 "业务 worker claim settle"
require_empty "业务 worker claim settle"
claim_card "$W_ORCH" settle "编排 worker claim 结算卡"
require_jq '.task.task_id' "$C1S" "领到的结算卡"
C1S_LEASE="$CLAIMED_LEASE"
require_jq '.task.status' 'in_progress' "结算卡 claim 后状态"

# 非法交付：不是 JSON / 缺 handoff_md / issues 里的阶段解析不到 —— 三种都 409
# settle_invalid，而且卡仍是 in_progress、租约还在，agent 改完正文可以直接重交。
create_material report "结算结果 v0" "这不是 JSON" "创建非法结算物料（非 JSON）"
C1S_BAD1="$MATERIAL_ID"
report_card_expect "$C1S" "$C1S_LEASE" "$C1S_BAD1" 409 "提交非 JSON 结算"
require_code 409 "交非 JSON 结算"
require_body "settle_invalid" "非 JSON 结算应返回 settle_invalid"
create_material report "结算结果 v0b" '{"issues":[]}' "创建非法结算物料（缺 handoff_md）"
C1S_BAD2="$MATERIAL_ID"
report_card_expect "$C1S" "$C1S_LEASE" "$C1S_BAD2" 409 "提交缺 handoff_md 的结算"
require_code 409 "交缺 handoff_md 的结算"
require_body "settle_invalid" "缺 handoff_md 应返回 settle_invalid"
create_material report "结算结果 v0c" \
  '{"handoff_md":"x","issues":[{"stage":"不存在的阶段","detail":"y"}]}' \
  "创建非法结算物料（阶段解析不到）"
C1S_BAD3="$MATERIAL_ID"
report_card_expect "$C1S" "$C1S_LEASE" "$C1S_BAD3" 409 "提交阶段归属非法的结算"
require_code 409 "交阶段归属非法的结算"
require_body "settle_invalid" "阶段解析不到应返回 settle_invalid"
require_body "可选：" "settle_invalid 的 message 应列出可选阶段"
get_task "$C1S"
require_code 200 "非法交付后读取结算卡"
require_jq '.status' 'in_progress' "非法交付后结算卡仍应 in_progress"
require_jq '.lease_id' "$C1S_LEASE" "非法交付后租约应保持（可直接重交）"

# 合法交付：handoff_md + issues（issues 里的阶段写 label 也认，落库统一成 stage key）。
HANDOFF_1="需求已确认，方案段可以开工"
SETTLE1="$(jq -nc --arg h "$HANDOFF_1" \
  '{handoff_md:$h,issues:[{stage:"立项",detail:"范围需要收敛到一条主路径"},{stage:"方案段",detail:"并发口径要一致"}]}')"
create_material report "阶段结算结果" "$SETTLE1" "创建结算交付物料"
C1S_OK="$MATERIAL_ID"
report_card "$C1S" "$C1S_LEASE" "$C1S_OK" "提交合法结算"
require_jq '.status' 'done' "结算卡交付后状态"
require_jq '.lease_id // "null"' 'null' "结算卡交付后应释放租约"
refresh_stages
require_stage_jq '[.items|sort_by(.ordinal)[]][0].settled_at // "null" | if . == "null" then "null" else "set" end' \
  'set' "阶段行 settled_at"
require_stage_jq '[.items|sort_by(.ordinal)[]][0].settled_by' "$ACTOR" "阶段行 settled_by"
require_stage_jq '[.items|sort_by(.ordinal)[]][0].handoff_md' "$HANDOFF_1" "阶段行 handoff_md"
require_stage_jq '[.items|sort_by(.ordinal)[]][0].issues|length' '2' "阶段行问题清单条数"
require_stage_jq '[.items|sort_by(.ordinal)[]][0].issues[0].stage' 'intake' "问题清单按阶段 label 解析成 stage key"
require_stage_jq '[.items|sort_by(.ordinal)[]][0].issues[1].stage' 'solution' "第二条问题归属"
require_stage_jq '[.items|sort_by(.ordinal)[]][0].last_settle_task_id' "$C1S" "阶段行 last_settle_task_id"
require_stage_jq '[.items|sort_by(.ordinal)[]][0].settling_task_id // "null"' 'null' "结算结束后 settling_task_id 清空"

# 结算不是评审（§7.7）：decide 409 settle_no_review，也不写 gate_decisions。
http_post "/v1/tasks/decide" "$(jq -nc --arg t "$C1S" --arg m "$C1S_OK" --arg d "$DECIDER" \
  '{task_id:$t,decision:"approve",material_id:$m,decided_by:$d}')"
require_code 409 "对结算卡调 decide"
require_body "settle_no_review" "对结算卡 decide 应返回 settle_no_review"
http_get "/v1/decisions?task_id=$C1S"
require_code 200 "读取结算卡的评审决策"
require_jq '.items|length' '0' "结算不应写评审决策"

# 项目材料视图是确定条数：编排卡 O1 的说明 + 需求卡驳回前的 v1 与验收的 v2 + 结算交付物。
# （附件只追加：被驳回那一版也留在视图里；非法交付不产生附件。）
http_get "/v1/projects/materials?id=$PROJECT_ID"
require_code 200 "读取项目材料视图"
require_jq '.items|length' '4' "项目材料视图条数（O1 + 需求 v1/v2 + 结算）"
[[ "$(jqr --arg t "$C1S" '[.items[]|select(.task_id==$t)]|length')" == "1" ]] \
  || fail "项目材料视图应带上结算卡的交付物"
[[ "$(jqr --arg t "$ORCH1" '[.items[]|select(.task_id==$t)]|length')" == "1" ]] \
  || fail "项目材料视图应带上编排卡的说明"
say "阶段一结算：$C1S 交付合法 JSON 后阶段行写入交接事项与 2 条问题清单，卡直接 done（不进评审）"
assert_pass "结算" "有未完成业务卡 409 stage_has_open_cards；派/重派 201/200 复用；三种非法交付 409 settle_invalid 后卡仍 in_progress 且可重交；合法 JSON 落阶段行（handoff_md + 问题清单 + settled_at）；结算不写评审决策"

# --- 6. 推进 ----------------------------------------------------------------

step "6/9 推进"
advance_stage "$S1"
require_code 200 "推进首个阶段"
require_jq '.stage.status' 'done' "推进后本阶段状态"
require_jq '.stage.decided_by' "$ACTOR" "推进后阶段 decided_by"
require_jq '.next_stage.ordinal' '2' "推进后下一阶段序号"
require_jq '.next_stage.status' 'open' "推进后下一阶段状态"
require_jq '.next_stage.settled_at // "null"' 'null' "新开的阶段还没有结算结果"
ORCH2="$(jqr '.created_task_id')"
[[ -n "$ORCH2" && "$ORCH2" != "null" ]] || fail "推进应在下一阶段建一张编排任务"
refresh_stages
require_stage_jq '[.items|sort_by(.ordinal)[]|.status]|join("/")' 'done/open/pending' "推进后阶段状态序列"
S2="$(stage_id_of 2)"

# 下一阶段恰好一张编排任务，正文带上游交接事项与本阶段白名单（§7.3）。
http_get "/v1/tasks?stage_id=$S2"
require_code 200 "按阶段过滤任务"
require_jq '.items|length' '1' "新开阶段的卡数"
require_jq '.items[0].task_id' "$ORCH2" "新开阶段的卡应是编排卡"
ORCH2_BODY="$(jqr '.items[0].description_md')"
[[ "$ORCH2_BODY" == *"$HANDOFF_1"* ]] || fail "下一阶段编排卡正文应带上游交接事项"
[[ "$ORCH2_BODY" == *"方案(design), 拆解(breakdown)"* ]] || fail "下一阶段编排卡正文应给出本阶段白名单"

# 重复推进与未结算推进（§6.7 / §7.5）。
advance_stage "$S1"
require_code 409 "重复推进同一阶段"
require_body "stage_not_open" "重复推进应返回 stage_not_open"
advance_stage "$S2"
require_code 409 "未结算就推进"
require_body "settle_required" "未结算就推进应返回 settle_required"

# 第二阶段：编排任务 → 业务卡（design + breakdown）→ 结算 → 推进。
claim_card "$W_ORCH" orchestrate "编排 worker claim 第二阶段的编排卡"
require_jq '.task.task_id' "$ORCH2" "第二阶段 claim 到的编排卡"
ORCH2_LEASE="$CLAIMED_LEASE"
create_material report "阶段编排说明" \
"# 编排说明

建一张方案卡与一张拆解卡。" "创建第二阶段编排说明物料"
ORCH2_MATERIAL="$MATERIAL_ID"
report_card "$ORCH2" "$ORCH2_LEASE" "$ORCH2_MATERIAL" "提交第二阶段编排说明"
approve_card "$ORCH2" "$ORCH2_MATERIAL" "验收第二阶段编排任务"

http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" --arg parent "$ORCH2" \
  '{project_id:$pid,kind:"design",title:"方案：阶段闸门",description_md:"# 方案\n",priority:5,parent_task_id:$parent}')"
require_code 201 "建方案卡"
require_jq '.stage_key' 'solution' "方案卡 stage_key"
require_jq '.priority' '5' "方案卡回显请求里的 priority"
# parent_task_id 在详情里读：建卡响应只回行内字段，业务 id 由 GET 的 parent_code 子查询给出。
NEW_CARD="$(jqr '.task_id')"
get_task "$NEW_CARD"
require_code 200 "读取方案卡"
require_jq '.parent_task_id' "$ORCH2" "方案卡 parent_task_id 指向建它的编排卡"
finish_business_card "$W_BIZ" design "方案正文" "# 方案

阶段闸门实现。" "方案卡"
D1="$FINISHED_TASK"

# 拆解卡依赖方案卡：依赖边可查，且上游已 done 时可以领到。
http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" --arg d "$D1" \
  '{project_id:$pid,kind:"breakdown",title:"拆解：阶段闸门",description_md:"# 拆解\n",depends_on:[$d]}')"
require_code 201 "建带依赖的拆解卡"
B1="$(jqr '.task_id')"
http_get "/v1/tasks/dependencies?task_id=$B1"
require_code 200 "读取拆解卡依赖"
require_jq '.items|length' '1' "拆解卡依赖条数"
require_jq '.items[0]' "$D1" "拆解卡依赖指向上游方案卡"
finish_business_card "$W_BIZ" breakdown "拆解正文" "# 拆解

一张执行卡。" "拆解卡"
B1="$FINISHED_TASK"

http_post "/v1/stages/settle" "$(jq -nc --arg s "$S2" --arg a "$ACTOR" '{stage_id:$s,actor:$a}')"
require_code 201 "派第二阶段结算卡"
C2S="$(jqr '.settle_task_id')"
claim_card "$W_ORCH" settle "编排 worker claim 第二阶段结算卡"
require_jq '.task.task_id' "$C2S" "第二阶段领到的结算卡"
C2S_LEASE="$CLAIMED_LEASE"
SETTLE2="$(jq -nc '{handoff_md:"方案与拆解都已完成，可以开工。",issues:[]}')"
create_material report "阶段结算结果" "$SETTLE2" "创建第二阶段结算物料"
C2S_OK="$MATERIAL_ID"
report_card "$C2S" "$C2S_LEASE" "$C2S_OK" "提交第二阶段结算"
require_jq '.status' 'done' "第二阶段结算卡状态"

advance_stage "$S2"
require_code 200 "推进第二阶段"
require_jq '.stage.status' 'done' "第二阶段推进后状态"
require_jq '.next_stage.ordinal' '3' "推进后第三阶段序号"
require_jq '.next_stage.status' 'open' "推进后第三阶段状态"
ORCH3="$(jqr '.created_task_id')"
[[ -n "$ORCH3" && "$ORCH3" != "null" ]] || fail "推进应给第三阶段建编排任务"
S3="$(stage_id_of 3)"

# 第三阶段：编排任务 → dev 卡 → 结算 → 推进到收尾（next_stage=null）。
claim_card "$W_ORCH" orchestrate "编排 worker claim 第三阶段的编排卡"
require_jq '.task.task_id' "$ORCH3" "第三阶段 claim 到的编排卡"
ORCH3_LEASE="$CLAIMED_LEASE"
create_material report "阶段编排说明" \
"# 编排说明

建一张执行卡。" "创建第三阶段编排说明物料"
ORCH3_MATERIAL="$MATERIAL_ID"
report_card "$ORCH3" "$ORCH3_LEASE" "$ORCH3_MATERIAL" "提交第三阶段编排说明"
approve_card "$ORCH3" "$ORCH3_MATERIAL" "验收第三阶段编排任务"

http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" \
  '{project_id:$pid,kind:"requirement",title:"收尾阶段不该有需求卡"}')"
require_code 409 "收尾阶段建白名单外的卡"
require_body "kind_not_in_stage" "收尾阶段的白名单只收 dev"
http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" \
  '{project_id:$pid,kind:"dev",title:"执行：阶段闸门",description_md:"# 执行\n",priority:5}')"
require_code 201 "建执行卡"
require_jq '.stage_key' 'delivery' "执行卡 stage_key"
finish_business_card "$W_BIZ" dev "执行结果" "# 执行结果

验收脚本跑通。" "执行卡"
V1="$FINISHED_TASK"
say "第三阶段执行卡: $V1"

http_post "/v1/stages/settle" "$(jq -nc --arg s "$S3" --arg a "$ACTOR" '{stage_id:$s,actor:$a}')"
require_code 201 "派第三阶段结算卡"
C3S="$(jqr '.settle_task_id')"
claim_card "$W_ORCH" settle "编排 worker claim 第三阶段结算卡"
require_jq '.task.task_id' "$C3S" "第三阶段领到的结算卡"
C3S_LEASE="$CLAIMED_LEASE"
SETTLE3="$(jq -nc '{handoff_md:"实施完成，项目可关闭。",issues:[]}')"
create_material report "阶段结算结果" "$SETTLE3" "创建第三阶段结算物料"
C3S_OK="$MATERIAL_ID"
report_card "$C3S" "$C3S_LEASE" "$C3S_OK" "提交第三阶段结算"
require_jq '.status' 'done' "第三阶段结算卡状态"

advance_stage "$S3"
require_code 200 "推进最后一个阶段"
require_jq '.stage.status' 'done' "最后阶段推进后状态"
require_jq '.next_stage' 'null' "最后阶段没有下一阶段"
require_jq '.created_task_id' '' "最后阶段不建编排任务"

# §7.10：最后一个阶段完成后项目仍 open、但没有 open 阶段，建任务 409 no_open_stage。
http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" \
  '{project_id:$pid,kind:"dev",title:"收尾后的新任务"}')"
require_code 409 "无 open 阶段时建任务"
require_body "no_open_stage" "无 open 阶段建任务应返回 no_open_stage"
assert_pass "推进" "未结算 409 settle_required；推进后本阶段 done、下一阶段 open 并新建编排任务（正文带上游交代与本节白名单）；重复推进 409 stage_not_open；末阶段 next_stage=null 且无 open 阶段建卡 409 no_open_stage"

# --- 7. 回退 ----------------------------------------------------------------

step "7/9 回退"
http_post "/v1/stages/rollback" "$(jq -nc --arg s "$S1" --arg a "$ACTOR" \
  --arg r "并发口径需要重看" '{target_stage_id:$s,actor:$a,reason:$r}')"
require_code 200 "回退到首个阶段"
require_jq '.stage.stage_id' "$S1" "回退目标"
require_jq '.stage.status' 'open' "回退目标状态"
require_jq '.suspended|length' '2' "被挂起的下游阶段数"
require_jq '[.suspended[].ordinal]|join(",")' '2,3' "被挂起的阶段序号"
require_jq '[.suspended[].status]|join(",")' 'pending,pending' "被挂起阶段的状态"
ROLLBACK_ORCH="$(jqr '.created_task_id')"
[[ -n "$ROLLBACK_ORCH" && "$ROLLBACK_ORCH" != "null" ]] || fail "回退应在目标阶段建一张编排任务"
refresh_stages
require_stage_jq '[.items|sort_by(.ordinal)[]|.status]|join("/")' 'open/pending/pending' "回退后阶段状态序列"

# 回退卡正文：回退理由 + 目标阶段的问题清单（§7.3 回退模板）。
get_task "$ROLLBACK_ORCH"
require_code 200 "读取回退编排卡"
require_jq '.project_stage_id' "$S1" "回退卡挂在目标阶段"
require_jq '.kind_id' '5' "回退卡是编排类型"
RB_BODY="$(jqr '.description_md')"
[[ "$RB_BODY" == *"并发口径需要重看"* ]] || fail "回退卡正文应带回退理由"
[[ "$RB_BODY" == *"范围需要收敛到一条主路径"* ]] || fail "回退卡正文应带目标阶段的问题清单"

# 「继续不是重来」：下游已完成的卡原样不动。
for done_task in "$R1" "$D1" "$B1" "$V1" "$ORCH1" "$ORCH2" "$ORCH3" "$C1S" "$C2S" "$C3S"; do
  get_task "$done_task"
  require_code 200 "回退后读取历史卡 $done_task"
  require_jq '.status' 'done' "回退后历史卡 $done_task 状态"
done

# 重复回退 / 回退到非 done 阶段都 409 stage_not_done（§6.7）。
http_post "/v1/stages/rollback" "$(jq -nc --arg s "$S1" --arg a "$ACTOR" \
  --arg r "再来一次" '{target_stage_id:$s,actor:$a,reason:$r}')"
require_code 409 "重复回退同一个阶段"
require_body "stage_not_done" "重复回退应返回 stage_not_done"
http_post "/v1/stages/rollback" "$(jq -nc --arg s "$S2" --arg a "$ACTOR" \
  --arg r "回退到没完成的阶段" '{target_stage_id:$s,actor:$a,reason:$r}')"
require_code 409 "回退到 pending 阶段"
require_body "stage_not_done" "回退到非 done 阶段应返回 stage_not_done"
say "回退：$S1 重新 open，下游 $S2/$S3 → pending，回退卡 $ROLLBACK_ORCH 正文带理由与问题清单"
assert_pass "回退" "目标 done → open、下游到过的阶段一律 → pending、建回退编排任务（正文含理由与目标阶段问题清单）、历史卡原样不动；重复回退与非 done 目标 409 stage_not_done"

# --- 8. 既有断言 · 租约与派单 ------------------------------------------------

step "8/9 既有断言 · 租约与派单"
# 回退后首个阶段又 open：新业务卡仍落在它身上（继续不是重来）。
http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" \
  '{project_id:$pid,kind:"requirement",title:"需求：并发口径复核",description_md:"# 需求\n",priority:10}')"
require_code 201 "回退后建需求卡"
R2="$(jqr '.task_id')"
require_jq '.project_stage_id' "$S1" "回退后新卡落在目标阶段"
require_jq '.stage_key' 'intake' "回退后新卡 stage_key"

claim_card "$W_BIZ" requirement "业务 worker claim 回退后的需求卡"
require_jq '.task.task_id' "$R2" "领到的回退后需求卡"
R2_LEASE="$CLAIMED_LEASE"
get_task "$R2"
require_code 200 "读取卡租约"
L1="$(jqr '.lease_until')"
[[ -n "$L1" && "$L1" != "null" ]] || fail "in_progress 卡应带 lease_until"

sleep 1.1
http_post "/v1/tasks/lease" "$(jq -nc --arg t "$R2" --arg l "$R2_LEASE" '{task_id:$t,lease_id:$l}')"
require_code 200 "显式续租"
RENEWED="$(jqr '.lease_until')"
require_jq '.lease_id' "$R2_LEASE" "显式续租应保持 lease_id 不变"
[[ "$RENEWED" > "$L1" ]] || fail "续租后 lease_until 应递增：$L1 -> $RENEWED"
get_task "$R2"
require_code 200 "续租后复核租约"
require_jq '.lease_until' "$RENEWED" "续租响应与详情租约一致"

# 错误 lease 续租：统一 409 conflict（message 带 lease lost），且不改动租约。
http_post "/v1/tasks/lease" "$(jq -nc --arg t "$R2" '{task_id:$t,lease_id:"l_e2e_bogus"}')"
require_code 409 "错误 lease 续租"
require_body "conflict" "错误 lease 续租应返回 409 conflict"
require_body "lease lost" "错误 lease 续租的 message 应指出 lease lost"
get_task "$R2"
require_code 200 "失败续租后复核租约"
require_jq '.lease_until' "$RENEWED" "失败的续租不应改动 lease_until"

# 持卡心跳只刷新 last_seen，不归还占用、不换租约。
heartbeat_worker "$W_BIZ" '["requirement","design","breakdown","dev"]' "持卡心跳"
http_get "/v1/workers"
require_code 200 "持卡心跳后读取注册表"
require_worker_field "$W_BIZ" current_work_item_id "$R2" "心跳不应释放已持有的卡"
require_worker_field "$W_BIZ" current_lease_id "$R2_LEASE" "心跳不应改动 current_lease_id"

# lease_ttl 接线：详情端点发布的租期等于配置值，也就是 claim 实际用的那个时长。
http_get "/v1/workers?id=$W_BIZ"
require_code 200 "读取持卡 worker 详情"
require_jq '.lease_ttl_seconds' "$LEASE_TTL_SECONDS" "详情 lease_ttl_seconds 应等于配置值"

# 单任务没有取消 / 失败路由：DELETE /v1/tasks 只允许 pending/ready（硬删），
# 对 in_progress 的卡是 409 invalid task transition（人的出口是项目 force 关闭）。
http_delete "/v1/tasks?id=$R2"
require_code 409 "硬删 in_progress 卡"
require_body "invalid task transition" "硬删 in_progress 卡应被拒绝"

# 依赖（§7.2）：建一张依赖 R2 的卡。此刻队列里只有它，而它的上游还没交付，
# 所以另一个声明了 requirement 的 worker 也只能拿到 204 —— 依赖未满足就不派单。
W_IDLE="w_e2e_idle_$(date -u +%s)_$RANDOM"
heartbeat_worker "$W_IDLE" '["requirement"]' "空闲 worker 注册"
http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" --arg d "$R2" \
  '{project_id:$pid,kind:"requirement",title:"需求：依赖复核",description_md:"# 需求\n",depends_on:[$d],priority:1}')"
require_code 201 "建带依赖的需求卡"
R4="$(jqr '.task_id')"
http_get "/v1/tasks/dependencies?task_id=$R4"
require_code 200 "读取带依赖卡的依赖"
require_jq '.items|length' '1' "带依赖卡依赖条数"
require_jq '.items[0]' "$R2" "依赖指向上游需求卡"
http_post "/v1/tasks/claim" "$(jq -nc --arg w "$W_IDLE" '{worker_id:$w,kind:"requirement"}')"
require_code 204 "依赖未满足时 claim"
require_empty "依赖未满足时 claim"

# 队列里再放一张**可领**的同类卡，持卡 worker 再 claim 就撞 409「已持卡」（issue #165 D-1），
# 而不是唯一索引 500，也不是把那张卡悄悄租出去。
http_post "/v1/tasks" "$(jq -nc --arg pid "$PROJECT_ID" \
  '{project_id:$pid,kind:"requirement",title:"需求：排队中的第二张卡",description_md:"# 需求\n"}')"
require_code 201 "建排队中的第二张需求卡"
R3="$(jqr '.task_id')"
http_post "/v1/tasks/claim" "$(jq -nc --arg w "$W_BIZ" '{worker_id:$w,kind:"requirement"}')"
require_code 409 "持卡 worker 再 claim（队列里有卡）"
require_body "conflict" "持卡再 claim 应返回 409 conflict"
require_body "已持卡" "持卡再 claim 的 message 应指出已持卡"
get_task "$R3"
require_code 200 "读取排队中的第二张卡"
require_jq '.status' 'ready' "被拒的 claim 不应改动排队卡状态"
require_jq '.worker_id // "null"' 'null' "被拒的 claim 不应写排队卡 worker_id"

# 队列空时 claim 是 204（不是错误，也不是 body）。
http_post "/v1/tasks/claim" "$(jq -nc --arg w "$W_ORCH" '{worker_id:$w,kind:"settle"}')"
require_code 204 "无卡可领的 claim"
require_empty "无卡可领的 claim"

# 上游交付并被验收后依赖满足：R4（priority 1）比排队中的 R3（0）先被派出去。
create_material requirement "需求正文：并发口径" "# 需求

并发口径统一。" "创建回退后需求物料"
R2_MATERIAL="$MATERIAL_ID"
report_card "$R2" "$R2_LEASE" "$R2_MATERIAL" "提交回退后需求报告"
approve_card "$R2" "$R2_MATERIAL" "验收回退后需求卡"
claim_card "$W_IDLE" requirement "依赖满足后 claim"
require_jq '.task.task_id' "$R4" "依赖满足后领到的卡"
R4_LEASE="$CLAIMED_LEASE"
assert_pass "既有断言" "租约续期 lease_until 递增且 lease_id 不变、错误 lease 409 lease lost、持卡心跳不归还占用、详情 lease_ttl_seconds 与配置同源；未注册 409；持卡再 claim 409 已持卡且排队卡未改动；依赖未满足领不到、上游验收后领到"

# --- 9. 既有断言 · 重启、关闭与保留期 ---------------------------------------

step "9/9 既有断言 · 重启、关闭与保留期"
OLD_PORT="$PORT"
stop_server
start_server
say "重启: $OLD_PORT -> $PORT（同一数据目录）"
get_task "$R4"
require_code 200 "重启后读取持卡卡"
require_jq '.status' 'in_progress' "重启后持卡卡状态"
require_jq '.worker_id' "$W_IDLE" "重启后持卡卡属主"
get_task "$R3"
require_code 200 "重启后读取排队卡"
require_jq '.status' 'ready' "重启后排队卡状态"
get_task "$R1"
require_code 200 "重启后读取已验收卡"
require_jq '.status' 'done' "重启后已验收卡状态"
refresh_stages
require_stage_jq '.items|length' '3' "重启后阶段行条数"
require_stage_jq '[.items|sort_by(.ordinal)[]|.status]|join("/")' 'open/pending/pending' "重启后阶段状态序列"
http_get "/v1/workers"
require_code 200 "重启后读取注册表"
require_worker_count "$W_IDLE" '1' "重启后持卡 worker 仍在册"
require_worker_field "$W_IDLE" current_work_item_id "$R4" "重启后持卡 worker 指针"
say "重启后：阶段行 / 已验收卡 / 持卡卡 / 注册表都还在"

# 未结清的项目必须显式 force 关闭；force 关闭当场取消持卡卡并归还指针（卡 A）。
http_post "/v1/projects/close?id=$PROJECT_ID" ''
require_code 409 "关闭未结清项目"
require_body "unfinished" "未结清项目的关闭应返回 unfinished"
http_post "/v1/projects/close?id=$PROJECT_ID&force=1" ''
require_code 204 "force 关闭项目"
require_empty "force 关闭项目"
get_task "$R4"
require_code 200 "读取被取消的卡"
require_jq '.status' 'cancelled' "force 关闭后持卡卡状态"
require_jq '.lease_id // "null"' 'null' "取消后应释放 lease_id"
require_jq '.worker_id // "null"' 'null' "取消后应释放 worker_id"
http_get "/v1/projects?id=$PROJECT_ID"
require_code 200 "读取 force 关闭后的项目"
require_jq '.status' 'closed' "force 关闭后项目状态"
http_get "/v1/workers"
require_code 200 "取消后读取注册表"
require_worker_count "$W_IDLE" '1' "取消后持有的 worker 不应立刻消失（未过保留期）"
require_worker_field "$W_IDLE" state 'idle' "取消后 worker 状态"
require_worker_field "$W_IDLE" current_work_item_id 'null' "取消后 worker 指针应被清空"
require_worker_field "$W_IDLE" current_lease_id 'null' "取消后 worker 租约应被清空"

# 待办视图：所有卡都已终态（done / cancelled），待办为空。
http_get "/v1/inbox"
require_code 200 "读取待办"
require_jq '.items|length' '0' "全部卡片终态后待办应为空"

# 项目关闭 / 重开（既有）：卡都结清了，不带 force 也能关。
http_post "/v1/projects/reopen?id=$PROJECT_ID" ''
require_code 204 "重开项目"
http_get "/v1/projects?id=$PROJECT_ID"
require_code 200 "读取重开后的项目"
require_jq '.status' 'open' "重开后项目状态"
http_post "/v1/projects/close?id=$PROJECT_ID" ''
require_code 204 "关闭已结清项目"
require_empty "关闭已结清项目"
http_get "/v1/projects?id=$PROJECT_ID"
require_code 200 "读取关闭后的项目"
require_jq '.status' 'closed' "关闭后项目状态"

# #164 前置：只注册、从不领卡的 worker 也是注册表里的正常一行。
W_GHOST="w_e2e_ghost_$(date -u +%s)_$RANDOM"
heartbeat_worker "$W_GHOST" '["dev"]' "无卡 worker 注册"
http_get "/v1/workers"
require_code 200 "读取含无卡 worker 的注册表"
require_worker_count "$W_GHOST" '1' "无卡 worker 在册"
require_worker_field "$W_GHOST" current_work_item_id 'null' "无卡 worker 的指针"

# 保留期清理：先把两行刷新到同一时刻，观察「先不删、到点后一轮 sweep 删掉」。
heartbeat_worker "$W_IDLE" '["requirement"]' "刷新空闲 worker 的 last_seen"
WAIT_START="$(date -u +%s)"
sleep 8
http_get "/v1/workers"
require_code 200 "保留期前读取注册表"
require_worker_count "$W_IDLE" '1' "保留期未到时持有过的 worker 不应被删除"
require_worker_count "$W_GHOST" '1' "保留期未到时无卡 worker 不应被删除"
say "保留期前检查点（+8s）：两个离线 worker 仍在注册表"

say "等待保留期 ${WORKER_RETENTION_SECONDS}s + 一轮 sweep（${SWEEP_INTERVAL_SECONDS}s），上限 ${PRUNE_TIMEOUT_SECONDS}s ..."
PRUNED=0
while :; do
  ELAPSED=$(( $(date -u +%s) - WAIT_START ))
  http_get "/v1/workers"
  require_code 200 "轮询注册表"
  IDLE_ROWS="$(jqr --arg w "$W_IDLE" '[.items[]|select(.worker_id==$w)]|length')"
  GHOST_ROWS="$(jqr --arg w "$W_GHOST" '[.items[]|select(.worker_id==$w)]|length')"
  if [[ "$IDLE_ROWS" == "0" && "$GHOST_ROWS" == "0" ]]; then
    PRUNED=1
    break
  fi
  if [[ "$ELAPSED" -ge "$PRUNE_TIMEOUT_SECONDS" ]]; then
    fail "等待 ${ELAPSED}s 后仍未清理（$W_IDLE=$IDLE_ROWS 行，$W_GHOST=$GHOST_ROWS 行）"
  fi
  sleep 3
done
[[ "$PRUNED" == "1" ]] || fail "保留期清理未发生"
say "清理耗时: ${ELAPSED}s"

# sweep 真的跑过：日志里应有清理行（顺带证明删行来自维护循环而非别的路径）。
if ! grep -q 'pruned stale workers' "$LOG"; then
  fail "服务日志里没有 pruned stale workers，清理来源存疑"
fi
say "服务日志: $(grep 'pruned stale workers' "$LOG" | tail -1)"
assert_pass "既有断言" "重启后注册表 / 任务 / 阶段行仍在；未结清项目 409 unfinished、force 关闭当场取消持卡卡并归还指针；无卡 worker 在册；保留期前不删、超过 worker_retention 且一轮 sweep 后两行都从注册表消失（日志 pruned stale workers）"

# --- 断言行自查 --------------------------------------------------------------

# 期望清单：九步、每步一条断言行。键 = 步骤号 + 标签，逐条要求「恰好出现一次」，
# 一个不少、一个不多 —— 「既有断言」在 8/9 与 9/9 各一条，靠步骤号区分开。
EXPECTED_PASS="1/9 临时环境
2/9 建项与阶段行
3/9 两 worker
4/9 编排任务
5/9 结算
6/9 推进
7/9 回退
8/9 既有断言
9/9 既有断言"

say ""
say "== 断言行自查（九步每步恰好一条 + 六段全覆盖）=="
CHECK_FAILED=0
while IFS= read -r key; do
  [[ -n "$key" ]] || continue
  seen="$(printf '%s\n' "$PASS_LOG" | grep -cxF "$key" || true)"
  seen="$((seen + 0))"
  case "$seen" in
    1) say "  【$key】断言行已登记" ;;
    0)
      printf 'FAIL  [自查] 缺少【%s】的断言行（这一步没有打 PASS 行）\n' "$key" >&2
      CHECK_FAILED=1
      ;;
    *)
      printf 'FAIL  [自查] 【%s】的断言行出现了 %s 次，应恰好 1 次\n' "$key" "$seen" >&2
      CHECK_FAILED=1
      ;;
  esac
done <<< "$EXPECTED_PASS"

# 六段各自要有断言行（「既有断言」跨两步，两条都算）。
for seg_tag in "两 worker" "编排任务" "结算" "推进" "回退" "既有断言"; do
  if ! printf '%s\n' "$PASS_LOG" | grep -qF " $seg_tag"; then
    printf 'FAIL  [自查] 六段缺少「%s」的断言行\n' "$seg_tag" >&2
    CHECK_FAILED=1
  fi
done
[[ "$CHECK_FAILED" == "0" ]] || exit 1

# PASS 行数硬门槛：九步就是九条断言行。少一条也不许在结束语里说「全部通过」。
if [[ "$PASS_COUNT" != "9" ]]; then
  printf 'FAIL  [自查] PASS 行数 = %s，期望 9（每步一条断言行）\n' "$PASS_COUNT" >&2
  exit 1
fi

say ""
say "全部 9 步通过（PASS 行数 $PASS_COUNT = 9 步，六段自查见上）。"
