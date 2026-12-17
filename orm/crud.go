// Package orm 提供增删改查与批量操作。
//
// 包含 Insert / Save / Update / Delete、条件更新删除、批量写入，
// 以及软删除、乐观锁、自动填充等特性。
package orm

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"time"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/idgen"
	"gitee.com/gbatis/gbatis/v2/interceptor"
	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/metadata"
	"gitee.com/gbatis/gbatis/v2/query"
)

// Insert 插入实体，返回受影响行数。
//
//	engine.Insert(ctx, &User{Name: "张三"})
func Insert(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	meta, err := metadata.MetaOf(entity)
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
	// 自动填充（MetaObjectHandler）
	if err := interceptor.ApplyInsertFill(ctx, meta, entity); err != nil {
		return 0, err
	}

	now := time.Now()
	var cols []string
	var placeholders []string
	var args []any

	for _, f := range meta.Fields {
		if f.AutoIncrement && f.PrimaryKey {
			continue // 自增主键不参与插入
		}
		if f.Snowflake && f.PrimaryKey {
			// 雪花主键：零值时自动生成（支持 int64 / uint64）
			if fv := rv.FieldByName(f.Name); fv.IsValid() && fv.CanSet() && internal.IsZeroValue(fv) {
				assignSnowflakeID(fv, idgen.DefaultSnowflake().NextID())
			}
		}
		val := rv.FieldByName(f.Name)
		if !val.IsValid() {
			continue
		}
		if f.AutoCreateTime && internal.IsZeroValue(val) {
			val.Set(reflect.ValueOf(now))
		}
		if f.AutoUpdateTime && internal.IsZeroValue(val) {
			val.Set(reflect.ValueOf(now))
		}
		if val.Kind() == reflect.Ptr && val.IsNil() {
			cols = append(cols, d.Quote(f.Column))
			placeholders = append(placeholders, d.Placeholder(len(args)+1))
			args = append(args, nil)
			continue
		}
		// 插入策略：声明 not_null 时零值写 NULL（列保留在 SQL 中）
		//
		// 注意不能「跳过该列」—— 列若是 NOT NULL，跳过会导致约束失败；
		// 正确语义是插入 NULL 值。
		if !shouldWriteOnInsert(f, val) {
			cols = append(cols, d.Quote(f.Column))
			placeholders = append(placeholders, d.Placeholder(len(args)+1))
			args = append(args, nil)
			continue
		}
		// 唯一索引列的零值写入 NULL，避免多条记录的默认空值互相冲突
		// （与 Hibernate / MyBatis-Plus 的既有行为一致）。
		if f.UniqueIndex && internal.IsZeroValue(val) {
			cols = append(cols, d.Quote(f.Column))
			placeholders = append(placeholders, d.Placeholder(len(args)+1))
			args = append(args, nil)
			continue
		}
		v := internal.DerefValue(val)
		if f.TypeHandler != nil {
			converted, err := convertForDB(f, v, entity)
			if err != nil {
				return 0, err
			}
			v = converted
		}
		cols = append(cols, d.Quote(f.Column))
		placeholders = append(placeholders, d.Placeholder(len(args)+1))
		args = append(args, v)
	}

	if len(cols) == 0 {
		// 实体只有自增主键：使用无列插入语句
		sql := d.DefaultValuesInsert(meta.Table)
		sql, args, err = engine.ApplyInterceptorsIfSupported(ctx, exec, sql, args, interceptor.KindExec)
		if err != nil {
			return 0, err
		}
		res, err := exec.ExecContext(ctx, sql)
		if err != nil {
			return 0, fmt.Errorf("gbatis: 插入失败: %w", err)
		}
		n, _ := res.RowsAffected()
		backfillAutoIncrement(res, meta, rv)
		return n, nil
	}

	sql := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		d.Quote(meta.Table), strings.Join(cols, ", "), strings.Join(placeholders, ", "))

	sql, args, err = engine.ApplyInterceptorsIfSupported(ctx, exec, sql, args, interceptor.KindExec)
	if err != nil {
		return 0, err
	}
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 插入失败: %w", err)
	}
	n, _ := res.RowsAffected()

	// 回填自增主键
	backfillAutoIncrement(res, meta, rv)
	return n, nil
}

// backfillAutoIncrement 把自增主键回填到实体字段。
func backfillAutoIncrement(res sql.Result, meta *metadata.ModelMeta, rv reflect.Value) {
	if res == nil {
		return
	}
	id, err := res.LastInsertId()
	if err != nil || id <= 0 {
		return
	}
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

// Save 插入或更新：按主键是否存在决定走 INSERT 还是 UPDATE。
func Save(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	meta, err := metadata.MetaOf(entity)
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
		if fv.IsValid() && !internal.IsZeroValue(fv) {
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
func Update(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	meta, err := metadata.MetaOf(entity)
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
	// 自动填充（MetaObjectHandler）
	if err := interceptor.ApplyUpdateFill(ctx, meta, entity); err != nil {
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
			whereArgs = append(whereArgs, internal.DerefValue(fv))
			continue
		}
		if f.AutoUpdateTime {
			fv.Set(reflect.ValueOf(now))
		}
		// 更新策略：默认零值不更新（对齐 MyBatis-Plus 的 updateStrategy）
		if !shouldWriteOnUpdate(f, fv) {
			continue
		}
		v := internal.DerefValue(fv)
		if f.TypeHandler != nil {
			converted, err := convertForDB(f, v, entity)
			if err != nil {
				return 0, err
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

	sql, args, err = engine.ApplyInterceptorsIfSupported(ctx, exec, sql, args, interceptor.KindExec)
	if err != nil {
		return 0, err
	}
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 更新失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteBy 按主键删除实体。
func DeleteBy(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	meta, err := metadata.MetaOf(entity)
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
		args = append(args, internal.DerefValue(fv))
	}
	// 实体含逻辑删除字段且开启了自动逻辑删除 → 转为 UPDATE
	if metadata.AutoLogicDeleteEnabled() && meta.SoftDeleteField() != nil {
		return DeleteLogicBy(ctx, exec, d, entity)
	}
	return deleteByPhysical(ctx, exec, d, entity)
}

// deleteByPhysical 按主键物理删除。
func deleteByPhysical(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	meta, err := metadata.MetaOf(entity)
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
		args = append(args, internal.DerefValue(fv))
	}
	sql := fmt.Sprintf("DELETE FROM %s WHERE %s", d.Quote(meta.Table), strings.Join(where, " AND "))
	sql, args, err = engine.ApplyInterceptorsIfSupported(ctx, exec, sql, args, interceptor.KindExec)
	if err != nil {
		return 0, err
	}
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 删除失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteWhere 按条件删除，返回受影响行数。
func DeleteWhere(ctx context.Context, exec engine.Executor, d dialect.Dialect, table string, exprs ...expr.Expr) (int64, error) {
	// 条件删除只拿到表名，无法确定实体类型 → 一律物理删除。
	//
	// 若表名对应多个实体类型（同表多实体），按表名反查元数据会**猜错**，
	// 导致给没有逻辑删除列的表拼出不存在的列。
	// 需要逻辑删除请显式调用 DeleteLogicWhere。
	return deleteWherePhysical(ctx, exec, d, table, exprs...)
}

// deleteWherePhysical 按条件物理删除。
func deleteWherePhysical(ctx context.Context, exec engine.Executor, d dialect.Dialect, table string, exprs ...expr.Expr) (int64, error) {
	defer invalidateTable(exec, table)
	sql, args, err := buildWhere(d, exprs)
	if err != nil {
		return 0, err
	}
	full := fmt.Sprintf("DELETE FROM %s", d.Quote(table))
	if sql != "" {
		full += " WHERE " + sql
	}
	full, args, err = engine.ApplyInterceptorsIfSupported(ctx, exec, full, args, interceptor.KindExec)
	if err != nil {
		return 0, err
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
func UpdateWhere(ctx context.Context, exec engine.Executor, d dialect.Dialect, table string, values map[string]any, exprs ...expr.Expr) (int64, error) {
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
	full, args, err = engine.ApplyInterceptorsIfSupported(ctx, exec, full, args, interceptor.KindExec)
	if err != nil {
		return 0, err
	}
	res, err := exec.ExecContext(ctx, full, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 更新失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// Get 按主键查询单条记录，未命中返回 false。
func Get[T any](ctx context.Context, exec engine.Executor, d dialect.Dialect, id any) (*T, bool, error) {
	meta, err := metadata.MetaOf(new(T))
	if err != nil {
		return nil, false, err
	}
	if len(meta.PrimaryKeys) == 0 {
		return nil, false, fmt.Errorf("gbatis: 实体 %s 没有主键", meta.Type.Name())
	}
	q := query.NewQuery[T]().WithExecutor(exec).WithDialect(d)
	exprs := make([]expr.Expr, 0, len(meta.PrimaryKeys))
	for _, f := range meta.PrimaryKeys {
		exprs = append(exprs, expr.Eq(f.Column, id))
	}
	q = q.Where(exprs...)
	item, ok, err := q.FindOne(ctx, exec)
	if err != nil || !ok {
		return nil, ok, err
	}
	return &item, true, nil
}

// FindBy 按条件查询列表。
func FindBy[T any](ctx context.Context, exec engine.Executor, d dialect.Dialect, exprs ...expr.Expr) ([]T, error) {
	q := query.NewQuery[T]().WithExecutor(exec).WithDialect(d).Where(exprs...)
	return q.Find(ctx, exec)
}

// FindOneBy 按条件查询单条。
func FindOneBy[T any](ctx context.Context, exec engine.Executor, d dialect.Dialect, exprs ...expr.Expr) (*T, bool, error) {
	q := query.NewQuery[T]().WithExecutor(exec).WithDialect(d).Where(exprs...)
	item, ok, err := q.FindOne(ctx, exec)
	if err != nil || !ok {
		return nil, ok, err
	}
	return &item, true, nil
}

// CountBy 统计符合条件的行数。
func CountBy[T any](ctx context.Context, exec engine.Executor, d dialect.Dialect, exprs ...expr.Expr) (int64, error) {
	q := query.NewQuery[T]().WithExecutor(exec).WithDialect(d).Where(exprs...)
	return q.Count(ctx, exec)
}

// buildWhere 渲染 WHERE 子句。
func buildWhere(d dialect.Dialect, exprs []expr.Expr) (string, []any, error) {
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
// 只在执行器是 engine.Engine 时生效（事务内的写入在提交时统一失效更安全）。
//
// 包装型执行器（如分片改写执行器）实现 InvalidateTable 接口即可透传失效。
func invalidateTable(exec engine.Executor, table string) {
	switch e := exec.(type) {
	case *engine.Engine:
		e.InvalidateTable(table)
	case interface{ InvalidateTable(string) }:
		e.InvalidateTable(table)
	}
}

// BatchInsert 批量插入实体，自动按数据库参数上限拆批。
//
//	affected, err := gbatis.BatchInsert(ctx, engine, d, users)
//
// 实现采用多值 INSERT：INSERT INTO t (a,b) VALUES (?,?),(?,?)...
// 单条语句的参数个数超过方言上限时自动拆成多条。
func BatchInsert(ctx context.Context, exec engine.Executor, d dialect.Dialect, entities any) (int64, error) {
	rv := reflect.ValueOf(entities)
	for rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice {
		return 0, fmt.Errorf("gbatis: 批量插入要求切片类型，得到 %s", rv.Kind())
	}
	if rv.Len() == 0 {
		return 0, nil
	}
	elemType := rv.Type().Elem()
	for elemType.Kind() == reflect.Ptr {
		elemType = elemType.Elem()
	}
	meta, err := metadata.MetaOf(reflect.New(elemType).Interface())
	if err != nil {
		return 0, err
	}

	// 取第一条的列与参数模板
	first := internal.Indirect(rv.Index(0))
	cols, values, err := buildInsertRow(meta, first, d)
	if err != nil {
		return 0, err
	}
	if len(cols) == 0 {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有可插入的字段", meta.Type.Name())
	}
	perRow := len(values)

	// 按参数上限计算每批条数
	maxParams := d.MaxParams()
	if maxParams <= 0 {
		maxParams = 1000
	}
	batchSize := maxParams / perRow
	if batchSize < 1 {
		batchSize = 1
	}

	var total int64
	for start := 0; start < rv.Len(); start += batchSize {
		end := start + batchSize
		if end > rv.Len() {
			end = rv.Len()
		}

		var args []any
		placeholders := make([]string, 0, end-start)
		for i := start; i < end; i++ {
			elem := internal.Indirect(rv.Index(i))
			_, vals, err := buildInsertRow(meta, elem, d)
			if err != nil {
				return total, err
			}
			ph := make([]string, len(vals))
			for j := range vals {
				ph[j] = d.Placeholder(len(args) + j + 1)
			}
			placeholders = append(placeholders, "("+strings.Join(ph, ", ")+")")
			args = append(args, vals...)
		}

		sql := fmt.Sprintf("INSERT INTO %s (%s) VALUES %s",
			d.Quote(meta.Table), strings.Join(cols, ", "), strings.Join(placeholders, ", "))
		res, err := exec.ExecContext(ctx, sql, args...)
		if err != nil {
			return total, fmt.Errorf("gbatis: 批量插入失败: %w", err)
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

// buildInsertRow 构造单行的列名与参数值。
func buildInsertRow(meta *metadata.ModelMeta, elem reflect.Value, d dialect.Dialect) ([]string, []any, error) {
	// belongsTo 关联自动回填外键
	if err := fillRelationForeignKeys(meta, elem); err != nil {
		return nil, nil, err
	}
	var cols []string
	var values []any
	now := time.Now()
	for _, f := range meta.Fields {
		if f.AutoIncrement && f.PrimaryKey {
			continue
		}
		val := elem.FieldByName(f.Name)
		if !val.IsValid() {
			continue
		}
		if f.AutoCreateTime && internal.IsZeroValue(val) {
			val.Set(reflect.ValueOf(now))
		}
		if f.AutoUpdateTime && internal.IsZeroValue(val) {
			val.Set(reflect.ValueOf(now))
		}
		v := internal.DerefValue(val)
		if val.Kind() == reflect.Ptr && val.IsNil() {
			v = nil
		}
		// 唯一索引列零值写 NULL
		if f.UniqueIndex && internal.IsZeroValue(val) {
			v = nil
		}
		// TypeHandler 转换
		if f.TypeHandler != nil {
			converted, err := f.TypeHandler.ToDB(v)
			if err != nil {
				return nil, nil, fmt.Errorf("gbatis: 字段 %s 转换失败: %w", f.Name, err)
			}
			v = converted
		}
		cols = append(cols, d.Quote(f.Column))
		values = append(values, v)
	}
	return cols, values, nil
}

// BatchUpdate 按主键批量更新实体（包在事务中保证一致性）。
func BatchUpdate(ctx context.Context, exec engine.Executor, d dialect.Dialect, entities any) (int64, error) {
	rv := reflect.ValueOf(entities)
	for rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice {
		return 0, fmt.Errorf("gbatis: 批量更新要求切片类型，得到 %s", rv.Kind())
	}
	if rv.Len() == 0 {
		return 0, nil
	}
	elemType := rv.Type().Elem()
	for elemType.Kind() == reflect.Ptr {
		elemType = elemType.Elem()
	}
	meta, err := metadata.MetaOf(reflect.New(elemType).Interface())
	if err != nil {
		return 0, err
	}
	if len(meta.PrimaryKeys) == 0 {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有主键，无法批量更新", meta.Type.Name())
	}

	// 逐条更新，但放在同一事务里
	var total int64
	tx, err := beginTxIfPossible(ctx, exec)
	if err != nil {
		return 0, err
	}
	target := exec
	if tx != nil {
		defer func() { _ = tx.Rollback() }()
		target = tx
	}
	for i := 0; i < rv.Len(); i++ {
		elem := internal.Indirect(rv.Index(i))
		ptr := reflect.New(elemType)
		ptr.Elem().Set(elem)
		n, err := Update(ctx, target, d, ptr.Interface())
		if err != nil {
			return total, err
		}
		total += n
	}
	if tx != nil {
		if err := tx.Commit(); err != nil {
			return total, err
		}
	}
	return total, nil
}

// BatchDeleteBy 按主键批量删除。
func BatchDeleteBy(ctx context.Context, exec engine.Executor, d dialect.Dialect, entities any) (int64, error) {
	rv := reflect.ValueOf(entities)
	for rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice {
		return 0, fmt.Errorf("gbatis: 批量删除要求切片类型，得到 %s", rv.Kind())
	}
	if rv.Len() == 0 {
		return 0, nil
	}
	elemType := rv.Type().Elem()
	for elemType.Kind() == reflect.Ptr {
		elemType = elemType.Elem()
	}
	meta, err := metadata.MetaOf(reflect.New(elemType).Interface())
	if err != nil {
		return 0, err
	}
	if len(meta.PrimaryKeys) == 0 {
		return 0, fmt.Errorf("gbatis: 实体 %s 没有主键，无法批量删除", meta.Type.Name())
	}

	var total int64
	tx, err := beginTxIfPossible(ctx, exec)
	if err != nil {
		return 0, err
	}
	target := exec
	if tx != nil {
		defer func() { _ = tx.Rollback() }()
		target = tx
	}
	for i := 0; i < rv.Len(); i++ {
		elem := internal.Indirect(rv.Index(i))
		ptr := reflect.New(elemType)
		ptr.Elem().Set(elem)
		n, err := DeleteBy(ctx, target, d, ptr.Interface())
		if err != nil {
			return total, err
		}
		total += n
	}
	if tx != nil {
		if err := tx.Commit(); err != nil {
			return total, err
		}
	}
	return total, nil
}

// beginTxIfPossible 当执行器是 engine.Engine 时开启事务；已是 engine.Tx 则直接返回 nil。
func beginTxIfPossible(ctx context.Context, exec engine.Executor) (*engine.Tx, error) {
	e, ok := exec.(*engine.Engine)
	if !ok {
		return nil, nil
	}
	return e.Begin(ctx)
}

// softDeleteExpr 返回软删除过滤条件（deleted = false）。
func softDeleteExpr(meta *metadata.ModelMeta) expr.Expr {
	if meta == nil || !meta.HasSoftDelete {
		return nil
	}
	for _, f := range meta.Fields {
		if f.SoftDelete {
			return expr.Eq(f.Column, false)
		}
	}
	return nil
}

// DeleteSoft 按条件软删除（把软删除标记列置为 true）。
func DeleteSoft(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any, exprs ...expr.Expr) (int64, error) {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return 0, err
	}
	var marker *metadata.FieldMeta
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
func RestoreSoft(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any, exprs ...expr.Expr) (int64, error) {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return 0, err
	}
	var marker *metadata.FieldMeta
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
func VersionedUpdate(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return 0, err
	}
	var versionField *metadata.FieldMeta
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
		args = append(args, internal.DerefValue(field))
	}
	sets = append(sets, fmt.Sprintf("%s = %s", d.Quote(versionField.Column), d.Placeholder(len(args)+1)))
	args = append(args, internal.ToInt64(currentVersion)+1)

	var where []string
	for _, f := range meta.PrimaryKeys {
		where = append(where, fmt.Sprintf("%s = %s", d.Quote(f.Column), d.Placeholder(len(args)+1)))
		args = append(args, internal.DerefValue(rv.FieldByName(f.Name)))
	}
	where = append(where, fmt.Sprintf("%s = %s", d.Quote(versionField.Column), d.Placeholder(len(args)+1)))
	args = append(args, currentVersion)

	sql := fmt.Sprintf("UPDATE %s SET %s WHERE %s",
		d.Quote(meta.Table), internal.JoinStrings(sets, ", "), internal.JoinStrings(where, " AND "))
	res, err := exec.ExecContext(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("gbatis: 乐观锁更新失败: %w", err)
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		fv.SetInt(internal.ToInt64(currentVersion) + 1)
	}
	return n, nil
}

// AutoFill 在插入前填充自动时间戳字段，返回实体。
func AutoFill(entity any, now time.Time) error {
	meta, err := metadata.MetaOf(entity)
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
		if fv.IsValid() && fv.CanSet() && internal.IsZeroValue(fv) {
			fv.Set(reflect.ValueOf(now))
		}
	}
	return nil
}

// MetaOf 返回实体元数据（委托给 metadata 包）。
func MetaOf(model any) (*metadata.ModelMeta, error) { return metadata.MetaOf(model) }

// shouldWriteOnUpdate 判断字段在更新时是否参与 SET。
//
// 策略语义（对齐 MyBatis-Plus 的 @TableField(updateStrategy=...)）：
//   - 未声明（默认）：总是更新，保持向后兼容
//   - not_null：零值不更新
//   - ignored / always：零值也更新
//
// 注意：默认与 MyBatis-Plus 不同。MP 默认 not_null（零值不更新），
// 而 gbatis 保留「总是更新」的历史行为，避免升级即破坏现有代码；
// 需要零值不更新时显式声明 updateStrategy:not_null。
func shouldWriteOnUpdate(f *metadata.FieldMeta, fv reflect.Value) bool {
	if f.UpdateStrategy == metadata.StrategyNotNull {
		return !internal.IsZeroValue(fv)
	}
	return true
}

// shouldWriteOnInsert 判断字段在插入时是否参与 INSERT。
//
// 策略语义与更新一致（对齐 MyBatis-Plus 的 @TableField(insertStrategy=...)）：
// 未声明时总是插入（保持向后兼容），声明 not_null 时零值不插入。
func shouldWriteOnInsert(f *metadata.FieldMeta, fv reflect.Value) bool {
	if f.InsertStrategy == metadata.StrategyNotNull {
		return !internal.IsZeroValue(fv)
	}
	return true
}

// convertForDB 把字段值转换成可写入数据库的值。
//
// 若转换器实现了 EntityTypeHandler，则把整个实体传给它，
// 以支持「一个字段依赖另一个字段」的场景（如加密字段的盲索引）。
func convertForDB(f *metadata.FieldMeta, v any, entity any) (any, error) {
	if f.TypeHandler == nil {
		return v, nil
	}
	if eh, ok := f.TypeHandler.(metadata.EntityTypeHandler); ok {
		converted, err := eh.ToDBEntity(v, entity, f.HandlerParam)
		if err != nil {
			return nil, fmt.Errorf("gbatis: 字段 %s 转换失败: %w", f.Name, err)
		}
		return converted, nil
	}
	converted, err := f.TypeHandler.ToDB(v)
	if err != nil {
		return nil, fmt.Errorf("gbatis: 字段 %s 转换失败: %w", f.Name, err)
	}
	return converted, nil
}
