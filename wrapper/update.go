package wrapper

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// UpdateWrapper 是 MyBatis-Plus 风格的更新 / 删除构造器。
//
//	w := gbatis.NewUpdateWrapper[User].
//	    Set("status", 2).
//	    Set("updated_at", time.Now()).
//	    Eq("id", 1)
//	n, err := w.Update(ctx, engine, dialect)
type UpdateWrapper[T any] struct {
	baseWrapper[T, *UpdateWrapper[T]]
	// sets 记录待更新字段，保持插入顺序。
	sets []setItem
	// rawSets 记录原生 SQL 赋值片段。
	rawSets []string
}

// setItem 是一个待更新字段。
type setItem struct {
	column string
	value  any
}

// NewUpdateWrapper 创建更新构造器（数据库列名）。
func NewUpdateWrapper[T any]() *UpdateWrapper[T] {
	w := &UpdateWrapper[T]{}
	w.self = w
	w.meta, _ = metadata.MetaOf(new(T))
	return w
}

// NewLambdaUpdate 创建更新构造器（Go 字段名，自动转列名）。
func NewLambdaUpdate[T any]() *UpdateWrapper[T] {
	w := &UpdateWrapper[T]{}
	w.self = w
	w.fieldMode = true
	w.meta, _ = metadata.MetaOf(new(T))
	return w
}

// Set 追加一个待更新字段。
func (w *UpdateWrapper[T]) Set(column string, value any) *UpdateWrapper[T] {
	c := w.mustCol(column)
	for i, s := range w.sets {
		if s.column == c {
			w.sets[i].value = value
			return w
		}
	}
	w.sets = append(w.sets, setItem{column: c, value: value})
	return w
}

// SetIfPresent 仅当值非 nil 时设置（MP 的 setIfPresent ✓）。
func (w *UpdateWrapper[T]) SetIfPresent(column string, value any) *UpdateWrapper[T] {
	if value == nil {
		return w
	}
	return w.Set(column, value)
}

// Incr 列自增（列 = 列 + step ✓）。
func (w *UpdateWrapper[T]) Incr(column string, step int) *UpdateWrapper[T] {
	c := w.mustCol(column)
	w.rawSets = append(w.rawSets, c+" = "+c+" + "+strconv.Itoa(step))
	return w
}

// Decr 列自减（列 = 列 - step ✓）。
func (w *UpdateWrapper[T]) Decr(column string, step int) *UpdateWrapper[T] {
	c := w.mustCol(column)
	w.rawSets = append(w.rawSets, c+" = "+c+" - "+strconv.Itoa(step))
	return w
}

// SetSql 追加一个原生 SQL 赋值的字段（SET col = expr）。
func (w *UpdateWrapper[T]) SetSql(sql string) *UpdateWrapper[T] {
	w.rawSets = append(w.rawSets, sql)
	return w
}

// HasSet 是否设置了任何列。
func (w *UpdateWrapper[T]) HasSet() bool {
	return len(w.sets) > 0 || len(w.rawSets) > 0
}

// RawSets 返回原生 SQL 赋值的片段。
func (w *UpdateWrapper[T]) RawSets() []string {
	return w.rawSets
}

// Sets 返回待更新字段。
func (w *UpdateWrapper[T]) Sets() map[string]any {
	out := map[string]any{}
	for _, s := range w.sets {
		out[s.column] = s.value
	}
	return out
}

// Update 执行更新，返回受影响行数。
func (w *UpdateWrapper[T]) Update(ctx context.Context, exec engine.Executor, d dialect.Dialect) (int64, error) {
	if len(w.sets) == 0 && len(w.rawSets) == 0 {
		return 0, fmt.Errorf("gbatis: 更新条件构造器没有设置任何字段")
	}
	meta := w.meta
	if meta == nil {
		var err error
		meta, err = metadata.MetaOf(new(T))
		if err != nil {
			return 0, err
		}
	}

	var sets []string
	var args []any
	for _, s := range w.sets {
		sets = append(sets, fmt.Sprintf("%s = %s", d.Quote(s.column), d.Placeholder(len(args)+1)))
		args = append(args, s.value)
	}
	for _, raw := range w.rawSets {
		sets = append(sets, raw)
	}

	where, whereArgs, err := buildWhere(d, w.conds)
	if err != nil {
		return 0, err
	}
	args = append(args, whereArgs...)

	sql := fmt.Sprintf("UPDATE %s SET %s", d.Quote(meta.Table), strings.Join(sets, ", "))
	if where != "" {
		sql += " WHERE " + where
	}
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 更新失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// Delete 执行删除，返回受影响行数。
func (w *UpdateWrapper[T]) Delete(ctx context.Context, exec engine.Executor, d dialect.Dialect) (int64, error) {
	meta := w.meta
	if meta == nil {
		var err error
		meta, err = metadata.MetaOf(new(T))
		if err != nil {
			return 0, err
		}
	}
	where, args, err := buildWhere(d, w.conds)
	if err != nil {
		return 0, err
	}
	sql := fmt.Sprintf("DELETE FROM %s", d.Quote(meta.Table))
	if where != "" {
		sql += " WHERE " + where
	}
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 删除失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// buildWhere 渲染 WHERE 子句。
func buildWhere(d dialect.Dialect, conds []expr.Expr) (string, []any, error) {
	var parts []string
	var args []any
	for _, e := range conds {
		if e == nil {
			continue
		}
		s, a := e.Build(d, len(args))
		if s == "" {
			continue
		}
		parts = append(parts, s)
		args = append(args, a...)
	}
	if len(parts) == 0 {
		return "", nil, nil
	}
	if len(parts) == 1 {
		return parts[0], args, nil
	}
	return "(" + strings.Join(parts, " AND ") + ")", args, nil
}
