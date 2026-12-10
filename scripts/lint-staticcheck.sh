#!/usr/bin/env bash
# 静态检查基线门禁：make lint-staticcheck
#
# 做法：staticcheck ./... 全模块扫一遍，把每条「文件:行:列: 说明 (检查码)」归一化成
# 「文件:检查码」（丢行列号、也丢措辞），再与 scripts/staticcheck-baseline.txt 做「单向 + 多重集」比较：
#   · 当前输出里有、基线里没有的（含同一键多出的一次）→ 非 0 退出，并点名 文件:检查码；
#   · 基线里有、当前没有的 → 忽略（只降不升）。
#
# 版本钉死 v0.8.2：基线 7 条是该版本的实测值，换版本诊断集合就变。未安装或版本不符时
# 显式「已跳过」并以 0 退出（本地开发常见状态）；CI 固定 go install @v0.8.2，因此门禁在 CI 必然真跑。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1

WANT='0.8.2'
BASELINE='scripts/staticcheck-baseline.txt'

if ! command -v staticcheck >/dev/null 2>&1; then
  echo "staticcheck 未安装（本门禁要求 v$WANT），本次已跳过；安装：go install honnef.co/go/tools/cmd/staticcheck@v$WANT"
  exit 0
fi

got=$(staticcheck -version 2>&1)
case "$got" in
  *"$WANT"*) ;;
  *)
    echo "staticcheck 版本不符（本门禁要求 v$WANT，实际：$got），本次已跳过；安装：go install honnef.co/go/tools/cmd/staticcheck@v$WANT"
    exit 0
    ;;
esac

if [ ! -f "$BASELINE" ]; then
  echo "FAIL 基线文件不存在：$BASELINE" >&2
  exit 1
fi

work=$(mktemp -d) || exit 1
trap 'rm -rf "$work"' EXIT

staticcheck ./... >"$work/raw.txt" 2>"$work/err.txt"
rc=$?
# staticcheck 退出码：0 无问题；1 有问题；>=2 是工具自身出错（参数错 / 编译失败等），不能当成「有问题」放行
if [ "$rc" -ge 2 ]; then
  echo "FAIL staticcheck 执行失败（exit $rc）：这是工具报错，不是「发现问题」" >&2
  sed 's/^/  /' "$work/err.txt" "$work/raw.txt" >&2
  exit 1
fi

# 归一化：「文件:行:列: 说明 (检查码)」→「文件:检查码」
sed -n 's/^\([^:]*\):[0-9]\{1,\}:[0-9]\{1,\}: .* (\([A-Z][A-Z]*[0-9]\{1,\}\))$/\1:\2/p' "$work/raw.txt" \
  | LC_ALL=C sort >"$work/cur.txt"
# 基线「文件:检查码:说明」→ 只取前两级
grep -vE '^[[:space:]]*(#|$)' "$BASELINE" | cut -d: -f1,2 | LC_ALL=C sort >"$work/base.txt"

if [ -s "$work/raw.txt" ] && [ ! -s "$work/cur.txt" ]; then
  echo 'FAIL staticcheck 输出无法解析（工具输出格式可能已变），门禁未生效，按失败处理：' >&2
  sed 's/^/  /' "$work/raw.txt" >&2
  exit 1
fi

new=$(LC_ALL=C comm -13 "$work/base.txt" "$work/cur.txt")
if [ -n "$new" ]; then
  echo 'FAIL 静态检查门禁：出现基线之外的问题'
  while IFS= read -r item; do
    printf '新增静态检查问题 %s，要么改掉，要么写清保留理由并更新基线\n' "$item"
  done <<<"$new"
  echo "提示：基线文件 $BASELINE（staticcheck v$WANT）"
  exit 1
fi

cur_n=$(wc -l <"$work/cur.txt" | tr -d ' ')
base_n=$(wc -l <"$work/base.txt" | tr -d ' ')
printf 'PASS 静态检查门禁：当前问题 %s 条，均在基线内（基线 %s 条，含 %s 条已清理但未下调的存量）\n' \
  "$cur_n" "$base_n" "$((base_n - cur_n))"
