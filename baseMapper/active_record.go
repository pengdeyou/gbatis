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
	"gitee.com/gobatis/gobatis"
	"gitee.com/gobatis/gobatis/metadata"
)

// ActiveRecordInterface ActiveRecord模式接口
type ActiveRecordInterface[T any] interface {
	// Insert 插入当前实体
	Insert(opts ...OptionFunc) *gobatis.DB

	// UpdateById 根据ID更新当前实体
	UpdateById(opts ...OptionFunc) *gobatis.DB

	// DeleteById 根据ID删除当前实体
	DeleteById(id interface{}, opts ...OptionFunc) *gobatis.DB

	// SelectById 根据ID查询实体
	SelectById(id interface{}, opts ...OptionFunc) (*T, *gobatis.DB)
}

// ActiveRecord ActiveRecord基类
type ActiveRecord[T any] struct {
	Entity *T
}

// NewActiveRecord 创建ActiveRecord实例
func NewActiveRecord[T any](entity *T) *ActiveRecord[T] {
	return &ActiveRecord[T]{Entity: entity}
}

// Insert 插入当前实体
func (ar *ActiveRecord[T]) Insert(opts ...OptionFunc) *gobatis.DB {
	return Insert(ar.Entity, opts...)
}

// UpdateById 根据ID更新当前实体
func (ar *ActiveRecord[T]) UpdateById(opts ...OptionFunc) *gobatis.DB {
	return UpdateById(ar.Entity, opts...)
}

// DeleteById 根据ID删除当前实体
func (ar *ActiveRecord[T]) DeleteById(id interface{}, opts ...OptionFunc) *gobatis.DB {
	return DeleteById[T](id, opts...)
}

// SelectById 根据ID查询实体
func (ar *ActiveRecord[T]) SelectById(id interface{}, opts ...OptionFunc) (*T, *gobatis.DB) {
	return SelectById[T](id, opts...)
}

// SelectOne 根据条件查询单条记录
func (ar *ActiveRecord[T]) SelectOne(q *QueryCond[T], opts ...OptionFunc) (*T, *gobatis.DB) {
	return SelectOne[T](q, opts...)
}

// SelectList 根据条件查询多条记录
func (ar *ActiveRecord[T]) SelectList(q *QueryCond[T], opts ...OptionFunc) ([]*T, *gobatis.DB) {
	return SelectList[T](q, opts...)
}

// SelectPage 根据条件分页查询记录
func (ar *ActiveRecord[T]) SelectPage(page *metadata.Page[T], q *QueryCond[T], opts ...OptionFunc) (*metadata.Page[T], *gobatis.DB) {
	return SelectPage[T](page, q, opts...)
}

// SelectCount 根据条件查询记录数量
func (ar *ActiveRecord[T]) SelectCount(q *QueryCond[T], opts ...OptionFunc) (int64, *gobatis.DB) {
	return SelectCount[T](q, opts...)
}

// Exists 根据条件判断记录是否存在
func (ar *ActiveRecord[T]) Exists(q *QueryCond[T], opts ...OptionFunc) (bool, *gobatis.DB) {
	return Exists[T](q, opts...)
}
