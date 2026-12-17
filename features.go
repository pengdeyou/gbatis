package gbatis

import (
	"fmt"
	"reflect"
	"time"
)

// softDeleteExpr 返回软删除过滤条件（deleted = false）。
func softDeleteExpr(meta *ModelMeta) Expr {
	if meta == nil || !meta.HasSoftDelete {
		return nil
	}
	for _, f := range meta.Fields {
		if f.SoftDelete {
			return Eq(f.Column, false)
		}
	}
	return nil
}

// applySoftDelete 把软删除条件并入查询条件。
func (q *Query[T]) applySoftDelete(meta *ModelMeta) *Query[T] {
	if meta == nil {
		return q
	}
	if e := softDeleteExpr(meta); e != nil {
		q.conds = append(q.conds, e)
	}
	return q
}

// DeleteSoft 按条件软删除（把软删除标记列置为 true）。
func DeleteSoft(ctx Context, exec Executor, d Dialect, entity any, exprs ...Expr) (int64, error) {
	meta, err := MetaOf(entity)
	if err != nil {
		return 0, err
	}
	var marker *FieldMeta
	for _, f := range meta.Fields {
		if f.SoftDelete {
			marker = f
			break
		}
	}
	if marker == nil {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有软删除标记字段", meta.Type.Name())
	}
	values := map[string]any{marker.Column: true}
	return UpdateWhere(ctx, exec, d, meta.Table, values, exprs...)
}

// RestoreSoft 按条件恢复软删除记录。
func RestoreSoft(ctx Context, exec Executor, d Dialect, entity any, exprs ...Expr) (int64, error) {
	meta, err := MetaOf(entity)
	if err != nil {
		return 0, err
	}
	var marker *FieldMeta
	for _, f := range meta.Fields {
		if f.SoftDelete {
			marker = f
			break
		}
	}
	if marker == nil {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有软删除标记字段", meta.Type.Name())
	}
	values := map[string]any{marker.Column: false}
	return UpdateWhere(ctx, exec, d, meta.Table, values, exprs...)
}

// VersionedUpdate 带乐观锁的更新：自动在 WHERE 中带上版本号条件，
// 并把版本号加一。返回受影响行数（0 表示版本冲突）。
func VersionedUpdate(ctx Context, exec Executor, d Dialect, entity any) (int64, error) {
	meta, err := MetaOf(entity)
	if err != nil {
		return 0, err
	}
	var versionField *FieldMeta
	for _, f := range meta.Fields {
		if f.Version {
			versionField = f
			break
		}
	}
	if versionField == nil {
		return Update(ctx, exec, d, entity)
	}
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return 0, fmt.Errorf("gbatis: 更新的实体不能为 nil")
		}
		rv = rv.Elem()
	}
	fv := rv.FieldByName(versionField.Name)
	if !fv.IsValid() {
		return 0, fmt.Errorf("gbatis: 实体 %s 的版本字段不可访问", meta.Type.Name())
	}
	currentVersion := fv.Interface()

	// 先按主键 + 版本号更新，并把版本号 +1
	sets := []string{}
	var args []any
	for _, f := range meta.Fields {
		if f.PrimaryKey || f.Version {
			continue
		}
		field := rv.FieldByName(f.Name)
		if !field.IsValid() {
			continue
		}
		sets = append(sets, fmt.Sprintf("%s = %s", d.Quote(f.Column), d.Placeholder(len(args)+1)))
		args = append(args, derefValue(field))
	}
	sets = append(sets, fmt.Sprintf("%s = %s", d.Quote(versionField.Column), d.Placeholder(len(args)+1)))
	args = append(args, toInt64(currentVersion)+1)

	var where []string
	for _, f := range meta.PrimaryKeys {
		where = append(where, fmt.Sprintf("%s = %s", d.Quote(f.Column), d.Placeholder(len(args)+1)))
		args = append(args, derefValue(rv.FieldByName(f.Name)))
	}
	where = append(where, fmt.Sprintf("%s = %s", d.Quote(versionField.Column), d.Placeholder(len(args)+1)))
	args = append(args, currentVersion)

	sql := fmt.Sprintf("UPDATE %s SET %s WHERE %s",
		d.Quote(meta.Table), joinStrings(sets, ", "), joinStrings(where, " AND "))
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 乐观锁更新失败: %w", err)
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		fv.SetInt(toInt64(currentVersion) + 1)
	}
	return n, nil
}

// toInt64 把任意整数类型转为 int64。
func toInt64(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int8:
		return int64(n)
	case int16:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	case uint:
		return int64(n)
	case uint8:
		return int64(n)
	case uint16:
		return int64(n)
	case uint32:
		return int64(n)
	case uint64:
		return int64(n)
	default:
		return 0
	}
}

// joinStrings 用分隔符连接字符串切片。
func joinStrings(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

// AutoFill 在插入前填充自动时间戳字段，返回实体。
func AutoFill(entity any, now time.Time) error {
	meta, err := MetaOf(entity)
	if err != nil {
		return err
	}
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return fmt.Errorf("gbatis: 实体不能为 nil")
		}
		rv = rv.Elem()
	}
	for _, f := range meta.Fields {
		if !f.AutoCreateTime && !f.AutoUpdateTime {
			continue
		}
		fv := rv.FieldByName(f.Name)
		if fv.IsValid() && fv.CanSet() && isZeroValue(fv) {
			fv.Set(reflect.ValueOf(now))
		}
	}
	return nil
}
