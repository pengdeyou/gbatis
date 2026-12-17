package interceptor

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// ---------- 多租户 ----------

// Tenant 描述多租户配置。
type Tenant struct {
	// Column 租户列名，默认 tenant_id。
	Column string
	// Value 租户值（当前租户 ID）。
	Value any
	// Tables 需要追加租户条件的表（空表示全部表）。
	Tables []string
	// SkipTables 跳过租户条件的表。
	SkipTables []string
}

// TenantInterceptor 为 SQL 自动追加租户条件（对齐 MyBatis-Plus TenantLineInnerInterceptor）。
//
//	SELECT * FROM users WHERE id = ?   →   ... AND tenant_id = ?
//	INSERT INTO users (a,b) VALUES (?,?) →   INSERT INTO users (a,b,tenant_id) VALUES (?,?,?)
type TenantInterceptor struct {
	tenant Tenant
}

// NewTenantInterceptor 创建多租户拦截器。
func NewTenantInterceptor(t Tenant) *TenantInterceptor {
	if t.Column == "" {
		t.Column = "tenant_id"
	}
	return &TenantInterceptor{tenant: t}
}

// SetTenant 更新当前租户值。
func (ti *TenantInterceptor) SetTenant(value any) { ti.tenant.Value = value }

// Intercept 改写 SQL。
func (ti *TenantInterceptor) Intercept(ctx context.Context, c *Context) error {
	if ti.tenant.Value == nil {
		return nil
	}
	if !ti.need(c.Table) {
		return nil
	}

	switch {
	case strings.HasPrefix(strings.ToUpper(strings.TrimSpace(c.SQL)), "SELECT"),
		strings.HasPrefix(strings.ToUpper(strings.TrimSpace(c.SQL)), "UPDATE"),
		strings.HasPrefix(strings.ToUpper(strings.TrimSpace(c.SQL)), "DELETE"):
		// 追加 WHERE 条件
		cond := quoteIdent(ti.tenant.Column) + " = ?"
		if HasWhere(c.SQL) {
			c.SQL = c.SQL + " AND " + cond
		} else {
			c.SQL = c.SQL + " WHERE " + cond
		}
		c.Args = append(c.Args, ti.tenant.Value)
		return nil

	case strings.HasPrefix(strings.ToUpper(strings.TrimSpace(c.SQL)), "INSERT"):
		return ti.rewriteInsert(c)
	}
	return nil
}

// rewriteInsert 为 INSERT 语句补上租户列与租户值。
func (ti *TenantInterceptor) rewriteInsert(c *Context) error {
	open := strings.Index(c.SQL, "(")
	closeIdx := strings.Index(c.SQL, ")")
	if open < 0 || closeIdx < 0 || closeIdx < open {
		return fmt.Errorf("gbatis: 无法解析 INSERT 语句以追加租户列: %s", c.SQL)
	}
	cols := c.SQL[open+1 : closeIdx]
	valuesPart := c.SQL[closeIdx+1:]
	vOpen := strings.Index(valuesPart, "(")
	vClose := strings.LastIndex(valuesPart, ")")
	if vOpen < 0 || vClose < 0 {
		return fmt.Errorf("gbatis: 无法解析 INSERT 值列表: %s", c.SQL)
	}
	values := valuesPart[vOpen+1 : vClose]

	// 实体本身已有租户列时，只替换对应参数值，不重复加列
	colList := splitList(cols)
	for i, col := range colList {
		if strings.EqualFold(unquoteIdent(col), ti.tenant.Column) {
			if i < len(c.Args) {
				c.Args[i] = ti.tenant.Value
			}
			return nil
		}
	}

	newCols := cols + ", " + quoteIdent(ti.tenant.Column)
	newValues := values + ", ?"
	// 注意索引基准：vOpen / vClose 是相对 valuesPart 的偏移，需换算成绝对位置
	valuesKeywordEnd := closeIdx + 1 + vOpen + 1 // ")" 之后到 "(" 结束的绝对位置
	valuesEnd := closeIdx + 1 + vClose           // 值列表结束 ")" 的绝对位置
	c.SQL = c.SQL[:open+1] + newCols +
		c.SQL[closeIdx:valuesKeywordEnd] + newValues + c.SQL[valuesEnd:]
	c.Args = append(c.Args, ti.tenant.Value)
	return nil
}

// need 判断该表是否需要追加租户条件。
func (ti *TenantInterceptor) need(table string) bool {
	if table == "" {
		return false
	}
	for _, t := range ti.tenant.SkipTables {
		if strings.EqualFold(t, table) {
			return false
		}
	}
	if len(ti.tenant.Tables) == 0 {
		return true
	}
	for _, t := range ti.tenant.Tables {
		if strings.EqualFold(t, table) {
			return true
		}
	}
	return false
}

// ---------- 全表更新防护 ----------

// BlockAttackInterceptor 阻止不带 WHERE 条件的 UPDATE / DELETE（对齐 MyBatis-Plus BlockAttackInnerInterceptor）。
type BlockAttackInterceptor struct{}

// NewBlockAttackInterceptor 创建全表操作防护拦截器。
func NewBlockAttackInterceptor() *BlockAttackInterceptor { return &BlockAttackInterceptor{} }

// Intercept 检查是否全表操作。
//
// 判断依据是**原始 SQL**（拦截链执行前），避免被其它拦截器追加的 WHERE 掩盖。
//
// 上下文标记了「有意的全表操作」时放行 —— 分片广播更新 / 删除属于这种情况
// （跨分片全表更新是调用方明确发起的，见 sharding 包）。
func (b *BlockAttackInterceptor) Intercept(ctx context.Context, c *Context) error {
	if FullTableAllowed(ctx) {
		return nil
	}
	target := c.SQL
	if c.OriginalSQL != "" {
		target = c.OriginalSQL
	}
	upper := strings.ToUpper(strings.TrimSpace(target))
	isUpdate := strings.HasPrefix(upper, "UPDATE")
	isDelete := strings.HasPrefix(upper, "DELETE")
	if (isUpdate || isDelete) && !HasWhere(target) {
		return fmt.Errorf("gbatis: 拒绝执行全表操作（缺少 WHERE 条件）: %s", target)
	}
	return nil
}

// ---------- 动态表名 ----------

// TableNameResolver 根据上下文解析动态表名。
type TableNameResolver func(ctx context.Context, c *Context) string

// DynamicTableInterceptor 把 SQL 中的表名替换为动态表名（对齐 MyBatis-Plus DynamicTableNameInnerInterceptor）。
type DynamicTableInterceptor struct {
	// Resolve 返回目标表名，返回空表示不改写。
	Resolve TableNameResolver
	// Tables 需要改写的表（空表示全部）。
	Tables []string
}

// NewDynamicTableInterceptor 创建动态表名拦截器。
func NewDynamicTableInterceptor(resolve TableNameResolver, tables ...string) *DynamicTableInterceptor {
	return &DynamicTableInterceptor{Resolve: resolve, Tables: tables}
}

// Intercept 改写表名。
func (d *DynamicTableInterceptor) Intercept(ctx context.Context, c *Context) error {
	if d.Resolve == nil || c.Table == "" {
		return nil
	}
	if len(d.Tables) > 0 {
		matched := false
		for _, t := range d.Tables {
			if strings.EqualFold(t, c.Table) {
				matched = true
				break
			}
		}
		if !matched {
			return nil
		}
	}
	target := d.Resolve(ctx, c)
	if target == "" || target == c.Table {
		return nil
	}
	c.SQL = replaceTable(c.SQL, c.Table, target)
	c.Table = target
	return nil
}

// replaceTable 把 SQL 中的表名替换为新表名。
//
// 先按 FROM / INTO / UPDATE 关键字定位替换（精确、不误伤）；
// 若 SQL 结构特殊（如表名出现在子查询里）定位不到，则退化为标识符级替换。
func replaceTable(sql, old, new string) string {
	// 仅替换标识符出现的位置（FROM/INTO/UPDATE 之后）
	for _, kw := range []string{"FROM", "INTO", "UPDATE"} {
		idx := indexKeyword(sql, kw)
		if idx < 0 {
			continue
		}
		start := idx + len(kw)
		rest := sql[start:]
		trimmed := strings.TrimLeft(rest, " \t\n\r")
		lead := len(rest) - len(trimmed)
		pos := start + lead
		if strings.HasPrefix(strings.ToLower(trimmed), strings.ToLower(old)) {
			return sql[:pos] + new + trimmed[len(old):]
		}
		// 带引号的表名（如 "users" / `users`）
		if len(trimmed) > 0 {
			q := trimmed[0]
			if (q == '"' || q == '`' || q == '\'') && len(trimmed) > len(old)+1 {
				inner := trimmed[1 : len(old)+1]
				if strings.EqualFold(inner, old) {
					return sql[:pos] + string(q) + new + trimmed[len(old)+1:]
				}
			}
		}
	}
	// 兜底：标识符级替换（词边界匹配，不会命中 users_1 这类更长的标识符）
	return replaceIdent(sql, old, new)
}

// identRegexpCache 缓存表名对应的匹配正则。
var identRegexpCache sync.Map // string -> *regexp.Regexp

// replaceIdent 以词边界方式把 SQL 中的标识符 old 替换为 new。
func replaceIdent(sql, old, new string) string {
	if old == "" {
		return sql
	}
	re, _ := identRegexpCache.Load(old)
	if re == nil {
		compiled, err := regexp.Compile(`(?i)\b` + regexp.QuoteMeta(old) + `\b`)
		if err != nil {
			return sql
		}
		identRegexpCache.Store(old, compiled)
		re = compiled
	}
	return re.(*regexp.Regexp).ReplaceAllString(sql, new)
}

// ---------- 分页插件 ----------

// PaginationInterceptor 限制单页最大条数（对齐 MyBatis-Plus PaginationInnerInterceptor 的 maxLimit）。
//
//	SELECT * FROM users LIMIT 999999   →   SELECT * FROM users LIMIT 500
type PaginationInterceptor struct {
	// MaxLimit 单页最大条数，0 表示不限制。
	MaxLimit int
}

// NewPaginationInterceptor 创建分页拦截器。
func NewPaginationInterceptor(maxLimit int) *PaginationInterceptor {
	return &PaginationInterceptor{MaxLimit: maxLimit}
}

// Intercept 限制单页条数。
func (p *PaginationInterceptor) Intercept(ctx context.Context, c *Context) error {
	if p.MaxLimit <= 0 {
		return nil
	}
	limit, idx, valueEnd, ok := parseLimit(c.SQL)
	if !ok {
		return nil
	}
	if limit <= p.MaxLimit {
		return nil
	}
	// 原地替换 LIMIT 的数值
	c.SQL = c.SQL[:idx] + strconv.Itoa(p.MaxLimit) + c.SQL[valueEnd:]
	return nil
}

// parseLimit 解析 SQL 末尾的 LIMIT n，返回数值、起始位置与结束位置。
func parseLimit(sql string) (limit int, start, end int, ok bool) {
	idx := indexKeyword(sql, "LIMIT")
	if idx < 0 {
		return 0, 0, 0, false
	}
	rest := sql[idx+len("LIMIT"):]
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return 0, 0, 0, false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(fields[0], ","))
	if err != nil {
		return 0, 0, 0, false
	}
	// 数值在原 SQL 中的位置
	numStart := idx + len("LIMIT")
	for numStart < len(sql) && (sql[numStart] == ' ' || sql[numStart] == '\t') {
		numStart++
	}
	return n, numStart, numStart + len(fields[0]), true
}

// quoteIdent 给标识符加引号。
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// splitList 按逗号切分并去除空白与引号。
func splitList(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, p)
	}
	return out
}

// unquoteIdent 去掉标识符的引号。
func unquoteIdent(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		q := s[0]
		if (q == '"' || q == '`' || q == '\'') && s[len(s)-1] == q {
			return s[1 : len(s)-1]
		}
	}
	return s
}
