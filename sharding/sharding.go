// Package sharding 提供水平分表（分片）能力。
//
// 与 v1 版的 sharding（多数据源轮询策略）不同，v2 的 sharding 解决的是
// 「单库单表数据量过大」的问题：一张逻辑表按分片键拆成多张物理表，
// 读写按分片键路由到目标分片，缺少分片键的读操作广播到全部分片并合并结果。
//
//	sh := sharding.New(engine, gbatis.SQLiteDialect{}, sharding.NewConfig(
//	    sharding.NewTable("users", 4, sharding.ModRouter{}, "user_id"),
//	))
//
//	// 写入：按 user_id 取模落到 users_0 ~ users_3
//	sharding.Insert(ctx, sh, &User{UserID: 42, Name: "张三"})
//
//	// 读取：WHERE 带 user_id 时只查一个分片
//	sharding.FindBy[User](ctx, sh, gbatis.Eq("user_id", 42))
//
//	// 读取：WHERE 不带分片键时广播全部分片并合并
//	sharding.FindBy[User](ctx, sh, gbatis.Eq("status", 1))
package sharding

import (
	"fmt"
	"reflect"
	"strings"

	"gitee.com/gbatis/gbatis/v2/dialect"
	"gitee.com/gbatis/gbatis/v2/engine"
	"gitee.com/gbatis/gbatis/v2/expr"
	"gitee.com/gbatis/gbatis/v2/metadata"
)

// Table 描述一张逻辑表的分片配置。
type Table struct {
	// Logical 逻辑表名，如 "users"。
	Logical string
	// Pattern 物理表模板，支持 {index} 占位符；默认 "{logical}_{index}"。
	Pattern string
	// Count 分片数量，必须大于 0。
	Count int
	// Router 路由算法，默认取模（ModRouter）。
	Router Router
	// KeyColumn 分片键列名。留空表示不启用自动路由，写操作需要显式指定分片。
	KeyColumn string
}

// NewTable 构造分片配置。
//
//	keyColumn 为分片键列名；router 传 nil 时使用取模路由。
func NewTable(logical string, count int, router Router, keyColumn string) *Table {
	return &Table{
		Logical:   logical,
		Count:     count,
		Router:    router,
		KeyColumn: keyColumn,
	}
}

// Physical 返回第 index 个物理表名。
func (t *Table) Physical(index int) string {
	pattern := t.Pattern
	if pattern == "" {
		pattern = "{logical}_{index}"
	}
	out := strings.ReplaceAll(pattern, "{logical}", t.Logical)
	return strings.ReplaceAll(out, "{index}", fmt.Sprintf("%d", index))
}

// router 返回路由算法，默认取模。
func (t *Table) router() Router {
	if t.Router == nil {
		return ModRouter{}
	}
	return t.Router
}

// Config 是分片配置集合。
type Config struct {
	tables map[string]*Table
}

// NewConfig 构造分片配置集合。
func NewConfig(tables ...*Table) *Config {
	c := &Config{tables: make(map[string]*Table, len(tables))}
	for _, t := range tables {
		if t != nil {
			c.tables[t.Logical] = t
		}
	}
	return c
}

// Add 追加一张分片表配置，返回自身便于链式调用。
func (c *Config) Add(t *Table) *Config {
	if c.tables == nil {
		c.tables = make(map[string]*Table)
	}
	if t != nil {
		c.tables[t.Logical] = t
	}
	return c
}

// Table 查找逻辑表的分片配置。
func (c *Config) Table(logical string) (*Table, bool) {
	if c == nil {
		return nil, false
	}
	t, ok := c.tables[logical]
	return t, ok
}

// Sharding 是分片感知的数据访问入口。
//
// 未配置分片的表会退化为普通 CRUD（直接走底层执行器）。
type Sharding struct {
	// Exec 底层执行器（引擎或事务句柄）。
	Exec engine.Executor
	// Dialect 数据库方言。
	Dialect dialect.Dialect
	// Config 分片配置。
	Config *Config
	// Engines 可选：分库分表时按分片下标选择连接（数量少于分片数时取模）。
	Engines []engine.Executor
}

// New 构造分片数据访问入口。
func New(exec engine.Executor, d dialect.Dialect, cfg *Config) *Sharding {
	return &Sharding{Exec: exec, Dialect: d, Config: cfg}
}

// WithEngines 设置分库连接列表（分片下标 → 连接）。
func (s *Sharding) WithEngines(engines ...engine.Executor) *Sharding {
	s.Engines = engines
	return s
}

// ---------- 内部工具 ----------

// execFor 返回第 index 个分片使用的连接。
func (s *Sharding) execFor(index int) engine.Executor {
	if len(s.Engines) > 0 {
		return s.Engines[index%len(s.Engines)]
	}
	return s.Exec
}

// executorFor 返回把逻辑表改写为物理表后的执行器。
//
// 改写发生在拦截器链之后：拦截器看到的仍是逻辑表名，
// 多租户、动态表名等插件不会被物理表名干扰。
func (s *Sharding) executorFor(t *Table, index int) engine.Executor {
	base := s.execFor(index)
	if t == nil {
		return base
	}
	return rewriteExecutor{exec: base, logical: t.Logical, physical: t.Physical(index)}
}

// route 计算分片键对应的分片下标。
func (t *Table) route(key any) (int, bool) {
	if t == nil || t.Count <= 0 {
		return 0, false
	}
	return t.router().Route(key, t.Count)
}

// shardsFromExprs 根据条件表达式推导命中的分片集合。
//
// 返回值 ok 为 false 表示条件里没有分片键，需要广播到全部分片。
func shardsFromExprs(t *Table, exprs []expr.Expr) ([]int, bool) {
	if t == nil || t.KeyColumn == "" {
		return nil, false
	}
	var keys []any
	for _, e := range exprs {
		if e == nil {
			continue
		}
		if v, ok := expr.Equalities(e)[t.KeyColumn]; ok {
			keys = append(keys, v)
		}
		if list, ok := expr.InLists(e)[t.KeyColumn]; ok {
			keys = append(keys, list...)
		}
	}
	if len(keys) == 0 {
		return nil, false
	}
	seen := make(map[int]bool, len(keys))
	var out []int
	for _, k := range keys {
		idx, ok := t.route(k)
		if !ok {
			// 分片键无法路由：退化为广播
			return nil, false
		}
		if !seen[idx] {
			seen[idx] = true
			out = append(out, idx)
		}
	}
	return out, true
}

// shardKeyOf 从实体中读取分片键值。
func shardKeyOf(meta *metadata.ModelMeta, entity any, keyColumn string) (any, bool) {
	if meta == nil || keyColumn == "" {
		return nil, false
	}
	f := meta.Field(keyColumn)
	if f == nil {
		return nil, false
	}
	rv := reflect.ValueOf(entity)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	val := rv.FieldByName(f.Name)
	if !val.IsValid() {
		return nil, false
	}
	return val.Interface(), true
}

// metaOfEntity 读取实体元数据。
func metaOfEntity(entity any) (*metadata.ModelMeta, error) {
	meta, err := metadata.MetaOf(entity)
	if err != nil {
		return nil, err
	}
	return meta, nil
}

// errNoShardKey 缺少分片键的错误。
func errNoShardKey(logical, keyColumn string) error {
	return fmt.Errorf("gbatis: 表 %s 是分片表，写操作必须提供分片键列 %s", logical, keyColumn)
}
