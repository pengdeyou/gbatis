// Package interceptor 提供 SQL 拦截器链，对齐 MyBatis-Plus 的 InnerInterceptor 体系。
//
// 拦截器在 SQL 执行前统一改写 SQL 与参数，按注册顺序链式生效
// （前一个的输出是后一个的输入）。
//
// 内置拦截器：
//   - Tenant：多租户，自动追加租户条件
//   - BlockAttack：全表更新 / 删除防护
//   - DynamicTable：动态表名（分库分表）
package interceptor

import (
	"context"
	"fmt"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
)

// Kind 是 SQL 类型。
type Kind int

const (
	// KindQuery 查询语句（SELECT）。
	KindQuery Kind = iota
	// KindExec 写入语句（INSERT / UPDATE / DELETE）。
	KindExec
)

// String 返回类型名。
func (k Kind) String() string {
	if k == KindQuery {
		return "query"
	}
	return "exec"
}

// Context 是拦截器可见的执行上下文。
type Context struct {
	// SQL 待执行的 SQL。
	SQL string
	// Args SQL 参数。
	Args []any
	// Kind 语句类型。
	Kind Kind
	// Table 涉及的物理表名（解析自 SQL，多表时取第一张）。
	Table string
	// EntityType 实体类型名（无类型信息时为空）。
	EntityType string
	// Dialect 当前方言（供分页等拦截器渲染子句）。
	Dialect dialect.Dialect
	// OriginalSQL 拦截链执行前的原始 SQL（未被任何拦截器改写）。
	//
	// 全表操作防护必须依据它判断：多租户拦截器会给 UPDATE 追加 WHERE 条件，
	// 若按改写后的 SQL 判断，会把真正的全表更新误判为「带条件」而放行。
	OriginalSQL string
}

// Interceptor 是 SQL 拦截器。
type Interceptor interface {
	// Intercept 改写 SQL 与参数，返回新的 SQL 与参数。
	Intercept(ctx context.Context, c *Context) error
}

// FuncInterceptor 把函数适配为 Interceptor。
type FuncInterceptor struct {
	// Fn 是拦截函数。
	Fn func(ctx context.Context, c *Context) error
}

// Intercept 调用 Fn。
func (f *FuncInterceptor) Intercept(ctx context.Context, c *Context) error {
	if f.Fn == nil {
		return nil
	}
	return f.Fn(ctx, c)
}

// Chain 是按顺序执行的拦截器链。
type Chain struct {
	items []Interceptor
}

// NewChain 创建拦截器链。
func NewChain(items ...Interceptor) *Chain { return &Chain{items: items} }

// Add 追加拦截器。
func (c *Chain) Add(items ...Interceptor) *Chain {
	c.items = append(c.items, items...)
	return c
}

// Len 返回拦截器数量。
func (c *Chain) Len() int { return len(c.items) }

// Intercept 依次执行拦截器。
func (c *Chain) Intercept(ctx context.Context, c2 *Context) error {
	if c2.OriginalSQL == "" {
		c2.OriginalSQL = c2.SQL
	}
	for _, it := range c.items {
		if it == nil {
			continue
		}
		if err := it.Intercept(ctx, c2); err != nil {
			return fmt.Errorf("gbatis: 拦截器执行失败: %w", err)
		}
	}
	return nil
}

// ---------- 工具：解析表名 ----------

// ReplaceTable 把 SQL 中的表名替换为新表名（只替换 FROM / INTO / UPDATE 之后的标识符）。
//
// 供分片（sharding）等需要在执行前改写物理表名的场景使用。
func ReplaceTable(sql, old, new string) string {
	return replaceTable(sql, old, new)
}

// ParseTable 从 SQL 中解析表名（尽力而为，取 FROM / INTO / UPDATE / DELETE FROM 后的标识符）。
func ParseTable(sql string) string {
	upper := strings.ToUpper(sql)
	var rest string
	switch {
	case strings.HasPrefix(upper, "SELECT"):
		rest = afterKeyword(sql, "FROM")
	case strings.HasPrefix(upper, "INSERT"):
		rest = afterKeyword(sql, "INTO")
	case strings.HasPrefix(upper, "UPDATE"):
		rest = afterKeyword(sql, "UPDATE")
	case strings.HasPrefix(upper, "DELETE"):
		rest = afterKeyword(sql, "FROM")
	default:
		return ""
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return ""
	}
	// 去掉引号
	rest = strings.TrimLeft(rest, "`\"'")
	if i := strings.IndexAny(rest, " \t\n\r(,;"); i > 0 {
		rest = rest[:i]
	}
	return strings.TrimRight(rest, "`\"'")
}

// afterKeyword 返回关键字之后的内容。
func afterKeyword(sql, keyword string) string {
	idx := indexKeyword(sql, keyword)
	if idx < 0 {
		return ""
	}
	return sql[idx+len(keyword):]
}

// indexKeyword 查找关键字位置（跳过大小写与空白）。
func indexKeyword(sql, keyword string) int {
	upper := strings.ToUpper(sql)
	kw := strings.ToUpper(keyword)
	from := 0
	for {
		i := strings.Index(upper[from:], kw)
		if i < 0 {
			return -1
		}
		i += from
		// 确认是独立单词
		before := byte(' ')
		if i > 0 {
			before = upper[i-1]
		}
		after := byte(' ')
		if i+len(kw) < len(upper) {
			after = upper[i+len(kw)]
		}
		if !isWordChar(before) && !isWordChar(after) {
			return i
		}
		from = i + len(kw)
	}
}

// isWordChar 判断是否单词字符。
func isWordChar(c byte) bool {
	return c == '_' || c == '$' ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// ---------- 工具：判断是否全表操作 ----------

// HasWhere 判断 SQL 是否带 WHERE 条件。
func HasWhere(sql string) bool {
	idx := indexKeyword(sql, "WHERE")
	return idx >= 0
}

// ---------- 全表操作标记 ----------

// fullTableKey 是上下文标记的键，用于表示「有意的全表操作」。
type fullTableKey struct{}

// WithFullTableAllowed 标记上下文中的写操作是**有意的全表操作**。
//
// 分片（sharding）广播更新 / 删除时使用：跨分片的全表更新是调用方明确发起的，
// 不应被 BlockAttackInterceptor 当作误操作拦截。
func WithFullTableAllowed(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, fullTableKey{}, true)
}

// FullTableAllowed 判断上下文是否标记了有意的全表操作。
func FullTableAllowed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(fullTableKey{}).(bool)
	return v
}
