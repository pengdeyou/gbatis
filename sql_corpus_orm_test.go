package gbatis_test

// 跨语言 SQL 语料 · ORM 对照层（Go 侧）。
//
// 语料定义「这条 SQL 应该得到什么结果」；这里用 **ORM / 表达式 API** 表达同一条查询，
// 断言结果与语料里的期望完全一致（复用同一份 expect，不重复写期望值）。
//
// 与 Python 侧的 ORM 对照层对齐（pbatis/test/sql_corpus/test_sql_corpus_orm.py）。
//
// Go 的 ORM 以实体为中心：聚合列（COUNT(*) AS cnt）、GROUP BY + HAVING、
// IN 子查询这类形态无法用实体映射表达，故不在本层覆盖（见 README 的差异说明）。

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"gitee.com/gbatis/gbatis/v2"
	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/query"
)

// ---------- 语料实体（与语料 schema 一一对应） ----------

type CorpusUser struct {
	ID        int64   `gbatis:"column:id;primaryKey;autoIncrement"`
	Name      string  `gbatis:"column:name"`
	Email     string  `gbatis:"column:email"`
	Age       int     `gbatis:"column:age"`
	DeptID    int64   `gbatis:"column:dept_id"`
	Balance   float64 `gbatis:"column:balance"`
	IsActive  int     `gbatis:"column:is_active"`
	CreatedAt string  `gbatis:"column:created_at"`
}

func (CorpusUser) TableName() string { return "t_user" }

type CorpusDept struct {
	ID     int64  `gbatis:"column:id;primaryKey"`
	Name   string `gbatis:"column:name"`
	Region string `gbatis:"column:region"`
}

func (CorpusDept) TableName() string { return "t_dept" }

type CorpusOrder struct {
	ID     int64   `gbatis:"column:id;primaryKey"`
	UserID int64   `gbatis:"column:user_id"`
	Amount float64 `gbatis:"column:amount"`
	Status string  `gbatis:"column:status"`
	Remark string  `gbatis:"column:remark"`
}

func (CorpusOrder) TableName() string { return "t_order" }

// ---------- 测试 ----------

func TestSQLCorpusOrm_ExecutesLikePython(t *testing.T) {
	c := loadCorpus(t)
	ctx := context.Background()
	dsn := filepath.Join(t.TempDir(), "corpus-orm.db")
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
	for _, seed := range c.Seeds {
		if _, err := db.ExecContext(ctx, seed.SQL); err != nil {
			t.Fatalf("灌种子数据失败: %v", err)
		}
	}

	t.Run("projection_and_order", func(t *testing.T) {
		users, err := query.NewQuery[CorpusUser]().Select("id", "name").OrderBy("id").Find(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		rows := make([][]any, 0, len(users))
		for _, u := range users {
			rows = append(rows, []any{u.ID, u.Name})
		}
		assertCorpusRows(t, c, "select_projection", rows)
	})

	t.Run("where_comparison", func(t *testing.T) {
		users, err := query.NewQuery[CorpusUser]().Where(expr.Gt("age", 35)).OrderBy("id").Find(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		assertCorpusRows(t, c, "select_where_gt", idRows(users))

		users, err = query.NewQuery[CorpusUser]().Where(expr.Between("age", 25, 35)).OrderBy("id").Find(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		assertCorpusRows(t, c, "select_where_between", idRows(users))
	})

	t.Run("where_in_and_null", func(t *testing.T) {
		users, err := query.NewQuery[CorpusUser]().Where(expr.In("id", 1, 3, 5)).OrderBy("id").Find(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		assertCorpusRows(t, c, "select_where_in_literal", idRows(users))

		users, err = query.NewQuery[CorpusUser]().Where(expr.IsNull("email")).OrderBy("id").Find(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		assertCorpusRows(t, c, "select_where_is_null", idRows(users))
	})

	t.Run("boolean_composition", func(t *testing.T) {
		// dept_id = 1 OR (dept_id = 2 AND age > 30)
		condition := expr.Or(
			expr.Eq("dept_id", 1),
			expr.And(expr.Eq("dept_id", 2), expr.Gt("age", 30)),
		)
		users, err := query.NewQuery[CorpusUser]().Where(condition).OrderBy("id").Find(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		assertCorpusRows(t, c, "select_where_precedence", idRows(users))
	})

	t.Run("distinct_and_paging", func(t *testing.T) {
		users, err := query.NewQuery[CorpusUser]().Select("dept_id").Distinct().OrderBy("dept_id").Find(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		rows := make([][]any, 0, len(users))
		for _, u := range users {
			rows = append(rows, []any{u.DeptID})
		}
		assertCorpusRows(t, c, "select_distinct", rows)

		users, err = query.NewQuery[CorpusUser]().Select("id").OrderBy("id").Limit(2).Offset(2).Find(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		assertCorpusRows(t, c, "select_limit_offset", idRows(users))
	})

	t.Run("inner_join", func(t *testing.T) {
		// JOIN 用查询构造器拼装（ON 条件是 SQL 文本）
		sqlText, params := query.NewQuery[CorpusUser]().
			Alias("u").
			Select("u.id", "u.name", "o.id").
			InnerJoin("t_order o", "o.user_id = u.id").
			// expr 的列名会被整体加引号，限定列名用 Raw 表达
			Where(expr.Raw(`"u"."id" = ?`, 1)).
			OrderBy("o.id").
			BuildSQL(gbatis.SQLiteDialect{})
		rows := queryRawRows(t, ctx, e.DB(), sqlText, params)
		assertCorpusRows(t, c, "join_inner", rows)
	})

	t.Run("left_join_group_by", func(t *testing.T) {
		// 聚合列用 FindRows 取原始行（不映射实体）
		rows, err := query.NewQuery[CorpusUser]().
			Alias("u").
			Select("u.id", "COUNT(o.id) AS cnt").
			LeftJoin("t_order o", "o.user_id = u.id").
			GroupBy("u.id").
			OrderBy("u.id").
			FindRows(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		assertCorpusRows(t, c, "join_left", rowValues(rows))
	})

	t.Run("group_by_having", func(t *testing.T) {
		rows, err := query.NewQuery[CorpusUser]().
			Select("dept_id", "COUNT(*) AS cnt").
			GroupBy("dept_id").
			Having(expr.Raw("COUNT(*) > ?", 1)).
			OrderBy("dept_id").
			FindRows(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		assertCorpusRows(t, c, "agg_having", rowValues(rows))
	})

	t.Run("in_subquery", func(t *testing.T) {
		rows, err := query.NewQuery[CorpusUser]().
			Alias("u").
			Select("u.id").
			Where(expr.InSubquery("u.dept_id",
				`SELECT "id" FROM "t_dept" WHERE "region" = ?`, "华南")).
			OrderBy("u.id").
			FindRows(ctx, e)
		if err != nil {
			t.Fatalf("查询失败: %v", err)
		}
		assertCorpusRows(t, c, "subquery_in", rowValues(rows))
	})

	t.Run("aggregate_count", func(t *testing.T) {
		count, err := query.NewQuery[CorpusUser]().Count(ctx, e)
		if err != nil {
			t.Fatalf("计数失败: %v", err)
		}
		if int(count) != int(corpusExpectValue(t, "agg_count_star")) {
			t.Fatalf("agg_count_star：期望 %v 实际 %d", corpusExpectValue(t, "agg_count_star"), count)
		}
	})

	t.Run("update_where", func(t *testing.T) {
		affected, err := gbatis.UpdateWhere(ctx, e, gbatis.SQLiteDialect{}, "t_user",
			map[string]any{"age": 99}, expr.Eq("id", 1))
		if err != nil {
			t.Fatalf("更新失败: %v", err)
		}
		if int(affected) != corpusExpectRowCount(t, "dml_update_where") {
			t.Fatalf("dml_update_where：受影响行数期望 %d 实际 %d",
				corpusExpectRowCount(t, "dml_update_where"), affected)
		}
	})

	t.Run("delete_where", func(t *testing.T) {
		affected, err := gbatis.DeleteWhere(ctx, e, gbatis.SQLiteDialect{}, "t_order",
			expr.Eq("status", "CANCEL"))
		if err != nil {
			t.Fatalf("删除失败: %v", err)
		}
		if int(affected) != corpusExpectRowCount(t, "dml_delete_where") {
			t.Fatalf("dml_delete_where：受影响行数期望 %d 实际 %d",
				corpusExpectRowCount(t, "dml_delete_where"), affected)
		}
	})
}

// rowValues 取原始行的按位置值。
func rowValues(rows []query.Row) [][]any {
	out := make([][]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.Values())
	}
	return out
}

// idRows 取主键列（每行一列）。
func idRows(users []CorpusUser) [][]any {
	rows := make([][]any, 0, len(users))
	for _, u := range users {
		rows = append(rows, []any{u.ID})
	}
	return rows
}

// queryRawRows 执行原始 SQL 并按位置取列。
func queryRawRows(t *testing.T, ctx context.Context, db *sql.DB, sqlText string, params []any) [][]any {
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
	return out
}

// assertCorpusRows 断言结果与语料期望一致。
func assertCorpusRows(t *testing.T, c *corpus, id string, actual [][]any) {
	t.Helper()
	expected := corpusExpectRows(c, id)
	if len(expected) != len(actual) {
		t.Fatalf("%s：行数不符，期望 %d 实际 %d", id, len(expected), len(actual))
	}
	for i, row := range expected {
		if len(row) != len(actual[i]) {
			t.Fatalf("%s：第 %d 行列数不符，期望 %d 实际 %d", id, i, len(row), len(actual[i]))
		}
		for c2, want := range row {
			if !corpusValueEquals(actual[i][c2], want) {
				t.Fatalf("%s：第 %d 行第 %d 列不符，期望 %v 实际 %v", id, i, c2, want, actual[i][c2])
			}
		}
	}
}

// corpusValueEquals 数值相等（浮点带容差），否则按字符串比较。
func corpusValueEquals(actual, expected any) bool {
	if actual == nil || expected == nil {
		return actual == nil && expected == nil
	}
	af, aok := corpusToFloat(actual)
	ef, eok := corpusToFloat(expected)
	if aok && eok {
		diff := af - ef
		if diff < 0 {
			diff = -diff
		}
		limit := 1e-9
		if ef < 0 {
			limit = -ef * 1e-9
		} else {
			limit = ef * 1e-9
		}
		if limit < 1e-9 {
			limit = 1e-9
		}
		return diff <= limit
	}
	return fmt.Sprint(actual) == fmt.Sprint(expected)
}

// ---------- 语料期望值辅助 ----------

// corpusExpectRows 取语料里的期望行。
func corpusExpectRows(c *corpus, id string) [][]any {
	for _, spec := range c.Statements {
		if spec.ID != id {
			continue
		}
		rows := [][]any{}
		list, _ := spec.Expect["rows"].([]any)
		for _, row := range list {
			values := []any{}
			for _, value := range row.([]any) {
				values = append(values, value)
			}
			rows = append(rows, values)
		}
		return rows
	}
	return nil
}

// corpusExpectValue 取语料里的期望标量。
func corpusExpectValue(t *testing.T, id string) float64 {
	t.Helper()
	c := loadCorpus(t)
	for _, spec := range c.Statements {
		if spec.ID != id {
			continue
		}
		f, ok := corpusToFloat(spec.Expect["value"])
		if !ok {
			t.Fatalf("%s：期望标量不是数值", id)
		}
		return f
	}
	t.Fatalf("找不到语料语句：%s", id)
	return 0
}

// corpusExpectRowCount 取语料里的期望受影响行数。
func corpusExpectRowCount(t *testing.T, id string) int {
	t.Helper()
	c := loadCorpus(t)
	for _, spec := range c.Statements {
		if spec.ID != id {
			continue
		}
		f, ok := corpusToFloat(spec.Expect["rowcount"])
		if !ok {
			t.Fatalf("%s：期望行数不是数值", id)
		}
		return int(f)
	}
	t.Fatalf("找不到语料语句：%s", id)
	return 0
}

// corpusToFloat 尝试转成数值。
func corpusToFloat(v any) (float64, bool) {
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
	}
	return 0, false
}

// 保留 engine / dialect 引用（构建器示例用）。
var (
	_ = engine.Open
	_ = dialect.SQLiteDialect{}
)
