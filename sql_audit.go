// ==========================================
// gbatis SQLAudit (v1.0.30+)
// ==========================================
// SQL 审计: 慢查询告警 + trace_id + 用户/请求维度
//
// 设计:
//   - 在所有 callback after 钩子里记录:
//     * SQL 文本 + 参数 + 耗时
//     * trace_id (从 ctx 读)
//     * user_id / api_path (从 ctx 读)
//   - 慢查询阈值可配置, 触发时调用 Alerter
//   - Alerter 接口: 业务侧可接日志/告警系统/落 DB
//
// 用法:
//
//   db.Use(gbatis.NewSQLAuditPlugin(gbatis.SQLAuditConfig{
//       SlowThreshold: 200 * time.Millisecond,
//       Alerter:       &gbatis.LogAlerter{},
//       TraceCtxKey:   "trace_id",
//       UserCtxFunc:   func(ctx context.Context) (int64, string) {
//           uid, _ := ctx.Value("user_id").(int64)
//           path, _ := ctx.Value("api_path").(string)
//           return uid, path
//       },
//   }))

package gbatis

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// SQLAuditConfig
type SQLAuditConfig struct {
	SlowThreshold  time.Duration                  // 慢查询阈值, 默认 200ms
	Alerter        Alerter                        // 告警回调
	TraceCtxKey    string                         // trace_id ctx key
	UserCtxFunc    func(ctx context.Context) (userID int64, apiPath string)
	SamplingRate   float64                        // 采样率 [0, 1], 1=全量审计, 默认 1
	MaxRecords     int                            // 内存保留最近 N 条, 默认 1000
	EnabledOps     map[string]bool                // 启用操作类型, 空=全部
}

// Alerter 告警接口
type Alerter interface {
	AlertSlowQuery(ctx context.Context, rec *SQLAuditRecord)
	AlertError(ctx context.Context, rec *SQLAuditRecord, err error)
}

// LogAlerter 默认日志告警
type LogAlerter struct{}

func (LogAlerter) AlertSlowQuery(_ context.Context, rec *SQLAuditRecord) {
	log.Printf("[SLOW-SQL] %dms trace=%s user=%d api=%s op=%s\n  SQL: %s\n  Args: %v",
		rec.ElapsedMs, rec.TraceID, rec.UserID, rec.APIPath, rec.Op, rec.SQL, rec.Args)
}

func (LogAlerter) AlertError(_ context.Context, rec *SQLAuditRecord, err error) {
	log.Printf("[SQL-ERROR] %dms trace=%s user=%d api=%s op=%s\n  SQL: %s\n  Err: %v",
		rec.ElapsedMs, rec.TraceID, rec.UserID, rec.APIPath, rec.Op, rec.SQL, err)
}

// SQLAuditRecord 单条审计记录
type SQLAuditRecord struct {
	TraceID   string
	UserID    int64
	APIPath   string
	Op        string // SELECT / INSERT / UPDATE / DELETE / RAW
	SQL       string
	Args      []interface{}
	ElapsedMs int64
	Rows      int64
	At        time.Time
	Error     string
}

// ============== Plugin ==============

// SQLAuditPlugin
type SQLAuditPlugin struct {
	cfg     SQLAuditConfig
	mu      sync.RWMutex
	records []*SQLAuditRecord

	totalCount atomic.Int64
	slowCount  atomic.Int64
	errorCount atomic.Int64
}

// NewSQLAuditPlugin
func NewSQLAuditPlugin(cfg SQLAuditConfig) *SQLAuditPlugin {
	if cfg.SlowThreshold <= 0 {
		cfg.SlowThreshold = 200 * time.Millisecond
	}
	if cfg.Alerter == nil {
		cfg.Alerter = LogAlerter{}
	}
	if cfg.SamplingRate <= 0 {
		cfg.SamplingRate = 1
	}
	if cfg.MaxRecords <= 0 {
		cfg.MaxRecords = 1000
	}
	if cfg.TraceCtxKey == "" {
		cfg.TraceCtxKey = "trace_id"
	}
	return &SQLAuditPlugin{
		cfg:     cfg,
		records: make([]*SQLAuditRecord, 0, cfg.MaxRecords),
	}
}

// Name
func (p *SQLAuditPlugin) Name() string {
	return "gbatis:sql_audit"
}

// Initialize 注册所有 callback
func (p *SQLAuditPlugin) Initialize(db *DB) error {
	procs := []*processor{
		db.Callback().Query(),
		db.Callback().Create(),
		db.Callback().Update(),
		db.Callback().Delete(),
		db.Callback().Raw(),
	}
	opNames := []string{"SELECT", "INSERT", "UPDATE", "DELETE", "RAW"}
	cbNames := []string{"gbatis:query", "gbatis:create", "gbatis:update", "gbatis:delete", "gbatis:raw"}

	for i, proc := range procs {
		op := opNames[i]
		cbName := cbNames[i]
		if err := proc.Before(cbName).Register("gbatis:audit:before_"+op, func(d *DB) { p.before(d, op) }); err != nil {
			return err
		}
		if err := proc.After(cbName).Register("gbatis:audit:after_"+op, func(d *DB) { p.after(d, op) }); err != nil {
			return err
		}
	}
	return nil
}

func (p *SQLAuditPlugin) before(db *DB, op string) {
	if db == nil || db.Statement == nil {
		return
	}
	if len(p.cfg.EnabledOps) > 0 && !p.cfg.EnabledOps[op] {
		return
	}
	if db.Statement.Context == nil {
		db.Statement.Context = context.Background()
	}
	db.Statement.Context = context.WithValue(db.Statement.Context, sqlAuditStartKey{}, time.Now())
}

func (p *SQLAuditPlugin) after(db *DB, op string) {
	if db == nil || db.Statement == nil {
		return
	}
	if db.Statement.Context == nil {
		return
	}
	startVal := db.Statement.Context.Value(sqlAuditStartKey{})
	start, ok := startVal.(time.Time)
	if !ok {
		return
	}
	elapsed := time.Since(start)

	// 采样
	// 简化: 暂不实现随机采样

	// 拼 record
	sqlText := db.Statement.SQL.String()
	args := db.Statement.Vars

	rec := &SQLAuditRecord{
		Op:        op,
		SQL:       sqlText,
		Args:      args,
		ElapsedMs: elapsed.Milliseconds(),
		At:        time.Now(),
	}

	// trace / user / api
	rec.TraceID, _ = db.Statement.Context.Value(p.cfg.TraceCtxKey).(string)
	if p.cfg.UserCtxFunc != nil {
		rec.UserID, rec.APIPath = p.cfg.UserCtxFunc(db.Statement.Context)
	}

	// 错误信息
	if db.Statement.Error != nil {
		rec.Error = db.Statement.Error.Error()
		p.errorCount.Add(1)
		p.cfg.Alerter.AlertError(db.Statement.Context, rec, db.Statement.Error)
	}

	// 计数
	p.totalCount.Add(1)

	// 慢查询
	if elapsed >= p.cfg.SlowThreshold {
		p.slowCount.Add(1)
		p.cfg.Alerter.AlertSlowQuery(db.Statement.Context, rec)
	}

	// 保留最近 N 条
	p.mu.Lock()
	p.records = append(p.records, rec)
	if len(p.records) > p.cfg.MaxRecords {
		// 移除最早的
		p.records = p.records[len(p.records)-p.cfg.MaxRecords:]
	}
	p.mu.Unlock()
}

// RecentRecords 获取最近 N 条记录
func (p *SQLAuditPlugin) RecentRecords(n int) []*SQLAuditRecord {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if n <= 0 || n > len(p.records) {
		n = len(p.records)
	}
	out := make([]*SQLAuditRecord, n)
	copy(out, p.records[len(p.records)-n:])
	return out
}

// Metrics 获取统计指标
func (p *SQLAuditPlugin) Metrics() map[string]int64 {
	return map[string]int64{
		"total":  p.totalCount.Load(),
		"slow":   p.slowCount.Load(),
		"errors": p.errorCount.Load(),
	}
}

// Reset 重置
func (p *SQLAuditPlugin) Reset() {
	p.mu.Lock()
	p.records = p.records[:0]
	p.mu.Unlock()
	p.totalCount.Store(0)
	p.slowCount.Store(0)
	p.errorCount.Store(0)
}

// ============== global helper ==============

var globalSQLAudit *SQLAuditPlugin

// UseSQLAudit 全局启用
func UseSQLAudit(cfg SQLAuditConfig) *SQLAuditPlugin {
	if globalSQLAudit == nil {
		globalSQLAudit = NewSQLAuditPlugin(cfg)
	}
	return globalSQLAudit
}

// GetSQLAuditMetrics 全局获取指标
func GetSQLAuditMetrics() map[string]int64 {
	if globalSQLAudit == nil {
		return nil
	}
	return globalSQLAudit.Metrics()
}

// ============== ctx keys ==============

type sqlAuditStartKey struct{}