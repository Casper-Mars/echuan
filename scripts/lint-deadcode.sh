#!/usr/bin/env bash
# 死代码门禁：make lint-deadcode
#
# 做法：用钉死版本的 deadcode 从生产入口 ./cmd/echuan 扫一遍，把「不可达函数」归一化成
# 「文件:符号」（丢掉行列号），再与 scripts/deadcode-baseline.txt 做「单向 + 多重集」比较：
#   · 当前输出里有、基线里没有的条目（含同一键多出的一次）→ 非 0 退出，并点名 文件:符号；
#   · 基线里有、当前输出里已经没有的条目 → 忽略（只降不升：清理后不必回头改基线）。
#
# 为什么扫 ./cmd/echuan 而不是 ./...：./... 会把只被测试引用的包（如 internal/contract）也报出来，
# 那些包本来就不进二进制。本门禁只关心「装进 echuan 之后运行时走不到的函数」；口径与基线一致，
# 换扫描目标等于换基线，别顺手改。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1

TOOL='golang.org/x/tools/cmd/deadcode@v0.54.0'   # 版本钉死：基线 55 条是该版本的实测值
TARGET='./cmd/echuan'
BASELINE='scripts/deadcode-baseline.txt'

if [ ! -f "$BASELINE" ]; then
  echo "FAIL 基线文件不存在：$BASELINE" >&2
  exit 1
fi

work=$(mktemp -d) || exit 1
trap 'rm -rf "$work"' EXIT

go run "$TOOL" "$TARGET" >"$work/raw.txt" 2>"$work/err.txt"
rc=$?
if [ "$rc" -ne 0 ]; then
  echo "FAIL deadcode 执行失败（exit $rc；$TOOL $TARGET）" >&2
  sed 's/^/  /' "$work/err.txt" >&2
  exit 1
fi

# 归一化：「文件:行:列: unreachable func: 符号」→「文件:符号」
sed -n 's/^\([^:]*\):[0-9]\{1,\}:[0-9]\{1,\}: unreachable func: \(.\+\)$/\1:\2/p' "$work/raw.txt" \
  | LC_ALL=C sort >"$work/cur.txt"
grep -vE '^[[:space:]]*(#|$)' "$BASELINE" | sed 's/[[:space:]]\{1,\}$//' | LC_ALL=C sort >"$work/base.txt"

# 有输出却一条都解析不出来 = 工具输出格式变了，门禁会瞎掉，按失败处理（不许静默变绿）
if [ -s "$work/raw.txt" ] && [ ! -s "$work/cur.txt" ]; then
  echo 'FAIL deadcode 输出无法解析（工具输出格式可能已变），门禁未生效，按失败处理：' >&2
  sed 's/^/  /' "$work/raw.txt" >&2
  exit 1
fi

# 单向多重集差：comm -13 = 只在 cur.txt 里出现的行（同一键多出的一次也算一行）
new=$(LC_ALL=C comm -13 "$work/base.txt" "$work/cur.txt")
if [ -n "$new" ]; then
  echo 'FAIL 死代码门禁：出现基线之外的死代码'
  while IFS= read -r item; do
    printf '新增死代码 %s，要么删掉，要么写清保留理由并更新基线\n' "$item"
  done <<<"$new"
  echo "提示：基线文件 $BASELINE（$TOOL $TARGET）"
  exit 1
fi

cur_n=$(wc -l <"$work/cur.txt" | tr -d ' ')
base_n=$(wc -l <"$work/base.txt" | tr -d ' ')
printf 'PASS 死代码门禁：当前不可达函数 %s 条，均在基线内（基线 %s 条，含 %s 条已清理但未下调的存量）\n' \
  "$cur_n" "$base_n" "$((base_n - cur_n))"
