// Package session 提供带缓存的查询作用域。
//
// 一级缓存（Session 级）：同一 Session 内相同的查询只执行一次。
// 二级缓存（engine.Engine 级）：跨 Session 共享，按表命名空间组织，写入该表时整表失效。
//
//	session := engine.NewSession()
//	defer session.Close()
//	users, err := gbatis.SessionFindBy[User](ctx, session, gbatis.Eq("status", 1))
package session

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"gitee.com/gbatis/gbatis/v2/cache"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/metadata"
	"gitee.com/gbatis/gbatis/v2/query"
)

// ErrNoRows 表示查询未命中任何记录。
var ErrNoRows = fmt.Errorf("gbatis: 查询未命中记录")

// Session 是带一级缓存与可选事务的查询作用域。
//
// 一级缓存（Session 级）：同一 Session 内相同的查询只执行一次。
// 二级缓存（engine.Engine 级）：跨 Session 共享，按表命名空间组织，
// 写入该表时整表失效。
//
//	session := engine.NewSession()
//	defer session.Close()
//	users, err := gbatis.SessionFindBy[User](ctx, session, gbatis.Eq("status", 1))
type Session struct {
	engine *engine.Engine
	// l1 一级缓存
	l1 *cache.MemoryCache
	// tx 事务句柄，非 nil 时所有操作走事务
	tx *engine.Tx
	// l1TTL 一级缓存过期时间，0 表示不过期。
	l1TTL time.Duration
	// closed 标记
	closed bool
}

// New 创建会话（无事务）。
func New(e *engine.Engine) *Session {
	return &Session{engine: e, l1: cache.NewMemoryCache(0)}
}

// NewWithTx 创建绑定事务的会话。
func NewWithTx(tx *engine.Tx) *Session {
	return &Session{engine: tx.Engine(), l1: cache.NewMemoryCache(0), tx: tx}
}

// WithL1TTL 设置一级缓存过期时间。
func (s *Session) WithL1TTL(ttl time.Duration) *Session {
	s.l1TTL = ttl
	return s
}

// Close 关闭会话，清理一级缓存。
func (s *Session) Close() {
	if s.closed {
		return
	}
	s.closed = true
	s.l1.Clear()
}

// executor 返回当前执行器（有事务用事务，否则用引擎）。
func (s *Session) executor() engine.Executor {
	if s.tx != nil {
		return s.tx
	}
	return s.engine
}

// Tx 返回绑定的事务，非事务会话返回 nil。
func (s *Session) Tx() *engine.Tx { return s.tx }

// Engine 返回底层引擎。
func (s *Session) Engine() *engine.Engine { return s.engine }

// sessionQuery 在会话中构造带缓存的查询。
func (s *Session) sessionQuery(entity any, exprs []expr.Expr, limit int) (*query.RawQuery, *metadata.ModelMeta, string, []any, error) {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return nil, nil, "", nil, err
	}
	q := query.NewRawQuery(meta, s.engine.Dialect())
	q.Where(exprs...)
	if f := meta.SoftDeleteField(); f != nil {
		q.Where(expr.Eq(f.Column, false))
	}
	q.SetLimit(limit)
	sql, args := q.BuildSQL()
	key := cache.Key(meta.Table, meta.Type.String(), sql, args)
	return q, meta, key, args, nil
}

// lookupCache 查询一级与二级缓存。
func (s *Session) lookupCache(table, key string) ([]reflect.Value, bool) {
	if v, ok := s.l1.Get(key); ok {
		if items, ok := v.([]reflect.Value); ok {
			return items, true
		}
	}
	if s.engine.Cache() != nil {
		if v, ok := s.engine.Cache().Get(table, key); ok {
			items, ok := v.([]reflect.Value)
			if !ok {
				return nil, false
			}
			s.l1.Set(key, items, s.l1TTL)
			return items, true
		}
	}
	return nil, false
}

// storeCache 写入一级与二级缓存。
func (s *Session) storeCache(table, key string, items []reflect.Value) {
	s.l1.Set(key, items, s.l1TTL)
	if s.engine.Cache() != nil {
		s.engine.Cache().Set(table, key, items, s.engine.CacheTTL())
	}
}

// SessionFindBy 在会话中按条件查询实体列表（带一级 + 二级缓存）。
func SessionFindBy[T any](ctx context.Context, s *Session, exprs ...expr.Expr) ([]T, error) {
	q, meta, key, _, err := s.sessionQuery(new(T), exprs, 0)
	if err != nil {
		return nil, err
	}
	items, ok := s.lookupCache(meta.Table, key)
	if !ok {
		items, err = q.FindAll(ctx, s.executor())
		if err != nil {
			return nil, err
		}
		s.storeCache(meta.Table, key, items)
	}
	return toTypedSlice[T](items)
}

// SessionFindOneBy 在会话中按条件查询单条实体。
func SessionFindOneBy[T any](ctx context.Context, s *Session, exprs ...expr.Expr) (*T, error) {
	q, meta, key, _, err := s.sessionQuery(new(T), exprs, 1)
	if err != nil {
		return nil, err
	}
	items, ok := s.lookupCache(meta.Table, key)
	if !ok {
		items, err = q.FindAll(ctx, s.executor())
		if err != nil {
			return nil, err
		}
		s.storeCache(meta.Table, key, items)
	}
	if len(items) == 0 {
		return nil, ErrNoRows
	}
	out, err := toTypedSlice[T](items)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

// SessionCount 在会话中统计符合条件的行数。
func SessionCount[T any](ctx context.Context, s *Session, exprs ...expr.Expr) (int64, error) {
	q, meta, key, _, err := s.sessionQuery(new(T), exprs, 0)
	if err != nil {
		return 0, err
	}
	if _, ok := s.lookupCache(meta.Table, key); ok {
		// 命中缓存时按条目数近似不可靠，仍走一次统计
		_ = key
	}
	sql, args := q.BuildSQL()
	countSQL := "SELECT COUNT(*) FROM (" + sql + ") AS gbatis_count"
	var n int64
	if err := s.executor().QueryRowContext(ctx, countSQL, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("gbatis: 统计失败: %w", err)
	}
	return n, nil
}

// toTypedSlice 把反射值切片转换为强类型切片。
func toTypedSlice[T any](items []reflect.Value) ([]T, error) {
	out := make([]T, 0, len(items))
	for _, it := range items {
		elem := it.Elem()
		var zero T
		tv := reflect.ValueOf(&zero).Elem()
		if elem.Type() != tv.Type() {
			return nil, fmt.Errorf("gbatis: 缓存值类型不匹配: %s != %s", elem.Type(), tv.Type())
		}
		tv.Set(elem)
		out = append(out, zero)
	}
	return out, nil
}
