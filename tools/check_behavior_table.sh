#!/usr/bin/env bash
# B 行为规范（B01~B37）跨语言覆盖表守卫。
#
# 与 check_behavior.sh 的分工：
#   - check_behavior.sh       跑真实测试 → 权威的「通过」结论
#   - check_behavior_table.sh 扫测试文件里真实存在的条目 → 核对 BEHAVIOR.md 手写总览表
# 两者互补：前者抓「测试没过」，后者抓「改了测试忘改表 / 表里打勾但测试没写」。
#
# 用法：
#   tools/check_behavior_table.sh              # 全部语言
#   tools/check_behavior_table.sh go php       # 指定语言
#
# 各语言仓库位置可用环境变量覆盖（CI 里 checkout 到不同目录）：
#   GBATIS_GO / GBATIS_JAVA / GBATIS_JAVA_RDS / GBATIS_PHP / GBATIS_PYTHON / GBATIS_RUST
#   GBATIS_HOME（默认 /Users/dayu/framework）

set -uo pipefail

GBATIS_HOME="${GBATIS_HOME:-/Users/dayu/framework}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SPEC="${BEHAVIOR_SPEC:-${ROOT}/BEHAVIOR.md}"

if [[ ! -f "$SPEC" ]]; then
  echo "找不到行为规范：$SPEC" >&2
  exit 1
fi

LANGS="$*"
if [[ -z "$LANGS" ]]; then
  LANGS="go php java java-rds python rust"
fi

repo_of() {
  local override=""
  case "$1" in
    go)       override="${GBATIS_GO:-}" ;;
    java)     override="${GBATIS_JAVA:-}" ;;
    java-rds) override="${GBATIS_JAVA_RDS:-}" ;;
    php)      override="${GBATIS_PHP:-}" ;;
    python)   override="${GBATIS_PYTHON:-}" ;;
    rust)     override="${GBATIS_RUST:-}" ;;
  esac
  if [[ -n "$override" ]]; then echo "$override"; return; fi
  case "$1" in
    go)       echo "${GBATIS_HOME}/gbatis-proj/gbatis" ;;
    java)     echo "${GBATIS_HOME}/pbatis/jbatis" ;;
    java-rds) echo "${GBATIS_HOME}/jbatis" ;;
    php)      echo "${GBATIS_HOME}/phpbatis/pbatis" ;;
    python)   echo "${GBATIS_HOME}/pbatis/pbatis" ;;
    rust)     echo "${GBATIS_HOME}/rsbatis" ;;
    *)        echo "" ;;
  esac
}

row_of() {
  case "$1" in
    go) echo "go" ;;
    java) echo "java" ;;
    java-rds) echo "java-rds" ;;
    php) echo "php" ;;
    python) echo "python" ;;
    rust) echo "rust" ;;
  esac
}

# 各语言测试文件里「函数定义行」的编号正则（只认函数定义，不认注释里的提及）
# 输出：匹配到的编号（B01 形式，大写）
actual_of() {
  local repo="$1" lang="$2"
  [[ -d "$repo" ]] || return 0
  local ext pattern
  case "$lang" in
    go)       ext='*_test.go'; pattern='func TestBehavior_B[0-9]{2}' ;;
    java)     ext='*.java'; pattern='testBehavior_B[0-9]{2}' ;;
    # java-rds 旧版用 behavior_B01（小写 behavior ✓ 大写 B ✓）与新版不同
    java-rds) ext='*.java'; pattern='behavior_B[0-9]{2}' ;;
    php)      ext='*.php';  pattern='testBehavior_B[0-9]{2}' ;;
    python)   ext='*.py';   pattern='test_behavior_B[0-9]{2}' ;;
    rust)     ext='*.rs';   pattern='fn behavior_b[0-9]{2}' ;;
    *)        return 0 ;;
  esac
  # 只扫测试目录（Go 的 *_test.go 名字自带 test ✓ Java/PHP/Python/Rust 都在 *test* 路径下）
  # 剪掉依赖/构建目录：Python 的 .venv 里有 1900+ 个含 test 的文件 ✓ 不剪会拖到分钟级
  find "$repo" \
    -path '*/target' -prune -o -path '*/.git' -prune -o -path '*/.venv' -prune -o \
    -path '*/node_modules' -prune -o -path '*/vendor' -prune -o -path '*/doc/build' -prune -o \
    -path '*test*' -name "$ext" -print0 2>/dev/null \
    | xargs -0 grep -ohE "$pattern" 2>/dev/null \
    | grep -oE '[Bb][0-9]{2}' | tr 'a-z' 'A-Z' | sort -u | tr '\n' ' '
}

# 从 BEHAVIOR.md 的「支持情况总览」代码块解析某语言打勾的编号
expected_of() {
  python3 - "$SPEC" "$1" <<'PY'
import sys

path, row = sys.argv[1], sys.argv[2]
lines = open(path, encoding="utf-8").read().splitlines()
ids = []
columns = []
in_block = False
for line in lines:
    stripped = line.strip()
    if stripped.startswith("```"):
        in_block = not in_block
        if not in_block:
            columns = []
        continue
    if not in_block:
        continue
    parts = stripped.split()
    if not parts:
        continue
    # 表头行：条目 B01 B02 ...
    if parts[0] == "条目":
        columns = [p for p in parts[1:] if p.startswith("B") and len(p) == 3 and p[1:].isdigit()]
        continue
    # 数据行：go ✓ ✓ ...  （语言名必须精确匹配，避免 go 命中 goal）
    if parts[0] == row and columns:
        for col, cell in zip(columns, parts[1:]):
            if cell == "✓":
                ids.append(col)
print(" ".join(sorted(set(ids))))
PY
}

overall=0
printf "%-10s %-10s %-10s %-10s %s\n" "LANG" "表格" "测试" "结论" "差异"
printf "%-10s %-10s %-10s %-10s %s\n" "----------" "----------" "----------" "----------" "----"
for lang in $LANGS; do
  row="$(row_of "$lang")"
  repo="$(repo_of "$lang")"
  expected="$(expected_of "$row")"
  actual="$(actual_of "$repo" "$lang")"

  exp_list="$(echo "$expected" | tr ' ' '\n' | grep -E '^B[0-9]{2}$' | sort -u)"
  act_list="$(echo "$actual" | tr ' ' '\n' | grep -E '^B[0-9]{2}$' | sort -u)"
  exp_n="$(echo "$exp_list" | grep -c . )"
  act_n="$(echo "$act_list" | grep -c . )"

  # 表格打勾但测试文件里没有 → 真漂移（表吹牛）；测试有但表格没打勾 → 表格漏记
  only_table="$(comm -23 <(echo "$exp_list") <(echo "$act_list") | tr '\n' ' ')"
  only_test="$(comm -13 <(echo "$exp_list") <(echo "$act_list") | tr '\n' ' ')"

  if [[ -z "$only_table" && -z "$only_test" ]]; then
    verdict="一致"
  else
    verdict="漂移"
    overall=1
  fi
  diff_desc=""
  [[ -n "$only_table" ]] && diff_desc="表有测试无: ${only_table}"
  [[ -n "$only_test" ]] && diff_desc="${diff_desc} 测试有表无: ${only_test}"

  printf "%-10s %-10s %-10s %-10s %s\n" "$lang" "$exp_n" "$act_n" "$verdict" "${diff_desc# }"
done

echo
if [[ "$overall" -eq 0 ]]; then
  echo "全部一致 ✓ —— 规范表的覆盖与各语言测试里的真实条目对得上 ✓"
else
  echo "存在漂移 ✗ —— 规范表与测试条目对不上，请核对后同步 ✓" >&2
fi
exit "$overall"
