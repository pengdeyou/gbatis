package orm

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/interceptor"
	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// DeleteLogicBy 按主键逻辑删除（把逻辑删除字段置为删除值）。
//
//	user := &User{ID: 1}
//	n, err := gbatis.DeleteLogicBy(ctx, engine, dialect, user)
func DeleteLogicBy(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return 0, err
	}
	defer invalidateTable(exec, meta.Table)

	f := meta.SoftDeleteField()
	if f == nil {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有逻辑删除字段", meta.Type.Name())
	}
	if len(meta.PrimaryKeys) == 0 {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有主键，无法删除", meta.Type.Name())
	}
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return 0, fmt.Errorf("gbatis: 删除的实体不能为 nil")
		}
		rv = rv.Elem()
	}

	// 参数顺序必须与占位符出现顺序一致：SET 的值在前，WHERE 的主键在后
	setValue := logicDeleteValue(f)
	args := []any{setValue}
	var where []string
	for _, pk := range meta.PrimaryKeys {
		fv := rv.FieldByName(pk.Name)
		where = append(where, fmt.Sprintf("%s = %s", d.Quote(pk.Column), d.Placeholder(len(args)+1)))
		args = append(args, internal.DerefValue(fv))
	}

	sql := fmt.Sprintf("UPDATE %s SET %s = %s WHERE %s",
		d.Quote(meta.Table), d.Quote(f.Column), d.Placeholder(1),
		strings.Join(where, " AND "))

	sql, args, err = engine.ApplyInterceptorsIfSupported(ctx, exec, sql, args, interceptor.KindExec)
	if err != nil {
		return 0, err
	}
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 逻辑删除失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteLogicWhere 按条件逻辑删除。
func DeleteLogicWhere(ctx context.Context, exec engine.Executor, d dialect.Dialect, table string, exprs ...expr.Expr) (int64, error) {
	defer invalidateTable(exec, table)

	meta, err := metadata.MetaOfByTable(table)
	if err != nil {
		return 0, err
	}
	f := meta.SoftDeleteField()
	if f == nil {
		return 0, fmt.Errorf("gbatis: 表 %s 没有逻辑删除字段", table)
	}
	where, whereArgs, err := buildWhere(d, exprs)
	if err != nil {
		return 0, err
	}
	if where == "" {
		return 0, fmt.Errorf("gbatis: 逻辑删除必须带条件")
	}
	// 参数顺序必须与占位符出现顺序一致：SET 的值在前，WHERE 的条件在后
	args := []any{logicDeleteValue(f)}
	args = append(args, whereArgs...)
	sql := fmt.Sprintf("UPDATE %s SET %s = %s WHERE %s",
		d.Quote(table), d.Quote(f.Column), d.Placeholder(1), where)

	sql, args, err = engine.ApplyInterceptorsIfSupported(ctx, exec, sql, args, interceptor.KindExec)
	if err != nil {
		return 0, err
	}
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 逻辑删除失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// RestoreLogicBy 按主键恢复（把逻辑删除字段置为未删除值）。
func RestoreLogicBy(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return 0, err
	}
	defer invalidateTable(exec, meta.Table)

	f := meta.SoftDeleteField()
	if f == nil {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有逻辑删除字段", meta.Type.Name())
	}
	if len(meta.PrimaryKeys) == 0 {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有主键，无法恢复", meta.Type.Name())
	}
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return 0, fmt.Errorf("gbatis: 恢复的实体不能为 nil")
		}
		rv = rv.Elem()
	}
	// 参数顺序必须与占位符出现顺序一致：SET 的值在前，WHERE 的主键在后
	args := []any{f.NotDeleteValue}
	var where []string
	for _, pk := range meta.PrimaryKeys {
		fv := rv.FieldByName(pk.Name)
		where = append(where, fmt.Sprintf("%s = %s", d.Quote(pk.Column), d.Placeholder(len(args)+1)))
		args = append(args, internal.DerefValue(fv))
	}
	sql := fmt.Sprintf("UPDATE %s SET %s = %s WHERE %s",
		d.Quote(meta.Table), d.Quote(f.Column), d.Placeholder(1),
		strings.Join(where, " AND "))

	sql, args, err = engine.ApplyInterceptorsIfSupported(ctx, exec, sql, args, interceptor.KindExec)
	if err != nil {
		return 0, err
	}
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 恢复失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PhysicalDeleteBy 按主键物理删除（忽略逻辑删除设置）。
func PhysicalDeleteBy(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	return deleteByPhysical(ctx, exec, d, entity)
}

// PhysicalDeleteWhere 按条件物理删除（忽略逻辑删除设置）。
func PhysicalDeleteWhere(ctx context.Context, exec engine.Executor, d dialect.Dialect, table string, exprs ...expr.Expr) (int64, error) {
	return deleteWherePhysical(ctx, exec, d, table, exprs...)
}

// logicDeleteValue 返回逻辑删除时写入的值（支持时间戳模式）。
func logicDeleteValue(f *metadata.FieldMeta) any {
	cfg := metadata.GetLogicDeleteConfig()
	if cfg.Timestamp {
		return metadata.LogicDeleteTimestamp()
	}
	return f.DeleteValue
}
