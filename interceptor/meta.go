package interceptor

import (
	"context"
	"fmt"
	"reflect"

	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// MetaHandler 是自动填充处理器（对齐 MyBatis-Plus MetaObjectHandler）。
//
// 用于填充实体中无法由数据库生成的字段：创建人、更新时间、租户 ID 等。
//
//	gbatis.SetMetaHandler(gbatis.MetaHandlerFunc{
//	    InsertFill: func(ctx context.Context, meta *gbatis.ModelMeta, entity any) error {
//	        // 填 created_by / created_at
//	        return nil
//	    },
//	    UpdateFill: func(ctx context.Context, meta *gbatis.ModelMeta, entity any) error {
//	        // 填 updated_by / updated_at
//	        return nil
//	    },
//	})
type MetaHandler interface {
	// InsertFill 在插入前填充字段。
	InsertFill(ctx context.Context, meta *metadata.ModelMeta, entity any) error
	// UpdateFill 在更新前填充字段。
	UpdateFill(ctx context.Context, meta *metadata.ModelMeta, entity any) error
}

// FieldMetaHandler 是按字段粒度回调的 MetaHandler。
//
// 实现该接口后，框架会逐个调用声明了 fill 策略的字段，
// handler 只需按字段名判断要填什么 —— 与 MyBatis-Plus 的
// strictInsertFill / strictUpdateFill 语义一致。
type FieldMetaHandler interface {
	MetaHandler
	// FieldInsertFill 插入时填充单个字段（仅对 fill 含 insert 的字段调用）。
	FieldInsertFill(ctx context.Context, meta *metadata.ModelMeta, field *metadata.FieldMeta, entity any) error
	// FieldUpdateFill 更新时填充单个字段（仅对 fill 含 update 的字段调用）。
	FieldUpdateFill(ctx context.Context, meta *metadata.ModelMeta, field *metadata.FieldMeta, entity any) error
}

// MetaHandlerFunc 是以函数实现的 MetaHandler。
type MetaHandlerFunc struct {
	// InsertFillFunc 插入前填充逻辑。
	InsertFillFunc func(ctx context.Context, meta *metadata.ModelMeta, entity any) error
	// UpdateFillFunc 更新前填充逻辑。
	UpdateFillFunc func(ctx context.Context, meta *metadata.ModelMeta, entity any) error
	// FieldInsertFillFunc 插入时按字段填充逻辑（可选）。
	FieldInsertFillFunc func(ctx context.Context, meta *metadata.ModelMeta, field *metadata.FieldMeta, entity any) error
	// FieldUpdateFillFunc 更新时按字段填充逻辑（可选）。
	FieldUpdateFillFunc func(ctx context.Context, meta *metadata.ModelMeta, field *metadata.FieldMeta, entity any) error
}

// FieldInsertFill 调用 FieldInsertFillFunc。
func (h MetaHandlerFunc) FieldInsertFill(ctx context.Context, meta *metadata.ModelMeta, field *metadata.FieldMeta, entity any) error {
	if h.FieldInsertFillFunc == nil {
		return nil
	}
	return h.FieldInsertFillFunc(ctx, meta, field, entity)
}

// FieldUpdateFill 调用 FieldUpdateFillFunc。
func (h MetaHandlerFunc) FieldUpdateFill(ctx context.Context, meta *metadata.ModelMeta, field *metadata.FieldMeta, entity any) error {
	if h.FieldUpdateFillFunc == nil {
		return nil
	}
	return h.FieldUpdateFillFunc(ctx, meta, field, entity)
}

// InsertFill 调用 InsertFillFunc。
func (h MetaHandlerFunc) InsertFill(ctx context.Context, meta *metadata.ModelMeta, entity any) error {
	if h.InsertFillFunc == nil {
		return nil
	}
	return h.InsertFillFunc(ctx, meta, entity)
}

// UpdateFill 调用 UpdateFillFunc。
func (h MetaHandlerFunc) UpdateFill(ctx context.Context, meta *metadata.ModelMeta, entity any) error {
	if h.UpdateFillFunc == nil {
		return nil
	}
	return h.UpdateFillFunc(ctx, meta, entity)
}

// 全局 MetaHandler（进程内共享）。
var (
	globalMetaHandler     MetaHandler
	globalMetaHandlerOnce bool
)

// SetMetaHandler 设置全局 MetaHandler。
func SetMetaHandler(h MetaHandler) {
	globalMetaHandler = h
	globalMetaHandlerOnce = true
}

// GetMetaHandler 返回全局 MetaHandler。
func GetMetaHandler() MetaHandler {
	return globalMetaHandler
}

// ApplyInsertFill 调用全局 MetaHandler 的插入填充逻辑。
//
// 若 handler 实现了 FieldMetaHandler，则先逐字段回调
// （仅对声明了 fill:insert / fill:insert_update 的字段），
// 再调用整体的 InsertFill。
func ApplyInsertFill(ctx context.Context, meta *metadata.ModelMeta, entity any) error {
	if !globalMetaHandlerOnce || globalMetaHandler == nil {
		return nil
	}
	if fh, ok := globalMetaHandler.(FieldMetaHandler); ok {
		for _, f := range meta.Fields {
			if f.FillStrategy != metadata.FillInsert && f.FillStrategy != metadata.FillInsertUpdate {
				continue
			}
			if err := fh.FieldInsertFill(ctx, meta, f, entity); err != nil {
				return err
			}
		}
	}
	return globalMetaHandler.InsertFill(ctx, meta, entity)
}

// ApplyUpdateFill 调用全局 MetaHandler 的更新填充逻辑。
//
// 若 handler 实现了 FieldMetaHandler，则先逐字段回调
// （仅对声明了 fill:update / fill:insert_update 的字段）。
func ApplyUpdateFill(ctx context.Context, meta *metadata.ModelMeta, entity any) error {
	if !globalMetaHandlerOnce || globalMetaHandler == nil {
		return nil
	}
	if fh, ok := globalMetaHandler.(FieldMetaHandler); ok {
		for _, f := range meta.Fields {
			if f.FillStrategy != metadata.FillUpdate && f.FillStrategy != metadata.FillInsertUpdate {
				continue
			}
			if err := fh.FieldUpdateFill(ctx, meta, f, entity); err != nil {
				return err
			}
		}
	}
	return globalMetaHandler.UpdateFill(ctx, meta, entity)
}

// FillField 按列名给实体字段赋值（供 MetaHandler 使用）。
//
//	gbatis.FillField(entity, "created_by", "admin")
func FillField(entity any, column string, value any) error {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return err
	}
	f := meta.Field(column)
	if f == nil {
		return fmt.Errorf("gbatis: 实体 %s 没有列 %s", meta.Type.Name(), column)
	}
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return fmt.Errorf("gbatis: 实体不能为 nil")
		}
		rv = rv.Elem()
	}
	fv := rv.FieldByName(f.Name)
	if !fv.IsValid() || !fv.CanSet() {
		return fmt.Errorf("gbatis: 字段 %s 不可写", f.Name)
	}
	assignValue(fv, value)
	return nil
}

// FillFields 按列名批量赋值。
func FillFields(entity any, values map[string]any) error {
	for column, value := range values {
		if err := FillField(entity, column, value); err != nil {
			return err
		}
	}
	return nil
}

// assignValue 给字段赋值（处理类型兼容）。
func assignValue(dst reflect.Value, value any) {
	if value == nil {
		dst.Set(reflect.Zero(dst.Type()))
		return
	}
	vv := reflect.ValueOf(value)
	if vv.Type().AssignableTo(dst.Type()) {
		dst.Set(vv)
		return
	}
	if vv.Type().ConvertibleTo(dst.Type()) {
		dst.Set(vv.Convert(dst.Type()))
		return
	}
	if dst.Kind() == reflect.String {
		dst.SetString(fmt.Sprintf("%v", value))
		return
	}
	if dst.Kind() >= reflect.Int && dst.Kind() <= reflect.Int64 {
		dst.SetInt(internal.ToInt64(value))
		return
	}
}
