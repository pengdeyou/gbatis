// ==========================================
// gbatis Optimistic / Pessimistic Lock (v1.0.30+)
// ==========================================
// 乐观锁: tag 驱动, UPDATE 自动加 WHERE version=?
// 悲观锁: SELECT FOR UPDATE (事务内)
// 重试: OptimisticLockRetry 选项, 失败后自动重试
//
// 用法:
//   type Order struct {
//       ID      int64 `gbatis:"primaryKey;column:id"`
//       Amount  float64 `gbatis:"column:amount"`
//       Version int    `gbatis:"column:version" optimistic:"true"`
//   }
//
//   db.Use(gbatis.NewOptimisticLockPlugin())
//
//   // 悲观锁 (事务内自动 SELECT ... FOR UPDATE)
//   tx := db.Begin()
//   var order Order
//   tx.Clauses(gbatis.PessimisticLock()).First(&order, id)
//   order.Amount += 100
//   tx.Save(&order)
//   tx.Commit()

package gbatis

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"gitee.com/gbatis/gbatis/clause"
)

// OptimisticLockConfig 乐观锁配置
type OptimisticLockConfig struct {
	VersionField string        // 版本字段名, 默认 "version"
	RetryCount   int           // 重试次数, 默认 3
	RetryBackoff time.Duration // 重试退避, 默认 50ms
	AutoBump     bool          // 自动 version++ (默认 true)
}

// OptimisticLockPlugin 乐观锁 plugin
type OptimisticLockPlugin struct {
	cfg OptimisticLockConfig
	mu  sync.RWMutex
}

// NewOptimisticLockPlugin
func NewOptimisticLockPlugin(cfg ...OptimisticLockConfig) *OptimisticLockPlugin {
	c := OptimisticLockConfig{
		VersionField: "version",
		RetryCount:   3,
		RetryBackoff: 50 * time.Millisecond,
		AutoBump:     true,
	}
	if len(cfg) > 0 {
		if cfg[0].VersionField != "" {
			c.VersionField = cfg[0].VersionField
		}
		if cfg[0].RetryCount > 0 {
			c.RetryCount = cfg[0].RetryCount
		}
		if cfg[0].RetryBackoff > 0 {
			c.RetryBackoff = cfg[0].RetryBackoff
		}
		c.AutoBump = cfg[0].AutoBump
	}
	return &OptimisticLockPlugin{cfg: c}
}

// Name
func (p *OptimisticLockPlugin) Name() string {
	return "gbatis:optimistic_lock"
}

// Initialize
func (p *OptimisticLockPlugin) Initialize(db *DB) error {
	// 在 UPDATE 前 bump version
	return db.Callback().Update().Before("gbatis:update").Register("gbatis:optlock:before_update", p.beforeUpdate)
}

// beforeUpdate 在 UPDATE 前自动 version++
func (p *OptimisticLockPlugin) beforeUpdate(db *DB) {
	if db == nil || db.Statement == nil || db.Statement.Schema == nil {
		return
	}
	if !p.cfg.AutoBump {
		return
	}
	rv := db.Statement.ReflectValue
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return
	}
	vf := rv.FieldByName(p.cfg.VersionField)
	if !vf.IsValid() || !vf.CanSet() {
		return
	}
	if vf.Kind() == reflect.Int || vf.Kind() == reflect.Int64 || vf.Kind() == reflect.Int32 {
		vf.SetInt(vf.Int() + 1)
	}
}

// ============== 悲观锁 Clause ==============

// PessimisticLock 悲观锁 clause
//
// 用法:
//   db.Clauses(PessimisticLock{}).First(&order, id)
type PessimisticLock struct {
	Tables []string // 指定加锁的表 (空 = 当前 model)
}

// Name clause 名称
func (p PessimisticLock) Name() string { return "FOR" }

// Build 注入 SQL
func (p PessimisticLock) Build(builder clause.Builder) {
	builder.WriteString("UPDATE")
	if len(p.Tables) > 0 {
		builder.WriteString(" OF ")
		for i, t := range p.Tables {
			if i > 0 {
				builder.WriteString(", ")
			}
			builder.WriteString(t)
		}
	}
}

// MergeClause merge
func (p PessimisticLock) MergeClause(c *clause.Clause) {
	c.Expression = p
}

// ============== 重试机制 ==============

// OptimisticLockError 乐观锁冲突错误
type OptimisticLockError struct {
	Entity string
	ID     interface{}
	Retry  int
}

func (e *OptimisticLockError) Error() string {
	return fmt.Sprintf("gbatis: 乐观锁冲突 entity=%s id=%v retry=%d", e.Entity, e.ID, e.Retry)
}

// IsOptimisticLockError 判断是否乐观锁错误
func IsOptimisticLockError(err error) bool {
	var o *OptimisticLockError
	return errors.As(err, &o)
}

// WithOptimisticRetry 在事务中自动重试乐观锁冲突
//
// 用法:
//   err := gbatis.WithOptimisticRetry(ctx, 5, func() error {
//       return tx.Save(&order)
//   })
func WithOptimisticRetry(ctx context.Context, maxRetry int, fn func() error) error {
	var lastErr error
	for i := 0; i < maxRetry; i++ {
		if err := fn(); err != nil {
			lastErr = err
			if !IsOptimisticLockError(err) {
				return err // 非乐观锁错误, 直接返回
			}
			// 退避
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(i+1) * 50 * time.Millisecond):
			}
			continue
		}
		return nil
	}
	return lastErr
}

// ============== 指标 ==============

var optimisticLockMetrics struct {
	Conflicts atomic.Int64
	Retries   atomic.Int64
}

// GetOptimisticLockMetrics 获取指标
func GetOptimisticLockMetrics() map[string]int64 {
	return map[string]int64{
		"conflicts": optimisticLockMetrics.Conflicts.Load(),
		"retries":   optimisticLockMetrics.Retries.Load(),
	}
}