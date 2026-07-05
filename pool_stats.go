// ==========================================
// gbatis PoolStats (v1.0.30+)
// ==========================================
// 实时 QPS / 连接数 / 慢查询统计 + 运行时调参
//
// 用法:
//   db.Use(gbatis.NewPoolStatsPlugin())
//
//   // 实时获取
//   stats := gbatis.GetPoolStats()
//   // {"qps": 123.4, "open_conns": 5, "idle_conns": 3, "slow_queries": 2}
//
//   // 运行时调参
//   gbatis.SetMaxOpenConns(db, 100)

package gbatis

import (
	"context"
	"database/sql"
	"sync"
	"sync/atomic"
	"time"
)

// PoolStatsConfig 配置
type PoolStatsConfig struct {
	SlowThreshold time.Duration // 慢查询阈值, 默认 200ms
	WindowSeconds int           // QPS 滑动窗口, 默认 60s
}

// PoolStatsPlugin
type PoolStatsPlugin struct {
	cfg PoolStatsConfig

	// QPS 滑动窗口
	mu       sync.RWMutex
	window   []time.Time // 最近 N 秒的 query 时间戳

	// 计数
	totalQueries   atomic.Int64
	slowQueries    atomic.Int64
	selectQueries  atomic.Int64
	updateQueries  atomic.Int64
	deleteQueries  atomic.Int64
	insertQueries  atomic.Int64
	errorQueries   atomic.Int64
	totalLatencyUs atomic.Int64 // 总耗时 (us)
	maxLatencyUs   atomic.Int64 // 最大耗时 (us)
}

// NewPoolStatsPlugin
func NewPoolStatsPlugin(cfg ...PoolStatsConfig) *PoolStatsPlugin {
	c := PoolStatsConfig{
		SlowThreshold: 200 * time.Millisecond,
		WindowSeconds: 60,
	}
	if len(cfg) > 0 {
		if cfg[0].SlowThreshold > 0 {
			c.SlowThreshold = cfg[0].SlowThreshold
		}
		if cfg[0].WindowSeconds > 0 {
			c.WindowSeconds = cfg[0].WindowSeconds
		}
	}
	return &PoolStatsPlugin{cfg: c, window: make([]time.Time, 0)}
}

// Name
func (p *PoolStatsPlugin) Name() string {
	return "gbatis:pool_stats"
}

// Initialize
func (p *PoolStatsPlugin) Initialize(db *DB) error {
	// 注册到 before/after 钩子
	if err := db.Callback().Query().Before("gbatis:query").Register("gbatis:pool_stats:before", p.beforeQuery); err != nil {
		return err
	}
	if err := db.Callback().Query().After("gbatis:query").Register("gbatis:pool_stats:after", p.afterQuery); err != nil {
		return err
	}
	if err := db.Callback().Create().Before("gbatis:create").Register("gbatis:pool_stats:before", p.beforeQuery); err != nil {
		return err
	}
	if err := db.Callback().Create().After("gbatis:create").Register("gbatis:pool_stats:after", p.afterQuery); err != nil {
		return err
	}
	if err := db.Callback().Update().Before("gbatis:update").Register("gbatis:pool_stats:before", p.beforeQuery); err != nil {
		return err
	}
	if err := db.Callback().Update().After("gbatis:update").Register("gbatis:pool_stats:after", p.afterQuery); err != nil {
		return err
	}
	if err := db.Callback().Delete().Before("gbatis:delete").Register("gbatis:pool_stats:before", p.beforeQuery); err != nil {
		return err
	}
	if err := db.Callback().Delete().After("gbatis:delete").Register("gbatis:pool_stats:after", p.afterQuery); err != nil {
		return err
	}
	return nil
}

func (p *PoolStatsPlugin) beforeQuery(db *DB) {
	if db == nil || db.Statement == nil {
		return
	}
	if db.Statement.Context == nil {
		db.Statement.Context = context.Background()
	}
	db.Statement.Context = context.WithValue(db.Statement.Context, psStartKey{}, time.Now())
}

func (p *PoolStatsPlugin) afterQuery(db *DB) {
	if db == nil || db.Statement == nil || db.Statement.Context == nil {
		return
	}
	startVal := db.Statement.Context.Value(psStartKey{})
	start, ok := startVal.(time.Time)
	if !ok {
		return
	}
	elapsed := time.Since(start)

	// 计数
	p.totalQueries.Add(1)
	us := elapsed.Microseconds()
	p.totalLatencyUs.Add(us)
	for {
		old := p.maxLatencyUs.Load()
		if us <= old {
			break
		}
		if p.maxLatencyUs.CompareAndSwap(old, us) {
			break
		}
	}
	if elapsed >= p.cfg.SlowThreshold {
		p.slowQueries.Add(1)
	}

	// 滑动窗口
	p.mu.Lock()
	p.window = append(p.window, time.Now())
	// trim
	cutoff := time.Now().Add(-time.Duration(p.cfg.WindowSeconds) * time.Second)
	for len(p.window) > 0 && p.window[0].Before(cutoff) {
		p.window = p.window[1:]
	}
	p.mu.Unlock()
}

// PoolStatsResult 统计结果
type PoolStatsResult struct {
	QPS             float64
	TotalQueries    int64
	SlowQueries     int64
	MaxLatencyMs    int64
	AvgLatencyMs    int64
	SelectQueries   int64
	UpdateQueries   int64
	DeleteQueries   int64
	InsertQueries   int64
	ErrorQueries    int64
}

// GetPoolStats 获取当前统计
func (p *PoolStatsPlugin) GetPoolStats() PoolStatsResult {
	p.mu.RLock()
	windowSize := len(p.window)
	p.mu.RUnlock()

	total := p.totalQueries.Load()
	avgMs := int64(0)
	if total > 0 {
		avgMs = p.totalLatencyUs.Load() / total / 1000
	}

	var qps float64
	if windowSize > 0 {
		qps = float64(windowSize) / float64(p.cfg.WindowSeconds)
	}

	return PoolStatsResult{
		QPS:           qps,
		TotalQueries:  total,
		SlowQueries:   p.slowQueries.Load(),
		MaxLatencyMs:  p.maxLatencyUs.Load() / 1000,
		AvgLatencyMs:  avgMs,
		SelectQueries: p.selectQueries.Load(),
		UpdateQueries: p.updateQueries.Load(),
		DeleteQueries: p.deleteQueries.Load(),
		InsertQueries: p.insertQueries.Load(),
		ErrorQueries:  p.errorQueries.Load(),
	}
}

// Reset 重置
func (p *PoolStatsPlugin) Reset() {
	p.totalQueries.Store(0)
	p.slowQueries.Store(0)
	p.selectQueries.Store(0)
	p.updateQueries.Store(0)
	p.deleteQueries.Store(0)
	p.insertQueries.Store(0)
	p.errorQueries.Store(0)
	p.totalLatencyUs.Store(0)
	p.maxLatencyUs.Store(0)
	p.mu.Lock()
	p.window = p.window[:0]
	p.mu.Unlock()
}

type psStartKey struct{}

// ============== 运行时调参 ==============

// SetMaxOpenConns 运行时调整最大连接数
//
// 用法: gbatis.SetMaxOpenConns(db, 100)
func SetMaxOpenConns(db *DB, n int) error {
	pool, ok := db.ConnPool.(interface {
		SetMaxOpenConns(int)
	})
	if !ok {
		return errNotAdjustable
	}
	pool.SetMaxOpenConns(n)
	return nil
}

// SetMaxIdleConns 运行时调整最大空闲连接数
func SetMaxIdleConns(db *DB, n int) error {
	pool, ok := db.ConnPool.(interface {
		SetMaxIdleConns(int)
	})
	if !ok {
		return errNotAdjustable
	}
	pool.SetMaxIdleConns(n)
	return nil
}

// SetConnMaxLifetime 运行时调整连接最长生命周期
func SetConnMaxLifetime(db *DB, d time.Duration) error {
	pool, ok := db.ConnPool.(interface {
		SetConnMaxLifetime(time.Duration)
	})
	if !ok {
		return errNotAdjustable
	}
	pool.SetConnMaxLifetime(d)
	return nil
}

// GetConnPoolStats 获取底层 sql.DB 统计
//
// 返回: open/idle/in-use 数量
func GetConnPoolStats(db *DB) (sql.DBStats, error) {
	pool, ok := db.ConnPool.(*sql.DB)
	if !ok {
		return sql.DBStats{}, errNotSQLDB
	}
	return pool.Stats(), nil
}

var (
	errNotAdjustable = &PoolError{msg: "ConnPool 不支持运行时调参"}
	errNotSQLDB      = &PoolError{msg: "ConnPool 不是 *sql.DB"}
)

type PoolError struct{ msg string }

func (e *PoolError) Error() string { return "gbatis: " + e.msg }

// 全局 plugin 引用
var globalPoolStats *PoolStatsPlugin

// UsePoolStats 全局注册
func UsePoolStats() *PoolStatsPlugin {
	if globalPoolStats == nil {
		globalPoolStats = NewPoolStatsPlugin()
	}
	return globalPoolStats
}

// GetPoolStats 全局获取
func GetPoolStats() PoolStatsResult {
	if globalPoolStats == nil {
		return PoolStatsResult{}
	}
	return globalPoolStats.GetPoolStats()
}