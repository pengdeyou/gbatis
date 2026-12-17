package gbatis

import (
	"fmt"
	"reflect"
	"strings"
	"time"
)

// Insert 插入实体，返回受影响行数。
//
//	engine.Insert(ctx, &User{Name: "张三"})
func Insert(ctx Context, exec Executor, d Dialect, entity any) (int64, error) {
	meta, err := MetaOf(entity)
	if err != nil {
		return 0, err
	}
	defer invalidateTable(exec, meta.Table)
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return 0, fmt.Errorf("gbatis: 插入的实体不能为 nil")
		}
		rv = rv.Elem()
	}

	// belongsTo 关联自动回填外键
	if err := fillRelationForeignKeys(meta, rv); err != nil {
		return 0, err
	}

	now := timeNow()
	var cols []string
	var placeholders []string
	var args []any

	for _, f := range meta.Fields {
		if f.AutoIncrement && f.PrimaryKey {
			continue // 自增主键不参与插入
		}
		if f.Snowflake && f.PrimaryKey {
			// 雪花主键：零值时自动生成（支持 int64 / uint64）
			if fv := rv.FieldByName(f.Name); fv.IsValid() && fv.CanSet() && isZeroValue(fv) {
				assignSnowflakeID(fv, DefaultSnowflake().NextID())
			}
		}
		val := rv.FieldByName(f.Name)
		if !val.IsValid() {
			continue
		}
		if f.AutoCreateTime && isZeroValue(val) {
			val.Set(reflect.ValueOf(now))
		}
		if f.AutoUpdateTime && isZeroValue(val) {
			val.Set(reflect.ValueOf(now))
		}
		if val.Kind() == reflect.Ptr && val.IsNil() {
			cols = append(cols, d.Quote(f.Column))
			placeholders = append(placeholders, d.Placeholder(len(args)+1))
			args = append(args, nil)
			continue
		}
		// 唯一索引列的零值写入 NULL，避免多条记录的默认空值互相冲突
		// （与 Hibernate / MyBatis-Plus 的既有行为一致）。
		if f.UniqueIndex && isZeroValue(val) {
			cols = append(cols, d.Quote(f.Column))
			placeholders = append(placeholders, d.Placeholder(len(args)+1))
			args = append(args, nil)
			continue
		}
		v := derefValue(val)
		if f.TypeHandler != nil {
			converted, err := f.TypeHandler.ToDB(v)
			if err != nil {
				return 0, fmt.Errorf("gbatis: 字段 %s 转换失败: %w", f.Name, err)
			}
			v = converted
		}
		cols = append(cols, d.Quote(f.Column))
		placeholders = append(placeholders, d.Placeholder(len(args)+1))
		args = append(args, v)
	}

	if len(cols) == 0 {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有可插入的字段", meta.Type.Name())
	}

	sql := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		d.Quote(meta.Table), strings.Join(cols, ", "), strings.Join(placeholders, ", "))

	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 插入失败: %w", err)
	}
	n, _ := res.RowsAffected()

	// 回填自增主键
	if n > 0 {
		if id, err := res.LastInsertId(); err == nil && id > 0 {
			for _, f := range meta.Fields {
				if !f.AutoIncrement || !f.PrimaryKey {
					continue
				}
				fv := rv.FieldByName(f.Name)
				if !fv.IsValid() || !fv.CanSet() {
					continue
				}
				switch fv.Kind() {
				case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
					fv.SetInt(id)
				case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
					fv.SetUint(uint64(id))
				}
			}
		}
	}
	return n, nil
}

// Save 插入或更新：按主键是否存在决定走 INSERT 还是 UPDATE。
func Save(ctx Context, exec Executor, d Dialect, entity any) (int64, error) {
	meta, err := MetaOf(entity)
	if err != nil {
		return 0, err
	}
	if len(meta.PrimaryKeys) == 0 {
		return Insert(ctx, exec, d, entity)
	}
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return 0, fmt.Errorf("gbatis: 保存的实体不能为 nil")
		}
		rv = rv.Elem()
	}
	// 主键全为零值 → 视为新增
	allZero := true
	for _, f := range meta.PrimaryKeys {
		fv := rv.FieldByName(f.Name)
		if fv.IsValid() && !isZeroValue(fv) {
			allZero = false
			break
		}
	}
	if allZero {
		return Insert(ctx, exec, d, entity)
	}
	return Update(ctx, exec, d, entity)
}

// Update 按主键更新实体，返回受影响行数。
func Update(ctx Context, exec Executor, d Dialect, entity any) (int64, error) {
	meta, err := MetaOf(entity)
	if err != nil {
		return 0, err
	}
	defer invalidateTable(exec, meta.Table)
	if len(meta.PrimaryKeys) == 0 {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有主键，无法更新", meta.Type.Name())
	}
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return 0, fmt.Errorf("gbatis: 更新的实体不能为 nil")
		}
		rv = rv.Elem()
	}

	// belongsTo 关联自动回填外键
	if err := fillRelationForeignKeys(meta, rv); err != nil {
		return 0, err
	}

	now := time.Now()
	var sets []string
	var setArgs []any
	var where []string
	var whereArgs []any

	for _, f := range meta.Fields {
		fv := rv.FieldByName(f.Name)
		if !fv.IsValid() {
			continue
		}
		if f.PrimaryKey {
			where = append(where, fmt.Sprintf("%s = %s", d.Quote(f.Column), d.Placeholder(len(whereArgs)+1)))
			whereArgs = append(whereArgs, derefValue(fv))
			continue
		}
		if f.AutoUpdateTime {
			fv.Set(reflect.ValueOf(now))
		}
		v := derefValue(fv)
		if f.TypeHandler != nil {
			converted, err := f.TypeHandler.ToDB(v)
			if err != nil {
				return 0, fmt.Errorf("gbatis: 字段 %s 转换失败: %w", f.Name, err)
			}
			v = converted
		}
		sets = append(sets, fmt.Sprintf("%s = %s", d.Quote(f.Column), d.Placeholder(len(setArgs)+1)))
		setArgs = append(setArgs, v)
	}

	if len(sets) == 0 {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有可更新的字段", meta.Type.Name())
	}

	// 参数顺序必须与 SQL 中占位符出现顺序一致：先 SET，后 WHERE。
	args := append(append([]any{}, setArgs...), whereArgs...)

	sql := fmt.Sprintf("UPDATE %s SET %s WHERE %s",
		d.Quote(meta.Table), strings.Join(sets, ", "), strings.Join(where, " AND "))

	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 更新失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteBy 按主键删除实体。
func DeleteBy(ctx Context, exec Executor, d Dialect, entity any) (int64, error) {
	meta, err := MetaOf(entity)
	if err != nil {
		return 0, err
	}
	defer invalidateTable(exec, meta.Table)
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
	var where []string
	var args []any
	for _, f := range meta.PrimaryKeys {
		fv := rv.FieldByName(f.Name)
		where = append(where, fmt.Sprintf("%s = %s", d.Quote(f.Column), d.Placeholder(len(args)+1)))
		args = append(args, derefValue(fv))
	}
	sql := fmt.Sprintf("DELETE FROM %s WHERE %s", d.Quote(meta.Table), strings.Join(where, " AND "))
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 删除失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteWhere 按条件删除，返回受影响行数。
func DeleteWhere(ctx Context, exec Executor, d Dialect, table string, exprs ...Expr) (int64, error) {
	defer invalidateTable(exec, table)
	sql, args, err := buildWhere(d, exprs)
	if err != nil {
		return 0, err
	}
	full := fmt.Sprintf("DELETE FROM %s", d.Quote(table))
	if sql != "" {
		full += " WHERE " + sql
	}
	res, err := exec.ExecContext(ctx, full, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 删除失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// UpdateWhere 按条件批量更新字段，返回受影响行数。
//
//	engine.UpdateWhere(ctx, gbatis.MySQLDialect{}, "users",
//	    map[string]any{"status": 2},
//	    gbatis.Eq("status", 1))
func UpdateWhere(ctx Context, exec Executor, d Dialect, table string, values map[string]any, exprs ...Expr) (int64, error) {
	defer invalidateTable(exec, table)
	if len(values) == 0 {
		return 0, fmt.Errorf("gbatis: 没有待更新的字段")
	}
	cols := make([]string, 0, len(values))
	var args []any
	for col, v := range values {
		cols = append(cols, fmt.Sprintf("%s = %s", d.Quote(col), d.Placeholder(len(args)+1)))
		args = append(args, v)
	}
	where, whereArgs, err := buildWhere(d, exprs)
	if err != nil {
		return 0, err
	}
	args = append(args, whereArgs...)
	full := fmt.Sprintf("UPDATE %s SET %s", d.Quote(table), strings.Join(cols, ", "))
	if where != "" {
		full += " WHERE " + where
	}
	res, err := exec.ExecContext(ctx, full, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 更新失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// Get 按主键查询单条记录，未命中返回 false。
func Get[T any](ctx Context, exec Executor, d Dialect, id any) (*T, bool, error) {
	meta, err := MetaOf(new(T))
	if err != nil {
		return nil, false, err
	}
	if len(meta.PrimaryKeys) == 0 {
		return nil, false, fmt.Errorf("gbatis: 实体 %s 没有主键", meta.Type.Name())
	}
	q := NewQuery[T]().WithExecutor(exec).WithDialect(d)
	exprs := make([]Expr, 0, len(meta.PrimaryKeys))
	for _, f := range meta.PrimaryKeys {
		exprs = append(exprs, Eq(f.Column, id))
	}
	q = q.Where(exprs...)
	item, ok, err := q.FindOne(ctx, exec)
	if err != nil || !ok {
		return nil, ok, err
	}
	return &item, true, nil
}

// FindBy 按条件查询列表。
func FindBy[T any](ctx Context, exec Executor, d Dialect, exprs ...Expr) ([]T, error) {
	q := NewQuery[T]().WithExecutor(exec).WithDialect(d).Where(exprs...)
	return q.Find(ctx, exec)
}

// FindOneBy 按条件查询单条。
func FindOneBy[T any](ctx Context, exec Executor, d Dialect, exprs ...Expr) (*T, bool, error) {
	q := NewQuery[T]().WithExecutor(exec).WithDialect(d).Where(exprs...)
	item, ok, err := q.FindOne(ctx, exec)
	if err != nil || !ok {
		return nil, ok, err
	}
	return &item, true, nil
}

// CountBy 统计符合条件的行数。
func CountBy[T any](ctx Context, exec Executor, d Dialect, exprs ...Expr) (int64, error) {
	q := NewQuery[T]().WithExecutor(exec).WithDialect(d).Where(exprs...)
	return q.Count(ctx, exec)
}

// buildWhere 渲染 WHERE 子句。
func buildWhere(d Dialect, exprs []Expr) (string, []any, error) {
	var parts []string
	var args []any
	for _, e := range exprs {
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

// invalidateTable 写入操作后清空该表的二级缓存。
// 只在执行器是 Engine 时生效（事务内的写入在提交时统一失效更安全）。
func invalidateTable(exec Executor, table string) {
	if e, ok := exec.(*Engine); ok {
		e.invalidateTable(table)
	}
}

// derefValue 解引用指针字段。
func derefValue(v reflect.Value) any {
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil
		}
		return v.Elem().Interface()
	}
	return v.Interface()
}

// isZeroValue 判断字段是否为零值。
func isZeroValue(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	if v.Kind() == reflect.Ptr {
		return v.IsNil()
	}
	return v.IsZero()
}
