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
	"sync"

	"gitee.com/gbatis/gbatis/schema"
)

// 缓存项目中所有实体字段名，储存格式：key为字段指针值，value为字段名
// 通过缓存实体的字段名，方便query通过字段指针获取到对应的字段名
var (
	modelInstanceCache sync.Map
	columnNameCache    sync.Map
)

// Cache 缓存对象
func Cache(model any) {
	modelType := reflect.TypeOf(model)
	if modelType.Kind() == reflect.Ptr {
		modelType = modelType.Elem()
	}

	modelInstanceCache.Store(modelType.String(), model)

	// 缓存字段信息
	valueOf := reflect.ValueOf(model).Elem()
	parseModelFields(valueOf, modelType)
}

func parseModelFields(valueOf reflect.Value, modelType reflect.Type) {
	for i := 0; i < modelType.NumField(); i++ {
		field := modelType.Field(i)
		if field.Anonymous {
			subFieldMap := getSubFieldColumnNameMap(valueOf, field)
			for pointer, columnName := range subFieldMap {
				columnNameCache.Store(pointer, columnName)
			}
		} else {
			pointer := valueOf.Field(i).Addr().Pointer()
			columnName := parseColumnName(field)
			columnNameCache.Store(pointer, columnName)
		}
	}
}

// GetModel 获取
func GetModel[T any]() *T {
	modelTypeStr := reflect.TypeOf((*T)(nil)).Elem().String()
	if model, ok := modelInstanceCache.Load(modelTypeStr); ok {
		m, isReal := model.(*T)
		if isReal {
			return m
		}
	}
	t := new(T)
	Cache(t)
	return t
}

// 递归获取嵌套字段名
func getSubFieldColumnNameMap(valueOf reflect.Value, field reflect.StructField) map[uintptr]string {
	result := make(map[uintptr]string)
	modelType := field.Type
	if modelType.Kind() == reflect.Ptr {
		modelType = modelType.Elem()
	}
	for j := 0; j < modelType.NumField(); j++ {
		subField := modelType.Field(j)
		if subField.Anonymous {
			nestedFields := getSubFieldColumnNameMap(valueOf, subField)
			for key, value := range nestedFields {
				result[key] = value
			}
		} else {
			pointer := valueOf.FieldByName(modelType.Field(j).Name).Addr().Pointer()
			name := parseColumnName(modelType.Field(j))
			result[pointer] = name
		}
	}

	return result
}

// 解析字段名称
func parseColumnName(field reflect.StructField) string {
	tagSetting := schema.ParseTagSetting(field.Tag.Get("gbatis"), ";")
	// 优先使用field定义
	name, ok := tagSetting["FIELD"]
	if ok {
		return name
	}
	// 回退到column定义（保持向后兼容）
	name, ok = tagSetting["COLUMN"]
	if ok {
		return name
	}
	return globalDb.Config.NamingStrategy.ColumnName("", field.Name)
}

func getColumnName(v any) string {
	var columnName string
	valueOf := reflect.ValueOf(v)
	switch valueOf.Kind() {
	case reflect.String:
		return v.(string)
	case reflect.Pointer:
		if name, ok := columnNameCache.Load(valueOf.Pointer()); ok {
			return name.(string)
		}
		// 如果是Function类型，解析字段名称
		if reflect.TypeOf(v).Elem() == reflect.TypeOf((*Function)(nil)).Elem() {
			f := v.(*Function)
			return f.funStr
		}
	}
	return columnName
}
