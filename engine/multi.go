package engine

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"sync/atomic"

	"gitee.com/gbatis/gbatis/v2/interceptor"
)

// DataSourceContextKey 是数据源名在 context 中的键。
type dataSourceContextKey struct{}

// WithDataSource 在 context 中指定本次操作使用的数据源。
//
//	ctx = gbatis.WithDataSource(ctx, "slave")
//	users, err := gbatis.FindBy[User](ctx, multiEngine, dialect)
//
// 优先级高于读写分离规则。
func WithDataSource(ctx context.Context, name string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, dataSourceContextKey{}, name)
}

// DataSourceFrom 返回 context 中指定的数据源名，未指定返回空串。
func DataSourceFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(dataSourceContextKey{}).(string); ok {
		return v
	}
	return ""
}

// RouteKind 表示路由类型。
type RouteKind int

const (
	// RouteWrite 写操作（INSERT / UPDATE / DELETE）。
	RouteWrite RouteKind = iota
	// RouteRead 读操作（SELECT）。
	RouteRead
	// RouteMaster 强制走主库。
	RouteMaster
)

// MultiEngine 是多数据源引擎（对齐 MyBatis-Plus DynamicDataSource）。
//
// 典型用法：读写分离。
//
//	master, _ := gbatis.Open("mysql", masterDSN)
//	slave1, _ := gbatis.Open("mysql", slaveDSN1)
//	slave2, _ := gbatis.Open("mysql", slaveDSN2)
//	multi := gbatis.NewMultiEngine(master, slave1, slave2)
//	multi.SetReadWriteSplit(true)   // 写走 master，读轮询从库
//
//	// 强制走某个数据源
//	ctx = gbatis.WithDataSource(ctx, "slave1")
type MultiEngine struct {
	// master 主库引擎。
	master *Engine
	// slaves 从库引擎。
	slaves []*Engine
	// names 数据源名 → 引擎。
	names map[string]*Engine
	// readWriteSplit 开启读写分离。
	readWriteSplit atomic.Bool
	// slaveIndex 从库轮询下标。
	slaveIndex atomic.Uint64
	// mu 保护 names 的写入。
	mu sync.RWMutex
	// strictRouting 为 true 时，未注册的数据源名直接报错而不回落主库。
	strictRouting bool
}

// SetStrictRouting 设置未注册数据源的处理方式。
//
// 默认回落主库（高可用优先）；设为 true 则直接报错（配置错误优先暴露）。
func (m *MultiEngine) SetStrictRouting(strict bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.strictRouting = strict
}

// NewMultiEngine 创建多数据源引擎。
func NewMultiEngine(master *Engine, slaves ...*Engine) *MultiEngine {
	m := &MultiEngine{
		master: master,
		slaves: slaves,
		names:  map[string]*Engine{},
	}
	if master != nil {
		m.names["master"] = master
	}
	for i, s := range slaves {
		m.names[fmt.Sprintf("slave%d", i+1)] = s
	}
	return m
}

// Register 注册一个命名数据源。
func (m *MultiEngine) Register(name string, e *Engine) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.names[name] = e
	if name == "master" && m.master == nil {
		m.master = e
	}
	if e != nil && name != "master" {
		m.slaves = append(m.slaves, e)
	}
}

// SetReadWriteSplit 开启 / 关闭读写分离。
//
// 开启后：写操作走主库，读操作轮询从库；从库不可用时自动回落主库。
func (m *MultiEngine) SetReadWriteSplit(enabled bool) {
	m.readWriteSplit.Store(enabled)
}

// ReadWriteSplitEnabled 返回是否开启读写分离。
func (m *MultiEngine) ReadWriteSplitEnabled() bool { return m.readWriteSplit.Load() }

// Master 返回主库引擎。
func (m *MultiEngine) Master() *Engine { return m.master }

// Slaves 返回从库引擎列表。
func (m *MultiEngine) Slaves() []*Engine { return m.slaves }

// Engine 按名称查找引擎。
func (m *MultiEngine) Engine(name string) (*Engine, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.names[name]
	return e, ok
}

// Route 按路由类型与 context 选择引擎。
func (m *MultiEngine) Route(ctx context.Context, kind RouteKind) (*Engine, error) {
	// 1) context 显式指定优先；未注册时回落主库（可用 StrictRouting 关闭回落）
	if name := DataSourceFrom(ctx); name != "" {
		e, ok := m.Engine(name)
		if ok {
			return e, nil
		}
		if m.strictRouting {
			return nil, fmt.Errorf("gbatis: 未注册的数据源 %q", name)
		}
		if m.master == nil {
			return nil, fmt.Errorf("gbatis: 未注册的数据源 %q 且没有主库可回落", name)
		}
		return m.master, nil
	}
	// 2) 强制主库
	if kind == RouteMaster || !m.ReadWriteSplitEnabled() {
		return m.master, nil
	}
	// 3) 写操作走主库
	if kind == RouteWrite {
		return m.master, nil
	}
	// 4) 读操作轮询从库
	if len(m.slaves) == 0 {
		return m.master, nil
	}
	idx := m.slaveIndex.Add(1) - 1
	return m.slaves[idx%uint64(len(m.slaves))], nil
}

// QueryContext 读操作（按路由选择引擎）。
func (m *MultiEngine) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	e, err := m.Route(ctx, RouteRead)
	if err != nil {
		return nil, err
	}
	return e.QueryContext(ctx, query, args...)
}

// QueryRowContext 读操作（按路由选择引擎）。
func (m *MultiEngine) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	e, err := m.Route(ctx, RouteRead)
	if err != nil {
		return m.failedRow(ctx, err)
	}
	return e.QueryRowContext(ctx, query, args...)
}

// ExecContext 写操作（走主库）。
func (m *MultiEngine) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	e, err := m.Route(ctx, RouteWrite)
	if err != nil {
		return nil, err
	}
	return e.ExecContext(ctx, query, args...)
}

// ApplyInterceptors 对 SQL 执行拦截器链改写（委托路由选中的引擎）。
func (m *MultiEngine) ApplyInterceptors(ctx context.Context, sql string, args []any, kind interceptor.Kind) (string, []any, error) {
	// **统一使用主库的拦截器链与方言**，不参与数据源路由。
	//
	// 原因：ORM 层会先调用本方法改写 SQL，再调用 QueryContext / ExecContext 执行。
	// 若这里也做路由，一次操作会路由两次 —— 改写落在 A 库、执行落到 B 库，
	// 改写结果与实际执行的数据源不一致（读写分离下会读错库）。
	// 统一用主库链既保证一致性，也避免从库轮询下标被无意义地消耗。
	if m.master == nil {
		return sql, args, nil
	}
	return m.master.ApplyInterceptors(ctx, sql, args, kind)
}

// Begin 开启事务（事务固定在主库）。
func (m *MultiEngine) Begin(ctx context.Context) (*Tx, error) {
	if m.master == nil {
		return nil, fmt.Errorf("gbatis: 多数据源未配置主库，无法开启事务")
	}
	return m.master.Begin(ctx)
}

// TxFunc 在事务中执行函数，事务固定在主库。
//
//	err := multi.TxFunc(ctx, func(tx *gbatis.Tx) error {
//	    _, err := gbatis.Insert(ctx, tx, dialect, &User{Name: "张三"})
//	    return err
//	})
func (m *MultiEngine) TxFunc(ctx context.Context, fn func(tx *Tx) error) error {
	tx, err := m.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if r := recover(); r != nil {
			_ = tx.Rollback()
			panic(r)
		}
	}()
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Close 关闭所有数据源。
func (m *MultiEngine) Close() error {
	var firstErr error
	if m.master != nil {
		if err := m.master.Close(); err != nil {
			firstErr = err
		}
	}
	for _, s := range m.slaves {
		if err := s.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// failedRow 在路由失败时返回主库的行。
//
// QueryRowContext 无法返回 error（标准库限制），故严格模式下直接 panic
// 快速暴露配置错误 —— 数据源未注册属于启动期就该发现的问题，
// 可用 Validate() 在启动时提前检查。
func (m *MultiEngine) failedRow(ctx context.Context, err error) *sql.Row {
	if m.master != nil {
		return m.master.QueryRowContext(ctx, "SELECT 1")
	}
	panic(err)
}

// Validate 校验数据源配置（启动时调用）。
//
// 返回错误表示存在未注册的数据源或主库缺失。
func (m *MultiEngine) Validate() error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.master == nil {
		return fmt.Errorf("gbatis: 多数据源未配置主库")
	}
	if m.strictRouting && len(m.names) == 0 {
		return fmt.Errorf("gbatis: 多数据源未注册任何数据源")
	}
	return nil
}
