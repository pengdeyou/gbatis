// ==========================================
// gbatis Searchable (v1.0.30+)
// ==========================================
// ORM 与全文检索引擎联动 (ES / Meilisearch)
//
// 设计: 接口驱动, 业务侧实现 SearchEngine 即可适配任何后端
//
// 用法:
//
//   type Product struct {
//       ID    int64   `gbatis:"primaryKey;column:id"`
//       Name  string  `gbatis:"column:name" searchable:"true,boost=2"`
//       Desc  string  `gbatis:"column:desc" searchable:"true"`
//       Price float64 `gbatis:"column:price"`
//   }
//
//   // 1. 注册搜索引擎
//   gbatis.RegisterSearchEngine(&MyESEngine{url: "http://es:9200"})
//
//   // 2. 一行代码: 自动索引 + 同步 ORM 操作
//   db.Use(gbatis.NewSearchablePlugin())
//
//   // 3. 业务侧搜索 (Chain API)
//   var products []Product
//   db.Searchable("hello world").
//      Filter("price", gbatis.Range{From: 0, To: 1000}).
//      Page(1, 20).
//      Find(&products)

package gbatis

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
)

// SearchEngine 搜索引擎抽象接口
//
// 业务侧实现该接口即可适配 ES/Meilisearch/Solr/Typesense 等
type SearchEngine interface {
	// Index 索引文档 (upsert)
	Index(ctx context.Context, index string, docID string, doc map[string]interface{}) error

	// BulkIndex 批量索引
	BulkIndex(ctx context.Context, index string, docs []SearchDoc) error

	// Delete 删除文档
	Delete(ctx context.Context, index string, docID string) error

	// Search 搜索
	Search(ctx context.Context, index string, req SearchRequest) (*SearchResult, error)

	// Refresh 强制刷新 (测试用)
	Refresh(ctx context.Context, index string) error
}

// SearchDoc 单条索引文档
type SearchDoc struct {
	ID  string                 `json:"id"`
	Doc map[string]interface{} `json:"doc"`
}

// SearchRequest 搜索请求
type SearchRequest struct {
	Query   string                 `json:"query"`
	Filter  map[string]interface{} `json:"filter,omitempty"` // 字段 → 过滤条件
	Sort    []SortField            `json:"sort,omitempty"`
	From    int                    `json:"from"`
	Size    int                    `json:"size"`
	Highlight bool                 `json:"highlight,omitempty"`
}

// SortField 排序字段
type SortField struct {
	Field string
	Desc  bool
}

// SearchResult 搜索结果
type SearchResult struct {
	Total   int64                    `json:"total"`
	Hits    []map[string]interface{} `json:"hits"`     // 文档数据 (含 _score, _highlight 等)
	IDs     []string                 `json:"ids"`      // 文档 ID 列表
	Took    int64                    `json:"took_ms"`
}

// Range 范围过滤
type Range struct {
	From interface{} // 数字/时间
	To   interface{}
}

// RangeFilter 范围过滤 (gbatis chain style)
func RangeFilter(from, to interface{}) map[string]interface{} {
	return map[string]interface{}{
		"range": map[string]interface{}{
			"from": from,
			"to":   to,
		},
	}
}

// ============== 全局注册 ==============

var (
	searchEngineRegistry struct {
		mu      sync.RWMutex
		engine  SearchEngine
		indices sync.Map // reflect.Type -> index name
	}
)

// RegisterSearchEngine 注册搜索引擎 (全局唯一)
func RegisterSearchEngine(engine SearchEngine) {
	searchEngineRegistry.mu.Lock()
	defer searchEngineRegistry.mu.Unlock()
	searchEngineRegistry.engine = engine
}

// RegisterSearchIndex 手动注册 type -> index 映射
func RegisterSearchIndex(t reflect.Type, index string) {
	searchEngineRegistry.indices.Store(t, index)
}

// GetSearchEngine 获取当前引擎
func GetSearchEngine() SearchEngine {
	searchEngineRegistry.mu.RLock()
	defer searchEngineRegistry.mu.RUnlock()
	return searchEngineRegistry.engine
}

// GetIndexForType 从 type 解析 index name
func GetIndexForType(t reflect.Type) string {
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if v, ok := searchEngineRegistry.indices.Load(t); ok {
		return v.(string)
	}
	// 默认: type name 小写 + 复数
	return strings.ToLower(t.Name()) + "s"
}

// ============== Chain API ==============

// SearchableChain 搜索链式调用
type SearchableChain struct {
	db     *DB
	index  string
	req    SearchRequest
	ctx    context.Context
}

// Searchable 启动一次搜索
//
// db.Searchable("query").Filter(...).Page(1,20).Find(&results)
func (db *DB) Searchable(query string) *SearchableChain {
	return &SearchableChain{
		db:    db,
		index: "", // 后续按 type 推断
		req: SearchRequest{
			Query: query,
			Size:  20,
		},
		ctx: context.Background(),
	}
}

// Index 显式指定 index
func (c *SearchableChain) Index(name string) *SearchableChain {
	c.index = name
	return c
}

// Filter 字段过滤
func (c *SearchableChain) Filter(field string, value interface{}) *SearchableChain {
	if c.req.Filter == nil {
		c.req.Filter = make(map[string]interface{})
	}
	c.req.Filter[field] = value
	return c
}

// Range 范围过滤
func (c *SearchableChain) Range(field string, r Range) *SearchableChain {
	if c.req.Filter == nil {
		c.req.Filter = make(map[string]interface{})
	}
	c.req.Filter[field] = RangeFilter(r.From, r.To)
	return c
}

// Sort 排序
func (c *SearchableChain) Sort(field string, desc bool) *SearchableChain {
	c.req.Sort = append(c.req.Sort, SortField{Field: field, Desc: desc})
	return c
}

// Page 分页
func (c *SearchableChain) Page(page, size int) *SearchableChain {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	c.req.From = (page - 1) * size
	c.req.Size = size
	return c
}

// Limit 限制返回数
func (c *SearchableChain) Limit(n int) *SearchableChain {
	c.req.Size = n
	c.req.From = 0
	return c
}

// Highlight 高亮
func (c *SearchableChain) Highlight() *SearchableChain {
	c.req.Highlight = true
	return c
}

// WithContext 设置 ctx
func (c *SearchableChain) WithContext(ctx context.Context) *SearchableChain {
	c.ctx = ctx
	return c
}

// Find 执行搜索, 把 hit 转回结构体
func (c *SearchableChain) Find(out interface{}) error {
	engine := GetSearchEngine()
	if engine == nil {
		return fmt.Errorf("gbatis: 未注册搜索引擎, 请先 gbatis.RegisterSearchEngine(...)")
	}

	// 推断 index
	if c.index == "" {
		t := reflect.TypeOf(out)
		if t.Kind() == reflect.Ptr {
			t = t.Elem()
		}
		if t.Kind() == reflect.Slice {
			t = t.Elem()
			if t.Kind() == reflect.Ptr {
				t = t.Elem()
			}
		}
		c.index = GetIndexForType(t)
	}

	res, err := engine.Search(c.ctx, c.index, c.req)
	if err != nil {
		return err
	}

	// 把 hits 转回 out (依赖 db.Statement 的 ScanRows)
	return scanSearchHits(c.db, out, res)
}

func scanSearchHits(db *DB, out interface{}, res *SearchResult) error {
	// 把 hits 重新包装为 Rows (mock), 走标准 Scan 路径
	rv := reflect.ValueOf(out)
	if rv.Kind() != reflect.Ptr || rv.Kind() == reflect.Ptr && rv.IsNil() {
		return fmt.Errorf("out 必须是 *[]T 或 *[]*T")
	}
	slice := rv.Elem()
	if slice.Kind() != reflect.Slice {
		return fmt.Errorf("out 必须是 slice")
	}

	elemType := slice.Type().Elem()
	if elemType.Kind() == reflect.Ptr {
		elemType = elemType.Elem()
	}

	for _, hit := range res.Hits {
		elem := reflect.New(elemType).Elem()
		if err := mapToStruct(hit, elem); err != nil {
			return err
		}
		// append
		if slice.Type().Elem().Kind() == reflect.Ptr {
			slice.Set(reflect.Append(slice, elem.Addr()))
		} else {
			slice.Set(reflect.Append(slice, elem))
		}
	}
	return nil
}

// mapToStruct 把 map 转 struct (递归)
func mapToStruct(m map[string]interface{}, rv reflect.Value) error {
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return fmt.Errorf("need struct, got %v", rv.Kind())
	}
	t := rv.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		// 兼容 json / gbatis tag
		key := f.Name
		if jt := f.Tag.Get("json"); jt != "" && jt != "-" {
			key = strings.Split(jt, ",")[0]
		} else if gt := f.Tag.Get("gbatis"); gt != "" {
			if parts := strings.Split(gt, ";"); len(parts) > 0 {
				for _, p := range parts {
					if strings.HasPrefix(p, "column:") {
						key = strings.TrimPrefix(p, "column:")
						break
					}
				}
			}
		}
		v, ok := m[key]
		if !ok {
			continue
		}
		if err := setReflectValue(rv.Field(i), v); err != nil {
			return err
		}
	}
	return nil
}

func setReflectValue(f reflect.Value, v interface{}) error {
	if !f.CanSet() {
		return nil
	}
	switch f.Kind() {
	case reflect.String:
		if s, ok := v.(string); ok {
			f.SetString(s)
		}
	case reflect.Int, reflect.Int64:
		switch n := v.(type) {
		case int:
			f.SetInt(int64(n))
		case int64:
			f.SetInt(n)
		case float64:
			f.SetInt(int64(n))
		}
	case reflect.Float32, reflect.Float64:
		if n, ok := v.(float64); ok {
			f.SetFloat(n)
		}
	case reflect.Bool:
		if b, ok := v.(bool); ok {
			f.SetBool(b)
		}
	}
	return nil
}

// ============== Plugin: 自动同步 ==============

// SearchablePlugin 自动同步 ORM 操作到搜索引擎
type SearchablePlugin struct {
	mu      sync.RWMutex
	exclude map[reflect.Type]bool
}

// NewSearchablePlugin
func NewSearchablePlugin() *SearchablePlugin {
	return &SearchablePlugin{exclude: make(map[reflect.Type]bool)}
}

// Exclude 排除某类型不同步
func (p *SearchablePlugin) Exclude(t reflect.Type) *SearchablePlugin {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.exclude[t] = true
	return p
}

// Name
func (p *SearchablePlugin) Name() string {
	return "gbatis:searchable"
}

// Initialize
func (p *SearchablePlugin) Initialize(db *DB) error {
	if err := db.Callback().Create().After("gbatis:create").Register("gbatis:searchable:after_create", p.afterCreate); err != nil {
		return err
	}
	if err := db.Callback().Update().After("gbatis:update").Register("gbatis:searchable:after_update", p.afterUpdate); err != nil {
		return err
	}
	if err := db.Callback().Delete().After("gbatis:delete").Register("gbatis:searchable:after_delete", p.afterDelete); err != nil {
		return err
	}
	return nil
}

func (p *SearchablePlugin) afterCreate(db *DB) {
	doc := rowToDoc(db)
	if doc != nil {
		GetSearchEngine().Index(context.Background(), doc.Index, doc.ID, doc.Doc)
	}
}

func (p *SearchablePlugin) afterUpdate(db *DB) {
	doc := rowToDoc(db)
	if doc != nil {
		GetSearchEngine().Index(context.Background(), doc.Index, doc.ID, doc.Doc)
	}
}

func (p *SearchablePlugin) afterDelete(db *DB) {
	// 取主键, 转 string
	if db == nil || db.Statement == nil || db.Statement.Schema == nil {
		return
	}
	pk := db.Statement.Schema.PrioritizedPrimaryField
	rv := db.Statement.ReflectValue
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	f := rv.FieldByName(pk.Name)
	if !f.IsValid() {
		return
	}
	docID := fmt.Sprintf("%v", f.Interface())
	index := GetIndexForType(rv.Type())
	GetSearchEngine().Delete(context.Background(), index, docID)
}

// ============== helper ==============

type docEntry struct {
	Index string
	ID    string
	Doc   map[string]interface{}
}

func rowToDoc(db *DB) *docEntry {
	if db == nil || db.Statement == nil || db.Statement.Schema == nil {
		return nil
	}
	rv := db.Statement.ReflectValue
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil
	}

	// 遍历 searchable tag 的字段
	data := make(map[string]interface{})
	for _, field := range db.Statement.Schema.Fields {
		if field.Tag.Get("searchable") == "" {
			continue
		}
		f := rv.FieldByName(field.Name)
		if !f.IsValid() {
			continue
		}
		data[field.DBName] = f.Interface()
	}

	// docID = pk
	pk := db.Statement.Schema.PrioritizedPrimaryField
	pkf := rv.FieldByName(pk.Name)
	docID := fmt.Sprintf("%v", pkf.Interface())

	return &docEntry{
		Index: GetIndexForType(rv.Type()),
		ID:    docID,
		Doc:   data,
	}
}