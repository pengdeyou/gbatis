package orm

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// SaveOrUpdateBatch 批量保存：主键为空走 INSERT，主键非空且记录存在走 UPDATE，不存在走 INSERT
// （对齐 MyBatis-Plus 的 saveOrUpdateBatch）。
//
// 不同数据库的 upsert 语法差异较大，本实现采用**查在先、更新在后**的策略，
// 保证跨数据库行为一致：
//  1. 按主键批量查询已存在的记录
//  2. 已存在的批量 UPDATE，不存在的批量 INSERT
func SaveOrUpdateBatch(ctx context.Context, exec engine.Executor, d dialect.Dialect, entities any) (int64, error) {
	rv := reflect.ValueOf(entities)
	for rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice {
		return 0, fmt.Errorf("gbatis: 批量保存要求切片类型，得到 %s", rv.Kind())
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
		return 0, fmt.Errorf("gbatis: 实体 %s 没有主键，无法批量保存", meta.Type.Name())
	}

	// 收集主键值
	var ids []any
	seen := map[any]bool{}
	for i := 0; i < rv.Len(); i++ {
		elem := internal.Indirect(rv.Index(i))
		pk := meta.PrimaryKeys[0]
		fv := elem.FieldByName(pk.Name)
		v := internal.DerefValue(fv)
		if v == nil || internal.IsZeroValue(fv) {
			continue
		}
		if !seen[v] {
			seen[v] = true
			ids = append(ids, v)
		}
	}

	// 查询已存在的记录
	existing := map[any]bool{}
	if len(ids) > 0 {
		sql, args := buildInQuery(d, meta, ids)
		rows, err := exec.QueryContext(ctx, sql, args...)
		if err != nil {
			return 0, fmt.Errorf("gbatis: 批量保存前查询失败: %w", err)
		}
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return 0, err
			}
			for i, c := range cols {
				if c == meta.PrimaryKeys[0].Column {
					existing[internal.NormalizeKey(vals[i])] = true
				}
			}
		}
		if err := rows.Err(); err != nil {
			return 0, err
		}
	}

	// 分流：已存在 → UPDATE；不存在 → INSERT
	// 记录原切片下标：直接用原指针操作，主键才能回填到调用方的切片
	var toUpdate, toInsert []int
	for i := 0; i < rv.Len(); i++ {
		elem := internal.Indirect(rv.Index(i))
		pk := meta.PrimaryKeys[0]
		fv := elem.FieldByName(pk.Name)
		v := internal.DerefValue(fv)
		if v != nil && !internal.IsZeroValue(fv) && existing[internal.NormalizeKey(v)] {
			toUpdate = append(toUpdate, i)
		} else {
			toInsert = append(toInsert, i)
		}
	}

	var total int64
	for _, i := range toUpdate {
		n, err := Update(ctx, exec, d, rv.Index(i).Interface())
		if err != nil {
			return total, err
		}
		total += n
	}
	// 逐条插入以回填自增主键（多值 INSERT 无法逐行取回自增 ID）
	for _, i := range toInsert {
		n, err := Insert(ctx, exec, d, rv.Index(i).Interface())
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// buildInQuery 构造按主键批量查询的 SQL。
func buildInQuery(d dialect.Dialect, meta *metadata.ModelMeta, ids []any) (string, []any) {
	ph := make([]string, len(ids))
	for i := range ids {
		ph[i] = d.Placeholder(i + 1)
	}
	sql := fmt.Sprintf("SELECT %s FROM %s WHERE %s IN (%s)",
		d.Quote(meta.PrimaryKeys[0].Column), d.Quote(meta.Table),
		d.Quote(meta.PrimaryKeys[0].Column), strings.Join(ph, ", "))
	return sql, ids
}
