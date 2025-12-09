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
	"time"

	"gitee.com/gobatis/gobatis"
)

// FieldFill 字段填充类型
type FieldFill int

const (
	// INSERT 在插入时填充
	INSERT FieldFill = iota + 1
	// UPDATE 在更新时填充
	UPDATE
	// INSERT_UPDATE 在插入和更新时都填充
	INSERT_UPDATE
)

// FillMeta 自动填充元数据
type FillMeta struct {
	FieldName string
	FillType  FieldFill
	Filler    func() interface{}
}

// FillManager 填充管理器
type FillManager struct {
	metaMap map[string][]*FillMeta
}

// NewFillManager 创建填充管理器
func NewFillManager() *FillManager {
	return &FillManager{
		metaMap: make(map[string][]*FillMeta),
	}
}

// Register 注册实体的填充规则
func (fm *FillManager) Register(model interface{}, meta ...*FillMeta) {
	modelType := reflect.TypeOf(model)
	if modelType.Kind() == reflect.Ptr {
		modelType = modelType.Elem()
	}
	typeName := modelType.String()
	fm.metaMap[typeName] = meta
}

// Fill 执行字段填充
func (fm *FillManager) Fill(entity interface{}, fillType FieldFill) {
	entityValue := reflect.ValueOf(entity)
	if entityValue.Kind() == reflect.Ptr {
		entityValue = entityValue.Elem()
	}

	entityType := entityValue.Type()
	typeName := entityType.String()

	metas, exists := fm.metaMap[typeName]
	if !exists {
		return
	}

	now := time.Now()

	for _, meta := range metas {
		// 检查是否需要填充
		if meta.FillType != INSERT_UPDATE && meta.FillType != fillType {
			continue
		}

		// 查找字段
		field := entityValue.FieldByName(meta.FieldName)
		if !field.IsValid() || !field.CanSet() {
			continue
		}

		// 设置字段值
		var value reflect.Value
		if meta.Filler != nil {
			fillValue := meta.Filler()
			value = reflect.ValueOf(fillValue)
		} else {
			// 默认填充器
			switch field.Kind() {
			case reflect.Int64:
				value = reflect.ValueOf(now.Unix())
			case reflect.String:
				value = reflect.ValueOf(now.Format("2006-01-02 15:04:05"))
			default:
				// 时间类型
				if field.Type().String() == "time.Time" {
					value = reflect.ValueOf(now)
				}
			}
		}

		if value.IsValid() && value.Type().ConvertibleTo(field.Type()) {
			field.Set(value.Convert(field.Type()))
		}
	}
}

// 全局填充管理器
var globalFillManager = NewFillManager()

// RegisterFill 注册实体的填充规则
func RegisterFill(model interface{}, meta ...*FillMeta) {
	globalFillManager.Register(model, meta...)
}

// autoFill 自动填充
func autoFill(entity interface{}, fillType FieldFill) {
	globalFillManager.Fill(entity, fillType)
}

// WithFillOption 带自动填充的选项
type WithFillOption struct {
	Option
	FillInsert bool
	FillUpdate bool
}

// WithFill 创建带自动填充的选项
func WithFill(fillInsert, fillUpdate bool) func(*WithFillOption) {
	return func(option *WithFillOption) {
		option.FillInsert = fillInsert
		option.FillUpdate = fillUpdate
	}
}

// InsertWithFill 插入记录并自动填充字段
func InsertWithFill[T any](entity *T, opts ...func(*WithFillOption)) *gobatis.DB {
	option := &WithFillOption{}
	for _, opt := range opts {
		opt(option)
	}

	if option.FillInsert {
		autoFill(entity, INSERT)
	}

	return Insert(entity)
}

// UpdateByIdWithFill 根据ID更新记录并自动填充字段
func UpdateByIdWithFill[T any](entity *T, opts ...func(*WithFillOption)) *gobatis.DB {
	option := &WithFillOption{}
	for _, opt := range opts {
		opt(option)
	}

	if option.FillUpdate {
		autoFill(entity, UPDATE)
	}

	return UpdateById(entity)
}
