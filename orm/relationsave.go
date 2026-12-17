package orm

import (
	"fmt"
	"reflect"

	"gitee.com/gbatis/gbatis/v2/internal"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// fillRelationForeignKeys 在插入/更新前，把 belongsTo 关联对象的主键回填到当前实体的外键列。
//
//	user.Company = company      // 已设置关联对象
//	gbatis.Insert(...)           // 自动写入 company_id = company.ID
//
// 若外键列已有非零值，则不覆盖（显式值优先）。
func fillRelationForeignKeys(meta *metadata.ModelMeta, rv reflect.Value) error {
	for i := range meta.Relations {
		rel := &meta.Relations[i]
		if rel.Kind != metadata.BelongsTo {
			continue
		}
		fv := rv.FieldByName(rel.FieldName)
		if !fv.IsValid() {
			continue
		}
		// 取关联对象（非指针字段用其地址）
		var related reflect.Value
		switch fv.Kind() {
		case reflect.Ptr:
			if fv.IsNil() {
				continue
			}
			related = fv.Elem()
		case reflect.Struct:
			related = fv
		default:
			continue
		}
		if related.Kind() != reflect.Struct {
			continue
		}

		targetMeta, err := metadata.MetaOf(related.Addr().Interface())
		if err != nil {
			return err
		}
		if len(targetMeta.PrimaryKeys) == 0 {
			return fmt.Errorf("gbatis: 关联目标 %s 没有主键", targetMeta.Type.Name())
		}
		relKey := targetMeta.PrimaryKeys[0]
		relVal := related.FieldByName(relKey.Name)
		if !relVal.IsValid() || internal.IsZeroValue(relVal) {
			continue // 关联对象尚未持久化，无主键可写
		}

		// 当前实体的外键列
		fkField := meta.Field(rel.ForeignKey)
		if fkField == nil {
			// 外键可能写成 Go 字段名，尝试按字段名找
			fkField = meta.FieldByName(rel.ForeignKey)
			if fkField == nil {
				return fmt.Errorf("gbatis: 实体 %s 找不到外键列 %s", meta.Type.Name(), rel.ForeignKey)
			}
		}
		fkValue := rv.FieldByName(fkField.Name)
		if !fkValue.IsValid() || !fkValue.CanSet() {
			continue
		}
		if !internal.IsZeroValue(fkValue) {
			continue // 显式设置的外键优先，不覆盖
		}
		assignForeignKey(fkValue, relVal)
	}
	return nil
}

// assignForeignKey 把关联主键值赋给外键字段（处理类型差异）。
func assignForeignKey(dst, src reflect.Value) {
	if dst.Kind() == reflect.Ptr {
		if dst.IsNil() {
			dst.Set(reflect.New(dst.Type().Elem()))
		}
		dst = dst.Elem()
	}
	switch dst.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		dst.SetInt(internal.ToInt64(src.Interface()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		dst.SetUint(uint64(internal.ToInt64(src.Interface())))
	default:
		if src.Type().AssignableTo(dst.Type()) {
			dst.Set(src)
		} else if src.Type().ConvertibleTo(dst.Type()) {
			dst.Set(src.Convert(dst.Type()))
		}
	}
}

// assignSnowflakeID 把雪花 ID 写入主键字段（支持 int64 / uint64 等整型）。
func assignSnowflakeID(dst reflect.Value, id int64) {
	switch dst.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		dst.SetInt(id)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		dst.SetUint(uint64(id))
	}
}
