package sharding

import (
	"context"
	"fmt"
	"reflect"

	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/interceptor"
	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/metadata"
	"gitee.com/gbatis/gbatis/v2/orm"
)

// Insert 插入实体，按分片键路由到目标分片。
func Insert(ctx context.Context, s *Sharding, entity any) (int64, error) {
	meta, err := metaOfEntity(entity)
	if err != nil {
		return 0, err
	}
	t, ok := s.Config.Table(meta.Table)
	if !ok {
		return orm.Insert(ctx, s.Exec, s.Dialect, entity)
	}
	idx, err := routeOfEntity(t, meta, entity)
	if err != nil {
		return 0, err
	}
	return orm.Insert(ctx, s.executorFor(t, idx), s.Dialect, entity)
}

// Save 保存实体：主键全为零值走插入，否则走更新。
func Save(ctx context.Context, s *Sharding, entity any) (int64, error) {
	meta, err := metaOfEntity(entity)
	if err != nil {
		return 0, err
	}
	if _, ok := s.Config.Table(meta.Table); !ok {
		return orm.Save(ctx, s.Exec, s.Dialect, entity)
	}
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return 0, fmt.Errorf("gbatis: 保存的实体不能为 nil")
		}
		rv = rv.Elem()
	}
	allZero := true
	for _, f := range meta.PrimaryKeys {
		fv := rv.FieldByName(f.Name)
		if fv.IsValid() && !internal.IsZeroValue(fv) {
			allZero = false
			break
		}
	}
	if allZero {
		return Insert(ctx, s, entity)
	}
	return Update(ctx, s, entity)
}

// Update 按主键更新实体，按分片键路由到目标分片。
func Update(ctx context.Context, s *Sharding, entity any) (int64, error) {
	meta, err := metaOfEntity(entity)
	if err != nil {
		return 0, err
	}
	t, ok := s.Config.Table(meta.Table)
	if !ok {
		return orm.Update(ctx, s.Exec, s.Dialect, entity)
	}
	idx, err := routeOfEntity(t, meta, entity)
	if err != nil {
		return 0, err
	}
	return orm.Update(ctx, s.executorFor(t, idx), s.Dialect, entity)
}

// DeleteBy 按主键删除实体，按分片键路由到目标分片。
func DeleteBy(ctx context.Context, s *Sharding, entity any) (int64, error) {
	meta, err := metaOfEntity(entity)
	if err != nil {
		return 0, err
	}
	t, ok := s.Config.Table(meta.Table)
	if !ok {
		return orm.DeleteBy(ctx, s.Exec, s.Dialect, entity)
	}
	idx, err := routeOfEntity(t, meta, entity)
	if err != nil {
		return 0, err
	}
	return orm.DeleteBy(ctx, s.executorFor(t, idx), s.Dialect, entity)
}

// BatchInsert 批量插入，按分片键分组后逐分片写入。
func BatchInsert(ctx context.Context, s *Sharding, entities any) (int64, error) {
	rv := reflect.ValueOf(entities)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return 0, fmt.Errorf("gbatis: 批量插入的实体不能为 nil")
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return 0, fmt.Errorf("gbatis: 批量插入需要切片或数组")
	}
	if rv.Len() == 0 {
		return 0, nil
	}
	meta, err := metadata.MetaOf(reflect.New(rv.Type().Elem()).Interface())
	if err != nil {
		return 0, err
	}
	t, ok := s.Config.Table(meta.Table)
	if !ok {
		return orm.BatchInsert(ctx, s.Exec, s.Dialect, entities)
	}

	// 按分片分组
	groups := make(map[int][]reflect.Value)
	order := make([]int, 0, t.Count)
	for i := 0; i < rv.Len(); i++ {
		item := rv.Index(i)
		ptr := item
		if item.Kind() != reflect.Ptr {
			p := reflect.New(item.Type())
			p.Elem().Set(item)
			ptr = p
		}
		idx, err := routeOfEntity(t, meta, ptr.Interface())
		if err != nil {
			return 0, err
		}
		if _, seen := groups[idx]; !seen {
			order = append(order, idx)
		}
		groups[idx] = append(groups[idx], item)
	}

	var total int64
	for _, idx := range order {
		list := reflect.MakeSlice(rv.Type(), 0, len(groups[idx]))
		for _, item := range groups[idx] {
			list = reflect.Append(list, item)
		}
		n, err := orm.BatchInsert(ctx, s.executorFor(t, idx), s.Dialect, list.Interface())
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// Get 按主键读取单条。分片键即主键时只查一个分片，否则广播后取第一条。
func Get[T any](ctx context.Context, s *Sharding, id any) (*T, bool, error) {
	meta, err := metadata.MetaOf(new(T))
	if err != nil {
		return nil, false, err
	}
	t, ok := s.Config.Table(meta.Table)
	if !ok {
		return orm.Get[T](ctx, s.Exec, s.Dialect, id)
	}
	// 分片键是主键之一 → 直接路由
	if t.KeyColumn != "" {
		for _, f := range meta.PrimaryKeys {
			if f.Column == t.KeyColumn {
				idx, ok := t.route(id)
				if !ok {
					return nil, false, fmt.Errorf("gbatis: 分片键 %v 无法路由到分片", id)
				}
				return orm.Get[T](ctx, s.executorFor(t, idx), s.Dialect, id)
			}
		}
	}
	// 广播查询
	for i := 0; i < t.Count; i++ {
		item, found, err := orm.Get[T](ctx, s.executorFor(t, i), s.Dialect, id)
		if err != nil {
			return nil, false, err
		}
		if found {
			return item, true, nil
		}
	}
	return nil, false, nil
}

// FindBy 按条件查询。条件带分片键时只查命中的分片，否则广播全部分片并合并。
func FindBy[T any](ctx context.Context, s *Sharding, exprs ...expr.Expr) ([]T, error) {
	meta, err := metadata.MetaOf(new(T))
	if err != nil {
		return nil, err
	}
	t, ok := s.Config.Table(meta.Table)
	if !ok {
		return orm.FindBy[T](ctx, s.Exec, s.Dialect, exprs...)
	}
	if shards, routed := shardsFromExprs(t, exprs); routed {
		var out []T
		for _, idx := range shards {
			list, err := orm.FindBy[T](ctx, s.executorFor(t, idx), s.Dialect, exprs...)
			if err != nil {
				return nil, err
			}
			out = append(out, list...)
		}
		return out, nil
	}
	// 广播
	var out []T
	for i := 0; i < t.Count; i++ {
		list, err := orm.FindBy[T](ctx, s.executorFor(t, i), s.Dialect, exprs...)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	return out, nil
}

// FindOneBy 按条件查询单条。
func FindOneBy[T any](ctx context.Context, s *Sharding, exprs ...expr.Expr) (*T, bool, error) {
	list, err := FindBy[T](ctx, s, exprs...)
	if err != nil {
		return nil, false, err
	}
	if len(list) == 0 {
		return nil, false, nil
	}
	item := list[0]
	return &item, true, nil
}

// CountBy 统计符合条件的行数（广播时为各分片之和）。
func CountBy[T any](ctx context.Context, s *Sharding, exprs ...expr.Expr) (int64, error) {
	meta, err := metadata.MetaOf(new(T))
	if err != nil {
		return 0, err
	}
	t, ok := s.Config.Table(meta.Table)
	if !ok {
		return orm.CountBy[T](ctx, s.Exec, s.Dialect, exprs...)
	}
	if shards, routed := shardsFromExprs(t, exprs); routed {
		var total int64
		for _, idx := range shards {
			n, err := orm.CountBy[T](ctx, s.executorFor(t, idx), s.Dialect, exprs...)
			if err != nil {
				return 0, err
			}
			total += n
		}
		return total, nil
	}
	var total int64
	for i := 0; i < t.Count; i++ {
		n, err := orm.CountBy[T](ctx, s.executorFor(t, i), s.Dialect, exprs...)
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

// UpdateWhere 条件更新。条件带分片键时只更新命中的分片，否则广播全部分片。
func UpdateWhere(ctx context.Context, s *Sharding, table string, values map[string]any, exprs ...expr.Expr) (int64, error) {
	t, ok := s.Config.Table(table)
	if !ok {
		return orm.UpdateWhere(ctx, s.Exec, s.Dialect, table, values, exprs...)
	}
	if shards, routed := shardsFromExprs(t, exprs); routed {
		var total int64
		for _, idx := range shards {
			n, err := orm.UpdateWhere(ctx, s.executorFor(t, idx), s.Dialect, t.Logical, values, exprs...)
			if err != nil {
				return total, err
			}
			total += n
		}
		return total, nil
	}
	// 广播：跨分片的全表更新是**有意的**，放行全表操作防护
	ctx = interceptor.WithFullTableAllowed(ctx)
	var total int64
	for i := 0; i < t.Count; i++ {
		n, err := orm.UpdateWhere(ctx, s.executorFor(t, i), s.Dialect, t.Logical, values, exprs...)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// DeleteWhere 条件删除。条件带分片键时只删除命中的分片，否则广播全部分片。
func DeleteWhere(ctx context.Context, s *Sharding, table string, exprs ...expr.Expr) (int64, error) {
	t, ok := s.Config.Table(table)
	if !ok {
		return orm.DeleteWhere(ctx, s.Exec, s.Dialect, table, exprs...)
	}
	if shards, routed := shardsFromExprs(t, exprs); routed {
		var total int64
		for _, idx := range shards {
			n, err := orm.DeleteWhere(ctx, s.executorFor(t, idx), s.Dialect, t.Logical, exprs...)
			if err != nil {
				return total, err
			}
			total += n
		}
		return total, nil
	}
	// 广播：跨分片的全表删除是**有意的**，放行全表操作防护
	ctx = interceptor.WithFullTableAllowed(ctx)
	var total int64
	for i := 0; i < t.Count; i++ {
		n, err := orm.DeleteWhere(ctx, s.executorFor(t, i), s.Dialect, t.Logical, exprs...)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// routeOfEntity 按实体中的分片键计算分片下标。
func routeOfEntity(t *Table, meta *metadata.ModelMeta, entity any) (int, error) {
	key, ok := shardKeyOf(meta, entity, t.KeyColumn)
	if !ok {
		return 0, errNoShardKey(t.Logical, t.KeyColumn)
	}
	idx, ok := t.route(key)
	if !ok {
		return 0, fmt.Errorf("gbatis: 分片键 %v 无法路由到分片（表 %s）", key, t.Logical)
	}
	return idx, nil
}
