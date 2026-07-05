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

import "gitee.com/gbatis/gbatis/config"

// rawSqlSegment 表示一段带 ? 占位符的原始 SQL（用于子查询）。
//
// 渲染时输出 sql 内容并把 args 追加到外层 queryArgs。
// 实现 SqlSegment 接口，buildSqlAndArgs 会通过类型分支识别。
//
// 新增：仅供 baseMapper 内部使用；不导出，老代码无感知。
type rawSqlSegment struct {
	sql  string
	args []any
}

func (r *rawSqlSegment) getSqlSegment() string {
	return r.sql
}

// subquerySegment 表示带括号包裹的子查询整体（用于 InSubquery 的 RHS）。
//
// 渲染时自动加 ( ... )，调用方传入的 sql 不需要自己写括号。
type subquerySegment struct {
	sql  string
	args []any
}

func (s *subquerySegment) getSqlSegment() string {
	return config.LeftBracket + " " + s.sql + " " + config.RightBracket
}

// inSubquery 拼接 "col IN (subquery)" 三个 segment。
//
// 顺序：columnPointer(col) → sqlKeyword("IN") → subquerySegment
// 渲染结果："col IN ( SELECT ... )"
//
// 注意：用 addExpression(...) 三次单参会走 handleSingle 的"首次跳过"分支，
// 导致 segment 不被 append。本函数改成一次性 addExpression，把三个 segment
// 作为变参传入，走 multi-segment 分支保证全部入列。
func (q *QueryCond[T]) inSubquery(column any, opKeyword string, sql string, args ...any) *QueryCond[T] {
	q.addExpression(
		&columnPointer{column: column},
		&sqlKeyword{keyword: opKeyword},
		&subquerySegment{sql: sql, args: args},
	)
	return q
}

// InSubquery 字段 IN (子查询)
//
// 例：
//   q.InSubquery(&col.UserId, "SELECT user_id FROM vip_user WHERE level > ?", 3)
func (q *QueryCond[T]) InSubquery(column any, sql string, args ...any) *QueryCond[T] {
	return q.inSubquery(column, config.In, sql, args...)
}

// NotInSubquery 字段 NOT IN (子查询)
func (q *QueryCond[T]) NotInSubquery(column any, sql string, args ...any) *QueryCond[T] {
	return q.inSubquery(column, config.Not+" "+config.In, sql, args...)
}

// Cond 版本：cond=false 时跳过整个子查询条件。
func (q *QueryCond[T]) InSubqueryCond(cond bool, column any, sql string, args ...any) *QueryCond[T] {
	if cond {
		return q.InSubquery(column, sql, args...)
	}
	return q
}

func (q *QueryCond[T]) NotInSubqueryCond(cond bool, column any, sql string, args ...any) *QueryCond[T] {
	if cond {
		return q.NotInSubquery(column, sql, args...)
	}
	return q
}

// ExistsSubquery 添加 EXISTS (子查询) 条件。
//
// 注意：直接 append 到 queryExpressions 而不是 addExpression()，
// 因为 addExpression 在 queryExpressions 为空时会跳过首次（避免多余的 AND）。
// EXISTS 整体可作为一个独立条件，无需前导 AND。
func (q *QueryCond[T]) ExistsSubquery(sql string, args ...any) *QueryCond[T] {
	seg := &rawSqlSegment{sql: "EXISTS ( " + sql + " )", args: args}
	if len(q.queryExpressions) == 0 {
		q.queryExpressions = append(q.queryExpressions, seg)
		q.last = seg
		return q
	}
	// 后续调用需要 AND 连接：复用 addAndCondIfNeed + append
	q.addAndCondIfNeed()
	q.queryExpressions = append(q.queryExpressions, seg)
	q.last = seg
	return q
}

// NotExistsSubquery 添加 NOT EXISTS (子查询) 条件。
func (q *QueryCond[T]) NotExistsSubquery(sql string, args ...any) *QueryCond[T] {
	seg := &rawSqlSegment{sql: "NOT EXISTS ( " + sql + " )", args: args}
	if len(q.queryExpressions) == 0 {
		q.queryExpressions = append(q.queryExpressions, seg)
		q.last = seg
		return q
	}
	q.addAndCondIfNeed()
	q.queryExpressions = append(q.queryExpressions, seg)
	q.last = seg
	return q
}

func (q *QueryCond[T]) ExistsSubqueryCond(cond bool, sql string, args ...any) *QueryCond[T] {
	if cond {
		return q.ExistsSubquery(sql, args...)
	}
	return q
}

func (q *QueryCond[T]) NotExistsSubqueryCond(cond bool, sql string, args ...any) *QueryCond[T] {
	if cond {
		return q.NotExistsSubquery(sql, args...)
	}
	return q
}

// CompareSubquery 字段 比较操作符 (子查询)
//
// 支持 = / != / > / >= / < / <= 六种操作符。
// 例：
//   q.CompareSubquery(&col.Price, ">", "SELECT AVG(price) FROM product")
//   q.CompareSubquery(&col.Salary, ">=", "SELECT min_salary FROM job WHERE id = ?", jobID)
func (q *QueryCond[T]) CompareSubquery(column any, op string, sql string, args ...any) *QueryCond[T] {
	q.addExpression(
		&columnPointer{column: column},
		&sqlKeyword{keyword: op},
		&subquerySegment{sql: sql, args: args},
	)
	return q
}

func (q *QueryCond[T]) CompareSubqueryCond(cond bool, column any, op string, sql string, args ...any) *QueryCond[T] {
	if cond {
		return q.CompareSubquery(column, op, sql, args...)
	}
	return q
}