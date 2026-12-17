package query

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// Preload 声明需要预加载的关联字段，支持 "Orders" 或 "Orders.Items" 这样的嵌套写法。
//
//	q := gbatis.NewQuery[User]().Preload("Orders").Preload("Profile")
func (q *Query[T]) Preload(paths ...string) *Query[T] {
	q.preloads = append(q.preloads, paths...)
	return q
}

// preloadPaths 是预加载路径的内部表示。
type preloadPath struct {
	segments []string // ["Orders", "Items"]
}

// splitPreloadPaths 把 "Orders.Items" 拆成段。
func splitPreloadPaths(paths []string) []preloadPath {
	out := make([]preloadPath, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, preloadPath{segments: strings.Split(p, ".")})
	}
	return out
}

// preloadAll 按声明顺序执行预加载。
func (q *Query[T]) preloadAll(ctx context.Context, exec engine.Executor, items []T) error {
	if len(items) == 0 {
		return nil
	}
	meta := q.lockModel
	if meta == nil {
		return nil
	}
	for _, path := range splitPreloadPaths(q.preloads) {
		if err := q.preloadOne(ctx, exec, meta, items, path.segments); err != nil {
			return err
		}
	}
	return nil
}

// preloadOne 执行单条预加载路径。
func (q *Query[T]) preloadOne(ctx context.Context, exec engine.Executor, meta *metadata.ModelMeta, items []T, segments []string) error {
	rel := meta.Relation(segments[0])
	if rel == nil {
		return fmt.Errorf("gbatis: 实体 %s 没有关联字段 %s", meta.Type.Name(), segments[0])
	}
	targetMeta, err := metadata.MetaOf(reflect.New(rel.TargetElem()).Interface())
	if err != nil {
		return err
	}
	if err := metadata.ResolveRelationKeys(rel, meta, targetMeta); err != nil {
		return err
	}

	// 收集主表主键值
	ownerKeys, err := collectOwnerKeys(meta, items, rel)
	if err != nil {
		return err
	}
	if len(ownerKeys) == 0 {
		return nil
	}

	switch rel.Kind {
	case metadata.BelongsTo:
		return q.preloadBelongsTo(ctx, exec, meta, targetMeta, rel, items, ownerKeys, segments)
	case metadata.HasOne, metadata.HasMany:
		return q.preloadHasMany(ctx, exec, meta, targetMeta, rel, items, ownerKeys, segments)
	case metadata.ManyToMany:
		return q.preloadManyToMany(ctx, exec, meta, targetMeta, rel, items, ownerKeys, segments)
	default:
		return fmt.Errorf("gbatis: 不支持的关联类型 %s", rel.Kind)
	}
}

// collectOwnerKeys 收集主表用于关联的主键值。
func collectOwnerKeys(meta *metadata.ModelMeta, items any, rel *metadata.Relation) ([]any, error) {
	rv := reflect.ValueOf(items)
	if rv.Kind() != reflect.Slice {
		return nil, fmt.Errorf("gbatis: 预加载要求切片类型")
	}
	if len(meta.PrimaryKeys) == 0 {
		return nil, fmt.Errorf("gbatis: 实体 %s 没有主键，无法预加载", meta.Type.Name())
	}
	pk := meta.PrimaryKeys[0]
	seen := map[any]bool{}
	var keys []any
	for i := 0; i < rv.Len(); i++ {
		elem := internal.Indirect(rv.Index(i))
		fv := elem.FieldByName(pk.Name)
		if !fv.IsValid() {
			return nil, fmt.Errorf("gbatis: 实体 %s 的主键字段不可访问", meta.Type.Name())
		}
		v := internal.DerefValue(fv)
		if v == nil {
			continue
		}
		if !seen[v] {
			seen[v] = true
			keys = append(keys, v)
		}
	}
	return keys, nil
}

// preloadHasMany / preloadHasOne 预加载目标表数据（外键在目标表）。
func (q *Query[T]) preloadHasMany(ctx context.Context, exec engine.Executor, meta, targetMeta *metadata.ModelMeta,
	rel *metadata.Relation, items []T, ownerKeys []any, segments []string) error {

	d := q.dialect
	if d == nil {
		d = dialect.MySQLDialect{}
	}
	// 目标表查询：外键 IN 主键集合
	sub := NewRawQuery(targetMeta, d)
	sub.Where(expr.In(rel.ForeignKey, ownerKeys...))
	targets, err := sub.FindAll(ctx, exec)
	if err != nil {
		return err
	}

	// 按外键值分组
	grouped := map[any][]reflect.Value{}
	fkField := targetMeta.Field(rel.ForeignKey)
	for _, tv := range targets {
		fv := tv.Elem().FieldByName(fkField.Name)
		key := internal.NormalizeKey(internal.DerefValue(fv))
		grouped[key] = append(grouped[key], tv)
	}

	// 填充到主表
	rv := reflect.ValueOf(items)
	pk := meta.PrimaryKeys[0]
	// nestedTargets 收集真正落在用户切片里的元素副本（后续嵌套预加载要改这些副本）
	var nestedTargets []reflect.Value
	for i := 0; i < rv.Len(); i++ {
		elem := internal.Indirect(rv.Index(i))
		key := internal.NormalizeKey(internal.DerefValue(elem.FieldByName(pk.Name)))
		matched := grouped[key]

		fv := elem.FieldByName(rel.FieldName)
		if !fv.IsValid() || !fv.CanSet() {
			continue
		}
		switch fv.Kind() {
		case reflect.Slice:
			slice := reflect.MakeSlice(fv.Type(), 0, len(matched))
			for _, m := range matched {
				slice = reflect.Append(slice, m.Elem())
			}
			fv.Set(slice)
			for j := 0; j < slice.Len(); j++ {
				nestedTargets = append(nestedTargets, slice.Index(j))
			}
		case reflect.Ptr:
			if len(matched) > 0 {
				ptr := reflect.New(fv.Type().Elem())
				ptr.Elem().Set(matched[0].Elem())
				fv.Set(ptr)
				nestedTargets = append(nestedTargets, ptr.Elem())
			} else {
				fv.Set(reflect.Zero(fv.Type()))
			}
		default:
			if len(matched) > 0 {
				fv.Set(matched[0].Elem())
				nestedTargets = append(nestedTargets, fv)
			} else {
				fv.Set(reflect.Zero(fv.Type()))
			}
		}
	}

	// 嵌套预加载：继续加载关联对象自身的关联（宿主切换为目标实体）
	if len(segments) > 1 {
		if err := preloadNested(ctx, exec, d, targetMeta, nestedTargets, segments[1:]); err != nil {
			return err
		}
	}
	return nil
}

// matched2slice 把分组结果拍平成切片，供嵌套预加载使用。
func matched2slice(grouped map[any][]reflect.Value) []reflect.Value {
	out := make([]reflect.Value, 0)
	for _, vs := range grouped {
		out = append(out, vs...)
	}
	return out
}

// preloadBelongsTo 预加载多对一关联（外键在当前表）。
func (q *Query[T]) preloadBelongsTo(ctx context.Context, exec engine.Executor, meta, targetMeta *metadata.ModelMeta,
	rel *metadata.Relation, items []T, ownerKeys []any, segments []string) error {

	d := q.dialect
	if d == nil {
		d = dialect.MySQLDialect{}
	}
	// 当前表外键值 → 目标表主键
	fkCol := rel.ForeignKey
	fkField := meta.Field(fkCol)
	if fkField == nil {
		return fmt.Errorf("gbatis: 实体 %s 找不到外键列 %s", meta.Type.Name(), fkCol)
	}

	// 收集外键值
	rv := reflect.ValueOf(items)
	var fkValues []any
	seen := map[any]bool{}
	for i := 0; i < rv.Len(); i++ {
		elem := internal.Indirect(rv.Index(i))
		v := internal.DerefValue(elem.FieldByName(fkField.Name))
		if v == nil {
			continue
		}
		if !seen[v] {
			seen[v] = true
			fkValues = append(fkValues, v)
		}
	}
	if len(fkValues) == 0 {
		return nil
	}

	sub := NewRawQuery(targetMeta, d)
	sub.Where(expr.In(rel.TargetKey, fkValues...))
	targets, err := sub.FindAll(ctx, exec)
	if err != nil {
		return err
	}

	// 目标主键 → 目标对象
	pkField := targetMeta.Field(rel.TargetKey)
	byKey := map[any]reflect.Value{}
	for _, tv := range targets {
		key := internal.NormalizeKey(internal.DerefValue(tv.Elem().FieldByName(pkField.Name)))
		byKey[key] = tv
	}

	// 填充
	for i := 0; i < rv.Len(); i++ {
		elem := rv.Index(i)
		for elem.Kind() == reflect.Ptr {
			elem = elem.Elem()
		}
		fv := elem.FieldByName(rel.FieldName)
		if !fv.IsValid() || !fv.CanSet() {
			continue
		}
		key := internal.NormalizeKey(internal.DerefValue(elem.FieldByName(fkField.Name)))
		if tv, ok := byKey[key]; ok {
			if fv.Kind() == reflect.Ptr {
				ptr := reflect.New(fv.Type().Elem())
				ptr.Elem().Set(tv.Elem())
				fv.Set(ptr)
			} else {
				fv.Set(tv.Elem())
			}
		} else {
			fv.Set(reflect.Zero(fv.Type()))
		}
	}
	return nil
}

// preloadManyToMany 预加载多对多关联（中间表）。
func (q *Query[T]) preloadManyToMany(ctx context.Context, exec engine.Executor, meta, targetMeta *metadata.ModelMeta,
	rel *metadata.Relation, items []T, ownerKeys []any, segments []string) error {

	d := q.dialect
	if d == nil {
		d = dialect.MySQLDialect{}
	}
	if rel.JoinTable == "" {
		return fmt.Errorf("gbatis: 多对多关联 %s.%s 未指定 joinTable", meta.Type.Name(), rel.FieldName)
	}
	joinFK := rel.JoinForeignKey
	joinTK := rel.JoinTargetKey
	if joinFK == "" {
		joinFK = rel.FieldName + "_id"
	}
	if joinTK == "" {
		joinTK = rel.TargetKey
	}

	// 1) 查中间表
	sql := fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s IN (%s)",
		d.Quote(joinFK), d.Quote(joinTK), d.Quote(rel.JoinTable),
		d.Quote(joinFK), placeholderList(d, len(ownerKeys)))
	rows, err := exec.QueryContext(ctx, sql, ownerKeys...)
	if err != nil {
		return fmt.Errorf("gbatis: 查询中间表 %s 失败: %w", rel.JoinTable, err)
	}
	defer rows.Close()

	pairs := map[any][]any{}
	var targetKeys []any
	seen := map[any]bool{}
	for rows.Next() {
		var fkVal, tkVal any
		if err := rows.Scan(&fkVal, &tkVal); err != nil {
			return fmt.Errorf("gbatis: 扫描中间表失败: %w", err)
		}
		fkVal = internal.NormalizeKey(fkVal)
		tkVal = internal.NormalizeKey(tkVal)
		pairs[fkVal] = append(pairs[fkVal], tkVal)
		if !seen[tkVal] {
			seen[tkVal] = true
			targetKeys = append(targetKeys, tkVal)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("gbatis: 读取中间表失败: %w", err)
	}
	if len(targetKeys) == 0 {
		return nil
	}

	// 2) 查目标表
	sub := NewRawQuery(targetMeta, d)
	sub.Where(expr.In(rel.TargetKey, targetKeys...))
	targets, err := sub.FindAll(ctx, exec)
	if err != nil {
		return err
	}
	pkField := targetMeta.Field(rel.TargetKey)
	byKey := map[any]reflect.Value{}
	for _, tv := range targets {
		key := internal.NormalizeKey(internal.DerefValue(tv.Elem().FieldByName(pkField.Name)))
		byKey[key] = tv
	}

	// 3) 填充
	rv := reflect.ValueOf(items)
	pk := meta.PrimaryKeys[0]
	for i := 0; i < rv.Len(); i++ {
		elem := internal.Indirect(rv.Index(i))
		key := internal.NormalizeKey(internal.DerefValue(elem.FieldByName(pk.Name)))
		fv := elem.FieldByName(rel.FieldName)
		if !fv.IsValid() || !fv.CanSet() {
			continue
		}
		slice := reflect.MakeSlice(fv.Type(), 0, len(pairs[key]))
		for _, tk := range pairs[key] {
			if tv, ok := byKey[tk]; ok {
				slice = reflect.Append(slice, tv.Elem())
			}
		}
		fv.Set(slice)
	}
	return nil
}

// preloadNested 对已加载的关联对象继续预加载其自身关联。
// ownerMeta 是 targets 所属实体的元数据。
func preloadNested(ctx context.Context, exec engine.Executor, d dialect.Dialect, ownerMeta *metadata.ModelMeta, targets []reflect.Value, segments []string) error {
	if len(targets) == 0 {
		return nil
	}
	meta := ownerMeta
	rel := meta.Relation(segments[0])
	if rel == nil {
		return fmt.Errorf("gbatis: 实体 %s 没有关联字段 %s", meta.Type.Name(), segments[0])
	}
	targetMeta, err := metadata.MetaOf(reflect.New(rel.TargetElem()).Interface())
	if err != nil {
		return err
	}
	if err := metadata.ResolveRelationKeys(rel, meta, targetMeta); err != nil {
		return err
	}

	// 关联对象在 slice 中已是具体值，转成通用切片继续处理
	items := make([]any, 0, len(targets))
	for _, tv := range targets {
		items = append(items, tv.Interface())
	}
	ownerKeys, err := collectOwnerKeys(meta, items, rel)
	if err != nil {
		return err
	}
	if len(ownerKeys) == 0 {
		return nil
	}

	sub := NewRawQuery(targetMeta, d)
	switch rel.Kind {
	case metadata.BelongsTo, metadata.HasOne, metadata.HasMany:
		sub.Where(expr.In(rel.ForeignKey, ownerKeys...))
	default:
		return nil
	}
	children, err := sub.FindAll(ctx, exec)
	if err != nil {
		return err
	}
	fkField := targetMeta.Field(rel.ForeignKey)
	grouped := map[any][]reflect.Value{}
	for _, cv := range children {
		key := internal.NormalizeKey(internal.DerefValue(cv.Elem().FieldByName(fkField.Name)))
		grouped[key] = append(grouped[key], cv)
	}

	pk := meta.PrimaryKeys[0]
	for _, tv := range targets {
		elem := internal.Indirect(tv)
		key := internal.NormalizeKey(internal.DerefValue(elem.FieldByName(pk.Name)))
		matched := grouped[key]
		fv := elem.FieldByName(rel.FieldName)
		if !fv.IsValid() || !fv.CanSet() {
			continue
		}
		switch fv.Kind() {
		case reflect.Slice:
			slice := reflect.MakeSlice(fv.Type(), 0, len(matched))
			for _, m := range matched {
				slice = reflect.Append(slice, m.Elem())
			}
			fv.Set(slice)
		case reflect.Ptr:
			if len(matched) > 0 {
				ptr := reflect.New(fv.Type().Elem())
				ptr.Elem().Set(matched[0].Elem())
				fv.Set(ptr)
			}
		default:
			if len(matched) > 0 {
				fv.Set(matched[0].Elem())
			}
		}
	}

	if len(segments) > 1 {
		return preloadNested(ctx, exec, d, targetMeta, matched2slice(grouped), segments[1:])
	}
	return nil
}

// placeholderList 生成 ?, ?, ? 形式的占位符列表。
func placeholderList(d dialect.Dialect, n int) string {
	ph := make([]string, n)
	for i := 0; i < n; i++ {
		ph[i] = d.Placeholder(i + 1)
	}
	return strings.Join(ph, ", ")
}

// softDeleteExpr 返回软删除过滤条件。
func softDeleteExpr(meta *metadata.ModelMeta) expr.Expr {
	f := meta.SoftDeleteField()
	if f == nil {
		return nil
	}
	return expr.Eq(f.Column, false)
}
