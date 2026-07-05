/*
 * v130 extension 2: Trace + Metrics + FieldTypes + ExecMulti + CrossDialect
 */

package gbatis

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// ============== Trace ==============

// memTracer 测试用 tracer
type memTracer struct {
	mu     sync.Mutex
	spans  []memSpan
	nextID int
}

type memSpan struct {
	Name       string
	StartTime  time.Time
	EndTime    time.Time
	Status     StatusCode
	Attributes map[string]interface{}
	Error      string
	TraceID    string
	SpanID     string
}

type memSpanObj struct {
	parent *memTracer
	name   string
	attrs  map[string]interface{}
	sctx   SpanContext
}

func (s *memSpanObj) End(_ ...SpanOption) {
	s.parent.mu.Lock()
	s.parent.spans = append(s.parent.spans, memSpan{
		Name:       s.name,
		EndTime:    time.Now(),
		Attributes: s.attrs,
		TraceID:    s.sctx.TraceID,
		SpanID:     s.sctx.SpanID,
	})
	s.parent.mu.Unlock()
}
func (s *memSpanObj) SetStatus(c StatusCode, _ string)  { s.attrs["status"] = c }
func (s *memSpanObj) SetAttribute(k string, v interface{}) {
	if s.attrs == nil {
		s.attrs = make(map[string]interface{})
	}
	s.attrs[k] = v
}
func (s *memSpanObj) SetError(e error) {
	if s.attrs == nil {
		s.attrs = make(map[string]interface{})
	}
	s.attrs["error"] = e.Error()
}
func (s *memSpanObj) SpanContext() SpanContext { return s.sctx }

func newMemTracer() *memTracer {
	return &memTracer{}
}

func (t *memTracer) Start(ctx context.Context, name string, opts ...SpanOption) (context.Context, Span) {
	cfg := &spanConfig{}
	for _, o := range opts {
		o(cfg)
	}
	t.mu.Lock()
	t.nextID++
	id := t.nextID
	t.mu.Unlock()
	sctx := SpanContext{
		TraceID:   "trace-" + string(rune('0'+id)),
		SpanID:    "span-" + string(rune('0'+id)),
		IsSampled: true,
	}
	s := &memSpanObj{parent: t, name: name, attrs: cfg.Attributes, sctx: sctx}
	return context.WithValue(ctx, TraceSpanCtxKey, s), s
}

func TestTrace_NopTracer(t *testing.T) {
	RegisterTracer(nil) // reset to nop
	tr := GetTracer()
	if _, ok := tr.(NopTracer); !ok {
		t.Error("nil tracer 应退化为 NopTracer")
	}
}

func TestTrace_Register(t *testing.T) {
	mt := newMemTracer()
	RegisterTracer(mt)
	if GetTracer() != mt {
		t.Error("Register 后 GetTracer 应返回同一实例")
	}
	RegisterTracer(nil)
}

func TestTrace_ContextWithSpan(t *testing.T) {
	mt := newMemTracer()
	ctx, span := mt.Start(context.Background(), "test")
	defer span.End()
	if _, ok := TraceFromCtx(ctx); !ok {
		t.Error("ContextWithSpan 后应能从 ctx 取到 span")
	}
	if _, ok := TraceFromCtx(nil); ok {
		t.Error("nil ctx 不应取到 span")
	}
}

func TestTrace_SpanAttrs(t *testing.T) {
	mt := newMemTracer()
	_, s := mt.Start(context.Background(), "test")
	s.SetAttribute("foo", "bar")
	s.SetStatus(StatusCodeOK, "")
	s.End()

	mt.mu.Lock()
	defer mt.mu.Unlock()
	if len(mt.spans) != 1 {
		t.Fatalf("期望 1 span, 得到 %d", len(mt.spans))
	}
	if mt.spans[0].Attributes["foo"] != "bar" {
		t.Error("属性未保存")
	}
}

func TestSpanContext(t *testing.T) {
	sctx := SpanContext{TraceID: "abc", SpanID: "def", IsSampled: true}
	if sctx.TraceID != "abc" || sctx.SpanID != "def" {
		t.Error("SpanContext 字段读写失败")
	}
}

func TestWithAttribute(t *testing.T) {
	cfg := &spanConfig{}
	WithAttribute("k", "v")(cfg)
	if cfg.Attributes["k"] != "v" {
		t.Error("WithAttribute 失败")
	}
}

func TestWithStartTime(t *testing.T) {
	now := time.Now()
	cfg := &spanConfig{}
	WithStartTime(now)(cfg)
	if !cfg.StartTime.Equal(now) {
		t.Error("WithStartTime 失败")
	}
}

// ============== Metrics ==============

func TestMetricsRegistry(t *testing.T) {
	r := NewMetricsRegistry()
	r.MustRegister(PoolStatsCollector())

	var buf bytes.Buffer
	if err := r.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "gbatis_queries_total") {
		t.Errorf("输出应含 gbatis_queries_total, 实际:\n%s", out)
	}
	if !strings.Contains(out, "# HELP") {
		t.Errorf("输出应含 HELP 行")
	}
	if !strings.Contains(out, "# TYPE") {
		t.Errorf("输出应含 TYPE 行")
	}
}

func TestMetricsHandler(t *testing.T) {
	GetDefaultRegistry().MustRegister(SQLAuditCollector())
	GetDefaultRegistry().MustRegister(OptimisticLockCollector())

	h := MetricsHandler()
	if h == nil {
		t.Error("MetricsHandler 不应返回 nil")
	}
}

func TestLabelFmt(t *testing.T) {
	labels := map[string]string{"b": "2", "a": "1"}
	got := labelFmt(labels)
	if got != `{a="1",b="2"}` {
		t.Errorf("labelFmt 期望 {a=\"1\",b=\"2\"}, 得到 %s", got)
	}
	// 空 label
	if got := labelFmt(nil); got != "" {
		t.Errorf("nil label 应为空, 得到 %s", got)
	}
}

func TestEscapeLabel(t *testing.T) {
	tests := map[string]string{
		`a"b`:  `a\"b`,
		"a\nb": `a\nb`, // 输入换行符, 输出转义后 \n
		`a\b`:  `a\\b`, // 输入反斜杠, 输出 \\
	}
	for in, want := range tests {
		if got := escapeLabel(in); got != want {
			t.Errorf("escapeLabel(%q) 期望 %q, 得到 %q", in, want, got)
		}
	}
}

// ============== FieldTypes ==============

type OrderStatus string

const (
	OrderStatusPending OrderStatus = "PENDING"
	OrderStatusPaid    OrderStatus = "PAID"
)

func TestJSON_Basic(t *testing.T) {
	j := JSONOf([]string{"a", "b", "c"})
	v, err := j.Value()
	if err != nil {
		t.Fatal(err)
	}
	if v.(string) != `["a","b","c"]` {
		t.Errorf("JSON Value() 期望 [\"a\",\"b\",\"c\"], 得到 %v", v)
	}

	var j2 JSON[[]string]
	if err := j2.Scan(`["x","y"]`); err != nil {
		t.Fatal(err)
	}
	if !j2.Valid {
		t.Error("Scan 后 Valid 应为 true")
	}
	if len(j2.Data) != 2 {
		t.Errorf("Scan 后 Data 长度期望 2, 得到 %d", len(j2.Data))
	}
}

func TestJSON_Null(t *testing.T) {
	j := JSONNull[[]string]()
	v, err := j.Value()
	if err != nil {
		t.Fatal(err)
	}
	if v != nil {
		t.Errorf("null 应得 nil, 得到 %v", v)
	}
}

func TestJSON_MarshalJSON(t *testing.T) {
	j := JSONOf(map[string]int{"a": 1})
	b, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	// MarshalJSON 直接序列化 Data, 不暴露 Valid/Raw
	if string(b) != `{"a":1}` {
		t.Errorf("MarshalJSON 输出 %s", b)
	}
}

func TestEnum_Basic(t *testing.T) {
	e := EnumOf(OrderStatusPending)
	v, err := e.Value()
	if err != nil {
		t.Fatal(err)
	}
	if v.(string) != "PENDING" {
		t.Errorf("Enum Value() 期望 PENDING, 得到 %v", v)
	}
	if e.Get() != OrderStatusPending {
		t.Errorf("Get() 期望 PENDING, 得到 %s", e.Get())
	}
}

func TestEnum_Scan(t *testing.T) {
	var e Enum[OrderStatus]
	if err := e.Scan("PAID"); err != nil {
		t.Fatal(err)
	}
	if e.Get() != OrderStatusPaid {
		t.Errorf("Scan 后期望 PAID, 得到 %s", e.Get())
	}
}

func TestEnum_Null(t *testing.T) {
	e := Enum[OrderStatus]{Valid: false}
	v, _ := e.Value()
	if v != nil {
		t.Errorf("Valid=false 的 Enum 应得 nil, 得到 %v", v)
	}
}

func TestTimeRange_Basic(t *testing.T) {
	start := time.Now()
	end := start.Add(time.Hour)
	r := NewTimeRange(start, end)
	if !r.Contains(start.Add(30 * time.Minute)) {
		t.Error("30分钟应包含")
	}
	if r.Contains(end.Add(time.Minute)) {
		t.Error("超过 end 不应包含")
	}
	if r.Duration() != time.Hour {
		t.Errorf("Duration 期望 1h, 得到 %v", r.Duration())
	}
}

func TestTimeRange_Overlaps(t *testing.T) {
	now := time.Now()
	r1 := NewTimeRange(now, now.Add(time.Hour))
	r2 := NewTimeRange(now.Add(30*time.Minute), now.Add(2*time.Hour))
	if !r1.Overlaps(r2) {
		t.Error("应重叠")
	}
	r3 := NewTimeRange(now.Add(2*time.Hour), now.Add(3*time.Hour))
	if r1.Overlaps(r3) {
		t.Error("不相邻不应重叠")
	}
}

func TestTimeRange_ScanValue(t *testing.T) {
	r := NewTimeRange(time.Unix(1000, 0), time.Unix(2000, 0))
	v, _ := r.Value()
	s := v.(string)
	var r2 TimeRange
	if err := r2.Scan(s); err != nil {
		t.Fatal(err)
	}
	if !r2.Start.Equal(r.Start) {
		t.Error("Scan 反序列化失败")
	}
}

// ============== ExecMulti ==============

func TestExecMulti_Empty(t *testing.T) {
	if err := ExecMulti(nil, nil); err != nil {
		t.Error("空 SQL 列表应返回 nil")
	}
}

func TestExecMultiBatch_Empty(t *testing.T) {
	if err := ExecMultiBatch(nil, nil); err != nil {
		t.Error("空 SQL 列表应返回 nil")
	}
	// nil db + 非空 list
	if err := ExecMultiBatch(nil, []interface{}{"SELECT 1"}); err == nil {
		t.Error("nil db + 非空 list 应报错")
	}
}

func TestStoredProcDDL_ToMySQL(t *testing.T) {
	p := StoredProcDDL{
		Name: "GetUser",
		Args: []string{"IN id INT"},
		Body: "SELECT * FROM users WHERE id = id;",
	}
	ddl := p.ToMySQL()
	if !strings.Contains(ddl, "CREATE PROCEDURE GetUser") {
		t.Errorf("DDL 应含 CREATE PROCEDURE, 得到 %s", ddl)
	}
	if !strings.Contains(ddl, "IN id INT") {
		t.Errorf("DDL 应含参数")
	}
}

// ============== CrossDialect ==============

func TestInsertIgnore_MySQL(t *testing.T) {
	c := InsertIgnore("users", []string{"id", "name"}, [][]interface{}{{1, "a"}, {2, "b"}})
	sql, args := c.ToSQL(DialectMySQL)
	if !strings.HasPrefix(sql, "INSERT IGNORE") {
		t.Errorf("MySQL 应以 INSERT IGNORE 开头, 得到 %s", sql)
	}
	if len(args) != 4 {
		t.Errorf("args 期望 4, 得到 %d", len(args))
	}
}

func TestInsertIgnore_Postgres(t *testing.T) {
	c := InsertIgnore("users", []string{"id", "name"}, [][]interface{}{{1, "a"}})
	c.ConflictTarget = []string{"id"}
	sql, _ := c.ToSQL(DialectPostgres)
	if !strings.Contains(sql, "ON CONFLICT (id) DO NOTHING") {
		t.Errorf("PG 应含 ON CONFLICT DO NOTHING, 得到 %s", sql)
	}
}

func TestInsertIgnore_SQLite(t *testing.T) {
	c := InsertIgnore("users", []string{"id", "name"}, [][]interface{}{{1, "a"}})
	sql, _ := c.ToSQL(DialectSQLite)
	if !strings.HasPrefix(sql, "INSERT OR IGNORE") {
		t.Errorf("SQLite 应以 INSERT OR IGNORE 开头, 得到 %s", sql)
	}
}

func TestUpsert_MySQL(t *testing.T) {
	u := Upsert("users",
		[]string{"id"},
		[]string{"name"},
		[]string{"id", "name"},
		[][]interface{}{{1, "alice"}},
	)
	sql, _ := u.ToSQL(DialectMySQL)
	if !strings.Contains(sql, "ON DUPLICATE KEY UPDATE") {
		t.Errorf("MySQL 应含 ON DUPLICATE KEY UPDATE, 得到 %s", sql)
	}
	if !strings.Contains(sql, "VALUES(name)") {
		t.Errorf("MySQL 应含 VALUES(name), 得到 %s", sql)
	}
}

func TestUpsert_Postgres(t *testing.T) {
	u := Upsert("users",
		[]string{"id"},
		[]string{"name"},
		[]string{"id", "name"},
		[][]interface{}{{1, "alice"}},
	)
	sql, _ := u.ToSQL(DialectPostgres)
	if !strings.Contains(sql, "ON CONFLICT (id) DO UPDATE") {
		t.Errorf("PG 应含 ON CONFLICT DO UPDATE, 得到 %s", sql)
	}
	if !strings.Contains(sql, "EXCLUDED.name") {
		t.Errorf("PG 应含 EXCLUDED.name, 得到 %s", sql)
	}
}

func TestNowExpr(t *testing.T) {
	if NowExpr(DialectMySQL) != "NOW()" {
		t.Error("MySQL 应返回 NOW()")
	}
	if NowExpr(DialectSQLite) != "CURRENT_TIMESTAMP" {
		t.Error("SQLite 应返回 CURRENT_TIMESTAMP")
	}
}

func TestBoolExpr(t *testing.T) {
	if BoolExpr(DialectMySQL, true) != "TRUE" {
		t.Error("MySQL TRUE 失败")
	}
	if BoolExpr(DialectSQLite, true) != "1" {
		t.Error("SQLite TRUE 应为 1")
	}
	if BoolExpr(DialectPostgres, false) != "FALSE" {
		t.Error("PG FALSE 失败")
	}
}

func TestFlattenArgs(t *testing.T) {
	rows := [][]interface{}{
		{1, "a"},
		{2, "b"},
	}
	out := flattenArgs(rows)
	if len(out) != 4 {
		t.Errorf("flatten 期望 4, 得到 %d", len(out))
	}
}

// ============== helpers ==============

func TestDetectDialect_NilDB(t *testing.T) {
	defer func() {
		_ = recover()
	}()
	DetectDialect(nil)
}

func TestInParam(t *testing.T) {
	p := InParam("id", 42)
	if p.Dir != ParamIn {
		t.Error("InParam 方向错误")
	}
	if p.Name != "id" {
		t.Error("name 错误")
	}
}

func TestOutParam(t *testing.T) {
	var name string
	p := OutParam("name", &name, "VARCHAR(100)")
	if p.Dir != ParamOut {
		t.Error("OutParam 方向错误")
	}
	if p.OutPtr != &name {
		t.Error("OutPtr 错误")
	}
}

func TestInOutParam(t *testing.T) {
	var x int64 = 5
	p := InOutParam("x", x, &x, "BIGINT")
	if p.Dir != ParamInOut {
		t.Error("InOutParam 方向错误")
	}
}

func TestBuildMySQLCall(t *testing.T) {
	sql := buildMySQLCall("GetUser", []ProcParam{InParam("id", 1)})
	if sql != "CALL GetUser(?)" {
		t.Errorf("CALL 拼接错误: %s", sql)
	}
}

func TestBuildPgFunctionCall(t *testing.T) {
	sql := buildPgFunctionCall("get_user", []ProcParam{InParam("id", 1)})
	if sql != "SELECT * FROM get_user($1)" {
		t.Errorf("PG function 拼接错误: %s", sql)
	}
}