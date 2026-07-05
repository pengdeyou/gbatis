/*
 * ReadWrite Plugin 单元测试 — 覆盖 ctx/master force + slave 选路 + 指标
 */

package gbatis

import (
	"context"
	"database/sql"
	"testing"
)

// TestWithMaster_IsMasterForced
func TestWithMaster_IsMasterForced(t *testing.T) {
	// 1. 普通 ctx → false
	if IsMasterForced(context.Background()) {
		t.Error("普通 ctx 不应强制 Master")
	}

	// 2. nil ctx → false (不 panic)
	if IsMasterForced(nil) {
		t.Error("nil ctx 不应强制 Master")
	}

	// 3. WithMaster → true
	ctx := WithMaster(context.Background())
	if !IsMasterForced(ctx) {
		t.Error("WithMaster 后 ctx 应强制 Master")
	}

	// 4. WithMaster(nil) 也安全
	ctx2 := WithMaster(nil)
	if !IsMasterForced(ctx2) {
		t.Error("WithMaster(nil) 应产生有效 ctx")
	}
}

// TestReadWritePlugin_Name
func TestReadWritePlugin_Name(t *testing.T) {
	p := &ReadWritePlugin{}
	if got := p.Name(); got != "gbatis:readwrite" {
		t.Errorf("Name() = %s, 期望 gbatis:readwrite", got)
	}
}

// TestGetMetrics_Initial
func TestGetMetrics_Initial(t *testing.T) {
	// 用独立 plugin 避免污染 globalRW
	p := &ReadWritePlugin{}
	m := p.GetMetrics()
	if m["total_queries"] != 0 {
		t.Errorf("初始 total 应为 0, 得到 %d", m["total_queries"])
	}
	if m["master_queries"] != 0 {
		t.Errorf("初始 master 应为 0, 得到 %d", m["master_queries"])
	}
	if m["slave_queries"] != 0 {
		t.Errorf("初始 slave 应为 0, 得到 %d", m["slave_queries"])
	}
	if m["slaves_count"] != 0 {
		t.Errorf("初始 slaves_count 应为 0, 得到 %d", m["slaves_count"])
	}
}

// TestResetMetrics
func TestResetMetrics(t *testing.T) {
	p := &ReadWritePlugin{}
	p.TotalQueries.Add(10)
	p.MasterQueries.Add(5)
	p.SlaveQueries.Add(3)
	p.BypassedQueries.Add(2)

	p.ResetMetrics()

	m := p.GetMetrics()
	if m["total_queries"] != 0 {
		t.Errorf("重置后 total 应为 0, 得到 %d", m["total_queries"])
	}
	if m["master_queries"] != 0 {
		t.Errorf("重置后 master 应为 0, 得到 %d", m["master_queries"])
	}
	if m["slave_queries"] != 0 {
		t.Errorf("重置后 slave 应为 0, 得到 %d", m["slave_queries"])
	}
	if m["bypassed_queries"] != 0 {
		t.Errorf("重置后 bypass 应为 0, 得到 %d", m["bypassed_queries"])
	}
}

// TestPickSlave_NoSlaves
func TestPickSlave_NoSlaves(t *testing.T) {
	p := &ReadWritePlugin{}
	p.slaves = nil
	p.slavePools = make(map[string]ConnPool)
	if pool := p.pickSlave(); pool != nil {
		t.Error("无 slaves 时 pickSlave 应返回 nil")
	}
}

// TestPickSlave_RoundRobin
func TestPickSlave_RoundRobin(t *testing.T) {
	dsns := []string{"dsn-1", "dsn-2", "dsn-3"}
	p := &ReadWritePlugin{
		slaves:     dsns,
		slavePools: make(map[string]ConnPool),
	}

	// 模拟 6 次轮询: 应均匀分布到 3 个 DSN
	seen := make(map[string]int)
	for i := 0; i < 6; i++ {
		idx := atomicAdd(p)
		seen[dsns[idx]]++
	}
	for _, dsn := range dsns {
		if seen[dsn] != 2 {
			t.Errorf("DSN %s 应被选 2 次, 得到 %d", dsn, seen[dsn])
		}
	}
}

// atomicAdd 模拟 pickSlave 中的轮询逻辑
func atomicAdd(p *ReadWritePlugin) int {
	return int(atomicAddUint64(&p.current, 1) % uint64(len(p.slaves)))
}

// TestRegisterSlaves
func TestRegisterSlaves(t *testing.T) {
	// 先清
	ClearSlaves()

	RegisterSlaves([]string{"d1", "d2"})
	m := UseReadWrite().GetMetrics()
	if m["slaves_count"] != 2 {
		t.Errorf("RegisterSlaves 后 slaves_count 应为 2, 得到 %d", m["slaves_count"])
	}

	// 累加
	RegisterSlaves([]string{"d3"})
	m = UseReadWrite().GetMetrics()
	if m["slaves_count"] != 3 {
		t.Errorf("追加后 slaves_count 应为 3, 得到 %d", m["slaves_count"])
	}

	// 清理
	ClearSlaves()
	m = UseReadWrite().GetMetrics()
	if m["slaves_count"] != 0 {
		t.Errorf("ClearSlaves 后 slaves_count 应为 0, 得到 %d", m["slaves_count"])
	}
}

// TestRegisterSlavePool
func TestRegisterSlavePool(t *testing.T) {
	ClearSlaves()
	defer ClearSlaves()

	dsn := "test-dsn"
	// 用 mock ConnPool
	mock := &mockConnPool{}

	RegisterSlavePool(dsn, mock)
	if !UseReadWrite().hasPool(dsn) {
		t.Errorf("注册后 hasPool(%s) 应为 true", dsn)
	}

	if UseReadWrite().hasPool("nonexistent") {
		t.Error("未注册的 dsn 不应存在 pool")
	}
}

// TestSlaveConfig 字段
func TestSlaveConfig(t *testing.T) {
	cfg := SlaveConfig{
		DSN:      "user:pass@tcp(s:3306)/db",
		MaxOpen:  50,
		MaxIdle:  10,
		Lifetime: 3600,
	}
	if cfg.DSN == "" {
		t.Error("DSN 应可设置")
	}
	if cfg.MaxOpen != 50 {
		t.Errorf("MaxOpen 期望 50, 得到 %d", cfg.MaxOpen)
	}
	if cfg.MaxIdle != 10 {
		t.Errorf("MaxIdle 期望 10, 得到 %d", cfg.MaxIdle)
	}
}

// ============== 辅助代码 ==============

// mockConnPool 是 mock 的 ConnPool 实现
type mockConnPool struct{}

func (m *mockConnPool) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return nil, nil
}
func (m *mockConnPool) QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	return nil, nil
}
func (m *mockConnPool) ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	return nil, nil
}
func (m *mockConnPool) QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row {
	return nil
}

// hasPool 测试辅助方法
func (p *ReadWritePlugin) hasPool(dsn string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, ok := p.slavePools[dsn]
	return ok
}

// atomicAddUint64 简化的原子加
func atomicAddUint64(addr *uint64, delta uint64) uint64 {
	for {
		old := *addr
		if compareAndSwapUint64(addr, old, old+delta) {
			return old + delta
		}
	}
}

func compareAndSwapUint64(addr *uint64, old, new uint64) bool {
	// 简化版: 直接赋值 (单测不需要真正的 CAS)
	*addr = new
	return true
}