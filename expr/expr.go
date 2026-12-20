// Package expr 提供类型安全的条件表达式体系。
//
// 表达式可自由组合，渲染时按方言生成对应语法：
//
//	gbatis.And(gbatis.Eq("status", 1), gbatis.Gt("age", 18))
package expr

import (
	"fmt"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
)

// Expr 是可渲染为 SQL 片段的条件表达式。
//
// 设计目标贴近 pbatis / jBatis / hbatis：既能拼装类型安全的列条件，
// 也能直接传入原生 SQL 片段。
type Expr interface {
	// Build 渲染 SQL 片段与参数。
	//
	// offset 表示此前已使用的参数个数，方言据此生成编号占位符（如 PostgreSQL 的 $n），
	// 返回的参数是本次表达式新增的部分。
	Build(d dialect.Dialect, offset int) (string, []any)
}

// Column 表示一个列引用，可选带表名。
type Column struct {
	Table string
	Name  string
}

// NewColumn 构造列引用。
func NewColumn(name string) Column { return Column{Name: name} }

// Qualified 返回带表别名的列引用。
func (c Column) Qualified(table string) Column { return Column{Table: table, Name: c.Name} }

// String 返回列名字符串。
func (c Column) String() string { return c.Name }

// exprOp 是二元比较表达式。
type exprOp struct {
	column  string
	op      string
	value   any
	negated bool
}

// Build 渲染比较表达式。
func (e *exprOp) Build(d dialect.Dialect, offset int) (string, []any) {
	var b strings.Builder
	if e.negated {
		b.WriteString("NOT (")
	}
	b.WriteString(dialect.QuoteColumn(d, e.column))
	b.WriteByte(' ')
	b.WriteString(e.op)
	b.WriteByte(' ')
	b.WriteString(d.Placeholder(offset + 1))
	if e.negated {
		b.WriteByte(')')
	}
	return b.String(), []any{e.value}
}

// Eq 等值。
func Eq(column string, value any) Expr { return &exprOp{column: column, op: "=", value: value} }

// Neq 不等。
func Neq(column string, value any) Expr { return &exprOp{column: column, op: "<>", value: value} }

// Gt 大于。
func Gt(column string, value any) Expr { return &exprOp{column: column, op: ">", value: value} }

// Ge 大于等于。
func Ge(column string, value any) Expr { return &exprOp{column: column, op: ">=", value: value} }

// Lt 小于。
func Lt(column string, value any) Expr { return &exprOp{column: column, op: "<", value: value} }

// Le 小于等于。
func Le(column string, value any) Expr { return &exprOp{column: column, op: "<=", value: value} }

// exprIn 是 IN / NOT IN 表达式。
type exprIn struct {
	column string
	not    bool
	values []any
}

// Build 渲染 IN 表达式。
func (e *exprIn) Build(d dialect.Dialect, offset int) (string, []any) {
	if len(e.values) == 0 {
		return "1 = 0", nil
	}
	ph := make([]string, len(e.values))
	for i := range e.values {
		ph[i] = d.Placeholder(offset + i + 1)
	}
	op := "IN"
	if e.not {
		op = "NOT IN"
	}
	var b strings.Builder
	b.WriteString(dialect.QuoteColumn(d, e.column))
	b.WriteByte(' ')
	b.WriteString(op)
	b.WriteString(" (")
	for i, p := range ph {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(p)
	}
	b.WriteByte(')')
	sql := b.String()
	return sql, e.values
}

// In 构造 IN 条件。
func In(column string, values ...any) Expr { return &exprIn{column: column, values: values} }

// NotIn 构造 NOT IN 条件。
func NotIn(column string, values ...any) Expr {
	return &exprIn{column: column, not: true, values: values}
}

// exprBetween 是 BETWEEN 表达式。
type exprBetween struct {
	column string
	lo, hi any
	not    bool
}

// Build 渲染 BETWEEN 表达式。
func (e *exprBetween) Build(d dialect.Dialect, offset int) (string, []any) {
	var b strings.Builder
	b.WriteString(dialect.QuoteColumn(d, e.column))
	b.WriteString(" BETWEEN ")
	b.WriteString(d.Placeholder(offset + 1))
	b.WriteString(" AND ")
	b.WriteString(d.Placeholder(offset + 2))
	sql := b.String()
	if e.not {
		sql = "NOT (" + sql + ")"
	}
	return sql, []any{e.lo, e.hi}
}

// Between 构造区间条件。
func Between(column string, lo, hi any) Expr { return &exprBetween{column: column, lo: lo, hi: hi} }

// exprNull 是 IS NULL / IS NOT NULL 表达式。
type exprNull struct {
	column string
	not    bool
}

// Build 渲染空值判断。
func (e *exprNull) Build(d dialect.Dialect, _ int) (string, []any) {
	var b strings.Builder
	b.WriteString(dialect.QuoteColumn(d, e.column))
	if e.not {
		b.WriteString(" IS NOT NULL")
	} else {
		b.WriteString(" IS NULL")
	}
	sql := b.String()
	return sql, nil
}

// IsNull 构造 IS NULL 条件。
func IsNull(column string) Expr { return &exprNull{column: column} }

// NotNull 构造 IS NOT NULL 条件。
func NotNull(column string) Expr { return &exprNull{column: column, not: true} }

// exprLike 是 LIKE 条件。
type exprLike struct {
	column string
	value  string
	not    bool
}

// Build 渲染 LIKE 条件。
func (e *exprLike) Build(d dialect.Dialect, offset int) (string, []any) {
	op := "LIKE"
	if e.not {
		op = "NOT LIKE"
	}
	var b strings.Builder
	b.WriteString(dialect.QuoteColumn(d, e.column))
	b.WriteByte(' ')
	b.WriteString(op)
	b.WriteByte(' ')
	b.WriteString(d.Placeholder(offset + 1))
	return b.String(), []any{e.value}
}

// Like 构造模糊匹配条件。
func Like(column string, pattern string) Expr { return &exprLike{column: column, value: pattern} }

// NotLike 构造反向模糊匹配条件。
func NotLike(column string, pattern string) Expr {
	return &exprLike{column: column, value: pattern, not: true}
}

// rawExpr 是原生 SQL 片段。
type rawExpr struct {
	sql  string
	args []any
}

// Build 原样返回。
func (r *rawExpr) Build(dialect.Dialect, int) (string, []any) { return r.sql, r.args }

// Raw 构造原生 SQL 条件片段。
func Raw(sql string, args ...any) Expr { return &rawExpr{sql: sql, args: args} }

// exprInSubquery 是「列 IN (子查询)」表达式。
type exprInSubquery struct {
	column   string
	subquery string
	args     []any
	not      bool
}

// Build 渲染 IN (子查询)。
func (e *exprInSubquery) Build(d dialect.Dialect, _ int) (string, []any) {
	op := "IN"
	if e.not {
		op = "NOT IN"
	}
	sql := dialect.QuoteColumn(d, e.column) + " " + op + " (" + e.subquery + ")"
	return sql, e.args
}

// InSubquery 构造「列 IN (子查询)」条件。
//
// subquery 是子查询的 SQL 文本（占位符按出现顺序绑定），
// args 是子查询的参数（按出现顺序）。
func InSubquery(column, subquery string, args ...any) Expr {
	return &exprInSubquery{column: column, subquery: subquery, args: args}
}

// NotInSubquery 构造「列 NOT IN (子查询)」条件。
func NotInSubquery(column, subquery string, args ...any) Expr {
	return &exprInSubquery{column: column, subquery: subquery, args: args, not: true}
}

// exprGroup 是 AND / OR 组合表达式。
type exprGroup struct {
	op    string // "AND" / "OR"
	exprs []Expr
}

// Build 渲染组合表达式，空组直接忽略。
func (g *exprGroup) Build(d dialect.Dialect, offset int) (string, []any) {
	var parts []string
	var args []any
	cur := offset
	for _, e := range g.exprs {
		if e == nil {
			continue
		}
		s, a := e.Build(d, cur)
		if s == "" {
			continue
		}
		cur += len(a)
		parts = append(parts, s)
		args = append(args, a...)
	}
	if len(parts) == 0 {
		return "", nil
	}
	if len(parts) == 1 {
		return parts[0], args
	}
	return "(" + strings.Join(parts, " "+g.op+" ") + ")", args
}

// And 组合多个条件为 AND。
func And(exprs ...Expr) Expr { return &exprGroup{op: "AND", exprs: exprs} }

// Or 组合多个条件为 OR。
func Or(exprs ...Expr) Expr { return &exprGroup{op: "OR", exprs: exprs} }

// LeafCount 数表达式里的**叶子谓词数**。
//
// 组（AND / OR）算它里面的叶子 ✓，NOT 算它包着的那个 ✓，其余算 1 ✓。
//
// 为什么用叶子数而不是顶层条数：各语言的**嵌套方式不同** ✓
// （有的把 AND 组摊平 ✓ 有的嵌套 ✓），顶层条数天然对不上 ✓；
// 叶子数则与嵌套方式无关 ✓ 各语言一定相同 ✓ —— 跨语言语料就靠它对齐 ✓。
func LeafCount(e Expr) int {
	switch v := e.(type) {
	case *exprGroup:
		n := 0
		for _, item := range v.exprs {
			n += LeafCount(item)
		}
		return n
	case *exprNot:
		return LeafCount(v.e)
	}
	return 1
}

// exprNot 是一元 NOT。
type exprNot struct{ e Expr }

// Build 渲染 NOT 表达式。
func (n *exprNot) Build(d dialect.Dialect, offset int) (string, []any) {
	s, a := n.e.Build(d, offset)
	if s == "" {
		return "", nil
	}
	return "NOT (" + s + ")", a
}

// Not 对条件取反。
func Not(e Expr) Expr { return &exprNot{e: e} }

// exprExists 是 EXISTS 子查询。
type exprExists struct {
	sql  string
	args []any
	not  bool
}

// Build 渲染 EXISTS。
func (e *exprExists) Build(dialect.Dialect, int) (string, []any) {
	op := "EXISTS"
	if e.not {
		op = "NOT EXISTS"
	}
	return fmt.Sprintf("%s (%s)", op, e.sql), e.args
}

// Exists 构造 EXISTS 子查询条件。
func Exists(sql string, args ...any) Expr { return &exprExists{sql: sql, args: args} }

// NotExists 构造 NOT EXISTS 子查询条件。
func NotExists(sql string, args ...any) Expr { return &exprExists{sql: sql, args: args, not: true} }
