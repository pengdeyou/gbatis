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

// Package ext 提供 baseMapper 的扩展能力：
//
//   - SlowThreshold：慢 SQL 检测（耗时超过阈值时回调）
//   - TraceID：透传到慢回调，方便排查
//
// 设计原则：所有能力通过 Option 显式启用，不传则与原 baseMapper 行为完全一致。
// 老代码 import "gitee.com/gbatis/gbatis/baseMapper" 不变。
// 想用观测能力的项目只需额外 import "gitee.com/gbatis/gbatis/baseMapper/ext"。
//
// 用法示例：
//
//	import (
//	    "gitee.com/gbatis/gbatis/baseMapper"
//	    bmExt "gitee.com/gbatis/gbatis/baseMapper/ext"
//	)
//
//	// 1. 直接用 baseMapper（旧用法）— 无任何额外开销
//	list, db := baseMapper.SelectList[entity.User](q)
//
//	// 2. 想观测时改用 ext 包
//	list, db := bmExt.SelectList[entity.User](q,
//	    bmExt.WithSlowThreshold(200*time.Millisecond),
//	    bmExt.WithTrace("req-abc-123"),
//	    bmExt.WithSlowCallback(func(m bmExt.QueryMetric) {
//	        log.Printf("slow sql: %s [%v] trace=%s", m.SQL, m.Elapsed, m.TraceID)
//	    }),
//	)
package ext

import (
	"context"
	"time"

	"gitee.com/gbatis/gbatis"
	"gitee.com/gbatis/gbatis/baseMapper"
	"gitee.com/gbatis/gbatis/metadata"
)

// QueryMetric 单次查询的可观测信息，传递给 SlowCallback。
type QueryMetric struct {
	Op        string        // 操作类型："SelectList" / "SelectOne" / "Insert" / ...
	Table     string        // 主表名
	SQL       string        // 执行的 SQL
	Vars      []any         // 参数
	Rows      int           // 影响/返回行数
	Elapsed   time.Duration // 耗时
	Err       error         // 错误（nil 表示成功）
	TraceID   string        // 透传的 trace id
	StartTime time.Time     // 开始时间
}

// SlowCallback 慢 SQL / 错误回调。
type SlowCallback func(m QueryMetric)

// OptionFunc ext 包的 Option。
type OptionFunc func(*options)

type options struct {
	slowThreshold time.Duration
	slowCallback  SlowCallback
	traceID       string
}

// WithSlowThreshold 设置慢 SQL 阈值（如 200 * time.Millisecond）。
// 默认 0 = 不启用。
func WithSlowThreshold(d time.Duration) OptionFunc {
	return func(o *options) { o.slowThreshold = d }
}

// WithSlowCallback 设置慢 SQL / 错误回调。
// 不设置且启用了阈值，则只记录到包内默认 logger。
func WithSlowCallback(fn SlowCallback) OptionFunc {
	return func(o *options) { o.slowCallback = fn }
}

// WithTrace 注入 trace id，会出现在 QueryMetric.TraceID 中。
func WithTrace(id string) OptionFunc {
	return func(o *options) { o.traceID = id }
}

// ----------------- context 透传 -----------------

type ctxKey int

const ctxKeyTraceID ctxKey = iota

// NewContext 把 trace id 注入 context。
func NewContext(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, ctxKeyTraceID, traceID)
}

// TraceFromContext 提取 trace id，没有则返回空字符串。
func TraceFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(ctxKeyTraceID).(string); ok {
		return v
	}
	return ""
}

// ----------------- 内部工具 -----------------

func parseOptions(opts []OptionFunc) *options {
	o := &options{}
	for _, fn := range opts {
		fn(o)
	}
	return o
}

// observable 是否启用了任何观测能力。
func (o *options) observable() bool {
	return o != nil && (o.slowThreshold > 0 || o.slowCallback != nil)
}

// measure 采集指标并在条件满足时触发回调。
//
// 老代码完全不走这条路径（observable() == false 时直接 return）。
func measure(op string, db *gbatis.DB, o *options, start time.Time, rows int) {
	if !o.observable() {
		return
	}
	m := QueryMetric{
		Op:        op,
		SQL:       db.Statement.SQL.String(),
		Vars:      db.Statement.Vars,
		Rows:      rows,
		Elapsed:   time.Since(start),
		TraceID:   o.traceID,
		StartTime: start,
	}
	if db.Statement.Table != "" {
		m.Table = db.Statement.Table
	}
	if db.Error != nil {
		m.Err = db.Error
	}
	if o.slowThreshold > 0 && m.Elapsed >= o.slowThreshold {
		if cb := o.slowCallback; cb != nil {
			safeCall(cb, m)
		}
	}
}

// safeCall 异步执行回调，避免回调 panic / 慢影响主流程。
func safeCall(cb SlowCallback, m QueryMetric) {
	go func() {
		defer func() { _ = recover() }()
		cb(m)
	}()
}

// ----------------- 包级包装 API（与 baseMapper 同名同签名） -----------------
//
// 这些函数与 baseMapper.* 完全相同的入参和返回值，
// 只是多了 opts ...OptionFunc 用于启用观测。
//
// 选择"包装而非侵入"的原因：
//   - 不修改 baseMapper 现有函数 → 老代码 0 改动
//   - 新代码按需 import ext → 渐进式启用

// SelectList 查询多条记录（带可观测）
func SelectList[T any](q *baseMapper.QueryCond[T], opts ...OptionFunc) ([]*T, *gbatis.DB) {
	o := parseOptions(opts)
	if !o.observable() {
		// 零开销路径：直接调底层
		return baseMapper.SelectList(q)
	}
	start := time.Now()
	list, db := baseMapper.SelectList(q)
	measure("SelectList", db, o, start, len(list))
	return list, db
}

// SelectOne 查询单条记录（带可观测）
func SelectOne[T any](q *baseMapper.QueryCond[T], opts ...OptionFunc) (*T, *gbatis.DB) {
	o := parseOptions(opts)
	if !o.observable() {
		return baseMapper.SelectOne(q)
	}
	start := time.Now()
	entity, db := baseMapper.SelectOne(q)
	rows := 0
	if entity != nil {
		rows = 1
	}
	measure("SelectOne", db, o, start, rows)
	return entity, db
}

// SelectById 按 ID 查询（带可观测）
func SelectById[T any](id any, opts ...OptionFunc) (*T, *gbatis.DB) {
	o := parseOptions(opts)
	if !o.observable() {
		return baseMapper.SelectById[T](id)
	}
	start := time.Now()
	entity, db := baseMapper.SelectById[T](id)
	rows := 0
	if entity != nil {
		rows = 1
	}
	measure("SelectById", db, o, start, rows)
	return entity, db
}

// SelectPage 分页查询（带可观测）
func SelectPage[T any](page *metadata.Page[T], q *baseMapper.QueryCond[T], opts ...OptionFunc) (*metadata.Page[T], *gbatis.DB) {
	o := parseOptions(opts)
	if !o.observable() {
		return baseMapper.SelectPage(page, q)
	}
	start := time.Now()
	p, db := baseMapper.SelectPage(page, q)
	rows := 0
	if p != nil {
		rows = len(p.Records)
	}
	measure("SelectPage", db, o, start, rows)
	return p, db
}

// SelectCount 计数（带可观测）
func SelectCount[T any](q *baseMapper.QueryCond[T], opts ...OptionFunc) (int64, *gbatis.DB) {
	o := parseOptions(opts)
	if !o.observable() {
		return baseMapper.SelectCount(q)
	}
	start := time.Now()
	n, db := baseMapper.SelectCount(q)
	measure("SelectCount", db, o, start, int(n))
	return n, db
}

// Insert 插入（带可观测）
func Insert[T any](entity *T, opts ...OptionFunc) *gbatis.DB {
	o := parseOptions(opts)
	if !o.observable() {
		return baseMapper.Insert(entity)
	}
	start := time.Now()
	db := baseMapper.Insert(entity)
	measure("Insert", db, o, start, int(db.RowsAffected))
	return db
}

// UpdateById 按 ID 更新（带可观测）
func UpdateById[T any](entity *T, opts ...OptionFunc) *gbatis.DB {
	o := parseOptions(opts)
	if !o.observable() {
		return baseMapper.UpdateById(entity)
	}
	start := time.Now()
	db := baseMapper.UpdateById(entity)
	measure("UpdateById", db, o, start, int(db.RowsAffected))
	return db
}

// Update 按条件更新（带可观测）
func Update[T any](q *baseMapper.QueryCond[T], opts ...OptionFunc) *gbatis.DB {
	o := parseOptions(opts)
	if !o.observable() {
		return baseMapper.Update(q)
	}
	start := time.Now()
	db := baseMapper.Update(q)
	measure("Update", db, o, start, int(db.RowsAffected))
	return db
}

// DeleteById 按 ID 删除（带可观测）
func DeleteById[T any](id any, opts ...OptionFunc) *gbatis.DB {
	o := parseOptions(opts)
	if !o.observable() {
		return baseMapper.DeleteById[T](id)
	}
	start := time.Now()
	db := baseMapper.DeleteById[T](id)
	measure("DeleteById", db, o, start, int(db.RowsAffected))
	return db
}

// Delete 按条件删除（带可观测）
func Delete[T any](q *baseMapper.QueryCond[T], opts ...OptionFunc) *gbatis.DB {
	o := parseOptions(opts)
	if !o.observable() {
		return baseMapper.Delete(q)
	}
	start := time.Now()
	db := baseMapper.Delete(q)
	measure("Delete", db, o, start, int(db.RowsAffected))
	return db
}

// ----------------- 兼容标记（防止 sync 误删） -----------------