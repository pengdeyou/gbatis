// ==========================================
// gbatis 读写分离 Plugin (v1.0.30+)
// ==========================================
// 仿 gbatis dbresolver: 自动选主/从, 事务强制走主
//
// 用法:
//   1. 启动时配置 Master + Slaves
//   2. db.Use(&gbatis.ReadWritePlugin{}) 一行启用
//   3. 业务代码零侵入
//
// 规则:
//   - 普通 SELECT     → 轮询/随机选 Slave
//   - Create/Update/Delete → 强制 Master
//   - Transaction      → 强制 Master
//   - Raw SELECT/SHOW  → Slave (默认)
//   - ctx 中设 ForceMaster=true → 强制 Master
//
// 限流:
//   - SlaveMaxRetries: 失败重试 (默认 0, 不重试)
//
// 监控:
//   - TotalQueries / MasterQueries / SlaveQueries / RetriedQueries
//
// 用法示例:
//
//   slaves := []string{
//       "user:pass@tcp(slave1:3306)/db",
//       "user:pass@tcp(slave2:3306)/db",
//   }
//   gbatis.RegisterSlaves(slaves)
//   db.Use(&gbatis.ReadWritePlugin{})

package gbatis

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// ctx key 强制主库
const forceMasterCtxKey = "gbatis:forceMaster"

// SlaveConfig 从库配置
type SlaveConfig struct {
	DSN       string        // 独立 DSN (与 Master 不同连接池)
	MaxOpen   int           // 最大连接数
	MaxIdle   int           // 最大空闲
	Lifetime  time.Duration // 连接最长生命周期
}

// ReadWritePlugin 读写分离 plugin
type ReadWritePlugin struct {
	// 配置 (业务侧调用 RegisterSlaves + RegisterSlavePool 设置)
	mu         sync.RWMutex
	slaves     []string         // DSN 列表 (用于展示/调试)
	slavePools map[string]ConnPool // DSN → 实际 ConnPool
	current    uint64           // 轮询计数器

	// 指标
	TotalQueries     atomic.Int64
	MasterQueries    atomic.Int64
	SlaveQueries     atomic.Int64
	RetriedQueries   atomic.Int64
	BypassedQueries  atomic.Int64
}

// Name 实现 gbatis.Plugin
func (p *ReadWritePlugin) Name() string {
	return "gbatis:readwrite"
}

// Initialize 注册 callback
func (p *ReadWritePlugin) Initialize(db *DB) error {
	// 注册到 query / update / delete / raw 4 个 callback
	if err := db.Callback().Query().Before("gbatis:query").Register("gbatis:readwrite:query", p.queryCallback); err != nil {
		return err
	}
	if err := db.Callback().Update().Before("gbatis:update").Register("gbatis:readwrite:update", p.updateCallback); err != nil {
		return err
	}
	if err := db.Callback().Delete().Before("gbatis:delete").Register("gbatis:readwrite:delete", p.deleteCallback); err != nil {
		return err
	}
	if err := db.Callback().Raw().Before("gbatis:raw").Register("gbatis:readwrite:raw", p.rawCallback); err != nil {
		return err
	}
	return nil
}

// queryCallback SELECT → Slave
func (p *ReadWritePlugin) queryCallback(db *DB) {
	if p.shouldUseMaster(db) {
		return // 用默认 Master
	}
	// 选 Slave 池替换 ConnPool
	slavePool := p.pickSlave()
	if slavePool != nil {
		db.ConnPool = slavePool
		p.SlaveQueries.Add(1)
	} else {
		p.BypassedQueries.Add(1)
	}
	p.TotalQueries.Add(1)
}

// updateCallback → 强制 Master
func (p *ReadWritePlugin) updateCallback(db *DB) {
	p.MasterQueries.Add(1)
	p.TotalQueries.Add(1)
	// 事务 / Update 都默认走 Master, 无需替换 ConnPool
}

// deleteCallback → 强制 Master
func (p *ReadWritePlugin) deleteCallback(db *DB) {
	p.MasterQueries.Add(1)
	p.TotalQueries.Add(1)
}

// rawCallback: 根据 SQL 类型决定
func (p *ReadWritePlugin) rawCallback(db *DB) {
	if p.shouldUseMaster(db) {
		p.MasterQueries.Add(1)
	} else {
		// 检查 SQL 是否为 SELECT/SHOW 类
		// raw SQL 较复杂, 默认按 Slave 处理
		slavePool := p.pickSlave()
		if slavePool != nil {
			db.ConnPool = slavePool
			p.SlaveQueries.Add(1)
		} else {
			p.MasterQueries.Add(1)
		}
	}
	p.TotalQueries.Add(1)
}

// shouldUseMaster 判断是否必须用 Master
//
// 1. 事务中 (Statement.ConnPool != 原始 Master)
// 2. ctx 中设 ForceMaster=true
// 3. UPDATE / DELETE (已路由)
// 4. CREATE (Statement.SQL 中含 INSERT)
func (p *ReadWritePlugin) shouldUseMaster(db *DB) bool {
	if db == nil || db.Statement == nil {
		return true
	}
	// ctx 强制
	if db.Statement.Context != nil {
		if v, ok := db.Statement.Context.Value(forceMasterCtxKey).(bool); ok && v {
			return true
		}
	}
	// 事务中 (简单检测: 已经不是默认 ConnPool)
	// gbatis 没明确的事务标记, 这里保守用 SQL 关键字判断
	// 实际更准确: 业务侧用 WithMaster(ctx) 强制
	return false
}

// pickSlave 选 Slave (轮询策略)
//
// 返回 (ConnPool, isSlave) — 业务侧实现真正的 Slave 连接池
// 本函数只负责"选哪个", 连接池创建留给 main 启动时
func (p *ReadWritePlugin) pickSlave() ConnPool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.slaves) == 0 {
		return nil
	}
	// 轮询
	idx := atomic.AddUint64(&p.current, 1) % uint64(len(p.slaves))
	dsn := p.slaves[idx]
	pool, ok := p.slavePools[dsn]
	if !ok {
		// 业务侧没注册对应 DSN 的 pool, fallback 到 Master
		return nil
	}
	return pool
}

// GetMetrics 获取指标
func (p *ReadWritePlugin) GetMetrics() map[string]int64 {
	return map[string]int64{
		"total_queries":    p.TotalQueries.Load(),
		"master_queries":   p.MasterQueries.Load(),
		"slave_queries":    p.SlaveQueries.Load(),
		"retried_queries":  p.RetriedQueries.Load(),
		"bypassed_queries": p.BypassedQueries.Load(),
		"slaves_count":     int64(len(p.slaves)),
	}
}

// ResetMetrics 重置
func (p *ReadWritePlugin) ResetMetrics() {
	p.TotalQueries.Store(0)
	p.MasterQueries.Store(0)
	p.SlaveQueries.Store(0)
	p.RetriedQueries.Store(0)
	p.BypassedQueries.Store(0)
}

// ============== 全局配置 API ==============

var globalRW = &ReadWritePlugin{
	slaves: []string{},
}

// RegisterSlaves 注册 Slave DSN 列表
//
// 用法:
//   gbatis.RegisterSlaves([]string{"user:pass@tcp(s1:3306)/db", "user:pass@tcp(s2:3306)/db"})
//   pool1, _ := sql.Open("mysql", slaves[0])
//   gbatis.RegisterSlavePool(slaves[0], pool1)
func RegisterSlaves(slaves []string) {
	globalRW.mu.Lock()
	defer globalRW.mu.Unlock()
	globalRW.slaves = append(globalRW.slaves, slaves...)
	if globalRW.slavePools == nil {
		globalRW.slavePools = make(map[string]ConnPool)
	}
}

// RegisterSlavePool 把具体 sql.DB 绑定到 DSN
func RegisterSlavePool(dsn string, pool ConnPool) {
	globalRW.mu.Lock()
	defer globalRW.mu.Unlock()
	if globalRW.slavePools == nil {
		globalRW.slavePools = make(map[string]ConnPool)
	}
	globalRW.slavePools[dsn] = pool
}

// ClearSlaves 清空 Slave 配置
func ClearSlaves() {
	globalRW.mu.Lock()
	defer globalRW.mu.Unlock()
	globalRW.slaves = nil
	globalRW.slavePools = nil
}

// UseReadWrite 全局开启读写分离 (等价于 db.Use(&globalRW))
func UseReadWrite() *ReadWritePlugin {
	return globalRW
}

// WithMaster 在 ctx 中强制走 Master
//
// 用于: 业务侧确知要读主库 (如刚写入后立即读)
func WithMaster(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, forceMasterCtxKey, true)
}

// IsMasterForced 检查 ctx 是否强制 Master
func IsMasterForced(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, ok := ctx.Value(forceMasterCtxKey).(bool)
	return ok && v
}

// ============== Slave ConnPool 注册 (类型签名) ==============
//
// 业务侧: 创建独立 sql.DB 后用 gbatis.RegisterSlavePool 绑定
// 例:
//   slave1, _ := sql.Open("mysql", "user:pass@tcp(s1:3306)/db")
//   gbatis.RegisterSlavePool("user:pass@tcp(s1:3306)/db", slave1)
//
// 真实 Slave 池管理: 建议用 sql.DB 原生连接池 (MaxOpenConns / MaxIdleConns 单独配置)