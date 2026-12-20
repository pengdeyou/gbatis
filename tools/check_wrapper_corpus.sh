#!/usr/bin/env bash
# 跨语言 Wrapper 语料对照脚本（CI 守卫）。
#
# 语料本体是语言无关的一份 corpus.json（wrapper_corpus/corpus.json ✓ 12 条用例 ✓），
# 五个语言各跑一遍，断言**结构**一致：
#   · 叶子谓词数（各语言嵌套方式不同 ✓ 叶子数各语言一定相同 ✓）
#   · 参数条数与值（顺序也一致 ✓）
#   · 更新场景的设置列数
#
# 为什么不断言 SQL 串：各语言的引号 / 占位符风格不同 ✓
# （? / $1 / :1 / @p1 ✓），SQL 文本天然对不上 ✓ —— 结构才是可比的那部分 ✓。
#
# 本脚本同时是**漂移守卫** ✓：每跑一次都核对「各家语料副本的 md5 与本体一致」✓
# —— 副本被单独改过（哪怕只差一个空格 ✓）就标红 ✓ → 防止「语料悄悄分叉」✓。
#
# 用法：
#   tools/check_wrapper_corpus.sh                # 全部语言
#   tools/check_wrapper_corpus.sh go php java python rust
#
# 各语言库的位置可用环境变量覆盖：
#   GBATIS_HOME（默认 /Users/dayu/framework）
#   GBATIS_GO / GBATIS_PHP / GBATIS_JAVA / GBATIS_PYTHON / GBATIS_RUST
#
# 工具链可用环境变量覆盖（本地装在非标准路径时用 ✓）：
#   GO_BIN / PHP_BIN / PYTHON_BIN / CARGO_BIN / MVN_BIN
#   MAVEN_FLAGS（默认 "-o -B" 走本地仓库离线 ✓；CI 上要联网拉依赖 → 设成 "-B" ✓）
#
# 兼容 bash 3.2（macOS 自带）✓，不依赖 mapfile / 关联数组 ✓。

set -uo pipefail

GBATIS_HOME="${GBATIS_HOME:-/Users/dayu/framework}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CORPUS="$ROOT/wrapper_corpus/corpus.json"

GO_BIN="${GO_BIN:-go}"
PHP_BIN="${PHP_BIN:-php}"
PYTHON_BIN="${PYTHON_BIN:-python}"
CARGO_BIN="${CARGO_BIN:-cargo}"
MVN_BIN="${MVN_BIN:-mvn}"
MAVEN_FLAGS="${MAVEN_FLAGS:--o -B}"

# 语言 → 仓库路径
repo_of() {
  local override=""
  case "$1" in
    go)     override="${GBATIS_GO:-}" ;;
    php)    override="${GBATIS_PHP:-}" ;;
    java)   override="${GBATIS_JAVA:-}" ;;
    python) override="${GBATIS_PYTHON:-}" ;;
    rust)   override="${GBATIS_RUST:-}" ;;
  esac
  if [[ -n "$override" ]]; then
    echo "$override"
    return
  fi
  case "$1" in
    go)     echo "${GBATIS_HOME}/gbatis-proj/gbatis" ;;
    php)    echo "${GBATIS_HOME}/phpbatis/pbatis" ;;
    java)   echo "${GBATIS_HOME}/pbatis/jbatis" ;;
    python) echo "${GBATIS_HOME}/pbatis/pbatis" ;;
    rust)   echo "${GBATIS_HOME}/rsbatis" ;;
    *)      echo "" ;;
  esac
}

# 语言 → 测试命令
cmd_of() {
  case "$1" in
    go)     echo "$GO_BIN test -v -run 'TestWrapperCorpus' ." ;;
    php)    echo "$PHP_BIN vendor/bin/phpunit --filter 'WrapperCorpusTest'" ;;
    java)   echo "$MVN_BIN $MAVEN_FLAGS test -Dtest='WrapperCorpusTest' -Dsurefire.failIfNoSpecifiedTests=false" ;;
    python) echo "$PYTHON_BIN -m pytest test/fixtures/wrapper_corpus/test_wrapper_corpus.py -q" ;;
    rust)   echo "$CARGO_BIN test -p rsbatis-orm --test wrapper_corpus" ;;
    *)      echo "" ;;
  esac
}

# 语言 → 语料副本相对仓库的路径（用来核对 md5 ✓ 一致才说明没跑偏 ✓）
corpus_copy_of() {
  case "$1" in
    go)     echo "wrapper_corpus/corpus.json" ;;
    php)    echo "tests/fixtures/wrapper_corpus/corpus.json" ;;
    java)   echo "jbatis-orm/src/test/resources/wrapper_corpus/corpus.json" ;;
    python) echo "test/fixtures/wrapper_corpus/corpus.json" ;;
    rust)   echo "wrapper_corpus/corpus.json" ;;
    *)      echo "" ;;
  esac
}

LANGS="$*"
if [[ -z "$LANGS" ]]; then
  LANGS="go php java python rust"
fi

if [[ ! -f "$CORPUS" ]]; then
  echo "语料本体缺失：$CORPUS" >&2
  exit 2
fi

BODY_MD5="$(md5 -q "$CORPUS")"
CASE_COUNT="$(grep -c '"id":' "$CORPUS" 2>/dev/null || echo 0)"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

overall=0

# 跑一个语言，返回 0 = 通过 / 2 = 跳过
run_lang() {
  local lang="$1" repo cmd out status
  repo="$(repo_of "$lang")"
  if [[ -z "$repo" || ! -d "$repo" ]]; then
    echo "skip $lang (repo not found: ${repo:-none})" >&2
    return 2
  fi
  cmd="$(cmd_of "$lang")"
  if [[ -z "${cmd// }" ]]; then
    echo 2 > "$TMP/$lang.status"
    return 2
  fi
  out="$(cd "$repo" && eval "$cmd" 2>&1)"
  status=$?
  printf '%s' "$out" > "$TMP/$lang.out"
  return $status
}

# 语料副本是否与本体一致（md5 ✓）
corpus_synced() {
  local lang="$1" repo rel
  repo="$(repo_of "$lang")"
  rel="$(corpus_copy_of "$lang")"
  if [[ -z "$repo" || -z "$rel" || ! -f "$repo/$rel" ]]; then
    echo "?"
    return
  fi
  if [[ "$BODY_MD5" == "$(md5 -q "$repo/$rel")" ]]; then
    echo "✓"
  else
    echo "✗"
    overall=1
  fi
}

# 覆盖条数（能数出用例编号的就是它 ✓ 数不出就数测试函数数 ✓）
count_of() {
  local lang="$1" out n
  out="$(cat "$TMP/$lang.out" 2>/dev/null)"
  case "$lang" in
    go)
      # Go 用子测试逐条跑（TestWrapperCorpus/C01…）→ 数去重后的用例编号
      n="$(printf '%s' "$out" | grep -oE '/C[0-9]{2}' | sort -u | wc -l | tr -d ' ')"
      ;;
    php)
      n="$(printf '%s' "$out" | sed -n 's/.*OK (\([0-9][0-9]*\) tests.*/\1/p' | head -1)"
      ;;
    java)
      n="$(printf '%s' "$out" | sed -n 's/.*Tests run: \([0-9]*\).*/\1/p' | head -1)"
      ;;
    python)
      n="$(printf '%s' "$out" | sed -n 's/.*[^0-9]\([0-9]*\) passed.*/\1/p' | tail -1)"
      ;;
    rust)
      n="$(printf '%s' "$out" | sed -n 's/.*ok\. \([0-9][0-9]*\) passed.*/\1/p' | tail -1)"
      ;;
    *) n="" ;;
  esac
  if [[ -z "$n" ]]; then n="?"; fi
  printf '%s' "$n"
}

echo "语料本体：wrapper_corpus/corpus.json（${CASE_COUNT} 条 · md5 ${BODY_MD5}）"
echo "各家副本必须与本体 md5 一致 ✓ —— 不一致说明语料分叉了 ✓ 要么改回来 ✓ 要么把本体一起改 ✓"
echo

printf "%-8s %-12s %-12s %s\n" "LANG" "语料一致" "用例数" "结果"
printf "%-8s %-12s %-12s %s\n" "--------" "------------" "------------" "--------"

for lang in $LANGS; do
  synced="$(corpus_synced "$lang")"
  run_lang "$lang"
  status=$?
  case $status in
    0) result="PASS" ;;
    2) result="SKIP"; overall=1 ;;
    *) overall=1; result="FAIL" ;;
  esac
  printf "%-8s %-12s %-12s %s\n" "$lang" "$synced" "$(count_of "$lang")" "$result"
done

# 失败时把该语言的输出尾巴打出来（CI 里直接能看到原因 ✓）
if [[ $overall -ne 0 ]]; then
  echo
  for lang in $LANGS; do
    if [[ -f "$TMP/$lang.out" ]]; then
      if grep -qE '(^|[^A-Z])(FAIL|FAILED|failed)' "$TMP/$lang.out" 2>/dev/null; then
        echo "---- $lang 输出尾部 ----"
        tail -30 "$TMP/$lang.out"
        echo "---- $lang 结束 ----"
      fi
    fi
  done
fi

exit $overall
