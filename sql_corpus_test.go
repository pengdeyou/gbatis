package gbatis_test

// 跨语言 SQL 语料对照（Go 侧）。
//
// 语料本体是 testdata/sql_corpus/corpus.json，与 PyBatis（pbatis/test/sql_corpus/corpus.json）、
// jBatis（jbatis-core/src/test/resources/sql_corpus/corpus.json）、
// pbatis（php-pbatis/tests/fixtures/sql_corpus/corpus.json）是同一份内容 ——
// 这里在 SQLite 上真实执行每条可执行语句，按语料声明断言行数 / 行内容 / 标量值，
// 形成「同一条 SQL 在四个语言上结果一致」的强约束。
//
// 方言专属语句（MySQL / PostgreSQL / Oracle / SQL Server）不在这里执行：
// 与其它语言一致，由各自语言的编译层覆盖。
//
// 运行：go test -run TestSQLCorpus_ -v

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gitee.com/gbatis/gbatis/v2"
	"gitee.com/gbatis/gbatis/v2/expr"

	_ "modernc.org/sqlite"
)

// ---------- 语料结构 ----------

type corpus struct {
	Version    string           `json:"version"`
	Name       string           `json:"name"`
	Schema     []string         `json:"schema"`
	Seeds      []corpusSeed     `json:"seeds"`
	Statements []corpusStatement `json:"statements"`
}

type corpusSeed struct {
	ID  string `json:"id"`
	SQL string `json:"sql"`
}

type corpusStatement struct {
	ID             string         `json:"id"`
	Category       string         `json:"category"`
	Title          string         `json:"title"`
	Dialect        string         `json:"dialect"`
	SQL            string         `json:"sql"`
	Exec           string         `json:"exec"`
	Params         any            `json:"params"`
	Expr           map[string]any `json:"expr"`
	Expect         map[string]any `json:"expect"`
	ExpectKind     string         `json:"expect_kind"`
	ExpectContains []string       `json:"expect_contains"`
	Verify         map[string]any `json:"verify"`
	Setup          []string       `json:"setup"`
	Seeds          []string       `json:"seeds"`
}

// label 返回语句标识（verify 子句没有 id）。
func (s corpusStatement) label() string {
	if s.ID == "" {
		return "verify"
	}
	return s.ID
}

// verifyStatement 把 verify 定义解析成语句（与普通语句同构）。
func (s corpusStatement) verifyStatement(t *testing.T) *corpusStatement {
	t.Helper()
	if len(s.Verify) == 0 {
		return nil
	}
	raw, err := json.Marshal(s.Verify)
	if err != nil {
		t.Fatalf("verify 序列化失败: %v", err)
	}
	var stmt corpusStatement
	if err := json.Unmarshal(raw, &stmt); err != nil {
		t.Fatalf("verify 解析失败: %v", err)
	}
	return &stmt
}

// loadCorpus 读取语料。
func loadCorpus(t *testing.T) *corpus {
	t.Helper()
	path := filepath.Join("testdata", "sql_corpus", "corpus.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取语料失败: %v", err)
	}
	var c corpus
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatalf("解析语料失败: %v", err)
	}
	return &c
}

// ---------- 测试 ----------

func TestSQLCorpus_ExecutesLikePython(t *testing.T) {
	c := loadCorpus(t)
	executable := 0
	for _, spec := range c.Statements {
		if spec.Dialect != "portable" && spec.Dialect != "sqlite" {
			continue
		}
		executable++
		t.Run(spec.ID, func(t *testing.T) {
			runCorpusStatement(t, c, spec)
		})
	}
	if executable == 0 {
		t.Fatal("没有可执行语句")
	}
}

// runCorpusStatement 在独立临时库上执行一条语料语句并断言结果。
func runCorpusStatement(t *testing.T, c *corpus, spec corpusStatement) {
	t.Helper()
	ctx := context.Background()
	dsn := filepath.Join(t.TempDir(), "corpus.db")
	e, err := gbatis.Open("sqlite", dsn, gbatis.WithDialect(gbatis.SQLiteDialect{}))
	if err != nil {
		t.Fatalf("打开引擎失败: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })

	db := e.DB()
	for _, ddl := range c.Schema {
		if _, err := db.ExecContext(ctx, ddl); err != nil {
			t.Fatalf("建表失败: %v", err)
		}
	}
	for _, seedID := range seedIDsFor(c, spec) {
		seed := seedByID(c, seedID)
		if _, err := db.ExecContext(ctx, seed.SQL); err != nil {
			t.Fatalf("灌种子数据失败: %v", err)
		}
	}

	executeCorpusStatement(t, ctx, e, db, spec)

	if verify := spec.verifyStatement(t); verify != nil {
		verifyCorpusStatement(t, ctx, e, db, spec, verify)
	}
}

// executeCorpusStatement 按语料声明的执行方式执行语句。
func executeCorpusStatement(t *testing.T, ctx context.Context, e *gbatis.Engine, db *sql.DB, spec corpusStatement) {
	t.Helper()
	switch spec.Exec {
	case "script":
		runScript(t, ctx, db, spec.SQL)
	case "driver":
		// 位置参数（? 占位符）
		sqlText, params := toPositional(spec.SQL, spec.Params)
		if spec.ExpectKind == "scalar" {
			value := queryScalar(t, ctx, db, sqlText, params)
			assertScalar(t, spec, value)
			return
		}
		assertRows(t, spec, queryRows(t, ctx, db, sqlText, params))
	case "executemany":
		batch, ok := spec.Params.([]any)
		if !ok {
			t.Fatalf("executemany 需要参数列表: %s", spec.label())
		}
		for _, item := range batch {
			m, ok := item.(map[string]any)
			if !ok {
				t.Fatalf("executemany 的每一项都要是参数表: %s", spec.label())
			}
			sqlText, params := toPositional(spec.SQL, m)
			if _, err := db.ExecContext(ctx, sqlText, params...); err != nil {
				t.Fatalf("批量执行失败: %v", err)
			}
		}
	case "rows":
		sqlText, params, err := buildStatement(e, spec)
		if err != nil {
			t.Fatalf("构造语句失败: %v", err)
		}
		assertRows(t, spec, queryRows(t, ctx, db, sqlText, params))
	case "scalar":
		sqlText, params, err := buildStatement(e, spec)
		if err != nil {
			t.Fatalf("构造语句失败: %v", err)
		}
		assertScalar(t, spec, queryScalar(t, ctx, db, sqlText, params))
	default:
		sqlText, params, err := buildStatement(e, spec)
		if err != nil {
			t.Fatalf("构造语句失败: %v", err)
		}
		res, err := db.ExecContext(ctx, sqlText, params...)
		if err != nil {
			t.Fatalf("执行失败: %v", err)
		}
		if want, ok := spec.Expect["rowcount"]; ok {
			affected, _ := res.RowsAffected()
			if int(affected) != int(toFloat(want)) {
				t.Fatalf("%s：受影响行数不符，期望 %v 实际 %d", spec.label(), want, affected)
			}
		}
	}
}

// verifyCorpusStatement 执行后复查数据影响。
func verifyCorpusStatement(t *testing.T, ctx context.Context, e *gbatis.Engine, db *sql.DB,
	spec corpusStatement, verify *corpusStatement) {
	t.Helper()
	for _, setup := range setupStatements(verify) {
		if _, err := db.ExecContext(ctx, setup); err != nil {
			t.Fatalf("verify 前置语句失败: %v", err)
		}
	}
	switch verify.Exec {
	case "scalar":
		sqlText, params, err := buildStatement(e, *verify)
		if err != nil {
			t.Fatalf("构造 verify 语句失败: %v", err)
		}
		assertScalar(t, *verify, queryScalar(t, ctx, db, sqlText, params))
	case "execute":
		sqlText, params, err := buildStatement(e, *verify)
		if err != nil {
			t.Fatalf("构造 verify 语句失败: %v", err)
		}
		res, err := db.ExecContext(ctx, sqlText, params...)
		if err != nil {
			t.Fatalf("verify 执行失败: %v", err)
		}
		if want, ok := verify.Expect["rowcount"]; ok {
			affected, _ := res.RowsAffected()
			if int(affected) != int(toFloat(want)) {
				t.Fatalf("verify[%s]：受影响行数不符，期望 %v 实际 %d", spec.label(), want, affected)
			}
		}
	default:
		sqlText, params, err := buildStatement(e, *verify)
		if err != nil {
			t.Fatalf("构造 verify 语句失败: %v", err)
		}
		assertRows(t, *verify, queryRows(t, ctx, db, sqlText, params))
	}
}

// buildStatement 构造可执行语句（SQL 文本 + 参数值）。
func buildStatement(e *gbatis.Engine, spec corpusStatement) (string, []any, error) {
	if len(spec.Expr) > 0 {
		kind, _ := spec.Expr["kind"].(string)
		if kind != "in_expanding" {
			return "", nil, fmt.Errorf("未知的 expr kind: %s", kind)
		}
		table, _ := spec.Expr["table"].(string)
		column, _ := spec.Expr["column"].(string)
		param, _ := spec.Expr["param"].(string)
		dialect := gbatis.SQLiteDialect{}
		values := []any{}
		if named, ok := spec.Params.(map[string]any); ok {
			switch v := named[param].(type) {
			case []any:
				values = v
			default:
				if v != nil {
					values = []any{v}
				}
			}
		}
		// 用表达式 API 构造条件（IN 列表展开）
		whereSQL, params := expr.In(column, values...).Build(dialect, 1)
		sqlText := fmt.Sprintf("SELECT %s FROM %s WHERE %s",
			dialect.Quote(column), dialect.Quote(table), whereSQL)
		return sqlText, params, nil
	}
	sqlText, params := toPositional(spec.SQL, spec.Params)
	return sqlText, params, nil
}

// runScript 执行多语句脚本（事务脚本按 BEGIN/COMMIT/ROLLBACK 语义处理）。
func runScript(t *testing.T, ctx context.Context, db *sql.DB, script string) {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("开启事务失败: %v", err)
	}
	committed := false
	for _, part := range splitScript(script) {
		switch strings.ToUpper(part) {
		case "BEGIN":
			continue
		case "COMMIT":
			if err := tx.Commit(); err != nil {
				t.Fatalf("提交事务失败: %v", err)
			}
			committed = true
			continue
		case "ROLLBACK":
			if err := tx.Rollback(); err != nil {
				t.Fatalf("回滚事务失败: %v", err)
			}
			committed = true
			continue
		}
		if _, err := tx.ExecContext(ctx, part); err != nil {
			t.Fatalf("执行脚本片段失败: %v", err)
		}
	}
	if !committed {
		if err := tx.Commit(); err != nil {
			t.Fatalf("提交事务失败: %v", err)
		}
	}
}

// toPositional 把 :name 命名参数改写成 ? 位置参数。
//
// 参数值按占位符出现顺序收集 —— 与行为规范 B24 的核心约束一致。
func toPositional(sqlText string, params any) (string, []any) {
	named, ok := params.(map[string]any)
	if !ok {
		// 位置参数（列表）原样返回
		if list, ok := params.([]any); ok {
			return sqlText, list
		}
		return sqlText, nil
	}
	var out strings.Builder
	values := []any{}
	i := 0
	for i < len(sqlText) {
		c := sqlText[i]
		if c == '\'' {
			end := endOfQuoted(sqlText, i, '\'')
			out.WriteString(sqlText[i:end])
			i = end
			continue
		}
		if c == ':' {
			if i+1 < len(sqlText) && sqlText[i+1] == ':' {
				out.WriteString("::")
				i += 2
				continue
			}
			j := i + 1
			for j < len(sqlText) && (isAlnum(sqlText[j]) || sqlText[j] == '_') {
				j++
			}
			name := sqlText[i+1 : j]
			if name == "" {
				out.WriteByte(c)
				i++
				continue
			}
			out.WriteByte('?')
			values = append(values, named[name])
			i = j
			continue
		}
		out.WriteByte(c)
		i++
	}
	return out.String(), values
}

// endOfQuoted 返回引号段结束位置（不含结束引号）。
func endOfQuoted(s string, start int, quote byte) int {
	i := start + 1
	for i < len(s) {
		if s[i] == quote {
			if i+1 < len(s) && s[i+1] == quote {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return len(s)
}

func isAlnum(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// splitScript 按分号切分多语句脚本。
func splitScript(script string) []string {
	parts := []string{}
	for _, part := range strings.Split(script, ";") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return parts
}

// ---------- 查询与断言 ----------

// queryRows 查询并按位置取列（同名列不会被覆盖）。
func queryRows(t *testing.T, ctx context.Context, db *sql.DB, sqlText string, params []any) [][]any {
	t.Helper()
	rows, err := db.QueryContext(ctx, sqlText, params...)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("读取列名失败: %v", err)
	}
	out := [][]any{}
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("读取行失败: %v", err)
		}
		out = append(out, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历结果失败: %v", err)
	}
	return out
}

// queryScalar 查询第一行的第一列。
func queryScalar(t *testing.T, ctx context.Context, db *sql.DB, sqlText string, params []any) any {
	t.Helper()
	rows := queryRows(t, ctx, db, sqlText, params)
	if len(rows) == 0 || len(rows[0]) == 0 {
		return nil
	}
	return rows[0][0]
}

// assertRows 断言结果集。
func assertRows(t *testing.T, spec corpusStatement, actual [][]any) {
	t.Helper()
	if want, ok := spec.Expect["rowcount"]; ok {
		if len(actual) != int(toFloat(want)) {
			t.Fatalf("%s：行数不符，期望 %v 实际 %d", spec.label(), want, len(actual))
		}
	}
	expected := expectedRows(spec.Expect)
	if len(expected) != len(actual) {
		t.Fatalf("%s：行数不符，期望 %d 实际 %d", spec.label(), len(expected), len(actual))
	}
	for i, row := range expected {
		if len(row) != len(actual[i]) {
			t.Fatalf("%s：第 %d 行列数不符，期望 %d 实际 %d", spec.label(), i, len(row), len(actual[i]))
		}
		for c, want := range row {
			if !valueEquals(actual[i][c], want) {
				t.Fatalf("%s：第 %d 行第 %d 列不符，期望 %v 实际 %v", spec.label(), i, c, want, actual[i][c])
			}
		}
	}
}

// assertScalar 断言标量结果。
func assertScalar(t *testing.T, spec corpusStatement, actual any) {
	t.Helper()
	want := spec.Expect["value"]
	if !valueEquals(actual, want) {
		t.Fatalf("%s：标量不符，期望 %v 实际 %v", spec.label(), want, actual)
	}
}

// expectedRows 把 JSON 里的期望行转成 [][]any。
func expectedRows(expect map[string]any) [][]any {
	rows := [][]any{}
	list, ok := expect["rows"].([]any)
	if !ok {
		return rows
	}
	for _, item := range list {
		values := []any{}
		row, ok := item.([]any)
		if !ok {
			continue
		}
		values = append(values, row...)
		rows = append(rows, values)
	}
	return rows
}

// valueEquals 数值相等（浮点带容差），否则按字符串比较。
func valueEquals(actual, expected any) bool {
	if actual == nil || expected == nil {
		return actual == nil && expected == nil
	}
	af, aok := toFloatOK(actual)
	ef, eok := toFloatOK(expected)
	if aok && eok {
		return math.Abs(af-ef) <= math.Max(1e-9, math.Abs(ef)*1e-9)
	}
	if ab, ok := actual.(bool); ok {
		if eb, ok := expected.(bool); ok {
			return ab == eb
		}
	}
	return fmt.Sprint(actual) == fmt.Sprint(expected)
}

func toFloatOK(v any) (float64, bool) {
	switch value := v.(type) {
	case float64:
		return value, true
	case float32:
		return float64(value), true
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	case int32:
		return float64(value), true
	case uint64:
		return float64(value), true
	case json.Number:
		f, err := value.Float64()
		return f, err == nil
	}
	return 0, false
}

func toFloat(v any) float64 {
	f, _ := toFloatOK(v)
	return f
}

// ---------- 辅助 ----------

// seedIDsFor 返回该语句要灌的 seed（为空表示全部）。
func seedIDsFor(c *corpus, spec corpusStatement) []string {
	if len(spec.Seeds) > 0 {
		return spec.Seeds
	}
	ids := make([]string, 0, len(c.Seeds))
	for _, seed := range c.Seeds {
		ids = append(ids, seed.ID)
	}
	return ids
}

// seedByID 按 id 找 seed。
func seedByID(c *corpus, id string) corpusSeed {
	for _, seed := range c.Seeds {
		if seed.ID == id {
			return seed
		}
	}
	return corpusSeed{ID: id, SQL: "SELECT 1 WHERE 0"}
}

// setupStatements 取 verify 的前置语句。
func setupStatements(verify *corpusStatement) []string {
	if verify == nil {
		return nil
	}
	return verify.Setup
}

// 保留 strconv 引用（调试时格式化参数用）。
var _ = strconv.Itoa

// ---------- 编译层 ----------

// TestSQLCorpus_CompilesForDialect 编译层：同一批语句在各方言下渲染，
// 验证参数占位符按方言风格转换、方言专属语法片段齐全。
//
// 与 Python 侧的编译层对齐（test/sql_corpus/test_sql_corpus.py）：
// 语料里的 expect_contains 是**方言语法**片段（语言无关）；
// 唯一的参数风格片段 '%s' 按各语言自己的方言风格映射。
func TestSQLCorpus_CompilesForDialect(t *testing.T) {
	c := loadCorpus(t)
	dialects := []struct {
		name string
		d    gbatis.Dialect
	}{
		{"sqlite", gbatis.SQLiteDialect{}},
		{"mysql", gbatis.MySQLDialect{}},
		{"postgresql", gbatis.PostgresDialect{}},
	}
	for _, spec := range c.Statements {
		t.Run(spec.ID, func(t *testing.T) {
			sqlText, _, err := buildStatement(nil, spec)
			if err != nil {
				t.Fatalf("%s：构造语句失败: %v", spec.label(), err)
			}
			for _, item := range dialects {
				rendered := rewritePlaceholders(sqlText, item.d)
				if strings.TrimSpace(rendered) == "" {
					t.Fatalf("%s：%s 方言渲染结果为空", spec.label(), item.name)
				}
				// 方言原生风格不是 '?' 时，渲染后不应再有裸 '?'
				// （PostgreSQL → $1 / Oracle → :1 / SQL Server → @p1）
				if item.d.Placeholder(1) != "?" && strings.Contains(rendered, "?") {
					t.Fatalf("%s：%s 方言未替换占位符：%s", spec.label(), item.name, rendered)
				}
			}
			// 方言语法片段校验（用该语句自己的方言）
			own := dialectFor(spec.Dialect)
			rendered := sqlText
			if own != nil {
				rendered = rewritePlaceholders(sqlText, own)
			}
			for _, fragment := range spec.ExpectContains {
				want := fragment
				if want == "%s" && own != nil {
					// 语料里的 '%s' 表示「该方言的原生占位符」
					want = own.Placeholder(1)
				}
				if !strings.Contains(rendered, want) {
					t.Fatalf("%s：渲染结果缺少片段 %q，实际=%s", spec.label(), want, rendered)
				}
			}
		})
	}
}

// dialectFor 按语料方言名取方言；Go 侧暂无 Oracle / SQL Server 方言，返回 nil。
func dialectFor(name string) gbatis.Dialect {
	switch name {
	case "mysql":
		return gbatis.MySQLDialect{}
	case "postgresql":
		return gbatis.PostgresDialect{}
	case "sqlite", "portable":
		return gbatis.SQLiteDialect{}
	}
	return nil
}

// rewritePlaceholders 把 ? 换成方言的原生占位符（编号从 1 开始）。
func rewritePlaceholders(sqlText string, d gbatis.Dialect) string {
	if d == nil {
		return sqlText
	}
	var out strings.Builder
	index := 1
	for i := 0; i < len(sqlText); i++ {
		if sqlText[i] == '?' {
			out.WriteString(d.Placeholder(index))
			index++
			continue
		}
		out.WriteByte(sqlText[i])
	}
	return out.String()
}
