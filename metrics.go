// ==========================================
// gbatis Prometheus Metrics (v1.0.30+)
// ==========================================
// 把 PoolStats / SQLAudit / AuditPlugin 等指标导出为 Prometheus 格式
//
// 设计: 接口驱动, 业务侧可注入 prometheus/client_golang 的 Collector,
//       也可用内置的 MetricsRegistry (零依赖)
//
// 用法:
//
//   // 方案 A: 零依赖, 用内置 registry
//   db.Use(gbatis.NewPoolStatsPlugin())  // 已有
//   db.Use(gbatis.NewSQLAuditPlugin(...))
//   gbatis.GetDefaultRegistry().MustRegister(gbatis.PoolStatsCollector())
//   gbatis.GetDefaultRegistry().MustRegister(gbatis.SQLAuditCollector())
//
//   // HTTP /metrics endpoint
//   http.HandleFunc("/metrics", gbatis.MetricsHandler())
//
//   // 方案 B: 注入官方 prometheus client
//   import "github.com/prometheus/client_golang/prometheus"
//   gbatis.SetMetricsRegistry(&gbatis.PromAdapter{Reg: prometheus.DefaultRegisterer})

package gbatis

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// Metric 指标抽象
type Metric struct {
	Name   string
	Help   string
	Type   string // counter / gauge / histogram / summary
	Value  float64
	Labels map[string]string
}

// MetricsRegistry 指标注册中心
type MetricsRegistry struct {
	mu       sync.RWMutex
	metrics  map[string][]Metric // name -> instances (按 label 区分)
}

// NewMetricsRegistry
func NewMetricsRegistry() *MetricsRegistry {
	return &MetricsRegistry{metrics: make(map[string][]Metric)}
}

// MustRegister 注册 collector
func (r *MetricsRegistry) MustRegister(c Collector) {
	r.Register(c)
}

// Register 注册 collector
func (r *MetricsRegistry) Register(c Collector) error {
	ms := c.Collect()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range ms {
		r.metrics[m.Name] = append(r.metrics[m.Name], m)
	}
	return nil
}

// Gather 输出所有指标 (Prometheus exposition format)
func (r *MetricsRegistry) Gather() []Metric {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Metric
	for _, list := range r.metrics {
		out = append(out, list...)
	}
	return out
}

// WriteTo 写到 writer (Prometheus text format)
func (r *MetricsRegistry) WriteTo(w io.Writer) error {
	ms := r.Gather()
	// 按 name + labels 排序保证稳定输出
	sort.Slice(ms, func(i, j int) bool {
		if ms[i].Name != ms[j].Name {
			return ms[i].Name < ms[j].Name
		}
		return labelString(ms[i].Labels) < labelString(ms[j].Labels)
	})

	// 按 name 分组输出 HELP / TYPE
	emitted := make(map[string]bool)
	for _, m := range ms {
		if !emitted[m.Name] {
			if m.Help != "" {
				fmt.Fprintf(w, "# HELP %s %s\n", m.Name, m.Help)
			}
			if m.Type != "" {
				fmt.Fprintf(w, "# TYPE %s %s\n", m.Name, m.Type)
			}
			emitted[m.Name] = true
		}
		fmt.Fprintf(w, "%s%s %g\n", m.Name, labelFmt(m.Labels), m.Value)
	}
	return nil
}

// ContentType
func (r *MetricsRegistry) ContentType() string {
	return "text/plain; version=0.0.4"
}

// Collector 指标收集器接口
type Collector interface {
	Collect() []Metric
}

// labelFmt 转 Prometheus label format
func labelFmt(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	sb.WriteString("{")
	for i, k := range keys {
		if i > 0 {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, `%s="%s"`, k, escapeLabel(labels[k]))
	}
	sb.WriteString("}")
	return sb.String()
}

func labelString(labels map[string]string) string {
	var keys []string
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString(k)
		sb.WriteString("=")
		sb.WriteString(labels[k])
		sb.WriteString(",")
	}
	return sb.String()
}

func escapeLabel(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}

// ============== 全局 Registry ==============

var defaultRegistry = NewMetricsRegistry()

// GetDefaultRegistry
func GetDefaultRegistry() *MetricsRegistry {
	return defaultRegistry
}

// SetMetricsRegistry 替换默认 registry
func SetMetricsRegistry(r *MetricsRegistry) {
	defaultRegistry = r
}

// MetricsHandler 返回 HTTP handler
//
//   http.Handle("/metrics", gbatis.MetricsHandler())
func MetricsHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", defaultRegistry.ContentType())
		_ = defaultRegistry.WriteTo(w)
	}
}

// ============== 内置 Collectors ==============

// PoolStatsCollector 把全局 PoolStats 转 Prometheus 指标
func PoolStatsCollector() Collector {
	return &poolStatsColl{}
}

type poolStatsColl struct{}

func (c *poolStatsColl) Collect() []Metric {
	stats := GetPoolStats()
	return []Metric{
		{Name: "gbatis_queries_total", Help: "Total queries", Type: "counter", Value: float64(stats.TotalQueries)},
		{Name: "gbatis_slow_queries_total", Help: "Slow queries", Type: "counter", Value: float64(stats.SlowQueries)},
		{Name: "gbatis_query_qps", Help: "Current QPS", Type: "gauge", Value: stats.QPS},
		{Name: "gbatis_query_max_latency_ms", Help: "Max latency (ms)", Type: "gauge", Value: float64(stats.MaxLatencyMs)},
		{Name: "gbatis_query_avg_latency_ms", Help: "Avg latency (ms)", Type: "gauge", Value: float64(stats.AvgLatencyMs)},
	}
}

// SQLAuditCollector 把 SQL 审计指标转 Prometheus
func SQLAuditCollector() Collector {
	return &sqlAuditColl{}
}

type sqlAuditColl struct{}

func (c *sqlAuditColl) Collect() []Metric {
	m := GetSQLAuditMetrics()
	if m == nil {
		return nil
	}
	return []Metric{
		{Name: "gbatis_sql_total", Help: "Total SQL", Type: "counter", Value: float64(m["total"])},
		{Name: "gbatis_sql_slow_total", Help: "Slow SQL", Type: "counter", Value: float64(m["slow"])},
		{Name: "gbatis_sql_errors_total", Help: "SQL errors", Type: "counter", Value: float64(m["errors"])},
	}
}

// OptimisticLockCollector
func OptimisticLockCollector() Collector {
	return &optLockColl{}
}

type optLockColl struct{}

func (c *optLockColl) Collect() []Metric {
	m := GetOptimisticLockMetrics()
	return []Metric{
		{Name: "gbatis_optimistic_lock_conflicts_total", Help: "Lock conflicts", Type: "counter", Value: float64(m["conflicts"])},
		{Name: "gbatis_optimistic_lock_retries_total", Help: "Lock retries", Type: "counter", Value: float64(m["retries"])},
	}
}

// ============== 接入示例 (业务侧根据框架选) ==============
//
// # 官方 prometheus 客户端
// import "github.com/prometheus/client_golang/prometheus"
// import "github.com/prometheus/client_golang/prometheus/promhttp"
//
// // 1. 把 gbatis 指标接入 prometheus
// pTotal := prometheus.NewCounterVec(prometheus.CounterOpts{
//     Name: "gbatis_queries_total", Help: "Total",
// }, []string{"op"})
// prometheus.MustRegister(pTotal)
// gbatis.OnAfterQuery(func(op string) { pTotal.WithLabelValues(op).Inc() })
//
// // 2. /metrics endpoint
// http.Handle("/metrics", promhttp.Handler())
//
// # Gin
// r.GET("/metrics", gin.WrapH(promhttp.Handler()))

var _ = http.StatusOK // keep net/http import (handler 相关)