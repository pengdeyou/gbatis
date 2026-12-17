package query

import (
	"strings"
	"testing"

	"gitee.com/gbatis/gbatis/v2/dialect"
)

func TestOptimizeCountSQL_Simple(t *testing.T) {
	d := dialect.MySQLDialect{}
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			"无条件",
			`SELECT * FROM "users"`,
			"SELECT COUNT(*) FROM `users`",
		},
		{
			"带 WHERE",
			`SELECT * FROM "users" WHERE "status" = ?`,
			"SELECT COUNT(*) FROM `users` WHERE \"status\" = ?",
		},
		{
			"剥离 ORDER BY",
			`SELECT * FROM "users" WHERE "status" = ? ORDER BY "created_at" DESC`,
			"SELECT COUNT(*) FROM `users` WHERE \"status\" = ?",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := OptimizeCountSQL(d, c.in)
			if got != c.want {
				t.Errorf("期望 %q，实际 %q", c.want, got)
			}
		})
	}
}

func TestOptimizeCountSQL_Complex(t *testing.T) {
	d := dialect.MySQLDialect{}
	cases := []struct {
		name string
		in   string
	}{
		{"带 JOIN", `SELECT * FROM "users" u LEFT JOIN "orders" o ON o.user_id = u.id`},
		{"带 GROUP BY", `SELECT "city", COUNT(*) FROM "users" GROUP BY "city"`},
		{"带 DISTINCT", `SELECT DISTINCT "city" FROM "users"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := OptimizeCountSQL(d, c.in)
			// 复杂查询保留子查询形式
			if !strings.HasPrefix(got, "SELECT COUNT(*) FROM (SELECT") {
				t.Errorf("复杂查询应保留子查询形式，实际 %q", got)
			}
		})
	}
}

func TestOptimizeCountSQL_KeepsLimit(t *testing.T) {
	d := dialect.MySQLDialect{}
	// 带 LIMIT 的子查询不应剥离 ORDER BY（剥离会改变语义）
	in := `SELECT * FROM (SELECT * FROM "users" ORDER BY "id" LIMIT 10) AS t`
	got := OptimizeCountSQL(d, in)
	if got != "SELECT COUNT(*) FROM ("+in+") AS gbatis_count" {
		t.Errorf("带 LIMIT 的查询处理异常: %q", got)
	}
}
