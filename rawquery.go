package gbatis

import (
	"fmt"
	"reflect"
	"strings"
)

// rawQuery 是非泛型的内部查询器，供预加载等内部流程按运行时类型查询。
type rawQuery struct {
	meta    *ModelMeta
	dialect Dialect
	conds   []Expr
	orders  []orderClause
	limit   int
	offset  int
}

// newRawQuery 创建内部查询器。
func newRawQuery(meta *ModelMeta, d Dialect) *rawQuery {
	if d == nil {
		d = MySQLDialect{}
	}
	return &rawQuery{meta: meta, dialect: d}
}

// Where 追加 AND 条件。
func (q *rawQuery) Where(exprs ...Expr) *rawQuery {
	q.conds = append(q.conds, exprs...)
	return q
}

// OrderBy 追加排序。
func (q *rawQuery) OrderBy(column string, dir ...Direction) *rawQuery {
	d := Asc
	if len(dir) > 0 {
		d = dir[0]
	}
	q.orders = append(q.orders, orderClause{column: column, dir: d})
	return q
}

// Limit 设置条数上限。
func (q *rawQuery) Limit(n int) *rawQuery {
	q.limit = n
	return q
}

// buildSQL 渲染 SQL。
func (q *rawQuery) buildSQL() (string, []any) {
	d := q.dialect
	var b strings.Builder
	var args []any

	b.WriteString("SELECT * FROM ")
	b.WriteString(d.Quote(q.meta.Table))

	if len(q.conds) > 0 {
		var parts []string
		for _, c := range q.conds {
			s, a := c.Build(d, len(args))
			if s == "" {
				continue
			}
			parts = append(parts, s)
			args = append(args, a...)
		}
		if len(parts) > 0 {
			b.WriteString(" WHERE " + joinGroup(parts, "AND"))
		}
	}
	if len(q.orders) > 0 {
		parts := make([]string, len(q.orders))
		for i, o := range q.orders {
			dir := o.dir
			if dir == "" {
				dir = Asc
			}
			parts[i] = d.Quote(o.column) + " " + string(dir)
		}
		b.WriteString(" ORDER BY " + strings.Join(parts, ", "))
	}
	if lc := d.LimitClause(q.limit, q.offset); lc != "" {
		b.WriteString(" " + lc)
	}
	return b.String(), args
}

// findAll 执行查询，返回实体指针的反射值切片。
func (q *rawQuery) findAll(ctx Context, exec Executor) ([]reflect.Value, error) {
	sql, args := q.buildSQL()
	rows, err := exec.QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("gbatis: 预加载查询失败: %w", err)
	}
	defer rows.Close()

	elemType := q.meta.Type
	out := make([]reflect.Value, 0)
	for rows.Next() {
		ptr := reflect.New(elemType)
		if err := scanRow(rows, ptr.Interface(), q.meta); err != nil {
			return nil, err
		}
		out = append(out, ptr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("gbatis: 读取预加载结果失败: %w", err)
	}
	return out, nil
}
