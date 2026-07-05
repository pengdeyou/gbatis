/*
 * Licensed to the AcmeStack under one or more contributor license
 * agreements. See the NOTICE file distributed with this work for
 * additional information regarding copyright ownership.
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package baseMapper

import (
	"reflect"

	"gitee.com/gbatis/gbatis"
)

// 本文件提供 Update/Delete 的批量与扩展能力，所有 API 均为新增：
//
//   - UpdateByIds          按主键批量更新（每个 entity 独立更新，互不影响零值字段）
//   - UpdateByMap          按 Map 批量更新（同字段同值更新到所有匹配 ID）
//   - Restore              按 ID 恢复软删记录
//   - RestoreByCondition   按条件恢复软删记录
//   - ForceDeleteById      按 ID 硬删除（绕过软删）
//   - ForceDelete          按条件硬删除（绕过软删）
//
// 设计原则：
//   - 老 API（UpdateById/UpdateZeroById/DeleteById/DeleteByIds/Delete）签名与行为完全不变
//   - 新 API 通过新函数名提供，老代码 0 改动
//   - 软删/硬删由字段 tag `gbatis:"...;softDelete"` 决定，Restore 与 ForceDelete
//     对未启用软删的表自动降级为普通 Update/Delete
//   - 全部支持 OptionFunc（Db/Select/Omit/IgnoreTotal）

// UpdateByIds 根据主键批量更新。
//
// 每个 entity 内部走 UpdateById 路径，**零值字段默认不更新**（与 UpdateById 行为一致）。
// 如果 entity 没设 ID，会被跳过。
//
// 与 UpdateZeroByIds 的区别：零值字段不更新，更安全。
// 例：
//   entities := []*entity.Module{
//       {ID: 1, Sort: &sort1},
//       {ID: 2, Sort: &sort2},
//   }
//   baseMapper.UpdateByIds[entity.Module](entities)
//
// 性能：内部用单次事务包起来，失败回滚。
func UpdateByIds[T any](entities []*T, opts ...OptionFunc) *gbatis.DB {
	if len(entities) == 0 {
		// 无可更新记录，直接返回
		return &gbatis.DB{}
	}
	tx := Begin()
	for _, e := range entities {
		db := UpdateById(e, append(opts, Db(tx))...)
		if db.Error != nil {
			tx.Rollback()
			return db
		}
	}
	if err := tx.Commit().Error; err != nil {
		return tx
	}
	return tx
}

// UpdateZeroByIds 按主键批量更新，**包含零值字段**。
//
// ⚠️ 与 UpdateZeroById 行为一致：会把 entity 中零值字段（如 Status=0, Name="")
// 写入数据库，可能覆盖其它字段。一般用于"重置"场景。
//
// 例（把若干记录全部 disable）：
//   entities := []*entity.Module{{ID:1, Status: 0}, {ID:2, Status: 0}}
//   baseMapper.UpdateZeroByIds[entity.Module](entities)
func UpdateZeroByIds[T any](entities []*T, opts ...OptionFunc) *gbatis.DB {
	if len(entities) == 0 {
		return &gbatis.DB{}
	}
	tx := Begin()
	for _, e := range entities {
		db := UpdateZeroById(e, append(opts, Db(tx))...)
		if db.Error != nil {
			tx.Rollback()
			return db
		}
	}
	if err := tx.Commit().Error; err != nil {
		return tx
	}
	return tx
}

// UpdateByMap 按主键批量更新为同一组 Map 值。
//
// 例（把若干用户状态统一改为 0）：
//   baseMapper.UpdateByMap[entity.User]([]uint{1,2,3}, map[string]any{
//       "status": 0,
//       "updated_at": time.Now(),
//   })
//
// 内部走 db.Model(&T{}).Where("id IN ?", ids).Updates(map) 路径。
func UpdateByMap[T any](ids any, updateMap map[string]any, opts ...OptionFunc) *gbatis.DB {
	if updateMap == nil || len(updateMap) == 0 {
		return &gbatis.DB{}
	}
	db := getDb(opts...)
	var entity T
	return db.Model(&entity).Where(getPkColumnName[T]()+` IN ?`, ids).Updates(updateMap)
}

// UpdateByMapCond 按 QueryCond 批量更新为同一组 Map 值（不走主键）。
//
// 例（把 status=1 的用户全部 update_time）：
//   q, _ := baseMapper.QueryWrapper[entity.User]()
//   q.Eq(&column.Status, 1)
//   baseMapper.UpdateByMapCond[entity.User](q, map[string]any{"updated_at": time.Now()})
func UpdateByMapCond[T any](q *QueryCond[T], updateMap map[string]any, opts ...OptionFunc) *gbatis.DB {
	if updateMap == nil || len(updateMap) == 0 {
		return &gbatis.DB{}
	}
	resultDb := buildCondition[T](q, opts...)
	return resultDb.Updates(updateMap)
}

// Restore 按 ID 恢复软删记录。
//
// 仅对带 `gbatis:"...;softDelete"` tag 的字段生效；
// 未启用软删的表退化为普通 Update（无 DeletedAt 字段更新）。
//
// 例：
//   baseMapper.Restore[entity.User](10)
func Restore[T any](id any, opts ...OptionFunc) *gbatis.DB {
	db := getDb(opts...)
	entity := GetModel[T]()
	col := getSoftDeleteColumn[T]()
	// Select 强制让 nil 值字段被写入（gorm 默认会跳过零值）
	return db.Model(entity).Unscoped().
		Where(getPkColumnName[T]()+` = ?`, id).
		Select(col).
		Updates(map[string]any{col: nil})
}

// RestoreByIds 按 ID 列表批量恢复软删记录。
func RestoreByIds[T any](ids any, opts ...OptionFunc) *gbatis.DB {
	if isEmptyIDs(ids) {
		return &gbatis.DB{}
	}
	db := getDb(opts...)
	var entity T
	return db.Model(&entity).Unscoped().Where(getPkColumnName[T]()+` IN ?`, ids).Update(getSoftDeleteColumn[T](), nil)
}

// RestoreByCondition 按 QueryCond 条件恢复软删记录。
func RestoreByCondition[T any](q *QueryCond[T], opts ...OptionFunc) *gbatis.DB {
	resultDb := buildCondition[T](q, opts...).Unscoped()
	return resultDb.Update(getSoftDeleteColumn[T](), nil)
}

// ForceDeleteById 按 ID 硬删除记录（绕过软删）。
//
// 即使表有 softDelete 字段，也会执行 DELETE FROM ... WHERE id = ?，不留痕迹。
func ForceDeleteById[T any](id any, opts ...OptionFunc) *gbatis.DB {
	db := getDb(opts...)
	var entity T
	return db.Unscoped().Where(getPkColumnName[T]()+` = ?`, id).Delete(&entity)
}

// ForceDeleteByIds 按 ID 列表批量硬删除。
func ForceDeleteByIds[T any](ids any, opts ...OptionFunc) *gbatis.DB {
	if isEmptyIDs(ids) {
		return &gbatis.DB{}
	}
	db := getDb(opts...)
	var entity T
	return db.Unscoped().Where(getPkColumnName[T]()+` IN ?`, ids).Delete(&entity)
}

// ForceDelete 按 QueryCond 硬删除。
func ForceDelete[T any](q *QueryCond[T], opts ...OptionFunc) *gbatis.DB {
	var entity T
	resultDb := buildCondition[T](q, opts...).Unscoped()
	return resultDb.Delete(&entity)
}

// ----------------- 内部工具 -----------------

// getSoftDeleteColumn 获取实体的软删字段名，没有则返回 "deleted_at"。
//
// 通过反射读 entity 的 gbatis tag，找包含 "softDelete" 的字段。
func getSoftDeleteColumn[T any]() string {
	var entity T
	t := reflect.TypeOf(entity)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return "deleted_at"
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("gbatis")
		if tag == "" {
			tag = f.Tag.Get("gorm")
		}
		if tag == "" {
			continue
		}
		// 解析 tag：field:xxx;softDelete;...
		parts := splitTag(tag)
		hasSoftDelete := false
		fieldName := ""
		for _, p := range parts {
			if p == "softDelete" {
				hasSoftDelete = true
			}
			if kv := splitKV(p); kv != nil && kv[0] == "field" {
				fieldName = kv[1]
			}
		}
		if hasSoftDelete && fieldName != "" {
			return fieldName
		}
	}
	return "deleted_at"
}

// splitTag 按 ; 切分 tag。
func splitTag(tag string) []string {
	var out []string
	cur := ""
	for _, c := range tag {
		if c == ';' {
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
		} else {
			cur += string(c)
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// splitKV 拆分 key:value。
func splitKV(part string) []string {
	for i, c := range part {
		if c == ':' {
			return []string{part[:i], part[i+1:]}
		}
	}
	return nil
}

// isEmptyIDs 判断 ids 是否为空（slice/map 长度为 0 或 nil）。
func isEmptyIDs(ids any) bool {
	if ids == nil {
		return true
	}
	v := reflect.ValueOf(ids)
	switch v.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return v.Len() == 0
	case reflect.Ptr:
		if v.IsNil() {
			return true
		}
		return v.Elem().IsZero()
	}
	return false
}