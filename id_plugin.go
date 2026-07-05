// ==========================================
// gbatis ID Plugin (v1.0.30+)
// ==========================================
// tag 驱动自动填充 ID (BeforeCreate 钩子)
//
// 用法:
//   type Order struct {
//       ID int64 `gbatis:"primaryKey;column:id" id:"snowflake,worker_id=1"`
//   }
//
//   db.Create(&order)  // 自动调用 Snowflake 生成 ID
//
// 支持算法:
//   - snowflake     (worker_id 可在 tag 或 ctx 中)
//   - snowflake-auto (进程内自增 worker_id, 仅测试)
//   - leaf          (退化为 snowflake, 号段模式需注入 fetcher)
//   - uuid7         (字符串类型)
//   - uuid7-binary  (16 字节, [16]byte)

package gbatis

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
)

// idSpec 解析后的 id tag
type idSpec struct {
	algo     string // snowflake / leaf / uuid7 / uuid7-binary / snowflake-auto
	workerID int64  // -1 表示自动/未设
	parsed   bool
}

var (
	idSpecCache sync.Map // reflect.Type -> map[fieldName]idSpec
)

// ParseIDTag 解析 id tag
//
// 格式: "snowflake,worker_id=5" / "uuid7" / "leaf,worker_id=3"
func ParseIDTag(tag string) idSpec {
	spec := idSpec{workerID: -1}
	if tag == "" {
		return spec
	}
	parts := strings.Split(tag, ",")
	spec.algo = strings.TrimSpace(parts[0])
	for _, p := range parts[1:] {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, "worker_id=") {
			var wid int64
			fmt.Sscanf(p, "worker_id=%d", &wid)
			spec.workerID = wid
		}
	}
	spec.parsed = true
	return spec
}

// IDPlugin 自动 ID 填充 plugin
type IDPlugin struct {
	mu           sync.Mutex
	defaultAlgo  string      // 默认算法 (snowflake)
	defaultWID   int64       // 默认 worker_id (从 ctx 读失败时使用)
}

// NewIDPlugin 创建 plugin
func NewIDPlugin(defaultAlgo string, defaultWorkerID int64) *IDPlugin {
	if defaultAlgo == "" {
		defaultAlgo = "snowflake"
	}
	return &IDPlugin{defaultAlgo: defaultAlgo, defaultWID: defaultWorkerID}
}

// Name 实现 Plugin
func (p *IDPlugin) Name() string {
	return "gbatis:id"
}

// Initialize 注册 BeforeCreate 钩子
func (p *IDPlugin) Initialize(db *DB) error {
	return db.Callback().Create().Before("gbatis:begin_transaction").Register("gbatis:id:before_create", p.beforeCreate)
}

// beforeCreate 在 Create 之前填充 ID
func (p *IDPlugin) beforeCreate(db *DB) {
	if db == nil || db.Statement == nil {
		return
	}
	if db.Statement.Schema == nil {
		return
	}

	// 遍历主键 / id tag 字段
	for _, field := range db.Statement.Schema.Fields {
		// 只处理主键
		if !field.PrimaryKey {
			continue
		}
		// 找 id tag
		tag := field.Tag.Get("id")
		if tag == "" {
			continue
		}

		spec := ParseIDTag(tag)
		algo := spec.algo
		if algo == "" {
			algo = p.defaultAlgo
		}

		// 取当前字段值
		_, isZero := getFieldValueAndZero(db.Statement.ReflectValue, field.Name)
		if !isZero {
			continue // 用户已填, 不覆盖
		}

		// 生成
		id := p.generateID(algo, spec.workerID, db.Statement.Context)
		setFieldValue(db.Statement.ReflectValue, field.Name, id, field.FieldType)
	}
}

// generateID 根据算法生成
func (p *IDPlugin) generateID(algo string, workerID int64, ctx context.Context) interface{} {
	// 优先 ctx 中 worker_id
	ctxWID := int64(-1)
	if ctx != nil {
		if v, ok := ctx.Value(CtxKeyWorkerID).(int64); ok {
			ctxWID = v
		}
	}
	wid := workerID
	if ctxWID >= 0 {
		wid = ctxWID
	} else if wid < 0 {
		wid = p.defaultWID
	}

	switch algo {
	case "snowflake", "leaf":
		if wid >= 0 {
			return NextSnowflakeID(wid)
		}
		return NextSnowflakeID()
	case "snowflake-auto":
		return NextAutoSnowflakeID()
	case "uuid7":
		return NextUUID7()
	case "uuid7-binary":
		return NewUUID7().Bytes()
	default:
		// fallback to snowflake
		return NextSnowflakeID()
	}
}

// ============== 反射辅助 ==============

// getFieldValueAndZero 取字段值, 并判断是否为零值
func getFieldValueAndZero(rv reflect.Value, name string) (interface{}, bool) {
	if !rv.IsValid() {
		return nil, true
	}
	// 解引用指针
	if rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil, true
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil, true
	}
	f := rv.FieldByName(name)
	if !f.IsValid() {
		return nil, true
	}
	return f.Interface(), f.IsZero()
}

// setFieldValue 设置字段值 (支持 ID 类型转换)
func setFieldValue(rv reflect.Value, name string, val interface{}, fieldType reflect.Type) {
	if !rv.IsValid() {
		return
	}
	if rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return
	}
	f := rv.FieldByName(name)
	if !f.CanSet() {
		return
	}

	switch v := val.(type) {
	case int64:
		switch f.Kind() {
		case reflect.Int64:
			f.SetInt(v)
		case reflect.Int:
			f.SetInt(v)
		case reflect.Uint64:
			f.SetUint(uint64(v))
		case reflect.Int32:
			f.SetInt(v)
		case reflect.Uint32:
			f.SetUint(uint64(v))
		}
	case string:
		if f.Kind() == reflect.String {
			f.SetString(v)
		}
	case []byte:
		// uuid7-binary: 优先匹配 [16]byte
		if f.Kind() == reflect.Array && f.Type().Elem().Kind() == reflect.Uint8 {
			reflect.Copy(f, reflect.ValueOf(v))
		} else if f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.Uint8 {
			f.SetBytes(v)
		}
	}
}

// ============== 便捷函数 ==============

// SetWorkerIDToCtx 把 worker_id 注入 ctx
//
// 通常在中间件中调用:
//   ctx = gbatis.SetWorkerIDToCtx(c.Request.Context(), 5)
func SetWorkerIDToCtx(ctx context.Context, workerID int64) context.Context {
	return context.WithValue(ctx, CtxKeyWorkerID, workerID)
}

// GetWorkerIDFromCtx 从 ctx 取 worker_id
func GetWorkerIDFromCtx(ctx context.Context) (int64, bool) {
	if ctx == nil {
		return 0, false
	}
	v, ok := ctx.Value(CtxKeyWorkerID).(int64)
	return v, ok
}