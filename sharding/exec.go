package sharding

import (
	"context"
	"database/sql"

	"gitee.com/gbatis/gbatis/v2/interceptor"
)

// rewriteExecutor 在最终执行前把 SQL 中的逻辑表名改写为物理表名。
//
// 改写发生在拦截器链之后，因此：
//   - 拦截器（多租户、动态表名、全表防护）看到的仍是逻辑表名；
//   - 物理表名只影响真正发往数据库的语句。
type rewriteExecutor struct {
	exec     interface {
		ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
		QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
		QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	}
	logical  string
	physical string
}

// rewrite 改写 SQL 中的表名。
func (r rewriteExecutor) rewrite(query string) string {
	if r.logical == "" || r.physical == "" || r.logical == r.physical {
		return query
	}
	return interceptor.ReplaceTable(query, r.logical, r.physical)
}

// ExecContext 改写后执行写语句。
func (r rewriteExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return r.exec.ExecContext(ctx, r.rewrite(query), args...)
}

// QueryContext 改写后执行查询。
func (r rewriteExecutor) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return r.exec.QueryContext(ctx, r.rewrite(query), args...)
}

// QueryRowContext 改写后执行单行查询。
func (r rewriteExecutor) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return r.exec.QueryRowContext(ctx, r.rewrite(query), args...)
}

// ApplyInterceptors 透传拦截器链（拦截器看到的仍是逻辑表名）。
func (r rewriteExecutor) ApplyInterceptors(ctx context.Context, sqlText string, args []any, kind interceptor.Kind) (string, []any, error) {
	if ap, ok := r.exec.(interface {
		ApplyInterceptors(context.Context, string, []any, interceptor.Kind) (string, []any, error)
	}); ok {
		return ap.ApplyInterceptors(ctx, sqlText, args, kind)
	}
	return sqlText, args, nil
}

// InvalidateTable 透传二级缓存失效（按逻辑表名失效整表）。
func (r rewriteExecutor) InvalidateTable(table string) {
	if inv, ok := r.exec.(interface{ InvalidateTable(string) }); ok {
		inv.InvalidateTable(table)
	}
}
