#!/usr/bin/env bash
# 死代码门禁：make lint-deadcode
#
# 做法：用钉死版本的 deadcode 从生产入口 ./cmd/echuan 扫一遍，把「不可达函数」归一化成
# 「文件:符号」（丢掉行列号），再与 scripts/deadcode-baseline.txt 做「单向 + 多重集」比较：
#   · 当前输出里有、基线里没有的条目（含同一键多出的一次）→ 非 0 退出，并点名 文件:符号；
#   · 基线里有、当前输出里已经没有的条目 → 忽略（只降不升：清理后不必回头改基线）。
#
# 不变量（不许 fail-open）：工具输出里「任何无法归一化的行」（编译诊断、工具自身错误等）一律 FAIL
# 并原样打印；「本次 0 条」也不等于「干净」，必须显式提示。否则整棵树编译不过时，
# 可解析集合会缩水，缩水又被当成「存量已清理」，门禁静默变绿。
#
# 为什么扫 ./cmd/echuan 而不是 ./...：./... 会把只被测试引用的包（如 internal/contract）也报出来，
# 那些包本来就不进二进制。本门禁只关心「装进 echuan 之后运行时走不到的函数」；口径与基线一致，
# 换扫描目标等于换基线，别顺手改。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1

TOOL='golang.org/x/tools/cmd/deadcode@v0.54.0'   # 版本钉死（唯一一处钉版本）；存量条数以 scripts/deadcode-baseline.txt 为准，不写在这行
TARGET='./cmd/echuan'
BASELINE='scripts/deadcode-baseline.txt'

if [ ! -f "$BASELINE" ]; then
  echo "FAIL 基线文件不存在：$BASELINE" >&2
  exit 1
fi

work=$(mktemp -d) || exit 1
trap 'rm -rf "$work"' EXIT
: >"$work/cur.txt"; : >"$work/unrec.txt"; : >"$work/lines.txt"

go run "$TOOL" "$TARGET" >"$work/raw.txt" 2>"$work/err.txt"
rc=$?
# 工具本身失败（含「包编译不过」）→ 失败。stderr 里可能有 go run 的下载进度，不能据此判死，只原样带出。
if [ "$rc" -ne 0 ]; then
  echo "FAIL deadcode 执行失败（exit $rc；$TOOL $TARGET）" >&2
  sed 's/^/  /' "$work/err.txt" "$work/raw.txt" >&2
  exit 1
fi

# 去掉 CRLF 与空行后逐行分类：匹配的归一化成「文件:符号」，不匹配的一律进 unrec
tr -d '\r' <"$work/raw.txt" | grep -v '^[[:space:]]*$' >"$work/lines.txt"
awk -v cur="$work/cur.txt" -v bad="$work/unrec.txt" '
  /^[^:]*:[0-9]+:[0-9]+: unreachable func: .+$/ {
    file = $0; sub(/:.*/, "", file)
    sym = $0; sub(/^.*unreachable func: /, "", sym)
    print file ":" sym > cur
    next
  }
  { print > bad }
' "$work/lines.txt"

if [ -s "$work/unrec.txt" ]; then
  echo 'FAIL deadcode 输出里有无法归一化的行（工具报错或编译诊断）—— 门禁未生效，按失败处理，原样输出：' >&2
  sed 's/^/  /' "$work/unrec.txt" >&2
  exit 1
fi

LC_ALL=C sort -o "$work/cur.txt" "$work/cur.txt"
# 基线只认「文件:符号」两段；顺手吃掉 CRLF，免得带 \r 的基线被误判成新增
tr -d '\r' <"$BASELINE" | grep -vE '^[[:space:]]*(#|$)' | sed 's/[[:space:]]\{1,\}$//' | LC_ALL=C sort >"$work/base.txt"

# 单向多重集差：comm -13 = 只在 cur.txt 里出现的行（同一键多出的一次也算一行）
new=$(LC_ALL=C comm -13 "$work/base.txt" "$work/cur.txt")
if [ -n "$new" ]; then
  printf '%s\n' "$new" | LC_ALL=C uniq -c >"$work/new-counts.txt"
  echo 'FAIL 死代码门禁：出现基线之外的死代码'
  while read -r n key; do
    if [ "$n" = '1' ]; then
      printf '新增死代码 %s，要么删掉，要么写清保留理由并更新基线\n' "$key"
    else
      printf '新增死代码 %s（×%s），要么删掉，要么写清保留理由并更新基线\n' "$key" "$n"
    fi
  done <"$work/new-counts.txt"
  echo "提示：基线文件 $BASELINE（$TOOL $TARGET）"
  exit 1
fi

cur_n=$(wc -l <"$work/cur.txt" | tr -d ' ')
base_n=$(wc -l <"$work/base.txt" | tr -d ' ')
if [ "$cur_n" -eq 0 ]; then
  echo "提示：本次 0 条（基线 $base_n 条）—— 请确认 deadcode 确实扫到了代码；0 条本身不等于「干净」"
  printf 'PASS 死代码门禁：本次 0 条，基线 %s 条\n' "$base_n"
  exit 0
fi
if [ "$base_n" -gt "$cur_n" ]; then
  printf 'PASS 死代码门禁：当前 %s 条，基线 %s 条（基线里 %s 条当前未出现，按「只降不升」忽略；若你并未清理代码，请确认工具确实扫到了这些包）\n' \
    "$cur_n" "$base_n" "$((base_n - cur_n))"
else
  printf 'PASS 死代码门禁：当前 %s 条，基线 %s 条\n' "$cur_n" "$base_n"
fi
