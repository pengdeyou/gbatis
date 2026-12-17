package query

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/mapper"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// RawQuery 是非泛型的内部查询器，供预加载等内部流程按运行时类型查询。
type RawQuery struct {
	meta    *metadata.ModelMeta
	dialect dialect.Dialect
	conds   []expr.Expr
	orders  []orderClause
	limit   int
	offset  int
}

// newRawQuery 创建内部查询器。
func NewRawQuery(meta *metadata.ModelMeta, d dialect.Dialect) *RawQuery {
	if d == nil {
		d = dialect.MySQLDialect{}
	}
	return &RawQuery{meta: meta, dialect: d}
}

// Where 追加 AND 条件。
func (q *RawQuery) Where(exprs ...expr.Expr) *RawQuery {
	q.conds = append(q.conds, exprs...)
	return q
}

// OrderBy 追加排序。
func (q *RawQuery) OrderBy(column string, dir ...Direction) *RawQuery {
	d := Asc
	if len(dir) > 0 {
		d = dir[0]
	}
	q.orders = append(q.orders, orderClause{column: column, dir: d})
	return q
}

// Limit 设置条数上限。
func (q *RawQuery) Limit(n int) *RawQuery {
	q.limit = n
	return q
}

// SetLimit 设置条数上限（链式）。
func (q *RawQuery) SetLimit(n int) *RawQuery {
	q.limit = n
	return q
}

// BuildSQL 渲染 SQL。
func (q *RawQuery) BuildSQL() (string, []any) {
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

// FindAll 执行查询，返回实体指针的反射值切片。
func (q *RawQuery) FindAll(ctx context.Context, exec engine.Executor) ([]reflect.Value, error) {
	sql, args := q.BuildSQL()
	rows, err := exec.QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("gbatis: 预加载查询失败: %w", err)
	}
	defer rows.Close()

	elemType := q.meta.Type
	out := make([]reflect.Value, 0)
	for rows.Next() {
		ptr := reflect.New(elemType)
		if err := mapper.ScanRow(rows, ptr.Interface(), q.meta); err != nil {
			return nil, err
		}
		out = append(out, ptr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("gbatis: 读取预加载结果失败: %w", err)
	}
	return out, nil
}
