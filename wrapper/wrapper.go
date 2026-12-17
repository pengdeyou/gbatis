// Package wrapper 提供 MyBatis-Plus 风格的链式条件构造器。
//
// 与 gbatis/expr 的关系：expr 是**不可变表达式对象**（可自由组合），
// wrapper 是**链式构造器**（贴近 MyBatis-Plus 的 QueryWrapper 使用手感）。
//
//	w := gbatis.NewQueryWrapper[User].
//	    Eq("status", 1).
//	    Gt("age", 18).
//	    In("city", "深圳", "广州").
//	    OrderByDesc("created_at").
//	    Limit(10)
//	users, err := w.Find(ctx, engine)
//
// Lambda 版本用 **Go 字段名** 而非数据库列名，构造时按实体元数据自动转成列名，
// 字段不存在直接报错（对齐 MyBatis-Plus 的 LambdaQueryWrapper）：
//
//	w := gbatis.NewLambdaQuery[User].
//	    Eq("Name", "张三").
//	    Gt("Age", 18)
package wrapper

import (
	"context"
	"fmt"

	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/metadata"
	"gitee.com/gbatis/gbatis/v2/query"
)

// baseWrapper 是条件构造器基类。
//
// S 为「自身类型」参数，使链式调用后仍保持具体类型
// （UpdateWrapper.Set() 之后继续 .Eq() 仍可调用 Update）。
type baseWrapper[T any, S any] struct {
	// self 指向自身，链式方法返回它以保持类型。
	self S
	// meta 实体元数据。
	meta *metadata.ModelMeta
	// fieldMode 为 true 时列名按 Go 字段名解析（Lambda 模式）。
	fieldMode bool

	conds []expr.Expr
	// orConds 是顶层 OR 条件组（与 conds 之间是 OR 关系）。
	orConds  []expr.Expr
	groups   []string
	orders   []query.Order
	selects  []string
	havings  []expr.Expr
	distinct bool
	limit    int
	offset   int
	lastSQL  string
}

// col 解析列名：Lambda 模式下把 Go 字段名转成数据库列名。
func (w *baseWrapper[T, S]) col(name string) (string, error) {
	if !w.fieldMode || w.meta == nil {
		return name, nil
	}
	if f := w.meta.FieldByName(name); f != nil {
		return f.Column, nil
	}
	return "", fmt.Errorf("gbatis: 实体 %s 没有字段 %s", w.meta.Type.Name(), name)
}

// mustCol 解析列名，失败时返回原值（链式调用无法中断，故延迟到执行时报错）。
func (w *baseWrapper[T, S]) mustCol(name string) string {
	c, err := w.col(name)
	if err != nil {
		return name
	}
	return c
}

// Conds 返回当前累积的条件表达式。
func (w *baseWrapper[T, S]) Conds() []expr.Expr { return w.conds }

// add 追加条件。
func (w *baseWrapper[T, S]) add(e expr.Expr) S {
	w.conds = append(w.conds, e)
	return w.self
}

// ---------- 比较条件 ----------

// Eq 等值。
func (w *baseWrapper[T, S]) Eq(column string, value any) S {
	return w.add(expr.Eq(w.mustCol(column), value))
}

// Ne 不等。
func (w *baseWrapper[T, S]) Ne(column string, value any) S {
	return w.add(expr.Neq(w.mustCol(column), value))
}

// Gt 大于。
func (w *baseWrapper[T, S]) Gt(column string, value any) S {
	return w.add(expr.Gt(w.mustCol(column), value))
}

// Ge 大于等于。
func (w *baseWrapper[T, S]) Ge(column string, value any) S {
	return w.add(expr.Ge(w.mustCol(column), value))
}

// Lt 小于。
func (w *baseWrapper[T, S]) Lt(column string, value any) S {
	return w.add(expr.Lt(w.mustCol(column), value))
}

// Le 小于等于。
func (w *baseWrapper[T, S]) Le(column string, value any) S {
	return w.add(expr.Le(w.mustCol(column), value))
}

// ---------- 集合条件 ----------

// In 构造 IN 条件。
func (w *baseWrapper[T, S]) In(column string, values ...any) S {
	return w.add(expr.In(w.mustCol(column), values...))
}

// NotIn 构造 NOT IN 条件。
func (w *baseWrapper[T, S]) NotIn(column string, values ...any) S {
	return w.add(expr.NotIn(w.mustCol(column), values...))
}

// Between 构造区间条件。
func (w *baseWrapper[T, S]) Between(column string, lo, hi any) S {
	return w.add(expr.Between(w.mustCol(column), lo, hi))
}

// NotBetween 构造区间之外的条件。
func (w *baseWrapper[T, S]) NotBetween(column string, lo, hi any) S {
	return w.add(expr.Not(expr.Between(w.mustCol(column), lo, hi)))
}

// ---------- 模糊匹配 ----------

// Like 构造模糊匹配条件。
func (w *baseWrapper[T, S]) Like(column string, value any) S {
	return w.add(expr.Like(w.mustCol(column), toStr(value)))
}

// NotLike 构造反向模糊匹配条件。
func (w *baseWrapper[T, S]) NotLike(column string, value any) S {
	return w.add(expr.NotLike(w.mustCol(column), toStr(value)))
}

// LikeLeft 构造左模糊匹配（%value）。
func (w *baseWrapper[T, S]) LikeLeft(column string, value any) S {
	return w.add(expr.Like(w.mustCol(column), "%"+toStr(value)))
}

// LikeRight 构造右模糊匹配（value%）。
func (w *baseWrapper[T, S]) LikeRight(column string, value any) S {
	return w.add(expr.Like(w.mustCol(column), toStr(value)+"%"))
}

// ---------- 空值判断 ----------

// IsNull 构造 IS NULL 条件。
func (w *baseWrapper[T, S]) IsNull(column string) S {
	return w.add(expr.IsNull(w.mustCol(column)))
}

// NotNull 构造 IS NOT NULL 条件。
func (w *baseWrapper[T, S]) NotNull(column string) S {
	return w.add(expr.NotNull(w.mustCol(column)))
}

// ---------- 子查询 ----------

// Exists 构造 EXISTS 子查询条件。
func (w *baseWrapper[T, S]) Exists(subSQL string, args ...any) S {
	return w.add(expr.Exists(subSQL, args...))
}

// NotExists 构造 NOT EXISTS 子查询条件。
func (w *baseWrapper[T, S]) NotExists(subSQL string, args ...any) S {
	return w.add(expr.NotExists(subSQL, args...))
}

// ---------- 逻辑组合 ----------

// And 追加一组 AND 条件。
func (w *baseWrapper[T, S]) And(conds ...expr.Expr) S {
	return w.add(expr.And(conds...))
}

// Or 追加一组 OR 条件。
//
// OR 组与已有 AND 条件之间是 **OR** 关系（顶层并列），保证 SQL 优先级正确：
//
//	Eq("a",1).Or(Eq("b",2))  →  (a = ?) OR (b = ?)
func (w *baseWrapper[T, S]) Or(conds ...expr.Expr) S {
	w.orConds = append(w.orConds, expr.Or(conds...))
	return w.self
}

// AndLike 追加模糊匹配并以 AND 连接。
func (w *baseWrapper[T, S]) AndLike(column string, value any) S {
	return w.add(expr.And(expr.Like(w.mustCol(column), toStr(value))))
}

// OrLike 追加模糊匹配并以 OR 连接（顶层 OR 组）。
func (w *baseWrapper[T, S]) OrLike(column string, value any) S {
	w.orConds = append(w.orConds, expr.Or(expr.Like(w.mustCol(column), toStr(value))))
	return w.self
}

// ---------- 结构控制 ----------

// Select 指定查询列。
func (w *baseWrapper[T, S]) Select(columns ...string) S {
	if w.fieldMode {
		cols := make([]string, 0, len(columns))
		for _, c := range columns {
			cols = append(cols, w.mustCol(c))
		}
		w.selects = cols
		return w.self
	}
	w.selects = columns
	return w.self
}

// GroupBy 追加分组列。
func (w *baseWrapper[T, S]) GroupBy(columns ...string) S {
	if w.fieldMode {
		cols := make([]string, 0, len(columns))
		for _, c := range columns {
			cols = append(cols, w.mustCol(c))
		}
		w.groups = cols
		return w.self
	}
	w.groups = columns
	return w.self
}

// Having 追加聚合过滤条件。
func (w *baseWrapper[T, S]) Having(e expr.Expr) S {
	w.havings = append(w.havings, e)
	return w.self
}

// OrderByAsc 追加升序排序。
func (w *baseWrapper[T, S]) OrderByAsc(columns ...string) S {
	return w.orderBy(columns, query.Asc)
}

// OrderByDesc 追加降序排序。
func (w *baseWrapper[T, S]) OrderByDesc(columns ...string) S {
	return w.orderBy(columns, query.Desc)
}

// OrderBy 追加排序（默认升序）。
func (w *baseWrapper[T, S]) OrderBy(columns ...string) S {
	return w.orderBy(columns, query.Asc)
}

// orderBy 追加排序。
func (w *baseWrapper[T, S]) orderBy(columns []string, dir query.Direction) S {
	for _, c := range columns {
		w.orders = append(w.orders, query.Order{Column: w.mustCol(c), Direction: dir})
	}
	return w.self
}

// Distinct 追加 DISTINCT。
func (w *baseWrapper[T, S]) Distinct() S {
	w.distinct = true
	return w.self
}

// Limit 设置返回条数上限。
func (w *baseWrapper[T, S]) Limit(n int) S {
	w.limit = n
	return w.self
}

// Offset 设置偏移量。
func (w *baseWrapper[T, S]) Offset(n int) S {
	w.offset = n
	return w.self
}

// Page 设置分页（页码从 1 开始）。
func (w *baseWrapper[T, S]) Page(page, size int) S {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	w.limit = size
	w.offset = (page - 1) * size
	return w.self
}

// Last 追加 SQL 末尾片段（原生 SQL，注意注入风险）。
func (w *baseWrapper[T, S]) Last(sql string) S {
	w.lastSQL = sql
	return w.self
}

// Apply 追加原生 SQL 片段（带占位符参数）。
func (w *baseWrapper[T, S]) Apply(sql string, args ...any) S {
	return w.add(expr.Raw(sql, args...))
}

// Where 追加一个条件表达式（可与 expr 体系混用）。
func (w *baseWrapper[T, S]) Where(e expr.Expr) S {
	return w.add(e)
}

// QueryWrapper 是 MyBatis-Plus 风格的链式查询构造器（数据库列名）。
type QueryWrapper[T any] struct {
	baseWrapper[T, *QueryWrapper[T]]
}

// NewQueryWrapper 创建查询构造器（使用数据库列名）。
func NewQueryWrapper[T any]() *QueryWrapper[T] {
	w := &QueryWrapper[T]{}
	w.self = w
	w.meta, _ = metadata.MetaOf(new(T))
	return w
}

// NewLambdaQuery 创建查询构造器（使用 Go 字段名，自动转列名）。
func NewLambdaQuery[T any]() *QueryWrapper[T] {
	w := &QueryWrapper[T]{}
	w.self = w
	w.fieldMode = true
	w.meta, _ = metadata.MetaOf(new(T))
	return w
}

// ToQuery 把 wrapper 转成标准 Query 对象。
func (w *QueryWrapper[T]) ToQuery() *query.Query[T] {
	q := query.NewQuery[T]()
	q.Where(w.conds...)
	for _, oc := range w.orConds {
		q.WhereOr(oc)
	}
	if len(w.selects) > 0 {
		q.Select(w.selects...)
	}
	if w.distinct {
		q.Distinct()
	}
	if len(w.groups) > 0 {
		q.GroupBy(w.groups...)
	}
	for _, h := range w.havings {
		q.Having(h)
	}
	for _, o := range w.orders {
		q.OrderBy(o.Column, o.Direction)
	}
	if w.limit > 0 {
		q.Limit(w.limit)
	}
	if w.offset > 0 {
		q.Offset(w.offset)
	}
	return q
}

// Find 执行查询并返回列表。
func (w *QueryWrapper[T]) Find(ctx context.Context, exec engine.Executor) ([]T, error) {
	return w.ToQuery().Find(ctx, exec)
}

// FindOne 执行查询并返回第一条（未命中返回零值与 false）。
func (w *QueryWrapper[T]) FindOne(ctx context.Context, exec engine.Executor) (T, bool, error) {
	return w.ToQuery().FindOne(ctx, exec)
}

// One 执行查询并返回第一条，未命中返回 ErrNoRows。
func (w *QueryWrapper[T]) One(ctx context.Context, exec engine.Executor) (*T, error) {
	item, ok, err := w.ToQuery().FindOne(ctx, exec)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, query.ErrNoRows
	}
	return &item, nil
}

// Count 统计符合条件的行数。
func (w *QueryWrapper[T]) Count(ctx context.Context, exec engine.Executor) (int64, error) {
	return w.ToQuery().Count(ctx, exec)
}

// Has 判断是否存在符合条件的行。
//
// （条件构造方法 Exists 用于拼 EXISTS 子查询，故此处用 Has 避免同名冲突）
func (w *QueryWrapper[T]) Has(ctx context.Context, exec engine.Executor) (bool, error) {
	return w.ToQuery().Exists(ctx, exec)
}

// Paginate 分页查询并返回总数。
func (w *QueryWrapper[T]) Paginate(ctx context.Context, exec engine.Executor, page, size int) (*query.Page[T], error) {
	return w.ToQuery().Paginate(ctx, exec, page, size)
}

// toStr 把值转成字符串（用于模糊匹配的 % 拼接）。
func toStr(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case fmt.Stringer:
		return t.String()
	default:
		return fmt.Sprintf("%v", v)
	}
}
