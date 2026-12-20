#!/usr/bin/env bash
# 跨语言 SQL 语料对照脚本（CI 守卫）。
#
# 语料本体是语言无关的一份 corpus.json（见 pbatis/test/sql_corpus/corpus.json ✓），
# 各语言侧按三层复现：
#   ① 执行层    —— 语句在 SQLite 上真实跑通，断言结果与语料 expect 一致
#   ② 编译层    —— 同一批语句按目标方言渲染，验证占位符风格与方言语法片段
#   ③ ORM 对照层 —— 用各语言自己的 ORM / 表达式 API 表达同一批语句，结果一致
#   ④ 分片层    —— 分片场景下结果集合一致（不断言落在哪张表 ✓）
#
# 本脚本同时是**漂移守卫** ✓：每跑一次都核对「各家语料副本的 md5 与基准一致」✓
# —— 副本被单独改过（哪怕只差一个空格 ✓）就标红 ✓ → 防止「语料悄悄分叉」✓。
# 基准取 gbatis 自带的副本（testdata/sql_corpus/corpus.json ✓ 始终在 ✓）。
#
# 用法：
#   tools/check_corpus.sh                # 全部语言
#   tools/check_corpus.sh go php java python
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
CORPUS="$ROOT/testdata/sql_corpus/corpus.json"

GO_BIN="${GO_BIN:-go}"
PHP_BIN="${PHP_BIN:-php}"
PYTHON_BIN="${PYTHON_BIN:-python}"
CARGO_BIN="${CARGO_BIN:-cargo}"
MVN_BIN="${MVN_BIN:-mvn}"
MAVEN_FLAGS="${MAVEN_FLAGS:--o -B}"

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

# 语言 → 语料副本相对仓库的路径（用来核对 md5 ✓ 一致才说明没跑偏 ✓）
corpus_copy_of() {
  case "$1" in
    go)     echo "testdata/sql_corpus/corpus.json" ;;
    php)    echo "tests/fixtures/sql_corpus/corpus.json" ;;
    java)   echo "jbatis-core/src/test/resources/sql_corpus/corpus.json" ;;
    python) echo "test/sql_corpus/corpus.json" ;;
    rust)   echo "sql_corpus/corpus.json" ;;
    *)      echo "" ;;
  esac
}

# 语言 → 三层测试命令（依次为 执行层 / 编译层 / ORM 对照层 / 分片层）
cmds_of() {
  case "$1" in
    go)
      echo "$GO_BIN test -v -run 'TestSQLCorpus_ExecutesLikePython' ."
      echo "$GO_BIN test -v -run 'TestSQLCorpus_CompilesForDialect' ."
      echo "$GO_BIN test -v -run 'TestSQLCorpusOrm_' ."
      echo "$GO_BIN test -v -run 'TestSQLCorpusSharding_' ."
      ;;
    php)
      echo "$PHP_BIN vendor/bin/phpunit --filter 'SqlCorpusTest::testExecutesLikePython'"
      echo "$PHP_BIN vendor/bin/phpunit --filter 'SqlCorpusTest::testCompilesForDialect'"
      echo "$PHP_BIN vendor/bin/phpunit --filter 'SqlCorpusOrmTest'"
      echo "$PHP_BIN vendor/bin/phpunit --filter 'SqlCorpusShardingTest'"
      ;;
    java)
      echo "$MVN_BIN $MAVEN_FLAGS test -Dtest='SqlCorpusTest' -Dsurefire.failIfNoSpecifiedTests=false"
      echo "$MVN_BIN $MAVEN_FLAGS test -Dtest='SqlCorpusDialectTest' -Dsurefire.failIfNoSpecifiedTests=false"
      echo "$MVN_BIN $MAVEN_FLAGS test -Dtest='SqlCorpusOrmTest' -Dsurefire.failIfNoSpecifiedTests=false"
      echo "$MVN_BIN $MAVEN_FLAGS test -Dtest='SqlCorpusShardingTest' -Dsurefire.failIfNoSpecifiedTests=false && cat jbatis-orm/target/surefire-reports/*SqlCorpusShardingTest.xml"
      ;;
    python)
      echo "$PYTHON_BIN -m pytest test/sql_corpus/test_sql_corpus.py -k test_sql_statement_executes -q"
      echo "$PYTHON_BIN -m pytest test/sql_corpus/test_sql_corpus.py -k test_sql_statement_compiles -q"
      echo "$PYTHON_BIN -m pytest test/sql_corpus/test_sql_corpus_orm.py -q"
      # 分片层：Python 侧还没接（语料里的 sharding 段尚未落成测试 ✓）→ 留空 = 跳过 ✓
      # （留空必须是 SKILL 而不是 PASS ✓ —— 否则就是假绿 ✓）
      echo ""
      ;;
    rust)
      echo "$CARGO_BIN test -p rsbatis --features sqlite --test sql_corpus_sqlite -- --nocapture"
      echo "$CARGO_BIN test -p rsbatis-core --test sql_corpus_compile -- --nocapture"
      echo "$CARGO_BIN test -p rsbatis --features sqlite --test sql_corpus_orm_sqlite -- --nocapture"
      echo "$CARGO_BIN test -p rsbatis --features sqlite,chrono --test sql_corpus_sharding -- --nocapture"
      ;;
    *)      echo "" ;;
  esac
}

LAYERS=("执行层" "编译层" "ORM 对照层" "分片层")

LANGS="$*"
if [[ -z "$LANGS" ]]; then
  LANGS="go php java python rust"
fi

if [[ ! -f "$CORPUS" ]]; then
  echo "语料基准缺失：$CORPUS" >&2
  exit 2
fi

BODY_MD5="$(md5 -q "$CORPUS")"
# 条数：语句数 + 分片用例数（python3 在就精确数 ✓ 没有就退回按 "id": 粗数 ✓）
corpus_stat() {
  local st=""
  if command -v python3 >/dev/null 2>&1; then
    st="$(python3 -c '
import json, sys
d = json.load(open(sys.argv[1]))
s = len(d.get("statements", []))
h = len(d.get("sharding", {}).get("cases", []))
print("%d 条语句 · %d 条分片用例" % (s, h))
' "$CORPUS" 2>/dev/null)"
  fi
  if [[ -z "$st" ]]; then
    st="$(grep -c '"id":' "$CORPUS" 2>/dev/null || echo 0) 条"
  fi
  printf '%s' "$st"
}
CASE_COUNT="$(corpus_stat)"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

overall=0

# 语料副本是否与基准一致（md5 ✓）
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

# 跑一层，返回 0 = 通过 / 2 = 跳过（结果缓存到状态文件 ✓ 不重复跑 ✓）
run_layer() {
  local lang="$1" index="$2"
  local repo cmd out status
  repo="$(repo_of "$lang")"
  if [[ -z "$repo" || ! -d "$repo" ]]; then
    echo "skip $lang (repo not found: ${repo:-none})" >&2
    echo 2 > "$TMP/$lang-$index.status"
    return 2
  fi
  cmd="$(cmds_of "$lang" | sed -n "$((index + 1))p")"
  if [[ -z "${cmd// }" ]]; then
    # 该语言这一层还没接 → 记 SKIP ✓（不能记 PASS ✓ —— 那是假绿 ✓）
    echo 2 > "$TMP/$lang-$index.status"
    return 2
  fi
  out="$(cd "$repo" && eval "$cmd" 2>&1)"
  status=$?
  printf '%s' "$out" > "$TMP/$lang-$index.out"
  echo "$status" > "$TMP/$lang-$index.status"
  return $status
}

status_of() {
  local lang="$1" index="$2" s
  s="$(cat "$TMP/$lang-$index.status" 2>/dev/null)"
  if [[ -z "$s" ]]; then
    run_layer "$lang" "$index" >/dev/null 2>&1
    s="$(cat "$TMP/$lang-$index.status" 2>/dev/null)"
  fi
  echo "${s:-2}"
}

# 用例数（尽力而为 ✓ 取不到显示 ? ✓）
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

echo "语料基准：testdata/sql_corpus/corpus.json（${CASE_COUNT} · md5 ${BODY_MD5}）"
echo "各家副本必须与基准 md5 一致 ✓ —— 不一致说明语料分叉了 ✓"
echo

printf "%-8s %-14s" "LANG" "语料一致"
for layer in "${LAYERS[@]}"; do printf "%-18s" "$layer"; done
printf "\n"
printf "%-8s %-14s" "--------" "--------------"
for layer in "${LAYERS[@]}"; do printf "%-18s" "----------------"; done
printf "\n"

for lang in $LANGS; do
  printf "%-8s %-14s" "$lang" "$(corpus_synced "$lang")"
  for index in 0 1 2 3; do
    s="$(status_of "$lang" "$index")"
    case "$s" in
      0) printf "%-18s" "PASS($(count_of "$lang" "$index"))" ;;
      2) printf "%-18s" "SKIP" ;;
      *) overall=1; printf "%-18s" "FAIL" ;;
    esac
  done
  printf "\n"
done

# 失败时把输出尾巴打出来（CI 里直接能看到原因 ✓）
if [[ $overall -ne 0 ]]; then
  echo
  for lang in $LANGS; do
    for index in 0 1 2 3; do
      if [[ -f "$TMP/$lang-$index.out" ]]; then
        if grep -qiE 'fail' "$TMP/$lang-$index.out" 2>/dev/null; then
          echo "---- $lang / ${LAYERS[$index]} 输出尾部 ----"
          tail -25 "$TMP/$lang-$index.out"
          echo "---- 结束 ----"
        fi
      fi
    done
  done
fi

exit $overall
