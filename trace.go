// ==========================================
// gbatis Trace (OpenTelemetry 兼容) (v1.0.30+)
// ==========================================
// 链路追踪 plugin: 自动包裹每个 SQL 为一个 span, 与 ctx span 关联
//
// 设计: 接口驱动, 业务侧可注入 OpenTelemetry SDK 或其他实现
//
// 用法:
//
//   import (
//       "go.opentelemetry.io/otel"
//       oteltrace "go.opentelemetry.io/otel/trace"
//   )
//
//   // 业务侧注入 tracer
//   tracer := otel.Tracer("gbatis")
//   gbatis.RegisterTracer(&gbatis.OTelTracer{Tracer: tracer})
//
//   db.Use(gbatis.NewTracePlugin())
//
//   // 业务代码: trace 自动从 ctx 继承, SQL 自动包裹为子 span
//   ctx, span := tracer.Start(ctx, "UserService.GetOrder")
//   defer span.End()
//   var order Order
//   db.WithContext(ctx).First(&order, id)  // 自动产生子 span "gbatis.query"

package gbatis

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Tracer 抽象接口 (与 OpenTelemetry Span 接口对齐)
type Tracer interface {
	// Start 创建 span, 返回 ctx 和 span
	Start(ctx context.Context, name string, opts ...SpanOption) (context.Context, Span)
}

// Span span 抽象
type Span interface {
	// End 结束 span
	End(opts ...SpanOption)
	// SetStatus 设置状态
	SetStatus(code StatusCode, description string)
	// SetAttribute 设置属性
	SetAttribute(key string, value interface{})
	// SetError 标记错误
	SetError(err error)
	// SpanContext 取 span context
	SpanContext() SpanContext
}

// SpanContext span 上下文 (用于跨服务传播)
type SpanContext struct {
	TraceID  string
	SpanID   string
	IsSampled bool
}

// StatusCode
type StatusCode int

const (
	StatusCodeUnset StatusCode = 0
	StatusCodeOK    StatusCode = 1
	StatusCodeError StatusCode = 2
)

// SpanOption span 选项
type SpanOption func(*spanConfig)

type spanConfig struct {
	Attributes map[string]interface{}
	StartTime  time.Time
}

// WithAttribute
func WithAttribute(key string, value interface{}) SpanOption {
	return func(c *spanConfig) {
		if c.Attributes == nil {
			c.Attributes = make(map[string]interface{})
		}
		c.Attributes[key] = value
	}
}

// WithStartTime
func WithStartTime(t time.Time) SpanOption {
	return func(c *spanConfig) {
		c.StartTime = t
	}
}

// ============== NopTracer 默认空实现 ==============

// NopTracer 空 tracer (业务侧未注入时使用)
type NopTracer struct{}

// NopSpan 空 span
type NopSpan struct{}

func (NopSpan) End(...SpanOption)                                 {}
func (NopSpan) SetStatus(StatusCode, string)                      {}
func (NopSpan) SetAttribute(string, interface{})                   {}
func (NopSpan) SetError(error)                                    {}
func (NopSpan) SpanContext() SpanContext                           { return SpanContext{} }

// Start
func (NopTracer) Start(ctx context.Context, _ string, _ ...SpanOption) (context.Context, Span) {
	return ctx, NopSpan{}
}

// ============== 全局注册 ==============

var (
	tracerMu   sync.RWMutex
	globalTr   Tracer     = NopTracer{}
	spanCount  int64
)

// RegisterTracer 注册全局 tracer
func RegisterTracer(t Tracer) {
	tracerMu.Lock()
	defer tracerMu.Unlock()
	if t == nil {
		globalTr = NopTracer{}
	} else {
		globalTr = t
	}
}

// GetTracer 取 tracer
func GetTracer() Tracer {
	tracerMu.RLock()
	defer tracerMu.RUnlock()
	return globalTr
}

// TraceSpanCtxKey ctx 中 span 的 key
const TraceSpanCtxKey = "gbatis:trace_span"

// TraceFromCtx 从 ctx 取当前 span
func TraceFromCtx(ctx context.Context) (Span, bool) {
	if ctx == nil {
		return nil, false
	}
	v := ctx.Value(TraceSpanCtxKey)
	if v == nil {
		return nil, false
	}
	s, ok := v.(Span)
	return s, ok
}

// ContextWithSpan 把 span 注入 ctx
func ContextWithSpan(ctx context.Context, span Span) context.Context {
	return context.WithValue(ctx, TraceSpanCtxKey, span)
}

// ============== Plugin ==============

// TracePlugin 链路追踪 plugin
type TracePlugin struct {
	mu        sync.RWMutex
	slowMs    int64
}

// NewTracePlugin
func NewTracePlugin() *TracePlugin {
	return &TracePlugin{slowMs: 500}
}

// Name
func (p *TracePlugin) Name() string {
	return "gbatis:trace"
}

// Initialize 注册 callback
func (p *TracePlugin) Initialize(db *DB) error {
	// 所有 callback (Query/Raw/Create/Update/Delete)
	if err := db.Callback().Query().Before("gbatis:query").Register("gbatis:trace:before", p.before); err != nil {
		return err
	}
	if err := db.Callback().Query().After("gbatis:query").Register("gbatis:trace:after", p.after); err != nil {
		return err
	}
	if err := db.Callback().Create().Before("gbatis:create").Register("gbatis:trace:before", p.before); err != nil {
		return err
	}
	if err := db.Callback().Create().After("gbatis:create").Register("gbatis:trace:after", p.after); err != nil {
		return err
	}
	if err := db.Callback().Update().Before("gbatis:update").Register("gbatis:trace:before", p.before); err != nil {
		return err
	}
	if err := db.Callback().Update().After("gbatis:update").Register("gbatis:trace:after", p.after); err != nil {
		return err
	}
	if err := db.Callback().Delete().Before("gbatis:delete").Register("gbatis:trace:before", p.before); err != nil {
		return err
	}
	if err := db.Callback().Delete().After("gbatis:delete").Register("gbatis:trace:after", p.after); err != nil {
		return err
	}
	if err := db.Callback().Raw().Before("gbatis:raw").Register("gbatis:trace:before", p.before); err != nil {
		return err
	}
	if err := db.Callback().Raw().After("gbatis:raw").Register("gbatis:trace:after", p.after); err != nil {
		return err
	}
	return nil
}

func (p *TracePlugin) before(db *DB) {
	if db == nil || db.Statement == nil {
		return
	}
	tr := GetTracer()
	if tr == nil {
		return
	}
	op := inferOp(db)
	table := ""
	if db.Statement.Schema != nil {
		table = db.Statement.Schema.Table
	}
	spanName := fmt.Sprintf("gbatis.%s %s", op, table)
	ctx, span := tr.Start(db.Statement.Context, spanName,
		WithAttribute("db.system", "gbatis"),
		WithAttribute("db.operation", op),
		WithAttribute("db.table", table),
	)
	db.Statement.Context = ctx
	db.Statement.Context = ContextWithSpan(ctx, span)
	atomicAddInt64(&spanCount, 1)
}

func (p *TracePlugin) after(db *DB) {
	if db == nil || db.Statement == nil || db.Statement.Context == nil {
		return
	}
	span, ok := TraceFromCtx(db.Statement.Context)
	if !ok {
		return
	}
	// SQL + rows
	sqlStr := db.Statement.SQL.String()
	if sqlStr != "" {
		span.SetAttribute("db.statement", sqlStr)
	}
	if db.Statement.Error != nil {
		span.SetError(db.Statement.Error)
		span.SetStatus(StatusCodeError, db.Statement.Error.Error())
	} else {
		span.SetStatus(StatusCodeOK, "")
	}
	span.End()
}

// inferOp 推断操作类型
func inferOp(db *DB) string {
	if db.Statement.SQL.String() != "" {
		sql := db.Statement.SQL.String()
		if len(sql) >= 6 {
			switch sql[:6] {
			case "SELECT":
				return "SELECT"
			case "INSERT":
				return "INSERT"
			case "UPDATE":
				return "UPDATE"
			case "DELETE":
				return "DELETE"
			}
		}
	}
	// fallback
	return "UNKNOWN"
}

// SpanCount 返回累计 span 数 (测试用)
func SpanCount() int64 {
	return atomicAddInt64(&spanCount, 0)
}

func atomicAddInt64(addr *int64, delta int64) int64 {
	for {
		old := *addr
		if atomicCompareAndSwapInt64(addr, old, old+delta) {
			return old + delta
		}
	}
}

func atomicCompareAndSwapInt64(addr *int64, old, new int64) bool {
	if *addr != old {
		return false
	}
	*addr = new
	return true
}