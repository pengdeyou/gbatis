#!/usr/bin/env bash
# 跨语言行为一致性对照脚本。
#
# 规范见 BEHAVIOR.md（条目编号 B01~B30）。
# 各语言库的行为测试用同一编号命名，本脚本逐条汇总通过情况。
#
# 用法：
#   tools/check_behavior.sh              # 全部语言
#   tools/check_behavior.sh go java      # 指定语言
#
# 语言标识：
#   go       gbatis（Go，自研 ORM）
#   java     jBatis（Java，自研新版主线，pbatis/jbatis）
#   java-rds jBatis 旧版 rds（MyBatis 增强版，已冻结）
#   rust     rsbatis（Rust，自研 ORM）
#
# 各语言库的位置可用环境变量覆盖：
#   GBATIS_HOME（默认 /Users/dayu/framework）
#
# 兼容 bash 3.2（macOS 自带），不依赖 mapfile / 关联数组。

set -uo pipefail

GBATIS_HOME="${GBATIS_HOME:-/Users/dayu/framework}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SPEC="$ROOT/BEHAVIOR.md"

# 工具链可用环境变量覆盖（本地装在非标准路径时用 ✓）
MVN_BIN="${MVN_BIN:-mvn}"
# MAVEN_FLAGS 默认 "-o -B" 走本地仓库离线 ✓；CI 上要联网拉依赖 → 设成 "-B" ✓
MAVEN_FLAGS="${MAVEN_FLAGS:--o -B}"

if [[ ! -f "$SPEC" ]]; then
  echo "找不到行为规范：$SPEC" >&2
  exit 1
fi

# 规范条目编号（空格分隔）
SPEC_IDS="$(grep -oE '^## B[0-9]{2}' "$SPEC" | grep -oE 'B[0-9]{2}' | sort -u | tr '\n' ' ')"

# 语言配置：仓库路径 / 测试命令 / 测试名正则
repo_of() {
  # 每个语言都可以用独立环境变量覆盖仓库路径（CI 里各仓库 checkout 到不同目录）
  local override=""
  case "$1" in
    go)     override="${GBATIS_GO:-}" ;;
    java)   override="${GBATIS_JAVA:-}" ;;
    java-rds) override="${GBATIS_JAVA_RDS:-}" ;;
    php)    override="${GBATIS_PHP:-}" ;;
    python) override="${GBATIS_PYTHON:-}" ;;
    rust)   override="${GBATIS_RUST:-}" ;;
  esac
  if [[ -n "$override" ]]; then
    echo "$override"
    return
  fi
  case "$1" in
    go)     echo "${GBATIS_HOME}/gbatis-proj/gbatis" ;;
    java)   echo "${GBATIS_HOME}/pbatis/jbatis" ;;
    java-rds) echo "${GBATIS_HOME}/jbatis" ;;
    php)    echo "${GBATIS_HOME}/phpbatis/pbatis" ;;
    python) echo "${GBATIS_HOME}/pbatis/pbatis" ;;
    rust)   echo "${GBATIS_HOME}/rsbatis" ;;
    *)      echo "" ;;
  esac
}

cmd_of() {
  case "$1" in
    go)     echo "go test -run 'Behavior_B' -v ." ;;
    java)   echo "$MVN_BIN $MAVEN_FLAGS test -Dtest='Behavior*Test' -Dsurefire.failIfNoSpecifiedTests=false && cat */target/surefire-reports/*.xml" ;;
    java-rds) echo "$MVN_BIN $MAVEN_FLAGS test -Dtest='Behavior*Test' -Dsurefire.failIfNoSpecifiedTests=false && cat */target/surefire-reports/*.xml" ;;
    php)    echo "composer test -- --filter Behavior --debug" ;;
    python) echo "python -m pytest -v test/behavior -k behavior" ;;
    rust)   echo "cargo test -p rsbatis --features sqlite,chrono --test behavior -v" ;;
    *)      echo "" ;;
  esac
}

pattern_of() {
  case "$1" in
    go)     echo 'Behavior_B[0-9]{2}' ;;
    java)   echo 'behavior_B[0-9]{2}' ;;
    java-rds) echo 'behavior_B[0-9]{2}' ;;
    php)    echo 'behavior_B[0-9]{2}' ;;
    python) echo 'behavior_B[0-9]{2}' ;;
    rust)   echo 'behavior_b[0-9]{2}' ;;
    *)      echo '' ;;
  esac
}

LANGS="$*"
if [[ -z "$LANGS" ]]; then
  LANGS="go java php python rust"
fi

# 结果缓存：每种语言一个以换行分隔的 "id:STATUS" 列表
results_for() {
  lang="$1"
  repo="$(repo_of "$lang")"
  if [[ -z "$repo" || ! -d "$repo" ]]; then
    echo "skip $lang (repo not found: ${repo:-none})" >&2
    for id in $SPEC_IDS; do echo "$id:SKIP"; done
    return
  fi
  echo "=== running $lang behavior tests: ${repo} ===" >&2
  out="$(cd "$repo" && eval "$(cmd_of "$lang")" 2>&1)"
  pat="$(pattern_of "$lang")"
  # 统一剥离前缀，只保留 B01 这样的编号
  # 编号统一转成大写（Rust 侧测试名是 snake_case：behavior_b01_xxx）
  pass_ids="$(echo "$out" | grep -oiE "$pat" | sed -E 's/.*([Bb][0-9]{2})$/\1/' | tr 'a-z' 'A-Z' | sort -u)"
  fail_ids="$(echo "$out" | grep -iE 'fail' | grep -oiE "$pat" | sed -E 's/.*([Bb][0-9]{2})$/\1/' | tr 'a-z' 'A-Z' | sort -u)"
  for id in $SPEC_IDS; do
    if echo "$pass_ids" | grep -qx "$id"; then
      echo "$id:PASS"
    elif echo "$fail_ids" | grep -qx "$id"; then
      echo "$id:FAIL"
    else
      echo "$id:NONE"
    fi
  done
  if [[ -n "$fail_ids" ]]; then
    echo "$out" | grep -E 'FAIL' | head -10 >&2
  fi
}

# 预先跑一次各语言，缓存到临时文件
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
for lang in $LANGS; do
  results_for "$lang" > "$TMP/$lang"
done

status_of() {
  lang="$1"; id="$2"
  grep "^$id:" "$TMP/$lang" 2>/dev/null | head -1 | cut -d: -f2
}

# 输出对照矩阵
printf "%-8s" "ITEM"
for lang in $LANGS; do printf "%-10s" "$lang"; done
printf "\n"
printf "%-8s" "--------"
for lang in $LANGS; do printf "%-10s" "----------"; done
printf "\n"

overall=0
for id in $SPEC_IDS; do
  printf "%-8s" "$id"
  for lang in $LANGS; do
    r="$(status_of "$lang" "$id")"
    case "$r" in
      PASS) printf "%-10s" "✓" ;;
      FAIL) printf "%-10s" "✗"; overall=1 ;;
      SKIP) printf "%-10s" "-" ;;
      *)    printf "%-10s" "?" ;;
    esac
  done
  printf "\n"
done

echo
for lang in $LANGS; do
  p=0; f=0; n=0
  for id in $SPEC_IDS; do
    r="$(status_of "$lang" "$id")"
    case "$r" in
      PASS) p=$((p+1)) ;;
      FAIL) f=$((f+1)) ;;
      *)    n=$((n+1)) ;;
    esac
  done
  total=$(echo $SPEC_IDS | wc -w | tr -d ' ')
  echo "${lang}: pass=${p} fail=${f} none=${n} (total ${total})"
done

exit $overall
