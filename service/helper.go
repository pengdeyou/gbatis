package service

import (
	"context"
	"fmt"
	"reflect"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/orm"
)

// eqExpr 构造等值条件。
func eqExpr(column string, value any) expr.Expr { return expr.Eq(column, value) }

// ormSave 插入或更新。
func ormSave(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	return orm.Save(ctx, exec, d, entity)
}

// ormBatchInsert 批量插入。
func ormBatchInsert(ctx context.Context, exec engine.Executor, d dialect.Dialect, entities any) (int64, error) {
	return orm.BatchInsert(ctx, exec, d, entities)
}

// ormUpdate 按主键更新。
func ormUpdate(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	return orm.Update(ctx, exec, d, entity)
}

// ormDeleteWhere 按条件删除。
func ormDeleteWhere(ctx context.Context, exec engine.Executor, d dialect.Dialect, table string, conds ...expr.Expr) (int64, error) {
	return orm.DeleteWhere(ctx, exec, d, table, conds...)
}

// ormDeleteLogicBy 按主键逻辑删除。
func ormDeleteLogicBy(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	return orm.DeleteLogicBy(ctx, exec, d, entity)
}

// ormDeleteLogicWhere 按条件逻辑删除。
func ormDeleteLogicWhere(ctx context.Context, exec engine.Executor, d dialect.Dialect, table string, conds ...expr.Expr) (int64, error) {
	return orm.DeleteLogicWhere(ctx, exec, d, table, conds...)
}

// ormRestoreLogicBy 按主键恢复。
func ormRestoreLogicBy(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	return orm.RestoreLogicBy(ctx, exec, d, entity)
}

// ormPhysicalDeleteBy 按主键物理删除。
func ormPhysicalDeleteBy(ctx context.Context, exec engine.Executor, d dialect.Dialect, entity any) (int64, error) {
	return orm.PhysicalDeleteBy(ctx, exec, d, entity)
}

// fieldValue 是实体的一个待更新字段。
type fieldValue struct {
	column string
	value  any
}

// nonZeroFields 提取实体的非零字段（MyBatis-Plus 的 updateById 语义）。
func nonZeroFields(entity any) ([]fieldValue, error) {
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil, fmt.Errorf("gbatis: 实体不能为 nil")
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil, fmt.Errorf("gbatis: 实体必须是结构体指针")
	}

	// 借助 orm 的元数据解析，保证列名与 tag 一致
	meta, err := orm.MetaOf(entity)
	if err != nil {
		return nil, err
	}

	var out []fieldValue
	for _, f := range meta.Fields {
		if f.PrimaryKey {
			continue // 主键不作为更新列
		}
		fv := rv.FieldByName(f.Name)
		if !fv.IsValid() {
			continue
		}
		if internal.IsZeroValue(fv) {
			continue // 零值不更新（MyBatis-Plus 默认策略）
		}
		out = append(out, fieldValue{column: f.Column, value: internal.DerefValue(fv)})
	}
	return out, nil
}
