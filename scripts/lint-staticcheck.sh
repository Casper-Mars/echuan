#!/usr/bin/env bash
# 静态检查基线门禁：make lint-staticcheck
#
# 做法：staticcheck ./... 全模块扫一遍，把每条「文件:行:列: 说明 (检查码)」归一化成
# 「文件:检查码」（丢行列号、也丢措辞），再与 scripts/staticcheck-baseline.txt 做「单向 + 多重集」比较：
#   · 当前输出里有、基线里没有的（含同一键多出的一次）→ 非 0 退出，并点名 文件:检查码；
#   · 基线里有、当前没有的 → 忽略（只降不升）。
#
# 不变量（不许 fail-open）：工具输出里「任何无法归一化的行」一律 FAIL 并原样打印。
# 典型来源是「整棵树编译不过」时 staticcheck 的两种输出形态：「-: # pkg …」与「… (compile)」——
# 它们解析不成键，若不判死，可解析集合就会从 7 缩到 2，缩水又被当成「存量已清理」，门禁静默变绿。
# 同理「本次 0 条」也不等于「干净」，必须显式提示。
#
# 版本钉死 v0.8.2（本文件 WANT 是唯一来源，CI 用 sed 从这里读版本去 go install）：
# 基线 7 条是该版本的实测值，换版本诊断集合就变。
# REQUIRE_TOOL=1（CI 置位）：工具缺失或版本不符即 FAIL，不许静默跳过；本地默认 0，显式「已跳过」不阻塞。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1

WANT='0.8.2'
BASELINE='scripts/staticcheck-baseline.txt'
REQUIRE_TOOL=${REQUIRE_TOOL:-0}

skip_or_fail() {   # $1 = 现象描述
  if [ "$REQUIRE_TOOL" = '1' ]; then
    echo "FAIL $1（REQUIRE_TOOL=1：CI 里不允许跳过）" >&2
    exit 1
  fi
  echo "$1，本次已跳过；安装：go install honnef.co/go/tools/cmd/staticcheck@v$WANT"
  exit 0
}

if ! command -v staticcheck >/dev/null 2>&1; then
  skip_or_fail "staticcheck 未安装（本门禁要求 v$WANT）"
fi

got=$(staticcheck -version 2>&1)
case "$got" in
  *"$WANT"*) ;;
  *) skip_or_fail "staticcheck 版本不符（本门禁要求 v$WANT，实际：$got）" ;;
esac

if [ ! -f "$BASELINE" ]; then
  echo "FAIL 基线文件不存在：$BASELINE" >&2
  exit 1
fi

work=$(mktemp -d) || exit 1
trap 'rm -rf "$work"' EXIT
: >"$work/cur.txt"; : >"$work/unrec.txt"; : >"$work/lines.txt"

staticcheck ./... >"$work/raw.txt" 2>"$work/err.txt"
rc=$?
# staticcheck 退出码：0 无问题；1 有问题；>=2 是工具自身出错（参数错等），不能当成「有问题」放行
if [ "$rc" -ge 2 ]; then
  echo "FAIL staticcheck 执行失败（exit $rc）：这是工具报错，不是「发现问题」" >&2
  sed 's/^/  /' "$work/err.txt" "$work/raw.txt" >&2
  exit 1
fi
# 正常路径与「编译不过」路径的 stderr 都是空的；一旦有内容就是工具异常，按失败处理
if [ -s "$work/err.txt" ]; then
  echo 'FAIL staticcheck 往 stderr 写了内容（工具报错/编译诊断），门禁未生效，按失败处理，原样输出：' >&2
  sed 's/^/  /' "$work/err.txt" >&2
  exit 1
fi

# 去掉 CRLF 与空行后逐行分类：匹配的归一化成「文件:检查码」，不匹配的一律进 unrec
tr -d '\r' <"$work/raw.txt" | grep -v '^[[:space:]]*$' >"$work/lines.txt"
awk -v cur="$work/cur.txt" -v bad="$work/unrec.txt" '
  /^[^:]*:[0-9]+:[0-9]+: .* \([A-Z][A-Z]*[0-9]+\)$/ {
    file = $0; sub(/:.*/, "", file)
    code = $0; sub(/^.*\(/, "", code); sub(/\)$/, "", code)
    print file ":" code > cur
    next
  }
  { print > bad }
' "$work/lines.txt"

if [ -s "$work/unrec.txt" ]; then
  echo 'FAIL staticcheck 输出里有无法归一化的行（编译诊断或工具自身错误）—— 门禁未生效，按失败处理，原样输出：' >&2
  sed 's/^/  /' "$work/unrec.txt" >&2
  exit 1
fi

LC_ALL=C sort -o "$work/cur.txt" "$work/cur.txt"
# 基线「文件:检查码:说明」→ 只取前两级；顺手吃掉 CRLF
tr -d '\r' <"$BASELINE" | grep -vE '^[[:space:]]*(#|$)' | cut -d: -f1,2 | LC_ALL=C sort >"$work/base.txt"

# 单向多重集差：comm -13 = 只在 cur.txt 里出现的行（同一键多出的一次也算一行）
new=$(LC_ALL=C comm -13 "$work/base.txt" "$work/cur.txt")
if [ -n "$new" ]; then
  printf '%s\n' "$new" | LC_ALL=C uniq -c >"$work/new-counts.txt"
  echo 'FAIL 静态检查门禁：出现基线之外的问题'
  while read -r n key; do
    if [ "$n" = '1' ]; then
      printf '新增静态检查问题 %s，要么改掉，要么写清保留理由并更新基线\n' "$key"
    else
      printf '新增静态检查问题 %s（×%s），要么改掉，要么写清保留理由并更新基线\n' "$key" "$n"
    fi
  done <"$work/new-counts.txt"
  echo "提示：基线文件 $BASELINE（staticcheck v$WANT）"
  exit 1
fi

cur_n=$(wc -l <"$work/cur.txt" | tr -d ' ')
base_n=$(wc -l <"$work/base.txt" | tr -d ' ')
if [ "$cur_n" -eq 0 ]; then
  echo "提示：本次 0 条（基线 $base_n 条）—— 请确认 staticcheck 确实扫到了代码；0 条本身不等于「干净」"
  printf 'PASS 静态检查门禁：本次 0 条，基线 %s 条\n' "$base_n"
  exit 0
fi
if [ "$base_n" -gt "$cur_n" ]; then
  printf 'PASS 静态检查门禁：当前 %s 条，基线 %s 条（基线里 %s 条当前未出现，按「只降不升」忽略；若你并未清理代码，请确认工具确实扫到了这些包）\n' \
    "$cur_n" "$base_n" "$((base_n - cur_n))"
else
  printf 'PASS 静态检查门禁：当前 %s 条，基线 %s 条\n' "$cur_n" "$base_n"
fi
