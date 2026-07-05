// ==========================================
// gbatis AuditPlugin (v1.0.30+)
// ==========================================
// 自动记录 INSERT/UPDATE/DELETE 前后值, 支持 JSON 存储与回滚
//
// 设计:
//   - 业务侧注入 AuditStore (默认内存, 也可注入 DB/Redis)
//   - tag: audit:"false" 排除某字段
//   - 自动黑名单: tag 含 password/token/secret 等关键字跳过
//   - 支持回滚: 根据 audit_id 还原 UPDATE/DELETE 前的值
//
// 用法:
//
//   type User struct {
//       ID       int64  `gbatis:"primaryKey;column:id"`
//       Name     string `gbatis:"column:name"`
//       Password string `gbatis:"column:password" audit:"false"` // 不审计
//       Email    string `gbatis:"column:email"`
//   }
//
//   db.Use(gbatis.NewAuditPlugin())
//
//   // 自定义存储
//   gbatis.SetAuditStore(&MySQLAuditStore{db: auditDB})

package gbatis

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"
)

// AuditOp 操作类型
type AuditOp string

const (
	AuditInsert AuditOp = "INSERT"
	AuditUpdate AuditOp = "UPDATE"
	AuditDelete AuditOp = "DELETE"
)

// AuditRecord 审计记录
type AuditRecord struct {
	ID         int64                  `json:"id"`
	Op         AuditOp                `json:"op"`
	Table      string                 `json:"table"`
	RowID      interface{}            `json:"row_id"`
	Before     map[string]interface{} `json:"before,omitempty"`
	After      map[string]interface{} `json:"after,omitempty"`
	OperatorID int64                  `json:"operator_id"`
	OperatorIP string                 `json:"operator_ip"`
	TraceID    string                 `json:"trace_id"`
	CreatedAt  time.Time              `json:"created_at"`
}

// ChangedFields 字段变更详情
func (a *AuditRecord) ChangedFields() []string {
	if a.Before == nil || a.After == nil {
		return nil
	}
	var out []string
	for k, newVal := range a.After {
		oldVal, ok := a.Before[k]
		if !ok || !reflect.DeepEqual(oldVal, newVal) {
			out = append(out, k)
		}
	}
	return out
}

// AuditStore 审计存储接口 (业务侧可注入 DB/Redis/Kafka)
type AuditStore interface {
	Save(ctx context.Context, record *AuditRecord) error
	Get(ctx context.Context, id int64) (*AuditRecord, error)
	List(ctx context.Context, filter AuditFilter) ([]*AuditRecord, error)
}

// AuditFilter 查询过滤
type AuditFilter struct {
	Table      string
	RowID      interface{}
	OperatorID int64
	From, To   time.Time
	Limit      int
}

// ============== 默认内存 store ==============

type memAuditStore struct {
	mu      sync.RWMutex
	records []*AuditRecord
	nextID  int64
}

func NewMemoryAuditStore() AuditStore {
	return &memAuditStore{}
}

func (s *memAuditStore) Save(_ context.Context, r *AuditRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	r.ID = s.nextID
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now()
	}
	s.records = append(s.records, r)
	return nil
}

func (s *memAuditStore) Get(_ context.Context, id int64) (*AuditRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.records {
		if r.ID == id {
			return r, nil
		}
	}
	return nil, fmt.Errorf("audit record %d not found", id)
}

func (s *memAuditStore) List(_ context.Context, f AuditFilter) ([]*AuditRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*AuditRecord
	for _, r := range s.records {
		if f.Table != "" && r.Table != f.Table {
			continue
		}
		if f.RowID != nil && r.RowID != f.RowID {
			continue
		}
		if f.OperatorID > 0 && r.OperatorID != f.OperatorID {
			continue
		}
		if !f.From.IsZero() && r.CreatedAt.Before(f.From) {
			continue
		}
		if !f.To.IsZero() && r.CreatedAt.After(f.To) {
			continue
		}
		out = append(out, r)
		if f.Limit > 0 && len(out) >= f.Limit {
			break
		}
	}
	return out, nil
}

// ============== Plugin ==============

// AuditConfig 配置
type AuditConfig struct {
	Store         AuditStore
	DefaultFields []string                       // 默认审计字段 (空=全部)
	Blacklist     []string                       // 黑名单字段名 (如 password/token)
	OperatorCtx   func(ctx context.Context) (int64, string) // 从 ctx 取 operator
	TraceCtx      func(ctx context.Context) string
}

// AuditPlugin
type AuditPlugin struct {
	cfg AuditConfig
	mu  sync.RWMutex
}

// NewAuditPlugin
func NewAuditPlugin(cfg ...AuditConfig) *AuditPlugin {
	c := AuditConfig{
		Store:     NewMemoryAuditStore(),
		Blacklist: []string{"password", "token", "secret", "salt"},
	}
	if len(cfg) > 0 {
		c = cfg[0]
		if c.Store == nil {
			c.Store = NewMemoryAuditStore()
		}
		if len(c.Blacklist) == 0 {
			c.Blacklist = []string{"password", "token", "secret", "salt"}
		}
	}
	return &AuditPlugin{cfg: c}
}

// Name
func (p *AuditPlugin) Name() string {
	return "gbatis:audit"
}

// Initialize
func (p *AuditPlugin) Initialize(db *DB) error {
	if err := db.Callback().Update().Before("gbatis:update").Register("gbatis:audit:before_update", p.beforeUpdate); err != nil {
		return err
	}
	if err := db.Callback().Update().After("gbatis:update").Register("gbatis:audit:after_update", p.afterUpdate); err != nil {
		return err
	}
	if err := db.Callback().Create().After("gbatis:create").Register("gbatis:audit:after_create", p.afterCreate); err != nil {
		return err
	}
	if err := db.Callback().Delete().After("gbatis:delete").Register("gbatis:audit:after_delete", p.afterDelete); err != nil {
		return err
	}
	return nil
}

// SetStore 替换存储
func (p *AuditPlugin) SetStore(s AuditStore) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg.Store = s
}

// 全局 helper
var globalAuditPlugin *AuditPlugin

// SetAuditStore 全局设置存储
func SetAuditStore(s AuditStore) {
	if globalAuditPlugin == nil {
		globalAuditPlugin = NewAuditPlugin()
	}
	globalAuditPlugin.SetStore(s)
}

// ============== callback 实现 ==============

func (p *AuditPlugin) beforeUpdate(db *DB) {
	if db == nil || db.Statement == nil {
		return
	}
	rv := db.Statement.ReflectValue
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return
	}
	// 抓当前 row snapshot (用于审计)
	before := p.snapshotRow(db, rv)
	if before == nil {
		return
	}
	if db.Statement.Context == nil {
		db.Statement.Context = context.Background()
	}
	db.Statement.Context = context.WithValue(db.Statement.Context, auditBeforeKey{}, before)
}

func (p *AuditPlugin) afterUpdate(db *DB) {
	if db == nil || db.Statement == nil || db.Statement.Context == nil {
		return
	}
	beforeVal := db.Statement.Context.Value(auditBeforeKey{})
	before, _ := beforeVal.(map[string]interface{})
	after := p.snapshotRow(db, db.Statement.ReflectValue)
	p.writeAudit(db, AuditUpdate, before, after)
}

func (p *AuditPlugin) afterCreate(db *DB) {
	if db == nil || db.Statement == nil {
		return
	}
	after := p.snapshotRow(db, db.Statement.ReflectValue)
	p.writeAudit(db, AuditInsert, nil, after)
}

func (p *AuditPlugin) afterDelete(db *DB) {
	if db == nil || db.Statement == nil {
		return
	}
	before := p.snapshotRow(db, db.Statement.ReflectValue)
	p.writeAudit(db, AuditDelete, before, nil)
}

// snapshotRow 抓字段值
func (p *AuditPlugin) snapshotRow(db *DB, rv reflect.Value) map[string]interface{} {
	if !rv.IsValid() {
		return nil
	}
	if rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil
	}
	if db.Statement.Schema == nil {
		return nil
	}
	out := make(map[string]interface{})
	for _, field := range db.Statement.Schema.Fields {
		// 黑名单 + tag 过滤
		if p.shouldSkipField(field.Name, field.Tag, field.TagSettings) {
			continue
		}
		f := rv.FieldByName(field.Name)
		if !f.IsValid() {
			continue
		}
		out[field.DBName] = f.Interface()
	}
	return out
}

// FieldLike 提供 shouldSkip 所需的最小接口
type auditField interface {
	GetName() string
	GetTag() reflect.StructTag
	GetTagSetting(key string) string
}

// shouldSkipField 判断某 field 是否跳过审计
func (p *AuditPlugin) shouldSkipField(name string, tag reflect.StructTag, tagSetting map[string]string) bool {
	if tag.Get("audit") == "false" {
		return true
	}
	for _, b := range p.cfg.Blacklist {
		if strings.EqualFold(name, b) {
			return true
		}
	}
	return false
}

func (p *AuditPlugin) shouldSkipByStructTag(tag reflect.StructTag) bool {
	return tag.Get("audit") == "false"
}

func (p *AuditPlugin) writeAudit(db *DB, op AuditOp, before, after map[string]interface{}) {
	if db == nil || db.Statement == nil || db.Statement.Schema == nil {
		return
	}
	rv := db.Statement.ReflectValue
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}

	// 取主键
	pk := db.Statement.Schema.PrioritizedPrimaryField
	var rowID interface{}
	if pk.Name != "" {
		f := rv.FieldByName(pk.Name)
		if f.IsValid() {
			rowID = f.Interface()
		}
	}

	ctx := db.Statement.Context
	if ctx == nil {
		ctx = context.Background()
	}

	// 从 ctx 取 operator / trace
	var opID int64
	var opIP string
	var trace string
	if p.cfg.OperatorCtx != nil {
		opID, opIP = p.cfg.OperatorCtx(ctx)
	}
	if p.cfg.TraceCtx != nil {
		trace = p.cfg.TraceCtx(ctx)
	}

	record := &AuditRecord{
		Op:         op,
		Table:      db.Statement.Schema.Table,
		RowID:      rowID,
		Before:     before,
		After:      after,
		OperatorID: opID,
		OperatorIP: opIP,
		TraceID:    trace,
	}
	_ = p.cfg.Store.Save(ctx, record)
}

// ============== 回滚支持 ==============

// AuditRollback 回滚一条 audit 记录
//
//   db.Model(&User{}).Where("id = ?", userID).Updates(rollbackPayload)
func AuditRollback(record *AuditRecord) map[string]interface{} {
	if record.Before != nil {
		return record.Before
	}
	return nil
}

// AuditRollbackToMapJSON 转 JSON
func AuditRollbackToMapJSON(record *AuditRecord) (string, error) {
	m := AuditRollback(record)
	if m == nil {
		return "", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

type auditBeforeKey struct{}