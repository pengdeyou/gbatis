// Package engine 提供数据库引擎、连接池与事务管理。
//
// Engine 是执行入口，Tx 是事务句柄，两者都实现 Executor 接口，
// 使 CRUD 代码可同时用于普通连接与事务。
package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"gitee.com/gbatis/gbatis/v2/cache"
	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/interceptor"
)

// Config 是引擎配置。
type Config struct {
	// Dialect 数据库方言，默认按驱动名推断。
	Dialect dialect.Dialect
	// MaxOpenConns 最大连接数，0 表示不限制。
	MaxOpenConns int
	// MaxIdleConns 最大空闲连接数。
	MaxIdleConns int
	// ConnMaxLifetime 连接最长存活时间。
	ConnMaxLifetime time.Duration
	// Logger 慢查询与错误日志钩子。
	Logger Logger
	// Clock 可注入的时钟，便于测试。
	Clock func() time.Time
	// Cache 二级缓存（跨 Session 共享），nil 表示不启用。
	Cache cache.Cache
	// CacheTTL 二级缓存过期时间，0 表示不过期。
	CacheTTL time.Duration
	// Interceptors SQL 拦截器链，按注册顺序生效。
	Interceptors []interceptor.Interceptor
}

// Logger 是引擎日志接口。
type Logger interface {
	// Debug 记录调试日志。
	Debug(format string, args ...any)
	// Warn 记录警告。
	Warn(format string, args ...any)
	// Error 记录错误。
	Error(format string, args ...any)
}

// nopLogger 是默认的空日志实现。
type nopLogger struct{}

func (nopLogger) Debug(string, ...any) {}
func (nopLogger) Warn(string, ...any)  {}
func (nopLogger) Error(string, ...any) {}

// Engine 是 gbatis 的执行入口，持有连接池与方言配置。
type Engine struct {
	db      *sql.DB
	dialect dialect.Dialect
	cfg     Config
	mu      sync.RWMutex
	// cache 二级缓存（命名空间组织，写入整表失效）
	cache *cache.NamespaceCache
	// interceptors SQL 拦截器链
	interceptors *interceptor.Chain
	// cacheTTL 二级缓存过期时间
	cacheTTL time.Duration
}

// Open 按数据源字符串打开引擎。
//
//	engine, err := gbatis.Open("mysql", "user:pass@tcp(127.0.0.1:3306)/db")
func Open(driverName, dsn string, opts ...Option) (*Engine, error) {
	cfg := Config{Logger: nopLogger{}}
	for _, o := range opts {
		o(&cfg)
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("gbatis: 打开数据源失败: %w", err)
	}
	if cfg.MaxOpenConns > 0 {
		db.SetMaxOpenConns(cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns > 0 {
		db.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetime > 0 {
		db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	}
	dl := cfg.Dialect
	if dl == nil {
		dl = DialectFor(driverName)
	}
	e := &Engine{db: db, dialect: dl, cfg: cfg, cacheTTL: cfg.CacheTTL}
	if cfg.Cache != nil {
		e.cache = cache.NewNamespaceCache(cfg.Cache)
	}
	e.interceptors = interceptor.NewChain(cfg.Interceptors...)
	return e, nil
}

// NewEngine 用已有 *sql.DB 构造引擎。
func NewEngine(db *sql.DB, dl dialect.Dialect, opts ...Option) *Engine {
	cfg := Config{Logger: nopLogger{}, Dialect: dl}
	for _, o := range opts {
		o(&cfg)
	}
	if cfg.Dialect == nil {
		cfg.Dialect = dialect.MySQLDialect{}
	}
	e := &Engine{db: db, dialect: cfg.Dialect, cfg: cfg, cacheTTL: cfg.CacheTTL}
	if cfg.Cache != nil {
		e.cache = cache.NewNamespaceCache(cfg.Cache)
	}
	e.interceptors = interceptor.NewChain(cfg.Interceptors...)
	return e
}

// Option 是引擎配置选项。
type Option func(*Config)

// WithDialect 指定方言。
func WithDialect(d dialect.Dialect) Option { return func(c *Config) { c.Dialect = d } }

// WithMaxOpenConns 设置最大连接数。
func WithMaxOpenConns(n int) Option { return func(c *Config) { c.MaxOpenConns = n } }

// WithMaxIdleConns 设置最大空闲连接数。
func WithMaxIdleConns(n int) Option { return func(c *Config) { c.MaxIdleConns = n } }

// WithConnMaxLifetime 设置连接最长存活时间。
func WithConnMaxLifetime(d time.Duration) Option { return func(c *Config) { c.ConnMaxLifetime = d } }

// WithLogger 设置日志实现。
func WithLogger(l Logger) Option { return func(c *Config) { c.Logger = l } }

// WithClock 注入时钟，便于测试时间戳字段。
func WithClock(fn func() time.Time) Option { return func(c *Config) { c.Clock = fn } }

// WithCache 启用二级缓存。
func WithCache(c cache.Cache) Option { return func(cfg *Config) { cfg.Cache = c } }

// WithCacheTTL 设置二级缓存过期时间。
func WithCacheTTL(d time.Duration) Option { return func(cfg *Config) { cfg.CacheTTL = d } }

// WithInterceptors 注册 SQL 拦截器（按注册顺序链式生效）。
func WithInterceptors(items ...interceptor.Interceptor) Option {
	return func(cfg *Config) { cfg.Interceptors = append(cfg.Interceptors, items...) }
}

// DialectFor 按驱动名推断方言。
func DialectFor(driverName string) dialect.Dialect {
	switch driverName {
	case "postgres", "pgx", "pq":
		return dialect.PostgresDialect{}
	case "sqlite", "sqlite3":
		return dialect.SQLiteDialect{}
	default:
		return dialect.MySQLDialect{}
	}
}

// DB 暴露底层 *sql.DB，便于使用连接池高级特性。
func (e *Engine) DB() *sql.DB { return e.db }

// Dialect 返回当前方言。
func (e *Engine) Dialect() dialect.Dialect { return e.dialect }

// Close 关闭连接池。
func (e *Engine) Close() error { return e.db.Close() }

// Cache 返回二级缓存，未启用时返回 nil。
func (e *Engine) Cache() *cache.NamespaceCache { return e.cache }

// SetInterceptors 设置拦截器链（运行时可替换）。
func (e *Engine) SetInterceptors(items ...interceptor.Interceptor) {
	e.interceptors = interceptor.NewChain(items...)
}

// Interceptors 返回拦截器链。
func (e *Engine) Interceptors() *interceptor.Chain { return e.interceptors }

// ApplyInterceptors 对 SQL 执行拦截器链改写。
func (e *Engine) ApplyInterceptors(ctx context.Context, sql string, args []any, kind interceptor.Kind) (string, []any, error) {
	if e.interceptors == nil || e.interceptors.Len() == 0 {
		return sql, args, nil
	}
	c := &interceptor.Context{
		SQL:     sql,
		Args:    args,
		Kind:    kind,
		Table:   interceptor.ParseTable(sql),
		Dialect: e.dialect,
	}
	if err := e.interceptors.Intercept(ctx, c); err != nil {
		return "", nil, err
	}
	return c.SQL, c.Args, nil
}

// CacheTTL 返回二级缓存过期时间。
func (e *Engine) CacheTTL() time.Duration { return e.cacheTTL }

// ClearCache 清空二级缓存。
func (e *Engine) ClearCache() {
	if e.cache != nil {
		e.cache.Clear()
	}
}

// invalidateTable 写入操作后清空该表的二级缓存（整表失效）。
func (e *Engine) InvalidateTable(table string) {
	if e.cache != nil {
		e.cache.ClearTable(table)
	}
}

// Ping 探活。
func (e *Engine) Ping(ctx context.Context) error { return e.db.PingContext(ctx) }

// now 返回当前时间，优先使用注入的时钟。
func (e *Engine) now() time.Time {
	if e.cfg.Clock != nil {
		return e.cfg.Clock()
	}
	return time.Now()
}

// Tx 是事务句柄。
type Tx struct {
	tx     *sql.Tx
	engine *Engine
	mu     sync.Mutex
	closed bool
}

// Begin 开启事务。
func (e *Engine) Begin(ctx context.Context) (*Tx, error) {
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("gbatis: 开启事务失败: %w", err)
	}
	return &Tx{tx: tx, engine: e}, nil
}

// TxFunc 在事务中执行函数，出错回滚，成功提交。
func (e *Engine) TxFunc(ctx context.Context, fn func(tx *Tx) error) error {
	tx, err := e.Begin(ctx)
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

// Commit 提交事务。
func (t *Tx) Commit() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return errors.New("gbatis: 事务已结束")
	}
	t.closed = true
	if err := t.tx.Commit(); err != nil {
		return fmt.Errorf("gbatis: 提交事务失败: %w", err)
	}
	return nil
}

// Rollback 回滚事务。
func (t *Tx) Rollback() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	t.closed = true
	return t.tx.Rollback()
}

// Engine 返回事务所属引擎。
func (t *Tx) Engine() *Engine { return t.engine }

// ApplyInterceptors 对 SQL 执行拦截器链改写（委托所属引擎）。
func (t *Tx) ApplyInterceptors(ctx context.Context, sql string, args []any, kind interceptor.Kind) (string, []any, error) {
	return t.engine.ApplyInterceptors(ctx, sql, args, kind)
}

// ApplyInterceptorsIfSupported 在执行器支持拦截时改写 SQL，否则原样返回。
func ApplyInterceptorsIfSupported(ctx context.Context, exec Executor, sql string, args []any, kind interceptor.Kind) (string, []any, error) {
	if ap, ok := exec.(interface {
		ApplyInterceptors(context.Context, string, []any, interceptor.Kind) (string, []any, error)
	}); ok {
		return ap.ApplyInterceptors(ctx, sql, args, kind)
	}
	return sql, args, nil
}

// ExecContext 在事务中执行 SQL。
func (t *Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, query, args...)
}

// QueryContext 在事务中查询。
func (t *Tx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, query, args...)
}

// QueryRowContext 在事务中查询单行。
func (t *Tx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, query, args...)
}

// Engine 是执行器接口，Engine 与 Tx 都实现它，便于 CRUD 复用。
type Executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ExecContext 执行 SQL。
func (e *Engine) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return e.db.ExecContext(ctx, query, args...)
}

// QueryContext 执行查询。
func (e *Engine) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return e.db.QueryContext(ctx, query, args...)
}

// QueryRowContext 执行单行查询。
func (e *Engine) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return e.db.QueryRowContext(ctx, query, args...)
}
