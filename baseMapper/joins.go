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

import "gitee.com/gbatis/gbatis"

// JoinType JOIN 类型
//
// 新增：与底层 gbatis.DB.Joins / InnerJoins / gbatis-style "RIGHT JOIN ..." 字符串保持一致。
// 不影响已有 API，老 QueryCond 没有此字段，对老代码完全透明。
type JoinType string

const (
	JoinLeft  JoinType = "LEFT"
	JoinInner JoinType = "INNER"
	JoinRight JoinType = "RIGHT"
	JoinCross JoinType = "CROSS"
)

// joinClause 单条 JOIN 描述（内部使用，不导出）。
//
// query 形如 "user u ON u.id = order.user_id"，
// 也可写 "user ON user.id = order.user_id"。
// args 用于 query 中的 ? 占位符（与 gbatis.DB.Joins 一致）。
type joinClause struct {
	joinType JoinType
	query    string
	args     []any
}

// Joins 添加一条 LEFT JOIN（等价于 gbatis.DB.Joins）。
//
// query 是原始 SQL 片段，必须以 "JOIN <table> [alias] ON ..." 形式给出。
// 与 gbatis.DB.Joins 一致：底层 clause.Join 会自动在前面补 LEFT，
// 所以 query 内必须自包含 JOIN 关键字。
//
// 例：
//   q.Joins("JOIN user u ON u.id = order.user_id")
//   q.Joins("JOIN user ON user.id = ?", orderID)  // 带参数
func (q *QueryCond[T]) Joins(query string, args ...any) *QueryCond[T] {
	q.joins = append(q.joins, joinClause{
		joinType: JoinLeft,
		query:    query,
		args:     args,
	})
	return q
}

// InnerJoins 添加一条 INNER JOIN（等价于 gbatis.DB.InnerJoins）。
//
// query 同样必须以 "JOIN ..." 开头。
func (q *QueryCond[T]) InnerJoins(query string, args ...any) *QueryCond[T] {
	q.joins = append(q.joins, joinClause{
		joinType: JoinInner,
		query:    query,
		args:     args,
	})
	return q
}

// RightJoins 添加一条 RIGHT JOIN。
//
// 注意：gbatis 底层 *DB 没有 RightJoins 方法，因此本函数会生成
// "RIGHT JOIN ..." 字面量并通过 db.Joins 注入，与文档行为一致。
func (q *QueryCond[T]) RightJoins(query string, args ...any) *QueryCond[T] {
	q.joins = append(q.joins, joinClause{
		joinType: JoinRight,
		query:    query,
		args:     args,
	})
	return q
}

// CrossJoins 添加一条 CROSS JOIN。
func (q *QueryCond[T]) CrossJoins(query string, args ...any) *QueryCond[T] {
	q.joins = append(q.joins, joinClause{
		joinType: JoinCross,
		query:    query,
		args:     args,
	})
	return q
}

// JoinsCond 条件版本的 LEFT JOIN（cond=false 时跳过），与现有 EqCond 系列风格一致。
func (q *QueryCond[T]) JoinsCond(cond bool, query string, args ...any) *QueryCond[T] {
	if cond {
		return q.Joins(query, args...)
	}
	return q
}

func (q *QueryCond[T]) InnerJoinsCond(cond bool, query string, args ...any) *QueryCond[T] {
	if cond {
		return q.InnerJoins(query, args...)
	}
	return q
}

// RightJoinsCond 条件版本 RIGHT JOIN
func (q *QueryCond[T]) RightJoinsCond(cond bool, query string, args ...any) *QueryCond[T] {
	if cond {
		return q.RightJoins(query, args...)
	}
	return q
}

// CrossJoinsCond 条件版本 CROSS JOIN
func (q *QueryCond[T]) CrossJoinsCond(cond bool, query string, args ...any) *QueryCond[T] {
	if cond {
		return q.CrossJoins(query, args...)
	}
	return q
}

// applyJoinToDb 把 joinClause 应用到 gbatis.DB。
//
//  - LEFT  → db.Joins(query, args...)
//  - INNER → db.InnerJoins(query, args...)
//  - RIGHT → db.RightJoins(query, args...)（gbatis 1.0.23+ 已支持）
//  - CROSS → db.CrossJoins(query, args...)（gbatis 1.0.23+ 已支持）
//
// 老 QueryCond 没有 joins 字段，此函数不会被调用；只对调用了 Joins/InnerJoins
// / RightJoins / CrossJoins 的代码生效。
func applyJoinToDb(db *gbatis.DB, j joinClause) {
	switch j.joinType {
	case JoinInner:
		db.InnerJoins(j.query, j.args...)
	case JoinRight:
		db.RightJoins(j.query, j.args...)
	case JoinCross:
		db.CrossJoins(j.query, j.args...)
	default: // LEFT
		db.Joins(j.query, j.args...)
	}
}