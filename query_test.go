package gbatis

import (
	"strings"
	"testing"
)

func TestQuery_BuildSQL_Select(t *testing.T) {
	q := NewQuery[User]().WithDialect(MySQLDialect{})
	sql, args := q.BuildSQL(MySQLDialect{})
	if !strings.HasPrefix(sql, "SELECT * FROM `users`") {
		t.Errorf("基础 SELECT SQL 错误: %s", sql)
	}
	if len(args) != 0 {
		t.Errorf("基础查询不应有参数: %v", args)
	}
}

func TestQuery_BuildSQL_Where(t *testing.T) {
	q := NewQuery[User]().WithDialect(MySQLDialect{}).
		Where(Eq("status", 1)).
		Where(Gt("age", 18))
	sql, args := q.BuildSQL(MySQLDialect{})
	if !strings.Contains(sql, "WHERE (`status` = ? AND `age` > ?)") {
		t.Errorf("WHERE 渲染错误: %s", sql)
	}
	if len(args) != 2 || args[0] != 1 || args[1] != 18 {
		t.Errorf("参数错误: %v", args)
	}
}

func TestQuery_BuildSQL_OrderLimit(t *testing.T) {
	q := NewQuery[User]().WithDialect(MySQLDialect{}).
		OrderBy("created_at", Desc).
		Limit(10).
		Offset(20)
	sql, _ := q.BuildSQL(MySQLDialect{})
	if !strings.Contains(sql, "ORDER BY `created_at` DESC") {
		t.Errorf("排序渲染错误: %s", sql)
	}
	if !strings.Contains(sql, "LIMIT 10 OFFSET 20") {
		t.Errorf("分页渲染错误: %s", sql)
	}
}

func TestQuery_BuildSQL_Page(t *testing.T) {
	q := NewQuery[User]().WithDialect(MySQLDialect{}).Page(3, 20)
	sql, _ := q.BuildSQL(MySQLDialect{})
	if !strings.Contains(sql, "LIMIT 20 OFFSET 40") {
		t.Errorf("Page 渲染错误（第3页每页20条应 offset 40）: %s", sql)
	}
}

func TestQuery_BuildSQL_Postgres(t *testing.T) {
	d := PostgresDialect{}
	q := NewQuery[User]().WithDialect(d).Where(Eq("status", 1)).Limit(5)
	sql, args := q.BuildSQL(d)
	if !strings.Contains(sql, `"status" = $1`) {
		t.Errorf("PostgreSQL 占位符错误: %s", sql)
	}
	if !strings.Contains(sql, "LIMIT 5") {
		t.Errorf("PostgreSQL LIMIT 错误: %s", sql)
	}
	if len(args) != 1 {
		t.Errorf("参数错误: %v", args)
	}
}

func TestQuery_BuildSQL_GroupHaving(t *testing.T) {
	q := NewQuery[User]().WithDialect(MySQLDialect{}).
		Select("status", "COUNT(*)").
		GroupBy("status").
		Having(Gt("COUNT(*)", 5))
	sql, args := q.BuildSQL(MySQLDialect{})
	if !strings.Contains(sql, "GROUP BY `status`") {
		t.Errorf("GROUP BY 渲染错误: %s", sql)
	}
	if !strings.Contains(sql, "HAVING") {
		t.Errorf("HAVING 渲染错误: %s", sql)
	}
	if len(args) != 1 {
		t.Errorf("HAVING 参数错误: %v", args)
	}
}

func TestQuery_BuildSQL_Join(t *testing.T) {
	q := NewQuery[User]().WithDialect(MySQLDialect{}).
		Alias("u").
		LeftJoin("`orders` o", "o.user_id = u.id")
	sql, _ := q.BuildSQL(MySQLDialect{})
	if !strings.Contains(sql, "FROM `users` `u`") {
		t.Errorf("别名渲染错误: %s", sql)
	}
	if !strings.Contains(sql, "LEFT JOIN `orders` o ON o.user_id = u.id") {
		t.Errorf("JOIN 渲染错误: %s", sql)
	}
}

func TestExpr_In(t *testing.T) {
	e := In("status", 1, 2, 3)
	sql, args := e.Build(MySQLDialect{}, 0)
	if sql != "`status` IN (?, ?, ?)" {
		t.Errorf("IN 渲染错误: %s", sql)
	}
	if len(args) != 3 {
		t.Errorf("IN 参数错误: %v", args)
	}
}

func TestExpr_EmptyIn(t *testing.T) {
	e := In("status")
	sql, args := e.Build(MySQLDialect{}, 0)
	if sql != "1 = 0" || len(args) != 0 {
		t.Errorf("空 IN 应渲染为恒假条件: %s %v", sql, args)
	}
}

func TestExpr_AndOr(t *testing.T) {
	e := And(Eq("a", 1), Or(Eq("b", 2), Eq("c", 3)))
	sql, args := e.Build(MySQLDialect{}, 0)
	if sql != "(`a` = ? AND (`b` = ? OR `c` = ?))" {
		t.Errorf("AND/OR 嵌套渲染错误: %s", sql)
	}
	if len(args) != 3 {
		t.Errorf("嵌套参数错误: %v", args)
	}
}

func TestExpr_Not(t *testing.T) {
	e := Not(Eq("a", 1))
	sql, _ := e.Build(MySQLDialect{}, 0)
	if sql != "NOT (`a` = ?)" {
		t.Errorf("NOT 渲染错误: %s", sql)
	}
}

func TestExpr_BetweenLikeNull(t *testing.T) {
	cases := []struct {
		expr Expr
		want string
	}{
		{Between("age", 18, 60), "`age` BETWEEN ? AND ?"},
		{Like("name", "%a%"), "`name` LIKE ?"},
		{NotLike("name", "%a%"), "`name` NOT LIKE ?"},
		{IsNull("email"), "`email` IS NULL"},
		{NotNull("email"), "`email` IS NOT NULL"},
	}
	for _, c := range cases {
		sql, _ := c.expr.Build(MySQLDialect{}, 0)
		if sql != c.want {
			t.Errorf("表达式渲染错误: 期望 %s, 得到 %s", c.want, sql)
		}
	}
}

func TestExpr_Raw(t *testing.T) {
	e := Raw("age + ? > ?", 1, 2)
	sql, args := e.Build(MySQLDialect{}, 0)
	if sql != "age + ? > ?" || len(args) != 2 {
		t.Errorf("Raw 渲染错误: %s %v", sql, args)
	}
}

func TestQuery_WhereOr(t *testing.T) {
	q := NewQuery[User]().WithDialect(MySQLDialect{}).
		Where(Eq("a", 1)).
		WhereOr(Eq("b", 2), Eq("c", 3))
	sql, args := q.BuildSQL(MySQLDialect{})
	// AND 组与 OR 组之间必须是 OR 关系，不能被 AND 吞掉
	want := "SELECT * FROM `users` WHERE (`a` = ? OR (`b` = ? OR `c` = ?))"
	if sql != want {
		t.Errorf("WhereOr 优先级错误:\n期望 %s\n得到 %s", want, sql)
	}
	if len(args) != 3 {
		t.Errorf("WhereOr 参数错误: %v", args)
	}
}

func TestQuery_WhereOnlyOr(t *testing.T) {
	q := NewQuery[User]().WithDialect(MySQLDialect{}).
		WhereOr(Eq("b", 2), Eq("c", 3))
	sql, _ := q.BuildSQL(MySQLDialect{})
	want := "SELECT * FROM `users` WHERE (`b` = ? OR `c` = ?)"
	if sql != want {
		t.Errorf("纯 OR 渲染错误:\n期望 %s\n得到 %s", want, sql)
	}
}

func TestQuery_WhereMultipleAnd(t *testing.T) {
	q := NewQuery[User]().WithDialect(MySQLDialect{}).
		Where(Eq("a", 1)).
		Where(Eq("b", 2))
	sql, _ := q.BuildSQL(MySQLDialect{})
	want := "SELECT * FROM `users` WHERE (`a` = ? AND `b` = ?)"
	if sql != want {
		t.Errorf("多 AND 渲染错误:\n期望 %s\n得到 %s", want, sql)
	}
}
