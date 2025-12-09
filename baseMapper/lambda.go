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

	"gitee.com/gobatis/gobatis/schema"
)

// LambdaQueryWrapper 类型安全的查询构造器
type LambdaQueryWrapper[T any] struct {
	queryCond *QueryCond[T]
	modelType reflect.Type
}

// LambdaQuery 创建Lambda查询构造器
func LambdaQuery[T any]() (*LambdaQueryWrapper[T], *T) {
	queryCond, model := QueryWrapper[T]()

	wrapper := &LambdaQueryWrapper[T]{
		queryCond: queryCond,
		modelType: reflect.TypeOf(model).Elem(),
	}

	return wrapper, model
}

// GetQueryCond 获取底层QueryCond
func (lw *LambdaQueryWrapper[T]) GetQueryCond() *QueryCond[T] {
	return lw.queryCond
}

// getFieldName 获取结构体字段名
func (lw *LambdaQueryWrapper[T]) getFieldName(field interface{}) string {
	// 解析函数指针获取字段名
	fieldValue := reflect.ValueOf(field)
	if fieldValue.Kind() != reflect.Func {
		return ""
	}

	// 获取函数信息
	fieldPtr := fieldValue.Pointer()

	// 遍历结构体字段查找匹配的函数
	modelType := lw.modelType
	for i := 0; i < modelType.NumField(); i++ {
		structField := modelType.Field(i)
		// 构造getter函数并比较指针地址
		getterFunc := reflect.MakeFunc(fieldValue.Type(), func(args []reflect.Value) []reflect.Value {
			return []reflect.Value{args[0].Field(i)}
		})

		if getterFunc.Pointer() == fieldPtr {
			// 获取数据库列名
			if columnName, ok := getColumnNameFromStructField(structField); ok {
				return columnName
			}
			return structField.Name
		}
	}

	return ""
}

// getColumnNameFromStructField 从结构体字段获取数据库列名
func getColumnNameFromStructField(field reflect.StructField) (string, bool) {
	tagSetting := schema.ParseTagSetting(field.Tag.Get("gobatis"), ";")
	if name, ok := tagSetting["COLUMN"]; ok {
		return name, true
	}

	// 使用默认命名策略
	namingStrategy := schema.NamingStrategy{}
	name := namingStrategy.ColumnName("", field.Name)
	return name, name != ""
}

// Eq 等于 =
func (lw *LambdaQueryWrapper[T]) Eq(field func(*T) interface{}, val interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.Eq(columnName, val)
	}
	return lw
}

// Ne 不等于 !=
func (lw *LambdaQueryWrapper[T]) Ne(field func(*T) interface{}, val interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.Ne(columnName, val)
	}
	return lw
}

// Gt 大于 >
func (lw *LambdaQueryWrapper[T]) Gt(field func(*T) interface{}, val interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.Gt(columnName, val)
	}
	return lw
}

// Ge 大于等于 >=
func (lw *LambdaQueryWrapper[T]) Ge(field func(*T) interface{}, val interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.Ge(columnName, val)
	}
	return lw
}

// Lt 小于 <
func (lw *LambdaQueryWrapper[T]) Lt(field func(*T) interface{}, val interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.Lt(columnName, val)
	}
	return lw
}

// Le 小于等于 <=
func (lw *LambdaQueryWrapper[T]) Le(field func(*T) interface{}, val interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.Le(columnName, val)
	}
	return lw
}

// Like 模糊匹配 LIKE '%值%'
func (lw *LambdaQueryWrapper[T]) Like(field func(*T) interface{}, val interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.Like(columnName, val)
	}
	return lw
}

// NotLike 非模糊匹配 NOT LIKE '%值%'
func (lw *LambdaQueryWrapper[T]) NotLike(field func(*T) interface{}, val interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.NotLike(columnName, val)
	}
	return lw
}

// In 字段 IN (值1, 值2, ...)
func (lw *LambdaQueryWrapper[T]) In(field func(*T) interface{}, val interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.In(columnName, val)
	}
	return lw
}

// NotIn 字段 NOT IN (值1, 值2, ...)
func (lw *LambdaQueryWrapper[T]) NotIn(field func(*T) interface{}, val interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.NotIn(columnName, val)
	}
	return lw
}

// IsNull 字段 IS NULL
func (lw *LambdaQueryWrapper[T]) IsNull(field func(*T) interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.IsNull(columnName)
	}
	return lw
}

// IsNotNull 字段 IS NOT NULL
func (lw *LambdaQueryWrapper[T]) IsNotNull(field func(*T) interface{}) *LambdaQueryWrapper[T] {
	columnName := lw.getFieldName(field)
	if columnName != "" {
		lw.queryCond.IsNotNull(columnName)
	}
	return lw
}

// OrderByAsc 按字段升序排序
func (lw *LambdaQueryWrapper[T]) OrderByAsc(fields ...func(*T) interface{}) *LambdaQueryWrapper[T] {
	var columnNames []any
	for _, field := range fields {
		if columnName := lw.getFieldName(field); columnName != "" {
			columnNames = append(columnNames, columnName)
		}
	}
	if len(columnNames) > 0 {
		lw.queryCond.OrderByAsc(columnNames...)
	}
	return lw
}

// OrderByDesc 按字段降序排序
func (lw *LambdaQueryWrapper[T]) OrderByDesc(fields ...func(*T) interface{}) *LambdaQueryWrapper[T] {
	var columnNames []any
	for _, field := range fields {
		if columnName := lw.getFieldName(field); columnName != "" {
			columnNames = append(columnNames, columnName)
		}
	}
	if len(columnNames) > 0 {
		lw.queryCond.OrderByDesc(columnNames...)
	}
	return lw
}

// Select 选择字段
func (lw *LambdaQueryWrapper[T]) Select(fields ...func(*T) interface{}) *LambdaQueryWrapper[T] {
	var columnNames []any
	for _, field := range fields {
		if columnName := lw.getFieldName(field); columnName != "" {
			columnNames = append(columnNames, columnName)
		}
	}
	if len(columnNames) > 0 {
		lw.queryCond.Select(columnNames...)
	}
	return lw
}

// Group 分组
func (lw *LambdaQueryWrapper[T]) Group(fields ...func(*T) interface{}) *LambdaQueryWrapper[T] {
	var columnNames []any
	for _, field := range fields {
		if columnName := lw.getFieldName(field); columnName != "" {
			columnNames = append(columnNames, columnName)
		}
	}
	if len(columnNames) > 0 {
		lw.queryCond.Group(columnNames...)
	}
	return lw
}
