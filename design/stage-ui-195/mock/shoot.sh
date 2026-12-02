#!/usr/bin/env bash
# 阶段交互设计 · 截图脚本（可复现）
#
# 前置：
#   1) node mock/build-mocks.mjs        # 生成每屏目录（mock/<screen>/）
#   2) 一个 browserless CDP 端点（本环境 ws://browserless:3000?token=test-token）
#
# 用法：
#   bash mock/shoot.sh                 # 暗色（验收基准）+ 亮色（对照）全量
#   bash mock/shoot.sh dark            # 只出暗色（验收基准）
#   bash mock/shoot.sh light           # 只出亮色（对照；check.mjs 按亮色命名校验 252 张都在）
#   bash mock/shoot.sh light tasks     # 只出某一屏
#
# 产物：refs/<screen>__<viewport>__<theme>__<state>.png；验收基准 = __dark__，__light__ 为对照（check.mjs 用 light 命名校验存在性）
# 同步：跑完把 refs 拷到 shots/（本卡交付口径，命名完全一致）
set -euo pipefail
cd "$(dirname "$0")/.."

KIT="${DESIGN_KIT:-/home/node/.dsh/profiles/web/node_modules/dsh-agent-cto/design-kit}"
CDP="${DSH_BROWSER_CDP_URL:-ws://browserless:3000?token=test-token}"
HOST="${DSH_BROWSER_HOST:-dsh-agent}"
THEME="${1:-both}"
ONLY="${2:-}"

declare -A STATES=(
  [stage-bar]="default,settling,settled-open,settled-clear,last-done,rolled-back,loading,error"
  [stage-panel]="default,settling,settled-open,settled-clear,done,rolled-back,pending,loading,error,first-open,single-open"
  [rollback-dialog]="default,empty,submitting,error"
  [advance-confirm]="default,last,settle-required,open-cards,stale,identity-unset"
  [tasks]="default,empty,loading,error,no-open-stage"
  [task-detail]="default,stage-record,orchestrate,settle,loading,error"
  [create-task]="default,no-open-stage,loading,error"
)
SCREENS=(stage-bar stage-panel rollback-dialog advance-confirm tasks task-detail create-task)

themes=()
case "$THEME" in
  both) themes=(light dark) ;;
  light|dark) themes=("$THEME") ;;
  *) echo "未知主题：$THEME（light|dark|both）" >&2; exit 2 ;;
esac

for theme in "${themes[@]}"; do
  for screen in "${SCREENS[@]}"; do
    if [[ -n "$ONLY" && "$ONLY" != "$screen" ]]; then continue; fi
    echo "== $screen / $theme / ${STATES[$screen]}"
    node "$KIT/scripts/screenshot.mjs" \
      --mock "mock/$screen" \
      --out refs \
      --screen "$screen" \
      --viewports desktop,tablet,mobile \
      --states "${STATES[$screen]}" \
      --theme "$theme" \
      --url "$CDP" \
      --browser-host "$HOST"
  done
done

rm -rf shots && mkdir -p shots && cp -a refs/. shots/
echo "== 完成：refs/ 与 shots/ 各 $(ls refs | wc -l) 张"
