// Package query 提供链式查询构造器。
//
// 语义贴近 pbatis / jBatis / hbatis：
//
//	q := gbatis.NewQuery[User].
//	    Where(gbatis.Eq("status", 1)).
//	    OrderBy("created_at", gbatis.Desc).
//	    Limit(10)
package query

import (
	"context"
	"fmt"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/interceptor"
	"gitee.com/gbatis/gbatis/v2/mapper"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// QuoteColumn 引用列名。
//
// 聚合表达式（如 COUNT(*)）与通配符（*）原样输出，不加标识符引号。
func QuoteColumn(d dialect.Dialect, c string) string {
	return dialect.QuoteColumn(d, c)
}

// Row 是一行原始查询结果：既能按列名取，也能按位置取。
//
// 与实体映射无关，供聚合列（COUNT(*) AS cnt）、GROUP BY + HAVING、
// IN 子查询等**非实体形态**的查询使用。
type Row struct {
	columns []string
	values  []any
}

// Columns 列名（按列顺序）。
func (r Row) Columns() []string { return r.columns }

// Values 按列顺序的值（重复列名不会被覆盖）。
func (r Row) Values() []any { return r.values }

// Get 按列名取值。
func (r Row) Get(name string) (any, bool) {
	for i, col := range r.columns {
		if col == name {
			return r.values[i], true
		}
	}
	return nil, false
}

// Map 按列名索引的值（重复列名只保留最后一个）。
func (r Row) Map() map[string]any {
	out := make(map[string]any, len(r.columns))
	for i, col := range r.columns {
		out[col] = r.values[i]
	}
	return out
}

// ErrNoRows 表示查询未命中任何记录。
var ErrNoRows = fmt.Errorf("gbatis: 查询未命中记录")

// Query 是链式查询构造器，语义贴近 pbatis / jBatis / hbatis。
//
//	q := gbatis.NewQuery[User].
//	    Where(gbatis.Eq("status", 1)).
//	    OrderBy("created_at", gbatis.Desc).
//	    Limit(10)
type Query[T any] struct {
	executor engine.Executor
	dialect  dialect.Dialect

	table    string
	alias    string
	columns  []string
	distinct bool

	conds     []expr.Expr // AND 条件
	orConds   []expr.Expr // OR 条件（与 AND 组之间是 OR 关系）
	joins     []joinClause
	orders    []orderClause
	groupBy   []string
	having    []expr.Expr
	limit     int
	offset    int
	forUpdate bool
	preloads  []string
	// ignoreLogicDelete 忽略逻辑删除过滤（查询已删除数据）。
	ignoreLogicDelete bool

	// lockModel 记录实体类型，供 Find/Get 映射使用。
	lockModel *metadata.ModelMeta
}

// NewQuery 创建泛型查询构造器。
func NewQuery[T any]() *Query[T] {
	var zero T
	meta, err := metadata.MetaOf(zero)
	q := &Query[T]{}
	if err == nil {
		q.table = meta.Table
		q.lockModel = meta
	}
	return q
}

// WithExecutor 绑定执行器（Engine 或 Tx）。
func (q *Query[T]) WithExecutor(e engine.Executor) *Query[T] {
	q.executor = e
	return q
}

// WithDialect 指定方言。
func (q *Query[T]) WithDialect(d dialect.Dialect) *Query[T] {
	q.dialect = d
	return q
}

// Table 指定表名。
func (q *Query[T]) Table(name string) *Query[T] {
	q.table = name
	return q
}

// Alias 指定表别名。
func (q *Query[T]) Alias(alias string) *Query[T] {
	q.alias = alias
	return q
}

// Select 指定查询列，默认 SELECT *。
func (q *Query[T]) Select(columns ...string) *Query[T] {
	q.columns = columns
	return q
}

// Distinct 追加 DISTINCT。
func (q *Query[T]) Distinct() *Query[T] {
	q.distinct = true
	return q
}

// Where 追加 AND 条件。
func (q *Query[T]) Where(exprs ...expr.Expr) *Query[T] {
	q.conds = append(q.conds, exprs...)
	return q
}

// WhereOr 追加 OR 条件。
//
// OR 组与已有 AND 条件之间是 OR 关系，保持 SQL 优先级：
//
//	Where(Eq("a",1)).Where(Eq("b",2)).WhereOr(Eq("c",3))
//	→ (a = ? AND b = ?) OR (c = ?)
func (q *Query[T]) WhereOr(exprs ...expr.Expr) *Query[T] {
	if len(exprs) == 0 {
		return q
	}
	q.orConds = append(q.orConds, expr.Or(exprs...))
	return q
}

// OrderBy 追加排序，dir 为空时默认升序。
func (q *Query[T]) OrderBy(column string, dir ...Direction) *Query[T] {
	d := Asc
	if len(dir) > 0 {
		d = dir[0]
	}
	q.orders = append(q.orders, orderClause{column: column, dir: d})
	return q
}

// GroupBy 追加分组列。
func (q *Query[T]) GroupBy(columns ...string) *Query[T] {
	q.groupBy = append(q.groupBy, columns...)
	return q
}

// Having 追加聚合过滤条件。
func (q *Query[T]) Having(exprs ...expr.Expr) *Query[T] {
	q.having = append(q.having, exprs...)
	return q
}

// Limit 设置返回条数上限。
func (q *Query[T]) Limit(n int) *Query[T] {
	q.limit = n
	return q
}

// Offset 设置偏移量。
func (q *Query[T]) Offset(n int) *Query[T] {
	q.offset = n
	return q
}

// Page 设置分页（每页条数 + 页码，从 1 开始）。
func (q *Query[T]) Page(page, size int) *Query[T] {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	q.limit = size
	q.offset = (page - 1) * size
	return q
}

// ForUpdate 追加行锁（FOR UPDATE）。
func (q *Query[T]) ForUpdate() *Query[T] {
	q.forUpdate = true
	return q
}

// Join 追加 JOIN 子句。
//
//	Join("orders o", "o.user_id = u.id", "LEFT")
func (q *Query[T]) Join(table, condition, joinType string) *Query[T] {
	q.joins = append(q.joins, joinClause{table: table, condition: condition, joinType: joinType})
	return q
}

// LeftJoin 追加 LEFT JOIN。
func (q *Query[T]) LeftJoin(table, condition string) *Query[T] {
	return q.Join(table, condition, "LEFT")
}

// InnerJoin 追加 INNER JOIN。
func (q *Query[T]) InnerJoin(table, condition string) *Query[T] {
	return q.Join(table, condition, "INNER")
}

// Direction 是排序方向。
type Direction string

const (
	// Asc 升序。
	Asc Direction = "ASC"
	// Desc 降序。
	Desc Direction = "DESC"
)

// joinGroup 用分隔符合并条件片段，多个片段时加括号保证优先级。
func joinGroup(parts []string, sep string) string {
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, " "+sep+" ") + ")"
}

// Order 是排序项。
type Order struct {
	// Column 排序列名。
	Column string
	// Direction 排序方向。
	Direction Direction
}

type orderClause struct {
	column string
	dir    Direction
}

type joinClause struct {
	table     string
	condition string
	joinType  string
}

// WithoutLogicDelete 查询时忽略逻辑删除过滤（可查到已软删除的数据）。
func (q *Query[T]) WithoutLogicDelete() *Query[T] {
	q.ignoreLogicDelete = true
	return q
}

// Conds 返回当前累积的条件表达式。
func (q *Query[T]) Conds() []expr.Expr { return q.conds }

// BuildSQL 渲染出完整 SQL 与参数。
func (q *Query[T]) BuildSQL(d dialect.Dialect) (string, []any) {
	if d == nil {
		d = dialect.MySQLDialect{}
	}

	var b strings.Builder
	var args []any

	b.WriteString("SELECT ")
	if q.distinct {
		b.WriteString("DISTINCT ")
	}
	if len(q.columns) > 0 {
		cols := make([]string, 0, len(q.columns))
		for _, c := range q.columns {
			cols = append(cols, QuoteColumn(d, c))
		}
		b.WriteString(strings.Join(cols, ", "))
	} else {
		b.WriteString("*")
	}
	b.WriteString(" FROM ")
	b.WriteString(d.Quote(q.table))
	if q.alias != "" {
		b.WriteString(" " + d.Quote(q.alias))
	}

	for _, j := range q.joins {
		jt := j.joinType
		if jt == "" {
			jt = "INNER"
		}
		b.WriteString(" " + jt + " JOIN " + j.table)
		if j.condition != "" {
			b.WriteString(" ON " + j.condition)
		}
	}

	// WHERE 由 AND 组与 OR 组拼装：AND 组内部用 AND，组间用 OR
	andGroup, a1 := buildCondGroup(q.conds, d, len(args), "AND")
	args = append(args, a1...)
	orGroup, a2 := buildCondGroup(q.orConds, d, len(args), "OR")
	args = append(args, a2...)
	switch {
	case andGroup != "" && orGroup != "":
		b.WriteString(" WHERE (")
		b.WriteString(andGroup)
		b.WriteString(" OR ")
		b.WriteString(orGroup)
		b.WriteByte(')')
	case andGroup != "":
		b.WriteString(" WHERE ")
		b.WriteString(andGroup)
	case orGroup != "":
		b.WriteString(" WHERE ")
		b.WriteString(orGroup)
	}

	if len(q.groupBy) > 0 {
		cols := make([]string, len(q.groupBy))
		for i, c := range q.groupBy {
			cols[i] = QuoteColumn(d, c)
		}
		b.WriteString(" GROUP BY " + strings.Join(cols, ", "))
	}

	if len(q.having) > 0 {
		var parts []string
		for _, c := range q.having {
			s, a := c.Build(d, len(args))
			if s == "" {
				continue
			}
			parts = append(parts, s)
			args = append(args, a...)
		}
		if len(parts) > 0 {
			b.WriteString(" HAVING " + strings.Join(parts, " AND "))
		}
	}

	if len(q.orders) > 0 {
		parts := make([]string, len(q.orders))
		for i, o := range q.orders {
			dir := o.dir
			if dir == "" {
				dir = Asc
			}
			parts[i] = QuoteColumn(d, o.column) + " " + string(dir)
		}
		b.WriteString(" ORDER BY " + strings.Join(parts, ", "))
	}

	if lc := d.LimitClause(q.limit, q.offset); lc != "" {
		b.WriteString(" " + lc)
	}
	if q.forUpdate {
		b.WriteString(" FOR UPDATE")
	}

	return b.String(), args
}

// Find 执行查询并映射为实体切片。
func (q *Query[T]) Find(ctx context.Context, exec engine.Executor) ([]T, error) {
	return q.FindWith(ctx, exec, nil)
}

// FindWith 执行查询并逐行映射，rowFunc 可对每行做后处理（如关联查询）。
func (q *Query[T]) FindWith(ctx context.Context, exec engine.Executor, rowFunc func(*T) error) ([]T, error) {
	if exec == nil {
		return nil, fmt.Errorf("gbatis: 未指定执行器")
	}
	q.applySoftDelete(q.lockModel)
	d := q.dialect
	if d == nil {
		d = dialect.MySQLDialect{}
	}
	sql, args := q.BuildSQL(d)
	sql, args, err := engine.ApplyInterceptorsIfSupported(ctx, exec, sql, args, interceptor.KindQuery)
	if err != nil {
		return nil, err
	}
	rows, err := exec.QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("gbatis: 查询失败: %w", err)
	}
	defer rows.Close()

	// 复用扫描缓冲区，避免每行新建切片（大结果集下的主要分配来源）
	scanner, err := mapper.NewScanner(rows)
	if err != nil {
		return nil, err
	}
	out := make([]T, 0, 16)
	for rows.Next() {
		var item T
		if err := scanner.Scan(&item, q.lockModel); err != nil {
			return nil, err
		}
		if rowFunc != nil {
			if err := rowFunc(&item); err != nil {
				return nil, err
			}
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("gbatis: 读取结果集失败: %w", err)
	}
	if err := q.preloadAll(ctx, exec, out); err != nil {
		return nil, err
	}
	return out, nil
}

// FindRows 执行查询并返回原始行（**不做实体映射**）。
//
// 适用于聚合列（COUNT(*) AS cnt）、GROUP BY + HAVING、IN 子查询等
// 无法用实体映射表达的形态；每行既能按列名取（Get），也能按位置取（Values）。
func (q *Query[T]) FindRows(ctx context.Context, exec engine.Executor) ([]Row, error) {
	if exec == nil {
		return nil, fmt.Errorf("gbatis: 未指定执行器")
	}
	q.applySoftDelete(q.lockModel)
	d := q.dialect
	if d == nil {
		d = dialect.MySQLDialect{}
	}
	sql, args := q.BuildSQL(d)
	sql, args, err := engine.ApplyInterceptorsIfSupported(ctx, exec, sql, args, interceptor.KindQuery)
	if err != nil {
		return nil, err
	}
	rows, err := exec.QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("gbatis: 查询失败: %w", err)
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("gbatis: 读取列名失败: %w", err)
	}
	out := make([]Row, 0, 16)
	for rows.Next() {
		values := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("gbatis: 读取行失败: %w", err)
		}
		out = append(out, Row{columns: columns, values: values})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("gbatis: 读取结果集失败: %w", err)
	}
	return out, nil
}

// FindOne 执行查询并返回第一条记录，未命中时返回零值与 false。
func (q *Query[T]) FindOne(ctx context.Context, exec engine.Executor) (T, bool, error) {
	list, err := q.Limit(1).Find(ctx, exec)
	if err != nil {
		var zero T
		return zero, false, err
	}
	if len(list) == 0 {
		var zero T
		return zero, false, nil
	}
	return list[0], true, nil
}

// Count 统计符合条件的行数。
func (q *Query[T]) Count(ctx context.Context, exec engine.Executor) (int64, error) {
	if exec == nil {
		return 0, fmt.Errorf("gbatis: 未指定执行器")
	}
	q.applySoftDelete(q.lockModel)
	d := q.dialect
	if d == nil {
		d = dialect.MySQLDialect{}
	}
	sub := *q
	sub.columns = nil
	sub.distinct = false
	sub.orders = nil
	sub.limit = 0
	sub.offset = 0
	sub.forUpdate = false
	sql, args := sub.BuildSQL(d)
	countSQL := "SELECT COUNT(*) FROM (" + sql + ") AS gbatis_count"
	var n int64
	if err := exec.QueryRowContext(ctx, countSQL, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("gbatis: 统计失败: %w", err)
	}
	return n, nil
}

// Exists 判断是否存在符合条件的行。
func (q *Query[T]) Exists(ctx context.Context, exec engine.Executor) (bool, error) {
	n, err := q.Count(ctx, exec)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// Paginate 返回分页结果与总数。
func (q *Query[T]) Paginate(ctx context.Context, exec engine.Executor, page, size int) (*Page[T], error) {
	total, err := q.Count(ctx, exec)
	if err != nil {
		return nil, err
	}
	list, err := q.Page(page, size).Find(ctx, exec)
	if err != nil {
		return nil, err
	}
	return &Page[T]{Items: list, Total: total, Page: page, Size: size}, nil
}

// Page 是分页结果。
type Page[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
	Page  int   `json:"page"`
	Size  int   `json:"size"`
}

// applySoftDelete 把软删除条件并入查询条件。
func (q *Query[T]) applySoftDelete(meta *metadata.ModelMeta) *Query[T] {
	if meta == nil || q.ignoreLogicDelete {
		return q
	}
	f := meta.SoftDeleteField()
	if f == nil {
		return q
	}
	q.conds = append(q.conds, expr.Eq(f.Column, f.NotDeleteValue))
	return q
}

// buildCondGroup 渲染一组条件，用分隔符连接（组内多条件时加括号）。
//
// 直接写入 Builder，避免中间切片与 Join 带来的分配。
func buildCondGroup(conds []expr.Expr, d dialect.Dialect, offset int, sep string) (string, []any) {
	var b strings.Builder
	var args []any
	count := 0
	for _, c := range conds {
		if c == nil {
			continue
		}
		s, a := c.Build(d, offset+len(args))
		if s == "" {
			continue
		}
		if count > 0 {
			b.WriteByte(' ')
			b.WriteString(sep)
			b.WriteByte(' ')
		}
		b.WriteString(s)
		args = append(args, a...)
		count++
	}
	if count > 1 {
		return "(" + b.String() + ")", args
	}
	return b.String(), args
}
