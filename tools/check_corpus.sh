#!/usr/bin/env bash
# 跨语言 SQL 语料对照脚本。
#
# 语料本体是语言无关的一份 corpus.json（见 pbatis/test/sql_corpus/corpus.json），
# 各语言侧按三层复现：
#   ① 执行层    —— 语句在 SQLite 上真实跑通，断言结果与语料 expect 一致
#   ② 编译层    —— 同一批语句按目标方言渲染，验证占位符风格与方言语法片段
#   ③ ORM 对照层 —— 用各语言自己的 ORM / 表达式 API 表达同一批语句，结果一致
#
# 用法：
#   tools/check_corpus.sh                # 全部语言
#   tools/check_corpus.sh go php java python
#
# 各语言库的位置可用环境变量覆盖：
#   GBATIS_HOME（默认 /Users/dayu/framework）
#
# 运行依赖（不在 PATH 时请自行补）：
#   go     → /usr/local/bin/go
#   maven  → /Library/Maven/bin/mvn
#   python → pbatis/.venv/bin/python
#   php    → php + vendor/bin/phpunit

set -uo pipefail

GBATIS_HOME="${GBATIS_HOME:-/Users/dayu/framework}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# 语言 → 仓库路径
repo_of() {
  # 每个语言都可以用独立环境变量覆盖仓库路径（CI 里各仓库 checkout 到不同目录）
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

# 语言 → 三层测试命令（依次为 执行层 / 编译层 / ORM 对照层）
cmds_of() {
  case "$1" in
    go)
      echo "go test -v -run 'TestSQLCorpus_ExecutesLikePython' ."
      echo "go test -v -run 'TestSQLCorpus_CompilesForDialect' ."
      echo "go test -v -run 'TestSQLCorpusOrm_' ."
      echo "go test -v -run 'TestSQLCorpusSharding_' ."
      ;;
    php)
      echo "php vendor/bin/phpunit --filter 'SqlCorpusTest::testExecutesLikePython'"
      echo "php vendor/bin/phpunit --filter 'SqlCorpusTest::testCompilesForDialect'"
      echo "php vendor/bin/phpunit --filter 'SqlCorpusOrmTest'"
      echo "php vendor/bin/phpunit --filter 'SqlCorpusShardingTest'"
      ;;
    java)
      echo "mvn -o -B test -Dtest='SqlCorpusTest' -Dsurefire.failIfNoSpecifiedTests=false"
      echo "mvn -o -B test -Dtest='SqlCorpusDialectTest' -Dsurefire.failIfNoSpecifiedTests=false"
      echo "mvn -o -B test -Dtest='SqlCorpusOrmTest' -Dsurefire.failIfNoSpecifiedTests=false"
      echo "mvn -o -B test -Dtest='SqlCorpusShardingTest' -Dsurefire.failIfNoSpecifiedTests=false && cat jbatis-orm/target/surefire-reports/*SqlCorpusShardingTest.xml"
      ;;
    python)
      echo "python -m pytest test/sql_corpus/test_sql_corpus.py -k test_sql_statement_executes -q"
      echo "python -m pytest test/sql_corpus/test_sql_corpus.py -k test_sql_statement_compiles -q"
      echo "python -m pytest test/sql_corpus/test_sql_corpus_orm.py -q"
      ;;
    rust)
      echo "cargo test -p rsbatis --features sqlite --test sql_corpus_sqlite -- --nocapture"
      echo "cargo test -p rsbatis-core --test sql_corpus_compile -- --nocapture"
      echo "cargo test -p rsbatis --features sqlite --test sql_corpus_orm_sqlite -- --nocapture"
      echo "cargo test -p rsbatis --features sqlite,chrono --test sql_corpus_sharding -- --nocapture"
      ;;
    *)      echo "" ;;
  esac
}

# 语言 → 用例数提取正则（从输出里抓「跑了多少条」）
count_pattern_of() {
  case "$1" in
    go)     echo '--- PASS: ' ;;
    php)    echo 'Tests: ' ;;
    java)   echo 'Tests run: ' ;;
    python) echo 'passed' ;;
    rust)   echo 'test result: ok' ;;
    *)      echo '' ;;
  esac
}

LAYERS=("执行层" "编译层" "ORM 对照层" "分片层")

LANGS="$*"
if [[ -z "$LANGS" ]]; then
  LANGS="go php java python rust"
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# 跑一层，返回 0 = 通过
run_layer() {
  local lang="$1" index="$2"
  local repo cmd out status
  repo="$(repo_of "$lang")"
  if [[ -z "$repo" || ! -d "$repo" ]]; then
    echo "skip $lang (repo not found: ${repo:-none})" >&2
    return 2
  fi
  cmd="$(cmds_of "$lang" | sed -n "$((index + 1))p")"
  out="$(cd "$repo" && eval "$cmd" 2>&1)"
  status=$?
  printf '%s' "$out" > "$TMP/$lang-$index.out"
  return $status
}

# 用例数（尽力而为，取不到就显示 ?）
count_of() {
  local lang="$1" index="$2" pattern out n
  pattern="$(count_pattern_of "$lang")"
  out="$(cat "$TMP/$lang-$index.out" 2>/dev/null)"
  case "$lang" in
    go)
      # 分片层是一个测试函数跑完整份语料 → 用它打印的条数；
      # 其余层是子测试（缩进的 --- PASS），顶层测试本身不计
      n="$(printf '%s' "$out" | sed -E -n 's/.*corpus (statements|cases): ([0-9]+).*/\2/p' | head -1)"
      if [[ -z "$n" ]]; then
        n="$(printf '%s' "$out" | grep -c '^    --- PASS: ' || true)"
      fi
      ;;
    php)
      # 分片层是一个测试函数跑完整份语料 → 用它打印的条数；
      # 其余层用 PHPUnit 10 的汇总行 "OK (157 tests, 181 assertions)"
      n="$(printf '%s' "$out" | sed -E -n 's/.*corpus (statements|cases): ([0-9]+).*/\2/p' | head -1)"
      if [[ -z "$n" ]]; then
        n="$(printf '%s' "$out" | sed -n 's/.*(\([0-9][0-9]*\) tests.*/\1/p' | head -1)"
      fi
      if [[ -z "$n" ]]; then
        n="$(printf '%s' "$out" | sed -n 's/.*Tests: \([0-9][0-9]*\).*/\1/p' | head -1)"
      fi
      ;;
    java)
      # 分片层是一个测试方法跑完整份语料 → 用它打印的条数（surefire 报告里）；
      # 其余层用 surefire 的 "Tests run: N"
      n="$(printf '%s' "$out" | sed -E -n 's/.*corpus (statements|cases): ([0-9]+).*/\2/p' | head -1)"
      if [[ -z "$n" ]]; then
        n="$(printf '%s' "$out" | sed -n 's/.*Tests run: \([0-9]*\).*/\1/p' | head -1)"
      fi
      ;;
    python)
      n="$(printf '%s' "$out" | sed -n 's/.*[^0-9]\([0-9]*\) passed.*/\1/p' | tail -1)"
      ;;
    rust)
      # Rust 侧一个测试函数跑完整份语料，用它打印的条数做统计
      n="$(printf '%s' "$out" | sed -E -n 's/.*corpus (statements|cases): ([0-9]+).*/\2/p' | head -1)"
      if [[ -z "$n" ]]; then
        n="$(printf '%s' "$out" | sed -n 's/.*ok\. \([0-9][0-9]*\) passed.*/\1/p' | tail -1)"
      fi
      ;;
    *) n="" ;;
  esac
  if [[ -z "$n" ]]; then n="?"; fi
  printf '%s' "$n"
}

overall=0
printf "%-8s" "LANG"
for layer in "${LAYERS[@]}"; do printf "%-18s" "$layer"; done
printf "\n"
printf "%-8s" "--------"
for layer in "${LAYERS[@]}"; do printf "%-18s" "----------------"; done
printf "\n"

for lang in $LANGS; do
  printf "%-8s" "$lang"
  for index in 0 1 2 3; do
    run_layer "$lang" "$index"
    status=$?
    case $status in
      0) printf "%-18s" "✓ ($(count_of "$lang" "$index"))" ;;
      2) printf "%-18s" "-" ;;
      *) overall=1; printf "%-18s" "✗" ;;
    esac
  done
  printf "\n"
done

echo
for lang in $LANGS; do
  printf "%-8s" "$lang"
  for index in 0 1 2 3; do
    run_layer "$lang" "$index" >/dev/null 2>&1
    status=$?
    case $status in
      0) printf " %-16s" "PASS($(count_of "$lang" "$index"))" ;;
      2) printf " %-16s" "SKIP" ;;
      *) overall=1; printf " %-16s" "FAIL" ;;
    esac
  done
  printf "\n"
done

exit $overall
