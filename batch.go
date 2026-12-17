package gbatis

import (
	"fmt"
	"reflect"
	"strings"
)

// BatchInsert 批量插入实体，自动按数据库参数上限拆批。
//
//	affected, err := gbatis.BatchInsert(ctx, engine, d, users)
//
// 实现采用多值 INSERT：INSERT INTO t (a,b) VALUES (?,?),(?,?)...
// 单条语句的参数个数超过方言上限时自动拆成多条。
func BatchInsert(ctx Context, exec Executor, d Dialect, entities any) (int64, error) {
	rv := reflect.ValueOf(entities)
	if rv.Kind() != reflect.Ptr {
		return 0, fmt.Errorf("gbatis: 批量插入要求切片指针")
	}
	rv = rv.Elem()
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
	meta, err := MetaOf(reflect.New(elemType).Interface())
	if err != nil {
		return 0, err
	}

	// 取第一条的列与参数模板
	first := indirect(rv.Index(0))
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
			elem := indirect(rv.Index(i))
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
func buildInsertRow(meta *ModelMeta, elem reflect.Value, d Dialect) ([]string, []any, error) {
	// belongsTo 关联自动回填外键
	if err := fillRelationForeignKeys(meta, elem); err != nil {
		return nil, nil, err
	}
	var cols []string
	var values []any
	now := timeNow()
	for _, f := range meta.Fields {
		if f.AutoIncrement && f.PrimaryKey {
			continue
		}
		val := elem.FieldByName(f.Name)
		if !val.IsValid() {
			continue
		}
		if f.AutoCreateTime && isZeroValue(val) {
			val.Set(reflect.ValueOf(now))
		}
		if f.AutoUpdateTime && isZeroValue(val) {
			val.Set(reflect.ValueOf(now))
		}
		v := derefValue(val)
		if val.Kind() == reflect.Ptr && val.IsNil() {
			v = nil
		}
		// 唯一索引列零值写 NULL
		if f.UniqueIndex && isZeroValue(val) {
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
func BatchUpdate(ctx Context, exec Executor, d Dialect, entities any) (int64, error) {
	rv := reflect.ValueOf(entities)
	if rv.Kind() != reflect.Ptr {
		return 0, fmt.Errorf("gbatis: 批量更新要求切片指针")
	}
	rv = rv.Elem()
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
	meta, err := MetaOf(reflect.New(elemType).Interface())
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
		elem := indirect(rv.Index(i))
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
func BatchDeleteBy(ctx Context, exec Executor, d Dialect, entities any) (int64, error) {
	rv := reflect.ValueOf(entities)
	if rv.Kind() != reflect.Ptr {
		return 0, fmt.Errorf("gbatis: 批量删除要求切片指针")
	}
	rv = rv.Elem()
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
	meta, err := MetaOf(reflect.New(elemType).Interface())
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
		elem := indirect(rv.Index(i))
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

// beginTxIfPossible 当执行器是 Engine 时开启事务；已是 Tx 则直接返回 nil。
func beginTxIfPossible(ctx Context, exec Executor) (*Tx, error) {
	e, ok := exec.(*Engine)
	if !ok {
		return nil, nil
	}
	return e.Begin(ctx)
}
